package webserver

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
)

// The advisory latest-version lookups (the tools table's Search latest):
// one adapter per pin kind, all user-triggered, all failures honest —
// the lookups never gate anything and never write a recipe. Endpoints
// are overridable (tests ride httptest; the same seam covers offline
// hosts — the failure is the caller's toast, never an error page).

// latestServe spins one httptest server returning body and points the
// named endpoint at it; it returns a closer via t.Cleanup.
func latestServe(t *testing.T, endpoint, path, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	switch endpoint {
	case "pypi":
		latestBase.pypi = srv.URL
	case "npm":
		latestBase.npm = srv.URL
	case "github":
		latestBase.github = srv.URL
	}
}

func TestLookupLatestPip(t *testing.T) {
	latestServe(t, "pypi", "/pypi/platformio/json",
		`{"info":{"name":"platformio","version":"6.2.5"}}`)
	got, err := lookupLatest(discovery.RecipeTool{
		Name: "platformio", Kind: discovery.ToolPip, Version: "6.1.16",
	})
	if err != nil || got != "6.2.5" {
		t.Fatalf("lookupLatest pip = %q, %v; want 6.2.5", got, err)
	}
}

func TestLookupLatestNpmScoped(t *testing.T) {
	latestServe(t, "npm", "/@types/node/latest", `{"name":"@types/node","version":"22.11.5"}`)
	got, err := lookupLatest(discovery.RecipeTool{
		Name: "@types/node", Kind: discovery.ToolNpm, Version: "22.10.1",
	})
	if err != nil || got != "22.11.5" {
		t.Fatalf("lookupLatest npm = %q, %v; want 22.11.5", got, err)
	}
}

func TestLookupLatestGithubAndRustup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/anomalyco/opencode/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v2.5.1"}`))
		case "/repos/rust-lang/rust/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"1.91.1"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	latestBase.github = srv.URL
	got, err := lookupLatest(discovery.RecipeTool{
		Name: "opencode", Kind: discovery.ToolGithub, Version: "2.4.2",
		Repo: "anomalyco/opencode",
	})
	if err != nil || got != "2.5.1" {
		t.Fatalf("lookupLatest github = %q, %v; want 2.5.1", got, err)
	}
	got, err = lookupLatest(discovery.RecipeTool{
		Name: "rust", Kind: discovery.ToolRustup, Version: "1.90.0",
		Repo: "rust-lang/rust",
	})
	if err != nil || got != "1.91.1" {
		t.Fatalf("lookupLatest rustup = %q, %v; want 1.91.1 (rust-lang/rust ride the github adapter)", got, err)
	}
}

func TestLookupLatestFailure(t *testing.T) {
	latestServe(t, "pypi", "/pypi/other/json", `{}`)
	if _, err := lookupLatest(discovery.RecipeTool{
		Name: "platformio", Kind: discovery.ToolPip, Version: "6.1.16",
	}); err == nil {
		t.Fatal("a failed lookup must be an error (the row shows it honestly)")
	}
}
