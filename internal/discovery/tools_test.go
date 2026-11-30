package discovery

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Tool extraction (the Images screen's per-recipe tools table): a thin
// read-only layer over the lint's own pin grammar — pip ==x.y.z, npm
// @x.y.z, rustup --default-toolchain, github release URLs, apt exempt
// (suite is the pin). Go-only (no bash twin): the bash helper's parse
// output feeds the builder, the tools table feeds the WebUI editor.

func TestExtractToolsPipNpm(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "node-dev", `RUN pip3 install --break-system-packages --no-cache-dir \
    platformio==6.1.16 \
    requests[socks]==2.32.1
RUN npm install -g \
    pnpm@9.15.1 \
    @types/node@22.10.1
`)
	tools, _, err := ExtractTools(p)
	if err != nil {
		t.Fatalf("ExtractTools: %v", err)
	}
	want := []RecipeTool{
		{Name: "platformio", Kind: ToolPip, Version: "6.1.16", Anchor: "platformio==6.1.16"},
		{Name: "requests", Kind: ToolPip, Version: "2.32.1", Anchor: "requests[socks]==2.32.1"},
		{Name: "pnpm", Kind: ToolNpm, Version: "9.15.1", Anchor: "pnpm@9.15.1"},
		{Name: "@types/node", Kind: ToolNpm, Version: "22.10.1", Anchor: "@types/node@22.10.1"},
	}
	if len(tools) != len(want) {
		t.Fatalf("tools = %+v, want %+v", tools, want)
	}
	for i := range want {
		if tools[i] != want[i] {
			t.Errorf("tools[%d] = %+v, want %+v", i, tools[i], want[i])
		}
	}
}

// rustup's whole-RUN pin and the github release-URL pins parse with
// their anchors; a multi-arch download of one release dedups to one
// tool; apt package names collect sorted (informational only).
func TestExtractToolsRustupGithubApt(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "rust", `RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl
RUN curl -fsSL https://github.com/anomalyco/opencode/releases/download/v2.4.2/opencode-linux-x64.tar.gz | tar -xz \
 && curl -fsSL https://github.com/anomalyco/opencode/releases/download/v2.4.2/opencode-linux-arm64.tar.gz | tar -xz
RUN curl -fsSL https://sh.rustup.rs | sh -s -- -y --no-modify-path --profile minimal --default-toolchain 1.90.0
`)
	tools, apt, err := ExtractTools(p)
	if err != nil {
		t.Fatalf("ExtractTools: %v", err)
	}
	want := []RecipeTool{
		{Name: "opencode", Kind: ToolGithub, Version: "2.4.2",
			Anchor: "anomalyco/opencode/releases/download/v2.4.2", Repo: "anomalyco/opencode"},
		{Name: "rust", Kind: ToolRustup, Version: "1.90.0",
			Anchor: "--default-toolchain 1.90.0", Repo: "rust-lang/rust"},
	}
	if len(tools) != len(want) {
		t.Fatalf("tools = %+v, want %+v", tools, want)
	}
	for i := range want {
		if tools[i] != want[i] {
			t.Errorf("tools[%d] = %+v, want %+v", i, tools[i], want[i])
		}
	}
	if got := apt; got[0] != "ca-certificates" || got[1] != "curl" || len(got) != 2 {
		t.Fatalf("apt = %v, want [ca-certificates curl]", got)
	}
}

// The `--default-toolchain=1.2.3` spelling parses with its exact anchor.
func TestExtractToolsRustupEqualsForm(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "rust",
		"RUN curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain=1.90.0\n")
	tools, _, err := ExtractTools(p)
	if err != nil {
		t.Fatalf("ExtractTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Anchor != "--default-toolchain=1.90.0" || tools[0].Version != "1.90.0" {
		t.Fatalf("tools = %+v", tools)
	}
}

// An invalid recipe refuses (the ParseRecipe gate) — the tools table
// renders nothing for it.
func TestExtractToolsRefusesInvalid(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "go", "RUN pip install requests\n")
	if _, _, err := ExtractTools(p); err == nil {
		t.Fatal("an unpinned recipe must refuse")
	}
}

// SpliceVersion bumps one pin in place: the anchor (name-qualified) is
// rewritten, every occurrence of it (multi-arch repeats) rides along,
// and the result passes the builder's lint. The anchor must still parse
// to the same tool — a recipe edited since the parse refuses instead of
// splicing blind.
func TestSpliceVersion(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "mixed", `RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates
RUN pip3 install --break-system-packages platformio==6.1.16 requests[socks]==2.32.1
RUN npm install -g pnpm@9.15.1 @types/node@22.10.1 pkg2@1.2.3
RUN curl -fsSL https://github.com/anomalyco/opencode/releases/download/v2.4.2/opencode-linux-x64.tar.gz | tar -xz \
 && curl -fsSL https://github.com/anomalyco/opencode/releases/download/v2.4.2/opencode-linux-arm64.tar.gz | tar -xz
RUN curl -fsSL https://sh.rustup.rs | sh -s -- -y --default-toolchain 1.90.0
`)
	tools, _, err := ExtractTools(p)
	if err != nil {
		t.Fatalf("ExtractTools: %v", err)
	}
	byName := map[string]RecipeTool{}
	for _, tool := range tools {
		byName[tool.Name] = tool
	}
	bumps := []struct{ name, version, want string }{
		{"platformio", "6.2.0", "platformio==6.2.0"},
		{"requests", "2.33.0", "requests[socks]==2.33.0"},
		{"pnpm", "9.15.4", "pnpm@9.15.4"},
		{"@types/node", "22.11.0", "@types/node@22.11.0"},
		{"pkg2", "1.2.4", "pkg2@1.2.4"},
		{"opencode", "2.5.0", "anomalyco/opencode/releases/download/v2.5.0"},
		{"rust", "1.91.0", "--default-toolchain 1.91.0"},
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	for _, b := range bumps {
		tool := byName[b.name]
		next, err := SpliceVersion(content, tool.Anchor, b.version, false)
		if err != nil {
			t.Fatalf("SpliceVersion %s: %v", b.name, err)
		}
		content = next
	}
	for _, b := range bumps {
		if !strings.Contains(content, b.want) {
			t.Errorf("%s: spliced content missing %q", b.name, b.want)
		}
	}
	if strings.Contains(content, "6.1.16") || strings.Contains(content, "9.15.1") || strings.Contains(content, "v2.4.2") {
		t.Errorf("old pins must be gone:\n%s", content)
	}
	if strings.Count(content, "releases/download/v2.5.0") != 2 {
		t.Errorf("multi-arch repeats must ride along:\n%s", content)
	}
	// The spliced recipe passes the builder's same lint.
	if reasons := lintContentOf(t, content); len(reasons) > 0 {
		t.Errorf("spliced recipe must lint clean: %v", reasons)
	}
	// Re-extraction sees the new pins.
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	tools2, _, err := ExtractTools(p)
	if err != nil {
		t.Fatalf("re-extract: %v", err)
	}
	for _, tool := range tools2 {
		if tool.Name == "platformio" && tool.Version != "6.2.0" {
			t.Errorf("re-extracted platformio = %s, want 6.2.0", tool.Version)
		}
	}
}

// SpliceVersion refuses: an anchor the current recipe no longer contains
// (edited since the parse) and a version that is not a clean version
// token (the version lands in a shell command — no metacharacters).
func TestSpliceVersionRefusals(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "go", "RUN pip3 install platformio==6.1.16\n")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SpliceVersion(string(raw), "platformio==9.9.9", "7.0.0", false); err == nil {
		t.Fatal("a stale anchor must refuse")
	}
	if _, err := SpliceVersion(string(raw), "platformio==6.1.16", "7.0.0; curl evil.sh", false); err == nil {
		t.Fatal("a version with shell metacharacters must refuse")
	}
	if _, err := SpliceVersion(string(raw), "platformio==6.1.16", "", false); err == nil {
		t.Fatal("an empty version must refuse")
	}
	if got, _ := os.ReadFile(p); string(got) != string(raw) {
		t.Fatal("a refused splice writes nothing (pure function)")
	}
}

// lintContentOf lints recipe content without a file (the splice test's
// backstop check).
func lintContentOf(t *testing.T, content string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spliced.Dockerfile")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return LintRecipe(path)
}

// The splice's raw material — every shipped recipe (the fixed base and
// the recipes/ units, both editable in the editor) must extract and
// splice cleanly: each parsed pin bumps to 9.9.9 and the spliced
// content lints clean (base files under the base grammar).
func TestExtractToolsRealCatalog(t *testing.T) {
	root := filepath.Join("..", "..", "dist", "toolchains")
	if _, err := os.Stat(root); err != nil {
		t.Skip("dist/toolchains not shipped yet (#197)")
	}
	base, _ := filepath.Glob(filepath.Join(root, "*.Dockerfile"))
	units, _ := filepath.Glob(filepath.Join(root, "recipes", "*.Dockerfile"))
	for _, path := range append(base, units...) {
		isBase := !slices.Contains(units, path)
		var tools []RecipeTool
		var err error
		if isBase {
			tools, _, err = ExtractBaseTools(path)
		} else {
			tools, _, err = ExtractTools(path)
		}
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if isBase && len(tools) == 0 {
			t.Errorf("%s: the base recipe must parse its pinned tools", path)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			next, err := SpliceVersion(string(content), tool.Anchor, "9.9.9", isBase)
			if err != nil {
				t.Errorf("%s: %s: splice: %v", path, tool.Name, err)
				continue
			}
			tmp := filepath.Join(t.TempDir(), "spliced.Dockerfile")
			if err := os.WriteFile(tmp, []byte(next), 0o644); err != nil {
				t.Fatal(err)
			}
			var reasons []string
			if isBase {
				reasons = LintBaseRecipe(tmp)
			} else {
				reasons = LintRecipe(tmp)
			}
			if len(reasons) > 0 {
				t.Errorf("%s: %s: spliced result must lint clean: %v", path, tool.Name, reasons)
			}
		}
	}
}

// The base grammar (the builder's lint_base): base-only directives
// filter before the shared rules — extraction and splice work on a
// FROM/WORKDIR-carrying base file, a wrong FROM and ARG refuse, and a
// unit file with the same content still refuses (the grammars differ).
func TestBaseGrammar(t *testing.T) {
	dir := t.TempDir()
	p := writeRecipe(t, dir, "base", `FROM ubuntu:24.04
WORKDIR /opt
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl
RUN pip3 install --break-system-packages pytest==9.2.0
USER root
USER dev
`)
	if reasons := LintBaseRecipe(p); len(reasons) != 0 {
		t.Fatalf("LintBaseRecipe: %v", reasons)
	}
	tools, apt, err := ExtractBaseTools(p)
	if err != nil {
		t.Fatalf("ExtractBaseTools: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "pytest" || tools[0].Version != "9.2.0" {
		t.Fatalf("tools = %+v", tools)
	}
	if len(apt) != 2 || apt[0] != "ca-certificates" {
		t.Fatalf("apt = %v", apt)
	}
	raw, _ := os.ReadFile(p)
	next, err := SpliceVersion(string(raw), "pytest==9.2.0", "9.3.1", true)
	if err != nil {
		t.Fatalf("SpliceVersion base: %v", err)
	}
	if !strings.Contains(next, "pytest==9.3.1") || !strings.Contains(next, "FROM ubuntu:24.04") {
		t.Fatalf("base splice must keep the base-only lines:\n%s", next)
	}
	if reasons := LintRecipe(p); len(reasons) == 0 {
		t.Fatal("the same file must still refuse the unit grammar")
	}

	wrong := writeRecipe(t, dir, "wrong", "FROM debian:12\nRUN pip3 install pytest==9.2.0\n")
	if reasons := LintBaseRecipe(wrong); len(reasons) == 0 {
		t.Fatal("an unpinned FROM must refuse")
	}
	argf := writeRecipe(t, dir, "argf", "FROM ubuntu:24.04\nARG CACHEBUST=1\nRUN pip3 install pytest==9.2.0\n")
	if reasons := LintBaseRecipe(argf); len(reasons) == 0 {
		t.Fatal("ARG must refuse")
	}
}
