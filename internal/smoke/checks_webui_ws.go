package smoke

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
	"github.com/shredingerlabs/oc-sandbox/internal/webserver"
)

// checkWebUIWorkspaces seeds the smoke harness's Open Workspace flows
// (#153, A-list): auth on the new routes, the card grid (Standard
// always-web Open, Advanced configured variant + access rows), the
// server-side ?q= filter, the start chain (StartArgs vector + verified
// registry writes + Container-center reuse), the taskmgr-mirrored queue
// (one-at-a-time per workspace, queued-not-refused, parallel across
// workspaces), the fresh-per-request pair link and the headless access
// fallback. The runner is faked; nothing external is touched.
func checkWebUIWorkspaces(home, root string) Item {
	p := newPhase("A13", "Open Workspace screen: cards, ?q= filter, start chain with Container-center reuse, taskmgr queue semantics (one-at-a-time per workspace), fresh pair link, access variants + headless fallback, display_mode default + persistence, favorite toggle round-trip (#153, #175)")

	// Fixture install: two workspaces with distinct sandbox configs,
	// plus a stored-toolchains workspace carrying pi-agent (#218).
	rootA := seedWSFixture(home, "mural", "swdev", []string{}, "web")
	rootB := seedWSFixture(home, "lab", "web", []string{"hil_mode"}, "console")
	rootC := seedWSFixtureToolchains(home, "pier", []string{"cpp", "go", "pi-agent"})

	var mu sync.Mutex
	bashArgs := [][]string{} // full start.sh invocation vectors
	runningA := false
	pairCalls := 0
	release := make(chan struct{}) // unblocks one blocked start.sh call
	fake := &cmdrun.Fake{Script: func(name string, args []string) (string, error) {
		switch name {
		case "podman":
			switch args[0] {
			case "ps":
				if runningA {
					return "opencode-sandbox-" + registry.ContainerIdentity(rootA) + "\n", nil
				}
				return "", nil
			case "port":
				return "127.0.0.1:4123\n", nil
			case "exec":
				mu.Lock()
				pairCalls++
				n := pairCalls
				mu.Unlock()
				// each pair call mints its own one-time link (§10)
				return "http://127.0.0.1:4123/pair?tkt=smoke-" + strconv.Itoa(n) + "\n", nil
			}
			return "", nil
		case "bash":
			mu.Lock()
			bashArgs = append(bashArgs, args)
			mu.Unlock()
			<-release // block the op: the queue assertions hold it
			if args[1] == rootA {
				runningA = true // verified start: the fresh ps sees it live
			}
			return "start.sh output line\n", nil
		}
		return "", nil
	}}

	spawned := ""
	headless := struct{ on bool }{}
	s := webserver.New(webserver.Options{
		BasePort: 0, Home: home,
		Deps: &webserver.Deps{
			Run:         fake,
			Registry:    &registry.Registry{Home: home},
			StartScript: filepath.Join(home, ".oc-sandbox", "scripts", "start.sh"),
		},
		TerminalSpawn: func(command string) error {
			if headless.on {
				return &spawnErr{}
			}
			spawned = command
			return nil
		},
	})
	if err := s.Start(); err != nil {
		p.reasonf("start: %v", err)
		return p.finish()
	}
	defer func() { _ = s.Close() }()

	client := &http.Client{}
	get := func(url string) (*http.Response, string) {
		resp, err := client.Get(url)
		if err != nil {
			p.reasonf("GET %s: %v", url, err)
			return nil, ""
		}
		defer resp.Body.Close()
		return resp, readBody(resp)
	}
	post := func(target string, form map[string]string) (*http.Response, string) {
		vals := make(url.Values, len(form))
		for k, v := range form {
			vals.Set(k, v)
		}
		resp, err := client.PostForm(target, vals)
		if err != nil {
			p.reasonf("POST %s: %v", target, err)
			return nil, ""
		}
		defer resp.Body.Close()
		return resp, readBody(resp)
	}

	// Auth grammar: the new routes refuse missing/wrong tokens with 404
	// — unsafe verbs included.
	base := strings.Replace(s.URL(), "/t/"+s.Token()+"/", "/", 1)
	for _, route := range []string{
		"workspaces/mural/start", "workspaces/mural/access", "workspaces/mural/pair-link",
	} {
		for _, prefix := range []string{base, base + "t/00000000000000000000000000000000/"} {
			resp, _ := post(prefix+route, map[string]string{"variant": "console"})
			if resp == nil || resp.StatusCode != http.StatusNotFound {
				p.reasonf("auth: POST %s%s must refuse with 404, got %v", prefix, route, respStatusCT(resp))
			}
		}
	}

	// Cards: all three accesses render on every card (Web · OpenCode ·
	// Console, ADR-0033 cards — no Open button, no card delete; the
	// card stop is back, ADR-0033 update).
	resp, body := get(s.URL() + "workspaces")
	if resp == nil || resp.StatusCode != http.StatusOK {
		p.reasonf("GET /workspaces: want 200, got %v", respStatusCT(resp))
	} else {
		for _, want := range []string{
			`data-ws="mural"`, `data-ws="lab"`,
			// WP-5 derived identity: bundle-name chips with the member
			// list as tooltip, one generic glyph, the matching bundle's
			// hue (the retired per-edition glyph attribute stays banned).
			`>swdev</span>`, `>web</span>`,
			`title="4 toolchains: cpp, go, java, rust"`,
			`title="3 toolchains: mcp-tools, node-dev, playwright"`,
			`data-glyph="layers"`,
			`data-chip="hil"`,
			`data-act="web"`, `data-act="opencode"`, `data-act="console"`,
			`data-confirm="restart"`, `data-confirm="stop"`,
		} {
			if !strings.Contains(body, want) {
				p.reasonf("cards missing %q", want)
			}
		}
		for _, banned := range []string{`data-act="open"`, `data-confirm="delete"`, `data-edition=`} {
			if strings.Contains(body, banned) {
				p.reasonf("cards must not carry the retired surface (%s)", banned)
			}
		}
	}

	// Pi start variant (#218): the workspace whose stored toolchain set
	// carries pi-agent renders the ghost Advanced-only Pi button in the
	// Web · OpenCode · Pi · Console order; the swdev/web seeds never do.
	_, pbody := get(s.URL() + "workspaces")
	cardSlice := func(doc, ws string) string {
		i := strings.Index(doc, `data-ws="`+ws+`"`)
		if i < 0 {
			return ""
		}
		card := doc[i:]
		if end := strings.Index(card, "<article"); end >= 0 {
			card = card[:end]
		}
		return card
	}
	pier := cardSlice(pbody, "pier")
	iWeb := strings.Index(pier, `data-act="web"`)
	iOC := strings.Index(pier, `data-act="opencode"`)
	iPi := strings.Index(pier, `data-act="pi"`)
	iCs := strings.Index(pier, `data-act="console"`)
	if iWeb < 0 || iOC < 0 || iPi < 0 || iCs < 0 || !(iWeb < iOC && iOC < iPi && iPi < iCs) {
		p.reasonf("pier card must read Web · OpenCode · Pi · Console:\n%s", pier)
	}
	if !strings.Contains(pier, `data-act="pi" data-advanced-only`) {
		p.reasonf("pier card's Pi button must be advanced-gated and ghost:\n%s", pier)
	}
	if mural := cardSlice(pbody, "mural"); strings.Contains(mural, `data-act="pi"`) {
		p.reasonf("swdev workspace must not render the Pi button:\n%s", mural)
	}

	// Server-side ?q= filtering.
	_, qbody := get(s.URL() + "workspaces?q=mur")
	if !strings.Contains(qbody, `data-ws="mural"`) || strings.Contains(qbody, `data-ws="lab"`) {
		p.reasonf("?q=alp must filter server-side")
	}

	// Queue semantics (mirror taskmgr): the first alpha start runs; the
	// second is queued-not-refused (200 while alpha runs); the beta
	// start runs IN PARALLEL with the still-running alpha op.
	r1, _ := post(s.URL()+"workspaces/mural/start", nil)
	if r1 == nil || r1.StatusCode != http.StatusOK {
		p.reasonf("start: want 200, got %v", respStatusCT(r1))
	}
	waitForBashRoot(p, &mu, &bashArgs, rootA, "first alpha start")
	r2, _ := post(s.URL()+"workspaces/mural/start", nil)
	if r2 == nil || r2.StatusCode != http.StatusOK {
		p.reasonf("queued start must be 200 (queued-not-refused), got %v", respStatusCT(r2))
	}
	if _, bfrag := post(s.URL()+"workspaces/lab/start", nil); bfrag == "" {
		p.reasonf("beta start: want 200")
	} else {
		waitForBashRoot(p, &mu, &bashArgs, rootB, "beta start while alpha still runs")
	}

	// StartArgs vector parity: start.sh <root> --edition … --container-id
	// … --use_websearch/--use_searxng/--use_context7 … --start_web --detach.
	release <- struct{}{} // finish alpha #1 — the queued alpha op reuses
	want := []string{rootA, "--edition", "swdev",
		"--container-id", registry.ContainerIdentity(rootA),
		"--use_stt", "--use_websearch", "off", "--use_searxng", "on", "--use_context7", "on", "--start_web", "--detach"}
	waitForBashCount(p, &mu, &bashArgs, 1, "alpha start.sh call")
	got := bashArgsSnapshot(&mu, &bashArgs)
	if !argsTailMatch(got[0], want) {
		p.reasonf("start.sh args = %v, want tail %v", got[0], want)
	}
	release <- struct{}{} // finish beta #1

	// Verified start flips the registry; a further start reuses the
	// running container — no new script run.
	waitRegistry(p, home, "mural", "running")
	r3, _ := post(s.URL()+"workspaces/mural/start", nil)
	if r3 == nil || r3.StatusCode != http.StatusOK {
		p.reasonf("reuse start: want 200, got %v", respStatusCT(r3))
	}
	if n := len(bashArgsSnapshot(&mu, &bashArgs)); n != 2 {
		p.reasonf("running container must be reused — start.sh ran %d times, want 2", n)
	}

	// Pair link: fresh per request, both fields in the sidecar (§10).
	first := postSidecar(p, s.URL()+"workspaces/lab/pair-link")
	second := postSidecar(p, s.URL()+"workspaces/lab/pair-link")
	if first["pair_link"] == "" || first["pair_link"] == second["pair_link"] {
		p.reasonf("pair link must be fresh per request: %v vs %v", first["pair_link"], second["pair_link"])
	}
	if first["plain_url"] != "http://127.0.0.1:4123" {
		p.reasonf("plain_url fallback missing: %v", first["plain_url"])
	}

	// Access console: spawns the host terminal with the exact command.
	_, abody := post(s.URL()+"workspaces/lab/access", map[string]string{"variant": "console"})
	if !strings.Contains(abody, `"opened":true`) ||
		!strings.Contains(abody, `"command":"podman exec -it --user dev opencode-sandbox-`) {
		p.reasonf("console access sidecar = %s", abody)
	}
	if !strings.HasSuffix(spawned, " bash") {
		p.reasonf("terminal spawn = %q, want the console exec", spawned)
	}

	// Headless fallback: spawn failure renders the exact copyable
	// command, the session stays pending (§3).
	headless.on = true
	_, hbody := post(s.URL()+"workspaces/lab/access", map[string]string{"variant": "console"})
	if !strings.Contains(hbody, `"opened":false`) || !strings.Contains(hbody, `"command":"podman exec -it --user dev opencode-sandbox-`) {
		p.reasonf("headless fallback sidecar = %s", hbody)
	}
	headless.on = false

	// Access pi (#218): spawns the host terminal with the exact Pi
	// exec; the headless fallback mirrors the copyable command.
	_, pabody := post(s.URL()+"workspaces/pier/access", map[string]string{"variant": "pi"})
	wantPiCmd := `"command":"podman exec -it --user dev opencode-sandbox-` + registry.ContainerIdentity(rootC) + ` pi"`
	if !strings.Contains(pabody, `"opened":true`) || !strings.Contains(pabody, wantPiCmd) {
		p.reasonf("pi access sidecar = %s", pabody)
	}
	if !strings.HasSuffix(spawned, " pi") {
		p.reasonf("terminal spawn = %q, want the pi exec", spawned)
	}
	headless.on = true
	_, phbody := post(s.URL()+"workspaces/pier/access", map[string]string{"variant": "pi"})
	if !strings.Contains(phbody, `"opened":false`) || !strings.Contains(phbody, wantPiCmd) {
		p.reasonf("pi headless fallback sidecar = %s", phbody)
	}
	headless.on = false

	// Display mode default + persistence (§14 A-list): a fresh home
	// reads back standard; an invalid value is refused 400 without
	// touching the file; advanced persists into global_config.json and
	// survives a server restart on the same home.
	dsp, dbody := get(s.URL() + "settings")
	if dsp == nil || dsp.StatusCode != http.StatusOK || !strings.Contains(dbody, `"display_mode": "standard"`) {
		p.reasonf("display_mode default: want 200 standard, got %v %s", respStatusCT(dsp), dbody)
	}
	if ir, _ := post(s.URL()+"settings", map[string]string{"display_mode": "extra"}); ir == nil || ir.StatusCode != http.StatusBadRequest {
		p.reasonf("invalid display_mode: want 400, got %v", respStatusCT(ir))
	}
	if _, mbody := post(s.URL()+"settings", map[string]string{"display_mode": "advanced"}); !strings.Contains(mbody, `"advanced"`) {
		p.reasonf("display mode switch to advanced failed")
	}
	gcData, err := os.ReadFile(filepath.Join(home, ".config", "oc-sandbox", "global_config.json"))
	if err != nil || !strings.Contains(string(gcData), `"display_mode": "advanced"`) {
		p.reasonf("display_mode not persisted in global_config.json: %v", err)
	}
	s2 := webserver.New(webserver.Options{BasePort: 0, Home: home})
	if err := s2.Start(); err != nil {
		p.reasonf("restart: %v", err)
		return p.finish()
	}
	if _, pbody := get(s2.URL() + "settings"); !strings.Contains(pbody, `"display_mode": "advanced"`) {
		p.reasonf("display_mode did not survive the restart: %s", pbody)
	}
	_ = s2.Close()

	// Advanced display mode: the chips carry the stored values
	// (presets, not pinning — matrix, §6).
	_, advBody := get(s.URL() + "workspaces")
	for _, wantAdv := range []string{
		`data-act="console"`, `data-act="opencode"`,
	} {
		if !strings.Contains(advBody, wantAdv) {
			p.reasonf("Advanced cards missing %q", wantAdv)
		}
	}

	// The workspace SSE event rides every op completion — tabs
	// re-render without polling.
	if err := sseExpect(base, s.URL()+"events", "workspace"); err != nil {
		p.reasonf("workspace SSE event: %v", err)
	}

	// Favorite toggle round-trip (#175): the star's POST flips the
	// stored flag, the card moves under the Favorite workspaces
	// heading on the re-render, and a fresh reload shows the same —
	// then the second POST drops it back into Registered workspaces.
	favOn, fbody := post(s.URL()+"workspaces/mural/favorite", nil)
	if favOn == nil || favOn.StatusCode != http.StatusOK || !strings.Contains(fbody, `"ok":true`) {
		p.reasonf("favorite toggle on: want 200 {ok:true}, got %v %s", respStatusCT(favOn), fbody)
	}
	_, fdoc := get(s.URL() + "workspaces")
	iFav := strings.Index(fdoc, "<h2>Favorite workspaces</h2>")
	iMural := strings.Index(fdoc, `data-ws="mural"`)
	iReg := strings.Index(fdoc, "<h2>Registered workspaces</h2>")
	if iFav < 0 || iMural < 0 || !(iFav < iMural && (iReg < 0 || iMural < iReg)) {
		p.reasonf("favorited mural must render under the Favorite workspaces section:\n%s", fdoc)
	}
	mw, merr := (&registry.Registry{Home: home}).ByName("mural")
	if merr != nil || !mw.Favorite {
		p.reasonf("favorite flag must persist in workspaces.json: %v", merr)
	}
	favOff, fbody := post(s.URL()+"workspaces/mural/favorite", nil)
	if favOff == nil || favOff.StatusCode != http.StatusOK || !strings.Contains(fbody, `"ok":true`) {
		p.reasonf("favorite toggle off: want 200 {ok:true}, got %v %s", respStatusCT(favOff), fbody)
	}
	_, fdoc = get(s.URL() + "workspaces")
	if strings.Contains(fdoc, "<h2>Favorite workspaces</h2>") ||
		strings.Contains(fdoc, `data-favorite="true"`) {
		p.reasonf("un-favorited mural must return under Registered workspaces:\n%s", fdoc)
	}
	if iReg = strings.Index(fdoc, "<h2>Registered workspaces</h2>"); iReg < 0 || iReg > strings.Index(fdoc, `data-ws="mural"`) {
		p.reasonf("un-favorited mural must render under the Registered section:\n%s", fdoc)
	}

	return p.finish()
}

// seedWSFixture writes one workspace fixture under the smoke home:
// registry entry + a LEGACY sandbox_config.json (container_edition).
// The start-path flows stay pinned on the legacy world here — a legacy
// workspace starts unchanged via the --edition alias (spec §10); the
// materialized-world StartArgs vector is pinned in the openworkspace
// unit tests.
func seedWSFixture(home, name, edition string, modes []string, startOption string) string {
	root := filepath.Join(home, "workspaces", name)
	if err := os.MkdirAll(filepath.Join(root, ".opencode_config"), 0o755); err != nil {
		return ""
	}
	reg := &registry.Registry{Home: home}
	_ = reg.CreateWorkspacesFile()
	_ = reg.AddWorkspace(registry.AddRequest{Name: name, Path: root})
	quoted := func(ss []string) string {
		out := make([]string, len(ss))
		for i, s := range ss {
			out[i] = `"` + s + `"`
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	cfg := `{
  "container_edition": "` + edition + `",
  "container_modes": ` + quoted(modes) + `,
  "start_option": "` + startOption + `",
  "cbm_auto_index": true,
  "cbm_auto_watch": true,
  "ai_provider": "none",
  "workspace_source": "empty",
  "repo_url": "",
  "search_mode": "searxng",
  "use_stt": true,
  "setup_clone_complete": false,
  "setup_cbm_complete": false,
  "setup_skills_complete": false,
  "setup_complete": false,
  "version": "2.0"
}`
	if err := os.WriteFile(sandboxcfg.Path(root), []byte(cfg), 0o644); err != nil {
		return ""
	}
	return root
}

// seedWSFixtureToolchains mirrors seedWSFixture in the NEW world: the
// config carries the stored `toolchains` key (sandboxcfg readSelection
// resolves it directly — no edition map needed), used for the Pi
// variant's fixture (#218).
func seedWSFixtureToolchains(home, name string, toolchains []string) string {
	root := filepath.Join(home, "workspaces", name)
	if err := os.MkdirAll(filepath.Join(root, ".opencode_config"), 0o755); err != nil {
		return ""
	}
	reg := &registry.Registry{Home: home}
	_ = reg.CreateWorkspacesFile()
	_ = reg.AddWorkspace(registry.AddRequest{Name: name, Path: root})
	quoted := func(ss []string) string {
		out := make([]string, len(ss))
		for i, s := range ss {
			out[i] = `"` + s + `"`
		}
		return "[" + strings.Join(out, ", ") + "]"
	}
	cfg := `{
  "toolchains": ` + quoted(toolchains) + `,
  "container_modes": [],
  "start_option": "web",
  "cbm_auto_index": true,
  "cbm_auto_watch": true,
  "ai_provider": "none",
  "workspace_source": "empty",
  "repo_url": "",
  "search_mode": "searxng",
  "use_stt": true,
  "setup_clone_complete": false,
  "setup_cbm_complete": false,
  "setup_skills_complete": false,
  "setup_complete": false,
  "version": "2.0"
}`
	if err := os.WriteFile(sandboxcfg.Path(root), []byte(cfg), 0o644); err != nil {
		return ""
	}
	return root
}

type spawnErr struct{}

func (*spawnErr) Error() string { return "no terminal emulator available" }

func readBody(resp *http.Response) string {
	if resp == nil {
		return ""
	}
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 2048)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	return string(buf)
}

func bashArgsSnapshot(mu *sync.Mutex, args *[][]string) [][]string {
	mu.Lock()
	defer mu.Unlock()
	return append([][]string(nil), *args...)
}

// waitForBashRoot polls (bounded) until a start.sh call for root lands.
func waitForBashRoot(p *phase, mu *sync.Mutex, args *[][]string, root, what string) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, a := range bashArgsSnapshot(mu, args) {
			if len(a) > 1 && a[1] == root {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.reasonf("%s never reached start.sh", what)
}

func waitForBashCount(p *phase, mu *sync.Mutex, args *[][]string, n int, what string) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(bashArgsSnapshot(mu, args)) >= n {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.reasonf("%s: only %d start.sh calls", what, len(bashArgsSnapshot(mu, args)))
}

// waitRegistry polls (bounded) until the registry entry shows status.
func waitRegistry(p *phase, home, name, status string) {
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		w, err := (&registry.Registry{Home: home}).ByName(name)
		if err == nil && w.ContainerStatus == status && w.LastUsed != "" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	p.reasonf("registry %s never reached %q with last_used", name, status)
}

// postSidecar posts and decodes the JSON sidecar.
func postSidecar(p *phase, target string) map[string]string {
	resp, err := http.PostForm(target, url.Values{})
	if err != nil {
		p.reasonf("POST %s: %v", target, err)
		return map[string]string{}
	}
	defer resp.Body.Close()
	var v map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		p.reasonf("decode %s: %v", target, err)
	}
	return v
}

// argsTailMatch reports whether the bash invocation's argument tail
// matches the StartArgs vector.
func argsTailMatch(args []string, want []string) bool {
	if len(args) < len(want) {
		return false
	}
	got := args[len(args)-len(want):]
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
