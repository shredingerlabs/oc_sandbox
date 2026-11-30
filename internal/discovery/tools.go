// Tool extraction over valid recipes (the Images screen's per-recipe
// tools table): a thin read-only layer beside the lint — it reuses the
// pin grammar LintRecipe enforces (pip ==x.y.z, npm @x.y.z, rustup
// --default-toolchain <ver>, version-embedded github release URLs, apt
// exempt — its pin is the suite). Go-only: the bash helper's parse feeds
// the builder (the agreement tests pin that pair), the tools table feeds
// the WebUI recipe editor. Every parsed tool carries its anchor — the
// exact in-file search string the pin was parsed from — so a version
// bump is an in-place splice (SpliceVersion) checked by the same lint.

package discovery

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// ToolKind classifies a parsed tool pin — the registry-lookup adapter set.
type ToolKind string

const (
	ToolPip    ToolKind = "pip"    // pypi.org
	ToolNpm    ToolKind = "npm"    // registry.npmjs.org
	ToolRustup ToolKind = "rustup" // rust-lang/rust releases
	ToolGithub ToolKind = "github" // the release URL's owner/repo
)

// RecipeTool is one version-pinned tool parsed from a valid recipe.
// Anchor is the exact in-file search string the pin was parsed from
// (unique per pin: it always carries the tool name) — the SpliceVersion
// key and the source/edit conflict detector in one.
type RecipeTool struct {
	Name    string   // display / registry name (pip extras stripped)
	Kind    ToolKind // pip / npm / rustup / github
	Version string   // the exact pin (leading v stripped)
	Anchor  string   // exact in-file search string (name-qualified)
	Repo    string   // github: owner/repo — the lookup target
}

var (
	githubReleaseRe = regexp.MustCompile(`https://github\.com/([^/ \t"']+)/([^/ \t"']+)/releases/download/([^/ \t"']+)`)
	rustupAnchorRe  = regexp.MustCompile(`--default-toolchain(?:[=][ \t]*|[ \t]+)([^ \t]+)`)
)

// baseOnlyRe matches one physical line carrying a base-only directive —
// the builder's lint_base filters these before the shared lint runs.
var baseOnlyRe = regexp.MustCompile(`^[[:space:]]*(FROM|WORKDIR|ENTRYPOINT)([[:space:]]|$)`)

// fromRe captures the first FROM's image.
var fromRe = regexp.MustCompile(`^[[:space:]]*FROM[[:space:]]+(\S+)`)

// argRe matches a physical ARG line (never allowed — even in base).
var argRe = regexp.MustCompile(`^[[:space:]]*ARG([[:space:]]|$)`)

// baseRecipeRecords parses the base recipe: the base checks first (no
// ARG anywhere, the first FROM pins ubuntu:24.04 inline), then the
// base-only directive lines drop and the shared logical-line walk runs
// over the rest.
func baseRecipeRecords(path string) (reasons []string, recs []RecipeRecord, err error) {
	f, ferr := os.Open(path)
	if ferr != nil {
		return []string{fmt.Sprintf("toolchains: recipe file not found: %s", path)}, nil, nil
	}
	defer f.Close()
	return baseRecipeText(f)
}

// baseRecipeText is baseRecipeRecords over open content (the splice's
// re-parse). The FROM check reads the first FROM physical line only
// (the builder's `grep -m1`).
func baseRecipeText(r io.Reader) ([]string, []RecipeRecord, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return []string{"the recipe could not be read: " + err.Error()}, nil, err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if argRe.MatchString(line) {
			return []string{"base recipe uses ARG — the base pins everything inline; build args bake out-of-band state invisible to the content hash"}, nil, nil
		}
		if baseOnlyRe.MatchString(line) {
			continue
		}
		kept = append(kept, line)
	}
	reasons, recs, _ := lintRecipeText(strings.NewReader(strings.Join(kept, "\n")))
	for _, line := range strings.Split(text, "\n") {
		if m := fromRe.FindStringSubmatch(line); m != nil {
			if m[1] != "ubuntu:24.04" {
				reasons = append([]string{fmt.Sprintf("base recipe must pin its source image inline as 'FROM ubuntu:24.04' — found: '%s'", m[0])}, reasons...)
			}
			break
		}
	}
	return reasons, recs, nil
}

// recipeRecordsText parses open recipe content under the selected
// grammar: the units' strict fragment rules, or the base's
// base-only-directive filter (the builder's lint_base) — the splice's
// conflict re-parse runs the file's own grammar.
func recipeRecordsText(r io.Reader, base bool) ([]string, []RecipeRecord, error) {
	if base {
		return baseRecipeText(r)
	}
	reasons, recs, _ := lintRecipeText(r)
	return reasons, recs, nil
}

// ExtractTools parses a valid recipe into its version-pinned tools
// (record order, per-anchor deduped — a multi-arch download repeats one
// pin) plus the sorted apt package names (suite-pinned, informational
// only). It refuses an invalid recipe — the same gate ParseRecipe runs.
// The base recipe is not a unit: its FROM/WORKDIR/ENTRYPOINT lines are
// base-only (the builder's lint_base filters them) — ExtractBaseTools.
func ExtractTools(path string) ([]RecipeTool, []string, error) {
	reasons, recs, _ := lintRecipe(path)
	if len(reasons) > 0 {
		return nil, nil, fmt.Errorf("%s is not a valid toolchain recipe: %s", path, strings.Join(reasons, "; "))
	}
	return extractToolsRecords(recs)
}

// ExtractBaseTools is ExtractTools over the fixed base recipe: the
// builder's lint_base grammar (pinned FROM ubuntu:24.04, no ARG,
// FROM/WORKDIR/ENTRYPOINT filtered before the shared RUN/ENV/USER
// rules) — the base row's tools table parses and splices exactly what
// the builder accepts.
func ExtractBaseTools(path string) ([]RecipeTool, []string, error) {
	reasons, recs, err := baseRecipeRecords(path)
	if len(reasons) > 0 {
		return nil, nil, fmt.Errorf("%s is not a valid base recipe: %s", path, strings.Join(reasons, "; "))
	}
	_ = err
	return extractToolsRecords(recs)
}

// extractToolsRecords is ExtractTools over parse records — the shared
// body SpliceVersion re-extracts with (its conflict check re-parses the
// exact content to find the anchor's tool).
func extractToolsRecords(recs []RecipeRecord) (tools []RecipeTool, apt []string, err error) {
	seen := map[string]bool{}
	aptSeen := map[string]bool{}
	for _, rec := range recs {
		if rec.Kind != "run" {
			continue
		}
		for _, tool := range githubTools(rec.Text) {
			if !seen[tool.Anchor] {
				seen[tool.Anchor] = true
				tools = append(tools, tool)
			}
		}
		if tool, ok := rustupTool(rec.Text); ok && !seen[tool.Anchor] {
			seen[tool.Anchor] = true
			tools = append(tools, tool)
		}
		for _, seg := range splitRunSegments(rec.Text) {
			for _, tool := range pinTools(strings.TrimSpace(seg)) {
				if !seen[tool.Anchor] {
					seen[tool.Anchor] = true
					tools = append(tools, tool)
				}
			}
			for _, name := range aptPackages(seg) {
				if !aptSeen[name] {
					aptSeen[name] = true
					apt = append(apt, name)
				}
			}
		}
	}
	return tools, apt, nil
}

// githubTools extracts the github release-URL pins of one RUN text (the
// lint requires the version embedded — no /latest segments). Anchor is
// the owner/repo/download/tag path: it repeats across multi-arch
// downloads of the same release, so per-anchor dedup folds them.
func githubTools(text string) []RecipeTool {
	var tools []RecipeTool
	for _, m := range githubReleaseRe.FindAllStringSubmatch(text, -1) {
		owner, repo, tag := m[1], m[2], m[3]
		version := tag
		if len(tag) > 1 && tag[0] == 'v' && tag[1] >= '0' && tag[1] <= '9' {
			version = tag[1:]
		}
		tools = append(tools, RecipeTool{
			Name: repo, Kind: ToolGithub, Version: version,
			Anchor: owner + "/" + repo + "/releases/download/" + tag,
			Repo:   owner + "/" + repo,
		})
	}
	return tools
}

// rustupTool extracts the RUN's pinned rustup toolchain (the lint's
// whole-RUN rustup rule — the curl-piped install.sh form). The anchor is
// the exact `--default-toolchain <ver>` match so any spelling
// (`=1.2.3`, ` 1.2.3`) splices back precisely.
func rustupTool(text string) (RecipeTool, bool) {
	if !strings.Contains(text, "rustup") ||
		!(strings.Contains(text, "rustup-init") || strings.Contains(text, "sh.rustup.rs")) {
		return RecipeTool{}, false
	}
	m := rustupAnchorRe.FindStringSubmatch(text)
	if m == nil || m[1] == "" || floatToolchainRe.MatchString(m[1]) {
		return RecipeTool{}, false // invalid — the lint already refuses it
	}
	return RecipeTool{
		Name: "rust", Kind: ToolRustup, Version: m[1],
		Anchor: m[0], Repo: "rust-lang/rust",
	}, true
}

// pinTools extracts the pip/npm pins of one command segment (the lint's
// per-segment token walk). Non-install, flag and URL tokens skip —
// the lint already refused anything unpinned.
func pinTools(seg string) []RecipeTool {
	fields := strings.Fields(seg)
	if len(fields) == 0 {
		return nil
	}
	cmd := fields[0]
	if i := strings.LastIndexByte(cmd, '/'); i >= 0 {
		cmd = cmd[i+1:]
	}
	var tools []RecipeTool
	switch cmd {
	case "pip", "pip3":
		if len(fields) > 1 && fields[1] == "install" {
			for _, tok := range pipArgs(fields[2:]) {
				if name, ver, ok := cutLast(tok, "=="); ok {
					tools = append(tools, RecipeTool{
						Name: pipName(name), Kind: ToolPip, Version: ver, Anchor: tok,
					})
				}
			}
		}
	case "python3", "python":
		if len(fields) > 3 && fields[1] == "-m" && isPipModule(fields[2]) && fields[3] == "install" {
			for _, tok := range pipArgs(fields[4:]) {
				if name, ver, ok := cutLast(tok, "=="); ok {
					tools = append(tools, RecipeTool{
						Name: pipName(name), Kind: ToolPip, Version: ver, Anchor: tok,
					})
				}
			}
		}
	case "npm":
		if len(fields) > 1 && (fields[1] == "install" || fields[1] == "i") {
			for _, tok := range npmArgs(fields[2:]) {
				if name, ver, ok := cutLast(tok, "@"); ok {
					tools = append(tools, RecipeTool{
						Name: name, Kind: ToolNpm, Version: ver, Anchor: tok,
					})
				}
			}
		}
	}
	return tools
}

func isPipModule(mod string) bool {
	return mod == "pip" || mod == "pip3"
}

// pipArgs walks an `pip install` argument list (the lint's skip rules:
// value-taking flags consume the next token) yielding the package tokens.
func pipArgs(args []string) []string {
	var pkgs []string
	skipNext := false
	for _, tok := range args {
		if skipNext {
			skipNext = false
			continue
		}
		switch {
		case sliceContains([]string{"-r", "--requirement", "-e", "--editable", "--target", "-t", "--prefix"}, tok):
			skipNext = true
		case strings.HasPrefix(tok, "-"):
		case strings.Contains(tok, "://"): // direct wheel URL — not a name== pin
		default:
			pkgs = append(pkgs, tok)
		}
	}
	return pkgs
}

// npmArgs walks an `npm install` argument list (the lint's skip rules)
// yielding the package tokens.
func npmArgs(args []string) []string {
	var pkgs []string
	skipNext := false
	for _, tok := range args {
		switch {
		case strings.HasPrefix(tok, "--") && strings.Contains(tok, "="):
		case strings.HasPrefix(tok, "--"):
			skipNext = true
		case strings.HasPrefix(tok, "-"):
		case skipNext:
			skipNext = false
		case strings.Contains(tok, "://"):
		default:
			pkgs = append(pkgs, tok)
		}
	}
	return pkgs
}

// cutLast splits tok at its last sep: the version separator of a
// name==ver / name@ver token (scoped npm names keep their leading @).
func cutLast(tok, sep string) (name, ver string, ok bool) {
	i := strings.LastIndex(tok, sep)
	if i <= 0 || i == len(tok)-len(sep) {
		return "", "", false
	}
	return tok[:i], tok[i+len(sep):], true
}

// pipName strips a pip extras bracket (`requests[socks]` → `requests`) —
// the registry lookup name; the anchor keeps the full token.
func pipName(name string) string {
	if i := strings.IndexByte(name, '['); i > 0 {
		name = name[:i]
	}
	return name
}

// aptPackages collects one segment's apt install package names (the
// suite is their pin — informational display only).
func aptPackages(seg string) []string {
	fields := strings.Fields(seg)
	if len(fields) == 0 {
		return nil
	}
	cmd := fields[0]
	if i := strings.LastIndexByte(cmd, '/'); i >= 0 {
		cmd = cmd[i+1:]
	}
	if cmd != "apt-get" && cmd != "apt" && cmd != "aptitude" {
		return nil
	}
	var names []string
	for i, tok := range fields {
		if tok == "install" {
			for _, pkg := range fields[i+1:] {
				if strings.HasPrefix(pkg, "-") {
					continue
				}
				names = append(names, pkg)
			}
			return names
		}
	}
	return nil
}

func sliceContains[S ~[]E, E comparable](s S, v E) bool {
	for _, e := range s {
		if e == v {
			return true
		}
	}
	return false
}

// versionRe is the clean version token a splice may write: the version
// lands inside a shell command (pip ==x.y.z, npm @x.y.z, a download
// URL), so anything beyond a plain version token refuses — whitespace,
// shell metacharacters and quotes can never ride the field in.
var versionRe = regexp.MustCompile(`^[0-9A-Za-z._+~-]{1,64}$`)

// SpliceVersion rewrites one pin in recipe content: every occurrence of
// the tool's anchor (name-qualified — a multi-arch repeat rides along)
// gains newVersion. The anchor must still parse to the same tool — a
// recipe edited since the tools-table parse refuses instead of splicing
// blind. base selects the base recipe's grammar (base-only directives
// filtered — the builder's lint_base). Pure function: nothing is
// written (the caller lints the result and saves atomically).
func SpliceVersion(content, anchor, newVersion string, base bool) (string, error) {
	if !versionRe.MatchString(newVersion) {
		return "", fmt.Errorf("'%s' is not a version — use the exact version token (x.y.z)", newVersion)
	}
	reasons, recs, _ := recipeRecordsText(strings.NewReader(content), base)
	if len(reasons) > 0 {
		return "", fmt.Errorf("the recipe no longer parses — reopen the editor: %s", strings.Join(reasons, "; "))
	}
	tools, _, err := extractToolsRecords(recs)
	if err != nil {
		return "", err
	}
	var tool RecipeTool
	found := false
	for _, t := range tools {
		if t.Anchor == anchor {
			tool, found = t, true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("the pin %q is no longer in the recipe — reopen the editor and retry", anchor)
	}
	newAnchor := spliceAnchor(tool, newVersion)
	return strings.ReplaceAll(content, anchor, newAnchor), nil
}

// spliceAnchor rebuilds one tool's anchor with the version swapped: pip
// splits at '==', npm at its last '@' (scoped names keep the leading
// one), rustup/github versions ride the anchor's tail.
func spliceAnchor(t RecipeTool, newVersion string) string {
	var i int
	switch t.Kind {
	case ToolPip:
		i = strings.LastIndex(t.Anchor, "==")
		if i >= 0 {
			return t.Anchor[:i+2] + newVersion
		}
	case ToolNpm:
		i = strings.LastIndex(t.Anchor, "@")
		if i >= 0 {
			return t.Anchor[:i+1] + newVersion
		}
	default:
		i = strings.LastIndex(t.Anchor, t.Version)
		if i >= 0 {
			return t.Anchor[:i] + newVersion + t.Anchor[i+len(t.Version):]
		}
	}
	return t.Anchor
}
