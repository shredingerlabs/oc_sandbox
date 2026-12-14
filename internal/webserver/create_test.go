package webserver

import (
	"bufio"
	"encoding/json"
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
	"github.com/shredingerlabs/oc-sandbox/internal/config"
	"github.com/shredingerlabs/oc-sandbox/internal/openworkspace"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
)

// --- create-chain test harness (#156) --------------------------------------

// createFixture builds a temp home with the install-layout paths the
// wizard touches (script paths + the toolchains tree) and a started
// test server wired with a cmdrun.Fake. The scripts never
// really run — the Fake records the invocation vectors the TUI contract
// prescribes, so assertions stay on externally visible behavior.
type createFixture struct {
	s    *Server
	fake *cmdrun.Fake
	home string
}

// toolchainsManifestFixture is the shipped bundle map (spec toolchain-sets
// §3 — also the legacy container_edition migration mapping).
const toolchainsManifestFixture = `{"bundles": {
  "web": ["node-dev", "playwright", "mcp-tools"],
  "embedded": ["go", "arm-embedded", "arduino", "platformio", "micropython", "picoscope", "pyvisa", "usb"],
  "swdev": ["cpp", "rust", "java", "go"],
  "matlab": ["octave", "python-science"],
  "ros2": ["ros2"],
  "writing": ["libreoffice", "pandoc", "fonts", "office-docs", "pdf-tools", "ocr"],
  "latex": ["latex", "pdf-tools", "pandoc", "fonts", "python-science"],
  "chat": [],
  "pkm": []
}}`

// tcFixtureIDs are the §3 unit ids the fixture seeds one valid recipe
// per — every bundle resolves, the multi-select lists 24 units.
var tcFixtureIDs = []string{
	"arduino", "arm-embedded", "cpp", "fonts", "go", "java", "latex",
	"libreoffice", "mcp-tools", "micropython", "node-dev", "ocr", "octave",
	"office-docs", "pandoc", "pdf-tools", "picoscope", "platformio",
	"playwright", "python-science", "pyvisa", "ros2", "rust", "usb",
}

// tcRecipeFixture is a minimal valid recipe (apt is exempt from pins).
const tcRecipeFixture = "RUN apt-get install -y ca-certificates\n"

// tcBaseFixture is the fixed base recipe (identity hashes its bytes).
const tcBaseFixture = "FROM ubuntu:24.04\n"

// tcRootOf resolves a fixture install layout's toolchains dir — the
// bundle-map root the config read path expands legacy editions through.
func tcRootOf(home string) string {
	return filepath.Join(home, ".oc-sandbox", "toolchains")
}

// seedToolchainsManifest writes the bundle map into the fixture install
// layout (both the server's LayoutFor resolution and direct reads use it)
// plus a minimal valid recipe per bundle member — a manifest member
// without a recipe invalidates its bundle, so screens deriving bundles
// from live discovery need the units on disk too.
func seedToolchainsManifest(t *testing.T, home string) {
	t.Helper()
	dir := tcRootOf(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(toolchainsManifestFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	// The fixed base recipe — every derived tag hashes its bytes (spec §6).
	if err := os.WriteFile(filepath.Join(dir, "base.Dockerfile"), []byte(tcBaseFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	recipes := filepath.Join(dir, "recipes")
	if err := os.MkdirAll(recipes, 0o755); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Bundles map[string][]string `json:"bundles"`
	}
	if err := json.Unmarshal([]byte(toolchainsManifestFixture), &manifest); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, members := range manifest.Bundles {
		for _, id := range members {
			if seen[id] {
				continue
			}
			seen[id] = true
			// apt installs are pin-exempt — the minimal valid recipe.
			if err := os.WriteFile(filepath.Join(recipes, id+".Dockerfile"), []byte("RUN apt-get install -y curl\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// seedToolchains writes the full fixture toolchains dir: base recipe,
// the bundle manifest and one valid recipe per §3 unit id.
func seedToolchains(t *testing.T, home string) {
	t.Helper()
	seedToolchainsManifest(t, home)
	dir := tcRootOf(home)
	if err := os.MkdirAll(filepath.Join(dir, "recipes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base.Dockerfile"), []byte(tcBaseFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, id := range tcFixtureIDs {
		if err := os.WriteFile(filepath.Join(dir, "recipes", id+".Dockerfile"), []byte(tcRecipeFixture), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// dropRecipe removes one unit's recipe — the missing-member bundle case.
func dropRecipe(t *testing.T, home, id string) {
	t.Helper()
	if err := os.Remove(filepath.Join(tcRootOf(home), "recipes", id+".Dockerfile")); err != nil {
		t.Fatal(err)
	}
}

// errTestImageMissing mirrors podman's non-zero exit for a missing image.
var errTestImageMissing = errors.New("exit status 1")

func newCreateFixture(t *testing.T, script func(name string, args []string) (string, error)) createFixture {
	t.Helper()
	home := t.TempDir()
	install := filepath.Join(home, ".oc-sandbox")
	if err := os.MkdirAll(filepath.Join(install, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	seedToolchains(t, home)
	fake := &cmdrun.Fake{Script: script}
	s := New(Options{
		BasePort: 0,
		Home:     home,
		Deps: &Deps{
			Run:                  fake,
			Registry:             &registry.Registry{Home: home},
			DefaultWorkspacePath: filepath.Join(home, "ws"),
			StartScript:          filepath.Join(install, "scripts", "start.sh"),
			InitScript:           filepath.Join(install, "scripts", "init-workspace.sh"),
			ConfigureScript:      filepath.Join(install, "scripts", "configure-workspace.sh"),
			BuildImagesScript:    filepath.Join(install, "scripts", "build-images.sh"),
			InfraRoot:            install,
		},
	})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return createFixture{s: s, fake: fake, home: home}
}

// imageExistsScript answers podman image exists queries.
func imageExistsScript(exists bool) func(string, []string) (string, error) {
	return func(name string, args []string) (string, error) {
		if name == "podman" && len(args) >= 3 && args[0] == "image" && args[1] == "exists" {
			if exists {
				return "", nil
			}
			return "", errTestImageMissing
		}
		return "", nil
	}
}

// buildMakesImageScript flips the image existence once build-images.sh
// has run — the fresh re-check the chain performs after the build.
func buildMakesImageScript() func(string, []string) (string, error) {
	exists := false
	return func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 0 && strings.HasSuffix(args[0], "build-images.sh") {
			exists = true
			return "", nil
		}
		return imageExistsScript(exists)(name, args)
	}
}

// postForm posts an urlencoded wizard payload to POST /workspaces.
func (f createFixture) postForm(t *testing.T, vals url.Values) *http.Response {
	t.Helper()
	resp, err := http.Post(f.s.URL()+"workspaces", "application/x-www-form-urlencoded", strings.NewReader(vals.Encode()))
	if err != nil {
		t.Fatalf("POST /workspaces: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// seedCatalog writes one tracker + one provider entry into catalogs.json.
func (f createFixture) seedCatalog(t *testing.T) {
	t.Helper()
	d := catalogs.Read(f.home)
	if err := d.AddTracker(catalogs.Tracker{Name: "GitHub Work", GitName: "ada", GitEmail: "ada@example.com", Kind: catalogs.KindGitHub}); err != nil {
		t.Fatal(err)
	}
	if err := d.AddProvider(catalogs.Provider{Name: "ACME AI", Endpoint: "https://api.acme.example/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalogs.WriteFile(f.home, d); err != nil {
		t.Fatal(err)
	}
}

// blankForm is the minimal create payload (image exists): the §6 preset
// selection — the swdev bundle's members as the toolchain multi-select.
// The Add Ons toggles stay absent: a Standard browser post would carry
// the hidden §6 presets (use_websearch off / use_searxng on /
// use_context7 on + sentinels) — the tests that exercise the recording
// set them explicitly; absent fields keep the server default (the
// crafted-post backstop), dictation rides its D9 patch semantics.
func (f createFixture) blankForm() url.Values {
	return url.Values{
		"source":       {"blank"},
		"name":         {"demo"},
		"agent":        {"code"},
		"toolchain":    {"cpp", "go", "java", "rust"},
		"vcs":          {"none"},
		"provider":     {"none"},
		"start_option": {"web"},
		"proxy":        {"no"},
	}
}

// A custom selection (no bundle match) persists exactly the posted ids,
// canonicalized sorted per ADR 0042 — the HIL checkbox rides the posted
// preset (the JS preset rule checked it before the post).
func TestCreateChainCustomSelection(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals["toolchain"] = []string{"usb", "go"} // unordered post → canonical sorted
	vals.Set("hil", "on")
	f.confirm(t, vals)
	waitDone(t, sse)
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Toolchains, []string{"go", "usb"}) || !cfg.ToolchainsStored {
		t.Fatalf("toolchains = %+v, want [go usb]", cfg.Toolchains)
	}
	if len(cfg.ContainerModes) != 1 || cfg.ContainerModes[0] != "hil_mode" {
		t.Fatalf("modes = %v, want [hil_mode]", cfg.ContainerModes)
	}
}

// The confirm popup's hidden round-trip carries every selected id — a
// repeated form key must not collapse to its first value on the way
// back.
func TestCreateConfirmRoundTripsAllIDs(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	vals := f.blankForm()
	vals["toolchain"] = []string{"cpp", "go", "java", "rust"}
	doc := readAll(t, f.postForm(t, vals))
	for _, id := range []string{"cpp", "go", "java", "rust"} {
		if !strings.Contains(doc, `name="toolchain" value="`+id+`"`) {
			t.Errorf("confirm round-trip loses toolchain %s:\n%s", id, doc)
		}
	}
}

// --- Slice 1: the wizard form fragment (GET /workspaces/new) ---------------

// overlayCategories rewrites the fixture manifest with the ADR-0050
// categories map and seeds one uncategorized unit — the grouped
// multi-select render exercises its fixed heading order, nesting, and
// the Custom-recipes fallback.
func overlayCategories(t *testing.T, f createFixture) {
	t.Helper()
	dir := tcRootOf(f.home)
	manifest := `{"bundles": { "swdev": ["cpp", "rust", "java", "go"] }, "categories": {
	  "agents":   {"label": "Agents and MCP Tools", "members": []},
	  "software": {"label": "Software toolchains", "members": ["cpp", "go"]},
	  "browser":  {"label": "Browser automation", "members": ["playwright"]}
	}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "recipes", "my-tool.Dockerfile"), []byte(tcRecipeFixture), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNewWorkspaceFormGroupedUnits(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	overlayCategories(t, f)
	resp, err := http.Get(f.s.URL() + "workspaces/new")
	if err != nil {
		t.Fatalf("GET workspaces/new: %v", err)
	}
	defer resp.Body.Close()
	doc := readAll(t, resp)

	// headings in the fixed display order — the empty agents category
	// renders no heading (favorite-sections precedent)
	sw := strings.Index(doc, ">Software toolchains<")
	br := strings.Index(doc, ">Browser automation<")
	cu := strings.Index(doc, ">Custom recipes<")
	if sw < 0 || br < 0 || cu < 0 || !(sw < br && br < cu) {
		t.Fatalf("heading order wrong: software=%d browser=%d custom=%d", sw, br, cu)
	}
	// units nest under their heading's group
	cpp := strings.Index(doc, `value="cpp"`)
	if !(sw < cpp && cpp < br) {
		t.Fatalf("cpp checkbox must ride the Software group (software=%d cpp=%d browser=%d)", sw, cpp, br)
	}
	mt := strings.Index(doc, `value="my-tool"`)
	if !(cu < mt) {
		t.Fatalf("my-tool checkbox must ride the Custom-recipes group (custom=%d my-tool=%d)", cu, mt)
	}
	// the payload is untouched: one checkbox per discovered unit
	if n := strings.Count(doc, `name="toolchain"`); n != 25 {
		t.Fatalf("toolchain checkboxes = %d, want 25 (24 fixture units + my-tool)", n)
	}
	// the selection machinery is unchanged: the swdev default still presses
	// and the count header still reads 4 of 25
	if !strings.Contains(doc, `>4 of 25 selected<`) {
		t.Error("count header must read 4 of 25 selected")
	}
}

func TestNewWorkspaceFormStandard(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	resp, err := http.Get(f.s.URL() + "workspaces/new")
	if err != nil {
		t.Fatalf("GET workspaces/new: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	doc := readAll(t, resp)
	for _, want := range []string{
		`data-role="new-workspace-form"`, // the wizard form
		`id="new-workspace-form"`,        // the form ids the pagehead segment binds to
		`form="new-workspace-form"`,      // source radios ride the form (pagehead placement)
		`name="source"`,                  // source radio pair
		`value="blank"`, `value="repo"`,  // Blank Workspace / From Repo
		`name="repo_url"`,              // From Repo URL input
		`name="name"`,                  // workspace name row
		`name="agent"`, `value="code"`, // Agent row, code default
		`value="pkm"`,                         // pkm pins the set to base only
		`data-role="wizard-bundle"`,           // the bundle row (today's Edition slot)
		`data-bundle="swdev"`,                 // the 9 bundles as chips …
		`data-bundle="custom"`,                // … plus the Custom state
		`data-role="wizard-units"`,            // the units multi-select
		`name="toolchain"`,                    // checkbox per discovered unit
		`name="units_present"`,                // the deactivation sentinel (empty-selection posts)
		`data-role="units-count"`,             // "n of m selected" header
		`name="vcs"`,                          // VCS-credential select
		`name="vcs_token"`,                    // …with its token input inline (AI-Provider parity)
		`name="provider"`,                     // AI-provider select
		`name="provider_token"`,               // token input for the selected provider
		`data-advanced-only`,                  // #152 machinery: advanced-only rows marked
		PresetsHint,                           // "presets, see Advanced" pointer
		`Workspace › VCS Tracker`,             // the catalog pointer sub (entries are managed there, #227)
		`data-row="addons"`,                   // ADR-0036 amendment: the dictation switch lives in the Add Ons row (#231)
		`name="use_stt" value="on"`,           // the dictation switch …
		`name="use_stt_present"`,              // … with its deactivation sentinel
		`data-row="modes" data-advanced-only`, // proxy/offline/CBM-UI/HIL stay advanced-only
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("wizard fragment misses %q", want)
		}
	}
	// the §6 default: the swdev bundle preselected, its members checked
	// in the multi-select, "4 of 24 selected" in the header
	for _, want := range []string{
		`data-bundle="swdev" data-members="cpp,go,java,rust" aria-pressed="true"`,
		`>4 of 24 selected<`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("wizard default selection misses %q", want)
		}
	}
	if n := strings.Count(doc, `aria-pressed="true"`); n != 1 {
		t.Errorf("bundle pressed chips = %d, want 1 (swdev)", n)
	}
	if strings.Contains(doc, `name="use_stt" value="on" checked`) {
		t.Errorf("dictation preset must render unchecked (Create default OFF, ADR-0036 amendment)")
	}
	// inline catalog editing is gone in both modes (Workspace › VCS
	// Tracker / AI-Provider own the entries — the wizard only picks, #227).
	for _, gone := range []string{`>New…</option>`, `>Add provider…</option>`, `name="vcs_kind"`, `name="provider_endpoint"`, `name="edition"`} {
		if strings.Contains(doc, gone) {
			t.Errorf("wizard must not carry the old edition row or inline catalog editing: found %q", gone)
		}
	}
}

// The Add Ons row (#231, ADR 0049): directly after Modes, the Modes
// row's mixed visibility — in Standard the dictation switch alone
// renders (the row renders when any member is visible); the retired
// search_mode field never renders, and the §6 add-on preset rides
// literal hidden inputs (value + sentinel — the pre-toggle hidden
// search_mode field's mechanism).
func TestNewWorkspaceAddOnsRowStandard(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	for _, want := range []string{
		`data-row="addons"`,                       // the Add Ons row …
		`name="use_stt" value="on"`,               // … dictation visible in Standard (ADR-0036)
		`name="use_stt_present"`,                  // … with its deactivation sentinel
		`OpenCode built-in — not available in Pi`, // the OpenCode Websearch hint (ADR 0049)
		// the §6 preset rides hidden inputs (websearch off / searxng on /
		// context7 on), each with its sentinel:
		`name="use_websearch" value="off"`, `name="use_websearch_present"`,
		`name="use_searxng" value="on"`, `name="use_searxng_present"`,
		`name="use_context7" value="on"`, `name="use_context7_present"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("wizard Add Ons row misses %q:\n%s", want, doc)
		}
	}
	for _, hidden := range []string{
		`>OpenCode Websearch<`, `>SearXNG<`, `>Context7<`, // no rendered switch labels
		`type="checkbox" name="use_websearch"`,
		`type="checkbox" name="use_searxng"`,
		`type="checkbox" name="use_context7"`,
		`name="search_mode"`, // the retired tri-state field never renders
	} {
		if strings.Contains(doc, hidden) {
			t.Errorf("Standard wizard must hide %q (matrix §6):\n%s", hidden, doc)
		}
	}
	// positioned directly after Modes (both settings surfaces, ADR 0049)
	i, j := strings.Index(doc, `data-row="modes"`), strings.Index(doc, `data-row="addons"`)
	if i < 0 || j < 0 || j < i {
		t.Fatalf("Add Ons row must follow Modes (modes %d, addons %d)", i, j)
	}
}

// Advanced reveals all four switches with the §6 preset states —
// OpenCode Websearch off, SearXNG on, Context7 on, dictation off —
// each with its deactivation sentinel.
func TestNewWorkspaceAddOnsRowAdvanced(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	postForm(t, f.s.URL()+"settings", map[string]string{"display_mode": "advanced"})
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	for _, want := range []string{
		`data-row="addons"`,
		`>dictation<`, `name="use_stt" value="on"`, `name="use_stt_present"`,
		`>OpenCode Websearch<`, `name="use_websearch" value="on"`, `name="use_websearch_present"`,
		`>SearXNG<`, `name="use_searxng" value="on"`, `name="use_searxng_present"`,
		`>Context7<`, `name="use_context7" value="on"`, `name="use_context7_present"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("Advanced wizard Add Ons row misses %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `name="use_websearch" value="on" checked`) {
		t.Error("the §6 preset records OpenCode Websearch OFF — it must render unchecked")
	}
	for _, presetOn := range []string{"use_searxng", "use_context7"} {
		if !strings.Contains(doc, `name="`+presetOn+`" value="on" checked`) {
			t.Errorf("the §6 preset records %s ON — it must render checked:\n%s", presetOn, doc)
		}
	}
}

// The bundle row (spec §9 WP-3): the non-empty manifest bundles as
// chips, the two ∅ legacy aliases (chat/pkm) collapsed into exactly one
// "base" chip with the empty-member payload (#226), the Custom chip
// unpressed on the default selection.
func TestNewWorkspaceBundleRow(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	for _, name := range []string{"base", "embedded", "latex", "matlab", "ros2", "swdev", "web", "writing"} {
		if !strings.Contains(doc, `data-bundle="`+name+`"`) {
			t.Errorf("bundle row misses the %q chip", name)
		}
	}
	// exactly one base chip, the empty payload (it presses on the empty
	// selection like any matched bundle chip)
	if n := strings.Count(doc, `data-bundle="base"`); n != 1 {
		t.Errorf("base chips = %d, want 1", n)
	}
	if !strings.Contains(doc, `data-bundle="base" data-members="" aria-pressed="false"`) {
		t.Errorf("the base chip must carry the empty-member payload:\n%s", doc)
	}
	for _, gone := range []string{`data-bundle="chat"`, `data-bundle="pkm"`, "(base only)"} {
		if strings.Contains(doc, gone) {
			t.Errorf("the duplicated empty chips are gone (#226): found %q", gone)
		}
	}
	if strings.Contains(doc, `data-bundle="custom" aria-pressed="true"`) {
		t.Error("the default bundle selection must not read Custom")
	}
}

// A bundle with a missing member recipe renders its reason and is not
// selectable — and the default preselect falls to the first valid
// bundle instead (honest default, never a broken pick).
func TestNewWorkspaceBundleMissingMember(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	dropRecipe(t, f.home, "rust")
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	if !strings.Contains(doc, `disabled title="member &#39;rust&#39; has no recipe"`) {
		t.Errorf("swdev chip must render disabled with its reason:\n%s", doc)
	}
	if strings.Contains(doc, `data-bundle="swdev" data-members="" aria-pressed="true"`) {
		t.Error("a missing-member bundle must not be preselectable")
	}
	// the preselect falls to the first valid bundle (chat, ∅) — the
	// base chip stands for it and presses on the empty selection
	if !strings.Contains(doc, `data-bundle="base" data-members="" aria-pressed="true"`) {
		t.Error("the preselect must fall to the first valid bundle (∅ — base)")
	}
}

// The units multi-select (spec §9 WP-3): flat alphabetical checkbox list
// over the discovered units, each entry carrying the live cached marker;
// invalid units render disabled with their reason; the hidden
// deactivation sentinel rides the row.
func TestNewWorkspaceUnitsRow(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	// one invalid recipe renders disabled with its reason
	if err := os.WriteFile(filepath.Join(tcRootOf(f.home), "recipes", "bad-tool.Dockerfile"),
		[]byte("COPY a b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()

	// flat alphabetical: cpp before go before java before rust before usb
	order := []string{`value="cpp"`, `value="go"`, `value="java"`, `value="rust"`, `value="usb"`}
	last := -1
	for _, w := range order {
		i := strings.Index(doc, w)
		if i < 0 {
			t.Fatalf("units row misses %s:\n%s", w, doc)
		}
		if i < last {
			t.Errorf("%s renders before its alphabetical predecessor", w)
		}
		last = i
	}
	// the swdev members are checked, everything else is not
	for _, id := range []string{"cpp", "go", "java", "rust"} {
		if !strings.Contains(doc, `value="`+id+`" checked`) {
			t.Errorf("unit %s must render checked", id)
		}
	}
	if !strings.Contains(doc, `value="usb">`) && !strings.Contains(doc, `value="usb" >`) {
		if strings.Contains(doc, `value="usb" checked`) {
			t.Error("a non-member unit must not render checked")
		}
	}
	// invalid unit: disabled + reason visible
	if !strings.Contains(doc, `value="bad-tool" disabled`) {
		t.Error("the invalid unit must render disabled")
	}
	if !strings.Contains(doc, "COPY is refused") {
		t.Error("the invalid unit must render its reason")
	}
	// live cached markers: every unit cached under the all-exists fake
	if n := strings.Count(doc, `>cached</span>`); n != 24 {
		t.Errorf("cached markers = %d, want 24", n)
	}
	if !strings.Contains(doc, ">4 of 25 selected<") {
		t.Errorf("count header must read n of m over all discovered units:\n%s", doc)
	}
}

// The cached markers are live: a unit whose component image is missing
// renders without the marker.
func TestNewWorkspaceUnitsCachedMarkers(t *testing.T) {
	f := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "podman" && len(args) >= 3 && args[0] == "image" && args[1] == "exists" &&
			strings.Contains(args[2], "tc-go") {
			return "", errTestImageMissing
		}
		return imageExistsScript(true)(name, args)
	})
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	goLabel := doc[strings.Index(doc, `value="go"`):]
	goLabel = goLabel[:strings.Index(goLabel, "</label>")]
	if strings.Contains(goLabel, ">cached</span>") {
		t.Error("a missing component image must not render the cached marker")
	}
	cppLabel := doc[strings.Index(doc, `value="cpp"`):]
	cppLabel = cppLabel[:strings.Index(cppLabel, "</label>")]
	if !strings.Contains(cppLabel, ">cached</span>") {
		t.Error("a built component image must render the cached marker")
	}
}

func readAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	buf := new(strings.Builder)
	b := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(b)
		buf.Write(b[:n])
		if err != nil {
			break
		}
	}
	return buf.String()
}

// registryAddRequest builds a registry entry for a wizard-named workspace.
func registryAddRequest(name, home string) registry.AddRequest {
	return registry.AddRequest{Name: name, Path: registry.CanonicalPath(home + "/ws/" + name), GitTracking: "none"}
}

// --- Slice 4: the create chain (confirm=1) ----------------------------------

// bashCalls extracts the recorded bash script invocations.
func bashCalls(f createFixture) [][]string {
	var out [][]string
	for _, c := range f.fake.Calls {
		if c.Name == "bash" && len(c.Args) > 0 {
			out = append(out, c.Args)
		}
	}
	return out
}

func (f createFixture) confirm(t *testing.T, vals url.Values) string {
	t.Helper()
	vals.Set("confirm", "1")
	resp := f.postForm(t, vals)
	defer resp.Body.Close()
	return readAll(t, resp)
}

// waitDone drains SSE events until the chain's terminal workspace event
// and returns its state ("done"/"failed") plus every line event payload
// seen along the way — the sync point that makes on-disk assertions
// deterministic.
func waitDone(t *testing.T, sse *bufio.Reader) (string, []string) {
	t.Helper()
	var lines []string
	for i := 0; i < 100; i++ {
		ev := readEvent(t, sse)
		switch {
		case ev["event"] == "line":
			if !strings.Contains(ev["data"], `"op":`) {
				t.Errorf("line event without op id: %v", ev["data"])
			}
			lines = append(lines, ev["data"])
		case ev["event"] == "workspace" && strings.Contains(ev["data"], `"state":`):
			if strings.Contains(ev["data"], `"state":"done"`) {
				return "done", lines
			}
			if strings.Contains(ev["data"], `"state":"failed"`) {
				return "failed", lines
			}
			t.Fatalf("workspace event = %v", ev["data"])
		}
	}
	t.Fatal("no terminal workspace event")
	return "", nil
}

// sseReader opens the multiplexed stream before the launch so every
// chain line is captured from the start.
func sseReader(t *testing.T, s *Server) *bufio.Reader {
	t.Helper()
	resp, err := http.Get(s.URL() + "events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return bufio.NewReader(resp.Body)
}

// A confirmed Blank/none create runs ONE chain — exactly one script
// (init-workspace.sh at the derived root, TUI argument vector) — records
// the §6 presets in sandbox_config.json, registers the workspace, and
// streams the chain into the log pane via SSE line events keyed by the
// op ID, closing with a workspace event.
func TestCreateChainBlank(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	f.seedCatalog(t) // catalogs present but untouched (none/none)

	sse := sseReader(t, f.s)

	doc := f.confirm(t, f.blankForm())
	if !strings.Contains(doc, `data-role="create-log"`) {
		t.Errorf("launch response misses the log pane:\n%s", doc)
	}
	if !strings.Contains(doc, "disabled") {
		t.Errorf("launch response leaves the form editable:\n%s", doc)
	}
	if state, lines := waitDone(t, sse); state != "done" {
		t.Fatalf("chain state = %s, want done", state)
	} else if len(lines) == 0 {
		t.Error("chain streamed no lines") // step headers at minimum
	}

	// one script, exactly the TUI invocation vector
	calls := bashCalls(f)
	if len(calls) != 1 {
		t.Fatalf("bash calls = %v, want exactly [init-workspace.sh <root>]", calls)
	}
	root := registry.CanonicalPath(f.home + "/ws/demo")
	want := []string{f.s.deps.InitScript, root}
	for i, w := range want {
		if calls[0][i] != w {
			t.Fatalf("init args = %v, want %v", calls[0], want)
		}
	}

	// sandbox_config.json records the §6 presets
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatalf("sandbox_config.json: %v", err)
	}
	if !cfg.ToolchainsStored || !slices.Equal(cfg.Toolchains, []string{"cpp", "go", "java", "rust"}) ||
		cfg.StartOption != "web" || cfg.UseWebsearch || !cfg.UseSearxng || !cfg.UseContext7 ||
		cfg.AIProvider != "none" || cfg.WorkspaceSource != "empty" || cfg.VCSTracking != "none" ||
		len(cfg.ContainerModes) != 0 {
		t.Fatalf("presets not recorded: %+v", cfg)
	}
	raw, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"search_mode"`) {
		t.Fatalf("creation must not record the retired search_mode key:\n%s", raw)
	}
	if cfg.UseStt {
		t.Fatalf("Create default OFF must survive a post without use_stt fields: %+v", cfg)
	}

	// the registry entry (workspaces.json, registered stopped)
	reg := &registry.Registry{Home: f.home}
	ws, err := reg.ByName("demo")
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	if ws.Path != root || ws.ContainerStatus != "stopped" || ws.GitTracking != "none" || ws.RepoURL != "" {
		t.Fatalf("registry entry = %+v", ws)
	}
}

// The wizard's dictation checkbox (#167, D9 patch semantics; ADR-0036
// amendment): the patch runs only when the row rendered (use_stt_present)
// — a fieldless post keeps the Create default (OFF), a checked post
// writes true (explicit opt-in), an unchecked post writes false. use_stt
// never joins container_modes and offline+stt refuses nowhere (silent
// skip at start time).
func TestCreateChainSttPatchSemantics(t *testing.T) {
	// Advanced, unchecked → false lands.
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals.Set("use_searxng_present", "1") // searxng+offline would refuse — not the point here
	vals.Set("offline", "on")            // dictation next to offline stays silent (no refusal)
	vals.Set("use_stt_present", "1")     // the row rendered, checkbox absent = unchecked
	f.confirm(t, vals)
	waitDone(t, sse)
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseStt {
		t.Fatalf("unchecked wizard checkbox must write use_stt=false: %+v", cfg)
	}
	if len(cfg.ContainerModes) != 1 || cfg.ContainerModes[0] != "offline" {
		t.Fatalf("use_stt must not join container_modes; modes = %v", cfg.ContainerModes)
	}

	// Checked → true written explicitly (an explicit opt-in now, not the
	// default); offline + dictation refuses nowhere.
	f2 := newCreateFixture(t, imageExistsScript(true))
	sse2 := sseReader(t, f2.s)
	vals2 := f2.blankForm()
	vals2.Set("use_searxng_present", "1")
	vals2.Set("offline", "on")
	vals2.Set("use_stt", "on")
	vals2.Set("use_stt_present", "1")
	f2.confirm(t, vals2)
	if state, _ := waitDone(t, sse2); state != "done" {
		t.Fatal("offline+stt wizard post must not refuse")
	}
	root2 := registry.CanonicalPath(f2.home + "/ws/demo")
	cfg2, err := sandboxcfg.Read(sandboxcfg.Path(root2), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg2.UseStt {
		t.Fatalf("checked wizard checkbox must write use_stt=true: %+v", cfg2)
	}
}

// Creation records the Add Ons toggles (ADR 0049, #231): a Standard
// post carries the §6 preset — OpenCode Websearch off, SearXNG on,
// Context7 on — in the literal hidden preset fields (recorded from the
// POST, not the server default; the default only backstops a fieldless
// post), an Advanced post records the toggled values instead. Dictation
// keeps its D9 patch semantics (unchanged, ADR-0036).
func TestCreateChainRecordsAddOnToggles(t *testing.T) {
	// Standard: the hidden preset fields post the §6 preset —
	// materialized as the three booleans beside use_stt.
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals.Set("use_websearch", "off")
	vals.Set("use_websearch_present", "1")
	vals.Set("use_searxng", "on")
	vals.Set("use_searxng_present", "1")
	vals.Set("use_context7", "on")
	vals.Set("use_context7_present", "1")
	f.confirm(t, vals)
	waitDone(t, sse)
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseWebsearch || !cfg.UseSearxng || !cfg.UseContext7 {
		t.Fatalf("Standard create must record the §6 preset (websearch off, searxng on, context7 on): %+v", cfg)
	}
	raw, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"use_websearch": false`, `"use_searxng": true`, `"use_context7": true`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("created sandbox_config.json misses %q:\n%s", want, raw)
		}
	}

	// Advanced: every switch unchecked records off — the per-toggle
	// sentinel decides, not the checkbox.
	f2 := newCreateFixture(t, imageExistsScript(true))
	sse2 := sseReader(t, f2.s)
	vals = f2.blankForm()
	vals.Set("use_websearch_present", "1") // rendered, checkbox absent = unchecked
	vals.Set("use_searxng_present", "1")
	vals.Set("use_context7_present", "1")
	f2.confirm(t, vals)
	waitDone(t, sse2)
	root2 := registry.CanonicalPath(f2.home + "/ws/demo")
	cfg2, err := sandboxcfg.Read(sandboxcfg.Path(root2), tcRootOf(f2.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.UseWebsearch || cfg2.UseSearxng || cfg2.UseContext7 {
		t.Fatalf("toggled-off Advanced post must record off: %+v", cfg2)
	}

	// Advanced: every switch checked records on.
	f3 := newCreateFixture(t, imageExistsScript(true))
	sse3 := sseReader(t, f3.s)
	vals3 := f3.blankForm()
	vals3.Set("use_websearch", "on")
	vals3.Set("use_websearch_present", "1")
	vals3.Set("use_searxng", "on")
	vals3.Set("use_searxng_present", "1")
	vals3.Set("use_context7", "on")
	vals3.Set("use_context7_present", "1")
	f3.confirm(t, vals3)
	waitDone(t, sse3)
	root3 := registry.CanonicalPath(f3.home + "/ws/demo")
	cfg3, err := sandboxcfg.Read(sandboxcfg.Path(root3), tcRootOf(f3.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg3.UseWebsearch || !cfg3.UseSearxng || !cfg3.UseContext7 {
		t.Fatalf("toggled-on Advanced post must record on: %+v", cfg3)
	}
}

// The SearXNG toggle keeps the ADR-0026 exclusions at the wizard POST
// (#231): a toggled-on SearXNG next to the proxy or offline mode is
// refused with the settings screen's message; websearch-on + proxy and
// both-off + proxy stay legal.
func TestCreateValidationAddOnRefusals(t *testing.T) {
	post := func(mut func(url.Values)) (string, createFixture) {
		f := newCreateFixture(t, imageExistsScript(true))
		vals := f.blankForm()
		mut(vals)
		resp := f.postForm(t, vals)
		return readAll(t, resp), f
	}
	// refused: searxng toggled on with the proxy — nothing runs, no confirm
	doc, f := post(func(v url.Values) {
		v.Set("proxy", "yes")
		v.Set("use_searxng", "on")
		v.Set("use_searxng_present", "1")
	})
	if !strings.Contains(doc, "SearXNG needs network — it excludes the proxy and offline mode") {
		t.Errorf("searxng+proxy post not refused:\n%s", doc)
	}
	if strings.Contains(doc, `data-role="create-confirm"`) {
		t.Error("a refused add-on combination must not reach the confirm popup")
	}
	for _, c := range f.fake.Calls {
		if c.Name == "bash" {
			t.Fatalf("no script may run on a refused payload: %v", c)
		}
	}
	// refused: searxng toggled on with offline
	doc, _ = post(func(v url.Values) {
		v.Set("offline", "on")
		v.Set("use_searxng", "on")
		v.Set("use_searxng_present", "1")
	})
	if !strings.Contains(doc, "SearXNG needs network") {
		t.Errorf("searxng+offline post not refused:\n%s", doc)
	}
	// legal: websearch toggled on with the proxy — the confirm renders
	doc, _ = post(func(v url.Values) {
		v.Set("proxy", "yes")
		v.Set("use_websearch", "on")
		v.Set("use_websearch_present", "1")
		v.Set("use_searxng_present", "1") // unchecked → off
	})
	if !strings.Contains(doc, `data-role="create-confirm"`) {
		t.Errorf("websearch+proxy must be legal:\n%s", doc)
	}
	// legal: both search toggles off with the proxy
	doc, _ = post(func(v url.Values) {
		v.Set("proxy", "yes")
		v.Set("use_searxng_present", "1") // unchecked → off
	})
	if !strings.Contains(doc, `data-role="create-confirm"`) {
		t.Errorf("no-search + proxy must be legal:\n%s", doc)
	}
}

// The confirm round-trip and the Back re-render carry the Add Ons
// toggles (#231): the popup's hidden fields repost the toggles' values
// with their sentinels (an unchecked switch round-trips its sentinel
// only), and the Back button re-renders the form with the entered
// switch states — the wizard draft outlives the round-trip.
func TestCreateConfirmAddOnsRoundTrip(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	postForm(t, f.s.URL()+"settings", map[string]string{"display_mode": "advanced"})
	vals := f.blankForm()
	vals.Set("use_websearch", "on")
	vals.Set("use_websearch_present", "1")
	vals.Set("use_searxng_present", "1")  // unchecked → off
	vals.Set("use_context7_present", "1") // unchecked → off
	doc := readAll(t, f.postForm(t, vals))
	for _, want := range []string{
		`name="use_websearch" value="on"`,
		`name="use_websearch_present" value="1"`,
		`name="use_searxng_present" value="1"`, // the sentinel alone carries "off"
		`name="use_context7_present" value="1"`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("confirm round-trip misses %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `name="use_searxng" value="`) {
		t.Errorf("an unchecked switch must round-trip only its sentinel:\n%s", doc)
	}

	// Back: the entered switch states re-render (draft restore).
	vals.Set("confirm", "") // the popup's Back button posts confirm empty
	form := readAll(t, f.postForm(t, vals))
	for _, want := range []string{
		`name="use_websearch" value="on" checked`,
	} {
		if !strings.Contains(form, want) {
			t.Errorf("Back re-render misses %q:\n%s", want, form)
		}
	}
	for _, unchecked := range []string{"use_searxng", "use_context7"} {
		if strings.Contains(form, `name="`+unchecked+`" value="on" checked`) {
			t.Errorf("Back must restore %s unchecked:\n%s", unchecked, form)
		}
	}

	// And the round-tripped payload confirms to the recorded toggles.
	sse := sseReader(t, f.s)
	vals.Set("confirm", "1")
	resp := f.postForm(t, vals)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm status = %d", resp.StatusCode)
	}
	resp.Body.Close()
	waitDone(t, sse)
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.UseWebsearch || cfg.UseSearxng || cfg.UseContext7 {
		t.Fatalf("the round-tripped toggles must record unchanged: %+v", cfg)
	}
}

// The first start of a freshly created workspace runs exactly the
// recorded toggles (#231): the stored §6 preset (OpenCode Websearch
// off, SearXNG on) flows through the #229 flag builders onto every
// start vector.
func TestCreateFirstStartArgVector(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	f.confirm(t, f.blankForm()) // Standard, fieldless add-ons → §6 preset recorded
	waitDone(t, sse)
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UseWebsearch || !cfg.UseSearxng || !cfg.UseContext7 {
		t.Fatalf("precondition: the recorded toggles = %+v", cfg)
	}
	got := openworkspace.StartArgs(root, cfg, "abc123def456", "web")
	for _, want := range [][]string{{"--use_websearch", "off"}, {"--use_searxng", "on"}, {"--use_context7", "on"}} {
		i := slices.Index(got, want[0])
		if i < 0 || i+1 >= len(got) || got[i+1] != want[1] {
			t.Errorf("first-start vector = %v, want %s %s", got, want[0], want[1])
		}
	}
	if slices.Contains(got, "--search_mode") {
		t.Errorf("the retired --search_mode flag must not ride the vector: %v", got)
	}
	if !slices.Contains(got, "--start_web") || got[len(got)-1] != "--detach" {
		t.Errorf("first-start vector = %v, want the web variant ending --detach", got)
	}
}

// From Repo: the URL rides the init invocation and the stored truth.
func TestCreateChainFromRepo(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals.Set("source", "repo")
	vals.Set("repo_url", "https://github.com/u/demo.git")
	f.confirm(t, vals)
	waitDone(t, sse)

	calls := bashCalls(f)
	if len(calls) != 1 || calls[0][0] != f.s.deps.InitScript {
		t.Fatalf("bash calls = %v", calls)
	}
	if !slices.Contains(calls[0], "--repo_url") {
		t.Fatalf("init args miss --repo_url: %v", calls[0])
	}
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.WorkspaceSource != "cloned" || cfg.RepoURL != "https://github.com/u/demo.git" {
		t.Fatalf("repo facts not recorded: %+v", cfg)
	}
	reg := &registry.Registry{Home: f.home}
	if ws, err := reg.ByName("demo"); err != nil || ws.RepoURL != "https://github.com/u/demo.git" {
		t.Fatalf("registry repo_url = %+v, %v", ws, err)
	}
}

// Agent kinds ride the TUI contract: chat → --workspace_kind chat; pkm
// pins the edition and the kind regardless of the posted edition.
func TestCreateChainAgentKinds(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals.Set("agent", "chat")
	f.confirm(t, vals)
	waitDone(t, sse)
	calls := bashCalls(f)
	if len(calls) != 1 || !slices.Contains(calls[0], "chat") {
		t.Fatalf("chat init args = %v", calls)
	}
	root := registry.CanonicalPath(f.home + "/ws/demo")
	raw, err := os.ReadFile(sandboxcfg.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"workspace_kind": "chat"`) {
		t.Fatalf("chat kind not recorded: %s", raw)
	}

	f2 := newCreateFixture(t, imageExistsScript(true))
	sse2 := sseReader(t, f2.s)
	vals2 := f2.blankForm()
	vals2.Set("agent", "pkm")
	vals2.Set("toolchain", "cpp") // the posted selection is ignored — pkm pins base only
	f2.confirm(t, vals2)
	waitDone(t, sse2)
	calls2 := bashCalls(f2)
	if len(calls2) != 1 || !slices.Contains(calls2[0], "pkm") {
		t.Fatalf("pkm init args = %v", calls2)
	}
	root2 := registry.CanonicalPath(f2.home + "/ws/demo")
	if cfg, err := sandboxcfg.Read(sandboxcfg.Path(root2), tcRootOf(f2.home)); err != nil || !cfg.ToolchainsStored || len(cfg.Toolchains) != 0 {
		t.Fatalf("pkm selection = %+v (want the materialized empty set), %v", cfg, err)
	}
}

// Build semantics per the TUI contract: set image missing + Build now →
// the build script first, then init; Build later → init directly
// (registered stopped); a failed build stops the chain — no init, no
// registration, the failure lands in the streamed log. The queued
// Build-now op re-keys onto build-images.sh with #206.
func TestCreateChainBuildSemantics(t *testing.T) {
	// Build now
	f := newCreateFixture(t, buildMakesImageScript())
	sse := sseReader(t, f.s)
	vals := f.blankForm()
	vals.Set("build", "now")
	f.confirm(t, vals)
	waitDone(t, sse)
	calls := bashCalls(f)
	if len(calls) != 2 || calls[0][0] != f.s.deps.BuildImagesScript ||
		calls[0][1] != "--set" || calls[0][2] != "cpp,go,java,rust" {
		t.Fatalf("build-now calls = %v, want [build-images.sh --set cpp,go,java,rust, init…]", calls)
	}
	if calls[1][0] != f.s.deps.InitScript {
		t.Fatalf("build-now tail = %v", calls)
	}

	// Build later
	f2 := newCreateFixture(t, imageExistsScript(false))
	sse2 := sseReader(t, f2.s)
	vals2 := f2.blankForm()
	vals2.Set("build", "later")
	f2.confirm(t, vals2)
	waitDone(t, sse2)
	if calls2 := bashCalls(f2); len(calls2) != 1 || calls2[0][0] != f2.s.deps.InitScript {
		t.Fatalf("build-later calls = %v", calls2)
	}

	// Build failure stops the chain before init
	f3 := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 0 && strings.HasSuffix(args[0], "build-images.sh") {
			return "build exploded", errors.New("exit status 1")
		}
		return imageExistsScript(false)(name, args)
	})
	sse3 := sseReader(t, f3.s)
	vals3 := f3.blankForm()
	vals3.Set("build", "now")
	f3.confirm(t, vals3)
	if state, lines := waitDone(t, sse3); state != "failed" {
		t.Fatalf("failed build: chain state = %s", state)
	} else if !slices.ContainsFunc(lines, func(l string) bool {
		return strings.Contains(l, "build exploded") ||
			strings.Contains(l, "Build failed")
	}) {
		t.Errorf("failure not streamed: %v", lines)
	}
	if calls3 := bashCalls(f3); len(calls3) != 1 {
		t.Fatalf("failed build must stop the chain: %v", calls3)
	}
	reg := &registry.Registry{Home: f3.home}
	if _, err := reg.ByName("demo"); err == nil {
		t.Fatal("failed build must not register the workspace")
	}

	// Base-only selection (pkm pins the empty set): the missing base-only
	// set image assembles via the empty ids arg ("" = base-only set).
	f4 := newCreateFixture(t, buildMakesImageScript())
	sse4 := sseReader(t, f4.s)
	vals4 := f4.blankForm()
	vals4.Set("agent", "pkm")
	vals4.Del("toolchain")
	vals4.Set("build", "now")
	f4.confirm(t, vals4)
	waitDone(t, sse4)
	calls4 := bashCalls(f4)
	if len(calls4) != 2 || calls4[0][0] != f4.s.deps.BuildImagesScript ||
		calls4[0][1] != "--set" || calls4[0][2] != "" {
		t.Fatalf("base-only build-now calls = %v, want [build-images.sh --set \"\", init…]", calls4)
	}
	if calls4[1][0] != f4.s.deps.InitScript {
		t.Fatalf("base-only build-now tail = %v", calls4)
	}
}

// --- Slice 2: the selects are fed from the catalogs ------------------------

// A valid wizard payload (confirm round 1) renders the create-summary
// confirmation (§9 carries the TUI confirm set 1:1) — no chain runs yet.
// The add-ons line (#231, ADR 0049) lists all four switches' on/off
// state in one line, replacing the separate search + dictation lines.
func TestCreateConfirmSummary(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	resp := f.postForm(t, f.blankForm())
	doc := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if !strings.Contains(doc, `data-role="create-confirm"`) {
		t.Fatalf("no confirm popup rendered:\n%s", doc)
	}
	for _, want := range []string{
		"name: demo",
		"path: " + f.home + "/ws/demo",
		"toolchains: cpp, go, java, rust",
		"add-ons: dictation off, OpenCode Websearch off, SearXNG on, Context7 on", // the §6 preset, one line
		"proxy: off",   // the mode presets, always shown (ADR-0036 amendment)
		"offline: off", // proxy/stt ride images, HIL rides hardware —
		"CBM-UI: off",  // the user confirms them knowingly
		"HIL: off",
		"VCS tracking: none",
		"AI provider: none",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("confirm summary misses %q", want)
		}
	}
	for _, gone := range []string{"search: ", "dictation: off,"} {
		if strings.Contains(doc, gone) && !strings.Contains(doc, "add-ons: ") {
			t.Errorf("confirm must carry the single add-ons line, found %q without it", gone)
		}
	}
	if strings.Contains(doc, "search: ") {
		t.Errorf("the retired search line must not render:\n%s", doc)
	}
	for _, c := range f.fake.Calls {
		if c.Name == "bash" {
			t.Fatalf("no script may run before the confirm: %v", c)
		}
	}

	// A preset flipped on renders on, not just off (ADR-0036 amendment).
	vals := f.blankForm()
	vals.Set("hil", "on")
	vals.Set("use_stt", "on")
	vals.Set("use_stt_present", "1")
	doc = readAll(t, f.postForm(t, vals))
	for _, want := range []string{
		"HIL: on",
		"add-ons: dictation on, OpenCode Websearch off, SearXNG on, Context7 on",
		"proxy: off", "offline: off", "CBM-UI: off",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("confirm summary misses %q", want)
		}
	}

	// An Advanced post with toggled values summarizes the toggles' own
	// state (each rides its sentinel).
	vals2 := f.blankForm()
	vals2.Set("use_websearch", "on")
	vals2.Set("use_websearch_present", "1")
	vals2.Set("use_searxng_present", "1")  // unchecked → off
	vals2.Set("use_context7_present", "1") // unchecked → off
	doc = readAll(t, f.postForm(t, vals2))
	if !strings.Contains(doc, "add-ons: dictation off, OpenCode Websearch on, SearXNG off, Context7 off") {
		t.Errorf("toggled Advanced post must summarize the toggles' state:\n%s", doc)
	}
}

// A base-only selection (chat/pkm, or a custom empty list) summarizes
// honestly in the confirm popup.
func TestCreateConfirmBaseOnlySummary(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	vals := f.blankForm()
	vals.Del("toolchain")
	vals.Set("units_present", "1")
	doc := readAll(t, f.postForm(t, vals))
	if !strings.Contains(doc, "toolchains: base only") {
		t.Errorf("confirm misses the base-only summary:\n%s", doc)
	}
}

// The image-missing contract (spec §9 WP-3): when the selection's set
// image is not built, the confirm carries the "image build:" decision
// line with the honest members summary — counts, no time estimates.
func TestCreateConfirmImageBuildLine(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(false))
	doc := readAll(t, f.postForm(t, f.blankForm()))
	for _, want := range []string{
		"image build: Build now — 4 of 4 toolchains need building plus the set image",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("confirm misses the image build decision line %q:\n%s", want, doc)
		}
	}

	// Build later carries the same summary under its own decision
	f2 := newCreateFixture(t, imageExistsScript(false))
	vals := f2.blankForm()
	vals.Set("build", "later")
	doc = readAll(t, f2.postForm(t, vals))
	if !strings.Contains(doc, "image build: Build later — 4 of 4 toolchains need building plus the set image") {
		t.Errorf("confirm misses the Build later line:\n%s", doc)
	}

	// a base-only set summarizes as the base-only image
	f3 := newCreateFixture(t, imageExistsScript(false))
	vals3 := f3.blankForm()
	vals3.Del("toolchain")
	vals3.Set("units_present", "1")
	doc = readAll(t, f3.postForm(t, vals3))
	if !strings.Contains(doc, "image build: Build now — the base-only set image") {
		t.Errorf("confirm misses the base-only build line:\n%s", doc)
	}

	// a cached set renders no build line at all
	f4 := newCreateFixture(t, imageExistsScript(true))
	doc = readAll(t, f4.postForm(t, f4.blankForm()))
	if strings.Contains(doc, "image build:") {
		t.Errorf("a cached set must not offer a build line:\n%s", doc)
	}
}

// The Build-plan row (spec §9 WP-3) keys to set-tag existence with the
// honest cost line — counts, never time estimates.
func TestCreateBuildPlanRow(t *testing.T) {
	// set image missing, nothing cached: builds 4 of 4 + the assembly
	f := newCreateFixture(t, imageExistsScript(false))
	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	for _, want := range []string{
		`data-row="image_build"`,
		`name="build" value="now"`,
		`name="build" value="later"`,
		"the set image is missing — Create builds 4 of 4 toolchains, then assembles the set image",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("build-plan row misses %q:\n%s", want, doc)
		}
	}

	// one cached component: the cost line counts it honestly
	f2 := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "podman" && len(args) >= 3 && args[0] == "image" && args[1] == "exists" &&
			strings.Contains(args[2], "tc-cpp") {
			return "", nil // cpp's component image exists
		}
		return imageExistsScript(false)(name, args)
	})
	resp2, _ := http.Get(f2.s.URL() + "workspaces/new")
	doc2 := readAll(t, resp2)
	resp2.Body.Close()
	if !strings.Contains(doc2, "the set image is missing — Create builds 3 of 4 toolchains, then assembles the set image") {
		t.Errorf("cost line must count the cached component:\n%s", doc2)
	}

	// set image cached: the row never renders
	f3 := newCreateFixture(t, imageExistsScript(true))
	resp3, _ := http.Get(f3.s.URL() + "workspaces/new")
	doc3 := readAll(t, resp3)
	resp3.Body.Close()
	if strings.Contains(doc3, `data-row="image_build"`) {
		t.Errorf("a cached set must not render the build-plan row:\n%s", doc3)
	}
}

// Validation refusals re-render the form with the error — nothing runs.
func TestCreateValidationRefusals(t *testing.T) {
	cases := []struct {
		title string
		mut   func(url.Values)
		want  string
	}{
		{"bad name", func(v url.Values) { v.Set("name", "bad name!") }, "Invalid workspace name"},
		{"missing repo url", func(v url.Values) {
			v.Set("source", "repo")
			v.Set("repo_url", "")
		}, "Repo URL is required"},
		{"duplicate name", func(v url.Values) {}, "Duplicate workspace name"},
		{"searxng+proxy", func(v url.Values) { v.Set("proxy", "yes") }, "SearXNG needs network"},
		{"searxng+offline", func(v url.Values) { v.Set("offline", "on") }, "SearXNG needs network"},
		{"offline+cbm_ui", func(v url.Values) {
			v.Set("use_searxng_present", "1") // searxng off first — offline+cbm_ui refuses on its own
			v.Set("offline", "on")
			v.Set("cbm_ui", "on")
		}, "mutually exclusive"},
		// the refusal renders HTML-escaped (role=alert paragraph)
		{"unknown toolchain", func(v url.Values) { v.Set("toolchain", "bogus") }, "unknown toolchain &#39;bogus&#39;"},
		{"invalid toolchain", func(v url.Values) { v.Set("toolchain", "bad-tool") }, "unknown toolchain &#39;bad-tool&#39;"},
	}
	for _, tc := range cases {
		t.Run(tc.title, func(t *testing.T) {
			f := newCreateFixture(t, imageExistsScript(true))
			if tc.title == "invalid toolchain" {
				if err := os.WriteFile(filepath.Join(tcRootOf(f.home), "recipes", "bad-tool.Dockerfile"),
					[]byte("COPY a b\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tc.title == "duplicate name" {
				f.fake.Script = imageExistsScript(true)
			}
			vals := f.blankForm()
			tc.mut(vals)
			if tc.title == "duplicate name" {
				// pre-register the name directly in the registry
				reg := f.s.registry()
				if err := reg.CreateWorkspacesFile(); err != nil {
					t.Fatal(err)
				}
				if err := reg.AddWorkspace(registryAddRequest(vals.Get("name"), f.home)); err != nil {
					t.Fatal(err)
				}
			}
			resp := f.postForm(t, vals)
			doc := readAll(t, resp)
			if !strings.Contains(doc, tc.want) {
				t.Errorf("refusal misses %q:\n%s", tc.want, doc)
			}
			if strings.Contains(doc, `data-role="create-confirm"`) {
				t.Error("a refused payload must not reach the confirm popup")
			}
			for _, c := range f.fake.Calls {
				if c.Name == "bash" {
					t.Fatalf("no script may run on a refused payload: %v", c)
				}
			}
		})
	}
}

// The VCS and AI-provider selects list the catalog entries (§8); an
// empty catalog leaves "none" the only choice — entries are created in
// the catalog screens (Workspace › VCS Tracker / AI-Provider, #227),
// never inline in the wizard.
func TestNewWorkspaceSelectsFeedFromCatalogs(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))

	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	empty := readAll(t, resp)
	resp.Body.Close()
	if !strings.Contains(empty, `<option value="none" selected>none</option>`) {
		t.Error("empty catalog: selects must default to none")
	}

	f.seedCatalog(t)
	resp2, _ := http.Get(f.s.URL() + "workspaces/new")
	fed := readAll(t, resp2)
	resp2.Body.Close()
	for _, want := range []string{`value="GitHub Work"`, `>GitHub Work`, `value="ACME AI"`, `>ACME AI`} {
		if !strings.Contains(fed, want) {
			t.Errorf("seeded catalog: fragment misses %q", want)
		}
	}
}

// A crafted vcs=new / provider=new POST (the inline-new rows are gone
// from the form) fails soft: the confirm summary records none for both
// and nothing is captured into the catalog.
func TestCreateCraftedNewFailsSoft(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	vals := f.blankForm()
	vals.Set("vcs", "new")
	vals.Set("vcs_kind", "gitlab_self")
	vals.Set("vcs_host", "git.example.org")
	vals.Set("provider", "new")
	vals.Set("provider_name", "Crafted")
	vals.Set("provider_endpoint", "https://api.crafted.example/v1")
	vals.Set("provider_token", "crafted-tok")
	doc := readAll(t, f.postForm(t, vals))
	if !strings.Contains(doc, `data-role="create-confirm"`) {
		t.Fatalf("crafted new must fail soft into the confirm:\n%s", doc)
	}
	for _, want := range []string{"VCS tracking: none", "AI provider: none"} {
		if !strings.Contains(doc, want) {
			t.Errorf("confirm misses %q:\n%s", want, doc)
		}
	}
	if d := catalogs.Read(f.home); len(d.Trackers) != 0 || len(d.Providers) != 0 {
		t.Errorf("crafted new must not write the catalog: %+v %+v", d.Trackers, d.Providers)
	}
}

// Retired-kind entries are hidden from the wizard's pick list
// (ADR-0038): a stale kind:"other" catalog row never renders as an
// option, and a crafted POST naming it fails soft — none tracking, no
// credential write.
func TestCreateWizardHidesRetiredKindEntries(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	f.seedCatalog(t)
	d := catalogs.Read(f.home)
	d.Trackers = append(d.Trackers, catalogs.Tracker{Name: "Gitea", Kind: catalogs.KindOther, Host: "git.example.com"})
	if err := catalogs.WriteFile(f.home, d); err != nil {
		t.Fatal(err)
	}

	resp, _ := http.Get(f.s.URL() + "workspaces/new")
	doc := readAll(t, resp)
	resp.Body.Close()
	if !strings.Contains(doc, `value="GitHub Work"`) {
		t.Fatalf("valid entries must stay listed:\n%s", doc)
	}
	if strings.Contains(doc, `value="Gitea"`) {
		t.Fatalf("retired-kind entry must be hidden from the wizard:\n%s", doc)
	}

	// A crafted pick of the hidden entry fails soft to none.
	vals := f.blankForm()
	vals.Set("vcs", "Gitea")
	vals.Set("vcs_token", "tok")
	doc = readAll(t, f.postForm(t, vals))
	if !strings.Contains(doc, `data-role="create-confirm"`) {
		t.Fatalf("crafted pick must fail soft into the confirm:\n%s", doc)
	}
	if !strings.Contains(doc, "VCS tracking: none") {
		t.Fatalf("crafted pick must read back as none:\n%s", doc)
	}

	// The confirmed create writes no credentials and records none.
	doc = f.confirm(t, vals)
	_ = doc
	waitForNoOp(t, f)
	for _, c := range bashCalls(f) {
		if slices.Contains(c, "vcs-credentials") {
			t.Fatalf("retired-kind pick must not write credentials: %v", c)
		}
	}
	root := registry.CanonicalPath(f.home + "/ws/demo")
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.VCSTracking != "none" {
		t.Fatalf("vcs_tracking = %q, want none", cfg.VCSTracking)
	}
}

// Credential order per the TUI contract: picking a catalog tracker +
// provider materializes today's ordinary per-workspace configuration —
// vcs-credentials → git-identity → ai-provider → opencode-config, each
// argument vector exactly as the TUI builds it. The typed tokens land
// only in the existing credential flows, never in the catalog.
func TestCreateChainCredentialOrder(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	f.seedCatalog(t)
	sse := sseReader(t, f.s)

	vals := f.blankForm()
	vals.Set("vcs", "GitHub Work")
	vals.Set("vcs_token", "vcs-secret-1")
	vals.Set("provider", "ACME AI")
	vals.Set("provider_token", "provider-secret-2")
	f.confirm(t, vals)
	if state, lines := waitDone(t, sse); state != "done" {
		t.Fatalf("chain state = %s (%v)", state, lines)
	}

	root := registry.CanonicalPath(f.home + "/ws/demo")
	calls := bashCalls(f)
	want := [][]string{
		{f.s.deps.ConfigureScript, "vcs-credentials", "github", root, "--token", "vcs-secret-1"},
		{f.s.deps.ConfigureScript, "git-identity", root, "--name", "ada", "--email", "ada@example.com"},
		{f.s.deps.ConfigureScript, "ai-provider", root, "--name", "ACME AI",
			"--endpoint", "https://api.acme.example/v1", "--token", "provider-secret-2"},
		{f.s.deps.ConfigureScript, "opencode-config", root, "--id", "acme-ai",
			"--name", "ACME AI", "--endpoint", "https://api.acme.example/v1"},
	}
	if len(calls) != len(want)+1 { // + init
		t.Fatalf("bash calls = %v, want init + %d configure steps", calls, len(want))
	}
	for i, c := range want {
		if !equalArgs(calls[i+1], c) {
			t.Errorf("call %d = %v, want %v", i+1, calls[i+1], c)
		}
	}

	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AIProvider != "acme-ai" || cfg.VCSTracking != "github.com" {
		t.Fatalf("materialized config = %+v", cfg)
	}
	reg := &registry.Registry{Home: f.home}
	if ws, err := reg.ByName("demo"); err != nil || ws.GitTracking != "github.com" {
		t.Fatalf("registry git_tracking = %+v, %v", ws, err)
	}

	// the tokens never touch the catalog (§8: entries stay token-free)
	raw, err := os.ReadFile(config.Paths{Home: f.home}.CatalogsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "vcs-secret-1") || strings.Contains(string(raw), "provider-secret-2") {
		t.Fatal("a token leaked into catalogs.json")
	}
}

// The Pi config mirror (#219): a workspace created with pi-agent in the
// posted selection re-seeds the .pi_data mirror right after the
// OpenCode config write — one extra configure-workspace.sh step whose
// failure never fails the chain (the seeder retries on the next
// container start). A selection without pi-agent runs no Pi step (the
// credential-order vectors above stay exactly as pinned).
func TestCreateChainSeedsPiMirror(t *testing.T) {
	f := newCreateFixture(t, imageExistsScript(true))
	if err := os.WriteFile(filepath.Join(tcRootOf(f.home), "recipes", "pi-agent.Dockerfile"),
		[]byte(tcRecipeFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	sse := sseReader(t, f.s)

	vals := f.blankForm()
	vals["toolchain"] = []string{"pi-agent"}
	f.confirm(t, vals)
	if state, lines := waitDone(t, sse); state != "done" {
		t.Fatalf("chain state = %s (%v)", state, lines)
	}
	root := registry.CanonicalPath(f.home + "/ws/demo")
	var pi bool
	for _, c := range bashCalls(f) {
		if equalArgs(c, []string{f.s.deps.ConfigureScript, "pi-config", root}) {
			pi = true
		}
	}
	if !pi {
		t.Fatalf("a pi-agent selection must re-seed the Pi mirror:\n%v", bashCalls(f))
	}

	// The seeder's failure never fails the chain — the workspace is
	// still created and registered, the mirror retries on the next start.
	f2 := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 1 && args[1] == "pi-config" {
			return "seed boom\n", errors.New("exit status 1")
		}
		return "", nil
	})
	if err := os.WriteFile(filepath.Join(tcRootOf(f2.home), "recipes", "pi-agent.Dockerfile"),
		[]byte(tcRecipeFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	sse2 := sseReader(t, f2.s)
	vals = f2.blankForm()
	vals["toolchain"] = []string{"pi-agent"}
	f2.confirm(t, vals)
	if state, lines := waitDone(t, sse2); state != "done" {
		t.Fatalf("chain state = %s (%v)", state, lines)
	}
	reg := &registry.Registry{Home: f2.home}
	if _, err := reg.ByName("demo"); err != nil {
		t.Fatalf("a failed mirror seed must not fail the workspace: %v", err)
	}

	// A selection without pi-agent runs no Pi step.
	f3 := newCreateFixture(t, imageExistsScript(true))
	sse3 := sseReader(t, f3.s)
	f3.confirm(t, f3.blankForm())
	if state, _ := waitDone(t, sse3); state != "done" {
		t.Fatalf("chain state = %s", state)
	}
	for _, c := range bashCalls(f3) {
		if slices.Contains(c, "pi-config") {
			t.Fatalf("a non-Pi selection must not run the Pi seeder: %v", c)
		}
	}
}

func equalArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Conflict semantics: confirms refuse while a chain is queued or running
// for the same workspace; chains for other workspaces run in parallel.
func TestCreateChainConflictSemantics(t *testing.T) {
	release := make(chan struct{})
	f := newCreateFixture(t, func(name string, args []string) (string, error) {
		if name == "bash" && len(args) > 1 && strings.HasSuffix(args[0], "init-workspace.sh") &&
			strings.HasSuffix(args[1], "/ws/demo") {
			<-release // the demo chain stays running until released
		}
		return "", nil
	})
	_ = f.confirm(t, f.blankForm()) // chain for "demo" is now running (blocked)

	// a second confirm for the same name refuses — nothing queues
	vals := f.blankForm()
	vals.Set("confirm", "1")
	resp := f.postForm(t, vals)
	doc := readAll(t, resp)
	resp.Body.Close()
	if !strings.Contains(doc, "already queued or running") {
		t.Errorf("second confirm not refused:\n%s", doc)
	}

	// another workspace's chain starts in parallel
	vals2 := f.blankForm()
	vals2.Set("name", "other")
	f.confirm(t, vals2)
	root := registry.CanonicalPath(f.home + "/ws/other")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sandboxcfg.Path(root)); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(f.home)); err != nil {
		t.Fatalf("parallel chain did not complete: %v", err)
	}

	close(release) // the first chain finishes
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		reg := &registry.Registry{Home: f.home}
		if _, err := reg.ByName("demo"); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	reg := &registry.Registry{Home: f.home}
	if _, err := reg.ByName("demo"); err != nil {
		t.Fatalf("first chain never completed: %v", err)
	}
}
