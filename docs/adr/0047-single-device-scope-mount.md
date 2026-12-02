# Single-Device Scope Mount via the /dev/hil/usb Mirror

HIL mode's scope access needs libusb's standard path (`/dev/bus/usb/<bus>/` — `libps2000` scans it via `readdir`, symlinks elsewhere don't help), but mounting the whole bus directory exposed every device on that bus to the container. Decided: the udev rules mirror the scope's single device node as a real char node (current major:minor, group dialout) under `/dev/hil/usb/<bus>/<devnum>`, keyed on an `ENV{HIL_SCOPE}="1"` tag set by the vendor/product device line; on re-enumeration REMOVE deletes the old node (name carried via the db-stored `ENV{HIL_USB_NODE}`, since sysfs attrs are dead on remove) and ADD creates the new one, so the never-deleted directory inode keeps the live mount stable (the same invariant `/dev/hil` already relies on). `start.sh` resolves the bus via `/dev/scope0` and bind-mounts `/dev/hil/usb/<bus>` onto the container's `/dev/bus/usb/<bus>`; when the mirror directory is missing while `/dev/scope0` exists (outdated rules still installed), it warns and leaves the scope unmounted — no bus-level fallback, because the exposure this removes is the point.

## Considered Options

- **Keep the bus-level mount**: simple, native libusb view — but the container saw everything on the scope's bus, the exposure this change exists to remove. Rejected.
- **Fallback to the bus-level mount on outdated rules**: keeps the scope working across upgrades, but silently reintroduces the broader exposure and leaves users on the insecure path indefinitely. Rejected — warn only (HIL mode's users re-install the rules when upgrading; the dev rig is the only consumer).
- **`--device` snapshot of the node**: binds a fixed major:minor at start; USB re-enumeration (firmware reload, autosuspend, board reset) orphans it (`c---------`). Long superseded for serial devices; same flaw here. Rejected.
- **`--device-cgroup-rule`**: podman refuses it in rootless mode; access is DAC-only anyway. Rejected.
- **Self-healing stale-node sweep on ADD** (delete mirror nodes absent from the host bus dir): heals missed REMOVE events too, at the cost of a loop and sibling-node bookkeeping. Rejected — the ADD handler's `rm -f` of its own name already covers devnum reuse after a missed REMOVE, and the residual window is strictly smaller than the bus-level status quo.

## Consequences

- **Rules and start.sh must ship together, but install separately**: `99-hil.rules` is copied to `/etc/udev/rules.d/` by hand, so an updated `start.sh` meets outdated rules — the warn-only note is the designed behavior, not a bug.
- **The mirror filename must stay the zero-padded devnum** (`055`): libusb's open path construction is `%03u/%03u`; the kernel already hands udev `BUSNUM`/`DEVNUM` padded, so the rules need no printf.
- **One node per device, one directory per bus**: a second scope line (`scope1`) works if the copy keeps `ENV{HIL_SCOPE}="1"`; node cleanup is per-device (own name only), never per-directory.
- **The container's permission workaround moved**: chmod targets `/dev/hil/usb/XXX/YYY` (the node actually opened), not `/dev/bus/usb/XXX/YYY`.

*Rationale: grill-with-docs design session, December 2026 — "change the HIL scope mount to a single device instead of mounting the whole bus" (udev mirror rules + start.sh mount swap; no fallback).*
