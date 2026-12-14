package webserver

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The Settings → Update card over HTTP (spec §9): GET /update renders
// the HTMX fragment from the updater state; POST /update/check re-runs
// the check and returns the fragment; POST /update/run starts the
// exclusive run and returns the fragment at once (the phase events ride
// /events). All under the token grammar the middleware enforces.

func postPlain(t *testing.T, url string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/x-www-form-urlencoded", strings.NewReader(""))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// GET /update renders the card: installed/latest rows, the two actions
// and the log pane slot.
func TestUpdateFragmentRendersCard(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	doc := body(t, get(t, s.URL()+"update"))
	for _, want := range []string{
		`Installed version: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v1.0.0" target="_blank" rel="noopener noreferrer">v1.0.0</a>`, // #225 anchored tag
		"Latest version: checking…",
		"data-role=\"update-check\"",              // Check now
		"data-role=\"update-run\"",                // Update
		`data-role="update-log"`,                  // embedded log pane slot
		`data-confirm-title="Update oc-sandbox?"`, // shared confirm popup
		"Kept: proxy/allowlist.txt",               // popup copy carries the keep-note (§12/#215 re-key)
		"Dockerfile.custom is never touched",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("update card missing %q:\n%s", want, doc)
		}
	}
}

// The verdict rows render from the phase; a failed run keeps the error
// visible on the card until the next attempt.
func TestUpdateFragmentRendersPhases(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater

	// available: the verdict row and an enabled Update button
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = noPre
	u.Check()
	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `Latest version: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v2.0.0" target="_blank" rel="noopener noreferrer">v2.0.0</a>`) ||
		!strings.Contains(doc, "Update available!") {
		t.Fatalf("available card:\n%s", doc)
	}

	// installing: the Update button disables
	release := make(chan struct{})
	u.fetchScript = func() (string, error) { return "/tmp/install.sh", nil }
	u.runScript = func(script string, args []string, emit func(string)) error {
		<-release
		return errSentinel // this first run fails
	}
	u.Run()
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Updating…") || !strings.Contains(doc, `data-role="update-run" disabled`) {
		t.Fatalf("installing card:\n%s", doc)
	}

	// failed: the reason persists on the card
	close(release)
	waitForUpdates(t, subscribe(s.hub), PhaseFailed)
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Update failed: "+errSentinel.Error()) {
		t.Fatalf("failed card:\n%s", doc)
	}

	// applied: the persistent restart note, no error
	u.runScript = func(script string, args []string, emit func(string)) error { return nil }
	u.Run()
	waitForUpdates(t, subscribe(s.hub), PhaseApplied)
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Update installed — restart oc-sandbox to apply.") {
		t.Fatalf("applied card missing the restart note:\n%s", doc)
	}
	if strings.Contains(doc, "Update failed:") {
		t.Fatalf("applied card still shows the stale error:\n%s", doc)
	}
}

// POST /update/check re-runs the check on demand and returns the fresh
// card.
func TestUpdateCheckNowEndpoint(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	writeVersion(t, s.opts.InstallRoot, "v1.0.0")
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = noPre

	resp := postPlain(t, s.URL()+"update/check")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	doc := body(t, resp)
	if !strings.Contains(doc, "Update available!") || !strings.Contains(doc, "v2.0.0") {
		t.Fatalf("check-now response did not re-run the check:\n%s", doc)
	}
}

// The prerelease row (ADR-0046): renders only while the latest
// prerelease is strictly newer than the latest regular release; its
// Update to prerelease button rides the danger confirm (red OK) with
// the warning line.
func TestUpdateFragmentPrereleaseRow(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = func() (string, error) { return "v3.0.0-beta", nil }
	u.Check()

	doc := body(t, get(t, s.URL()+"update"))
	for _, want := range []string{
		`Latest prerelease: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v3.0.0-beta" target="_blank" rel="noopener noreferrer">v3.0.0-beta</a>`, // #225 anchored tag
		`data-role="update-run-prerelease"`, // the danger action
		`data-confirm-popup`,
		`data-confirm-title="Update to prerelease?"`,
		"prereleases may be unstable", // the warning line rides the popup copy
		`data-confirm-label="Update to prerelease"`,
		`data-confirm-danger`, // red OK in the shared popup
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("prerelease card missing %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, `data-role="update-prerelease" hidden`) {
		t.Fatalf("visible prerelease row rendered hidden:\n%s", doc)
	}
	// A stable install: the prerelease-build note stays hidden.
	if !strings.Contains(doc, `data-role="update-pre-note" hidden`) {
		t.Fatalf("stable install must hide the prerelease-build note:\n%s", doc)
	}
}

// The prerelease row hides when the prerelease is not strictly newer
// than the latest regular release — row and button both.
func TestUpdateFragmentPrereleaseHiddenWhenNotNewer(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = func() (string, error) { return "v1.5.0-beta", nil }
	u.Check()

	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `data-role="update-prerelease" hidden`) ||
		!strings.Contains(doc, `data-role="update-run-prerelease" hidden`) {
		t.Fatalf("not-newer prerelease must hide row and button:\n%s", doc)
	}
}

// An installed prerelease keeps the persistent build note, and the
// verdict stays honest about the exit-hatch direction (ADR-0046).
func TestUpdateFragmentPrereleaseBuildNoteAndDowngradeVerdict(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	writeVersion(t, s.opts.InstallRoot, "v1.3.0-rc.2")
	u.check = func() (string, error) { return "v1.2.1", nil }
	u.preCheck = noPre

	// The stable target sits below the prerelease → honest downgrade.
	u.Check()
	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Prerelease build — the regular Update returns to the latest stable release.") ||
		strings.Contains(doc, `data-role="update-pre-note" hidden`) {
		t.Fatalf("prerelease install must show the build note:\n%s", doc)
	}
	if !strings.Contains(doc, "Update available! (downgrade to the latest stable release)") {
		t.Fatalf("downgrade verdict missing:\n%s", doc)
	}

	// The stable release catches up past the prerelease's base → a
	// plain upgrade offer, no downgrade label.
	u.check = func() (string, error) { return "v1.3.0", nil }
	u.Check()
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Update available!") || strings.Contains(doc, "(downgrade") {
		t.Fatalf("caught-up verdict must be the plain upgrade offer:\n%s", doc)
	}
}

// POST /update/run-prerelease starts the exclusive prerelease run and
// answers at once; a repeat while installing is the familiar no-op.
func TestUpdateRunPrereleaseEndpoint(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	writeVersion(t, s.opts.InstallRoot, "v1.0.0")
	u.check = func() (string, error) { return "v1.1.0", nil }
	u.preCheck = func() (string, error) { return "v3.0.0-beta", nil }
	u.Check()

	release := make(chan struct{})
	var started int
	var gotArgs []string
	u.fetchScript = func() (string, error) { return "/tmp/install.sh", nil }
	u.runScript = func(script string, args []string, emit func(string)) error {
		started++
		gotArgs = args
		<-release
		return nil
	}

	resp := postPlain(t, s.URL()+"update/run-prerelease")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	doc := body(t, resp)
	if !strings.Contains(doc, `data-role="update-run" disabled`) {
		t.Fatalf("prerelease run must render the installing card:\n%s", doc)
	}
	if len(gotArgs) != 3 || gotArgs[0] != "--yes" || gotArgs[1] != "--version" || gotArgs[2] != "v3.0.0-beta" {
		t.Fatalf("install args = %v, want [--yes --version v3.0.0-beta]", gotArgs)
	}

	// A repeat while installing: still 200, never a second op.
	if resp := postPlain(t, s.URL()+"update/run-prerelease"); resp.StatusCode != http.StatusOK {
		t.Fatalf("repeat status = %d, want 200", resp.StatusCode)
	}
	close(release)
	waitForUpdates(t, subscribe(s.hub), PhaseApplied)
	if started != 1 {
		t.Fatalf("run script executed %d times, want exactly 1", started)
	}
}

// The three version rows anchor their tags to the GitHub release page
// (#225): the tag appended exactly as stored (no normalization), a new
// tab with noopener noreferrer, only the tag inside the anchor. The
// plain-text renders stay plain: "checking…", "(check failed)", the
// "unknown" fallback. The link is blind — no existence check.
func TestUpdateFragmentReleaseLinks(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	// Before the first check: the installed tag anchors, "checking…"
	// stays plain.
	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `Installed version: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v1.0.0" target="_blank" rel="noopener noreferrer">v1.0.0</a>`) {
		t.Fatalf("installed row missing the release anchor:\n%s", doc)
	}
	if !strings.Contains(doc, "Latest version: checking…") || strings.Contains(doc, `releases/tag/checking`) {
		t.Fatalf("checking… must stay plain text:\n%s", doc)
	}

	// The latest tag anchors exactly as carried — the suffix survives.
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0-rc1", nil }
	u.preCheck = noPre
	u.Check()
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `Latest version: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v2.0.0-rc1" target="_blank" rel="noopener noreferrer">v2.0.0-rc1</a>`) {
		t.Fatalf("latest row missing the release anchor:\n%s", doc)
	}

	// A failed check renders the reason plain — no dead link.
	u.check = func() (string, error) { return "", errors.New("boom") }
	u.Check()
	doc = body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Latest version: not available (check failed)") ||
		strings.Contains(doc, "releases/tag/v2.0.0-rc1") {
		t.Fatalf("check failed must stay plain text:\n%s", doc)
	}
}

// The "unknown" fallback stays plain text — never a link to nothing
// (#225).
func TestUpdateFragmentUnknownInstalledPlain(t *testing.T) {
	s := New(Options{BasePort: 0, InstallRoot: t.TempDir()}) // no VERSION file, no compiled version
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, "Installed version: unknown") || strings.Contains(doc, "releases/tag/") {
		t.Fatalf("unknown fallback must stay plain text:\n%s", doc)
	}
}

// The prerelease tag anchors too; the "(current)" marker stays outside
// the anchor (#225).
func TestUpdateFragmentPrereleaseAnchorCurrentMarker(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	writeVersion(t, s.opts.InstallRoot, "v3.0.0-beta")
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = func() (string, error) { return "v3.0.0-beta", nil }
	u.Check()

	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `Latest prerelease: <a href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v3.0.0-beta" target="_blank" rel="noopener noreferrer">v3.0.0-beta</a> (current)`) {
		t.Fatalf("prerelease row missing the anchored tag with the plain marker:\n%s", doc)
	}
}

// The tag HTML-escapes inside the anchor — href and link text (#225).
func TestUpdateFragmentEscapesTagInAnchor(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return `v2.0.0&<x>`, nil }
	u.preCheck = noPre
	u.Check()

	doc := body(t, get(t, s.URL()+"update"))
	// html/template escapes per context: the text HTML-escapes, the
	// href URL-escapes (<x> → %3cx%3e).
	if !strings.Contains(doc, `href="https://github.com/shredingerlabs/oc_sandbox/releases/tag/v2.0.0&amp;%3cx%3e"`) ||
		!strings.Contains(doc, `rel="noopener noreferrer">v2.0.0&amp;&lt;x&gt;</a>`) {
		t.Fatalf("tag not escaped in the anchor:\n%s", doc)
	}
}

// POST /update/run starts the exclusive run and answers at once — the
// phases stream via /events, never blocking the request.
func TestUpdateRunEndpointStartsAndAnswers(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = noPre
	u.Check()

	release := make(chan struct{})
	defer close(release)
	u.fetchScript = func() (string, error) { return "/tmp/install.sh", nil }
	u.runScript = func(script string, args []string, emit func(string)) error {
		<-release
		return nil
	}
	done := make(chan struct{})
	go func() { defer close(done); postPlain(t, s.URL()+"update/run") }()

	// The request must not wait for the script.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("POST /update/run blocked on the update op")
	}
	// The run is live (served fragment shows installing).
	doc := body(t, get(t, s.URL()+"update"))
	if !strings.Contains(doc, `data-role="update-run" disabled`) {
		t.Fatalf("card after run start:\n%s", doc)
	}
}

// Check now stays usable while the update runs: it answers 200 and does
// not flip the installing phase.
func TestUpdateCheckEndpointWhileInstalling(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = noPre
	u.Check()

	release := make(chan struct{})
	defer close(release)
	u.fetchScript = func() (string, error) { return "/tmp/install.sh", nil }
	u.runScript = func(script string, args []string, emit func(string)) error {
		<-release
		return nil
	}
	u.Run()

	resp := postPlain(t, s.URL()+"update/check")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("check during installing: status = %d, want 200", resp.StatusCode)
	}
	if ev := u.snapshot(); ev.Phase != PhaseInstalling {
		t.Fatalf("phase after check during run = %q, want installing", ev.Phase)
	}
}

// POST /update/run while installing is a no-op that still answers 200
// with the current card (server-side enforcement of the disabled button).
func TestUpdateRunEndpointWhileInstalling(t *testing.T) {
	s := New(Options{BasePort: 0, Version: "v1.0.0", InstallRoot: t.TempDir()})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := s.updater
	u.check = func() (string, error) { return "v2.0.0", nil }
	u.preCheck = noPre
	u.Check()

	release := make(chan struct{})
	var started int
	u.fetchScript = func() (string, error) { return "/tmp/install.sh", nil }
	u.runScript = func(script string, args []string, emit func(string)) error {
		started++
		<-release
		return nil
	}
	ch := subscribe(s.hub)
	u.Run()
	waitForUpdates(t, ch, PhaseInstalling)

	resp := postPlain(t, s.URL()+"update/run")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	close(release)
	waitForUpdates(t, ch, PhaseApplied)
	if started != 1 {
		t.Fatalf("run script executed %d times, want exactly 1", started)
	}
}
