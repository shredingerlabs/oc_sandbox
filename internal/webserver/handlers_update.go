package webserver

import (
	"html/template"
	"net/http"
)

// Settings → Update screen handlers (spec §7/§9): HTMX-first HTML
// fragments. GET /update renders the card from the updater state;
// POST /update/check re-runs the check; POST /update/run starts the
// exclusive run and answers at once — the phase events ride /events, so
// the POSTs never block on the op.

// keepNote is the preservation fact the popup copy carries (§12) —
// mirrors settingsview's keepNote so the two never drift apart. Root-level
// flattened runtime paths (§11): the flattened install is the real layout;
// toolchains/ lands with #197, the preserve rule is already live.
const keepNote = "Kept: proxy/allowlist.txt (prompted), searxng/settings.yml, toolchains/custom/, toolchains/snapshots/, your configs. Your Dockerfile.custom is never touched — see the release notes for porting."

// confirmTitle/confirmBody are the shared confirm popup's copy for the
// update run (ADR-0021 set carried 1:1; the popup carries the keep-note).
const (
	confirmTitle = "Update oc-sandbox?"
	confirmBody  = "This runs the install script for the latest release.\n" + keepNote
)

// preConfirmTitle/preConfirmBody are the danger confirm's copy for the
// prerelease run (ADR-0046): the warning line plus the keep-note, so
// the opt-in and the exit hatch read in one place.
const preConfirmTitle = "Update to prerelease?"

func preConfirmBody(st updateState) string {
	return "This installs the prerelease " + st.Pre +
		" — prereleases may be unstable; the regular Update returns to the latest stable release.\n" + keepNote
}

// preVisible reports whether the prerelease row renders: the latest
// prerelease strictly newer than the latest regular release (ADR-0046).
func preVisible(st updateState) bool { return preRowVisible(st.Pre, st.Latest) }

// preCurrent reports whether the installed version is exactly the
// latest prerelease — the row's "current" marker; the action hides
// (re-installing the same tag buys nothing).
func preCurrent(st updateState) bool { return st.Pre != "" && st.Installed == st.Pre }

// releaseBase is the GitHub release page the version tags anchor to
// (#225): the tag is appended exactly as stored — no normalization, and
// the link is blind (no existence check; a deleted release 404s).
const releaseBase = "https://github.com/shredingerlabs/oc_sandbox/releases/tag/"

// hasTag reports whether a row value is a real release tag — anything
// but the "unknown" fallback or empty anchors (#225).
func hasTag(v string) bool { return v != "" && v != "unknown" }

// latestLinked reports whether the "Latest version" row anchors its
// tag (#225): only the tag branch — not-checked and check-failed stay
// plain.
func latestLinked(st updateState) bool {
	return st.Checked && !st.CheckFailed && hasTag(st.Latest)
}

// isPreInstalled reports whether the installed version is a prerelease
// build — the persistent note's gate (ADR-0046).
func isPreInstalled(st updateState) bool { return isPrerelease(st.Installed) }

func (s *Server) handleUpdateCard(w http.ResponseWriter, r *http.Request) {
	writeUpdateCard(w, s.updater.cardState())
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	s.updater.Check()
	writeUpdateCard(w, s.updater.cardState())
}

func (s *Server) handleUpdateRun(w http.ResponseWriter, r *http.Request) {
	s.updater.Run()
	writeUpdateCard(w, s.updater.cardState())
}

// handleUpdateRunPre starts the prerelease run (ADR-0046): the same
// exclusive op, the tag pinned server-side from the check state — a
// request without a visible prerelease is a no-op that still answers
// the current card.
func (s *Server) handleUpdateRunPre(w http.ResponseWriter, r *http.Request) {
	s.updater.RunPre()
	writeUpdateCard(w, s.updater.cardState())
}

func writeUpdateCard(w http.ResponseWriter, st updateState) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := updateCardTmpl.Execute(w, st); err != nil {
		http.Error(w, "render failed", http.StatusInternalServerError)
	}
}

// latestRow renders the "Latest version" row's plain text: not checked
// yet or check failed — the tag branch anchors in the template (#225).
func latestRow(st updateState) string {
	switch {
	case !st.Checked:
		return "Latest version: checking…"
	default:
		return "Latest version: not available (check failed)"
	}
}

// verdictRow renders the phase verdict line. From a prerelease install
// the regular Update is the exit hatch (ADR-0046) — the verdict stays
// honest about the direction when the stable target sits below.
func verdictRow(st updateState) string {
	switch st.Phase {
	case PhaseAvailable:
		if isPrerelease(st.Installed) && newerSuffixBlind(st.Installed, st.Latest) {
			return "Update available! (downgrade to the latest stable release)"
		}
		return "Update available!"
	case PhaseUpToDate:
		return "You are up to date."
	case PhaseInstalling:
		return "Updating…"
	}
	return ""
}

// inRun reports whether the phase belongs to (or follows) a run — the
// log pane stays visible then, its content streaming via line events.
func inRun(phase string) bool {
	return phase == PhaseInstalling || phase == PhaseApplied || phase == PhaseFailed
}

// updateCardTmpl renders the Update card fragment. The verdict rows are
// the phase rendering (§12): purely from the updater state — the same
// state the SSE `update` event carries. The three version tags anchor
// to their GitHub release page (#225) — the server template and the
// SSE renderer agree. The prerelease row and its
// danger action render only while the latest prerelease is strictly
// newer than the latest regular release (ADR-0046).
var updateCardTmpl = template.Must(template.New("updatecard").
	Funcs(template.FuncMap{
		"latestRow":       latestRow,
		"latestLinked":    latestLinked,
		"releaseBase":     func() string { return releaseBase },
		"hasTag":          hasTag,
		"preVisible":      preVisible,
		"preCurrent":      preCurrent,
		"isPreInstalled":  isPreInstalled,
		"verdictRow":      verdictRow,
		"inRun":           inRun,
		"keepNote":        func() string { return keepNote },
		"confirmTitle":    func() string { return confirmTitle },
		"confirmBody":     func() string { return confirmBody },
		"preConfirmTitle": func() string { return preConfirmTitle },
		"preConfirmBody":  preConfirmBody,
	}).
	Parse(
		`<section class="update-card" data-role="update-card">
  <h2>Update</h2>
  <div class="rows">
    <div class="row" data-role="update-installed">Installed version: {{if hasTag .Installed}}<a href="{{releaseBase}}{{.Installed}}" target="_blank" rel="noopener noreferrer">{{.Installed}}</a>{{else}}{{.Installed}}{{end}}</div>
    <div class="row" data-role="update-latest">{{if latestLinked .}}Latest version: <a href="{{releaseBase}}{{.Latest}}" target="_blank" rel="noopener noreferrer">{{.Latest}}</a>{{else}}{{latestRow .}}{{end}}</div>
    <div class="row" data-role="update-prerelease"{{if not (preVisible .)}} hidden{{end}}>Latest prerelease: {{if .Pre}}<a href="{{releaseBase}}{{.Pre}}" target="_blank" rel="noopener noreferrer">{{.Pre}}</a>{{if preCurrent .}} (current){{end}}{{end}}</div>
    <div class="row verdict" data-role="update-verdict" data-phase="{{.Phase}}">{{verdictRow .}}</div>
    <div class="row warn" data-role="update-error"{{if not .RunErr}} hidden{{end}}>{{if .RunErr}}Update failed: {{.RunErr}}{{end}}</div>
    <div class="row note" data-role="update-note"{{if not .Updated}} hidden{{end}}>Update installed — restart oc-sandbox to apply.</div>
    <div class="row note" data-role="update-pre-note"{{if not (isPreInstalled .)}} hidden{{end}}>Prerelease build — the regular Update returns to the latest stable release.</div>
    <div class="row muted">The update runs the install script for the latest release.</div>
    <div class="row muted">{{keepNote}}</div>
  </div>
  <div class="actions">
    <button class="btn ghost" data-role="update-check" hx-post="update/check" hx-target="closest section" hx-swap="outerHTML">Check now</button>
    <button class="btn primary" data-role="update-run"{{if eq .Phase "installing"}} disabled{{end}}
      data-confirm-title="{{confirmTitle}}" data-confirm-body="{{confirmBody}}">Update</button>
    <button class="btn danger-ghost" data-role="update-run-prerelease"{{if or (not (preVisible .)) (preCurrent .)}} hidden{{end}}{{if and (preVisible .) (not (preCurrent .)) (eq .Phase "installing")}} disabled{{end}}
      hx-post="update/run-prerelease" hx-target="closest section" hx-swap="outerHTML"
      data-confirm-popup data-confirm-title="{{preConfirmTitle}}" data-confirm-question="{{preConfirmBody .}}"
      data-confirm-label="Update to prerelease" data-confirm-danger>Update to prerelease</button>
  </div>
  <pre class="logpane" data-role="update-log"{{if not (inRun .Phase)}} hidden{{end}}></pre>
</section>
`))
