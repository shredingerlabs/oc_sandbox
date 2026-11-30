package webserver

// The §12 crash-path watch against a transient outage (the "inactive
// server while its active" bug): a WebUI tab whose SSE path dies for
// longer than the bounded reconnect watch — a laptop asleep over an
// inactive period, a network blip — must NOT land on the server-stopped
// screen while the server is still alive; the stream has to recover
// without a reload, because the user's only symptom otherwise is a tab
// that shows "Server stopped" until a manual refresh. And the same watch
// must still land that screen when the server really is gone (§12).
//
// This is a browser-behavior bug: the string-matching frontend tests
// cannot see it. The seam is a real headless Chromium behind a
// controllable TCP proxy (kills the ESTABLISHED SSE connection, refuses
// reconnects, restores the path) driving the real server — the only
// shape that reproduces what an OS sleep does to the tab. It therefore
// needs node + playwright + chromium and skips when any is missing; when
// it runs it costs ~50s (one 20s outage, one 15s watch expiry in the
// crash phase).

import (
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
)

// sseLoopScript drives one browser page through both phases:
//
//	Phase A (the bug): live page → path suspended + browser offline
//	(the sleep signature) longer than the watch → path restored (the
//	server never went away) → without a reload the screen must recover.
//	RED: the "Server stopped" stub shows while a direct healthz fetch
//	answers 200 — the user's exact symptom.
//
//	Phase B (§12 guard): the server actually dies → the same stub MUST
//	appear. Handshake: the script writes aDone after phase A; the Go
//	test then closes the server and creates p2flag to release phase B.
//
// Exit 3 = harness unavailable (no playwright module / chromium binary)
// — the Go test skips. Exit 1 = red with the reason on stdout.
const sseLoopScript = `import { createRequire } from 'module';
import net from 'net';
import fs from 'fs';
const mk = (p) => { try { return createRequire(p); } catch { return null; } };
let chromium;
for (const r of [mk(import.meta.url), mk('/usr/lib/node_modules/')]) {
  try { const m = r('playwright'); if (m && m.chromium) { chromium = m.chromium; break; } } catch { /* next */ }
}
if (!chromium) process.exit(3);
let exe = '';
try { exe = chromium.executablePath(); } catch { /* below */ }
if (!exe || !fs.existsSync(exe)) process.exit(3);

const realPort = parseInt(process.env.REAL_PORT, 10);
const direct = process.env.SSE_URL;         // http://127.0.0.1:REALPORT/<token>/
const wsName = process.env.WS_NAME || 'alpha';
const aDone = process.env.A_DONE;
const p2flag = process.env.P2;
const outageMs = parseInt(process.env.OUTAGE_MS || '20000', 10);
const STUB = 'Server stopped';
const directOrigin = 'http://127.0.0.1:' + realPort;

function fail(msg) { console.log('loop: RED —', msg); process.exit(1); }
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// The controllable path: the page rides this proxy, so the loop can
// kill the established SSE connection and refuse reconnects — what a
// sleeping laptop does — while the server itself never goes away.
let mode = 'up';
const sockets = new Set();
const proxy = net.createServer((bsock) => {
  if (mode === 'down') { bsock.destroy(); return; }
  const rsock = net.connect(realPort, '127.0.0.1');
  sockets.add(bsock); sockets.add(rsock);
  const bye = () => { sockets.delete(bsock); sockets.delete(rsock); };
  bsock.pipe(rsock); rsock.pipe(bsock);
  bsock.on('error', () => { rsock.destroy(); bye(); });
  rsock.on('error', () => { bsock.destroy(); bye(); });
  bsock.on('close', () => { rsock.destroy(); bye(); });
  rsock.on('close', () => { bsock.destroy(); bye(); });
});
const proxyPort = await new Promise((res) => proxy.listen(0, '127.0.0.1', () => res(proxy.address().port)));
const base = new URL(direct);
base.host = '127.0.0.1:' + proxyPort;

const suspend = async (ms) => {
  mode = 'down';
  for (const s of sockets) s.destroy(); // kill the established SSE
  ctx.setOffline(true); // the sleep signature: browser offline, reconnects fail
  console.log('loop: path suspended for', ms, 'ms — reconnects refused, browser offline');
  await sleep(ms);
  await ctx.setOffline(false);
  mode = 'up';
  console.log('loop: path restored — server was never down');
};

const browser = await chromium.launch();
const ctx = await browser.newContext();
const page = await ctx.newPage();
page.on('pageerror', (e) => console.log('loop: pageerror:', e.message));

await page.goto(base.href, { waitUntil: 'load' });
await page.waitForSelector('[data-ws="' + wsName + '"]', { timeout: 10000 });
console.log('loop: live precondition met — card rendered, SSE up');

await suspend(outageMs);
console.log('loop: waiting for recovery (no reload)');
await sleep(6000);

// The server is demonstrably alive at this moment (direct, path not involved):
const health = await (async () => {
  try { const r = await fetch(directOrigin + '/healthz'); return r.status + ':' + (await r.text()).trim(); }
  catch (e) { return 'probe-failed:' + e.message; }
})();
const screenText = await page.evaluate(() =>
  (document.querySelector('[data-role="screen"]') || {}).innerText || '');
if (screenText.includes(STUB)) {
  fail('screen shows "' + STUB + '" while server answers ' + health + ' — refresh is the only recovery');
}
if (!(await page.locator('[data-ws="' + wsName + '"]').count())) {
  fail('no stub, but the screen never recovered (health ' + health + ')');
}
console.log('loop: phase A GREEN — stream recovered without reload, server answers', health);

// Phase B: the server actually dies -> stub MUST appear (§12).
fs.writeFileSync(aDone, 'go');
console.log('loop: waiting for the server to be killed (flag file', p2flag + ')');
for (let i = 0; i < 600; i++) {
  if (fs.existsSync(p2flag)) break;
  await sleep(100);
  if (i === 599) fail('phase B flag never appeared');
}
console.log('loop: server killed — expecting the server-stopped stub within ~25s');
try {
  await page.waitForFunction(
    (t) => ((document.querySelector('[data-role="screen"]') || {}).innerText || '').includes(t),
    STUB, { timeout: 25000 });
  console.log('loop: phase B GREEN — dead server still lands the server-stopped stub');
} catch {
  fail('server was killed but the server-stopped stub never appeared (§12 crash path broken)');
}

await browser.close();
console.log('loop: GREEN — both phases pass');
process.exit(0);
`

// startServerOn is startServerWith with a chosen base port — the browser
// test's long-lived server must stay out of the launcher's 8090–8189
// scan range (the parallel smoke suite expects those ports free).
func startServerOn(t *testing.T, home string, fake *cmdrun.Fake, base int) *Server {
	t.Helper()
	seedToolchainsManifest(t, home) // the bundle map the legacy expansion derives through (§10)
	s := New(Options{
		BasePort: base, Home: home,
		Deps: &Deps{
			Run:               fake,
			Registry:          &registry.Registry{Home: home},
			StartScript:       LayoutFor(home).StartScript,
			BuildImagesScript: LayoutFor(home).BuildImagesScript,
		},
	})
	if err := s.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestFrontendSSETransientOutageRecovers(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node — browser harness unavailable")
	}
	home := t.TempDir()
	seedWorkspace(t, home, "alpha", "swdev", nil)
	// Own base port, far above the smoke suite's 8090–8189 range: this
	// test holds its server for ~40s while `go test ./...` runs packages
	// in parallel, and the smoke launcher probes 8090 expecting it free.
	s := startServerOn(t, home, &cmdrun.Fake{}, 18090)

	dir := t.TempDir()
	script := filepath.Join(dir, "sse-loop.mjs")
	if err := os.WriteFile(script, []byte(sseLoopScript), 0o644); err != nil {
		t.Fatalf("write loop script: %v", err)
	}
	aDone := filepath.Join(dir, "a-done")
	p2flag := filepath.Join(dir, "phase2")
	u, err := url.Parse(s.URL())
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}

	node := exec.Command("node", script)
	node.Env = append(os.Environ(),
		"SSE_URL="+s.URL(),
		"WS_NAME=alpha",
		"A_DONE="+aDone,
		"P2="+p2flag,
		"REAL_PORT="+u.Port(),
	)
	var out bytes.Buffer
	node.Stdout = &out
	node.Stderr = &out
	if err := node.Start(); err != nil {
		t.Skipf("browser harness unavailable: %v", err)
	}
	// Phase B coordination: the script releases phase A by writing
	// aDone; only then is the server actually closed.
	go func() {
		for i := 0; i < 1200; i++ { // 120s ceiling, the script fails alone before that
			if _, err := os.Stat(aDone); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		_ = s.Close()
		_ = os.WriteFile(p2flag, []byte("go"), 0o644)
	}()
	waitErr := node.Wait()
	// The script's own log carries the verdict either way.
	if log := out.String(); log != "" {
		t.Logf("%s", log)
	}
	if exit, ok := waitErr.(*exec.ExitError); ok && exit.ExitCode() == 3 {
		t.Skip("browser harness unavailable (no playwright module or chromium binary)")
	}
	if waitErr != nil {
		t.Fatalf("transient outage broke the tab: %v", waitErr)
	}
	if !strings.Contains(out.String(), "phase A GREEN") || !strings.Contains(out.String(), "phase B GREEN") {
		t.Fatalf("loop did not report both phases green:\n%s", out.String())
	}
}
