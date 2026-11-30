// The recipe editor's tools table (ADR 0045): every version-pinned tool
// parsed from the recipe (discovery.ExtractTools — the lint's own pin
// grammar) with its editable version field and the advisory "Search
// latest" lookups. The recipe text stays the only registry — an Apply
// is an in-place pin splice (discovery.SpliceVersion) through the same
// save pipeline as the textarea (lint, write-once snapshot, atomic
// write, follow-up GC), so a spliced recipe can never dodge the
// builder's rules. The lookups never write: they fill the latest
// column, the user applies. apt tools show as the suite-pinned line —
// no field, no lookup (their pin is the suite, not a version). The
// table is its own swap fragment: a check re-renders the table alone
// and an unsaved textarea edit survives it.

package webserver

import (
	"html"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
)

// latestResult is one tools-table row's lookup outcome.
type latestResult struct {
	version string // the registry's answer
	err     string // the honest failure ("lookup failed" cell)
}

// writeToolsTable appends the tools-table fragment to the open recipe
// editor (a sibling of the save form — forms never nest). Nothing
// renders for an invalid or tool-less recipe.
func (s *Server) writeToolsTable(b *strings.Builder, id string) {
	_, _ = b.WriteString(s.toolsFragment(id, nil))
}

// toolsFragment renders the tools table (the /images/recipe/latest swap
// target): id-keyed so re-checks retarget it. results carries the
// check's outcomes keyed by anchor — nil renders the empty column.
func (s *Server) toolsFragment(id string, results map[string]latestResult) string {
	var b strings.Builder
	b.WriteString(`<div class="add-form" id="tools-` + html.EscapeString(id) + `">`)
	path := s.recipePath(id)
	if path == "" {
		b.WriteString(`<div class="form-error">no recipe to edit: ` + html.EscapeString(id) + `</div></div>`)
		return b.String()
	}
	tools, apt, err := s.extractTools(path, id)
	if err != nil {
		b.WriteString(`<div class="form-error">the recipe no longer parses — ` + html.EscapeString(err.Error()) + `</div></div>`)
		return b.String()
	}
	b.WriteString(`<label class="flabel">Tools in this recipe <span class="unit-sub">versions are the recipe's pins — apply re-splices and re-lints the file</span></label>`)
	if len(tools) > 0 {
		b.WriteString(`<div class="actions"><form hx-post="images/recipe/latest" hx-target="#tools-` + html.EscapeString(id) + `" hx-swap="outerHTML">`)
		b.WriteString(`<input type="hidden" name="id" value="` + html.EscapeString(id) + `">`)
		b.WriteString(`<button type="submit" class="btn ghost">Search latest</button>`)
		b.WriteString(`</form></div>`)
	}
	if len(tools) > 0 {
		b.WriteString(`<table class="tools"><tbody>`)
		for _, tool := range tools {
			b.WriteString(s.toolsRow(id, tool, results[tool.Anchor]))
		}
		b.WriteString(`</tbody></table>`)
	}
	if len(apt) > 0 {
		b.WriteString(`<div class="field-hint">also installed via apt — ` + html.EscapeString(strings.Join(apt, ", ")) +
			` — pinned by the Ubuntu suite, no per-package version</div>`)
	}
	if len(tools) == 0 && len(apt) == 0 {
		b.WriteString(`<div class="field-hint">no pinned tools parsed from this recipe</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// toolsRow renders one tool row: name + kind, the editable version
// (the Apply form splices through the save pipeline; the draft key
// keeps a refused apply's typed version), the advisory latest column
// with the row's own re-check form (the handler's single-tool mode).
func (s *Server) toolsRow(id string, tool discovery.RecipeTool, res latestResult) string {
	var b strings.Builder
	b.WriteString(`<tr><td class="t">` + html.EscapeString(tool.Name) + ` <span class="unit-sub">` + html.EscapeString(string(tool.Kind)) + `</span></td>`)
	b.WriteString(`<td class="rc"><form class="pin-form" hx-post="images/recipe/pin" hx-target="closest section" hx-swap="outerHTML" data-draft-key="pin:` + html.EscapeString(id) + `:` + html.EscapeString(tool.Anchor) + `">`)
	b.WriteString(`<input type="hidden" name="id" value="` + html.EscapeString(id) + `">`)
	b.WriteString(`<input type="hidden" name="anchor" value="` + html.EscapeString(tool.Anchor) + `">`)
	b.WriteString(`<input name="version" value="` + html.EscapeString(tool.Version) + `" spellcheck="false" aria-label="version of ` + html.EscapeString(tool.Name) + `">`)
	b.WriteString(`<button type="submit" class="btn ghost">Apply</button>`)
	b.WriteString(`</form></td>`)
	b.WriteString(`<td class="latest">`)
	switch {
	case res.err != "":
		b.WriteString(`<span class="marker st-off">⚠ ` + html.EscapeString(res.err) + `</span>`)
	case res.version != "":
		b.WriteString(toolDelta(tool.Version, res.version))
	default:
		b.WriteString(`<span class="unit-sub">—</span>`)
	}
	b.WriteString(`<form class="pin-recheck" hx-post="images/recipe/latest" hx-target="#tools-` + html.EscapeString(id) + `" hx-swap="outerHTML">`)
	b.WriteString(`<input type="hidden" name="id" value="` + html.EscapeString(id) + `">`)
	b.WriteString(`<input type="hidden" name="anchor" value="` + html.EscapeString(tool.Anchor) + `">`)
	b.WriteString(`<button type="submit" class="btn ghost" title="re-check this tool">check</button>`)
	b.WriteString(`</form></td></tr>`)
	return b.String()
}

// toolDelta renders one row's honest delta against a looked-up latest:
// the update arrow only when both versions compare numerically and the
// pin is behind; "up to date" when they compare equal; a plain "latest
// X" when either is unparseable — no delta claim without a comparison
// (the update card's unparseable-means-outdated rule serves its
// stuck-state copy and would lie here).
func toolDelta(current, latest string) string {
	ci, okC := parseSemver(current)
	li, okL := parseSemver(latest)
	switch {
	case okC && okL && slices.Compare(ci, li) < 0:
		return `<span class="marker st-running">→ ` + html.EscapeString(latest) + `</span>`
	case okC && okL:
		return `<span class="unit-sub">up to date (` + html.EscapeString(latest) + `)</span>`
	default:
		return `<span class="unit-sub">latest ` + html.EscapeString(latest) + `</span>`
	}
}

// extractTools extracts a recipe's tools under its grammar: the base
// row parses under the builder's lint_base (base-only directives
// filtered), unit rows under the strict fragment rules.
func (s *Server) extractTools(path, id string) ([]discovery.RecipeTool, []string, error) {
	if id == "base" {
		return discovery.ExtractBaseTools(path)
	}
	return discovery.ExtractTools(path)
}

// handleImagesRecipeLatest serves POST /images/recipe/latest — the
// Search latest button (and a row's re-check with anchor=…): advisory
// lookups, then the table fragment re-renders with the latest column
// filled. Never a screen re-render: an unsaved textarea edit survives.
func (s *Server) handleImagesRecipeLatest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	id := strings.TrimSpace(r.FormValue("id"))
	if s.recipePath(id) == "" {
		_, _ = w.Write([]byte(s.toolsFragment(id, nil)))
		return
	}
	anchor := strings.TrimSpace(r.FormValue("anchor"))
	results := s.lookupLatestAll(id, anchor)
	_, _ = w.Write([]byte(s.toolsFragment(id, results)))
}

// lookupLatestAll runs the advisory lookups for one recipe's tools (all
// of them, or the single anchor's row) in parallel — each capped by the
// shared check timeout, each failure landing in its own row's cell.
func (s *Server) lookupLatestAll(id, anchor string) map[string]latestResult {
	path := s.recipePath(id)
	if path == "" {
		return nil
	}
	tools, _, err := s.extractTools(path, id)
	if err != nil {
		return nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	results := map[string]latestResult{}
	for _, tool := range tools {
		if anchor != "" && tool.Anchor != anchor {
			continue
		}
		wg.Add(1)
		go func(tool discovery.RecipeTool) {
			defer wg.Done()
			res := latestResult{}
			if v, err := lookupLatest(tool); err != nil {
				res.err = "lookup failed (" + err.Error() + ")"
			} else {
				res.version = v
			}
			mu.Lock()
			results[tool.Anchor] = res
			mu.Unlock()
		}(tool)
	}
	wg.Wait()
	return results
}

// handleImagesRecipePin serves POST /images/recipe/pin — one row's
// Apply: splice the new version into the exact pin (the anchor must
// still parse to the same tool — a recipe edited since the render
// refuses instead of splicing blind), then the save pipeline runs
// unchanged: lint (a splice that un-pins is refused, nothing written),
// write-once pristine snapshot, atomic write, follow-up GC pass.
// Success re-renders the screen with the editor closed (the save's
// semantics); a refusal keeps it open with the typed version preserved
// (the draft mechanism).
func (s *Server) handleImagesRecipePin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := r.ParseForm(); err != nil {
		_, _ = w.Write([]byte(s.renderImages("bad form", 0, "")))
		return
	}
	id := strings.TrimSpace(r.PostFormValue("id"))
	anchor := strings.TrimSpace(r.PostFormValue("anchor"))
	version := strings.TrimSpace(r.PostFormValue("version"))
	path := s.recipePath(id)
	if path == "" {
		_, _ = w.Write([]byte(s.renderImages("no recipe to edit: "+id, 0, "")))
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		_, _ = w.Write([]byte(s.renderImages("recipe could not be read: "+err.Error(), 0, id)))
		return
	}
	spliced, err := discovery.SpliceVersion(string(raw), anchor, version, id == "base")
	if err != nil {
		_, _ = w.Write([]byte(s.renderImages("applied nothing — "+err.Error(), 0, id)))
		return
	}
	if reasons := lintContentFor(path, spliced, id == "base"); len(reasons) > 0 {
		_, _ = w.Write([]byte(s.renderImages("applied nothing — the recipe lint refused the result: "+strings.Join(reasons, "; "), 0, id)))
		return
	}
	s.saveRecipeContent(w, id, path, spliced)
}
