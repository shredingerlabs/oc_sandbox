# KiCad / kicad-cli — headless ECAD for agent automation

**Date**: 2026-12-14
**Status**: Complete (research only — no code changed; draft recipe below is a proposal)

What this is for: giving OpenCode agents inside oc-sandbox containers a headless
ECAD workbench — ERC/DRC checks, PDF/SVG/step/gerber/drill/pos exports, BOMs,
netlists, and board renders — driven by `kicad-cli`, the command-line interface of
the current stable KiCad. Everything below was verified against primary sources
(docs.kicad.org, kicad.org, gitlab.com/kicad, Launchpad/PPA metadata, Docker Hub)
on 2026-12-14; the PPA Packages index was fetched and a `.deb` inspected directly.

## kicad-cli at a glance

Current stable `kicad-cli` (KiCad 10.0.9) has exactly 6 top-level subcommands:
`fp`, `jobset`, `pcb`, `sch`, `sym`, `version`
([10.0 CLI manual](https://docs.kicad.org/10.0/en/cli/cli.html); confirmed against
the `kicad/cli` source tree at the `10.0` tag:
https://gitlab.com/kicad/code/kicad/-/tree/10.0/kicad/cli). All of them are
display-free — the official Docker image is built for exactly this use: "KiCad
Docker images are available and intended for usage of the `kicad-cli` binary",
and "Using the GUI environment via Docker is not supported"
([kicad.org/download/docker](https://www.kicad.org/download/docker/)).

| subcommand | what it offers | notes |
|---|---|---|
| `sch` | `erc`, `export {bom, dxf, hpgl, netlist, pdf, ps, python-bom, svg}`, `upgrade` | `hpgl` is **not functional in 10.0** (kept only for compat) — CLI manual, marked with a warning box |
| `pcb` | `drc`, `export {3dpdf, brep, drill, dxf, gencad, gerbers, glb, hpgl, ipc2581, ipcd356, odb, pdf, ply, pos, ps, stats, step, stl, stpz, u3d, svg, vrml, xao}`, `import`, `render`, `upgrade` | same `hpgl` gotcha; `import` reads pads/altium/eagle/cadstar/fabmaster/pcad/solidworks ([manual](https://docs.kicad.org/10.0/en/cli/cli.html#pcb_import)) |
| `fp` | `export svg`, `upgrade` (incl. Altium/EAGLE/EasyEDA/CADSTAR/gEDA inputs) | |
| `sym` | `export svg`, `upgrade` | |
| `jobset` | `run` — execute a saved `.kicad_jobset` pipeline (multiple jobs + destinations in one invocation) | good agent primitive: define once in GUI, run headless |
| `version` | prints version; `--format plain\|commit\|about` | docs-sanctioned; the official Docker image itself calls `kicad-cli -v` (same effect) — [Dockerfile.10.0-stable](https://gitlab.com/kicad/packaging/kicad-docker/-/raw/main/Dockerfile.10.0-stable) |

Agent-relevant flags: `erc`/`drc` support `--format json` and
`--exit-code-violations` (exit 5 when violations exist, 0 otherwise) — CI-grade
signalling straight from the CLI manual. Export commands take `--output`,
`--layers`, `--variant`, and `-D KEY=VALUE` project-variable overrides.

## Version & channel

- **Current stable: 10.0.9**, released 2026-12-12
  ([blog](https://www.kicad.org/blog/2026/12/KiCad-10.0.9-Release/)). KiCad 10.0.0
  shipped 2026-03-20 ([blog](https://www.kicad.org/blog/2026/03/Version-10.0.0-Released/)).
  Patch releases land roughly monthly (10.0.6 Aug, 10.0.7 Oct, 10.0.8 Oct,
  10.0.9 Dec). Next major is KiCad 11 ("funding the development of KiCad 11" —
  kicad.org header; dev branch is `10.99`); majors come yearly, so expect 11 in
  the 2027 release season.
- **Official PPA: `ppa:kicad/kicad-10.0-releases`**
  ([Launchpad](https://launchpad.net/~kicad/+archive/ubuntu/kicad-10.0-releases)).
  Sources line: `deb https://ppa.launchpadcontent.net/kicad/kicad-10.0-releases/ubuntu noble main`.
  Signing key fingerprint: `FDA854F61C4D0D9572BB95E5245D5502FAD7A805`
  (4096R/FDA854F61C4D0D9572BB95E5245D5502FAD7A805, key at
  keyserver.ubuntu.com). Series: Stonking 26.10, Resolute 26.04, Questing 25.10,
  **Noble 24.04**, Jammy 22.04 (per the same page; the noble `Release` file was
  verified live — Suite `noble`, amd64 present). kicad `10.0.9~ubuntu24.04.1`
  published 2026-12-12.
  Related PPAs: `kicad-10.0-nightly` (testing/RC), `kicad-dev-nightly`
  (`kicad-nightly` package) — same [~kicad Launchpad page](https://launchpad.net/~kicad).
  kicad.org's own install instructions use exactly
  `add-apt-repository ppa:kicad/kicad-10.0-releases` and recommend PPAs over the
  base Ubuntu repo "as the latter is usually outdated"
  ([linux-distros page](https://www.kicad.org/download/linux-distros/)).
- **Noble universe apt: KiCad 7.0.11** (`7.0.11+dfsg-1build4`, universe)
  ([Launchpad source page](https://launchpad.net/ubuntu/+source/kicad)). Three
  majors old. It *does* ship `kicad-cli` (verified by downloading
  `kicad_7.0.11+dfsg-1build4_amd64.deb` from the Ubuntu pool and listing
  contents — `/usr/bin/kicad-cli` present), but 7.0 predates the KiCad-10 file
  formats (board files carry a version stamp: `.kicad_pcb (version YYYYMMDD)` —
  [file-format docs](https://dev-docs.kicad.org/en/file-formats/sexpr-pcb/)), so
  it is effectively useless against current projects. Not an option.
- **Official Docker image: `docker.io/kicad/kicad`**
  ([hub.docker.com/r/kicad/kicad](https://hub.docker.com/r/kicad/kicad); GHCR
  mirror under github.com/orgs/KiCad/packages). Tags `10.0`/`10.0.9` exist
  (pushed 2026-12-13): plain ≈ 815 MB compressed, `-full` ≈ 1.45 GB (includes
  packages3d). Built from source on `debian:trixie`(-slim) with
  symbols+footprints+templates clones, `KICAD_SPICE=ON`, `KICAD_USE_OCC=ON`; the
  `-full` variants additionally clone `kicad-packages3D` — see
  [Dockerfile.10.0-stable](https://gitlab.com/kicad/packaging/kicad-docker/-/raw/main/Dockerfile.10.0-stable)
  (repo: [kicad/packaging/kicad-docker](https://gitlab.com/kicad/packaging/kicad-docker)).
  Caveat: the Hub README tag table still tops out at 9.0 — stale; trust the tag
  list. The image sets `LANG/LC_ALL=C.UTF-8`, runs as a non-root user, and
  pre-seeds `~/.config/kicad/<maj.minor>/` with the stock lib tables.

## Headless gotchas

- **Locale**: the official image sets `LANG=C.UTF-8`, `LANGUAGE`, `LC_ALL`
  (Dockerfile.10.0-stable). Our base already exports `LANG/LC_ALL=C.UTF-8`
  (dist/toolchains/base.Dockerfile) — nothing to add.
- **HOME + config**: `kicad-cli` uses `~/.config/kicad/<maj.minor>/` (the
  official image explicitly creates it and copies the `*-lib-table` templates
  there). First run as the `dev` user creates it on demand; no pre-seeding is
  strictly required, but designs that reference library nicknames resolve
  through those tables.
- **Fonts**: the deb hard-depends on `libfontconfig1`/`libfreetype6` (PPA
  Packages index, see below). KiCad's default is its built-in stroke font
  ("KiCad Font" is the documented `--default-font` default in the CLI manual),
  but any design text in real TTFs resolves through fontconfig — the stock
  `fonts` recipe in this repo covers that.
- **OpenGL**: the GUI needs "OpenGL 2.1 or greater" and Wayland is explicitly
  unsupported ([system requirements](https://www.kicad.org/help/system-requirements/)).
  For the CLI, the only command that goes through the 3D-viewer/OpenGL pipeline
  is `pcb render` (PNG/JPEG raytraced render — CLI manual). The official CI
  image ships only GL *client* libs (`libglu1-mesa`, `libglew2.2`, `libx11-6`)
  and neither xvfb nor the Mesa DRI rasterizer; on noble, `libglx0` (a hard dep
  of the kicad deb) pulls `libglx-mesa0`, but the software rasterizer lives in
  `libgl1-mesa-dri`, which is *not* in the dependency chain (verified with
  `apt-cache depends` on 24.04). Practical rule: everything except `pcb render`
  runs with no GL at all; if `pcb render` is wanted, add `libgl1-mesa-dri`
  (llvmpipe/swrast). Supporting evidence for the GL-only-3D dependency: 3D
  viewer segfaults without OpenGL
  ([issue #9890](https://gitlab.com/kicad/code/kicad/-/issues/9890), closed) and
  the Xvfb/WSL2 GLX crash
  ([issue #11751](https://gitlab.com/kicad/code/kicad/-/issues/11751), closed) —
  both about the 3D/GAL path, not the CLI export paths. I did not find any
  KiCad-issued guidance mandating `xvfb`, `LIBGL_ALWAYS_SOFTWARE`, or EGL env
  vars for kicad-cli (GitLab issue searches for swrast/libEGL/xvfb/"render
  headless" return no such CLI issue); the official image runs CLI jobs with no
  display server installed.
- **No `hpgl`**: both `sch export hpgl` and `pcb export hpgl` exist but are
  documented non-functional in 10.0 (KiCad dropped HPGL output) — agents must
  not reach for them.
- **tzdata/locale quirks**: none documented or needed beyond the UTF-8 locale
  above; the deb does not require tzdata specially.

## Package matrix (PPA `10.0.9~ubuntu24.04.1`, noble/amd64)

From the PPA `Packages` index
(https://ppa.launchpadcontent.net/kicad/kicad-10.0-releases/ubuntu/dists/noble/main/binary-amd64/Packages.gz,
fetched 2026-12-14; Installed-Size in KiB → rounded MiB):

| package | Installed-Size | role for CLI jobs |
|---|---|---|
| `kicad` | ~175 MiB | **required**. Contains `kicad-cli`, `kicad`, `pcbnew`, `eeschema`, … plus the `.kiface` backends (verified via `dpkg-deb -c` on the downloaded deb). There is **no CLI-only package** — GUI binaries ride along. |
| `kicad-symbols` | ~221 MiB | stock symbol libs — only needed when a design references stock lib nicknames (see below) |
| `kicad-footprints` | ~157 MiB | stock footprint libs — same condition |
| `kicad-templates` | ~5 MiB | stock project templates + the `*-lib-table` seeds |
| `kicad-packages3d` | **~3.2 GiB** (280 MB deb) | 3D models — only for `pcb render` / 3D exports that include component models (`--subst-models`, no `--no-components`) |
| `kicad-demos` | ~339 MiB | demo projects — skip |
| `kicad-doc-en` (+12 langs) | ~59 MiB each | manuals — skip |
| `kicad-libraries` | 7 KiB | meta-package Recommending all of the above — skip (we install pieces explicitly) |

**Which libraries does a given CLI job actually need?** Less than you'd think.
KiCad ≥6 embeds its data: the schematic carries `lib_symbols` — "a symbol
library [containing] all of the symbols used in the schematic"
([file-format docs](https://dev-docs.kicad.org/en/file-formats/sexpr-schematic/)),
and the board file has a `footprint` section with every placed footprint fully
defined ([file-format docs](https://dev-docs.kicad.org/en/file-formats/sexpr-pcb/)).
So `sch erc`, `pcb drc`, `export gerbers/drill/pos`, `export netlist`, and
`export bom` work on self-contained projects with **zero library packages
installed**. The stock symbol/footprint libs matter when a project references
stock library nicknames (e.g. freshly-created parts, `--schematic-parity`
flows, `fp/sym upgrade` on stock libs). `kicad-packages3d` is only touched by
3D-model consumers: `pcb render` and the `step/stl/3dpdf/glb/vrml/...` family
when component models are included — avoid with `--board-only`/`--no-components`.
Note the official Docker image makes the same call: symbols+footprints+templates
always, packages3d only in `-full` (Dockerfile). Also of note: KiCad 10 packages3d
ships STEP files only (VRML dropped), "dramatically" reducing size
([10.0.0 release post](https://www.kicad.org/blog/2026/03/Version-10.0.0-Released/)) —
yet still 3.2 GiB installed.

**Slim install**: `kicad kicad-symbols kicad-footprints kicad-templates` with
`--no-install-recommends` ≈ 558 MiB of package payload plus shared hard deps
(wx 3.2, GTK3, OCCT 7.6, ngspice lib, python3-wxgtk4.0, cairo/glib/… — the
`kicad` deb's `Depends` list; roughly another ~0.5 GiB). Skipping only
`packages3d`/demos/docs is the difference between ~1.5 GiB and ~6 GiB installed.
The `kicad` deb `Recommends` (`kicad-libraries`, `kicad-doc-en`, `kicad-demos`,
`unixodbc`) are all safely skipped by `--no-install-recommends`.

## Simulation

**`kicad-cli` does not expose the simulator in 10.0.** The CLI manual lists only
`fp/jobset/pcb/sch/sym/version` and the 10.0 `kicad/cli` source tree has no
`sim` command (both cited above). The simulator is GUI-only: "KiCad provides an
embedded electrical circuit simulator using ngspice as the simulation engine …
The simulator provides a plot window"
([eeschema manual §Simulator](https://docs.kicad.org/10.0/en/eeschema/eeschema.html#simulator));
the 10.0.0 release post likewise only mentions "improvements to the simulator
plotting tools" (GUI). The CLI-adjacent piece agents *can* use:
`kicad-cli sch export netlist --format spice|spicemodel` emits a SPICE netlist
for an external simulator (CLI manual). The ngspice engine library is a hard
dep of the kicad deb (`libngspice-kicad | libngspice0`) regardless. On 11.0-dev
nightlies a `kicad-cli api-server` IPC-API mode exists
([issue #26289](https://gitlab.com/kicad/code/kicad/-/issues/26289) uses it) —
not present in the 10.0 CLI tree; watch for it in KiCad 11.

## AppImage alternative

KiCad publishes an **official** AppImage as the headline Linux install:
"The current stable release of KiCad is available as an AppImage for Linux
x86-64 systems" — 10.0.9 in **Full** (with 3D packages) and **Lite** (without)
variants ([kicad.org/download/linux](https://www.kicad.org/download/linux/),
distributed as `.tar`-wrapped AppImages from kicad-downloads.s3.cern.ch and
mirrors; measured 2026-12-14: full tar 459 MB, lite tar 295 MB). It bundles
everything — glibc included — plus its **own Mesa GL stack**
([kicad/packaging/kicad-appimage](https://gitlab.com/kicad/packaging/kicad-appimage):
"AppImage root filesystem is currently based on Debian Bookworm … That includes
the Mesa OpenGL stack"), and it ships `kicad-cli` alongside `kicad`/`pcbnew`/
`eeschema` (build script bundles `kicad kicad-cli pcbnew eeschema …` —
`scripts/build_appimage.sh`). Running it headless: type-2 AppImages need FUSE
to mount-run ("AppImages require FUSE to run", and "Most Docker installations
do not permit the use of FUSE inside containers" —
[AppImage docs](https://docs.appimage.org/user-guide/troubleshooting/fuse.html));
the container-safe fallback is `--appimage-extract-and-run` (or
`APPIMAGE_EXTRACT_AND_RUN=1`) or one-time `--appimage-extract` →
`squashfs-root/usr/bin/kicad-cli` (same page). Verdict for this repo: workable,
but 300–460 MB downloads, x86-64-only, and extract-and-run overhead per
invocation; the PPA route fits our apt-based recipes better. Ubuntu 24.04
renamed `libfuse2` → `libfuse2t64` if anyone does want native AppImage running
(same page).

## Agent authoring layer (beyond kicad-cli)

The recipe makes kicad-cli *available*; working on projects needs more, verified
against the 10.0.9 noble deb (`dpkg-deb -c` on
`kicad_10.0.9~ubuntu24.04.1_amd64.deb`, fetched 2026-12-14):

- **pcbnew Python bindings ship in the deb — headless programmatic board
  editing works with zero setup.** `pcbnew.py` (1 MB SWIG wrapper) +
  `_pcbnew.so` (symlink → `/usr/bin/_pcbnew.kiface`) install into
  `/usr/lib/python3/dist-packages/`, which is already on system python3's
  default path — `python3 -c "import pcbnew"` should just work (no
  PYTHONPATH, no profile hook). This is the full agent path for *creating and
  modifying boards*: place footprints, draw tracks, set nets, save. The same
  `python3 -c 'import pcbnew'` is worth a spot-check row. There is **no
  schematic equivalent** — `eeschema` has no python module; schematic editing
  is direct s-expr editing only. Caveat: verified to *ship*, not executed —
  a build-time smoke test (open a board, modify, save, re-DRC) should confirm
  the module loads display-free in 10.0.
- **Stock libraries are load-bearing for authoring, not just for stock
  nicknames.** `kicad-cli` has no "place a footprint from a library" command;
  when an agent authors a new board it must embed the footprint definition in
  the `.kicad_pcb` — copied from the installed `.pretty` library. Same for
  symbols in schematics (`lib_symbols` blocks). The draft recipe already
  includes `kicad-footprints`/`kicad-symbols`/`kicad-templates`; keep them.
- **ngspice CLI is missing for the simulation loop.** The kicad deb ships only
  the embedded `libngspice-kicad` engine; the `ngspice` *binary* is a separate
  noble package. The agent flow
  `kicad-cli sch export netlist --format spice` → `ngspice -b netlist.cir`
  (batch sim, parse the log) needs `ngspice` added to the recipe (small,
  universe).
- **A prepared skill is the highest-leverage addition.** Skills template lives
  at `dist/templates/opencode/skills` (merged into each workspace's
  `.opencode_config/skills` at init, configure-workspace.sh symlinks them into
  the OpenCode config). A `kicad/` skill should carry the agent playbook:
  ERC/DRC with `--format json --exit-code-violations` (exit 5 = violations),
  `jobset run` as the headless pipeline primitive, s-expr editing rules
  (embedded `lib_symbols`, uuid uniqueness, nm units, file `version` stamps +
  the `upgrade` subcommands for migration), "no hpgl / no sim in CLI",
  pcbnew-python patterns, and the DRC/ERC iteration loop
  (edit → `drc` → read JSON violations → fix).
- **Out of reach headless today**: interactive editing via the KiCad IPC API
  (KiCad 9/10) and the community KiCad MCP servers built on it require the GUI
  running — the sandbox has no display/VNC. The headless `kicad-cli
  api-server` is a KiCad 11 item (open question 5). Until then, the agent
  story is: s-expr/pcbnew-python edits + kicad-cli checks, GUI-free.
  Viewing agent exports (PDF/SVG/renders) rides the WebUI/opener path.
- **Fonts**: only if designs use real TTFs (vs the built-in stroke font) —
  compose the stock `fonts` unit alongside; nothing KiCad-specific needed.

## Fit for this repo

House-rule-compliant draft (`dist/toolchains/recipes/kicad.Dockerfile`), in the
picoscope/ros2 style: manual sources-list + keyring import, **no**
software-properties-common, gnupg as a build-only dep installed and purged in
the same RUN, versions pinned inline (update-flow rewrites them):

```dockerfile
# kicad — KiCad 10.0 CLI via the official PPA (spec toolchain-sets §3): kicad
# core + stock symbol/footprint/template libraries. Headless ECAD automation
# unit (ERC/DRC/gerbers/drill/pos/BOM/netlist/PDF/SVG/step via kicad-cli).
# gnupg is a build-only dep (keyring dearmor) — installed and purged inside
# the same RUN so it never enters the payload. The PPA is wired up as a manual
# sources.list entry with the Launchpad signing key (no
# software-properties-common). kicad-packages3d (3.2 GiB) / kicad-demos /
# kicad-doc are deliberately NOT installed; pcb render would additionally
# want libgl1-mesa-dri (llvmpipe) — add only if that command is required.
# extra: /etc/apt/sources.list.d/kicad.list
# extra: /usr/share/keyrings/kicad-10.0-releases.gpg
USER root
RUN apt-get update \
    && apt-get install -y --no-install-recommends gnupg \
    && curl -fsSL "https://keyserver.ubuntu.com/pks/lookup?op=get&search=0xFDA854F61C4D0D9572BB95E5245D5502FAD7A805" \
        | gpg --dearmor -o /usr/share/keyrings/kicad-10.0-releases.gpg \
    && echo "deb [signed-by=/usr/share/keyrings/kicad-10.0-releases.gpg] https://ppa.launchpadcontent.net/kicad/kicad-10.0-releases/ubuntu noble main" \
        > /etc/apt/sources.list.d/kicad.list \
    && apt-get purge -y gnupg && apt-get autoremove -y --purge \
    && apt-get update \
    && apt-get install -y --no-install-recommends \
        kicad=10.0.9~ubuntu24.04.1 \
        kicad-symbols=10.0.9~ubuntu24.04.1 \
        kicad-footprints=10.0.9~ubuntu24.04.1 \
        kicad-templates=10.0.9~ubuntu24.04.1 \
    && rm -rf /var/lib/apt/lists/*
```

- **Bundle**: own `kicad` bundle, 1:1 unit+bundle like the `ros2` precedent —
  the payload (~1 GiB+ installed incl. hard deps) is too big to fold into
  `embedded`, and ECAD users don't need the MCU toolchains. Manifest line:
  `"kicad": ["kicad"]`.
- **spot-check.tsv rows**:
  `kicad<TAB>kicad-cli version` — the docs-sanctioned version invocation; with
  no args it prints the bare version number ("e.g. 7.0.7") per the CLI manual —
  plus, once ngspice is added and the python smoke test passes:
  `kicad<TAB>python3 -c 'import pcbnew'` and `kicad<TAB>ngspice --version`.
- Why PPA over Docker/AppImage here: we already compose everything from apt on
  Ubuntu 24.04 with content-addressed recipes; the PPA is upstream-official for
  noble, pins cleanly (`=10.0.9~ubuntu24.04.1`), and skips nothing we need.
  The official `kicad/kicad` image would drag a whole second distro (Debian
  trixie) into the base stack; the AppImage would mean per-invocation
  extract-and-run and a 460 MB payload.

## Open questions

1. **`pcb render` GL behavior in a bare apt container** — not verified by
   execution here. Evidence assembled: only `pcb render` goes through the 3D
   pipeline (CLI manual describes it as "generates a raytraced rendering of the
   3D model"); the official CI image ships no DRI/swrast and no xvfb; noble's
   `libglx0` chain pulls `libglx-mesa0` but not `libgl1-mesa-dri` (the llvmpipe
   rasterizer). Adding `libgl1-mesa-dri` for render users is the safe move;
   whether it is *sufficient* without any X display needs a build-time smoke
   test (`kicad-cli pcb render -o out.png board.kicad_pcb`).
2. **`--appimage-extract-and-run` on the official KiCad AppImage** — the
   packaging switched to sharun/uruntime; the AppImage-project fallbacks are
   documented generically, but I did not run KiCad's own AppImage to confirm
   extract-and-run works with uruntime. Unverified.
3. **`pcb import` format list drift** — the CLI manual lists
   pads/altium/eagle/cadstar/fabmaster/pcad/solidworks, KiCad 10 announced
   Allegro/PADS/gEDA importers
   ([blog](https://www.kicad.org/blog/2026/02/Three-New-Importers-in-KiCad-10-Allegro-PADS-and-gEDA/)),
   and a 10.99 issue quotes `easypc` too — but Allegro/gEDA are missing from
   the manual's `pcb import` list. What 10.0.9's `pcb import --format` accepts
   exactly should be read off the binary at build time.
4. **PPA source-package naming** — the 10.0 PPA renamed source packages to
   `kicad-library-*` while binary package names stayed `kicad-symbols` etc.
   Assume binary names are stable, but re-verify on the next update-flow bump.
5. **KiCad 11 (`kicad-cli api-server`, possible `sim`)** — the dev branch adds
   a headless IPC API server; check what reaches stable before the next pin
   bump, it could materially upgrade the agent story (interactive-ish editing
   headless via IPC).
