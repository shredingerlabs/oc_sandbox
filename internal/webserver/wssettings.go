// Workspace Settings screen (#157, spec §7): the per-workspace settings
// screen, reachable from a card's settings icon and via the menu — the
// menu entry (GET /workspace-settings) carries the letter-tinted
// workspace selector dropdown with the running state, and a card jump
// (GET /workspaces/{name}/settings) enters preselected. Standard rows:
// AI-Provider (catalog prefill), VCS Tracking (with the
// replace-credentials confirm), remove-workspace-from-list behind the
// red confirm; Advanced rows per the §6 matrix — Toolchains (bundle
// chips + the toolchain multi-select prefilled from the stored set, the
// derived bundle on exact member match, Custom read-only in Standard
// with an Advanced hint, #208), Modes incl. the HIL row, Start option
// triad, Proxy, the Add Ons row directly after Modes (#228, ADR 0049:
// dictation + OpenCode Websearch + SearXNG + Context7 switches —
// dictation visible in both modes, the other three Advanced-only; the
// row renders when any member is visible). Rows the matrix hides are
// not rendered at all — Standard hides, never re-imposes; the stored
// sandbox_config.json
// stays the single truth, so cross-editing Standard↔Advanced in either
// order just works. The first-run setup retry stays a link only (#161
// owns POST …/setup/retry). Web-style pair-link handling belongs to the
// Open screen (#153) and is not duplicated here.
package webserver

import (
	"html/template"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/shredingerlabs/oc-sandbox/internal/catalogs"
	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
	"github.com/shredingerlabs/oc-sandbox/internal/providerid"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
	"github.com/shredingerlabs/oc-sandbox/internal/workspacesettings"
)

// wsSettingsRouteNames are the screen's URL identities (§9): the
// registry workspace name is the URL identity; the menu entry is the
// name-less alias (MRU workspace preselected).
const wsSettingsMenuPath = "workspace-settings"

// settingsScreen is the presentation matrix identity of this screen.
const settingsScreen = "ws-settings"

// tcBundleChip is one chip of the bundle row: a discovered bundle (or
// the fixed base chip for the ∅ selection — chat/pkm are base-only and
// expand to the same empty set; base carries the empty member payload
// #226). Members is the chip's sorted payload the shell checks into the
// multi-select. Invalid bundles render disabled with their reason.
type tcBundleChip struct {
	Name    string
	Members string
	Sel     bool
	Invalid bool
	Reason  string
}

// tcUnitOpt is one entry of the toolchain multi-select: a discovered
// unit (invalid ones render disabled with their reason) or a stored id
// discovery no longer knows ("recipe missing").
type tcUnitOpt struct {
	ID     string
	Sel    bool
	Valid  bool
	Reason string
}

// tcSettingsGroup is one rendered group of the multi-select (ADR 0050):
// a category heading in the fixed display order with the units under it,
// or the trailing Custom-recipes fallback.
type tcSettingsGroup struct {
	Label  string
	Reason string // invalid-category reason line
	Units  []tcUnitOpt
}

// wsSelOpt is one entry of the workspace selector dropdown.
type wsSelOpt struct {
	Name    string
	Running bool
	Sel     bool
}

// provEntryView is one provider entry row of the AI-Provider section.
type provEntryView struct {
	ID       string
	Name     string
	Endpoint string
	Orphan   bool // stored credential missing — read-only (ADR 0025)
}

// provConfirmView is the Keep/Replace round-trip (§9 replace-credentials
// confirm, TUI parity): the pending write round-trips in hidden fields.
type provConfirmView struct {
	ID       string
	Action   string // add | edit
	Orig     string // edit: the id being edited (renamed away from)
	Name     string
	Endpoint string
	Token    string
}

// wsSettingsView is the template data of the whole screen fragment.
type wsSettingsView struct {
	P     string // tokenized path prefix
	Name  string
	Mode  string
	Error string
	Note  string // success-class notice (e.g. the removal's "Workspace removed")

	Hue        string // Signal hue of the selector avatar ("" — the neutral accent)
	Letter     string // first letter of the workspace name (selector avatar)
	Running    bool
	Workspaces []wsSelOpt

	// AI-Provider section (Standard row)
	Providers   []provEntryView
	ProvCatalog []catalogs.Provider
	ProvConfirm *provConfirmView

	// VCS Tracking section (Standard row)
	VCSCatalog    []catalogs.Tracker
	TrackerKinds  []string      // selectable kinds; appends the retired "other" while stored (ADR-0038)
	VCSKind       string        // preselected kind (from stored vcs_tracking)
	VCSHost       string        // prefill (stored credential file host)
	VCSHostful    bool          // the Host field renders visible (own GitLab / others)
	VCSHasCreds   bool          // the tracker's host credential file exists
	VCSTrackingSt string        // stored vcs_tracking label
	VCSLogin      *vcsLoginView // in-flight device flow: inline code + URL panel (ADR 0035)

	// Advanced rows (§6 matrix; hidden rows are not rendered)
	Legacy         string // raw stored container_edition (legacy world) — the image check's input
	Unresolved     bool   // §10 unresolved state: the stored edition maps to no bundle (or both fields absent)
	UnresolvedNote string
	Bundles        []tcBundleChip    // the bundle chip row (+ the fixed base ∅ alias)
	Custom         bool              // the stored set matches no bundle exactly
	Groups         []tcSettingsGroup // the grouped multi-select (ADR 0050), prefilled from the stored set
	SelCount       int
	UnitTotal      int
	MembersSummary string // the stored members, rendered ("a, b, c")
	ImageMissing   bool
	PortingWarn    string // the §10 Dockerfile.custom porting gist ("" when the legacy file holds no uncommented stage)
	Proxy          bool
	Offline        bool
	CBMUI          bool
	HIL            bool
	STT            bool
	UseWebsearch   bool
	UseSearxng     bool
	UseContext7    bool

	SettingsForm bool // ≥1 advanced row visible → the next-start form renders

	PresetsHint string
	SetupDone   bool // first-run setup flags (the retry link's context)
	OpID        int  // in-flight (or last) op id — the log pane's data-op
	LogLines    []string
}

// visRow reports whether the (screen, key) row shows in the display
// mode — the §6 matrix is the single visibility authority.
func visRow(mode, key string) bool {
	return RowVisible(mode, settingsScreen, key)
}

// visRowFor is the template's handle on the matrix visibility query (a
// template func — the mode travels with the view).
func visRowFor(mode, key string) bool { return visRow(mode, key) }

var wsSettingsTemplate = template.Must(template.New("wssettings").
	Funcs(template.FuncMap{"vis": visRowFor, "tcTip": tcTip}).
	Parse(`
{{define "ws-settings-empty"}}
<section class="wssettings" id="ws-settings" data-screen="ws-settings">
  <div class="pagehead"><div><h2>Workspace Settings</h2></div></div>
  <p class="empty" data-empty="workspaces">No workspaces registered</p>
</section>
{{end}}

{{define "ws-settings"}}
<section class="wssettings" id="ws-settings" data-screen="ws-settings" data-ws="{{.Name}}">
  <div class="pagehead">
    <div>
      <h2>Workspace Settings</h2>
      <p class="desc">Changes apply on <b>next start</b> — a running workspace keeps its current settings until stopped.</p>
    </div>
    <span class="chip{{if .Running}} on{{end}}" data-chip="state">{{if .Running}}running{{else}}stopped{{end}}</span>
  </div>
  {{if .Error}}<p class="form-error" role="alert">{{.Error}}</p>{{end}}
  {{if .Note}}<p class="form-note" role="status">{{.Note}}</p>{{end}}

  <div class="panel" data-panel="selector">
    <div class="selrow">
      <span class="avatar"{{if .Hue}} style="--ed:{{.Hue}}"{{end}}>{{.Letter}}</span>
      <div>
        <label class="flabel" for="ws-settings-select">Editing workspace</label>
        <select id="ws-settings-select" data-role="ws-selector" data-ws="{{.Name}}">
          {{range .Workspaces}}<option value="{{.Name}}" {{if .Sel}}selected{{end}}>{{.Name}}{{if .Running}} — running{{end}}</option>{{end}}
        </select>
        <div class="field-hint">Cards on Workspace › Open jump straight to their settings.</div>
      </div>
    </div>
  </div>

  <div class="panel">
    <div class="row" data-row="provider">
      <div class="rowhead"><span class="label">AI-Provider</span></div>
      <div class="entries" data-role="ws-providers">
        {{if .Providers}}
        {{range .Providers}}
        <div class="entry" data-entry="{{.ID}}"{{if .Orphan}} data-orphan{{end}}>
          <div class="entry-head"><strong>{{.Name}}</strong>
            {{if .Orphan}}<span class="badge warn">stored credential missing</span>{{end}}</div>
          <div class="entry-sub">{{.Endpoint}}</div>
          {{if not .Orphan}}
          <details class="entry-edit">
            <summary>Edit</summary>
            <form hx-post="{{$.P}}workspaces/{{$.Name}}/providers" hx-target="#ws-settings" hx-swap="outerHTML" data-draft-key="provider-edit:{{.ID}}">
              <input type="hidden" name="action" value="edit">
              <input type="hidden" name="orig" value="{{.ID}}">
              <label>Display name <input name="name" value="{{.Name}}"></label>
              <label>Endpoint <input name="endpoint" value="{{.Endpoint}}"></label>
              <label>Token <input type="password" name="token" value="" autocomplete="off" placeholder="(keep stored credential)"></label>
              <button type="submit" class="btn">Save</button>
            </form>
          </details>
          <form class="entry-remove" hx-post="{{$.P}}workspaces/{{$.Name}}/providers" hx-target="#ws-settings" hx-swap="outerHTML"
                data-confirm-popup data-confirm-title="Remove provider {{.ID}}?"
                data-confirm-question="Deletes its stored credential and opencode.json section."
                data-confirm-label="Remove">
            <input type="hidden" name="action" value="remove">
            <input type="hidden" name="orig" value="{{.ID}}">
            <button type="submit" class="btn danger">Remove</button>
          </form>
          {{end}}
        </div>
        {{end}}
        {{else}}
        <p class="empty" data-empty="providers">no entries — add a provider below</p>
        {{end}}
      </div>
      <form class="add-form" hx-post="{{.P}}workspaces/{{.Name}}/providers" hx-target="#ws-settings" hx-swap="outerHTML" data-draft-key="provider-add">
        <input type="hidden" name="action" value="add">
        <label>Prefill from catalog
          <select name="prefill" data-role="provider-prefill">
            <option value="">(free-form)</option>
            {{range .ProvCatalog}}<option value="{{.Name}}" data-endpoint="{{.Endpoint}}">{{.Name}}</option>{{end}}
          </select>
        </label>
        <label>Display name <input name="name"></label>
        <label>Endpoint <input name="endpoint" placeholder="https://api.example.com/v1"></label>
        <label>Token <input type="password" name="token" autocomplete="off"></label>
        <button type="submit" class="btn">Add provider</button>
      </form>
      <div class="field-hint">From the global provider list (Workspace › AI-Provider); the typed token is per-workspace, never an entry of the catalog.</div>
    </div>

    {{if .ProvConfirm}}
    <div class="confirm-block" data-role="provider-confirm">
      <p class="warn">Credentials for '{{.ProvConfirm.ID}}' exist.</p>
      <p class="field-hint">Keep existing keeps the stored token.</p>
      <form hx-post="{{.P}}workspaces/{{.Name}}/providers" hx-target="#ws-settings" hx-swap="outerHTML"
            {{if eq .ProvConfirm.Action "add"}}data-draft-submit-key="provider-add"{{else}}data-draft-submit-key="provider-edit:{{.ProvConfirm.Orig}}"{{end}}>
        <input type="hidden" name="action" value="{{.ProvConfirm.Action}}">
        <input type="hidden" name="orig" value="{{.ProvConfirm.Orig}}">
        <input type="hidden" name="name" value="{{.ProvConfirm.Name}}">
        <input type="hidden" name="endpoint" value="{{.ProvConfirm.Endpoint}}">
        <input type="hidden" name="token" value="{{.ProvConfirm.Token}}">
        <button type="submit" class="btn ghost" name="decision" value="keep">Keep existing</button>
        <button type="submit" class="btn danger" name="decision" value="replace">Replace</button>
        <button type="submit" class="btn ghost" name="decision" value="">Cancel</button>
      </form>
    </div>
    {{end}}

    <div class="row" data-row="vcs">
      <div class="rowhead"><span class="label">VCS Tracking</span></div>
      <form class="add-form" hx-post="{{.P}}workspaces/{{.Name}}/vcs-credentials" hx-target="#ws-settings" hx-swap="outerHTML" data-draft-key="vcs-credentials">
        <label>Prefill from catalog
          <select name="prefill" data-role="vcs-prefill">
            <option value="">(free-form)</option>
            {{range .VCSCatalog}}<option value="{{.Name}}" data-kind="{{.Kind}}" data-host="{{.Host}}">{{.Name}}</option>{{end}}
          </select>
        </label>
        <label>Tracker
          <select name="kind">
            <option value="none" {{if eq .VCSKind ""}}selected{{end}}>none</option>
            {{range .TrackerKinds}}<option value="{{.}}" {{if eq . $.VCSKind}}selected{{end}}>{{.}}</option>{{end}}
          </select>
        </label>
        <label data-field="host"{{if not .VCSHostful}} hidden{{end}}>Host <input name="host" value="{{.VCSHost}}" placeholder="gitlab.example.com"> <span class="field-hint">required for own GitLab{{if eq .VCSKind "other"}} / others{{end}}</span></label>
        <label>Token <input type="password" name="token" autocomplete="off"></label>
        <div class="actions">
          <button type="submit" class="btn" name="replace" value="1"
            {{if .VCSHasCreds}}data-confirm-popup data-confirm-title="Replace credentials?"
              data-confirm-question="Credentials for this tracker already exist — replace them with the typed token?"
              data-confirm-label="Replace"{{end}}>New token login</button>
          {{if .VCSHasCreds}}<button type="submit" class="btn ghost" name="replace" value="keep">Re-login</button>{{end}}
          <button type="submit" class="btn ghost" name="login" value="device" data-field="device-login"{{if eq .VCSKind "gitlab_self"}} hidden{{end}}
            {{if not .Running}}disabled{{end}}
            {{if and .Running .VCSHasCreds}}data-confirm-popup data-confirm-title="Replace credentials?"
              data-confirm-question="Credentials for this tracker already exist — replace them via the browser login?"
              data-confirm-label="Login"{{end}}>Web login</button>
        </div>
        {{if .VCSHasCreds}}<div class="field-hint">credentials exist — New token login replaces them after the confirm; Re-login keeps them</div>{{end}}
        {{if not .Running}}<div class="field-hint">login runs inside the container — start the workspace to log in (New token login works while stopped)</div>{{end}}
        <div class="field-hint">From the global tracker list (Workspace › VCS Tracker); the typed token is per-workspace, never an entry of the catalog.</div>
      </form>
      {{if .VCSLogin}}
      <div class="confirm-block" data-role="vcs-login">
        <p class="warn">VCS login in progress — waiting for browser authorization</p>
        {{if .VCSLogin.Code}}
        <div class="actions"><code class="cmd">{{.VCSLogin.Code}}</code>
          <button type="button" class="btn ghost" data-act="copy-login-code" data-command="{{.VCSLogin.Code}}">Copy code</button></div>
        {{else}}
        <p class="field-hint">waiting for the one-time code…</p>
        {{end}}
        {{if .VCSLogin.URL}}<p><a href="{{.VCSLogin.URL}}" target="_blank" rel="noopener">{{.VCSLogin.URL}}</a></p>{{end}}
        <form hx-post="{{.P}}workspaces/{{.Name}}/vcs-login/cancel" hx-target="#ws-settings" hx-swap="outerHTML">
          <button type="submit" class="btn ghost">Cancel login</button>
        </form>
      </div>
      {{end}}
    </div>

    {{if .SettingsForm}}
    <form class="settings-form" hx-post="{{.P}}workspaces/{{.Name}}/settings" hx-target="#ws-settings" hx-swap="outerHTML" data-draft-key="next-start">
      {{if or (vis .Mode "proxy") (vis .Mode "offline") (vis .Mode "cbm_ui") (vis .Mode "hil")}}
      <input type="hidden" name="modes_present" value="1">
      {{end}}
      {{if vis .Mode "edition"}}
      <div class="row" data-row="edition">
        <span class="label" title="switching the set re-addresses the workspace image — a missing image gets the Build now / Build later prompt at next start">Toolchains</span>
        <div class="tcedit" data-role="settings-toolchains">
          {{if .Unresolved}}<p class="warn" data-role="tc-unresolved">{{.UnresolvedNote}}</p>{{end}}
          <span class="edotsel" data-role="settings-bundles">
            {{range .Bundles}}{{if .Invalid}}<button type="button" class="edopt" data-bundle="{{.Name}}" disabled title="{{.Reason}}"><i style="--ed:var(--accent)"></i>{{.Name}} — {{.Reason}}</button>{{else}}<button type="button" class="edopt" data-bundle="{{.Name}}" aria-pressed="{{if .Sel}}true{{else}}false{{end}}" data-members="{{.Members}}"><i style="--ed:var(--accent)"></i>{{.Name}}</button>{{end}}{{end}}
            <button type="button" class="edopt" data-bundle="custom" aria-pressed="{{if .Custom}}true{{else}}false{{end}}"><i></i>Custom</button>
          </span>
          <span class="field-hint" data-role="tc-count">{{.SelCount}} of {{.UnitTotal}} selected</span>
          <span class="edotsel" data-role="settings-units">
            {{range .Groups}}<div class="tc-group"><span class="tc-group-head">{{.Label}}{{if .Reason}}<span class="reason">{{.Reason}}</span>{{end}}</span>{{range .Units}}<label{{if .Valid}} title="{{tcTip .ID false}}"{{end}}{{if not .Valid}} disabled{{end}}><input type="checkbox" name="toolchains" value="{{.ID}}" {{if .Sel}}checked{{end}}{{if not .Valid}} disabled{{end}}>{{.ID}}{{if not .Valid}} — {{.Reason}}{{end}}</label>{{end}}</div>{{end}}
          </span>
        </div>
        {{if .ImageMissing}}<span class="field-hint warn">image missing — build it under Settings › Images</span>{{end}}
        <span class="field-hint">switchable — applies on next start</span>
        <input type="hidden" name="toolchains_present" value="1">
      </div>
      {{end}}
      {{if or (vis .Mode "proxy") (vis .Mode "offline") (vis .Mode "cbm_ui") (vis .Mode "hil")}}
      <div class="row" data-row="modes">
        <span class="label" title="start-time flags — flipping one records it for the next start; a running container is never reconfigured (a conflicting pair can't both be on)">Modes</span>
        <span class="swgroup">
          {{if vis .Mode "proxy"}}<label class="switch" title="routes the container's outbound traffic through its per-workspace squid proxy — allowlist under Settings › Proxy; mutually exclusive with SearXNG">use_proxy<input type="checkbox" name="proxy" value="yes" {{if .Proxy}}checked{{end}}><i></i><input type="hidden" name="proxy_present" value="1"></label>{{end}}
          {{if vis .Mode "offline"}}<label class="switch" title="starts the container without network — SearXNG is refused, dictation is silently skipped">offline<input type="checkbox" name="offline" value="on" {{if .Offline}}checked{{end}}><i></i></label>{{end}}
          {{if vis .Mode "cbm_ui"}}<label class="switch" title="serves the codebase-memory MCP's web UI (host port auto-scanned) — the MCP server itself is always installed">CBM-UI<input type="checkbox" name="cbm_ui" value="on" {{if .CBMUI}}checked{{end}}><i></i></label>{{end}}
          {{if vis .Mode "hil"}}<label class="switch" title="USB oscilloscope and serial MCU passthrough for hardware-in-the-loop tests — needs the host-side udev rules">HIL<input type="checkbox" name="hil" value="on" {{if .HIL}}checked{{end}}><i></i></label>{{end}}
        </span>
        <div class="field-hint">start.sh flags — apply on next start (presets, not pinning: the stored config stays the truth).</div>
      </div>
      {{end}}
      {{if or (vis .Mode "stt") (vis .Mode "websearch") (vis .Mode "searxng") (vis .Mode "context7")}}
      <div class="row" data-row="addons">
        <span class="label" title="companion tooling — dictation and SearXNG run as pod members, the search/Context7 toggles seed the agent config; all apply on next start">Add Ons</span>
        <span class="swgroup">
          {{if vis .Mode "stt"}}<label class="switch" title="local speech-to-text (whisper.cpp) — starts an oc-stt pod member (~≤1.5 GB RAM); excluded under offline">dictation<input type="checkbox" name="use_stt" value="on" {{if .STT}}checked{{end}}><i></i><input type="hidden" name="use_stt_present" value="1"></label>{{end}}
          {{if vis .Mode "websearch"}}<label class="switch" title="OpenCode's built-in web-search (Exa/Parallel, no API key) — OpenCode only, never the Pi agent; under proxy needs allowlist entries">OpenCode Websearch<input type="checkbox" name="use_websearch" value="on" {{if .UseWebsearch}}checked{{end}}><i></i><input type="hidden" name="use_websearch_present" value="1"></label>{{end}}
          {{if vis .Mode "searxng"}}<label class="switch" title="per-workspace SearXNG search service inside the workspace's pod — mutually exclusive with the proxy toggle and offline mode">SearXNG<input type="checkbox" name="use_searxng" value="on" {{if .UseSearxng}}checked{{end}}><i></i><input type="hidden" name="use_searxng_present" value="1"></label>{{end}}
          {{if vis .Mode "context7"}}<label class="switch" title="documentation-search MCP server (keyless, rate-limited) — seeded into the OpenCode config while on, mirrored into the Pi agent">Context7<input type="checkbox" name="use_context7" value="on" {{if .UseContext7}}checked{{end}}><i></i><input type="hidden" name="use_context7_present" value="1"></label>{{end}}
        </span>
        <div class="field-hint">OpenCode Websearch is the OpenCode built-in — not available in Pi. SearXNG runs as a companion service — it excludes the proxy and offline mode.</div>
      </div>
      {{end}}
      <div class="actions"><button type="submit" class="btn">Save settings</button></div>
      <div class="field-hint">next-start apply — a running container is never reconfigured</div>
    </form>
    {{end}}

    {{if and (not (vis .Mode "edition")) (or .Unresolved .Custom)}}
    {{if .Unresolved}}
    <div class="row" data-row="edition">
      <span class="label">Toolchains</span>
      <p class="warn" data-role="tc-unresolved">{{.UnresolvedNote}}</p>
      <span class="field-hint">choose toolchains under Advanced</span>
    </div>
    {{else}}
    <div class="row" data-row="edition">
      <span class="label">Toolchains</span>
      <span class="cell">Custom — {{.MembersSummary}}</span>
      <span class="field-hint">custom set — edit it under Advanced</span>
    </div>
    {{end}}
    {{end}}

    {{if .PortingWarn}}
    <div class="row" data-row="tc-porting">
      <span class="label">Legacy stages</span>
      <p class="warn" data-role="tc-porting">{{.PortingWarn}}</p>
    </div>
    {{end}}

    <div class="row hint" data-row="presets">{{.PresetsHint}}</div>

    <div class="row" data-row="setup">
      <span class="label">First-run setup</span>
      <span class="cell">{{if .SetupDone}}complete{{else}}incomplete — retry from here{{end}}</span>
      <button class="btn ghost" data-act="setup-retry" title="first-run setup recovery">Retry setup…</button>
    </div>

    <div class="row danger-row" data-row="remove">
      <div class="rowhead"><span class="label danger">Remove workspace</span>
        <span class="field-hint">unregisters the workspace; files, configs and the container stay on disk.</span></div>
      <form hx-post="{{.P}}workspaces/{{.Name}}/remove-from-list" hx-target="#ws-settings" hx-swap="outerHTML"
            data-confirm-popup data-confirm-title="Remove {{.Name}} from the workspace list?"
            data-confirm-question="Removes the registry entry only — files, configs and the container stay on disk. A running container keeps running untracked."
            data-confirm-label="Remove">
        <button type="submit" class="btn danger">Remove from list…</button>
      </form>
    </div>
  </div>

  {{if or .LogLines (gt .OpID 0)}}
  <div class="logpane" data-role="log" data-op="{{.OpID}}">{{range .LogLines}}<div class="logline">{{.}}</div>{{end}}</div>
  {{end}}
</section>
{{end}}
`))

// handleWsSettingsGET serves GET /workspaces/{name}/settings — the
// screen fragment with that workspace preselected (the card settings
// icon's jump, §7).
func (s *Server) handleWsSettingsGET(w http.ResponseWriter, r *http.Request) {
	if !s.renderWsSettingsScreen(w, r.PathValue("name"), "", nil) {
		http.NotFound(w, r)
	}
}

// handleWsSettingsPost serves POST /workspaces/{name}/settings (§9):
// the next-start values — toolchains, modes, start option, proxy, the
// add-on toggles — persisted into the stored sandbox_config.json as ONE
// atomic write (sandboxcfg.Rewrite, fixed-order). Only the fields the
// form carries are applied (Standard hides rows and never re-imposes:
// hidden rows post nothing; each switch rides its own presence
// sentinel); the merged write always starts from the stored truth, so
// cross-editing Standard↔Advanced in either order just works. The save
// materializes the three add-on booleans and drops the retired
// search_mode key (the write IS the migration — ADR 0049). The posted
// toolchain ids are validated against live discovery. Validations
// refuse what
// start.sh would hard-exit on (ADR-0026); a refusal or a busy queue
// re-renders the fragment with the message and writes nothing. Never
// live-apply: a running container is not touched.
func (s *Server) handleWsSettingsPost(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ws, err := s.lookupWorkspace(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	key := registry.ContainerName(ws.ContainerID)
	if s.queue.BusyKey(key) {
		s.renderWsSettingsScreen(w, name, "an operation is queued or running for "+name+" — wait for it to finish", nil)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	cfg, err := s.readSandboxCfg(ws.Path)
	if err != nil {
		s.renderWsSettingsScreen(w, name, "sandbox_config.json unreadable — "+err.Error(), nil)
		return
	}

	// Merge: stored truth first, posted rows on top (presets, not pinning).
	// The stored toolchain selection (legacy-expanded per §10) rides the
	// merge unchanged — every settings write materializes toolchains and
	// drops container_edition: that write IS the migration.
	merged := sandboxcfg.Settings{
		Toolchains:   cfg.Toolchains,
		Modes:        cfg.ContainerModes,
		StartOption:  cfg.StartOption,
		VCS:          cfg.VCSTracking,
		AIProvider:   cfg.AIProvider,
		UseProxy:     cfg.UseProxy,
		UseStt:       cfg.UseStt,
		UseWebsearch: cfg.UseWebsearch,
		UseSearxng:   cfg.UseSearxng,
		UseContext7:  cfg.UseContext7,
	}
	// The Toolchains row's multi-select is the posted truth (WP-4): the
	// bundle chips are client-side presets over it. The presence sentinel
	// decides — the multi-select's empty selection is the valid base-only
	// set (∅), never "row absent". Every posted id must be a discovered,
	// valid unit: edition-name validation became toolchain-id validation.
	if r.PostFormValue("toolchains_present") == "1" {
		ids := r.PostForm["toolchains"]
		cat := discovery.Discover(s.toolchainsRoot())
		for _, id := range ids {
			u, ok := cat.Unit(id)
			if !ok || !u.Valid {
				s.renderWsSettingsScreen(w, name, "unknown toolchain '"+id+"' — choose a listed one", nil)
				return
			}
		}
		slices.Sort(ids)
		merged.Toolchains = ids
	}
	// The start_option radio is retired (ADR-0033): no screen posts the
	// field; the stored value keeps the config file legacy-shaped.

	if v := r.PostFormValue("proxy"); v != "" {
		if v != "no" && v != "yes" {
			s.renderWsSettingsScreen(w, name, "invalid proxy value", nil)
			return
		}
		merged.UseProxy = v == "yes"
	}
	// An unchecked checkbox posts nothing: when the proxy row rendered
	// (proxy_present), its absence reads as off — deactivation works
	// (Standard-hidden rows still post nothing and never re-impose).
	if r.PostFormValue("proxy_present") == "1" {
		merged.UseProxy = r.PostFormValue("proxy") == "yes"
	}
	// Same deactivation pattern for the dictation toggle (#167): the
	// row's presence sentinel, not the checkbox, decides whether the
	// stored use_stt flips.
	if r.PostFormValue("use_stt_present") == "1" {
		merged.UseStt = r.PostFormValue("use_stt") == "on"
	}
	// The Add Ons toggles (#228, ADR 0049) ride the same per-switch
	// sentinel pattern: a Standard-hidden member posts nothing and never
	// re-imposes; a rendered one persists checked or unchecked.
	if r.PostFormValue("use_websearch_present") == "1" {
		merged.UseWebsearch = r.PostFormValue("use_websearch") == "on"
	}
	if r.PostFormValue("use_searxng_present") == "1" {
		merged.UseSearxng = r.PostFormValue("use_searxng") == "on"
	}
	if r.PostFormValue("use_context7_present") == "1" {
		merged.UseContext7 = r.PostFormValue("use_context7") == "on"
	}
	if r.PostFormValue("modes_present") == "1" { // the modes row rendered
		offline := r.PostFormValue("offline") == "on"
		cbm := r.PostFormValue("cbm_ui") == "on"
		hil := r.PostFormValue("hil") == "on"
		modes := []string{}
		if offline {
			modes = append(modes, "offline")
		}
		if cbm {
			modes = append(modes, "cbm_ui")
		}
		if hil {
			modes = append(modes, "hil_mode")
		}
		merged.Modes = modes
	}

	// Combination rules (ADR-0026, validateStartCfg parity): the refusals
	// start.sh hard-exits on never reach the stored file. The mode
	// booleans read off the merged list, so partial edits validate
	// against the stored truth instead of an all-off default.
	offline := slices.Contains(merged.Modes, "offline")
	cbm := slices.Contains(merged.Modes, "cbm_ui")
	if offline && cbm {
		s.renderWsSettingsScreen(w, name, "offline and cbm_ui are mutually exclusive — fix settings first", nil)
		return
	}
	// The SearXNG toggle keeps the ADR-0026 exclusions (both search
	// toggles on is legal — parallel search; both-off + proxy is legal):
	// searxng on with the proxy or offline mode is refused exactly as
	// start.sh hard-exits on it.
	if merged.UseSearxng && (merged.UseProxy || offline) {
		s.renderWsSettingsScreen(w, name, "SearXNG needs network — it excludes the proxy and offline mode", nil)
		return
	}
	if err := sandboxcfg.Rewrite(s.opts.Home, sandboxcfg.Path(ws.Path), merged); err != nil {
		s.renderWsSettingsScreen(w, name, "sandbox_config.json could not be written: "+err.Error(), nil)
		return
	}
	// Proxy enabled: seed the workspace allowlist from shared (ADR 0034,
	// best-effort — the member start re-seeds; the shared file may not
	// exist in test/dev layouts, then the member runs the image's copy).
	if merged.UseProxy && !cfg.UseProxy {
		_ = s.seedWorkspaceAllowlist(ws.Path)
	}
	// Cards carry the config chips — re-render them reactively (§9).
	s.hub.PublishWorkspace()
	markDraftSaved(w)
	s.renderWsSettingsScreen(w, name, "", nil)
}

// vcsHostRe mirrors configure-workspace.sh validate_vcs_host: a bare
// hostname (workspacesettings parity).
var vcsHostRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)+$`)

// handleWsVCSCredentialsPost serves POST /workspaces/{name}/vcs-credentials
// (§9: {kind, host, token, replace}) — the VCS Tracking row's write. The
// tracker persists as the stored vcs_tracking label; a credential write
// runs configure-workspace.sh vcs-credentials exactly as the TUI invokes
// it (ADR-0007) as one queued op (lines stream into the screen's log
// pane). The replace-credentials confirm gates the overwrite server-side:
// replace=1 with stored credentials writes --replace; with them kept
// (replace unset) the tracker still moves while the credentials stay —
// the TUI's Keep existing, carried 1:1 (§9). github never takes
// --replace (the script refuses it — its file is overwritten).
func (s *Server) handleWsVCSCredentialsPost(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ws, err := s.lookupWorkspace(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	root := ws.Path
	key := registry.ContainerName(ws.ContainerID)
	if s.queue.BusyKey(key) {
		s.renderWsSettingsScreen(w, name, "an operation is queued or running for "+name+" — wait for it to finish", nil)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	kind := r.PostFormValue("kind")
	host := strings.TrimSpace(r.PostFormValue("host"))
	token := strings.TrimSpace(r.PostFormValue("token"))
	replace := r.PostFormValue("replace")
	// The stored tracker is the grandfather gate (ADR-0038): the
	// retired "other" kind stays writable only while the workspace is
	// already on it — no new "other" tracking can be written.
	stored := ""
	if cfg, err := s.readSandboxCfg(root); err == nil {
		stored = cfg.VCSTracking
	}
	if kind != "none" && !catalogs.SelectableKind(kind) &&
		!(kind == catalogs.KindOther && stored == trackerLabel(catalogs.KindOther)) {
		s.renderWsSettingsScreen(w, name, "unknown tracker kind", nil)
		return
	}
	if kind == catalogs.KindGitLabSel || kind == catalogs.KindOther {
		if host == "" {
			s.renderWsSettingsScreen(w, name, "Host required for "+trackerLabel(kind)+".", nil)
			return
		}
		if !vcsHostRe.MatchString(host) {
			s.renderWsSettingsScreen(w, name, "Invalid host — use a bare hostname (e.g. git.example.com).", nil)
			return
		}
	}

	label := trackerLabel(kind)
	hasCreds := kind != "" && kind != "none" &&
		workspacesettings.VCSHostFile(label, root) != "" &&
		fileExists(workspacesettings.VCSHostFile(label, root))

	// The device-flow login (login=device, ADR 0035) needs no token: it
	// branches before the token validations.
	if r.PostFormValue("login") == "device" {
		s.handleVCSDeviceLogin(w, ws, kind, host, hasCreds)
		return
	}

	// Validation: a credential write always needs a typed token (TUI
	// parity — a fresh entry has nothing to keep).
	writeCreds := token != "" && kind != "none" && (!hasCreds || replace == "1")
	if kind != "none" && token == "" && !hasCreds {
		s.renderWsSettingsScreen(w, name, "Token required for "+label+".", nil)
		return
	}
	if kind != "none" && replace == "1" && token == "" {
		s.renderWsSettingsScreen(w, name, "Token required to replace the credentials.", nil)
		return
	}

	// The tracker persists first (the stored config is the truth the
	// Standard row shows back); the credentials ride the queued op.
	if label != stored {
		if err := sandboxcfg.PatchString(s.opts.Home, sandboxcfg.Path(root), "vcs_tracking", label); err != nil {
			s.renderWsSettingsScreen(w, name, "vcs_tracking could not be written: "+err.Error(), nil)
			return
		}
	}
	if writeCreds {
		// A running container validates the pasted token with the
		// in-container CLI first (ADR 0035): a rejection aborts with the
		// credentials untouched. Stopped workspaces and CLI-less kinds
		// (custom host) write through the writer alone, as before.
		if cli := vcsCLIFor(kind); cli != "" && ws.ContainerStatus == "running" {
			s.launchVCSCLILogin(ws, kind, host, token, replace == "1" && hasCreds)
		} else {
			args := vcsCredScriptArgs(kind, token, host, root, replace == "1" && hasCreds)
			s.queue.Launch(webOp{
				Key: key,
				Run: func(emit func(string)) error {
					return runScriptStep(s.runner(), s.deps.ConfigureScript, args, emit)
				},
				Done: func(err error) { s.hub.PublishWorkspace() },
			})
		}
	}
	s.hub.PublishWorkspace()
	markDraftSaved(w)
	s.renderWsSettingsScreen(w, name, "", nil)
}

// vcsCredScriptArgs renders the configure-workspace.sh vcs-credentials
// invocation (workspacesettings.vcsCredArgs parity, catalog-kind driven
// like the create chain's).
func vcsCredScriptArgs(kind, token, host, root string, replace bool) []string {
	var args []string
	switch kind {
	case catalogs.KindGitHub:
		args = []string{"vcs-credentials", "github", root, "--token", token}
	case catalogs.KindGitLab:
		args = []string{"vcs-credentials", "gitlab", root, "--token", token, "--host", "gitlab.com"}
	case catalogs.KindGitLabSel:
		args = []string{"vcs-credentials", "gitlab", root, "--token", token, "--host", host}
	case catalogs.KindOther:
		args = []string{"vcs-credentials", "custom", root, "--token", token, "--host", host}
	default:
		return nil
	}
	// The script refuses --replace for github: its host file is
	// overwritten with a fresh token anyway.
	if replace && kind != catalogs.KindGitHub {
		args = append(args, "--replace")
	}
	return args
}

// hasPiAgent — the single "is this a Pi workspace" predicate: reports
// whether a toolchain id set (the stored set or a creation selection)
// carries pi-agent — the same gating condition that keeps the .pi_data
// mount off non-Pi workspaces (#218/#219).
func hasPiAgent(toolchains []string) bool {
	return slices.Contains(toolchains, "pi-agent")
}

// piInStoredSet reads the workspace's stored toolchain set (sandboxcfg's
// bash-fallback semantics: the toolchains key, else the legacy
// container_edition expanded via the manifest bundle map) and reports
// whether pi-agent is a member — the same gating condition that keeps
// the .pi_data mount off non-Pi workspaces (#219). A legacy edition can
// never carry pi-agent (it joins no shipped bundle); an unreadable
// config reads as non-Pi.
func piInStoredSet(s *Server, root string) bool {
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), s.toolchainsRoot())
	if err != nil {
		return false
	}
	return hasPiAgent(cfg.Toolchains)
}

// handleWsProvidersPost serves POST /workspaces/{name}/providers (§9:
// {add|edit|remove}) — the AI-Provider row's entry management, the TUI
// pane's flows carried 1:1 onto the queue (workspacesettings parity):
// add validates with creation semantics, refuses an empty token without
// an existing credential, and opens the id-parameterized Keep/Replace
// round-trip when a credential exists (§9 replace-credentials confirm);
// edit is token-optional (empty token merges the section only), and a
// rename moves the id — new values first, old section removed after, so
// a failure never leaves a half-renamed config half-eaten; remove is a
// plain delete behind its client popup (the last entry simply leaves
// the workspace with no providers, ADR-0023). Every step runs
// configure-workspace.sh exactly as the TUI invokes it (ADR-0007) as
// one queued op, its lines streaming into the screen's log pane.
func (s *Server) handleWsProvidersPost(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ws, err := s.lookupWorkspace(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	root := ws.Path
	key := registry.ContainerName(ws.ContainerID)
	if s.queue.BusyKey(key) {
		s.renderWsSettingsScreen(w, name, "an operation is queued or running for "+name+" — wait for it to finish", nil)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	action := r.PostFormValue("action")
	decision := r.PostFormValue("decision")

	pName := r.PostFormValue("name")
	endpoint := strings.TrimSpace(r.PostFormValue("endpoint"))
	token := strings.TrimSpace(r.PostFormValue("token"))

	var steps [][]string
	switch action {
	case "add":
		if msg := workspacesettings.ValidateProviderFields(pName, endpoint, token); msg != "" {
			s.renderWsSettingsScreen(w, name, msg, nil)
			return
		}
		id := providerid.Slug(pName)
		merge := []string{"opencode-config", root, "--id", id, "--name", pName, "--endpoint", endpoint}
		idExists := workspacesettings.HasCredential(root, id)
		switch {
		case token == "":
			if !idExists {
				s.renderWsSettingsScreen(w, name, "Token required — no existing credential entry for '"+id+
					"' was found; type a token to configure this provider.", nil)
				return
			}
			steps = [][]string{merge}
		case idExists && decision == "":
			// The confirm gates the overwrite before any write.
			s.renderWsSettingsScreen(w, name, "", &provConfirmView{
				ID: id, Action: "add", Name: pName, Endpoint: endpoint, Token: token,
			})
			return
		case decision == "replace": // idExists — the confirm's OK
			steps = [][]string{
				{"ai-provider", root, "--name", pName, "--endpoint", endpoint, "--token", token, "--replace"},
				merge,
			}
		default: // fresh credential, or keep existing
			steps = [][]string{merge}
			if !idExists {
				steps = [][]string{
					{"ai-provider", root, "--name", pName, "--endpoint", endpoint, "--token", token},
					merge,
				}
			}
		}
	case "edit":
		orig := r.PostFormValue("orig")
		var found bool
		for _, e := range workspacesettings.ReadProviderEntries(root) {
			if e.ID == orig {
				found = true
				if e.Orphan {
					s.renderWsSettingsScreen(w, name, "stored credential missing — reconfigure via the add form", nil)
					return
				}
			}
		}
		if !found {
			s.renderWsSettingsScreen(w, name, "unknown provider entry '"+orig+"'", nil)
			return
		}
		if msg := workspacesettings.ValidateProviderFields(pName, endpoint, token); msg != "" {
			s.renderWsSettingsScreen(w, name, msg, nil)
			return
		}
		newID := providerid.Slug(pName)
		rename := newID != orig
		merge := []string{"opencode-config", root, "--id", newID, "--name", pName, "--endpoint", endpoint}
		if token == "" && !rename {
			steps = [][]string{merge} // token-optional: the credential stays
			break
		}
		if token == "" && rename {
			// Renaming must move the stored credential; the emptied
			// token is read back from the credential file (#111).
			token = workspacesettings.StoredTokens(root)[orig]
			if token == "" {
				s.renderWsSettingsScreen(w, name, "Token required — renaming moves the stored credential from '"+orig+
					"'; type the token and save again.", nil)
				return
			}
		}
		idExists := workspacesettings.HasCredential(root, newID)
		if idExists && decision == "" {
			s.renderWsSettingsScreen(w, name, "", &provConfirmView{
				ID: newID, Action: "edit", Orig: orig, Name: pName, Endpoint: endpoint, Token: token,
			})
			return
		}
		steps = [][]string{{"ai-provider", root, "--name", pName, "--endpoint", endpoint, "--token", token}}
		if decision == "replace" && idExists {
			steps[0] = append(steps[0], "--replace")
		}
		steps = append(steps, merge)
		if rename {
			steps = append(steps, []string{"ai-provider-remove", root, "--id", orig})
		}
	case "remove":
		orig := r.PostFormValue("orig")
		if orig == "" {
			s.renderWsSettingsScreen(w, name, "unknown provider entry", nil)
			return
		}
		steps = [][]string{{"ai-provider-remove", root, "--id", orig}}
	default:
		s.renderWsSettingsScreen(w, name, "unknown provider action", nil)
		return
	}

	s.queue.Launch(webOp{
		Key: key,
		Run: func(emit func(string)) error {
			for _, args := range steps {
				if err := runScriptStep(s.runner(), s.deps.ConfigureScript, args, emit); err != nil {
					return err
				}
			}
			// Pi mirror re-seed (#219): a provider change on a Pi
			// workspace (pi-agent in the stored set) mirrors into
			// .pi_data/models.json; a failed seed never fails the
			// provider change — it retries on the next container start.
			if piInStoredSet(s, root) {
				if err := runScriptStep(s.runner(), s.deps.ConfigureScript, []string{"pi-config", root}, emit); err != nil {
					emit("Warning: seeding the Pi config mirror failed — it retries on the next start.")
				}
			}
			return nil
		},
		Done: func(err error) { s.hub.PublishWorkspace() },
	})
	markDraftSaved(w)
	s.renderWsSettingsScreen(w, name, "", nil)
}

// handleWsRemoveFromList serves POST /workspaces/{name}/remove-from-list
// (§9) — the red confirm's action behind the popup. The registry entry
// is deleted only: files, configs and the container stay untouched (§7),
// a running container keeps running untracked. A busy queue refuses (§9).
func (s *Server) handleWsRemoveFromList(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ws, err := s.lookupWorkspace(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	key := registry.ContainerName(ws.ContainerID)
	if s.queue.BusyKey(key) {
		s.renderWsSettingsScreen(w, name, "an operation is queued or running for "+name+" — wait for it to finish", nil)
		return
	}
	if err := s.regView().RemoveWorkspace(ws.Path); err != nil {
		s.renderWsSettingsScreen(w, name, "Removal failed — the workspace list is unchanged: "+err.Error(), nil)
		return
	}
	s.hub.PublishWorkspace()
	markDraftSaved(w)
	// Never a dead end: the next workspace (MRU order) jumps in
	// preselected — selector dropdown and rows intact — with the removal
	// note; an empty registry renders the explicit empty state. The
	// client re-seeds its settingsURL from the swapped section's
	// data-ws, so the following SSE workspace event re-renders this
	// screen, not the removed one's 404.
	entries, _ := s.regView().AllOrdered()
	if len(entries) == 0 {
		s.renderWsSettingsEmpty(w)
		return
	}
	s.renderWsSettingsScreen(w, entries[0].Name, "", nil, "Workspace \""+name+"\" removed.")
}

// handleWsSettingsMenu serves GET /workspace-settings — the menu entry:
// no name, so the most recent workspace jumps in preselected (§7); an
// empty registry renders the explicit empty state, never a dead end.
func (s *Server) handleWsSettingsMenu(w http.ResponseWriter, r *http.Request) {
	entries, _ := s.regView().AllOrdered()
	if len(entries) == 0 {
		s.renderWsSettingsEmpty(w)
		return
	}
	s.renderWsSettingsScreen(w, entries[0].Name, "", nil)
}

// renderWsSettingsEmpty renders the empty-state screen fragment.
func (s *Server) renderWsSettingsEmpty(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := wsSettingsTemplate.ExecuteTemplate(w, "ws-settings-empty", s.pathPrefix()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// renderWsSettingsScreen assembles and renders the fragment for one
// workspace; unknown names render nothing and return false (the caller
// refuses with 404 — the registry name is the URL identity, §9).
func (s *Server) renderWsSettingsScreen(w http.ResponseWriter, name, errMsg string, confirm *provConfirmView, note ...string) bool {
	ws, err := s.lookupWorkspace(name)
	if err != nil {
		return false
	}
	mode := s.displayMode()
	cfg, cfgErr := s.readSandboxCfg(ws.Path)

	v := wsSettingsView{
		P:            s.pathPrefix(),
		Name:         ws.Name,
		Mode:         mode,
		Error:        errMsg,
		PresetsHint:  PresetsHint,
		TrackerKinds: catalogs.TrackerKinds,
		UseWebsearch: true, // absent-legacy read: websearch on (§6)
		UseContext7:  true, // absent use_context7 reads ON (ADR 0049)
	}
	if len(note) > 0 {
		v.Note = note[0]
	}
	if cfgErr == nil {
		// The legacy edition name feeds the image check and the unresolved
		// warning; the toolchain selection renders from the §10-expanded
		// stored set (the identity surfaces re-key fully in #207).
		v.Legacy = cfg.LegacyEdition
		v.Proxy = cfg.UseProxy
		v.UseWebsearch = cfg.UseWebsearch
		v.UseSearxng = cfg.UseSearxng
		v.UseContext7 = cfg.UseContext7
		v.VCSTrackingSt = cfg.VCSTracking
		v.Running = ws.ContainerStatus == "running"
		v.STT = cfg.UseStt
		for _, m := range cfg.ContainerModes {
			switch m {
			case "offline":
				v.Offline = true
			case "cbm_ui":
				v.CBMUI = true
			case "hil_mode":
				v.HIL = true
			}
		}
	}
	v.ProvConfirm = confirm
	v.VCSKind = trackerKindForLabel(v.VCSTrackingSt)
	// Grandfathered "others" workspaces (ADR-0038): the retired kind's
	// option renders only while it is the stored value.
	if v.VCSKind == catalogs.KindOther {
		kinds := make([]string, 0, len(catalogs.TrackerKinds)+1)
		kinds = append(kinds, catalogs.TrackerKinds...)
		v.TrackerKinds = append(kinds, catalogs.KindOther)
	}
	// The Host field is Add-tracker behavior: visible (and prefilled from
	// the stored credential file, TUI pane parity) for own GitLab /
	// others, hidden for github / gitlab and for the empty default.
	if v.VCSKind == catalogs.KindGitLabSel || v.VCSKind == catalogs.KindOther {
		v.VCSHostful = true
		v.VCSHost = workspacesettings.ReadHost(v.VCSTrackingSt, ws.Path)
	}
	if hostFile := workspacesettings.VCSHostFile(v.VCSTrackingSt, ws.Path); hostFile != "" {
		v.VCSHasCreds = fileExists(hostFile) // the replace confirm gates an overwrite
	}
	v.Hue = "" // neutral accent — the per-edition hues died with the stage world (WP-5)
	v.Letter = wsLetter(ws.Name)
	v.SetupDone = cfgErr == nil && cfg.SetupComplete

	// Selector dropdown: every registered workspace, running state shown.
	entries, _ := s.regView().AllOrdered()
	for _, e := range entries {
		v.Workspaces = append(v.Workspaces, wsSelOpt{
			Name: e.Name, Running: e.ContainerStatus == "running", Sel: e.Name == ws.Name,
		})
	}

	// The §10 Dockerfile.custom porting warning (WP-10's hand-holding):
	// a legacy file holding an uncommented stage warns with the same
	// inline porting gist Images shows — mode-independent.
	if s.deps != nil {
		if stages := customPorting(s.deps.DockerfileCustom); len(stages) > 0 {
			v.PortingWarn = portingGistText(stages)
		}
	}

	// The Toolchains view data fills regardless of the row's visibility —
	// Standard's read-only Custom/unresolved rows render from the same
	// derived state.
	s.fillToolchainsRow(&v, cfg)

	// Advanced rows: the Toolchains row derives from live discovery (never
	// cached); the image marker mirrors the next-start rules (unchanged —
	// the start op refuses a missing image).
	for _, k := range []string{"edition", "start_option", "proxy", "websearch", "searxng", "context7", "offline", "cbm_ui", "hil", "stt"} {
		if visRow(mode, k) {
			v.SettingsForm = true
			if k == "edition" && v.Legacy != "" {
				v.ImageMissing = !discovery.ImageExistsTag(s.runner(), "opencode-sandbox-"+v.Legacy)
			}
		}
	}

	// Catalog feeds (§8): prefill sources, token-free. The tracker feed
	// skips retired-kind entries (ADR-0038) — stale "other" rows are
	// listed in Settings only, never picked.
	cat := catalogs.Read(s.opts.Home)
	v.ProvCatalog = cat.Providers
	for _, t := range cat.Trackers {
		if catalogs.SelectableKind(t.Kind) {
			v.VCSCatalog = append(v.VCSCatalog, t)
		}
	}

	// Provider entries read from the workspace's stored files (the list's
	// single source of truth, ADR 0025) — orphaned sections render
	// read-only.
	for _, e := range workspacesettings.ReadProviderEntries(ws.Path) {
		v.Providers = append(v.Providers, provEntryView{
			ID: e.ID, Name: e.Name, Endpoint: e.Endpoint, Orphan: e.Orphan,
		})
	}

	// In-flight op: the log pane rides the queue like the busy card's.
	// With nothing in flight, the queue's last failure for this
	// workspace renders as the flow's refusal (the async configure
	// steps' error path — script die messages stream into the log pane
	// while the op runs, and the outcome persists here after it ends).
	// The pane itself keeps the last op's id: the streamed lines stay
	// readable after the op ends (client memory re-fill) instead of
	// vanishing at the op's end.
	key := registry.ContainerName(ws.ContainerID)
	v.OpID = s.queue.CurrentOpID(key)
	if v.OpID == 0 {
		v.OpID = s.queue.LastOpID(key)
	}
	if v.Error == "" && !s.queue.BusyKey(key) {
		v.Error = s.queue.LastError(key)
	}
	// The device flow's inline panel (ADR 0035): code + URL as parsed
	// from the streamed CLI output; a cancelled login renders nothing.
	v.VCSLogin = s.vcsLoginViewFor(key)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := wsSettingsTemplate.ExecuteTemplate(w, "ws-settings", v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
	return true
}

// fillToolchainsRow assembles the Toolchains row's view from live
// discovery over the toolchains dir (spec toolchain-sets §9 WP-4): the
// bundle chip row + the multi-select prefilled from the stored set (the
// §10 legacy-expanded read). The derived bundle shows on exact member
// match; the fixed base chip is the ∅ alias (chat/pkm are base-only and
// expand to the same empty set); anything else is Custom. The unresolved
// state renders its warning with nothing preselected — picking
// materializes on save.
func (s *Server) fillToolchainsRow(v *wsSettingsView, cfg sandboxcfg.Config) {
	v.Legacy = cfg.LegacyEdition
	v.Unresolved = !cfg.Resolved
	if v.Unresolved {
		if cfg.LegacyEdition != "" {
			v.UnresolvedNote = "stored edition '" + cfg.LegacyEdition + "' maps to no bundle — choose toolchains"
		} else {
			v.UnresolvedNote = "no stored toolchain selection — choose toolchains"
		}
		return // nothing preselected — the warning stands alone
	}
	stored := slices.Clone(cfg.Toolchains)
	slices.Sort(stored)
	v.MembersSummary = strings.Join(stored, ", ")

	// Bundle chips: base (∅, the empty-member payload #226 — it presses
	// on the empty selection exactly as a matched bundle chip does),
	// then the discovered bundles in discovery's canonical (sorted)
	// order — valid non-empty bundles are selectable; invalid ones
	// render disabled with their reason (spec §2: visible-with-reason,
	// never silently skipped); the valid ∅ bundles (chat/pkm) ride the
	// base chip.
	v.Bundles = []tcBundleChip{{Name: "base", Members: "", Sel: len(stored) == 0}}
	derived := false
	cat := discovery.Discover(s.toolchainsRoot())
	for _, b := range cat.Bundles {
		switch {
		case b.Valid && len(b.Members) == 0:
			continue // ∅ — the base chip is the alias
		case b.Valid:
			sel := slices.Equal(stored, b.Members)
			derived = derived || sel
			v.Bundles = append(v.Bundles, tcBundleChip{
				Name: b.Name, Members: strings.Join(b.Members, ","), Sel: sel,
			})
		default:
			v.Bundles = append(v.Bundles, tcBundleChip{Name: b.Name, Invalid: true, Reason: b.Reason})
		}
	}
	v.Custom = !derived && len(stored) > 0

	// The grouped multi-select (ADR 0050): the shared unitGroups list —
	// fixed category order, extra declared categories, Custom-recipes
	// fallback (the stored ids discovery no longer knows ride it with
	// their reason) — each group's ids mapped onto the checkbox view.
	var unknownStored []string
	for _, id := range stored {
		if _, ok := cat.Unit(id); !ok {
			unknownStored = append(unknownStored, id)
		}
	}
	for _, g := range unitGroups(cat, unknownStored...) {
		ug := tcSettingsGroup{Label: g.Label, Reason: g.Reason}
		for _, id := range g.IDs {
			sel := slices.Contains(stored, id)
			if sel {
				v.SelCount++
			}
			u, ok := cat.Unit(id)
			if !ok {
				ug.Units = append(ug.Units, tcUnitOpt{ID: id, Sel: sel, Reason: "recipe missing"})
				continue
			}
			ug.Units = append(ug.Units, tcUnitOpt{ID: u.ID, Sel: sel, Valid: u.Valid, Reason: u.Reason})
		}
		v.Groups = append(v.Groups, ug)
	}
	v.UnitTotal = len(cat.Units) + len(unknownStored)
}

// trackerKindForLabel maps a stored vcs_tracking label back onto the
// catalog kind slug the vcs-credentials route carries (the inverse of
// trackerLabel; "" for none/unknown).
func trackerKindForLabel(label string) string {
	switch label {
	case "github.com":
		return catalogs.KindGitHub
	case "gitlab.com":
		return catalogs.KindGitLab
	case "own GitLab":
		return catalogs.KindGitLabSel
	case "others":
		return catalogs.KindOther
	}
	return ""
}

// wsLetter is the selector avatar's letter: the workspace name's first
// letter, uppercased.
func wsLetter(name string) string {
	if name == "" {
		return "?"
	}
	return strings.ToUpper(name[:1])
}

// runScriptStep runs one configure-workspace.sh invocation through run
// and emits its output lines (workspacesettings parity — the shared
// queue-emit shape).
func runScriptStep(run cmdrun.Runner, script string, args []string, emit func(string)) error {
	out, err := run.Output("bash", append([]string{script}, args...)...)
	for _, l := range cmdrun.Lines(out) {
		emit(l)
	}
	return err
}

// fileExists reports whether path exists.
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
