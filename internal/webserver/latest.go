// Advisory latest-version lookups for the recipe editor's tools table
// (the "Search latest" button): one adapter per pin kind — pypi.org,
// registry.npmjs.org, the GitHub releases API (github-URL pins ride
// their own owner/repo; the rustup pin rides rust-lang/rust). Strictly
// user-triggered, strictly advisory: a lookup writes nothing and gates
// nothing — build-time fetches stay direct-from-source with no
// release-API queries (recipes never carry these URLs; ADR 0045). The
// endpoints are vars — the seam the tests ride (and the shape an
// offline host fails through: the row shows the failure, the page
// keeps working).

package webserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
)

var latestBase = struct{ pypi, npm, github string }{
	pypi:   "https://pypi.org",
	npm:    "https://registry.npmjs.org",
	github: "https://api.github.com",
}

// lookupLatest resolves one parsed tool's latest version from its
// registry. Errors are the caller's to render as the row's honest
// "lookup failed".
func lookupLatest(tool discovery.RecipeTool) (string, error) {
	switch tool.Kind {
	case discovery.ToolPip:
		var body struct {
			Info struct {
				Version string `json:"version"`
			} `json:"info"`
		}
		if err := latestGetJSON(latestBase.pypi+"/pypi/"+tool.Name+"/json", &body); err != nil {
			return "", err
		}
		if body.Info.Version == "" {
			return "", errors.New("pypi: no version")
		}
		return body.Info.Version, nil
	case discovery.ToolNpm:
		var body struct {
			Version string `json:"version"`
		}
		if err := latestGetJSON(latestBase.npm+"/"+tool.Name+"/latest", &body); err != nil {
			return "", err
		}
		if body.Version == "" {
			return "", errors.New("npm: no version")
		}
		return body.Version, nil
	case discovery.ToolRustup, discovery.ToolGithub:
		if tool.Repo == "" {
			return "", errors.New("no repo to look up")
		}
		var body struct {
			TagName string `json:"tag_name"`
		}
		if err := latestGetJSON(latestBase.github+"/repos/"+tool.Repo+"/releases/latest", &body); err != nil {
			return "", err
		}
		if body.TagName == "" {
			return "", errors.New("github: no release tag")
		}
		return strings.TrimPrefix(body.TagName, "v"), nil
	}
	return "", fmt.Errorf("no lookup for pin kind %s", tool.Kind)
}

// latestGetJSON is the one HTTP shape all three registries share: a GET
// returning JSON (the update check's same client discipline — short
// timeout, explicit UA, non-200 is an error).
func latestGetJSON(url string, out any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "oc-sandbox-webui")
	resp, err := latestClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

var latestClient = &http.Client{Timeout: checkTimeout}

// escapeNpmName is gone — the registry serves scoped names on their
// plain decoded path (/@scope/pkg/latest), no %2F escaping needed.
