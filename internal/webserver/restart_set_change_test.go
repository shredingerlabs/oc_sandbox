package webserver

// The diagnose loop for "restart after a toolchain-set change does not
// build": running container on the OLD set image, a settings POST adds a
// toolchain, then the card restart — the restart op must run the inline
// Build now (build-images.sh --set) BEFORE anything stops (WP-6) and the
// fresh start must ride the NEW set image.

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/openworkspace"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
)

func TestRestartAfterToolchainSetChangeBuildsBeforeStop(t *testing.T) {
	home := t.TempDir()
	seedToolchainsManifest(t, home) // valid recipes for go, rust, …
	root := seedWorkspaceToolchains(t, home, "alpha", []string{"go"}, nil)
	reg := &registry.Registry{Home: home}
	ws, err := reg.ByName("alpha")
	if err != nil {
		t.Fatalf("registry: %v", err)
	}
	cname := registry.ContainerName(ws.ContainerID)
	if err := reg.UpdateStatus(root, "running"); err != nil {
		t.Fatalf("seed running: %v", err)
	}

	oldTag, ok := openworkspace.SetTagFor(tcRootOf(home), []string{"go"})
	if !ok {
		t.Fatal("old set tag underivable")
	}
	newTag, ok := openworkspace.SetTagFor(tcRootOf(home), []string{"go", "rust"})
	if !ok {
		t.Fatal("new set tag underivable")
	}

	live := true
	built := map[string]bool{oldTag: true} // the old set's image exists; the new one arrives via the build
	var events []string
	fake := &cmdrun.Fake{Script: func(name string, args []string) (string, error) {
		switch name {
		case "podman":
			rest := strings.Join(args, " ")
			switch {
			case strings.HasPrefix(rest, "ps --format {{.Names}}\t{{.Image}}"):
				if live {
					return cname + "\t" + oldTag, nil
				}
				return "", nil
			case strings.HasPrefix(rest, "ps --format {{.Names}}"):
				if live {
					return cname + "\n", nil
				}
				return "", nil
			case strings.HasPrefix(rest, "image exists"):
				if built[args[len(args)-1]] {
					return "", nil
				}
				return "", fmt.Errorf("no such image")
			case strings.HasPrefix(rest, "pod exists"):
				return "", fmt.Errorf("no pod")
			case strings.HasPrefix(rest, "stop"):
				events = append(events, "stop")
				live = false
				return "stopped", nil
			}
			return "", nil
		case "bash":
			if strings.HasSuffix(args[0], "build-images.sh") {
				events = append(events, "build "+strings.Join(args[1:], " "))
				built[newTag] = true // the builder tagged the new set image
				return "built", nil
			}
			events = append(events, "start "+strings.Join(args[1:], " "))
			live = true
			return "started", nil
		}
		return "", nil
	}}
	s := startServerWith(t, home, fake)

	// 1. The settings save adds rust to the set.
	resp := postVals(t, s.URL()+"workspaces/alpha/settings", url.Values{
		"toolchains_present": {"1"},
		"toolchains":         {"go", "rust"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("settings POST status = %d, want 200", resp.StatusCode)
	}
	cfg, err := sandboxcfg.Read(sandboxcfg.Path(root), tcRootOf(home))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.Toolchains, ",") != "go,rust" {
		t.Fatalf("settings save did not persist the new set: %v", cfg.Toolchains)
	}

	// 2. The restart: the replacement builds BEFORE anything stops.
	v := sidecarPOST(t, s.URL()+"workspaces/alpha/restart", "")
	if !scOK(v) {
		t.Fatalf("restart sidecar = %v, want ok:true", v)
	}
	waitFor(t, "restart chain after a set change", func() bool {
		ws, err := reg.ByName("alpha")
		return err == nil && ws.ContainerStatus == "running" && len(events) >= 3
	})

	var builtSeen, stopped, started bool
	var buildLine, startLine string
	for _, e := range events {
		switch {
		case strings.HasPrefix(e, "build "):
			builtSeen = true
			buildLine = e
		case e == "stop":
			stopped = true
		case strings.HasPrefix(e, "start "):
			started = true
			startLine = e
		}
	}
	if !builtSeen {
		t.Fatalf("restart after a set change ran no build; events = %v", events)
	}
	if !strings.Contains(buildLine, "--set go,rust") {
		t.Fatalf("build call = %q, want the new set's --set go,rust", buildLine)
	}
	if events[0] != buildLine || !stopped || !started {
		t.Fatalf("expected build BEFORE stop BEFORE start; events = %v", events)
	}
	if !strings.Contains(startLine, "--toolchains go,rust") {
		t.Fatalf("start args = %q, want the new set riding along", startLine)
	}
}
