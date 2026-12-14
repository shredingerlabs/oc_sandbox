package webserver

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
)

// unitGroups (ADR 0050): the shared grouping behind the New Workspace
// wizard's and Workspace Settings' toolchain multi-select — the fixed
// display order of the shipped categories, further declared categories
// sorted by id, then the Custom-recipes fallback; empty categories and
// an empty fallback render no group.

func catFixture(units []string, categories map[string]discovery.Category) discovery.Catalog {
	c := discovery.Catalog{}
	for _, id := range units {
		c.Units = append(c.Units, discovery.Unit{ID: id, Valid: true, Path: "/recipes/" + id + ".Dockerfile"})
	}
	for _, cat := range categories {
		c.Categories = append(c.Categories, cat)
	}
	slices.SortFunc(c.Categories, func(a, b discovery.Category) int { return strings.Compare(a.ID, b.ID) })
	return c
}

func ids(groups []tcUnitGroup) []string {
	var out []string
	for _, g := range groups {
		out = append(out, g.Label)
	}
	return out
}

func TestUnitGroupsFixedDisplayOrder(t *testing.T) {
	// every shipped category declared — the headings ride categoryOrder,
	// never the manifest's (unordered) or discovery's (sorted) iteration
	units := []string{"pi-agent", "mcp-tools", "cpp", "go", "java", "node-dev", "rust",
		"octave", "python-science", "arm-embedded", "arduino", "micropython", "platformio", "ros2",
		"picoscope", "pyvisa", "usb", "fonts", "latex", "libreoffice", "ocr", "office-docs",
		"pandoc", "pdf-tools", "playwright"}
	categories := map[string]discovery.Category{
		"browser":    {ID: "browser", Label: "Browser automation", Valid: true, Members: []string{"playwright"}},
		"documents":  {ID: "documents", Label: "Documents tooling", Valid: true, Members: []string{"fonts", "latex", "libreoffice", "ocr", "office-docs", "pandoc", "pdf-tools"}},
		"bench":      {ID: "bench", Label: "Bench setup and measuring", Valid: true, Members: []string{"picoscope", "pyvisa", "usb"}},
		"embedded":   {ID: "embedded", Label: "Embedded & Robotics", Valid: true, Members: []string{"arm-embedded", "arduino", "micropython", "platformio", "ros2"}},
		"scientific": {ID: "scientific", Label: "Scientific computing", Valid: true, Members: []string{"octave", "python-science"}},
		"software":   {ID: "software", Label: "Software toolchains", Valid: true, Members: []string{"cpp", "go", "java", "node-dev", "rust"}},
		"agents":     {ID: "agents", Label: "Agents and MCP Tools", Valid: true, Members: []string{"mcp-tools", "pi-agent"}},
	}
	groups := unitGroups(catFixture(units, categories))
	want := []string{"Agents and MCP Tools", "Software toolchains", "Scientific computing",
		"Embedded & Robotics", "Bench setup and measuring", "Documents tooling", "Browser automation"}
	if got := ids(groups); !reflect.DeepEqual(got, want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
	// the fully-claimed catalog leaves the fallback empty — no Custom heading
	if len(groups) != len(want) {
		t.Fatalf("groups = %+v, want no trailing Custom group", groups)
	}
	// members ride their group in canonical sorted order
	if got := groups[0].IDs; !reflect.DeepEqual(got, []string{"mcp-tools", "pi-agent"}) {
		t.Fatalf("agents ids = %v, want [mcp-tools pi-agent]", got)
	}
}

func TestUnitGroupsCustomFallback(t *testing.T) {
	// units no category claims (user-authored recipes, ids the map misses)
	// gather into the trailing Custom-recipes group, sorted with the rest
	categories := map[string]discovery.Category{
		"software": {ID: "software", Label: "Software toolchains", Valid: true, Members: []string{"go", "my-tool"}},
	}
	groups := unitGroups(catFixture([]string{"go", "my-tool", "cpp"}, categories))
	want := []string{"Software toolchains", "Custom recipes"}
	if got := ids(groups); !reflect.DeepEqual(got, want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
	if got := groups[0].IDs; !reflect.DeepEqual(got, []string{"go", "my-tool"}) {
		t.Fatalf("software ids = %v, want [go my-tool]", got)
	}
	if got := groups[1].IDs; !reflect.DeepEqual(got, []string{"cpp"}) {
		t.Fatalf("custom ids = %v, want [cpp]", got)
	}
}

func TestUnitGroupsExtraForcedCustom(t *testing.T) {
	// stored ids discovery no longer knows ("recipe missing") ride the
	// Custom-recipes group beside the uncategorized units
	groups := unitGroups(catFixture([]string{"go"}, nil), "ghost-id")
	if len(groups) != 1 || groups[0].Label != "Custom recipes" {
		t.Fatalf("groups = %+v", groups)
	}
	if got := groups[0].IDs; !reflect.DeepEqual(got, []string{"ghost-id", "go"}) {
		t.Fatalf("custom ids = %v, want sorted [ghost-id go]", got)
	}
}

func TestUnitGroupsExtraDeclaredCategory(t *testing.T) {
	// a future update shipping a category outside the fixed order trails
	// the known ones, sorted by id among its peers
	categories := map[string]discovery.Category{
		"agents": {ID: "agents", Label: "Agents and MCP Tools", Valid: true, Members: []string{"pi-agent"}},
		"zeta":   {ID: "zeta", Label: "Zeta tools", Valid: true, Members: []string{"go"}},
		"alpha":  {ID: "alpha", Label: "Alpha tools", Valid: true, Members: []string{"cpp"}},
	}
	groups := unitGroups(catFixture([]string{"pi-agent", "go", "cpp"}, categories))
	want := []string{"Agents and MCP Tools", "Alpha tools", "Zeta tools"}
	if got := ids(groups); !reflect.DeepEqual(got, want) {
		t.Fatalf("group order = %v, want %v", got, want)
	}
}

func TestUnitGroupsEmptyCategoryNoHeading(t *testing.T) {
	// a valid category with zero resolvable members renders no heading
	// (the favorite-sections precedent); an invalid one stays visible
	// with its reason — a silent skip is never allowed
	categories := map[string]discovery.Category{
		"browser":  {ID: "browser", Label: "Browser automation", Valid: true},
		"software": {ID: "software", Label: "Software toolchains", Valid: false, Reason: "member 'ghost' has no recipe", Members: []string{"go"}},
	}
	groups := unitGroups(catFixture([]string{"go"}, categories))
	if len(groups) != 1 {
		t.Fatalf("groups = %+v, want only the invalid category", groups)
	}
	if groups[0].Label != "Software toolchains" || groups[0].Reason == "" {
		t.Fatalf("invalid category group = %+v, want heading + reason", groups[0])
	}
	// its resolvable members stay under it
	if got := groups[0].IDs; !reflect.DeepEqual(got, []string{"go"}) {
		t.Fatalf("software ids = %v, want [go]", got)
	}
}
