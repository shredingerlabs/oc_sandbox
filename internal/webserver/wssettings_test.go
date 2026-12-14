package webserver

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shredingerlabs/oc-sandbox/internal/catalogs"
	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/providerid"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
	"github.com/shredingerlabs/oc-sandbox/internal/workspacesettings"
)

// --- Workspace Settings screen harness (#157) --------------------------------
//
// newCreateFixture provides the install-layout paths the screen touches
// (Dockerfile edition registry + configure-workspace.sh + runner seam);
// seedWorkspace adds the registry entry + sandbox_config.json.

// seedLegacyConfig writes a sandbox_config.json without the search_mode
// key — the legacy read rule (absent field reads websearch, §6).
func seedLegacyConfig(t *testing.T, root, edition string, modes []string, startOption string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".opencode_config"), 0o755); err != nil {
		t.Fatal(err)
	}
	quote := func(ss []string) string {
		out := make([]string, len(ss))
		for i, s := range ss {
			out[i] = `"` + s + `"`
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	doc := `{
    "container_edition": "` + edition + `",
    "container_modes": ` + quote(modes) + `,
    "start_option": "` + startOption + `",
    "cbm_auto_index": true,
    "cbm_auto_watch": true,
    "ai_provider": "none",
    "workspace_source": "empty",
    "repo_url": "",
    "setup_clone_complete": false,
    "setup_cbm_complete": false,
    "setup_skills_complete": false,
    "setup_complete": false,
    "version": "2.0"
}`
	if err := os.WriteFile(sandboxcfg.Path(root), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// seedToolchainsConfig writes a materialized (toolchains-key)
// sandbox_config.json — the new-world stored shape (spec §10).
func seedToolchainsConfig(t *testing.T, root string, ids, modes []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".opencode_config"), 0o755); err != nil {
		t.Fatal(err)
	}
	quote := func(ss []string) string {
		out := make([]string, len(ss))
		for i, s := range ss {
			out[i] = `"` + s + `"`
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	doc := `{
    "toolchains": ` + quote(ids) + `,
    "container_modes": ` + quote(modes) + `,
    "start_option": "web",
    "cbm_auto_index": true,
    "cbm_auto_watch": true,
    "ai_provider": "none",
    "workspace_source": "empty",
    "repo_url": "",
    "search_mode": "searxng",
    "use_stt": true,
    "setup_clone_complete": false,
    "setup_cbm_complete": false,
    "setup_skills_complete": false,
    "setup_complete": false,
    "version": "2.0"
}`
	if err := os.WriteFile(sandboxcfg.Path(root), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// postVals posts a multi-value form payload — the toolchains checkbox
// list posts one value per checked box under the shared name.
func postVals(t *testing.T, target string, vals url.Values) *http.Response {
	t.Helper()
	resp, err := http.PostForm(target, vals)
	if err != nil {
		t.Fatalf("POST %s: %v", target, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// seedToolchainRecipes writes minimal valid recipes for the given ids —
// a bundle derives only when every member has a valid recipe (discovery
// is live per render).
func seedToolchainRecipes(t *testing.T, home string, ids ...string) {
	t.Helper()
	dir := filepath.Join(tcRootOf(home), "recipes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := os.WriteFile(filepath.Join(dir, id+".Dockerfile"), []byte("RUN apt-get install -y curl\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The Workspace Settings screen in Standard (default): Standard rows
// only — AI-Provider, VCS Tracking, the Modes row with the dictation
// switch (ADR-0036 amendment; proxy/offline/CBM-UI/HIL stay hidden
// per-switch), remove-from-list behind the red confirm, the first-run
// setup retry link — plus the workspace selector dropdown (letter-tinted)
// and the next-start note. The remaining Advanced rows are absent from
// the markup (the matrix hides them server-side — Standard never
// re-imposes them).
func TestWsSettingsScreenStandard(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-screen="ws-settings"`,
		`data-ws="alpha"`,
		`data-role="ws-selector"`,                 // menu-entry workspace selector dropdown
		`apply on <b>next start</b>`,              // the next-start note
		`data-row="provider"`,                     // Standard row: AI-Provider
		`data-row="vcs"`,                          // Standard row: VCS Tracking
		`Workspace › AI-Provider`,                 // provider field-hint pointer to the catalog home (#227)
		`Workspace › VCS Tracker`,                 // VCS field-hint pointer to the catalog home (#227)
		`data-row="addons"`,                       // Standard row: the Add Ons row with the dictation switch
		`name="use_stt"`,                          // …the dictation switch (ADR-0036 amendment)
		`OpenCode built-in — not available in Pi`, // the OpenCode Websearch hint (ADR 0049)
		`data-act="setup-retry"`,                  // first-run setup recovery (#161 link)
		`remove-from-list`,                        // remove targets the §9 route
		`data-confirm-title="Remove alpha from the workspace list?"`, // red confirm
		`presets, see Advanced`, // §6 helper wording
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Standard settings screen missing %q:\n%s", want, doc)
		}
	}
	for _, hidden := range []string{
		`data-row="edition"`, `data-row="start_option"`,
		`data-row="modes"`, // Modes (proxy/offline/CBM-UI/HIL) is Advanced-only
		`name="offline"`, `name="cbm_ui"`, `name="hil"`,
		`name="proxy"`,
		`name="use_websearch"`, `name="use_searxng"`, `name="use_context7"`, // hidden Add Ons members
	} {
		if strings.Contains(doc, hidden) {
			t.Fatalf("Standard must hide the Advanced row %s (matrix §6):\n%s", hidden, doc)
		}
	}
}

// The dictation switch (#167): inside the Modes row (as in the wizard),
// mirroring the proxy switch — the use_stt checkbox with the
// use_stt_present sentinel after the <i> track (the .switch :checked + i
// adjacency rule), the checked state read from the stored truth (absent
// use_stt — pre-feature workspaces — reads OFF).
func TestWsSettingsScreenSttRow(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `>dictation<`) {
		t.Fatalf("Advanced settings screen missing the dictation switch:\n%s", doc)
	}
	if !strings.Contains(doc, `name="use_stt" value="on" checked`) {
		t.Fatalf("stored use_stt true must read ON in Advanced:\n%s", doc)
	}
	if err := sandboxcfg.PatchBool(fx.home, sandboxcfg.Path(root), "use_stt", false); err != nil {
		t.Fatal(err)
	}
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `name="use_stt" value="on" checked`) {
		t.Fatalf("use_stt false (pre-feature workspace) must read OFF:\n%s", doc)
	}
	if err := sandboxcfg.PatchBool(fx.home, sandboxcfg.Path(root), "use_stt", true); err != nil {
		t.Fatal(err)
	}
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`>dictation<`,
		`name="use_stt" value="on" checked><i></i>`, // checkbox ↔ track adjacency
		`name="use_stt_present"`,                    // the deactivation sentinel
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Advanced settings screen missing %q:\n%s", want, doc)
		}
	}
}

// The same screen in Advanced reveals every stored option — the stored
// sandbox_config.json is the single truth, revealed as stored (§6).
// The ADR-0050 grouped multi-select: the shared renderer's fixed heading
// order, nesting, Custom-recipes fallback (stored ids discovery no longer
// knows ride it with their reason).
func TestWsSettingsScreenGroupedUnits(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	root := rootOf(t, fx.home, "alpha")
	seedToolchainsConfig(t, root, []string{"cpp", "my-tool", "ghost"}, nil)
	overlayCategories(t, fx)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	sw := strings.Index(doc, ">Software toolchains<")
	br := strings.Index(doc, ">Browser automation<")
	cu := strings.Index(doc, ">Custom recipes<")
	if sw < 0 || br < 0 || cu < 0 || !(sw < br && br < cu) {
		t.Fatalf("heading order wrong: software=%d browser=%d custom=%d", sw, br, cu)
	}
	cpp := strings.Index(doc, `name="toolchains" value="cpp" checked`)
	if !(sw < cpp && cpp < br) {
		t.Fatalf("cpp checkbox must ride the Software group (software=%d cpp=%d browser=%d)", sw, cpp, br)
	}
	mt := strings.Index(doc, `name="toolchains" value="my-tool" checked`)
	if !(cu < mt) {
		t.Fatalf("my-tool checkbox must ride the Custom-recipes group (custom=%d my-tool=%d)", cu, mt)
	}
	// the stored id discovery no longer knows renders with its reason
	ghost := strings.Index(doc, `name="toolchains" value="ghost" checked`)
	miss := strings.Index(doc[ghost:], "recipe missing")
	if ghost < 0 || miss < 0 {
		t.Fatalf("ghost must render in the Custom group with its reason (ghost=%d reason-offset=%d)", ghost, miss)
	}
	// the selection machinery is unchanged
	if !strings.Contains(doc, `data-role="tc-count">3 of 26 selected<`) {
		t.Error("count header must read 3 of 26 selected")
	}
}

func TestWsSettingsScreenAdvanced(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", []string{"hil_mode"})
	root := rootOf(t, fx.home, "alpha")
	if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "start_option", "opencode"); err != nil {
		t.Fatal(err)
	}
	if err := sandboxcfg.PatchBool(fx.home, sandboxcfg.Path(root), "use_proxy", true); err != nil {
		t.Fatal(err)
	}
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-row="edition"`,                     // switchable, next-start apply
		`data-role="settings-bundles"`,           // the bundle chip row
		`data-role="settings-units"`,             // the toolchain multi-select
		`data-row="modes"`,                       // the one-line Modes row (proxy/offline/CBM-UI/HIL)
		`data-row="addons"`,                      // the Add Ons row directly after Modes (ADR 0049)
		`>OpenCode Websearch<`,                   // the display rename (stored value stays "websearch")
		`>SearXNG<`, `>Context7<`, `>dictation<`, // the four switches
		`data-bundle="swdev" aria-pressed="true"`, // derived bundle (exact member match)
		`name="toolchains" value="cpp" checked`,   // the multi-select prefilled from the stored set
		`name="toolchains" value="rust" checked`,
		`name="toolchains" value="java" checked`,
		`name="toolchains" value="go" checked`,
		`name="proxy" value="yes" checked`,       // stored proxy checked
		`name="use_searxng" value="on" checked`,  // the legacy searxng mode reads the SearXNG switch ON
		`name="use_context7" value="on" checked`, // absent use_context7 reads ON
		`name="hil" value="on" checked`,          // hil_mode recorded in modes
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Advanced settings screen missing %q:\n%s", want, doc)
		}
	}
	// The legacy searxng mode derives the websearch switch OFF, and the
	// retired triad is gone.
	if strings.Contains(doc, `name="use_websearch" value="on" checked`) ||
		strings.Contains(doc, `data-row="search_mode"`) || strings.Contains(doc, `name="search_mode"`) {
		t.Fatalf("retired search_mode triad must not render; legacy websearch derivation wrong:\n%s", doc)
	}
	// The edition-name chip payload is gone — the posted truth is the
	// toolchain-id multi-select (WP-4).
	if strings.Contains(doc, `name="edition"`) || strings.Contains(doc, `data-ed="swdev"`) {
		t.Fatalf("the legacy edition chips must be re-keyed to the toolchain multi-select:\n%s", doc)
	}
	// Q4a: the start_option row is retired (no radio anywhere).
	if strings.Contains(doc, `data-row="start_option"`) || strings.Contains(doc, `name="start_option"`) {
		t.Fatal("the start_option radio is retired — cards own the variant access now")
	}
}

// The switch CSS keys the track state on adjacency
// (.switch input:checked + i, main.css): any element rendered between
// the checkbox and the <i> track freezes the switch visually — the
// proxy_present sentinel (the deactivation fix) must ride after the
// track, not between checkbox and track.
func TestWsSettingsProxySwitchTrackAdjacent(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	if err := sandboxcfg.PatchBool(fx.home, sandboxcfg.Path(root), "use_proxy", true); err != nil {
		t.Fatal(err)
	}
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `name="proxy" value="yes" checked><i></i>`) {
		t.Fatalf("proxy checkbox and <i> track not adjacent — the :checked + i rule is broken:\n%s", doc)
	}
	if !strings.Contains(doc, `name="proxy_present"`) {
		t.Fatal("proxy_present sentinel missing — unchecked proxy would re-impose on save")
	}
}

// The legacy read rule stays intact (§6 + ADR 0049): an absent search_mode
// key reads websearch — the OpenCode Websearch switch renders selected, the
// SearXNG switch does not — the screen never guesses searxng from a
// preset, only from stored truth.
func TestWsSettingsScreenLegacySearchModeReadsWebsearch(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedLegacyConfig(t, root, "swdev", nil, "web")
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `name="use_websearch" value="on" checked`) {
		t.Fatalf("absent search_mode must read websearch:\n%s", doc)
	}
	if strings.Contains(doc, `name="use_searxng" value="on" checked`) {
		t.Fatalf("absent search_mode must not read searxng:\n%s", doc)
	}
}

// The selector: every registered workspace lists, the edited one is
// preselected, running state is shown, and the menu entry
// (GET /workspace-settings) jumps in with the most recent workspace
// preselected (§7).
func TestWsSettingsSelectorPreselect(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedWorkspace(t, fx.home, "beta", "web", nil)
	root := rootOf(t, fx.home, "beta")
	reg := &registry.Registry{Home: fx.home}
	if err := reg.UpdateStatus(root, "running"); err != nil {
		t.Fatal(err)
	}

	doc := body(t, get(t, fx.s.URL()+"workspaces/beta/settings"))
	if !strings.Contains(doc, `data-ws="beta"`) || !strings.Contains(doc, `value="alpha"`) {
		t.Fatalf("selector must list every workspace:\n%s", doc)
	}
	if !strings.Contains(doc, `selected value="beta"`) && !strings.Contains(doc, `value="beta" selected`) {
		t.Fatalf("beta must be preselected:\n%s", doc)
	}
	if !strings.Contains(doc, "running") {
		t.Fatalf("running state must show:\n%s", doc)
	}

	// Menu entry: no name — the first (MRU) registry entry jumps in
	// preselected (§7).
	mru, _ := reg.AllOrdered()
	menu := body(t, get(t, fx.s.URL()+"workspace-settings"))
	if !strings.Contains(menu, `data-screen="ws-settings"`) ||
		!strings.Contains(menu, `data-ws="`+mru[0].Name+`"`) {
		t.Fatalf("menu entry must preselect the first (MRU) workspace %s:\n%s", mru[0].Name, menu)
	}
}

// Unknown workspace names refuse with 404 (registry name is the URL
// identity, §9); an empty registry renders the menu entry as the
// explicit empty state, never a dead end.
func TestWsSettingsUnknownWorkspaceAndEmpty(t *testing.T) {
	fx := newCreateFixture(t, nil)
	resp := get(t, fx.s.URL()+"workspaces/ghost/settings")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown workspace: status = %d, want 404", resp.StatusCode)
	}
	empty := body(t, get(t, fx.s.URL()+"workspace-settings"))
	if !strings.Contains(empty, "No workspaces registered") {
		t.Fatalf("empty registry must render the empty state:\n%s", empty)
	}
}

// --- POST /workspaces/{name}/settings (§9: next-start apply) ------------------

// The settings POST persists the next-start values into the stored
// sandbox_config.json — the single truth — as one atomic write. Fields
// the form does not carry stay untouched: a running container is never
// reconfigured, and Standard-hidden rows are never re-imposed.
func TestWsSettingsPostPersistsNextStart(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	resp := postVals(t, fx.s.URL()+"workspaces/alpha/settings", url.Values{
		"toolchains_present":    {"1"},
		"toolchains":            {"go", "usb", "arm-embedded", "arduino", "platformio", "micropython", "picoscope", "pyvisa"},
		"proxy":                 {"yes"},
		"use_websearch_present": {"1"}, // rendered, unchecked → the toggle flips off
		"use_searxng_present":   {"1"}, // rendered, unchecked → the toggle flips off
		"modes_present":         {"1"},
		"offline":               {"on"},
		"hil":                   {"on"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	// The start_option radio is retired (ADR-0033): the stored value
	// keeps its legacy shape and the write must not touch it. The posted
	// toolchain ids materialize canonically sorted (ADR 0042). The save
	// materializes the add-on booleans (both search toggles off is the
	// former none; the absent context7 sentinel keeps the stored ON) and
	// drops the retired search_mode key (#233).
	if !slices.Equal(cfg.Toolchains, []string{"arduino", "arm-embedded", "go", "micropython", "picoscope", "platformio", "pyvisa", "usb"}) ||
		!cfg.ToolchainsStored ||
		cfg.StartOption != "web" ||
		!cfg.UseProxy || cfg.UseWebsearch || cfg.UseSearxng || !cfg.UseContext7 {
		t.Fatalf("next-start values not persisted: %+v", cfg)
	}
	raw, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"search_mode"`) {
		t.Fatalf("the save must drop the retired search_mode key:\n%s", raw)
	}
	if len(cfg.ContainerModes) != 2 || cfg.ContainerModes[0] != "offline" || cfg.ContainerModes[1] != "hil_mode" {
		t.Fatalf("modes not persisted: %v", cfg.ContainerModes)
	}
}

// An unchecked checkbox posts nothing: deactivating the proxy (the row
// rendered, proxy_present, no proxy field) persists use_proxy=false —
// the stored truth is never silently re-imposed. A form without the
// proxy row (Standard-hidden) keeps the stored value.
func TestWsSettingsPostProxyUnchecked(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})
	// Enable first: the fixture seeds the legacy searxng mode, so the
	// SearXNG toggle flips off (rendered sentinel, unchecked) — proxy
	// needs searxng off, ADR-0026.
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"proxy": "yes", "use_searxng_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable: status = %d, want 200", resp.StatusCode)
	}
	// The proxy row rendered but the checkbox is unchecked → off.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"proxy_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable: status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseProxy {
		t.Fatalf("unchecked checkbox must persist use_proxy=false: %+v", cfg)
	}
	// Enable again, then a Standard-shaped post (no proxy row at all)
	// keeps the stored value — Standard hides, never re-imposes.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"proxy": "yes", "use_searxng_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-enable: status = %d, want 200", resp.StatusCode)
	}
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty post: status = %d, want 200", resp.StatusCode)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseProxy {
		t.Fatalf("absent proxy row must keep the stored use_proxy: %+v", cfg)
	}
}

// The dictation toggle's POST merge (#167): the same deactivation
// pattern as the proxy row — when the row rendered (use_stt_present),
// an unchecked checkbox persists use_stt=false; an absent row (Standard
// mode) keeps the stored truth. use_stt + offline is a silent SKIP at
// start time, never a refusal (no ADR-0026 exit for it anywhere).
func TestWsSettingsPostSttMerge(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	// The stored truth (use_stt true) survives a post that carries no
	// use_stt fields at all (an absent row never re-imposes).
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"use_websearch": "on", "use_websearch_present": "1", // the SearXNG toggle flips off with it — later posts stay legal
		"use_searxng_present": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("no-stt post: status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseStt {
		t.Fatalf("absent use_stt row must keep the seeded true: %+v", cfg)
	}

	// The row rendered but the checkbox is unchecked → off.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"use_stt_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable: status = %d, want 200", resp.StatusCode)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseStt {
		t.Fatalf("unchecked use_stt must persist false: %+v", cfg)
	}

	// Re-enable with the checked post.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"use_stt": "on", "use_stt_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable: status = %d, want 200", resp.StatusCode)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseStt {
		t.Fatalf("checked use_stt must persist true: %+v", cfg)
	}

	// Offline + dictation stages together (silent skip, not an error —
	// start.sh leaves the member out under --offline).
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"use_stt": "on", "use_stt_present": "1",
		"modes_present": "1", "offline": "on",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("offline+stt: status = %d, want 200", resp.StatusCode)
	}
	if doc := body(t, resp); strings.Contains(doc, `role="alert"`) {
		t.Fatalf("offline+stt must not refuse:\n%s", doc)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseStt || !slices.Contains(cfg.ContainerModes, "offline") {
		t.Fatalf("offline+stt must persist both: %+v", cfg)
	}

	// Standard display mode persists too (ADR-0036 amendment): the row
	// renders in Standard, so its POST carries the switch — on from the
	// stored true, then off from an unchecked post.
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "standard"})
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"use_stt_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("standard disable: status = %d, want 200", resp.StatusCode)
	}
	if cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home)); err != nil || cfg.UseStt {
		t.Fatalf("standard-mode unchecked use_stt must persist false: %+v err %v", cfg, err)
	}
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{"use_stt": "on", "use_stt_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("standard enable: status = %d, want 200", resp.StatusCode)
	}
	if cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home)); err != nil || !cfg.UseStt {
		t.Fatalf("standard-mode checked use_stt must persist true: %+v err %v", cfg, err)
	}
}

// Validation refuses what start.sh would hard-exit on (ADR-0026):
// searxng + proxy, searxng + offline, offline + cbm_ui — nothing is
// written on a refusal. Both search toggles on is legal (parallel
// search), and both-off + proxy is legal (no-search proxy workspaces).
// An unknown edition is refused too.
func TestWsSettingsPostValidation(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	before, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	for name, form := range map[string]map[string]string{
		"searxng+proxy":   {"use_searxng": "on", "use_searxng_present": "1", "proxy": "yes"},
		"searxng+offline": {"use_searxng": "on", "use_searxng_present": "1", "modes_present": "1", "offline": "on"},
		"offline+cbm":     {"modes_present": "1", "offline": "on", "cbm_ui": "on"},
		"bad-toolchain":   {"toolchains_present": "1", "toolchains": "ghost"},
	} {
		resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", form)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status = %d, want 200 (fragment re-render)", name, resp.StatusCode)
		}
		doc := body(t, resp)
		if !strings.Contains(doc, `role="alert"`) {
			t.Fatalf("%s: refusal must render the form error:\n%s", name, doc)
		}
		if name == "bad-toolchain" {
			if !strings.Contains(doc, "unknown toolchain") || !strings.Contains(doc, "choose a listed one") {
				t.Fatalf("bad-toolchain refusal must name the toolchain-id rule:\n%s", doc)
			}
		}
	}
	after, _ := os.ReadFile(sandboxcfg.Path(root))
	if string(after) != string(before) {
		t.Fatalf("refused POST rewrote sandbox_config.json:\n%s", after)
	}

	// Both search toggles on is a legal save (parallel search, ADR 0049).
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"use_websearch": "on", "use_websearch_present": "1",
		"use_searxng": "on", "use_searxng_present": "1",
	})
	if doc := body(t, resp); strings.Contains(doc, `role="alert"`) {
		t.Fatalf("both search toggles on must not refuse:\n%s", doc)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseWebsearch || !cfg.UseSearxng {
		t.Fatalf("parallel-search save must persist both toggles: %+v", cfg)
	}

	// Both off + proxy is legal (no-search workspaces keep the proxy).
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"proxy": "yes", "use_websearch_present": "1", "use_searxng_present": "1",
	})
	if doc := body(t, resp); strings.Contains(doc, `role="alert"`) {
		t.Fatalf("both-off + proxy must not refuse:\n%s", doc)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseWebsearch || cfg.UseSearxng || !cfg.UseProxy {
		t.Fatalf("both-off + proxy save must persist: %+v", cfg)
	}
}

// Cross-editing Standard↔Advanced in either order just works (§6,
// asserted): an Advanced edit stays sticky when Standard rows are edited
// afterwards — a Standard-mode settings write (rows hidden) touches
// nothing, and the next Advanced edit starts from the stored truth.
func TestWsSettingsCrossEditStickiness(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	// Advanced edit: both search toggles off, proxy on.
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"use_websearch_present": "1", "use_searxng_present": "1", "proxy": "yes",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("advanced edit: status = %d", resp.StatusCode)
	}

	// Standard mode: the settings rows are hidden, so the screen renders
	// no settings form — a re-render (any GET) never re-imposes.
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "standard"})
	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `hx-post="`) && strings.Contains(doc, "/settings") &&
		strings.Contains(doc, `data-row="edition"`) {
		t.Fatalf("Standard must render no settings rows:\n%s", doc)
	}

	// The stored truth survives the mode switch untouched.
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseProxy != true || cfg.UseWebsearch || cfg.UseSearxng || !cfg.UseContext7 ||
		!slices.Equal(cfg.Toolchains, []string{"cpp", "go", "java", "rust"}) {
		t.Fatalf("mode switch disturbed the stored truth: %+v", cfg)
	}

	// Advanced again: the previous edits are sticky, a new edit applies
	// on top of them (the retired start_option row proves the merge: a
	// POST without it keeps the stored truth).
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `name="use_searxng" value="on" checked`) ||
		!strings.Contains(doc, `name="proxy" value="yes" checked`) {
		t.Fatalf("Advanced edits of Standard-hidden options must stay sticky:\n%s", doc)
	}
	resp = postVals(t, fx.s.URL()+"workspaces/alpha/settings", url.Values{
		"toolchains_present": {"1"},
		"toolchains":         {"go", "usb", "arm-embedded", "arduino", "platformio", "micropython", "picoscope", "pyvisa"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second advanced edit: status = %d", resp.StatusCode)
	}
	cfg, err = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Toolchains, []string{"arduino", "arm-embedded", "go", "micropython", "picoscope", "platformio", "pyvisa", "usb"}) ||
		!cfg.UseProxy || cfg.UseStt != true {
		t.Fatalf("second edit lost the first edit's values: %+v", cfg)
	}
}

// Confirm-gated writes refuse while an op is queued or running (§9):
// the settings POST answers with the busy refusal, the stored file stays
// untouched.
func TestWsSettingsPostBusyRefusal(t *testing.T) {
	home := t.TempDir()
	root := seedWorkspace(t, home, "alpha", "swdev", nil)
	release := make(chan struct{})
	fake := &cmdrun.Fake{Script: func(name string, args []string) (string, error) {
		if name == "bash" {
			<-release
		}
		return "", nil
	}}
	s := startServerWith(t, home, fake)
	postForm(t, s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	postMap(t, s.URL()+"workspaces/alpha/start", nil)
	waitForBusyCard(t, s, "alpha")

	before, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	resp := postForm(t, s.URL()+"workspaces/alpha/settings", map[string]string{"use_context7_present": "1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("busy refusal: status = %d, want 200 (fragment re-render)", resp.StatusCode)
	}
	if doc := body(t, resp); !strings.Contains(doc, "queued or running") {
		t.Fatalf("busy refusal must render the busy notice:\n%s", doc)
	}
	after, _ := os.ReadFile(sandboxcfg.Path(root))
	if string(after) != string(before) {
		t.Fatalf("busy refusal rewrote sandbox_config.json")
	}
	close(release)
}

// --- POST /workspaces/{name}/vcs-credentials (§9: kind, host, token, replace) --

// The VCS save runs the configure-workspace.sh vcs-credentials step in
// the exact TUI argument vector (ADR-0007) as one queued op and mirrors
// the tracker into the stored vcs_tracking (the Standard row's write).
func TestWsVCSCredentialsSave(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "credential written\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{
		"kind": "gitlab_self", "host": "git.example.com", "token": "t0k", "replace": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)

	// The script vector mirrors the TUI's vcsCredArgs — a fresh write
	// (no stored credentials) needs no --replace.
	want := []string{"vcs-credentials", "gitlab", root, "--token", "t0k", "--host", "git.example.com"}
	var cred bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name != "bash" || len(c.Args) < 3 {
			continue
		}
		if strings.HasSuffix(c.Args[0], "configure-workspace.sh") && slices.Equal(c.Args[1:], want) {
			cred = true
		}
	}
	if !cred {
		t.Fatalf("vcs-credentials script vector wrong:\n%v", fx.fake.Snapshot())
	}

	// The tracker persists as the stored vcs_tracking label.
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VCSTracking != "own GitLab" {
		t.Fatalf("vcs_tracking = %q, want own GitLab", cfg.VCSTracking)
	}
}

// First save without stored credentials writes the credential without
// --replace (the confirm gates only an overwrite); kind none unlinks —
// the tracker persists "none", no script runs.
func TestWsVCSCredentialsFreshAndNone(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "credential written\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{
		"kind": "github", "token": "ghtok", "replace": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fresh save: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	cfg, _ := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if cfg.VCSTracking != "github.com" {
		t.Fatalf("vcs_tracking = %q, want github.com", cfg.VCSTracking)
	}
	// github never takes --replace (the script refuses it).
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && slices.Contains(c.Args, "--replace") {
			t.Fatalf("github save must not pass --replace: %v", c.Args)
		}
	}

	// none: tracker unlinked, no script call.
	postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{"kind": "none"})
	waitForNoOp(t, fx)
	cfg, _ = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if cfg.VCSTracking != "none" {
		t.Fatalf("vcs_tracking = %q, want none", cfg.VCSTracking)
	}
	nBefore := len(fx.fake.Snapshot())
	postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{"kind": "none"})
	waitForNoOp(t, fx)
	if len(fx.fake.Snapshot()) != nBefore {
		t.Fatal("none must not run the script")
	}
}

// The replace-credentials confirm gates the credential write (§9): with
// stored credentials and replace unset, the save keeps the credentials —
// the tracker still moves, the script does not run; with replace=1 the
// confirm-gated write runs with --replace.
func TestWsVCSCredentialsReplaceGate(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "credential written\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	// Stored credentials: the tracker's host file exists.
	if err := os.MkdirAll(filepath.Join(root, ".git_local", "glab-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git_local", "glab-cli", "config.yml"), []byte("x: y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "vcs_tracking", "own GitLab"); err != nil {
		t.Fatal(err)
	}

	// Screen renders the replace confirm on Save and the Keep option.
	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-confirm-title="Replace credentials?"`) ||
		!strings.Contains(doc, `name="replace" value="keep"`) {
		t.Fatalf("existing credentials must arm the confirm + keep option:\n%s", doc)
	}

	// replace unset: tracker moves, credentials kept (no script run).
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{
		"kind": "gitlab_self", "host": "git.example.com", "token": "t0k", "replace": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("keep save: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" {
			t.Fatalf("keep must not write credentials: %v", c.Args)
		}
	}
	cfg, _ := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if cfg.VCSTracking != "own GitLab" {
		t.Fatalf("vcs_tracking = %q", cfg.VCSTracking)
	}

	// replace=1 (the confirm's OK): the write runs with --replace.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{
		"kind": "gitlab_self", "host": "git.example.com", "token": "t0k", "replace": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replace save: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	want := []string{"vcs-credentials", "gitlab", root, "--token", "t0k", "--host", "git.example.com", "--replace"}
	var ran bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && len(c.Args) > 1 && slices.Equal(c.Args[1:], want) {
			ran = true
		}
	}
	if !ran {
		t.Fatalf("replace=1 must write the credentials with --replace:\n%v", fx.fake.Snapshot())
	}
}

// Validation: a token is required for a fresh non-none tracker write,
// the host for own GitLab (bare hostname), unknown kinds — the retired
// "other" included unless the workspace is grandfathered on it
// (ADR-0038) — are refused — the fragment re-renders with the error,
// nothing runs.
func TestWsVCSCredentialsValidation(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	for name, form := range map[string]map[string]string{
		"token-required": {"kind": "github", "token": ""},
		"host-required":  {"kind": "gitlab_self", "host": "", "token": "t"},
		"bad-host":       {"kind": "gitlab_self", "host": "not a host", "token": "t"},
		"bad-kind":       {"kind": "ftp", "token": "t"},
		"retired-other":  {"kind": "other", "host": "git.example.com", "token": "t"},
	} {
		resp := postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", form)
		if doc := body(t, resp); !strings.Contains(doc, `role="alert"`) {
			t.Fatalf("%s: refusal must render the form error:\n%s", name, doc)
		}
	}
	waitForNoOp(t, fx)
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" {
			t.Fatalf("refused save must not run the script: %v", c.Args)
		}
	}
	cfg, _ := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if cfg.VCSTracking != "none" {
		t.Fatalf("refused save must not move vcs_tracking: %q", cfg.VCSTracking)
	}
}

// Grandfathered "others" workspaces (ADR-0038): the stored tracker keeps
// its paste-only re-login — kind "other" writes through the retained
// custom writer — while the kind stays refused for every other
// workspace and the screen appends the retired option only while it is
// the stored value.
func TestWsVCSCredentialsGrandfatheredOther(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "vcs_tracking", "others"); err != nil {
		t.Fatal(err)
	}

	// The screen appends the retired kind's option and shows the Host
	// field for the stored value.
	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `value="other" selected`) {
		t.Fatalf("stored others must preselect the grandfathered kind:\n%s", doc)
	}
	if !strings.Contains(doc, `data-field="host">Host`) {
		t.Fatalf("stored others must render the Host field visible:\n%s", doc)
	}

	// Paste re-login writes through the retained custom writer (no
	// --replace: the workspace holds no prior credential file, so the
	// write is a plain install).
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/vcs-credentials", map[string]string{
		"kind": "other", "host": "git.example.com", "token": "t0k", "replace": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("grandfathered write: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	want := []string{"vcs-credentials", "custom", root, "--token", "t0k", "--host", "git.example.com"}
	var ran bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && len(c.Args) > 1 && slices.Equal(c.Args[1:], want) {
			ran = true
		}
	}
	if !ran {
		t.Fatalf("grandfathered write must run the custom writer:\n%v", fx.fake.Snapshot())
	}
	cfg, _ := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if cfg.VCSTracking != "others" {
		t.Fatalf("vcs_tracking = %q, want others", cfg.VCSTracking)
	}
}

// waitForNoOp polls (bounded) until the workspace's queue drains — the
// op completion signal for the config/credential writes.
func waitForNoOp(t *testing.T, fx createFixture) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !fx.s.Busy() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("op never drained")
}

// A failing add must be visible: the async configure steps stream their
// output into the screen's log pane (keyed by data-op, the same
// attribute the shell reads — data-op-id never matched it), and the
// failure text persists as the screen's refusal after the op drains
// (the TUI pane's aiErr path, #110). A silent failure reads exactly
// like "the added provider does not show up".
func TestWsProvidersAddFailureSurfaces(t *testing.T) {
	fail := true
	var root string
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name != "bash" || len(args) < 2 || !strings.HasSuffix(args[0], "configure-workspace.sh") {
			return "", nil
		}
		if fail {
			return "mkdir: cannot create directory '/ws/.opencode_data': Permission denied\n", errors.New("exit status 1")
		}
		// The success path lands the credential + section on disk (the
		// externally visible outcome the entry list reads back).
		id, pName, endpoint, tok := "", "", "", ""
		for i, a := range args {
			switch a {
			case "--name":
				pName = args[i+1]
				id = providerid.Slug(pName)
			case "--endpoint":
				endpoint = args[i+1]
			case "--token":
				tok = args[i+1]
			}
		}
		if args[1] == "ai-provider" && tok != "" {
			credDir := filepath.Join(root, ".opencode_data", "credentials")
			if err := os.MkdirAll(credDir, 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(credDir, id), []byte(tok), 0o644); err != nil {
				return "", err
			}
		}
		if args[1] == "opencode-config" {
			seedProviderEntry(t, root, id, pName, endpoint, "")
		}
		return "provider configured\n", nil
	})
	root = seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "GWDG SAIA", "endpoint": "https://chat.gwdg.de/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `form-error" role="alert">mkdir: cannot create directory`) {
		t.Fatalf("the failed add must render its cause as the screen refusal:\n%s", doc)
	}
	if strings.Contains(doc, `data-entry="gwdg-saia"`) {
		t.Fatal("nothing was written — the entry must not render")
	}

	// The next attempt supersedes the old failure: a successful add
	// clears the refusal and renders the entry.
	fail = false
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "GWDG SAIA", "endpoint": "https://chat.gwdg.de/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retry status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `form-error" role="alert">mkdir`) {
		t.Fatalf("a successful add must clear the previous failure:\n%s", doc)
	}
	if !strings.Contains(doc, `data-entry="gwdg-saia"`) {
		t.Fatalf("the retried entry must render:\n%s", doc)
	}
}

// While a configure op runs, the settings screen's log pane carries the
// data-op attribute the shell's line streaming matches (the busy card
// and the create pane use data-op-id; the [data-role="log"] panes use
// data-op — uninstall, images and settings alike).
func TestWsSettingsLogPaneCarriesOpAttr(t *testing.T) {
	release := make(chan struct{})
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 0 && strings.HasSuffix(args[0], "configure-workspace.sh") {
			<-release
		}
		return "", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	_ = root

	postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "GWDG SAIA", "endpoint": "https://chat.gwdg.de/v1", "token": "tok123",
	})
	defer close(release)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
		if strings.Contains(doc, `data-role="log" data-op="`) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the running configure op never rendered its keyed log pane")
}

// --- POST /workspaces/{name}/providers (§9: add|edit|remove) -------------------

// seedProviderEntry writes one stored provider entry: the opencode.json
// v2 section plus its credential file (ADR 0025).
func seedProviderEntry(t *testing.T, root, id, name, endpoint, token string) {
	t.Helper()
	dir := filepath.Join(root, ".opencode_config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := `{"providers": {"` + id + `": {"name": "` + name + `", "settings": {"baseURL": "` + endpoint + `"}}}}`
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if token != "" {
		credDir := filepath.Join(root, ".opencode_data", "credentials")
		if err := os.MkdirAll(credDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(credDir, id), []byte(token), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The add flow writes the provider exactly as the TUI does — ai-provider
// (token) + opencode-config (merge) — and the entry list renders from
// the stored files once the op drained.
func TestWsProvidersAddFresh(t *testing.T) {
	var root string
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name != "bash" || len(args) < 3 || root == "" {
			return "", nil
		}
		switch args[1] {
		case "ai-provider": // the credential file lands on disk
			id, tok := "", ""
			for i, a := range args {
				if a == "--name" {
					id = providerid.Slug(args[i+1])
				}
				if a == "--token" {
					tok = args[i+1]
				}
			}
			credDir := filepath.Join(root, ".opencode_data", "credentials")
			if err := os.MkdirAll(credDir, 0o755); err != nil {
				return "", err
			}
			if err := os.WriteFile(filepath.Join(credDir, id), []byte(tok), 0o644); err != nil {
				return "", err
			}
		case "opencode-config": // the opencode.json section lands on disk
			id, pName, endpoint := "", "", ""
			for i, a := range args {
				switch a {
				case "--id":
					id = args[i+1]
				case "--name":
					pName = args[i+1]
				case "--endpoint":
					endpoint = args[i+1]
				}
			}
			seedProviderEntry(t, root, id, pName, endpoint, "")
		}
		return "provider configured\n", nil
	})
	root = seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "GWDG SAIA", "endpoint": "https://chat.gwdg.de/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)

	var steps [][]string
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") {
			steps = append(steps, c.Args[1:])
		}
	}
	if len(steps) != 2 ||
		!slices.Equal(steps[0], []string{"ai-provider", root, "--name", "GWDG SAIA", "--endpoint", "https://chat.gwdg.de/v1", "--token", "tok123"}) ||
		!slices.Equal(steps[1], []string{"opencode-config", root, "--id", "gwdg-saia", "--name", "GWDG SAIA", "--endpoint", "https://chat.gwdg.de/v1"}) {
		t.Fatalf("provider add vectors wrong:\n%v", steps)
	}

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-entry="gwdg-saia"`) {
		t.Fatalf("entry list must render from the stored files:\n%s", doc)
	}
}

// The Pi mirror re-seed (#219): provider add/edit/remove on a Pi
// workspace (pi-agent in the stored set) appends one configure-workspace.sh
// pi-config step — the mirror tracks the OpenCode side. The step's
// failure never fails the provider change (the seeder retries on the
// next container start). A non-Pi workspace runs no Pi step (the
// vectors above stay exactly as pinned).
func TestWsProvidersPostSeedsPiMirror(t *testing.T) {
	seedPi := func(t *testing.T, fx createFixture, root string) {
		t.Helper()
		seedToolchainsConfig(t, root, []string{"pi-agent"}, nil)
		seedProviderEntry(t, root, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")
	}

	// add: ai-provider → opencode-config → pi-config.
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedPi(t, fx, root)
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "Solo", "endpoint": "https://x/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)
	var steps [][]string
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") {
			steps = append(steps, c.Args[1:])
		}
	}
	if len(steps) != 3 ||
		!slices.Equal(steps[2], []string{"pi-config", root}) {
		t.Fatalf("the add flow must append the Pi seeder step:\n%v", steps)
	}

	// remove: ai-provider-remove → pi-config (the removed provider's
	// mirror entry disappears on the seeder run).
	fx2 := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root2 := seedWorkspace(t, fx2.home, "alpha", "swdev", nil)
	seedPi(t, fx2, root2)
	resp = postForm(t, fx2.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "remove", "orig": "gwdg-saia",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("remove status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx2)
	var removed bool
	for _, c := range fx2.fake.Snapshot() {
		if c.Name == "bash" && slices.Equal(c.Args[1:], []string{"pi-config", root2}) {
			removed = true
		}
	}
	if !removed {
		t.Fatalf("the remove flow must append the Pi seeder step:\n%v", fx2.fake.Snapshot())
	}

	// A failing seeder never fails the op (non-blocking #219).
	fx3 := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 1 && args[1] == "pi-config" {
			return "seed boom\n", errors.New("exit status 1")
		}
		return "provider configured\n", nil
	})
	root3 := seedWorkspace(t, fx3.home, "alpha", "swdev", nil)
	seedPi(t, fx3, root3)
	resp = postForm(t, fx3.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "Solo", "endpoint": "https://x/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx3)
	doc := body(t, get(t, fx3.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `form-error" role="alert">seed boom`) {
		t.Fatalf("a failed mirror seed must not surface as the provider flow's refusal:\n%s", doc)
	}

	// A non-Pi workspace (the swdev seed above without the toolchains
	// overwrite) runs no Pi step.
	fx4 := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root4 := seedWorkspace(t, fx4.home, "alpha", "swdev", nil)
	seedProviderEntry(t, root4, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")
	resp = postForm(t, fx4.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "Solo", "endpoint": "https://x/v1", "token": "tok123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("add status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx4)
	for _, c := range fx4.fake.Snapshot() {
		if c.Name == "bash" && slices.Contains(c.Args, "pi-config") {
			t.Fatalf("a non-Pi workspace must not run the Pi seeder: %v", c.Args)
		}
	}
}

// A token-optional edit: saving an entry without a typed token merges
// the endpoint/name only — the stored credential stays untouched.
func TestWsProvidersEditTokenOptional(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedProviderEntry(t, root, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "edit", "orig": "gwdg-saia", "name": "GWDG SAIA", "endpoint": "https://new/v1", "token": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)
	var steps [][]string
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") {
			steps = append(steps, c.Args[1:])
		}
	}
	if len(steps) != 1 ||
		!slices.Equal(steps[0], []string{"opencode-config", root, "--id", "gwdg-saia", "--name", "GWDG SAIA", "--endpoint", "https://new/v1"}) {
		t.Fatalf("token-optional edit must merge only:\n%v", steps)
	}
}

// The replace-credentials confirm gates an overwrite (§9): adding with a
// token when a credential exists renders the Keep/Replace round-trip and
// runs nothing; Keep merges the section only; Replace writes with
// --replace.
func TestWsProvidersReplaceConfirm(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedProviderEntry(t, root, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")

	form := map[string]string{
		"action": "add", "name": "GWDG SAIA", "endpoint": "https://new/v1", "token": "tok123",
	}
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", form)
	doc := body(t, resp)
	for _, want := range []string{
		`data-role="provider-confirm"`,
		`value="keep">Keep existing<`, `value="replace">Replace<`,
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("confirm block missing %q:\n%s", want, doc)
		}
	}
	waitForNoOp(t, fx)
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" {
			t.Fatalf("confirm must gate the write: %v", c.Args)
		}
	}

	// Keep existing: merge only, the stored token stays.
	form["decision"] = "keep"
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/providers", form)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("keep: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	var mergeOnly bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") {
			mergeOnly = slices.Equal(c.Args[1:], []string{"opencode-config", root, "--id", "gwdg-saia", "--name", "GWDG SAIA", "--endpoint", "https://new/v1"})
		}
	}
	if !mergeOnly {
		t.Fatalf("keep must merge the section only:\n%v", fx.fake.Snapshot())
	}

	// Replace: the confirm-gated overwrite writes with --replace.
	form["decision"] = "replace"
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/providers", form)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("replace: status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	var replaced bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") &&
			slices.Equal(c.Args[1:], []string{"ai-provider", root, "--name", "GWDG SAIA", "--endpoint", "https://new/v1", "--token", "tok123", "--replace"}) {
			replaced = true
		}
	}
	if !replaced {
		t.Fatalf("replace must write with --replace:\n%v", fx.fake.Snapshot())
	}
}

// Adding without a token and without an existing credential refuses —
// the TUI's empty-token rule carried 1:1.
func TestWsProvidersAddTokenRequired(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "add", "name": "Solo", "endpoint": "https://x/v1", "token": "",
	})
	if doc := body(t, resp); !strings.Contains(doc, "Token required") {
		t.Fatalf("token-required refusal missing:\n%s", doc)
	}
	waitForNoOp(t, fx)
	if n := len(fx.fake.Snapshot()); n != 0 {
		t.Fatalf("refused add must not run scripts: %d calls", n)
	}
}

// A rename moves the provider id: the new values are written first, then
// the old section is removed — a failure never leaves a half-renamed
// config half-eaten. The emptied token is read back from the stored
// credential (TUI #111 parity).
func TestWsProvidersRename(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "provider configured\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedProviderEntry(t, root, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "edit", "orig": "gwdg-saia", "name": "Acme", "endpoint": "https://acme/v1", "token": "",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body(t, resp))
	}
	waitForNoOp(t, fx)
	var steps [][]string
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") {
			steps = append(steps, c.Args[1:])
		}
	}
	want := [][]string{
		{"ai-provider", root, "--name", "Acme", "--endpoint", "https://acme/v1", "--token", "storedtok"},
		{"opencode-config", root, "--id", "acme", "--name", "Acme", "--endpoint", "https://acme/v1"},
		{"ai-provider-remove", root, "--id", "gwdg-saia"},
	}
	if len(steps) != len(want) {
		t.Fatalf("rename steps = %v, want %v", steps, want)
	}
	for i := range want {
		if !slices.Equal(steps[i], want[i]) {
			t.Fatalf("rename step %d = %v, want %v", i, steps[i], want[i])
		}
	}
}

// Remove deletes one entry behind its confirm popup — the ai-provider-remove
// vector; the last entry simply leaves the workspace with no providers.
func TestWsProvidersRemove(t *testing.T) {
	fx := newCreateFixture(t, func(name string, args []string) (string, error) {
		return "removed\n", nil
	})
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedProviderEntry(t, root, "gwdg-saia", "GWDG", "https://old/v1", "storedtok")

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-confirm-title="Remove provider gwdg-saia?"`) {
		t.Fatalf("remove must carry its confirm popup:\n%s", doc)
	}

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/providers", map[string]string{
		"action": "remove", "orig": "gwdg-saia",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	waitForNoOp(t, fx)
	var ran bool
	for _, c := range fx.fake.Snapshot() {
		if c.Name == "bash" && strings.HasSuffix(c.Args[0], "configure-workspace.sh") &&
			slices.Equal(c.Args[1:], []string{"ai-provider-remove", root, "--id", "gwdg-saia"}) {
			ran = true
		}
	}
	if !ran {
		t.Fatalf("remove vector wrong:\n%v", fx.fake.Snapshot())
	}
	// The fake mirrors the script's outcome: entry + credential deleted.
	_ = os.Remove(filepath.Join(root, ".opencode_config", "opencode.json"))
	_ = os.Remove(filepath.Join(root, ".opencode_data", "credentials", "gwdg-saia"))
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, "no entries — add a provider below") {
		t.Fatalf("the list must be empty after removal:\n%s", doc)
	}
}

// Catalog prefill: the AI-Provider select feeds from the global catalog
// (the prefill source, §8) — free-form add stays possible.
func TestWsProvidersCatalogPrefill(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	d := catalogs.Read(fx.home)
	if err := d.AddProvider(catalogs.Provider{Name: "GWDG SAIA", Endpoint: "https://chat.gwdg.de/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalogs.WriteFile(fx.home, d); err != nil {
		t.Fatal(err)
	}

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-endpoint="https://chat.gwdg.de/v1"`) {
		t.Fatalf("provider catalog prefill missing:\n%s", doc)
	}
}

// --- POST /workspaces/{name}/remove-from-list (§9) -----------------------------

// The red confirm's action deletes the registry entry only — files,
// configs and containers stay untouched (§7); a busy queue refuses.
func TestWsRemoveFromList(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	cfgPath := sandboxcfg.Path(root)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/remove-from-list", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	reg := &registry.Registry{Home: fx.home}
	if _, err := reg.ByName("alpha"); err == nil {
		t.Fatal("registry entry must be gone")
	}
	// Files, configs, containers untouched.
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("sandbox_config.json must stay: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("workspace root must stay: %v", err)
	}

	// A second removal (already gone) refuses with 404 — the name is the
	// URL identity.
	resp = postForm(t, fx.s.URL()+"workspaces/alpha/remove-from-list", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("gone workspace: status = %d, want 404", resp.StatusCode)
	}

	// A busy queue refuses the removal (§9) — nothing is deleted while
	// an op runs.
	release := make(chan struct{})
	fx2 := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" {
			<-release
		}
		return "", nil
	})
	seedWorkspace(t, fx2.home, "beta", "web", nil)
	postMap(t, fx2.s.URL()+"workspaces/beta/start", nil)
	waitForBusyCard(t, fx2.s, "beta")
	resp = postForm(t, fx2.s.URL()+"workspaces/beta/remove-from-list", nil)
	if doc := body(t, resp); !strings.Contains(doc, "queued or running") {
		t.Fatalf("busy refusal must render the notice:\n%s", doc)
	}
	if _, err := (&registry.Registry{Home: fx2.home}).ByName("beta"); err != nil {
		t.Fatalf("busy refusal must keep the entry: %v", err)
	}
	close(release)
}

// Removing one of several workspaces never dead-ends: the next
// workspace (MRU order) renders preselected — selector dropdown and
// note intact — instead of the bare empty fragment.
func TestWsRemoveFromListNextWorkspace(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedWorkspace(t, fx.home, "beta", "web", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/remove-from-list", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	doc := body(t, resp)
	if !strings.Contains(doc, "removed.") {
		t.Fatalf("removal note must render:\n%s", doc)
	}
	if !strings.Contains(doc, `data-ws="beta"`) {
		t.Fatalf("next workspace must render preselected:\n%s", doc)
	}
	if !strings.Contains(doc, `<option value="beta" selected>`) {
		t.Fatalf("selector dropdown must preselect the next workspace:\n%s", doc)
	}
}

// The VCS Tracking row's Host field behaves like the catalog's Add
// tracker: visible (and prefilled from the stored credential file, TUI
// pane parity) for own GitLab / others, hidden for github / gitlab and
// for the empty default. The POST contract is unchanged — the visible
// field still carries its {host} value into the same route.
func TestWsSettingsVCSHostVisibility(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	root := rootOf(t, fx.home, "alpha")
	patchTracking := func(label string) {
		t.Helper()
		if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "vcs_tracking", label); err != nil {
			t.Fatal(err)
		}
	}

	// own GitLab with a stored credential file: visible + prefilled host.
	patchTracking("own GitLab")
	hostFile := workspacesettings.VCSHostFile("own GitLab", root)
	if err := os.MkdirAll(filepath.Dir(hostFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hostFile, []byte(`{"git.example.com":{"userid":"u"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `data-field="host" hidden`) {
		t.Fatalf("own GitLab must render the Host field visible:\n%s", doc)
	}
	for _, want := range []string{
		`data-field="host">Host`,  // visible, no hidden attribute
		`value="git.example.com"`, // the stored credential file's host
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("own GitLab row missing %q:\n%s", want, doc)
		}
	}

	// github.com: hidden server-side (the field never renders open).
	patchTracking("github.com")
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-field="host" hidden`) {
		t.Fatalf("github row must hide the Host field:\n%s", doc)
	}

	// none (empty stored label): hidden as well.
	patchTracking("")
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-field="host" hidden`) {
		t.Fatalf("empty label must hide the Host field:\n%s", doc)
	}
}

// The VCS Tracking row's Web login (device-flow) button mirrors the
// Host field's visibility: hidden server-side for own GitLab (the
// instance needs an admin OAuth app — paste the token), visible for
// the other kinds; main.js re-toggles it when the Tracker kind select
// moves. The backend keeps accepting the flow (ADR-0035) — hiding is
// UI-only.
func TestWsSettingsVCSWebLoginVisibility(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	root := rootOf(t, fx.home, "alpha")
	patchTracking := func(label string) {
		t.Helper()
		if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "vcs_tracking", label); err != nil {
			t.Fatal(err)
		}
	}

	// own GitLab: the button renders hidden.
	patchTracking("own GitLab")
	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-field="device-login" hidden`) {
		t.Fatalf("own GitLab must hide the Web login button:\n%s", doc)
	}

	// github.com: visible — the button renders without hidden.
	patchTracking("github.com")
	doc = body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `data-field="device-login" hidden`) {
		t.Fatalf("github row must show the Web login button:\n%s", doc)
	}
	if !strings.Contains(doc, `data-field="device-login"`) {
		t.Fatalf("github row must render the Web login button:\n%s", doc)
	}
}

// --- frontend wiring (#157) -----------------------------------------------------

// The shell script wires the settings screen: card settings icon jump,
// menu entry (the name-less alias), the selector dropdown, the reactive
// display-mode re-render, the setup-retry stub (#161) and both catalog
// prefill selects.
func TestFrontendWsSettingsWiring(t *testing.T) {
	s := startTestServer(t)
	js := body(t, get(t, s.URL()+"js/main.js"))
	for _, want := range []string{
		`workspace-settings`,        // the menu alias route
		`/settings`,                 // the per-workspace screen route
		`ws-selector`,               // the dropdown drives the screen
		`displaychange`,             // the matrix re-renders on a mode switch
		`setup-retry`,               // the #161 link stub
		`provider-prefill`,          // AI-Provider catalog prefill
		`vcs-prefill`,               // VCS catalog prefill
		`"settings"`,                // the card settings icon jump
		`data-field="host"`,         // the Tracker kind select toggles Host visibility
		`data-field="device-login"`, // the kind select toggles Web login visibility
		`settings-toolchains`,       // #208: the Toolchains row's chip/multi-select sync
		`settings-bundles`,          // #208: the bundle chips preset the multi-select
		`tc-count`,                  // #208: the n-of-m header re-derives
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("main.js missing %q", want)
		}
	}
	css := body(t, get(t, s.URL()+"css/main.css"))
	for _, want := range []string{
		`.wssettings`, `.avatar`, `.selrow`, `.confirm-block`,
		// the Modes row's switch labels keep the global .switch rule
		// (inline-flex) — the block-stacked label rule must exclude them
		`label:not(.switch)`,
		`.wssettings .settings-form .row[data-row="addons"] .swgroup { margin-left:auto; }`,
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("main.css missing %q", want)
		}
	}
}

// --- Toolchains row re-key (#208, WP-4) ---------------------------------------
//
// The Advanced row is the bundle chip row + the toolchain multi-select,
// prefilled from the stored set (the §10 legacy-expanded read): the
// derived bundle shows on exact member match, Custom otherwise.

// The stored swdev set derives its bundle chip and prefills the
// multi-select; the legacy edition chip payload is gone.
func TestWsSettingsToolchainsRowPrefilled(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright", "ros2")
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-role="settings-bundles"`,                            // the bundle chip row
		`data-bundle="base" aria-pressed="false" data-members=""`, // the ∅ chip, the empty payload (#226)
		`data-bundle="swdev" aria-pressed="true"`,                 // derived bundle (exact member match)
		`data-bundle="web" aria-pressed="false"`,
		`name="toolchains" value="cpp" checked`, // multi-select prefilled from the stored set
		`name="toolchains" value="rust" checked`,
		`name="toolchains" value="java" checked`,
		`name="toolchains" value="go" checked`,
		`name="toolchains" value="playwright"`, // listed but unchecked
		`4 of 24 selected`,                     // the n-of-m header (the fixture seeds all 24 manifest members)
		`name="toolchains_present"`,            // the presence sentinel (∅ is a selection)
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Toolchains row missing %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `name="toolchains" value="playwright" checked`) {
		t.Fatalf("web member must not preselect from the swdev set:\n%s", doc)
	}
	// the duplicated "(base only)" chips are gone (#226): one base chip
	// with the empty payload, the small-print marker with it
	if n := strings.Count(doc, `data-bundle="base"`); n != 1 {
		t.Fatalf("base chips = %d, want 1:\n%s", n, doc)
	}
	if strings.Contains(doc, `<small>base only</small>`) {
		t.Fatalf("the (base only) small print is gone (#226):\n%s", doc)
	}
}

// Invalid bundles are not selectable but never silently skipped: a
// bundle whose member recipe is invalid renders disabled with its
// reason (spec §2 visible-with-reason), and the stored set it can no
// longer derive now shows Custom.
func TestWsSettingsToolchainsInvalidBundleReason(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	// Corrupt the cpp recipe — the swdev bundle invalidates.
	cpp := filepath.Join(tcRootOf(fx.home), "recipes", "cpp.Dockerfile")
	if err := os.WriteFile(cpp, []byte("ARG CACHEBUST=1\nRUN apt-get install -y curl\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-bundle="swdev" disabled`) {
		t.Fatalf("invalidated bundle must render disabled:\n%s", doc)
	}
	if !strings.Contains(doc, "ARG is refused") {
		t.Fatalf("invalidated bundle must render its reason:\n%s", doc)
	}
	if !strings.Contains(doc, `data-bundle="custom" aria-pressed="true"`) {
		t.Fatalf("a stored set deriving no selectable bundle must show Custom:\n%s", doc)
	}
}

// A stored set no bundle matches derives Custom: the Custom chip presses,
// the stored members still prefill the multi-select.
func TestWsSettingsToolchainsCustomDerived(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedToolchainsConfig(t, root, []string{"go", "playwright"}, nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-bundle="custom" aria-pressed="true"`, // no exact member match
		`data-bundle="swdev" aria-pressed="false"`, // superset ≠ match
		`data-bundle="base" aria-pressed="false"`,  // non-empty ≠ ∅
		`name="toolchains" value="go" checked`,     // the stored members prefill
		`name="toolchains" value="playwright" checked`,
		`2 of 24 selected`,
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Custom-derived Toolchains row missing %q:\n%s", want, doc)
		}
	}
}

// Custom is read-only in Standard: the row shows the custom set and an
// Advanced pointer, but no editable controls (Standard hides, never
// re-imposes — the editing lives in Advanced alone).
func TestWsSettingsToolchainsCustomReadOnlyStandard(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedToolchainsConfig(t, root, []string{"go", "playwright"}, nil)

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-row="edition"`, // the read-only pointer row renders
		`Custom`,
		`go, playwright`, // the stored members, visible
		`Advanced`,       // the edit hint
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("Standard Custom row missing %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `name="toolchains"`) || strings.Contains(doc, `data-bundle=`) {
		t.Fatalf("Standard must render the Custom set read-only:\n%s", doc)
	}
}

// A derived bundle is a preset — Standard hides the row entirely (the
// matrix rule), never re-imposing it.
func TestWsSettingsToolchainsBundleHiddenInStandard(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if strings.Contains(doc, `data-row="edition"`) {
		t.Fatalf("Standard must hide the derived-bundle row (matrix §6):\n%s", doc)
	}
}

// The §10 unresolved state: an unknown stored edition renders the
// warning with nothing preselected; picking toolchains materializes the
// new-world key (nothing destroyed — the write is the migration).
func TestWsSettingsToolchainsUnresolved(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	seedLegacyConfig(t, root, "ghost", nil, "web")
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	for _, want := range []string{
		`data-role="tc-unresolved"`,
		"stored edition &#39;ghost&#39; maps to no bundle — choose toolchains",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("unresolved warning missing %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `name="toolchains" value="go" checked`) ||
		strings.Contains(doc, `aria-pressed="true"`) {
		t.Fatalf("unresolved state must preselect nothing:\n%s", doc)
	}

	// Picking materializes: the posted ids write the toolchains key and
	// the legacy edition dies (the old image/container untouched).
	resp := postVals(t, fx.s.URL()+"workspaces/alpha/settings", url.Values{
		"toolchains_present": {"1"}, "toolchains": {"node-dev", "go"},
	})
	if doc := body(t, resp); strings.Contains(doc, `role="alert"`) {
		t.Fatalf("picking must materialize:\n%s", doc)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ToolchainsStored || !slices.Equal(cfg.Toolchains, []string{"go", "node-dev"}) || cfg.Resolved != true {
		t.Fatalf("picking must materialize the toolchains key: %+v", cfg)
	}
}

// Both fields absent (corrupt/foreign config) is unresolved too — the
// warning renders without a stored name, nothing preselected.
func TestWsSettingsToolchainsUnresolvedCorrupt(t *testing.T) {
	fx := newCreateFixture(t, nil)
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	corrupt := strings.Replace(string(mustRead(t, sandboxcfg.Path(root))), `"container_edition": "swdev",`, ``, 1)
	if err := os.WriteFile(sandboxcfg.Path(root), []byte(corrupt), 0o644); err != nil {
		t.Fatal(err)
	}

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, `data-role="tc-unresolved"`) ||
		!strings.Contains(doc, "choose toolchains") {
		t.Fatalf("corrupt config must render the unresolved warning:\n%s", doc)
	}
	if strings.Contains(doc, "stored edition") {
		t.Fatalf("corrupt config has no stored edition to name:\n%s", doc)
	}
}

// mustRead is os.ReadFile with the test failure wired in.
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The save materializes: a legacy workspace's posted ids write the
// sorted toolchains key and drop container_edition — the write IS the
// migration (§10); the unsorted post canonicalizes.
func TestWsSettingsPostToolchainsMaterialize(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postVals(t, fx.s.URL()+"workspaces/alpha/settings", url.Values{
		"toolchains_present": {"1"}, "toolchains": {"playwright", "go"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	raw, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "container_edition") {
		t.Fatalf("the materializing write must drop container_edition:\n%s", raw)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ToolchainsStored || !slices.Equal(cfg.Toolchains, []string{"go", "playwright"}) {
		t.Fatalf("unsorted post must materialize canonically sorted: %+v", cfg)
	}
}

// The empty multi-select is the valid base-only selection (∅ — chat/pkm
// are base-only), never "row absent": the presence sentinel decides.
func TestWsSettingsPostToolchainsEmpty(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"toolchains_present": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ToolchainsStored || len(cfg.Toolchains) != 0 || !cfg.Resolved {
		t.Fatalf("empty selection must materialize the base-only set: %+v", cfg)
	}
}

// An absent row (Standard-hidden) never re-imposes: the stored
// selection rides the merge unchanged — every write still materializes
// the toolchains key (WP-2), but the ids are the stored ones.
func TestWsSettingsPostToolchainsAbsentKeepsStored(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "alpha", "swdev", nil)

	resp := postForm(t, fx.s.URL()+"workspaces/alpha/settings", map[string]string{
		"use_websearch_present": "1",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.ToolchainsStored ||
		!slices.Equal(cfg.Toolchains, []string{"cpp", "go", "java", "rust"}) {
		t.Fatalf("absent row must keep the stored selection (materialized): %+v", cfg)
	}
}

// The image-missing hint is unchanged: the legacy edition's image check
// (discovery.ImageExists) still drives the warning.
func TestWsSettingsToolchainsImageMissingHint(t *testing.T) {
	fx := newCreateFixture(t, imageExistsScript(false))
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	seedWorkspace(t, fx.home, "alpha", "swdev", nil)
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	doc := body(t, get(t, fx.s.URL()+"workspaces/alpha/settings"))
	if !strings.Contains(doc, "image missing — build it under Settings › Images") {
		t.Fatalf("image-missing hint must render unchanged:\n%s", doc)
	}
}

// pkm is not pinned here: a pkm-kind workspace's Toolchains row stays
// editable in Advanced and both-direction switches persist (the card
// owns the kind access; settings never re-imposes the kind).
func TestWsSettingsPkmNotPinned(t *testing.T) {
	fx := newCreateFixture(t, nil)
	seedToolchainRecipes(t, fx.home, "cpp", "rust", "java", "go", "node-dev", "playwright")
	root := seedWorkspace(t, fx.home, "notes", "base", nil)
	if err := sandboxcfg.PatchString(fx.home, sandboxcfg.Path(root), "workspace_kind", "pkm"); err != nil {
		t.Fatal(err)
	}
	postForm(t, fx.s.URL()+"settings", map[string]string{"display_mode": "advanced"})

	// The base-only set derives the base chip (the empty payload #226);
	// the row is editable.
	doc := body(t, get(t, fx.s.URL()+"workspaces/notes/settings"))
	if !strings.Contains(doc, `data-bundle="base" aria-pressed="true" data-members=""`) {
		t.Fatalf("pkm workspace must render the editable base-only row:\n%s", doc)
	}

	// Both directions stand: pick toolchains, then go back to ∅.
	resp := postVals(t, fx.s.URL()+"workspaces/notes/settings", url.Values{
		"toolchains_present": {"1"}, "toolchains": {"node-dev"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pick: status = %d", resp.StatusCode)
	}
	cfg, _ := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if !slices.Equal(cfg.Toolchains, []string{"node-dev"}) {
		t.Fatalf("pick must persist: %+v", cfg)
	}
	resp = postForm(t, fx.s.URL()+"workspaces/notes/settings", map[string]string{
		"toolchains_present": "1",
	})
	cfg, _ = sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(fx.home))
	if !cfg.ToolchainsStored || len(cfg.Toolchains) != 0 {
		t.Fatalf("un-pick must persist the base-only set: %+v", cfg)
	}
}
