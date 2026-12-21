# OpenCode Sandbox

A toolchain-set development sandbox running OpenCode in rootless Podman containers
(Ubuntu 24.04), managed through its browser WebUI.

**⚠ BETA version — extensive tests are still needed.**

## Features

- **Sandbox** — rootless Podman containers with hardened settings
  (`--cap-drop=ALL`, `no-new-privileges`), one container per workspace, multiple
  sandboxes in parallel
- **Toolchain sets** — fine-grained toolchain recipes (`dist/toolchains/`) composed
  into a per-workspace set image: named bundles (software dev, web, embedded, ROS 2,
  LaTeX, …) plus any custom mix; every workspace's image is assembled
  content-addressed at build time — adding an already-built toolchain costs
  seconds, a never-built one costs one build reused by every workspace thereafter
- **Add-ons** — independent per-workspace toggles: OpenCode `websearch`
  (Exa/Parallel, no API key) and a per-workspace SearXNG pod member (both can
  run side by side), plus the Context7 docs MCP (on by default, opt-out)
- **Hardware in Loop (HIL) mode** — USB oscilloscope (PicoScope) and
  microcontroller device passthrough for HIL tests
- **Dictation** — speak a prompt into the OpenCode TUI or the Pi TUI:
  per-workspace local whisper.cpp server (`oc-stt`), transcript review
  before anything is sent, browser sidecar page for web sessions
- **Workspace & git handling** — workspace wizard with VCS setup (GitHub, GitLab,
  own GitLab), hidden per-workspace token storage, git identity from the tracker
  catalog, in-container cloning
- **Prepared skills** — first-run setup installs an engineering skill set for
  OpenCode automatically
- **All manageable from the WebUI** — `oc-sandbox` serves the browser interface:
  workspaces, images, containers, settings, update, and uninstall; a minimal
  terminal launcher face carries the tokenized URL and the quit flow

For details on direct script usage, see the
[legacy script guide](docs/legacy-script-usage.md).

## Starting Guide

[https://shredingerlabs.github.io/oc_sandbox/](https://shredingerlabs.github.io/oc_sandbox/)
— step-by-step walkthrough of installation, first workspace, and daily WebUI workflow.

## Installation

Prerequisites (Ubuntu 24.04 or similar):

```bash
sudo apt-get update
sudo apt-get install -y git curl podman passt fuse-overlayfs jq slirp4netns
podman info --format '{{.Host.Security.Rootless}}'   # should print "true"
```

Install via one-liner (downloads the latest GitHub release to `~/.oc-sandbox`):

```bash
curl -sL https://raw.githubusercontent.com/shredingerlabs/oc_sandbox/main/scripts/install.sh | bash
```

To pass flags, use `bash -s --` (everything after `--` goes to the script):

```bash
# Custom install path + fixed version
curl -sL https://raw.githubusercontent.com/shredingerlabs/oc_sandbox/main/scripts/install.sh | bash -s -- --install_path ~/my-sandbox --version v1.0.0

# Skip convenience artifacts (no symlink, no desktop shortcut)
curl -sL https://raw.githubusercontent.com/shredingerlabs/oc_sandbox/main/scripts/install.sh | bash -s -- --no_symlinks --no_shortcut

# Overwrite an existing installation without asking
curl -sL https://raw.githubusercontent.com/shredingerlabs/oc_sandbox/main/scripts/install.sh | bash -s -- --force
```

By default the installer creates the symlink `oc-sandbox` (→ the binary in
`~/.local/bin`) and a desktop shortcut; both are opt-out via `--no_symlinks` /
`--no_shortcut`. The script never uses `sudo` automatically. Further options:
`--version <tag>`, `--yes` (non-interactive update), `--verbose`, `--help`.

## Launch and WebUI

Start with:

```bash
oc-sandbox          # or: ~/.oc-sandbox/bin/oc-sandbox
```

`oc-sandbox` is a standalone Go binary, built at release time (ADR-0020), with
the WebUI embedded in it (`go:embed` — no separate web assets). Starting it
performs a **one-time first-start migration** on pre-rename installs
(`projects.json`/`project/` trees → `workspaces.json`/`workspace/`, with
`backups/` created before anything changes — ADR-0030/0032), then starts the
WebUI server on `127.0.0.1` behind a per-launch token, auto-opens the browser
tab, and shows a minimal launcher face in the terminal: the full tokenized URL,
**Open WebUI** (re-opens the tab after a closed window or a failed auto-open),
and **Quit**. A second launch while an instance runs points at the running one
and exits. Quitting asks "Stop running containers before quitting? [y/N]" —
default is to leave them running; the token dies with the process, so a stale
tab shows the "server stopped — relaunch oc-sandbox" screen.

![Quit confirmation: stop running containers before quitting?](docs/screenshots/tui-quit-confirm.png)

### The screens

The sidebar tree groups the screens; the header carries the **Standard /
Advanced** display-mode control (re-renders immediately, persisted in
`global_config.json`) and the dark/bright theme toggle. The footer carries
the update banner when an update is available.

![The Open screen in dark theme](docs/screenshots/workspaces-open-dark.png)

| Screen                                   | Function                                                                                                                                                                                                                                                                                                                |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Workspace → Open**                     | Registered workspaces as cards (favorite workspaces pinned on top, sorted by last use with relative dates) with start buttons **Web / OpenCode / Pi / Console** (Console/OpenCode/Pi Advanced-only; Pi only when the toolchain set carries `pi-agent`), gear, restart, stop, and dictation-sidecar access while running |
| **Workspace → New**                      | Create a workspace — see the Starting Guide                                                                                                                                                                                                                                                                             |
| **Workspace → VCS Tracker / AI-Provider** | Reusable catalogs feeding the wizard and settings screens (token-free, per ADR-0031)                                                                                                                                                                                                                                   |
| **Settings → Workspace Settings**        | Per-workspace settings (toolchains, modes incl. HIL, VCS/AI provider, proxy toggle) with Standard/Advanced matrix rows, import, remove-from-list                                                                                                                                                                        |
| **Settings → Import Workspace**          | Register an existing sandbox workspace root (valid `sandbox_config.json` + `workspace/` worktree) — registry-only, nothing is copied                                                                                                                                                                                    |
| **Settings → Images**                    | Image build (`● cached` / `○ not cached` on base and toolchain rows, `● built` on set, infra, and Legacy rows) and delete (`● in use` / `○ unused`, with sizes); per-row recipe editor (Advanced)                                                                                                                       |
| **Settings → Containers**                | Container start/stop/delete (graceful pod-as-unit stop/delete — companions ride the pod — verified-gone registry flip; a missing set image offers Build now / Build later / Go back)                                                                                                                                    |
| **Settings → Export / Restore Config**   | Named config backup round trip (advanced-only)                                                                                                                                                                                                                                                                          |
| **Settings → Update / Uninstall**        | Update card and the typed-`uninstall` wizard                                                                                                                                                                                                                                                                            |
| **Settings → Proxy**                     | Per-workspace proxy member: start/stop/rebuild and the inline allowlist editor (advanced-only)                                                                                                                                                                                                                          |

The workspace wizard, the settings screens, VCS re-login, and update / uninstall are covered step by step in the [Starting Guide](https://shredingerlabs.github.io/oc_sandbox/).
## Toolchain sets

A workspace's image is composed from its **toolchain set** — the list of
toolchain ids stored per workspace (`toolchains` in `sandbox_config.json`).
Each toolchain is one pinned recipe file in `dist/toolchains/`:

- `base.Dockerfile` — the fixed base recipe (Ubuntu 24.04, Python 3 + pip/venv,
  git/gh/glab, OpenCode + codebase-memory-mcp, node + mcp-searxng, the dev
  user). Its content hash is the family identity: any base edit re-addresses
  every image at the next build.
- `recipes/` — the shipped toolchain recipes (cpp, go, rust, java,
  playwright, ros2, latex, … — see `manifest.json`'s bundles for the curated
  sets). Wholesale-overwritten on updates: that is how version pins bump.
- `custom/` — your own recipes (never overwritten; a commented example
  template is recreated when the dir is empty). One file per toolchain,
  `RUN`/`ENV`/`USER` lines only, everything pinned (no floating `latest`).

### The shipped toolchains

Every workspace image starts from the **base** recipe; the toolchain units add
their tools on top. Bundle memberships follow `manifest.json`; the exact
version pins live in the recipe files (`base.Dockerfile`, `recipes/`) — the
update-flow rewrites bump them, so they are not repeated here.

| Toolchain            | Tools / packages                                                                                                     | Bundles         |
| -------------------- | -------------------------------------------------------------------------------------------------------------------- | --------------- |
| `base` — every image | git, gh, glab, Python 3 + pip/venv, pytest + pytest-cov, Node 22 + npm, mcp-searxng, OpenCode, codebase-memory-mcp   | —               |
| `arm-embedded`       | gcc-arm-none-eabi (bare-metal ARM cross toolchain), gdb-multiarch                                                    | embedded        |
| `arduino`            | arduino-cli + arduino:avr / arduino:esp32 cores, simavr                                                              | embedded        |
| `cpp`                | build-essential (gcc/g++/make), autotools, cmake, ninja-build, pkg-config, clang + clangd + lldb, gdb, gtest, catch2 | swdev           |
| `fonts`              | Liberation + Noto core fonts                                                                                         | writing, latex  |
| `go`                 | golang-go (apt suite pin)                                                                                            | swdev, embedded |
| `java`               | OpenJDK 21, Maven                                                                                                    | swdev           |
| `latex`              | TeX Live collections, latexmk, biber, chktex, latexdiff, dvipng, Pygments, tex-gyre, lmodern                         | latex           |
| `libreoffice`        | the LibreOffice suite                                                                                                | writing         |
| `mcp-tools`          | mcp Python SDK; @modelcontextprotocol/sdk + server + inspector (npm)                                                 | web             |
| `micropython`        | mpremote, esptool (Espressif flashing)                                                                               | embedded        |
| `node-dev`           | TypeScript, jest, pnpm, corepack, better-sqlite3 (npm globals)                                                       | web             |
| `ocr`                | tesseract (eng/deu + osd), pytesseract, pdf2image, poppler-utils, Pillow                                             | writing         |
| `octave`             | GNU Octave                                                                                                           | matlab          |
| `office-docs`        | zip; python-pptx, pypdf, pdfplumber, reportlab, markitdown (pip); docx, pptxgenjs, react, sharp (npm)                | writing         |
| `pandoc`             | pandoc                                                                                                               | writing, latex  |
| `pdf-tools`          | ghostscript, poppler-utils, qpdf                                                                                     | writing, latex  |
| `pi-agent`           | Pi coding agent (@earendil-works/pi-coding-agent, npm)                                                               | —               |
| `picoscope`          | PicoTech libs (libps2000/2000a, libpicoipp), picoscope + picosdk (pip)                                               | embedded        |
| `platformio`         | PlatformIO CLI                                                                                                       | embedded        |
| `playwright`         | playwright (npm) + system deps, Chromium + Firefox browsers                                                          | web             |
| `python-science`     | numpy, scipy, matplotlib, pandas, openpyxl, Pillow                                                                   | matlab, latex   |
| `pyvisa`             | pyvisa, pyvisa-py, pyusb (VISA instrument I/O)                                                                       | embedded        |
| `ros2`               | ROS 2 Jazzy ros-base, rviz2, CycloneDDS, rosdep, colcon, vcstool                                                     | ros2            |
| `rust`               | rustup + pinned stable toolchain (rustc, cargo)                                                                      | swdev           |
| `usb`                | usbutils, libusb-1.0-0                                                                                               | embedded        |

The HIL hardware units are `arm-embedded`, `arduino`, `platformio`,
`micropython`, `picoscope`, `pyvisa`, and `usb`; `pi-agent` (the Pi coding
agent) joins no bundle — see [Pi Agent](#pi-agent-pi-agent).

The Images screen lists the base image, one row per toolchain component, the
label-enumerated set images, the shared infra images (`oc-searxng`, `oc-stt`)
and a **Legacy** group for old pre-toolchain-sets images (delete-only, never
auto-deleted). Build all rides `build-images.sh --all`; per-row builds ride
`--base` / `--tc <id>`.

![Built set images with sizes and in-use/unused markers](docs/screenshots/settings-images-built-sets.png)

The per-row **Edit recipe** editor (Advanced display) opens on the tool table:
the recipe's pinned tools, each with its name, an editable version field and a
**Search latest** button (an advisory lookup against the tool's registry —
never applied automatically; offline shows "lookup failed" per tool). **Apply**
splices the new version into the exact pin and runs the same lint as a manual
save (recipe edits re-address the image hash as always). apt tools show as one
suite-pinned line — their pin is the suite, not a version. The raw file editor
(the recipe textarea with **Save** / **Reset from shipped**) hides behind an
**Edit raw file** button beneath the table.

![Recipe editor: per-tool pins with editable versions and Search latest](docs/screenshots/settings-images-recipe-pins.png)

**Custom toolchains:** add a recipe file to `toolchains/custom/` on your
install (grammar and pin rules in `docs/porting-dockerfile-custom.md`); it
appears automatically in the WebUI's toolchain multi-select and Images screen.
The file is never overwritten on updates.

### Build-time egress

Toolchain and image builds fetch directly from their sources — **build-time
only**: running workspaces never build, and the per-workspace squid proxy
never sees a build (builds ride `--network host` over the host's own proxy
environment, so no allowlist entries are ever needed for them). The complete
list of build-time source hosts, for restricted-host administrators:

| Host                                                                       | Feeds                                          |
| -------------------------------------------------------------------------- | ---------------------------------------------- |
| `archive.ubuntu.com`, `security.ubuntu.com`                                | apt packages (every recipe)                    |
| `docker.io`                                                                | the base image's `FROM ubuntu:24.04` pull      |
| `pypi.org`, `files.pythonhosted.org`                                       | pip packages                                   |
| `registry.npmjs.org`                                                       | npm packages                                   |
| `deb.nodesource.com`                                                       | the base's node runtime                        |
| `sh.rustup.rs`, `static.rust-lang.org`                                     | rustup installs                                |
| `github.com`, `objects.githubusercontent.com`, `raw.githubusercontent.com` | GitHub release assets and raw scripts          |
| `gitlab.com`                                                               | GitLab release assets (glab)                   |
| `opencode.ai`                                                              | OpenCode release channel (older pins)          |
| `cdn.playwright.dev`                                                       | the playwright browser CDN (browser downloads) |
| `packages.ros.org`                                                         | the ROS 2 apt repository key                   |
| `labs.picotech.com`                                                        | the PicoScope apt repository                   |
| `downloads.arduino.cc`                                                     | arduino-cli release assets                     |

Infra-only (the shared infrastructure images build outside
`build-images.sh`'s §7 contract — same build-time-only rule):
`dl-cdn.alpinelinux.org`, `huggingface.co`.

## Pi Agent (`pi-agent`)

The shipped toolchain `pi-agent` adds Pi — the coding-agent CLI
(`@earendil-works/pi-coding-agent`, npm-pinned, installed with
`--ignore-scripts`) — as a second agent next to OpenCode. It appears only in the Advanced-display toolchain multi-select of the New Workspace wizard and Workspace Settings (and via `start.sh --toolchains pi-agent`); The recipe
bakes `PI_OFFLINE=1` into the image — Pi makes no pi.dev calls at startup,
so startup stays deterministic behind the proxy, and updates arrive only
through the pinned recipe (the update-flow rewrites). 
A workspace whose stored toolchain set contains `pi-agent` gets:

- the card's **Pi** start button —
  it opens the Pi TUI in a host terminal window, with the copyable
  `podman exec` fallback on headless machines;
- the **config mirror**: the workspace root's `.pi_data` directory is
  Pi's persistent agent dir, mounted at `/home/dev/.pi/agent` in the
  container only while `pi-agent` is in the stored set, so Pi's config,
  sessions and trust state survive every container re-creation. At every
  start a seeder keeps it in sync with what OpenCode already has:
  - **providers** — one entry per workspace provider in `models.json`,
    same ids and endpoints, the OpenAI-compatible `openai-completions`
    api, and the apiKey written as a `!cat` reference to the
    already-mounted OpenCode credential file that Pi executes at request
    time — no second secret copy, and token rotations apply without any
    re-seed;
  - **models** — the model list is fetched from the provider endpoint at
    creation, at every provider add/edit/remove, and at every container
    start (embedding/rerank models excluded); an unreachable endpoint
    keeps the last good list and never blocks the start;
  - **MCP servers** — the same set OpenCode gets: `codebase-memory-mcp`
    always; Context7 and the SearXNG MCP exactly when the OpenCode side
    carries them (the Context7/SearXNG toggles, ADR 0049);
  - **skills and AGENTS.md** — shared through symlinks into the mounted
    OpenCode config dir: one source of truth, and a skill added later
    (e.g. by the first-run setup) is visible to Pi on the next start
    without re-seeding;
  - **ownership** — entries the seeder manages are tracked in
    `.pi_data/.managed-providers` / `.managed-mcp-servers` and follow the
    OpenCode side, while anything you add to Pi's config by hand survives
    every re-seed untouched.

First-run setup stays OpenCode exactly as today: Pi is additive, the
skills stage always launches OpenCode, and Pi never needs the project
trust prompt (nothing Pi-relevant lives in the working directory). Pi has
no permission system — inside the sandbox it can read the mounted VCS
credentials that OpenCode's secret-deny rules guard. That is accepted:
`pi-agent` is an Advanced-only feature with the same exposure as a console
session (ADR-0048). Removing `pi-agent` from the set removes the Pi button
and the `.pi_data` mount on the next start; the mirror directory itself
stays on the host until you delete it.

## HIL Mode

For HIL tests with USB oscilloscope and microcontrollers, install the udev
rules from `udev/99-hil.rules` (PicoScope 2000 → `/dev/scope0`; serial MCU
devices → stable symlinks in `/dev/hil/`).

Find your device's IDs, edit the rules, and install:

```bash
lsusb
$EDITOR udev/99-hil.rules    # adjust vendor/product IDs
sudo cp udev/99-hil.rules /etc/udev/rules.d/
sudo udevadm control --reload-rules
sudo udevadm trigger
ls -l /dev/scope0 /dev/hil/  # verify
```

`start.sh --hil_mode` (or the HIL switch in Workspace Settings) mounts
`/dev/hil` live into the container. The udev rules mirror the scope's device
node alone into `/dev/hil/usb/<bus>/<devnum>`; start.sh bind-mounts that
one-device directory onto the container's `/dev/bus/usb/<bus>` (libusb needs
the standard path), so the container sees only the scope — not everything else
on that USB bus. After re-enumeration the rules swap the node in place: the
directory (and with it the live mount) survives without a container restart
(ADR 0047). Serial devices may appear as `nobody:nogroup` — see
[troubleshooting](#troubleshooting).

### Windows (WSL2)

Under WSL2 the distro has no USB hardware of its own — devices reach it only
through [usbipd-win](https://github.com/dorssel/usbipd-win). Everything
downstream (udev rules, the bus-dir mount, container access) works exactly as
on native Linux, with one ordering caveat: install the udev rules **before**
the first attach; if the device was already attached, run `sudo udevadm trigger`
on the host to re-process it (`start.sh --hil_mode` prints this hint when it
applies).

One-time per device — elevated PowerShell (bind is persistent):

```powershell
usbipd list                     # find the busid
usbipd bind --busid <busid>     # scope + each board, separately (hubs cannot be attached)
```

Per session — normal (non-admin) PowerShell:

```powershell
usbipd attach --wsl --busid <busid> --auto-attach   # keep this window open
```

| Event                          | bind     | attach                    |
| ------------------------------ | -------- | ------------------------- |
| Windows reboot                 | persists | redo                      |
| `wsl --shutdown` / WSL restart | persists | redo                      |
| device replug                  | persists | `--auto-attach` covers it |

Requires WSL2 (WSL1 has no USB stack at all) and `wsl --update`: USBIP needs a
kernel ≥ 5.10.60.1, the serial drivers exist from 5.10.102.1, and WSL ≥ 2.3.11
ships the kernel modules — the current 6.6 kernel has everything.

## Dictation

Dictation lets you speak a prompt instead of typing it. Every dictation-enabled
workspace runs its own local speech-to-text server — the `oc-stt` pod member,
a whisper.cpp server with the small multilingual ggml model baked into the
image (no runtime downloads, no cloud services). Audio is persisted nowhere
beyond the transcription request, and transcription happens entirely on your
own machine. See ADR-0036.

### The dictation toggle

Dictation is governed by a per-workspace toggle (`use_stt` in
`sandbox_config.json`), like the proxy toggle:

- **OFF for new workspaces** (ADR-0036 amendment) — the wizard shows the
  switch in both display modes; a running member costs ~≤1.5 GB RAM, so
  dictation is an explicit opt-in. The create confirm lists every mode
  preset, dictation included.
- **OFF for pre-feature workspaces** — enable it once in workspace
  settings; this keeps their next start from silently growing RAM usage.
- **Applies on next container start**, never live.
- **Offline runs exclude the member**: `--offline` starts no `oc-stt` member
  and publishes nothing (a silent skip, not an error).

A running `oc-stt` member uses ~≤1.5 GB RAM (the baked model); it starts and
stops with the workspace pod like every other pod member.

### In the OpenCode TUI (`ctrl+alt+s`)

Press `ctrl+alt+s` once to start recording, again to stop (recordings stop and
transcribe automatically after ~5 minutes per segment). Every stop appends the
segment's transcript to the review dialog — the dialog stays open while you
think, and the next `ctrl+alt+s` records the following segment onto it
(segmented dictation):

- **The dialog text is the append base** — your manual edits survive every
  append; the cursor lands at the end.
- **`ctrl+enter` submits** the edited text to your session. While a segment is
  still recording, submit is refused with a toast — stop the segment first.
- **`esc` discards everything** — the dialog text and any live recording;
  nothing is ever submitted without that explicit confirm.
- **Empty text closes the dialog silently.**
- **A failed send keeps the dialog open** with your edited text and an error
  toast; submit again to retry (never auto-retried). A failed segment
  transcription keeps the dialog text and loses only that segment.
- From the **home route**, dictation creates a session first (exactly like
  typing a prompt there); on any other route the transcript is discarded with
  a warning toast.

![Dictation transcript review overlay](docs/screenshots/opencode-dictation-review.png)

The command is also reachable as **`/dictate`** from the palette/slash UI.

**Keybind note:** `ctrl+alt+s` is verified free against the shipped
opencode keybind defaults and decodes on terminals that do not report
modifiers (SSH/tmux/legacy encoding) — `ctrl+shift+<letter>` chords collapse
to a single swallowed control byte there. No stock keybind is touched and
the workspace's `cli.json` is left alone. You can rebind the command there
(`"keybinds": {"dictation.toggle": "..."}`); the `/dictate` palette entry
stays.

**Clipboard paste is the failure fallback only:** if the dialog route cannot
deliver (plugin-API drift after an update, or a terminal send failure), the
transcript is copied to your clipboard (OSC52) with a paste toast instead.
Nothing is auto-sent in either route.

### In the Pi TUI (`ctrl+alt+s`)

Workspaces whose toolchain set carries `pi-agent` get the same dictation in
the **Pi** start-button TUI: `ctrl+alt+s` starts/stops recording, every stop
transcribes and appends to the review dialog (segmented dictation, manual
edits survive every append), `esc` discards everything, and nothing is ever
sent without the explicit submit. Also reachable as **`/dictate`**. Submit
follows Pi's own editor convention — **Enter submits**, `ctrl+enter`
inserts a newline. Submitting while Pi is still working on a turn is
refused with a toast; submit again when the turn has ended. The same
failure fallback applies (clipboard OSC52 + paste toast). The recording
state shows in the footer; the same degraded-input toasts as the OpenCode
TUI apply.

### Web sessions (dictation sidecar)

For OpenCode web sessions, the `oc-stt` member serves a small local page
(the dictation sidecar) on its published loopback port — default
`http://127.0.0.1:8091` (the scan starts above the WebUI's own 8090; the
start log names the actual port if it moved, and `podman port
opencode-sandbox-pod-<id>` shows it). Open it with the microphone icon on
the workspace card (Workspace → Open — visible while the workspace runs
dictation-enabled; the click resolves the live port and opens a new tab),
or navigate to the port directly. Record with the
browser microphone — press Record again to stop a segment; its transcript is
appended to the textarea, so you can wait and record further segments before
copying the whole transcript into the web composer. Chrome and
Firefox record webm/opus, Safari falls back to mp4/AAC; recordings stay
in-memory. The sidecar is reachable only from your own machine (loopback
publish).

Workspace cards on that screen also carry a star icon: clicking it favorites
the workspace, moving its card into the **Favorite workspaces** section at the
top of Workspace → Open (clicking again moves it back into Registered
workspaces). Favorites keep their section regardless of the last-used order,
persist in the registry across reloads and oc-sandbox restarts, and change
nothing else — the flag is purely organizational.

### Degradation matrix

| Situation                        | Behavior                                                                                                                                           |
| -------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- |
| No microphone / headless machine | The `oc-stt` member still runs (the sidecar path works); recording in the OpenCode TUI toasts "no audio input".                                    |
| WSL2 (WSLg)                      | The WSLg PulseAudio server is auto-detected (`/mnt/wslg/PulseServer`) — no manual setup.                                                           |
| Audio session died since boot    | The first transcription attempt doubles as a health check and toasts "no audio input" instead of yielding an empty transcript.                     |
| `--offline` run                  | The STT member is excluded entirely (silent skip).                                                                                                 |
| STT member down / unreachable    | A clear "STT member unreachable" toast; transcription is skipped.                                                                                  |
| SELinux distro                   | The PulseAudio socket mount is deliberately plain — on SELinux hosts append `label=disable` to the socket bind mount (Ubuntu/AppArmor unaffected). |

### Operations notes

- The `oc-stt` image joins **Images** (build and delete) like
  `oc-searxng`; it is rebuilt/updated on every dictation-enabled start
  (layer cache makes an unchanged rebuild cheap) so updated entrypoint and
  sidecar assets are never stale.
- OpenCode and every other toolchain install is **pinned** in the recipes;
  new versions arrive via the update flow's recipe rewrites — rebuild after
  an update to pick them up, and **re-verify dictation after image
  rebuilds** (ADR-0036).
- **Language pinning**: edit the workspace's `.opencode_config/stt.json`
  (`{"language": "auto"}` by default; e.g. `"de"`), then restart the
  container — the value applies on next start only.
- The `stt.json` file, the OpenCode dictation plugin, and the Pi dictation
  extension (Pi workspaces only) are re-seeded on every start (update-safe;
  a pinned language is never overwritten).

## Legacy

The WebUI covers everything. If you prefer calling the scripts directly
(`build-images.sh`, `init-workspace.sh`, `start.sh`, `uninstall.sh`), see
**[docs/legacy-script-usage.md](docs/legacy-script-usage.md)** — the complete
flag reference, workspace-root structure, and credential setup for direct usage.

## Troubleshooting

### Container won't start (`crun`/`runc` gid_map error)

```
Error: crun: writing file `/proc/<pid>/gid_map`: Operation not permitted: OCI permission denied
```

`--userns=keep-id` needs `/etc/subuid`/`/etc/subgid` entries covering your own
UID/GID. Ubuntu 24.04 only creates the 100000+ range; add the self-entry
manually, then log out and back in:

```bash
echo "$(id -un):$(id -u):1" | sudo tee -a /etc/subuid
echo "$(id -un):$(id -g):1" | sudo tee -a /etc/subgid
```

### Start fails with `pasta failed ... External interface not usable`

```
Error: starting some containers: internal libpod error
time="..." level=error msg="\"pasta failed with exit code 1:\nExternal interface not usable\n\""
```

Pasta needs a host interface it can copy an address and gateway from. A VPN
or other tunnel (WireGuard, OpenVPN, Tailscale) that owns the default route
without a MAC, an offline laptop, or a host with only an IPv6 route can make
every start fail this way. The start now retries dual-stack pasta and then
`slirp4netns` automatically (`slirp4netns` must be installed; Podman 6 removed
it). If both fail: reconnect the host network, install `slirp4netns` (Podman
< 6), or use the workspace's offline mode. A plain
`podman run --rm alpine true` failing with the same message confirms the host,
not the sandbox, is the problem.

### HIL: USB device has no permissions in container (nobody:nogroup)

The device appears as `nobody:nogroup` (UID/GID 65534); `picoscope`/`pyusb`
fail with `PermissionError` or `LIBUSB_ERROR_ACCESS`. System groups like
`dialout` (GID 20) are not mapped into the rootless user namespace. Options:

```bash
# a) one session (reset on next plug): chmod the node the container opens —
#    the scope's mirror node or a serial node under /dev/hil. NOT
#    /dev/bus/usb/XXX/YYY: that only affects the host-side node, not the
#    mirror node the container actually opens.
sudo chmod a+rw /dev/hil/usb/XXX/YYY
sudo chmod a+rw /dev/hil/ttyACM0
# b) persistent: add dialout-GID to /etc/subgid, re-login
echo "$(id -un):20:1" | sudo tee -a /etc/subgid
```

## Security principles

- Rootless Podman (no Docker daemon as root)
- `--cap-drop=ALL` + `no-new-privileges`
- Workspace-root structure strictly separates code (`workspace/`) from secrets
  (`.ssh_local/`, `.opencode_data/`, `.git_local/`)
- OpenCode deny rules keep the agent's tools off those secrets: read denies on
  the in-container credential mounts (`.git_local/`, `.ssh/`, provider keys,
  OpenCode auth, `service.json`) and shell denies on token-printing commands
  (`gh auth token`, `git credential fill`); an accident guard seeded to
  existing workspaces by the config migration, not an exfiltration boundary
- Pi Agent has no permission system — inside the sandbox it can read the
  mounted VCS credentials and provider tokens those deny rules guard from
  OpenCode. Accepted, not fixed: `pi-agent` is Advanced-only and carries
  console-session-equivalent exposure (see ADR-0048)
- Per-workspace git keys, git identity, and OpenCode login without script edits
- SSH-key and git-credential permissions are checked at start
- Optional network egress via proxy allowlist (the WebUI's Settings → Proxy,
  advanced-only, manages the per-workspace proxy member — start/stop/rebuild —
  and an inline allowlist editor; each workspace seeds its own
  `.opencode_config/allowlist.txt` from the shared `proxy/allowlist.txt`, squid
  syntax is validated on save, and the `oc-proxy` image is rebuilt on every
  proxied start); `--offline` for no-network runs
- The WebUI binds `127.0.0.1` behind a per-launch tokenized URL only — nothing
  re-enterable is persisted, and the token dies with the process
- HIL mode passes through single devices only (the scope via a udev-maintained `/dev/hil/usb` mirror mounted at the standard bus path, serial MCUs via `/dev/hil`; never `/dev/bus/usb` as a whole)
- Dictation audio never leaves the machine: the per-workspace `oc-stt` member transcribes locally, audio is persisted nowhere beyond the transcription request, and the STT port is published on loopback only
- Config backups contain no VCS or AI credentials; restores validate JSON and replace one file atomically

## Releases

GitHub releases are created automatically from the `dist/` folder with
`scripts/create-release.sh`, e.g. `./scripts/create-release.sh --version
v1.0.0`. See `scripts/RELEASE_README.md` for details.

## Credits

Thanks to these open-source projects and tools:

- **Matt Pocock: Skills For Real Engineers** (https://github.com/mattpocock/skills) — engineering skills for OpenCode with proven workflows for code review, TDD, architecture design, and more.
- **codebase-memory-mcp** (https://github.com/DeusData/codebase-memory-mcp) — knowledge-graph indexing and auto-configured code intelligence for OpenCode with web UI and cross-repo links.
- **opencode-models-discovery** (https://github.com/yuhp/opencode-models-discovery) — model discovery for OpenCode: finds available models and providers dynamically instead of maintaining them by hand.
- **SearXNG** (https://github.com/searxng/searxng) — privacy-respecting metasearch engine, run as a per-workspace pod member (`oc-searxng`) for keyless web search.
- **mcp-searxng** (https://github.com/ihor-sokoliuk/mcp-searxng) — MCP server for SearXNG, pre-installed in the sandbox images.
- **Bubble Tea** (https://github.com/charmbracelet/bubbletea) — Go framework for terminal UIs, together with **Bubbles** (https://github.com/charmbracelet/bubbles) and **Lip Gloss** (https://github.com/charmbracelet/lipgloss) the foundation of the minimal launcher face.

## Disclaimer

**BETA version — extensive tests are still needed.**

This project is not built by the OpenCode team and is not affiliated with OpenCode in any way.
