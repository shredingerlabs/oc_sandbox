// Package sandboxcfg implements the sandbox_config.json lifecycle with
// bash TUI parity: fixed create payload, field patches, and the
// whole-settings revisit rewrite as a single atomic write.
package sandboxcfg

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/shredingerlabs/oc-sandbox/internal/config"
	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
	"github.com/shredingerlabs/oc-sandbox/internal/jsonfmt"
)

// Search modes of a workspace (search_mode in sandbox_config.json).
// Absent key reads as SearchWebsearch so pre-existing workspaces keep
// today's built-in websearch behavior.
const (
	SearchNone      = "none"
	SearchWebsearch = "websearch"
	SearchSearxng   = "searxng"
)

// SearchModes are the valid search_mode values in display order.
var SearchModes = []string{SearchNone, SearchWebsearch, SearchSearxng}

// ValidSearchMode reports whether v is a known search_mode value.
func ValidSearchMode(v string) bool {
	for _, m := range SearchModes {
		if m == v {
			return true
		}
	}
	return false
}

// Config is the read view of sandbox_config.json. Absent optional fields
// fall back exactly like the bash jq reads: vcs_tracking // "none",
// use_proxy // false, use_stt // false, search_mode // "websearch",
// setup_* // false.
//
// The add-on booleans (ADR 0049) legacy-read lazily: an absent
// use_websearch/use_searxng derives from the stored search_mode
// (websearch → websearch on/searxng off; searxng → searxng on/websearch
// off; none → both off) and an absent use_context7 reads ON; a stored
// boolean always wins. The derivation is never rewritten — the first
// settings save materializes all three keys (that write is the
// migration).
//
// The toolchain selection follows the toolchain-sets migration read path
// (spec §10): a stored toolchains key is the new world; an absent key is
// legacy — the stored container_edition expands via the manifest bundle
// map (base → ∅; a bundle name → its members); an edition mapping to no
// bundle, or both fields absent, reads unresolved.
type Config struct {
	// Toolchains is the resolved selection, canonically sorted: the
	// stored ids when toolchains is present, else the legacy
	// container_edition expanded via the manifest bundle map. The empty
	// selection (∅) is valid — base, chat, pkm are base-only.
	// Meaningful only when Resolved.
	Toolchains []string
	// ToolchainsStored reports the new world: the file carries the
	// toolchains key.
	ToolchainsStored bool
	// LegacyEdition is the raw stored container_edition on a legacy read
	// ("" once toolchains is stored). Never written back — the first
	// settings write materializes toolchains and omits container_edition
	// (spec §10: that write is the whole migration).
	LegacyEdition string
	// Resolved reports whether Toolchains is meaningful. False is the
	// §10 unresolved state: LegacyEdition names a stored edition that
	// maps to no bundle, or — when LegacyEdition is "" — both fields
	// are absent (corrupt/foreign config).
	Resolved            bool
	ContainerModes      []string
	StartOption         string
	CBMAutoIndex        bool
	CBMAutoWatch        bool
	AIProvider          string
	WorkspaceSource     string
	WorkspaceKind       string
	RepoURL             string
	VCSTracking         string
	UseProxy            bool
	UseStt              bool
	SearchMode          string
	UseWebsearch        bool
	UseSearxng          bool
	UseContext7         bool
	SetupCloneComplete  bool
	SetupCBMComplete    bool
	SetupSkillsComplete bool
	SetupComplete       bool
	Version             string
}

// Path resolves the sandbox_config.json location for a workspace root.
func Path(projectRoot string) string {
	return filepath.Join(projectRoot, ".opencode_config", "sandbox_config.json")
}

// AllowlistPath resolves the workspace allowlist location for a
// workspace root (ADR 0034): alongside sandbox_config.json.
func AllowlistPath(projectRoot string) string {
	return filepath.Join(projectRoot, ".opencode_config", "allowlist.txt")
}

func readDoc(path string) (*jsonfmt.Doc, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return jsonfmt.Parse(data)
}

// Read loads sandbox_config.json with bash fallback semantics plus the
// toolchain-sets migration read path (spec §10). toolchainsRoot is the
// toolchains dir whose manifest.json carries the bundle map the legacy
// container_edition expands through.
func Read(path, toolchainsRoot string) (Config, error) {
	doc, err := readDoc(path)
	if err != nil {
		return Config{}, err
	}
	c := Config{
		ContainerModes:      []string{},
		StartOption:         doc.GetString("start_option", ""),
		CBMAutoIndex:        doc.GetBool("cbm_auto_index", false),
		CBMAutoWatch:        doc.GetBool("cbm_auto_watch", false),
		AIProvider:          doc.GetString("ai_provider", ""),
		WorkspaceSource:     doc.GetString("workspace_source", "empty"),
		WorkspaceKind:       doc.GetString("workspace_kind", "code"),
		RepoURL:             doc.GetString("repo_url", ""),
		VCSTracking:         doc.GetString("vcs_tracking", "none"),
		UseProxy:            doc.GetBool("use_proxy", false),
		UseStt:              doc.GetBool("use_stt", false),
		SearchMode:          doc.GetString("search_mode", SearchWebsearch),
		SetupCloneComplete:  doc.GetBool("setup_clone_complete", false),
		SetupCBMComplete:    doc.GetBool("setup_cbm_complete", false),
		SetupSkillsComplete: doc.GetBool("setup_skills_complete", false),
		SetupComplete:       doc.GetBool("setup_complete", false),
		Version:             doc.GetString("version", ""),
	}
	// The add-on booleans (ADR 0049): a stored boolean wins; an absent
	// one derives lazily from the stored search_mode (never rewritten —
	// the next settings save materializes all three keys).
	c.UseWebsearch = storedOr(doc, "use_websearch", c.SearchMode == SearchWebsearch)
	c.UseSearxng = storedOr(doc, "use_searxng", c.SearchMode == SearchSearxng)
	c.UseContext7 = storedOr(doc, "use_context7", true)
	if arr, ok := doc.GetArray("container_modes"); ok {
		for _, m := range arr {
			if s, ok := m.(string); ok {
				c.ContainerModes = append(c.ContainerModes, s)
			}
		}
	}
	c.Toolchains, c.ToolchainsStored, c.LegacyEdition, c.Resolved = readSelection(doc, toolchainsRoot)
	return c, nil
}

// storedOr reads key as a stored boolean; an absent (or non-boolean)
// key falls back to def — the legacy derivation input.
func storedOr(doc *jsonfmt.Doc, key string, def bool) bool {
	if v, ok := doc.Get(key); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

// readSelection resolves the toolchain selection per §10: a stored
// toolchains key wins (the new world); an absent key is legacy — the
// stored container_edition expands via the manifest bundle map with
// base → ∅; an unknown edition, or both fields absent, reads unresolved.
func readSelection(doc *jsonfmt.Doc, toolchainsRoot string) (ids []string, stored bool, legacyEdition string, resolved bool) {
	if arr, ok := doc.GetArray("toolchains"); ok {
		for _, v := range arr {
			if s, ok := v.(string); ok {
				ids = append(ids, s)
			}
		}
		slices.Sort(ids)
		return ids, true, "", true
	}
	edition := doc.GetString("container_edition", "")
	if edition == "" {
		return nil, false, "", false // both fields absent — corrupt/foreign
	}
	if edition == "base" {
		return []string{}, false, edition, true // fixed infrastructure, ∅
	}
	members, ok := discovery.ManifestBundles(toolchainsRoot)[edition]
	if !ok {
		return nil, false, edition, false // unknown edition — §10 unresolved
	}
	out := slices.Clone(members)
	slices.Sort(out)
	return out, false, edition, true
}

// UnresolvedError is the §10 unresolved refusal — the one refusal
// everywhere a start flow reads an unknown stored edition (or both
// selection fields absent), before any prompt machinery; the old
// image/container is never touched. sandboxcfg owns the message: every
// surface (start flows, setup retry, settings, import) shows the same
// words.
func (c Config) UnresolvedError() error {
	if c.LegacyEdition != "" {
		return errors.New("stored edition '" + c.LegacyEdition + "' maps to no bundle — choose toolchains under Workspace Settings")
	}
	return errors.New("no stored toolchain selection — choose toolchains under Workspace Settings")
}

// ExpandBundle maps a bundle/edition name to its member ids via the
// manifest bundle map — the alias expansion the wizard's and settings'
// edition rows write through (spec §3; start.sh §8 keeps --edition as
// the same alias). base → ∅ (fixed infrastructure, no manifest entry).
// ok=false when the name maps to no bundle — the §10 unresolved mapping.
func ExpandBundle(toolchainsRoot, name string) (ids []string, ok bool) {
	if name == "base" {
		return []string{}, true
	}
	members, found := discovery.ManifestBundles(toolchainsRoot)[name]
	if !found {
		return nil, false
	}
	out := slices.Clone(members)
	slices.Sort(out)
	return out, true
}

// Create writes the initial payload: the toolchain selection as the
// first entry (the materialized new-world shape — container_edition is
// never written back, spec §10), all setup flags false, cbm_* true,
// workspace_source "empty", repo_url "", the three add-on booleans
// beside use_stt (ADR 0049: the wizard's §6 preset — OpenCode Websearch
// off, SearXNG on, Context7 on — recorded regardless of the display
// mode, the hidden presets riding hidden fields), and a derived
// search_mode for the legacy consumers (the same migration shim
// Rewrite writes — #233 removes both).
func Create(home, path string, toolchains []string, modes []string, startOption, aiProvider string, websearch, searxng, context7 bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	modeVals := []any{}
	for _, m := range modes {
		modeVals = append(modeVals, m)
	}
	doc := &jsonfmt.Doc{Entries: []jsonfmt.Entry{
		{Key: "toolchains", Val: idVals(toolchains)},
		{Key: "container_modes", Val: modeVals},
		{Key: "start_option", Val: startOption},
		{Key: "cbm_auto_index", Val: true},
		{Key: "cbm_auto_watch", Val: true},
		{Key: "ai_provider", Val: aiProvider},
		{Key: "workspace_source", Val: "empty"},
		{Key: "repo_url", Val: ""},
		{Key: "search_mode", Val: deriveSearchMode(websearch, searxng)},
		// The Add Ons toggles recorded at creation (ADR 0049).
		{Key: "use_websearch", Val: websearch},
		{Key: "use_searxng", Val: searxng},
		{Key: "use_context7", Val: context7},
		// Dictation records OFF at creation (ADR-0036 amendment: the
		// oc-stt member costs ~≤1.5 GB RAM — the switch, Standard-visible
		// now, opts workspaces in explicitly).
		{Key: "use_stt", Val: false},
		{Key: "setup_clone_complete", Val: false},
		{Key: "setup_cbm_complete", Val: false},
		{Key: "setup_skills_complete", Val: false},
		{Key: "setup_complete", Val: false},
		{Key: "version", Val: "2.0"},
	}}
	return config.AtomicWrite(home, path, jsonfmt.Marshal(doc))
}

// PatchString sets a string field in place (appending unknown keys at the
// end, like jq `.[$field] = $value`).
func PatchString(home, path, field, value string) error {
	doc, err := readDoc(path)
	if err != nil {
		return err
	}
	doc.Set(field, value)
	return config.AtomicWrite(home, path, jsonfmt.Marshal(doc))
}

// PatchBool sets a boolean field.
func PatchBool(home, path, field string, value bool) error {
	doc, err := readDoc(path)
	if err != nil {
		return err
	}
	doc.Set(field, value)
	return config.AtomicWrite(home, path, jsonfmt.Marshal(doc))
}

// Settings is the revisit-rewrite payload (change workspace settings /
// failure-recovery retry path). The toolchain selection is always
// materialized — the write drops a legacy container_edition (§10) — and
// the three add-on booleans ride beside use_stt (ADR 0049).
type Settings struct {
	Toolchains   []string
	Modes        []string
	StartOption  string
	VCS          string
	AIProvider   string
	UseProxy     bool
	UseStt       bool
	UseWebsearch bool
	UseSearxng   bool
	UseContext7  bool
}

// Rewrite applies the whole-settings change as ONE atomic write, preserving
// every other field and key order (bash revisit_project_settings jq
// pipeline over the full document). The write materializes toolchains and
// omits container_edition — that write is the migration (spec §10).
func Rewrite(home, path string, s Settings) error {
	doc, err := readDoc(path)
	if err != nil {
		return err
	}
	modeVals := []any{}
	for _, m := range s.Modes {
		modeVals = append(modeVals, m)
	}
	vals := idVals(s.Toolchains)
	if _, ok := doc.Get("toolchains"); ok {
		doc.Set("toolchains", vals)
	} else {
		// Take the legacy container_edition's slot in the key order —
		// the materialization replaces the legacy entry in place.
		replaced := false
		for i := range doc.Entries {
			if doc.Entries[i].Key == "container_edition" {
				doc.Entries[i] = jsonfmt.Entry{Key: "toolchains", Val: vals}
				replaced = true
				break
			}
		}
		if !replaced {
			doc.Set("toolchains", vals)
		}
	}
	doc.Delete("container_edition") // never written back (§10)
	doc.Set("container_modes", modeVals)
	doc.Set("start_option", s.StartOption)
	doc.Set("vcs_tracking", s.VCS)
	doc.Set("ai_provider", s.AIProvider)
	doc.Set("use_proxy", s.UseProxy)
	doc.Set("use_stt", s.UseStt)
	doc.Set("use_websearch", s.UseWebsearch)
	doc.Set("use_searxng", s.UseSearxng)
	doc.Set("use_context7", s.UseContext7)
	// MIGRATION SHIM (ADR 0049; temporary — ticket #233 removes it):
	// search_mode is retired, but every start-path consumer still reads
	// it, so the save also writes a best-effort derived value to keep
	// them green. Both search toggles on derives to searxng-only for now
	// (parallel search arrives with the start-path ticket); otherwise
	// the toggles map directly.
	doc.Set("search_mode", deriveSearchMode(s.UseWebsearch, s.UseSearxng))
	return config.AtomicWrite(home, path, jsonfmt.Marshal(doc))
}

// deriveSearchMode maps the add-on booleans onto the retired tri-state
// for the shim write (see Rewrite — #233 removes both).
func deriveSearchMode(websearch, searxng bool) string {
	switch {
	case searxng:
		return SearchSearxng // both-on derives to searxng-only (no parallel yet)
	case websearch:
		return SearchWebsearch
	}
	return SearchNone
}

// idVals canonicalizes the selection (sorted — ADR 0042: canonical order
// derived at every use, never stored) and boxes it for the doc.
func idVals(ids []string) []any {
	out := slices.Clone(ids)
	slices.Sort(out)
	vals := make([]any, len(out))
	for i, id := range out {
		vals[i] = id
	}
	return vals
}
