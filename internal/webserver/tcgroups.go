package webserver

import (
	"slices"

	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
)

// The ADR-0050 grouping behind the toolchain multi-select (New Workspace
// wizard + Workspace Settings, one implementation): the fixed display
// order of the shipped categories, further declared categories sorted by
// id, then the Custom-recipes fallback. Display-only — the stored set
// and its canonical order never see a group.

// categoryOrder is the fixed display order of the shipped categories
// (grilling-confirmed, ADR 0050); a category declared outside it — a
// future update's addition — trails the known ones sorted by id.
var categoryOrder = []string{"agents", "software", "scientific", "embedded", "bench", "documents", "browser"}

// tcUnitGroup is one rendered group: a category heading with its
// resolvable unit ids, or the trailing Custom-recipes fallback.
type tcUnitGroup struct {
	Label  string
	Reason string // invalid-category reason line (unknown member, bad id, no label)
	IDs    []string
}

// unitGroups derives the group list over live discovery: known
// categories in fixed display order (a category with no resolvable
// members renders no heading — the favorite-sections precedent; an
// invalid one stays visible with its reason, never silently skipped),
// extra declared categories sorted by id, then Custom recipes gathering
// every unit no category claims plus the extra forced ids (stored ids
// discovery no longer knows). The fallback renders no heading when
// empty either.
func unitGroups(cat discovery.Catalog, extra ...string) []tcUnitGroup {
	claimed := map[string]bool{}
	group := func(c discovery.Category) (tcUnitGroup, bool) {
		g := tcUnitGroup{Label: c.Label, Reason: c.Reason}
		for _, m := range c.Members {
			g.IDs = append(g.IDs, m)
			claimed[m] = true
		}
		return g, len(g.IDs) > 0 || g.Reason != ""
	}
	var groups []tcUnitGroup
	for _, id := range categoryOrder {
		c, ok := cat.Category(id)
		if !ok {
			continue
		}
		if g, keep := group(c); keep {
			groups = append(groups, g)
		}
	}
	// discovery emits categories sorted by id — the extras trail in that order
	for _, c := range cat.Categories {
		if slices.Contains(categoryOrder, c.ID) {
			continue
		}
		if g, keep := group(c); keep {
			groups = append(groups, g)
		}
	}
	custom := tcUnitGroup{Label: "Custom recipes"}
	for _, u := range cat.Units {
		if !claimed[u.ID] {
			custom.IDs = append(custom.IDs, u.ID)
		}
	}
	custom.IDs = append(custom.IDs, extra...)
	slices.Sort(custom.IDs)
	if len(custom.IDs) > 0 {
		groups = append(groups, custom)
	}
	return groups
}
