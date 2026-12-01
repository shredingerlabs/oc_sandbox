# Platform Portability Research — Linux, WSL, macOS

**Date**: 2026-12-01
**Status**: Complete (investigation only — no code changed)
**Scope**: what must be added/changed for `oc-sandbox` to run on Linux, WSL2, and macOS

## Executive Summary

Linux (Ubuntu 24.04, x86_64, rootless podman) is the working baseline. WSL2 is
about 90 % done: the runtime is native podman inside the distro, and browser,
terminal, shortcut, and PulseAudio/WSLg paths already exist. macOS has real
scaffolding — an installer `Darwin` branch, `.app` shortcut, `open` opener,
`osascript` terminal spawn, and a darwin release binary — but **is not runnable
end-to-end today**. The blockers are the podman-machine lifecycle, UID mapping,
workspace mount validation, a bash 3.2 / BSD-tools shell layer, VM-local
`podman image mount` paths, and amd64-only toolchain downloads baked into the
images.

---

## Support Matrix

| Layer | Linux | WSL2 | macOS |
|---|---|---|---|
| Container runtime | native rootless podman | native inside distro | `podman machine` VM, remote client |
| Go binary | built | same linux binary | builds + vets clean today |
| Installer | apt-only, x86_64 tested | apt path works | Darwin branch exists, execution gaps |
| `dist/scripts/*` | works (GNU + bash 5) | works | broken at several points |
| Networking | pasta → slirp fallback | same | pasta runs *inside* VM, should work |
| Mounts | `:Z`, any path | `:Z` no-op | must be under `$HOME`; wrong uid map |
| Port publish | direct | direct | gvproxy → `127.0.0.1` works |
| Terminal | probe list | `wt.exe` | Terminal.app only; PATH risk |
| Browser | `xdg-open` | `wslview` / `cmd.exe` | `open` |
| Dictation (TUI) | PulseAudio | WSLg | impossible (socket can't cross VM) |
| HIL | `/dev/hil` + udev | usbipd-win attach | QEMU provider only, udev in VM |
| Image inspection | host path | host path | `image mount` returns VM-local path |
| arm64 | unbuilt assets | n/a | blocks Apple Silicon |

---

## macOS — Hard Blockers

### 1. No podman-machine lifecycle

Nothing in the repo references `podman machine`. On macOS the CLI talks to a VM,
so every operation fails when the machine is absent or stopped.

**Change**: add a runtime preflight in `cmd/oc-sandbox/main.go` (and
`dist/scripts/start.sh` for the legacy path). `podman machine inspect` → absent →
offer `init` as a first-run setup stage (`internal/setupflow/stages.go`);
stopped → `podman machine start` or print the command. No silent auto-start.

### 2. Wrong UID mapping

`--userns=keep-id` (`dist/scripts/start.sh:776`, `:882`) maps the macOS uid
(e.g. 501) to itself. The image user is `dev`, uid 1000
(`dist/toolchains/base.Dockerfile:81,86`), so bind-mounted workspace files land
owned by a subuid and are unwritable from the container.

**Change**: per-OS args — `--userns=keep-id:uid=1000,gid=1000` on darwin. Applies
to pod create and the offline branch too.

### 3. Silent empty mounts

Podman machine shares `$HOME` (plus temp dirs) by default. A workspace under
`/Volumes/...` mounts as an empty VM directory: the pod starts "fine" and the
user sees no files.

**Change**: validate `WORKSPACE_ROOT` against `podman machine inspect` mounts and
refuse with the `-v` remedy. Never silently accept.

### 4. bash 3.2 and BSD tools

`/bin/bash` on macOS is 3.2. Failing constructs:

| Construct | Location |
|---|---|
| `declare -A` | `start.sh:184` |
| `mapfile` | `start.sh:197`, `build-images.sh:445,450,887`, `dump.sh:149,163` |
| `${var^^}` | `toolchains.sh` |

GNU-only commands:

| GNU use | File | BSD replacement |
|---|---|---|
| `sha256sum` | `lib-identity.sh` ×3 | `shasum -a 256` |
| `stat -c '%a'` | `start.sh` ×4, `configure-workspace.sh` | `stat -f '%Lp'` |
| `grep -oP` | `install.sh` ×2, `uninstall.sh` | `sed -E` / `awk` |
| `realpath` / `readlink -f` | `start.sh:282,671` | `pwd -P` helper |
| `df -B1 --output=avail` | `build-images.sh:154`, `buildpreflight.go` | `df -Pk` × 1024 |

**Change**: new `dist/scripts/lib-platform.sh`, sourced by every script and
itself parseable by bash 3.2, providing:

```
platform_os            linux | wsl | darwin
ensure_bash4           re-exec brew bash or die
file_mode PATH          stat -c / stat -f
real_path PATH          realpath / pwd -P
sha256_hex PATH         sha256sum / shasum -a 256
avail_bytes PATH        df -B1 / df -Pk
relabel_suffix          ":Z" | ""
userns_args             keep-id | keep-id:uid=1000,gid=1000
machine_shared PATH     podman machine inspect mounts
require_runtime         machine exists+started (darwin) / rootless (linux)
```

Also fix `internal/discovery/discovery.go`, which runs `bash start.sh --help`,
to resolve the same bash.

Note: `start.sh:344–370` uses `stat -c` for credential permission checks. On BSD
`perms` is empty, producing false "has mode ; SSH expects 600" warnings and
unconditional `chmod 600` on the gh/glab configs.

### 5. `podman image mount` is VM-local

Used host-side by `build-images.sh:394,675–694` and `tests/verify-set-image.sh`
for dpkg/pip diffing and the post-assembly sanity gate. With a remote client the
returned path does not exist on the Mac.

**Change**: exec-based reader (`podman run --rm --network none --entrypoint cat …`)
on darwin, or route through `podman machine ssh`. Keep the image-mount fast path
on Linux.

### 6. amd64 assets baked into images

`base.Dockerfile:38–49` hardcodes `glab_…_linux_amd64`, `opencode-linux-x64`,
`codebase-memory-mcp-ui-linux-amd64`; `recipes/arduino.Dockerfile:8` hardcodes
`Linux_64bit`.

arm64 variants of all four exist (HTTP 200 verified):

- `opencode-linux-arm64.tar.gz`
- `glab_1.133.0_linux_arm64.tar.gz`
- `codebase-memory-mcp-ui-linux-arm64.tar.gz`
- `arduino-cli_1.6.0_Linux_ARM64.tar.gz`

`recipes/picoscope.Dockerfile` is the exception: the PicoTech repo has **no
arm64** index (`binary-arm64/Packages.gz` → 404). The `embedded` bundle therefore
cannot build natively on Apple Silicon.

**Change**: `ARG TARGETARCH` in the base recipe. In toolchain recipes this
collides with the lint rule that **refuses `ARG`** (`toolchains.sh:137` — build
args bake out-of-band state invisible to the content hash). Needs a narrow,
explicit arch-token exception in the grammar, or an arch-agnostic install. Gate
picoscope to amd64, or accept qemu emulation.

### 7. Disk-space math reads the wrong disk

`internal/webserver/buildpreflight.go` (`df -B1 --output=avail`) breaks on BSD.
`internal/webserver/images.go` (`df -h -P`) parses fine but reports the **Mac's**
disk, not the VM disk that actually fills up.

**Change**: portable parser, and read the machine's disk (`podman machine ssh df`
or `podman system df`).

### 8. PATH

The installer symlinks into `~/.local/bin`, which is not on the default macOS
PATH. `osascript`-spawned Terminal windows get a login shell that may not see a
brew-installed `podman`. `install.sh` has no bash-version or podman check.

**Change**: resolve absolute `podman` / `oc-sandbox` paths into spawned commands;
add preflight checks with actionable errors.

---

## macOS — Degraded, Document or Gate

- **Dictation TUI** — `parecord` needs a PulseAudio socket
  (`start.sh:730–753`); Unix sockets do not cross virtiofs. The browser-mic → STT
  sidecar path over HTTP still works. Gate the TUI recording path off on darwin.
- **HIL** — USB passthrough requires
  `podman machine init --provider qemu --usb …`; libkrun/applehv (the current
  default) cannot. Udev rules would have to live inside the VM. Mark
  Linux/WSL-only; optional and experimental on macOS.
- **`--group-add keep-groups`** (`start.sh:944`) — no `/etc/subgid` groups for the
  macOS user inside the VM. Only used for HIL/dialout; drop on darwin.
- **`:Z`** — no SELinux in the VM; relabel is pointless churn on virtiofs. Make
  conditional.
- **inotify over virtiofs** — host-side edits may not reach CBM/OpenCode watchers.
  Document "edit inside the sandbox".
- **Terminal** — `internal/webserver/terminal.go` `spawnDarwin` is Terminal.app
  only (no iTerm/warp) and has no `cmd.Wait` reaper (zombie leak).
- **Build proxy** — `podman build --network host` means the VM's loopback, and
  `--http-proxy` defaults to server-side env, not the Mac's. Pass proxy vars
  explicitly.

---

## WSL2 — Remaining Gaps

1. **Refuse WSL1.** The `/proc/version` microsoft probe exists in
   `internal/wsl/wsl.go`; add a version / `osrelease` check.
2. **Windows-drive workspaces.** `/mnt/c` (DrvFs): `chmod` is a no-op, everything
   reads 777, and inotify does not fire for Windows-side edits. Refuse or
   hard-warn; require the ext4 VHD (`~`).
3. **HIL.** `usbipd-win attach` followed by the existing udev rules works. Needs
   docs plus a preflight hint; cannot be automated (requires Windows admin).
4. **Audio without WSLg** (Windows 10). `/mnt/wslg/PulseServer` is absent; warn
   instead of failing later at dictation time.
5. **Podman version.** Ubuntu 22.04 apt ships podman 3.4 (no pasta, no 4.x pod
   semantics). `build-images.sh:161` requires ≥ 4.0; enforce at install.
6. **PATH.** `~/.local/bin` is not on PATH in many distros.

---

## Linux — Baseline and Hardening

- Installer is `apt-get` only. Detect the distro, or state Debian/Ubuntu-only in
  the README (which currently says "Ubuntu 24.04 or similar").
- Verify `/etc/subuid` and `/etc/subgid` have 65536 ids; single-id mapping breaks
  builds. Currently prose only (README:449).
- `--group-add keep-groups` requires the `dialout` group to exist.
- x86_64 only in practice. arm64 Linux shares the macOS arm64 asset work.

---

## Shared Work Items

### Go side

One `internal/hostenv` package (or an extension of the existing web preflight)
exposing `GOOS`, the resolved bash path, and podman-machine state, consumed by
`discovery`, `setupflow`, `terminal`, and `buildpreflight`.

### File-level change list

| File | Change |
|---|---|
| `dist/scripts/lib-platform.sh` | **new** — shims above |
| `dist/scripts/start.sh` | bash guard; userns per-OS; relabel per-OS; `realpath`/`stat`; device-arg gating; workspace shared-path check; runtime preflight |
| `dist/scripts/build-images.sh` | `mapfile` (via shim), `df`, image-mount reader, `TARGETARCH` |
| `dist/scripts/dump.sh` | `mapfile`, image-mount reader |
| `dist/scripts/lib-identity.sh` | `sha256sum` → shim |
| `dist/scripts/configure-workspace.sh` | `stat -c` → shim |
| `dist/scripts/toolchains.sh` | bash-4isms; lint: arch-token exception |
| `dist/scripts/uninstall.sh` | `grep -oP` |
| `scripts/install.sh` | `grep -oP` ×2, bash check, podman/machine check, PATH, per-OS next steps |
| `dist/toolchains/base.Dockerfile` | `ARG TARGETARCH` for three downloads |
| `dist/toolchains/recipes/arduino.Dockerfile` | arch-aware asset |
| `dist/toolchains/recipes/picoscope.Dockerfile` | amd64-only gate |
| `internal/webserver/buildpreflight.go` | portable `df`; machine disk; image inspect |
| `internal/webserver/images.go` | footer reads VM disk on darwin |
| `internal/webserver/terminal.go` | absolute podman path, reaper, optional iTerm |
| `internal/discovery/discovery.go` | resolved bash |
| `internal/setupflow/stages.go` | machine init/start stage |
| `cmd/oc-sandbox/main.go` | runtime preflight |
| `scripts/create-release.sh` | no change — already builds 4 targets |
| `README.md`, `docs/legacy-script-usage.md` | platform prerequisites matrix |
| `docs/adr/` | new ADR: portability layer + macOS VM model |

### Tests and CI

- `tests/*.sh` are Linux/GNU-centric (`stat -c`, `sed -i`, `sha256sum`) — they
  define the contract, so port them with the same shims.
- No `.github/` at all. Add a Linux job running the suite plus a
  `test-bash32-compat.sh` (grep for `declare -A|mapfile|\^\^|sha256sum|stat -c|grep -oP|df -B`),
  and a darwin build/vet job (cross-compile is already green).
- Real macOS coverage cannot be emulated. Add a manual smoke checklist: machine
  init, workspace under `$HOME`, start, WebUI, terminal, container→host file
  write.
- Release artifacts need no change; only in-image assets and host scripts.

---

## Suggested Sequencing

1. **Portability layer + bash/tool shims** — unblocks every script, zero behavior
   change on Linux.
2. **Go runtime preflight + UID/mount/machine-disk fixes** — makes macOS start
   work at all.
3. **arm64 asset matrix + lint exception** — makes Apple Silicon native.
4. **WSL guards** — WSL1, `/mnt/*`, usbipd docs.
5. **Feature gates + docs** — dictation, HIL, inotify, terminal.

---

## Verification Notes

- `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./...` → exit 0.
- `GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go vet ./...` → exit 0.
- `scripts/create-release.sh` already emits `linux/darwin × amd64/arm64` binaries
  with `CGO_ENABLED=0`.
- ARM64 asset URLs for opencode, glab, codebase-memory-mcp, and arduino-cli
  return HTTP 200; the PicoTech arm64 apt index returns 404.
- No podman binary in the investigation container; runtime claims come from the
  scripts, tests, and upstream podman documentation, not from execution.
