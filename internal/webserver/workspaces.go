// Workspaces screen (#153, spec §7 Workspace → Open): the card grid of
// registered workspaces — generic set glyph (left), name, settings row
// with icons, the relative last-used date from the registry, and the
// action rows. The card identity is derived (toolchain-sets WP-5): the
// chip shows the bundle whose members exactly match the stored set,
// else Custom, with the member list as its tooltip — one generic glyph,
// the neutral accent. The empty resolved set reads "base" (#226): the
// kind rides the hue and the subtitle, never the label.
// Open honors the §6 matrix: Standard always leads into web (no
// terminal buttons); Advanced keeps the single Open button honoring the
// configured start option plus the console/OpenCode/Web access rows.
// GET /workspaces (+?q=, server-side name filtering) returns the HTML
// fragment for the HTMX screen swap; cards re-render reactively from
// the SSE workspace events — no polling.
package webserver

import (
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shredingerlabs/oc-sandbox/internal/config"
	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
)

// setIdentity is the derived identity of a workspace's toolchain set
// (spec toolchain-sets WP-5): the bundle whose members exactly match the
// stored set names it, any other selection is Custom. Hue is the
// matching bundle's Signal hue (the card tile, the containers/proxy row
// tiles tint with it via CSS --ed); unmatched, base-only-unmatched and
// unresolved sets render the neutral accent ("").
type setIdentity struct {
	Label    string // derived bundle name, else "Custom"
	Subtitle string // "n toolchains: a, b" / "base only" / the unresolved reason
	Hue      string // the matching bundle's hue, "" → the neutral accent
}

// bundleHues is the bundle→hue map of the signed-off Signal mockup
// (prototype-webui-design.html, §5): the deleted per-edition palette's
// values where the bundle names match (the editions map on main before
// #215), the base-only chat bundle re-keyed onto the same palette
// (no edition ever carried it). Unmatched selections render the neutral
// accent — no entry for "Custom".
var bundleHues = map[string]string{
	"web":      "#8b5cf6",
	"embedded": "#0ea5a4",
	"swdev":    "#2f6fed",
	"matlab":   "#e8721c",
	"ros2":     "#16a34a",
	"writing":  "#d97757",
	"latex":    "#4f46e5",
	"chat":     "#0891b2",
	"pkm":      "#db2777",
}

// setIdentityFor derives a stored config's identity against the
// manifest bundle map: the empty resolved set is base (#226, before
// matching — the ∅ aliases chat/pkm never name it); an exact
// member-match (canonical sorted comparison) picks the bundle name; a
// selection matching several bundles prefers the legacy edition name,
// then the workspace kind, then the first bundle in canonical order.
// An unresolved config (§10) shows Custom with the refusal reason as
// its subtitle — the card stays up, nothing destroyed.
func setIdentityFor(cfg sandboxcfg.Config, toolchainsRoot, workspaceKind string) setIdentity {
	if !cfg.Resolved {
		if cfg.LegacyEdition != "" {
			return setIdentity{Label: "Custom", Subtitle: "stored edition '" + cfg.LegacyEdition + "' maps to no bundle"}
		}
		return setIdentity{Label: "Custom", Subtitle: "no stored toolchain selection — choose toolchains"}
	}
	// #226: the empty resolved set is base — named before bundle
	// matching. The ∅ selection exactly matches both legacy aliases
	// (chat and pkm) and the first-bundle fallback below showed a code
	// workspace a "chat" chip it never chose; the kind stays visible
	// through the tile hue and the subtitle, the label never names it.
	if len(cfg.Toolchains) == 0 {
		subtitle, hue := "base only", ""
		switch workspaceKind {
		case "chat", "pkm":
			subtitle = "base only — " + workspaceKind + " kind"
			hue = bundleHues[workspaceKind]
		}
		return setIdentity{Label: "base", Subtitle: subtitle, Hue: hue}
	}
	var matches []string
	bundles := discovery.ManifestBundles(toolchainsRoot)
	for _, name := range slices.Sorted(maps.Keys(bundles)) {
		members := slices.Clone(bundles[name])
		slices.Sort(members)
		if slices.Equal(members, cfg.Toolchains) {
			matches = append(matches, name)
		}
	}
	label := "Custom"
	switch {
	case len(matches) == 1:
		label = matches[0]
	case len(matches) > 1:
		switch {
		case slices.Contains(matches, cfg.LegacyEdition):
			label = cfg.LegacyEdition
		case slices.Contains(matches, workspaceKind):
			label = workspaceKind
		default:
			label = matches[0]
		}
	}
	// (the ∅ case returned above — here the set is non-empty)
	subtitle := strconv.Itoa(len(cfg.Toolchains)) + " toolchains: " + strings.Join(cfg.Toolchains, ", ")
	// The hue rides the same disambiguation as the label: the bundle the
	// selection was named with tints the tile — the legacy edition/kind
	// preference names one of the matching bundles (spec §9 WP-5: hue
	// from the matching bundle, else the neutral accent).
	return setIdentity{Label: label, Subtitle: subtitle, Hue: bundleHues[label]}
}

// glyphFuncs carries the card tile's one generic set glyph (WP-5: one
// glyph for every set — the per-edition SVG assets died with the stage
// world). Inlined like every UI glyph so stroke="currentColor" resolves
// against the tile's accent.
var glyphFuncs = template.FuncMap{"seticon": func() template.HTML { return iconSVG("layers") }}

// cardView is the template data of one workspace card.
type cardView struct {
	Name      string
	OpID      int    // op id of the in-flight op (start response) — line events match it
	Label     string // derived bundle name chip (exact member-match), else "Custom"
	Hue       string // the matching bundle's hue (CSS --ed), "" → the neutral accent
	Subtitle  string // member list tooltip ("n toolchains: …"), base only, or the unresolved reason
	Hil       bool   // HIL chip: hil_mode recorded in the modes
	Proxy     bool   // advanced-only chips: stored truth straight from sandbox_config
	Offline   bool
	CBMUI     bool
	Websearch bool // advanced-only chips: the effective add-on booleans (ADR 0049)
	Searxng   bool
	Running   bool   // registry container_status "running"
	Stt       bool   // mic button: a running dictation-enabled workspace (stored truth; the click resolves the live port)
	LastUsed  string // relative date ("2h ago"), "never used" when unset
	Pi        bool   // Pi start button: the stored toolchain set carries pi-agent (#218)
	Advanced  bool   // display mode: reveals the stored value chips
	Busy      bool   // an op is queued/running for this workspace
	Favorite  bool   // star glyph truth (#174): stored registry favorite flag

	// First-run setup (#161, spec §11): the skills slot renders while a
	// session holds; the recovery row reappears for an incomplete setup.
	SetupPending bool   // the skills stage awaits the status-file relay
	SetupWindow  bool   // the host terminal window opened (false = headless)
	SetupCommand string // the exact wrapper command (manual-command copy)
	SetupRetry   bool   // setup incomplete, no session — recovery action row
}

// wsScreenView is the template data of the whole screen fragment. The
// favorites split (#173) is view-side: the registry's comparator stays
// untouched, the handler splits its ordered read into the two sections.
type wsScreenView struct {
	P          string // tokenized path prefix
	Query      string // the ?q= value echoed back into the search input
	Favorites  []cardView
	Registered []cardView
	Empty      bool
	Error      string // registry read failure shown instead of a dead end
}

const wsEmptyText = "No workspaces registered"

var wsTemplate = template.Must(template.New("ws").
	Funcs(glyphFuncs).
	Parse(`
{{define "card"}}
<article class="card" data-ws="{{.Name}}"{{if .Hue}} style="--ed:{{.Hue}}"{{end}}{{if .OpID}} data-op-id="{{.OpID}}"{{end}}>
  <div class="toprow">
    <div class="tile">{{seticon}}</div>
    <div class="body">
      <div class="name">{{.Name}}{{if .Running}}<span class="dot" data-running title="running"></span>{{end}}</div>
      <div class="sub">last used {{.LastUsed}}</div>
    </div>
    <div class="icongrid">
    {{if .Stt}}<button class="btn icon"{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="dictation sidecar — record audio, copy the transcript"{{end}} data-act="stt">
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v2a7 7 0 0 1-14 0v-2"/><line x1="12" x2="12" y1="19" y2="22"/></svg>
    </button>{{end}}
    {{if .Favorite}}<button class="btn icon" data-favorite="true" data-act="favorite" title="remove from favorites">{{else}}<button class="btn icon" data-act="favorite" title="add to favorites">{{end}}
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M11.525 2.295a.53.53 0 0 1 .95 0l2.31 4.679a2.12 2.12 0 0 0 1.595 1.16l5.166.756a.53.53 0 0 1 .294.904l-3.736 3.638a2.12 2.12 0 0 0-.611 1.878l.882 5.14a.53.53 0 0 1-.771.56l-4.618-2.428a2.12 2.12 0 0 0-1.973 0L6.396 21.01a.53.53 0 0 1-.77-.56l.881-5.139a2.12 2.12 0 0 0-.611-1.879L2.16 9.795a.53.53 0 0 1 .294-.906l5.165-.755a2.12 2.12 0 0 0 1.597-1.16z"/></svg>
    </button>
    <button class="btn icon" title="workspace settings" data-act="settings">
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg>
    </button>
    <button class="btn icon" data-confirm="restart"{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="Restart this workspace"{{end}}>
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"/><path d="M3 3v5h5"/></svg>
    </button>
    <button class="btn icon" data-confirm="stop"{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="Stop this workspace"{{end}}>
      <svg class="ic" viewBox="0 0 24 24" aria-hidden="true"><rect width="18" height="18" x="3" y="3" rx="2" ry="2"/></svg>
    </button>
    </div>
  </div>
  <div class="meta">
    <span class="chip" data-chip="edition" title="{{.Subtitle}}">{{.Label}}</span>
    {{if .Hil}}<span class="chip" data-chip="hil">HIL</span>{{end}}
    {{if .Advanced}}
      {{if .Proxy}}<span class="chip" data-chip="proxy">proxy</span>{{end}}
      {{if .Offline}}<span class="chip" data-chip="offline">offline</span>{{end}}
      {{if .CBMUI}}<span class="chip" data-chip="cbm">CBM</span>{{end}}
      {{if .Websearch}}<span class="chip" data-chip="search">OpenCode Websearch</span>{{end}}
      {{if .Searxng}}<span class="chip" data-chip="search">SearXNG</span>{{end}}
    {{end}}
  </div>
  {{if .Busy}}<div class="busy" data-busy>working — queued behind the running op</div>{{end}}
  {{if .SetupPending}}
  <div class="setup-slot" data-setup-slot>
    <span class="chip" data-chip="setup">skills setup</span>
    <div class="setup-status">{{if .SetupWindow}}Skills setup — interactive session open in a terminal window{{else}}Skills setup — no terminal window available; run the command in your own terminal{{end}}</div>
    {{if not .SetupWindow}}<code class="setup-cmd">{{.SetupCommand}}</code>{{end}}
    <div class="setup-acts">
      <button class="btn ghost" data-act="setup-copy" data-command="{{.SetupCommand}}">Copy manual command</button>
      <button class="btn danger-ghost" data-act="setup-cancel">Cancel setup</button>
    </div>
  </div>
  {{end}}
  {{if .SetupRetry}}<div class="setup-retry"><button class="btn ghost" data-act="setup-retry">Run setup</button></div>{{end}}
  <div class="acts">
    <button class="btn" data-act="web"{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="OpenCode web — fresh pair link in a new tab"{{end}}>Web</button>
    <button class="btn ghost" data-act="opencode" data-advanced-only{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="OpenCode TUI in a host terminal window"{{end}}>OpenCode</button>
    {{if .Pi}}<button class="btn ghost" data-act="pi" data-advanced-only{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="Pi TUI in a host terminal window"{{end}}>Pi</button>{{end}}
    <button class="btn ghost" data-act="console" data-advanced-only{{if .SetupPending}} disabled title="refused — first-run setup session pending"{{else}} title="console session in a host terminal window"{{end}}>Console</button>
  </div>
  <div class="confirms"></div>
  <div class="oplog" data-oplog hidden></div>
</article>
{{end}}

{{define "ws-screen"}}
<div class="ws-screen" id="ws-screen">
  <div class="pagehead">
    <input class="ws-search" data-role="ws-search" type="search" name="q" placeholder="Search workspaces"
           value="{{.Query}}" autocomplete="off"
           hx-get="workspaces" hx-trigger="input changed delay:300ms, search" hx-target="#ws-screen" hx-swap="outerHTML">
  </div>
  {{if .Error}}<p class="form-error" role="alert">{{.Error}}</p>{{end}}
  {{if .Empty}}
  <p class="empty" data-empty="workspaces">No workspaces registered</p>
  {{else}}
  {{if .Favorites}}<h2>Favorite workspaces</h2>
  <div class="grid">
    {{range .Favorites}}{{template "card" .}}{{end}}
  </div>
  {{end}}
  {{if .Registered}}<h2>Registered workspaces</h2>
  <div class="grid">
    {{range .Registered}}{{template "card" .}}{{end}}
  </div>
  {{end}}
  {{end}}
</div>
{{end}}
`))

// handleWorkspacesGET serves GET /workspaces (+?q=, server-side name
// filtering, §9): the whole screen fragment — search head plus grid —
// for the HTMX screen swap.
func (s *Server) handleWorkspacesGET(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	mode := s.displayMode()

	reg := &registry.Registry{Home: s.opts.Home}
	entries, err := reg.AllOrdered()
	errMsg := ""
	if err != nil && err != registry.ErrNotFound {
		errMsg = "registry unreadable — fix ~/.config/oc-sandbox/workspaces.json"
	}
	// MRU order comes straight from the registry (bash sort_by|reverse
	// parity); the ?q= filter keeps it.
	filtered := make([]registry.Workspace, 0, len(entries))
	for _, e := range entries {
		if q == "" || strings.Contains(strings.ToLower(e.Name), strings.ToLower(q)) {
			filtered = append(filtered, e)
		}
	}

	// MRU order comes straight from the registry (bash sort_by|reverse
	// parity); the ?q= filter keeps it. The favorites split (#173) is
	// view-side — favorites lead, the rest follows, both in MRU order.
	favs := make([]cardView, 0, len(filtered))
	rest := make([]cardView, 0, len(filtered))
	for _, e := range filtered {
		if e.Favorite {
			favs = append(favs, s.cardFor(e, mode))
		} else {
			rest = append(rest, s.cardFor(e, mode))
		}
	}
	v := wsScreenView{
		P:          s.pathPrefix(),
		Query:      q,
		Favorites:  favs,
		Registered: rest,
		Empty:      errMsg == "" && len(favs)+len(rest) == 0, // missing registry reads as empty (first-run)
		Error:      errMsg,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := wsTemplate.ExecuteTemplate(w, "ws-screen", v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// cardFor builds one card's view: stored truth straight from the
// registry and sandbox_config.json — Standard hides terminal concepts
// (presets, not pinning); Advanced reveals the stored values.
func (s *Server) cardFor(e registry.Workspace, mode string) cardView {
	c := cardView{
		Name:     e.Name,
		Running:  e.ContainerStatus == "running",
		LastUsed: relativeLastUsed(e.LastUsed, s.now()),
		Advanced: mode == config.DisplayAdvanced,
		Busy:     s.queue.BusyKey(registry.ContainerName(e.ContainerID)),
		Favorite: e.Favorite,
	}
	if c.Busy {
		c.OpID = s.queue.CurrentOpID(registry.ContainerName(e.ContainerID))
	}
	hasSession := s.setups.sessionFor(e.Name) != nil
	cfg, err := s.readSandboxCfg(e.Path)
	if err != nil {
		// Unreadable sandbox_config must not dead-end the card: base
		// tile, no chips — the restart POST refuses with the read
		// error (ADR-0037: the server is the gate).
		return c
	}
	// The first-run setup slot (#161): one setup session per workspace —
	// the pending skills stage renders the slot, a session (running op
	// included) holds the recovery row back.
	if pending, window, command, opID := s.setups.view(e.Name); pending {
		c.SetupPending = true
		c.SetupWindow = window
		c.SetupCommand = command
		if opID != 0 {
			c.OpID = opID // the relay's outcome lines find the card log
		}
	}
	// The derived identity (WP-5): the bundle whose members exactly
	// match the stored set names the chip, else Custom — the member
	// list rides the chip's tooltip; unresolved configs (§10) show
	// Custom naming the reason, the card stays up, nothing destroyed.
	id := setIdentityFor(cfg, s.toolchainsRoot(), cfg.WorkspaceKind)
	c.Label = id.Label
	c.Hue = id.Hue
	c.Subtitle = id.Subtitle
	for _, m := range cfg.ContainerModes {
		switch m {
		case "hil_mode":
			c.Hil = true
		case "offline":
			c.Offline = true
		case "cbm_ui":
			c.CBMUI = true
		}
	}
	c.Proxy = cfg.UseProxy
	c.Websearch = cfg.UseWebsearch // effective booleans: the legacy lazy read rides #228
	c.Searxng = cfg.UseSearxng
	c.Stt = c.Running && cfg.UseStt
	c.Pi = cfg.Resolved && hasPiAgent(cfg.Toolchains) // #218: the Pi button rides the stored set
	c.SetupRetry = !cfg.SetupComplete && !hasSession  // recovery actions reappear (§11)
	return c
}

// displayMode reads the stored display mode per request — a mode switch
// re-renders reactively with no per-workspace state (§6).
func (s *Server) displayMode() string {
	if s.opts.Home == "" {
		return config.DisplayStandard
	}
	gc, err := config.ReadGlobalConfig(s.opts.Home)
	if err != nil {
		return config.DisplayStandard
	}
	return gc.DisplayMode
}

func (s *Server) now() time.Time {
	if s.opts.Now != nil {
		return s.opts.Now()
	}
	return time.Now()
}

// relativeLastUsed renders the registry last_used relative to now:
// minutes/hours/days ago, older dates as the plain date, unset stamps
// as "never used" — never a raw timestamp.
func relativeLastUsed(stamp string, now time.Time) string {
	if strings.TrimSpace(stamp) == "" {
		return "never used"
	}
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil {
		return "a while ago"
	}
	d := now.Sub(t)
	switch {
	case d < 0:
		return "just now"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmtMinutes(int(d.Minutes()))
	case d < 24*time.Hour:
		return fmtHours(int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmtDays(int(d.Hours() / 24))
	default:
		return "on " + t.Format("2006-01-02")
	}
}

func fmtMinutes(m int) string {
	if m == 1 {
		return "1 min ago"
	}
	return strconv.Itoa(m) + " min ago"
}

func fmtHours(h int) string {
	if h == 1 {
		return "1h ago"
	}
	return strconv.Itoa(h) + "h ago"
}

func fmtDays(d int) string {
	if d == 1 {
		return "1d ago"
	}
	return strconv.Itoa(d) + "d ago"
}
