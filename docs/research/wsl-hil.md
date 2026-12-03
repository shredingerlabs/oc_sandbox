# HIL on WSL2 — usbipd-win Passthrough for PicoScope + Serial MCU Boards

**Date**: 2026-12-03
**Status**: Complete (investigation only — no code changed)
**Scope**: how HIL (`start.sh --hil_mode`, `udev/99-hil.rules`) behaves when the host is Windows 11 + WSL2 (Ubuntu 24.04, systemd, rootless podman); what the user must do, what survives a reboot, whether the existing udev rules and the `/dev/scope0` bus-dir mount work unmodified, and what oc-sandbox should document/hint.

## Executive Summary

HIL under WSL2 is workable with the **existing udev rules and start.sh logic unmodified**. The gap is entirely on the Windows side: usbipd-win must *share* (bind) each device once — with admin — and *attach* it to WSL each time Windows reboots, WSL restarts, or the device replugs. Everything downstream of `lsusb` in the distro is a normal Linux USB stack (vhci_hcd + devtmpfs + systemd-udevd + rootless podman DAC), so `dist/udev/99-hil.rules` and the HIL section of `dist/scripts/start.sh` apply as-is. oc-sandbox cannot automate bind or attach (bind needs Windows admin; attach needs a persistent Windows-side console command), so per the project rule this is docs + a start.sh preflight hint, not automation.

The stock WSL2 kernel (6.6.x) contains everything HIL needs — `CONFIG_USBIP_CORE`/`CONFIG_USBIP_VHCI_HCD` plus CDC-ACM, FTDI, CH341, CP210x — as **loadable modules** that WSL ships and mounts into the distro since WSL 2.3.x/2.5.x. On Windows-10-era kernels (5.10 < 5.10.102.1) the serial drivers are missing; that is the historical breakage users still hit.

---

## 1. The usbipd-win workflow (exact steps and persistence)

Primary sources: [Microsoft: Connect USB devices](https://learn.microsoft.com/en-us/windows/wsl/connect-usb), [usbipd-win README](https://github.com/dorssel/usbipd-win#how-to-use), [usbipd-win wiki: WSL support](https://github.com/dorssel/usbipd-win/wiki/WSL-support).

Version requirements ([MS doc, Prerequisites](https://learn.microsoft.com/en-us/windows/wsl/connect-usb#prerequisites)):

- Windows 11 build 22000+ (Windows 10 possible via the Store WSL), x64 or ARM64 — x86 is not supported by usbipd-win.
- WSL 2 distro (WSL1 is unsupported — no kernel, no USB stack at all).
- WSL kernel ≥ 5.10.60.1 ([MS doc, Kernel requirements](https://learn.microsoft.com/en-us/windows/wsl/connect-usb#kernel-requirements)); `wsl --update` fixes an older one.
- Current docs assume [usbipd-win 5.0.0+](https://github.com/dorssel/usbipd-win/releases/latest) (latest at research time: v5.3.0, 2025-10-11). Since v4.0.0 no client-side `usbip` tooling has to be installed in the distro ([WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support)).

One-time per device — **elevated PowerShell** (admin required):

```powershell
usbipd list                    # find BUSID, STATE = "Not shared"
usbipd bind --busid <busid>    # STATE -> "Shared"
```

Sharing is **persistent** — it survives Windows reboots and replugs ([README](https://github.com/dorssel/usbipd-win#share-devices): "Sharing a device is persistent; it survives reboots"). The usbipd service, CLI (on PATH) and a firewall rule for TCP 3240 are installed by the MSI ([README](https://github.com/dorssel/usbipd-win#how-to-install)).

Every session — **normal (non-admin) PowerShell**:

```powershell
usbipd attach --wsl --busid <busid>     # STATE -> "Attached"
usbipd detach --busid <busid>           # back to "Shared"
```

Attach does **not** require admin ([WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support): "Close the administrator command prompt; further commands do not require special privileges"; [MS doc](https://learn.microsoft.com/en-us/windows/wsl/connect-usb#attach-a-usb-device): "You no longer need to use an elevated administrator prompt"). Attach is **non-persistent** ([README](https://github.com/dorssel/usbipd-win#connecting-devices)): "Attaching devices to a client is non-persistent. You will have to re-attach after a reboot, or when the device resets or is physically unplugged/replugged." The wiki adds that a device is also detached "when it is unplugged or when WSL is restarted" ([WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support)) — so a plain `wsl --shutdown` (which our own docs recommend in [docs/index.html §2.2](https://github.com/shredingerlabs/oc_sandbox/blob/main/docs/index.html)) silently loses the device. While attached, Windows cannot use the device.

`usbipd list` states: `Not shared` → `Shared` (bound) → `Attached` (bound + client connected) ([WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support)). Note that a bound device that is currently *unplugged* still shows up in `usbipd state` output with `BusId == null` (persisted binding) — see `Usbipd.Automation/Device.cs` ([source](https://github.com/dorssel/usbipd-win/blob/master/Usbipd.Automation/Device.cs)).

### `--auto-attach`

```powershell
usbipd attach --wsl --busid <busid> --auto-attach
```

- Semantics per the CLI source: "Automatically re-attach when the device is detached or unplugged" ([Program.cs](https://github.com/dorssel/usbipd-win/blob/master/Usbipd/Program.cs), `autoAttachOption`).
- Implementation: the command installs and runs a small `usbip-auto-attach` helper *inside* WSL that polls (originally once per second, [PR #351](https://github.com/dorssel/usbipd-win/pull/351)) and re-attaches when the device is absent; the helper is a static musl binary bundled with usbipd-win ([Usbipd/WSL/README.md](https://github.com/dorssel/usbipd-win/blob/master/Usbipd/WSL/README.md), [usbip-auto-attach](https://github.com/andrewleech/usbip-auto-attach)).
- Consequences: it is a **blocking** Windows console command (Ctrl+C ends it) and the helper dies with WSL — so it must be re-run after every Windows reboot and after `wsl --shutdown`. It keys off BUSID only: if a *different* device lands on the same bus ID, the helper attaches that too ([PR #351, known quirk](https://github.com/dorssel/usbipd-win/pull/351)). There is no Windows service wrapping it; the [Automation wiki](https://github.com/dorssel/usbipd-win/wiki/Automation) only offers `usbipd state` JSON / a PowerShell module for scripting your own.

What must be redone, concretely:

| Event | bind | attach |
|---|---|---|
| Windows reboot | persists | **redo** (or re-run `--auto-attach`) |
| `wsl --shutdown` / WSL VM restart | persists | **redo** |
| device replug | persists (same binding) | **redo** — or the `--auto-attach` helper catches it |
| WSL-side `udevadm` reload | n/a | n/a (see §2) |

## 2. Do the existing udev rules work unmodified?

`dist/udev/99-hil.rules` relies on: `SUBSYSTEM=="usb"` + `ATTR{idVendor}/ATTR{idProduct}` matching for `/dev/scope0` and the autosuspend fix; `IMPORT{builtin}="usb_id"` + `RUN+="/bin/sh -c '… mknod … chgrp dialout …'"` for ttyUSB/ttyACM; install via `udevadm control --reload-rules` + `udevadm trigger`.

**Yes, with one ordering caveat.** Under a usbipd attach the device enuemerates through `vhci_hcd` as an ordinary USB device — `dmesg` shows `usb 1-1: new full-speed USB device number 2 using vhci_hcd` and standard vendor/product strings ([usbipd-win wiki: Tested Devices, verify procedure](https://github.com/dorssel/usbipd-win/wiki/Tested-Devices)) — so `ATTRS`/`ATTR` matching, the `usb_id` builtin, `mknod`, and `chgrp dialout` all see a normal sysfs tree. The usbipd project itself documents using udev rules on usbipd-attached devices, including the openocd embedded-devices example ([WSL-support wiki, "udev"](https://github.com/dorssel/usbipd-win/wiki/WSL-support#udev)).

Caveats, in order of likelihood to bite:

1. **"Rules to enable a device must be in place before attaching the device"** ([WSL-support wiki, "udev"](https://github.com/dorssel/usbipd-win/wiki/WSL-support#udev)). If the device was attached before the rules were installed, no ADD event has seen them — run `sudo udevadm trigger` (our rules file already prescribes this) or detach/re-attach.
2. **udev must be running when rules are reloaded.** `sudo udevadm control --reload` fails with `Failed to send reload request: No such file or directory` when udev isn't running ([WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support#udev), and in detail in [microsoft/WSL#8502](https://github.com/microsoft/WSL/issues/8502)). Pre-systemd WSL distros did not start udev by default; the fix there was `sudo service udev start` + reload ([WSL#8502 thread](https://github.com/microsoft/WSL/issues/8502)). **Ubuntu 24.04 under WSL runs systemd by default** — "Systemd is now the default for the current version of Ubuntu … installed using the `wsl --install` command" ([MS: systemd doc](https://learn.microsoft.com/en-us/windows/wsl/systemd); our German install doc §2.2 already verifies `ps -p 1` = systemd). With systemd-udevd running, ADD/REMOVE uevents for vhci-attached devices are processed normally; the non-systemd fallback only matters for old or deliberately systemd-disabled distros.
3. **`TAG+="uaccess"` is inert under WSL** (no interactive logind seat). Harmless — access in the container flows through `MODE="0660" GROUP="dialout"` + `--group-add keep-groups` anyway, per the start.sh comment block at `dist/scripts/start.sh:675-682`.
4. **Autosuspend rule still applies.** The kernel default runtime-PM delay is `CONFIG_USB_AUTOSUSPEND_DELAY=2` ([WSL2-Linux-Kernel config](https://github.com/microsoft/WSL2-Linux-Kernel/blob/linux-msft-wsl-6.6.y/arch/x86/configs/config-wsl)), so the existing `ATTR{power/control}="on"` fix (and the global rule at line 104) is as relevant under WSL as natively. Windows-side USB power management is out of our reach; no primary-source statement found either way (not verified).
5. Nothing WSL-specific breaks the `RUN+=mknod` approach itself: `/dev` is a normal devtmpfs (`CONFIG_DEVTMPFS=y`, `CONFIG_DEVTMPFS_MOUNT=y`, same [config](https://github.com/microsoft/WSL2-Linux-Kernel/blob/linux-msft-wsl-6.6.y/arch/x86/configs/config-wsl)) and `/dev/hil` nodes are created by udev exactly as on native Linux.

## 3. Does the `/dev/scope0` → bus-dir mount work as-is?

**Yes.** Once attached, the device gets standard `/dev/bus/usb/<bus>/<dev>` devnodes (devtmpfs; also visible via `lsusb` in every upstream example, e.g. [Tested Devices](https://github.com/dorssel/usbipd-win/wiki/Tested-Devices)). Under WSL the vhci controller presents two buses (`Bus 001` = full/high-speed, `Bus 002` = SuperSpeed, one hub with 8 ports — `CONFIG_USBIP_VHCI_HC_PORTS=8`, `CONFIG_USBIP_VHCI_NR_HCS=1`, same [config](https://github.com/microsoft/WSL2-Linux-Kernel/blob/linux-msft-wsl-6.6.y/arch/x86/configs/config-wsl); matching `lsusb` output in the [WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support)). So `start.sh:670-674` resolves `/dev/scope0` → `/dev/bus/usb/001/00N` and bind-mounts `/dev/bus/usb/001` exactly as designed; the directory contains every currently attached vhci device plus the root hub, which is the same "everything on this bus" granularity the comment already documents.

Re-attach churn is also unchanged in behavior: the device *number* changes on each attach, the *bus* number does not, and the live bus-dir mount plus libusb's runtime readdir picks up the new node without a container restart — the mechanism described at `dist/scripts/start.sh:658-669`.

## 4. Serial drivers in the stock WSL2 kernel

From the shipped kernel config on the `linux-msft-wsl-6.6.y` branch ([arch/x86/configs/config-wsl](https://github.com/microsoft/WSL2-Linux-Kernel/blob/linux-msft-wsl-6.6.y/arch/x86/configs/config-wsl)):

| Driver | Config | Value |
|---|---|---|
| USB/IP core | `CONFIG_USBIP_CORE` | `=m` |
| VHCI host controller | `CONFIG_USBIP_VHCI_HCD` | `=m` |
| CDC-ACM (native ESP32/Arduino Leonardo-class boards) | `CONFIG_USB_ACM` | `=m` |
| USB serial core | `CONFIG_USB_SERIAL` | `=m` |
| FTDI | `CONFIG_USB_SERIAL_FTDI_SIO` | `=m` |
| CH340/CH341 | `CONFIG_USB_SERIAL_CH341` | `=m` |
| CP210x | `CONFIG_USB_SERIAL_CP210X` | `=m` |
| PL2303 | `CONFIG_USB_SERIAL_PL2303` | `=m` |

All are **modular, not built-in**, so loadability depends on `/lib/modules/$(uname -r)` existing in the distro. Modern WSL ships the kernel modules and mounts them into the distro at boot: release notes say "Hundreds of new kernel modules added" + "Move kernel module mounting earlier in the boot process" ([WSL 2.3.11](https://github.com/microsoft/WSL/releases/tag/2.3.11)), "switch modules to a vhd" ([WSL 2.5.1](https://github.com/microsoft/WSL/releases/tag/2.5.1)), and "Fix docker by adding back modules loaded at boot" ([WSL 2.5.6](https://github.com/microsoft/WSL/releases/tag/2.5.6), solves [#12748](https://github.com/microsoft/WSL/issues/12748)). On WSL ≥ 2.3.11 the `=m` HIL drivers therefore load on demand without a custom kernel. (Runtime verification on a real WSL host was not possible in this container — inferred from the release notes + config, not executed.)

History worth keeping in the docs: on the old 5.10 kernels these drivers were absent and the only workaround was building a custom WSL2 kernel ([microsoft/WSL#7649](https://github.com/microsoft/WSL/issues/7649), [WSL#10450](https://github.com/microsoft/WSL/issues/10450)); CP210x first shipped in kernel 5.10.102.1 per the usbipd-win [Tested Devices](https://github.com/dorssel/usbipd-win/wiki/Tested-Devices) table ("WSL: Driver present in kernel 5.10.102.1"). Users on a stale WSL (old Windows, Store WSL unavailable) can still hit this — the fix is `wsl --update` from an elevated PowerShell, not a kernel build.

## 5. Rootless podman — unchanged

The HIL access model in `dist/scripts/start.sh` (bind-mount of the scope's `/dev/bus/usb/<bus>` dir and of `/dev/hil`, DAC/group access via `--userns=keep-id`/`--group-add keep-groups`, **no** `--device-cgroup-rule` because rootless rejects it — comment at `start.sh:675-682`) has no WSL-specific dependency: the WSL2 distro is a stock Linux userspace on a full Linux kernel (`CONFIG_CGROUP_DEVICE=y` exists, but in rootless mode the cgroup layer is not usable and access is DAC-only, exactly as on native Linux). No changes needed; this is confirmed working by the project's own WSL2 runtime (see [platform-portability.md](platform-portability.md) — WSL2 is "about 90 % done", HIL was the open item).

## 6. PicoScope 2000-specific considerations

- **No upstream report exists**: a search of the usbipd-win issue tracker and the PicoTech support forum for "PicoScope + usbipd/usbip" found no dedicated issue (searches executed 2026-12-03; absence of evidence, not evidence of absence).
- **Transfer type is the friendly kind**: the 2204A is a vendor-specific-class (0xff), bulk-transfer device per our own [picoscope.md](picoscope.md) ("no kernel driver bound"). usbipd-win's path is heavily bulk-oriented — the wiki even warns that enabling USB/IP debug messages has "a huge negative performance impact on bulk transfers" ([WSL-support wiki, kernel section](https://github.com/dorssel/usbipd-win/wiki/WSL-support#building-your-own-wsl-2-kernel-with-additional-drivers)).
- **Isochronous is supported but was historically fragile** — irrelevant for the 2000-series (no iso endpoints), but relevant if HIL ever gains a USB-audio/webcam device: iso pipes were added in [PR #42](https://github.com/dorssel/usbipd-win/pull/42) (merged 2021-09-27), and high-speed ISO transfer timeouts were only fixed in [PR #1512](https://github.com/dorssel/usbipd-win/pull/1512) (merged 2026-10-25); endpoint alt-mode edge cases remain open ([#530](https://github.com/dorssel/usbipd-win/issues/530)).
- **Autosuspend**: the scope is the known re-enumeration suspect on native Linux ([picoscope.md](picoscope.md)); the existing `power/control` rule covers the WSL side. See §2 caveat 4 for the unverifiable Windows side.

## What genuinely cannot work / needs manual Windows action

- **WSL1**: no kernel, no USB subsystem — connect-usb prerequisites require WSL 2 ([MS doc](https://learn.microsoft.com/en-us/windows/wsl/connect-usb#prerequisites)). The `IsWSL()` probe in `internal/wsl/wsl.go` cannot distinguish WSL1/WSL2 by itself (WSL1's string also contains "Microsoft"); WSL1 must be refused before HIL hints make sense (already on the gap list in [platform-portability.md](platform-portability.md) item 1).
- **`usbipd bind`**: requires an elevated PowerShell ([README](https://github.com/dorssel/usbipd-win#share-devices), [WSL-support wiki](https://github.com/dorssel/usbipd-win/wiki/WSL-support)). Not automatable from the distro — documented command only.
- **`usbipd attach`**: needs a persistent Windows-side console command (plain attach or blocking `--auto-attach`); it can be run by the *user* from a non-admin prompt, but oc-sandbox starting it from inside Ubuntu would leave a Windows process owned by a shell the user has to keep open. Hints, not automation.
- **Sharing a whole hub** (one bind for scope + boards): not possible — hubs are excluded from attach (usbipd source filters out `IsIncompatibleHub` bus IDs in [Program.cs](https://github.com/dorssel/usbipd-win/blob/master/Usbipd/Program.cs); feature request [dorssel/usbipd-win#747](https://github.com/dorssel/usbipd-win/issues/747) closed unimplemented; incompatible-hub attach failures logged in [#1145](https://github.com/dorssel/usbipd-win/issues/1145)). Each device gets its own bind/attach.

---

## Proposed oc-sandbox changes

Docs-first, per the project rule (docs and hints only where automation is impossible):

1. **README HIL section** (after the udev-rules block, ~line 353): add a "Windows (WSL2)" subsection:
   - one-time, elevated PowerShell: `usbipd bind --busid <busid>` per device (scope + each board);
   - per session, normal PowerShell: `usbipd attach --wsl --busid <busid> --auto-attach` (keep the window open; covers replug until the next reboot);
   - persistence table: bind survives everything; attach is lost on Windows reboot, `wsl --shutdown`, and replug (unless auto-attach is running);
   - udev rules must be installed in Ubuntu *before* the first attach; `sudo udevadm trigger` re-processes an already-attached device;
   - requirement: `wsl --update` (kernel ≥ 5.10.60.1; serial drivers from 5.10.102.1; WSL ≥ 2.3.11 for shipped modules), WSL2 only (WSL1 unsupported).
2. **docs/index.html §2 (WSL install, German)**: same content condensed; note that `wsl --shutdown` (§2.2) detaches all usbipd devices and they must be re-attached afterwards.
3. **start.sh HIL preflight hint** (WSL-only, gated on the existing `IsWSL` probe pattern from `internal/wsl/wsl.go`): when `$HIL_MODE` and the WSL probe hits, and `/dev/scope0` or `/dev/hil` are missing, invoke `usbipd.exe state` via Windows interop ([MS: run Windows tools from Linux](https://learn.microsoft.com/en-us/windows/wsl/filesystems#interoperability-between-windows-and-linux-commands); usbipd adds its CLI to PATH per [README](https://github.com/dorssel/usbipd-win#how-to-install)). The JSON schema is stable ([`usbipd state`](https://github.com/dorssel/usbipd-win/wiki/Automation), fields in [Device.cs](https://github.com/dorssel/usbipd-win/blob/master/Usbipd.Automation/Device.cs): `InstanceId`, `BusId`, `Description`, `IsForced`, `PersistedGuid`, `StubInstanceId`, `ClientIPAddress`; derived `IsBound = PersistedGuid != null`, `IsConnected = BusId != null`, `IsAttached = ClientIPAddress != null`; VID/PID parsed from `InstanceId`). Emit exactly one of:
   - `IsAttached` + `IsConnected`, but `/dev/scope0` missing → hint `sudo udevadm trigger` (rules installed after attach);
   - connected-but-not-attached (`BusId` set, `ClientIPAddress` null) → hint `usbipd attach --wsl --busid <BusId>` (no admin needed) — with `--auto-attach` for replug resilience;
   - bound-but-unplugged (`PersistedGuid` set, `BusId` null) → "connect the device";
   - not bound at all → "run in an **elevated** PowerShell: `usbipd bind --busid <busid>`" (cannot be automated — Windows admin).
   All failures/absence of `usbipd.exe` degrade to the existing "side effect, not a blocker" messages.
4. **No changes to `dist/udev/99-hil.rules`** — verified compatible; the rules file's install instructions (`udevadm trigger`) already cover the "attached before rules" ordering caveat.
5. **No changes to the podman invocation** — rootless DAC model identical under WSL2 (§5).

## Open questions

1. **Windows-side USB power management**: could Windows selectively-suspend an attached device through the usbipd stack (the WSL-side `power/control` rule can't prevent that)? No primary-source statement found; would need a bench test (visible as sporadic `Device in error state` attach failures like [#1145](https://github.com/dorssel/usbipd-win/issues/1145)).
2. **Streaming throughput of the scope over vhci** (2204A at 100 MS/s bulk): no benchmark exists upstream for a PicoScope over usbipd-win; vhci runs over the Hyper-V virtual network/socket, so real capture rates are unverified. If a user reports short/lost captures, first suspect is link throughput, not udev.
3. **`usbipd attach --wsl` when the WSL VM is not running** (start-from-Windows-side behavior, e.g. whether it waits or errors): the [MS doc](https://learn.microsoft.com/en-us/windows/wsl/connect-usb#attach-a-usb-device) only says to keep a WSL prompt open; the exact behavior of the current release when no distro is running is unverified. Practically moot for oc-sandbox (podman running inside the distro keeps the VM alive).
4. **uaccess under WSL** — `TAG+="uaccess"` needs an active logind seat; behavior in WSL sessions (TTY vs WSLg) is untested. Cosmetic only (see §2 caveat 3), but worth confirming before documenting that desktop-user access works without `dialout` membership.
