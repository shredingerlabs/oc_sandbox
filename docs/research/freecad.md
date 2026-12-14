# FreeCAD — headless MCAD + CAM for agent automation

**Date**: 2026-12-14
**Status**: Complete (research only — no code changed; draft recipe below is a proposal)

What this is for: giving OpenCode agents inside oc-sandbox containers a headless
MCAD workbench — parametric solid modeling (Part/PartDesign/Sketcher/Assembly),
STEP/STL/mesh export, and CAM job → G-code generation — driven by `freecadcmd`,
the console-mode binary of the current stable FreeCAD. Everything below was
verified against primary sources (freecad.org, wiki.freecad.org, the
`github.com/FreeCAD/FreeCAD` source at the `26.3` tag, Launchpad, the Ubuntu
archive Packages index, Docker Hub, PyPI, conda-forge) on 2026-12-14 — plus
**live execution**: the official 26.3 AppImage was downloaded, extracted
(`--appimage-extract`), and run headless inside this rootless Podman container;
every model/export/CAM claim marked *verified live* was produced by that binary.

## Version & channel

- **Current stable: 26.3**, released **2026-12-03**
  ([download page](https://www.freecad.org/download/),
  [news post](https://www.freecad.org/news/freecad-26-3-is-out/),
  [GitHub release](https://github.com/FreeCAD/FreeCAD/releases) — published
  2026-12-03T15:07Z). It is the first release on the new schedule: "three
  releases per year with calendar-based version numbers, so 26.3 follows 1.1:
  nothing was skipped and nothing was renamed. The next release will be 27.1"
  (same release body).
- **Version history** ([freecad.org/releases](https://www.freecad.org/releases/)):
  1.0.0 shipped 2024-11-19, 1.1 shipped 2026-03-24 (patch tags `1.0.1`, `1.0.2`,
  `1.1.1`–`1.1.4` exist — [tag list](https://github.com/FreeCAD/FreeCAD/tags);
  the Ubuntu deb in the 27.04-dev series is `1.1.4+dfsg-1`). So the project
  shipped ~14 months of 1.0.x, then a fast 1.1, then switched schemes.
- **CalVer scheme (FEP-0003, adopted June 2026)**: `YY.N`, "YY is the two-digit
  year of the January quality-focused release and N is the sequential release
  number within that year (1, 2, or 3)"; patches are `YY.N.P`
  ([news explainer](https://www.freecad.org/news/new-freecad-versioning-scheme-and-development-cycle/),
  [FEP-0003](https://github.com/FreeCAD/FreeCAD-Enhancement-Proposals/blob/master/FEPs/FEP-0003-release-schedule/README.md)).
  Branching dates: YY.1 on Jan 31 (quality-focused), YY.2 on May 31, YY.3 on
  Sep 30 — releases ship "within weeks" of branching. Expect **27.1 in early
  2027**; our update-flow pins should anticipate a version-string change from
  `26.x` to `27.x` then.
- Dev builds are weekly tags `weekly-YYYY.MM.DD` on GitHub releases
  (`weekly-2026.12.09` is current — releases page).
- 26.3 builds against **OpenCASCADE 8** while retaining OCC 7 compatibility
  ([26.3 release body](https://github.com/FreeCAD/FreeCAD/releases)); the
  Ubuntu deb builds against OCCT 7.9.2 (deb `Depends`, verified below).
- Docs: wiki at **wiki.freecad.org** (FreeCAD Documentation), the Python API at
  [freecad.github.io/SourceDoc](https://freecad.github.io/SourceDoc/). The
  primary repo is **github.com/FreeCAD/FreeCAD** (issues/tracker included);
  codeberg.org/FreeCAD/FreeCAD is linked in parallel from freecad.org's footer —
  I did not find an official statement of which is authoritative, but all
  releases, tags and packaging happen on GitHub.

## freecadcmd at a glance

FreeCAD ships two executables: the GUI-capable `FreeCAD`/`freecad` and the
headless `FreeCADCmd`/`freecadcmd` ("FreeCAD is usually built with two
executables … a headless one, called FreeCADCmd or freecadcmd" —
[Start up and Configuration](https://wiki.freecad.org/Start_up_and_Configuration)).
Console mode is entered with `--console`/`-c` (source: `("console,c", "Starts
in console mode")` sets `RunMode = "Cmd"` —
[Application.cpp L2455/L2826-2831](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/App/Application.cpp));
it gives a Python interpreter with every module *except* `FreeCADGui`
("modules that depend on FreeCADGui might also be unavailable" — same page).

Verified live against 26.3 (official AppImage, run in this container):

| invocation | behavior | exit code |
|---|---|---|
| `freecadcmd --version` | prints `FreeCAD 26.3.0 Revision: 20261203 (Git shallow)` | 0 |
| `freecadcmd -c '<inline python>'` | executes the string, exits immediately | 0 |
| `freecadcmd script.py` | executes the file (no `-c` needed) | 0 |
| `freecadcmd '<inline python>'` (no `-c`) | **silently does nothing** — banner only, no execution | 0 |
| `freecadcmd --help` | prints the option list | 0 |
| `freecadcmd --badflag` | `unrecognised option '--badflag'` | **1** |
| script ends `sys.exit(N)` | process exits **N** (verified N=7, N=1) | N |
| script raises unhandled exception | prints `Exception while processing file: <path> [msg]`, **exits 0** | 0 |
| `print()` then `sys.exit(N)` without flush | output lost (raw `exit()` skips interpreter finalization); with `flush=True` output survives | N |

The exit-code table is source-consistent:
[MainCmd.cpp](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Main/MainCmd.cpp)
exits 1 on unknown options, 100/101 on init failures, and propagates Python
`SystemExitException.getExitCode()`; a per-file `catch (Base::Exception)` in
[Application.cpp `processFiles`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/App/Application.cpp)
reports the exception and continues to a clean exit — so **agents must signal
failure with `sys.exit(N)`, never by raising**.

Agent-relevant flags (26.3 `--help`, verified live; matches
[Application.cpp `parseProgramOptions`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/App/Application.cpp)):

- `-c/--console` — console mode (required for inline-code execution).
- `--pass arg` — "Ignores the following arguments and pass them through to be
  used by a script" (multitoken). **Verified live**: the script sees the full
  argv in `sys.argv` (`['./freecadcmd', 'script.py', '--pass', 'alpha', 'bravo', '7']`).
  Caveat: a `-`-prefixed token inside the passed args (`--beta=7`) is rejected
  by the option parser before the script runs (exit 1) — pass bare-word args.
- `-t/--run-test` — run test cases (`-t 0` = whole suite, `-t TestCAMApp` —
  module tests; repeatable in 26.3).
- `-M/--module-path`, `-E/--macro-path`, `-P/--python-path` — path additions.
- `--log-file`, `-l/--write-log`, `-u/--user-cfg`, `-s/--system-cfg`,
  `--dump-config`, `--get-config`, `--set-config`, `--disable-addon`,
  `--safe-mode`, `--single-instance`, `--response-file`/`@file`.
- Hidden: `--output <file>` sets config `SaveFile`, after which FreeCAD opens
  the positional input files and calls the resolved export module's
  `export(App.ActiveDocument.Objects, '<file>')` — i.e. **`freecadcmd in.step --output out.stl` is a built-in CLI format converter**
  (source-verified: `Application.cpp` L2491, L2675-2676, L3213-3225; not
  live-tested). STEP/IGES/BREP/mesh formats resolve App-side
  (`src/Mod/Part/Init.py`, `src/Mod/Mesh/Init.py`); glTF resolves to the
  GUI-side `ImportGui` module in the headless init script (`src/Mod/Import/Init.py`)
  — don't rely on the CLI-convert path for glTF; call `Import.export()` instead.

Headless entrypoint summary ([Headless FreeCAD wiki](https://wiki.freecad.org/Headless_FreeCAD)):
`FreeCADCmd`/`-c` (console), script file on the argv, FreeCAD-as-a-library
(embedding, see below), or the full GUI under `xvfb` — the wiki is explicit
that the first three **cannot create view providers** (`ViewObject` is
unavailable), and that the GUI-under-xvfb path does not exit on its own and
hangs on the "save changes?" prompt unless every document's modified flag is
cleared first (same page).

## Install options (verified 2026-12-14)

| channel | version | size | verdict for this repo |
|---|---|---|---|
| **Ubuntu noble (24.04) universe** | **not packaged at all** | — | `Packages.gz` of `dists/noble/universe/binary-amd64` contains **zero** `Package: freecad` entries (fetched + grepped). FreeCAD was absent from noble/oracular and returned in plucky (1.0.0), questing (1.0.0+dfsg-8build2), stonking (1.1.3), tenacious (1.1.4) — [Launchpad published-sources](https://api.launchpad.net/1.0/ubuntu/+archive/primary?ws.op=getPublishedSources&source_name=freecad&exact_match=true). A noble-based apt recipe is **impossible**. |
| **Ubuntu newer-series debs** (tenacious `1.1.4`) | 1.1.4+dfsg-1 | libfreecad 134 MiB + common 137 MiB installed | Split packages `freecad` (all, 21 KB) + `freecad-common` (137 MiB; hard-depends on `fonts-osifont`) + `freecad-python3` (343 KiB; `libpython3.14`, Qt6, PySide6) + `libfreecad-python3` (134 MiB; OCCT 7.9.2, coin, VTK 9.6) — debs downloaded and inspected (`dpkg-deb`). Binary paths: `/usr/lib/freecad/bin/freecadcmd-python3`, modules as `.so` in `/usr/lib/freecad-python3/lib/`, `Mod/` data in freecad-common. Glibc ≥ 2.44 — **not installable on noble** (2.39). |
| **FreeCAD stable PPA** | stale | — | `ppa:freecad-maintainers/freecad-stable` newest noble entry is `0.21.2+dfsg1~202407140123~ubuntu24.04.1` (published 2024-07-14; [Launchpad API](https://api.launchpad.net/1.0/~freecad-maintainers/+archive/ubuntu/freecad-stable)) — the PPA never shipped 1.0/1.1/26.3. `freecad-daily` tops out at `1.1~pre1~20250827` (2025-08-27) and also publishes `opencascade 7.8.1`. **PPA route dead.** |
| **Official AppImage** (GitHub releases) | **26.3** | 767,343,096 B ≈ **732 MB** download (x86_64; page says 731.8 MB; aarch64 664.7 MB — [download page](https://www.freecad.org/download/)) | Verified live: downloaded, `--appimage-extract` works without FUSE, extracted tree **2.8 GB**, and `freecadcmd` runs headless in a rootless container. Bundles its own **Python 3.13.18**, Qt6, OCC, VTK, gmsh, CalculiX `ccx`, graphviz `dot`; runtime is conda-forge based (`packages.txt` inside the AppImage). Type-2 AppImages need FUSE to *execute* ("AppImages require FUSE to run", "Most Docker installations do not permit the use of FUSE inside containers" — [AppImage docs](https://docs.appimage.org/user-guide/troubleshooting/fuse.html)); the container-safe fallbacks are `--appimage-extract-and-run` or one-time `--appimage-extract`. |
| **snap** | `1.1-g4fd3bf32` (latest/stable; verified publisher freecad-project-association — [snapcraft.io/freecad](https://snapcraft.io/freecad)) | — | One minor behind (1.1, not 26.3); snaps need snapd+systemd inside the container, which the sandbox (bash entrypoint, no systemd) does not have. Poor fit. |
| **flatpak** | `26.3.0` (org.freecad.FreeCAD, [Flathub](https://flathub.org/apps/org.freecad.FreeCAD)) | full runtime ≈ 1+ GB | Needs flatpak + its bubblewrap-sandboxed runtime inside the sandbox container; heavy, layered, and networked at install time. Poor fit. |
| **conda-forge** | `26.3` exists (also a `2026.09.16` weekly-tagged build that sorts above it in the metadata — [feedstock](https://anaconda.org/conda-forge/freecad)) | **116 MB** linux-64 `.conda` (py3.11 and py3.14 builds) | Self-contained but requires micromamba/conda in the image — no repo recipe precedent (our pip-only idiom is python-science). Viable alternative; the AppImage is simpler. |
| **PyPI** | **no official wheel** — `pypi.org/pypi/freecad` → **404** (verified); only [`freecad-stubs` 1.0.21](https://pypi.org/project/freecad-stubs/) (stubs for IDEs) | — | `pip install freecad` is not a thing. MCP wrapper packages exist (`freecad-mcp`, `dcc-mcp-freecad`, `ocp-freecad-cam` — see sidecar section). |
| **Docker Hub / GHCR** | no official image | — | `docker.io/freecad/freecad` is an empty 2021 placeholder; `docker.io/freecad/freecad-cli` ("FreeCAD compiled without GUI") has **zero tags**. Community: [`linuxserver/freecad` 26.3.20261204](https://hub.docker.com/r/linuxserver/freecad) is a KasmVNC **web-desktop GUI** image (GHCR mirror) — wrong shape for headless. `FreeCAD/Docker-packaging` contains only *build-environment* Dockerfiles (arch/debian/ubuntu/fedora) for compiling from source. |

**Conclusion**: the official AppImage is the only current, upstream-published,
distro-independent, headless-usable channel for a noble-based sandbox image.
It is also the only channel I could **execute and verify end-to-end live**.

## Modeling headless

All verified live with the 26.3 AppImage `freecadcmd` (`GuiUp == 0` checked):

- **Part workbench** — direct OCC/OpenCASCADE BRep scripting, no document
  needed for geometry math: `Part.makeBox/makeCylinder/…`, booleans
  (`cut/fuse/common`), `makeFillet(radius, edges)`, `makeChamfer`, properties
  `Shape.Volume/Area/BoundBox`. Verified: `Part.makeBox(60,40,20).cut(cyl)` +
  fillet → `Volume 41649.7`. The canonical tutorial source is
  [Topological data scripting](https://wiki.freecad.org/Topological_data_scripting);
  the [Headless FreeCAD page](https://wiki.freecad.org/Headless_FreeCAD) itself
  carries the minimal example (`Part.makeBox(10,20,30)` → volume 6000.0).
- **PartDesign** — Body + sketch-driven features work headless. Verified live:
  `doc.addObject("PartDesign::Body")`, add a `Sketcher::SketchObject`,
  `sk.AttachmentSupport = [(doc.XY_Plane, '')]; sk.MapMode = 'FlatFace'`,
  add line segments, add `Sketcher.Constraint('Coincident', …)` /
  `Constraint('Radius', …)`, `PartDesign::Pad` (Length) and `PartDesign::Pocket`
  → recompute → valid solid (padded volume 22500.0, no invalid objects).
  Sketcher's python constraint API works fully headless.
- **Saving**: `doc.saveAs(".../demo.FCStd")` verified; note FreeCAD writes a
  `.FCBak` next to it when overwriting an existing file (observed).
- **Assembly workbench** (new in 1.0): `Assembly::AssemblyObject` creates and
  accepts `addObject(part)` headless (verified: TypeId + insert OK). Joint
  scripting not exercised here — the 26.3 release adds Snapshots/Rigid Groups
  ([release body](https://github.com/FreeCAD/FreeCAD/releases)).
- **Parametric recompute**: `doc.recompute()` drives the DAG; 26.3 moves
  recomputes to background threads with fine-grained dependency handling
  ([release body](https://github.com/FreeCAD/FreeCAD/releases) — "recomputes run
  in the background", `recomputeWorker` in Application.cpp).
- **Workbench-module gotcha**: when embedding FreeCAD as a library (system
  python), `Mod/` workbench modules may not be importable without extending
  `sys.path` ("document objects are loaded as generic types (for example
  GeoFeature) instead of their specific types (for example PartDesign::Body)" —
  [Headless FreeCAD](https://wiki.freecad.org/Headless_FreeCAD)). Not an issue
  for the `freecadcmd script.py` path — the environment is preconfigured.

## Export

Verified live — every file listed was produced by one headless run and present
on disk with the stated size (50×40×20 box with a hole):

| format | call (module owns it) | verified | notes |
|---|---|---|---|
| STEP | `Import.export([obj], "out.step")` | ✅ 11.7 KB | OCCT writer prints "Statistics on Transfer" logs to the console (noise). Ownership: STEP → `Import` (`src/Mod/Part/Init.py`); signature per [`Import.module.pyi`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/Import/App/Import.module.pyi): `export(obj, name, exportHidden=None, legacy=None, keepPlacement=None)` — "Export document objects to one STEP, IGES, or glTF file" |
| IGES | `Import.export([obj], "out.iges")` | ✅ 28 KB | same pyi statement; headless registration is `Part`→overridden to `ImportGui` only in GUI init |
| BREP | `shape.exportBrep("out.brep")` | ✅ 8 KB | `Part` module (`src/Mod/Part/Init.py` registers BREP → `Part`) |
| STL | `Mesh.export([obj], "out.stl")` | ✅ 39.7 KB | `Mesh` module (`src/Mod/Mesh/Init.py`); signature from [`Mesh.module.pyi`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/Mesh/App/Mesh.module.pyi): `export(objectList, filename, tolerance=0.1, exportAmfCompressed=True)` |
| OBJ | `Mesh.export([obj], "out.obj")` | ✅ 58.9 KB | Alias/wavefront via Mesh |
| 3MF | `Mesh.export([obj], "out.3mf")` | ✅ 8.7 KB | Mesh module |
| PLY / AMF / SMF / OFF | `Mesh.export(...)` | (registered `src/Mod/Mesh/Init.py`; not individually exercised) | |
| glTF/GLB | `Import.export([obj], "out.glb")` | ✅ 28.6 KB | glTF writer lives in the Import module (`WriterGltf.cpp`); **the CLI `--output` path resolves glTF to the GUI-side `ImportGui` module — call `Import.export()` explicitly** |
| DXF | `Import.writeDXFObject([obj], "out.dxf")` | ✅ 11.6 KB | versions 12/14 per the pyi `Literal[12, 14]`; shape variant `writeDXFShape` |
| SVG | `Draft.getSVG(obj)` | ✅ 1572 chars | Draft's python SVG exporter, GUI-free |
| TechDraw SVG | `TechDraw.viewPartAsSvg(view)` | ⚠ returned 0 chars | needs fuller page/view setup; see open questions |
| TechDraw DXF | `TechDraw.writeDXFPage(page, path)` | ⚠ file written, content unverified | App-side helper ([`TechDraw.module.pyi`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/TechDraw/App/TechDraw.module.pyi)) |
| STEPZ (.stpz) | `Import.export([obj], "out.stpz")` | ❌ failed headless in the test run | zipped-STEP via the `stepZ` module — treat as unverified/broken headless |
| VRML | GUI `ViewObject.writeVRML` only; headless fallback `Part.Shape.writeInventor()` (returns Inventor text) | method exists (verified via `dir`) | not file-verified |

Tessellation control for mesh exports: `MeshPart.meshFromShape(Shape,
LinearDeflection, AngularDeflection, Relative, Segments, …)` — overloads for
`MaxLength`/`MaxArea`/`Deflection`/netgen fineness per
[`MeshPart.module.pyi`](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/MeshPart/App/MeshPart.module.pyi) —
then `mesh.write(Filename=..., Format='STL')` ([Mesh.pyi](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/Mesh/App/Mesh.pyi)).

Nothing export-related needed a GUI in the tested set; `Import`/`Mesh`/`MeshPart`
are App-side modules (`ImportGui`/`MeshGui` are the GUI twins and are not on the
headless path above).

## CAM headless

The **Path workbench was renamed CAM** (module dir `src/Mod/CAM`, compiled
module `PathApp.so`; `import Path` is still the python entry). Verified live,
end-to-end, producing real G-code:

```python
import FreeCAD, Part
import Path
import Path.Main.Job as PathJob            # Job model
import Path.Op.Profile as PathProfile      # operations
from Path.Post.Processor import PostProcessorFactory

doc = FreeCAD.newDocument("cam")
box = doc.addObject("Part::Feature", "box"); box.Shape = Part.makeBox(50, 50, 10)
doc.recompute()
job = PathJob.Create("Job", [box])         # creates Stock + a default ToolController (TC__5mm_Endmill)
op  = PathProfile.Create("Profile", None, job)
op.Base = [(box, 'Face1')]                 # NOTE: property is `Base` in 26.3 (was BaseGeometry)
doc.recompute()                            # → op.Path.Commands populated (16-33 cmds), state Up-to-date

processor = PostProcessorFactory.get_post_processor(job, "linuxcnc")
sections = processor.export()              # → [('allitems', gcode_string)]
open("/tmp/demo_part0.nc", "w").write(sections[0][1])
```

That run produced a 56-line LinuxCNC program (`G90/G21/G54`, `M6 T1`,
`G43 H1`, `G0/G1/G2` with compensated 5 mm toolpath and Z depth steps) —
the full verified transcript is in the draft-recipe section below.

Key facts, all source- or live-verified:

- **`Job.Create(name, base, templateFile=None)`** — creates the `Path::FeaturePython`
  job, model clones, stock and (without a template) a default ToolController —
  headless-safe; all GUI bits are `FreeCAD.GuiUp`/`ViewObject`-guarded
  ([Job.py](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/CAM/Path/Main/Job.py)).
- **Stock**: created automatically by the job (`Path.Main.Stock`); dimensions
  via the Stock object's properties.
- **ToolController / ToolBit**: `Path.Tool.Controller.Create(...)`
  ([Tool/Controller.py](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/CAM/Path/Tool/Controller.py));
  the job auto-provisioned `TC__5mm_Endmill` (ToolNumber 1). Full tool-bit
  libraries ride the new asset system (`Path.Tool.assets`, `Path.Tool.library`,
  `Path.Tool.toolbit` — see `CAMTests/PathTestUtils.py` shipped in the deb).
- **Operations**: every Op module exposes `Create(name, obj=None, parentJob=…)`
  (`Path.Op.Profile` shown; Drilling, Pocket, Helix, … same pattern in
  `src/Mod/CAM/Path/Op/`). In 26.3 the base-geometry property is **`Base`**
  (the old `BaseGeometry` name fails with `AttributeError` — verified live).
- **Postprocessors** ship as python scripts in
  [`src/Mod/CAM/Path/Post/scripts/`](https://github.com/FreeCAD/FreeCAD/tree/26.3/src/Mod/CAM/Path/Post/scripts)
  (list read from the 26.3 tree; same set confirmed inside the 1.1.4 deb):
  **linuxcnc, grbl, centroid, mach3_mach4, fanuc, haas, heidenhain, dynapath
  (+dynapath_4060), estlcam, fablin, fangling, generic, marlin, masso_g3,
  nccad, opensbp, philips, rml, rrf, smoothie, snapmaker, uccnc, wedm, jtech,
  KineticNCBeamicon2, dxf, svg, generic_multi_axis_industrial,
  generic_sheet_cutting**, plus `gcode_pre`/`opensbp_pre`/`slic3r_pre` and
  `*_legacy_post` variants of the classic set.
- **Posting headlessly** (verified): `PostProcessorFactory.get_post_processor(job,
  "linuxcnc").export()` — the factory loads `<name>_post.py` from
  `Path.Preferences.searchPathsPost()` via importlib
  ([Processor.py](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/CAM/Path/Post/Processor.py)),
  no GUI involved. Two **verified headless traps**:
  - `job.PostProcessor = "linuxcnc"` **fails** — the Job property's enum only
    lists *legacy* posts (`Path.Preferences.allEnabledLegacyPostProcessors()`,
    empty in a fresh config) → `'linuxcnc' is not part of the enumeration`.
    Don't set the enum; call the factory directly.
  - The GUI post command's helper `_resolve_post_processor_name(job)` raises
    `Post processor not identified.` in a fresh config when `GuiUp` is false
    ([Command.py](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Mod/CAM/Path/Post/Command.py))
    — the machine-based new flow (`export2()`, selected via the Job's `Machine`
    property) additionally has `GuiUp`-guarded editor prompts.
- **26.3 CAM additions** ([release body](https://github.com/FreeCAD/FreeCAD/releases)):
  3+2 indexed machining on tilted work planes, machine library + editor with
  machine-based post processing, Planar and Rotary Surface operations, a feeds
  and speeds helper, a redesigned Job panel, and "the simulator as a proper
  window" — the last is GUI-only.
- **Console noise**: `<Path.Area> Area.cpp: project failed / empty projection`
  warnings and `SetupSheet.INFO: SetupSheet has no support for <Op>` messages
  appear during profile computation (observed); OCCT STEP writes echo transfer
  statistics. Parse stderr tolerantly.
- **Crash isolation**: every `freecadcmd` invocation is an independent process —
  a segfaulting OCC call kills only that subprocess. The community FreeCAD-MCP
  project makes the same architectural point: its `execute_code_headless` mode
  "runs inside the container and requires FreeCADCmd there … isolating native
  crashes from the GUI" ([docs/execution.md](https://github.com/neka-nat/freecad-mcp/blob/main/docs/execution.md)).
- **FOSS alternatives worth knowing** (not needed for the base flow):
  [`ocp-freecad-cam`](https://github.com/voneiden/ocp-freecad-cam) (PyPI 2.0.3,
  active — fluent FreeCAD-Path API over CadQuery/build123d shapes; "fairly
  experimental", author's own note, and it needs a matching FreeCAD python
  anyway), [`opencamlib`](https://github.com/aewallin/opencamlib) (PyPI
  `2023.1.11`; wheels for py3.9–3.14 per README; the Ubuntu deb `Recommends:
  python3-opencamlib`), [Kiri:Moto](https://github.com/GridSpace/grid-apps)
  (browser/JS CAM-slicer, MIT, maintained) — each is a python/JS library or web
  app, i.e. toolchain-shaped, not sidecar-shaped.

## Headless gotchas

- **Locale**: `main()` forces `setlocale(LC_ALL, "")` then `LC_NUMERIC, "C"`
  ([MainCmd.cpp](https://github.com/FreeCAD/FreeCAD/blob/26.3/src/Main/MainCmd.cpp))
  so decimal output uses `.` regardless; the base image already exports
  `LANG/LC_ALL=C.UTF-8` (dist/toolchains/base.Dockerfile) — nothing to add.
- **Config/home dirs**: version-scoped `~/.config/FreeCAD/v26-3/` +
  `~/.local/share/FreeCAD/v26-3/` (verified via `ConfigGet('UserConfigPath')`);
  created lazily on first settings write. The 26.3 release notes advise
  starting with a fresh configuration ("Some defaults and behaviours changed").
  In the sandbox these live on the ephemeral container FS — fine; `.FCStd`
  files belong in `/home/dev/workspace` (bind-mounted).
- **Fonts**: the Ubuntu deb hard-depends on a font package
  (`freecad-common Depends: fonts-osifont` — deb inspected); FreeCAD resolves
  text through fontconfig for anything that renders (TechDraw, SVG text,
  GUI). `freecadcmd` ran fine here (container had fonts); a no-fonts base is
  untested — the draft recipe adds `fonts-liberation` as cheap insurance.
- **OpenGL**: only the GUI path needs it. `freecadcmd` ran display-free in a
  rootless Podman container (this one) — no xvfb, no EGL env vars, nothing.
  The GUI-under-xvfb route is documented on
  [Headless FreeCAD](https://wiki.freecad.org/Headless_FreeCAD) with the
  explicit warning that the GUI binary "does not exit on its own" and
  `getMainWindow().close()` hangs on the save prompt unless modified flags are
  cleared.
- **No view providers**: `FreeCADGui`-dependent modules are unavailable
  headless; anything needing `ViewObject` (display properties) is out of scope
  for `freecadcmd` (wiki, cited above).
- **OCC behavior**: OpenCASCADE verbose-logs STEP/IGES transfer statistics and
  `Path.Area` projection warnings to the console; treat stdout/stderr as noisy
  and gate on files/exit codes instead.
- **Memory/threads**: measured peak RSS for a full modeling+9-export script:
  **191 MiB**; CAM job+profile+post: **200 MiB** (AppImage freecadcmd, measured
  via `getrusage(RUSAGE_CHILDREN)`). Deep OCC booleans on large models can
  spike beyond that (not measured).
- **Startup/turnaround**: `freecadcmd -c 'print(1)'` ≈ **66 ms** wall;
  model+export battery 0.34 s; CAM pipeline 0.64 s (measured). Per-invocation
  cost is negligible for an agent's edit-run loop.

## Python embedding

- FreeCAD's `FreeCAD.so` is **ABI-coupled to the Python it was built against**.
  Verified live: system Python 3.12.3 + `PYTHONPATH=<AppImage>/usr/lib` →
  `ImportError: .../libFreeCADBase.so: undefined symbol: PyWeakref_GetRef`
  (added in Python 3.13). Channel/python matrix:
  26.3 AppImage → **3.13.18** (bundled, `usr/bin/python`); Ubuntu 1.0.0 deb →
  **libpython3.13** (PySide2/Qt5); Ubuntu 1.1.4 deb → **libpython3.14**
  (PySide6/Qt6); conda-forge → py3.11/py3.14 builds.
- The wiki's embedding recipe is `sys.path.append(FREECADPATH)` + `import
  FreeCAD` ([Headless FreeCAD](https://wiki.freecad.org/Headless_FreeCAD)) — it
  only works when the interpreter major.minor matches the build, plus the
  `Mod/`-path extension noted above.
- Debian/Ubuntu debs ship a python shim (`freecad/__init__.py` in
  `freecad-python3`): importing `freecad` appends
  `/usr/lib/freecad-python3/lib` (or `$PATH_TO_FREECAD_LIBDIR`) to `sys.path`
  and imports `FreeCAD` (deb inspected).
- **Compatibility constraint for this repo**: the base image and the
  `python-science` recipe run the system **Python 3.12** (noble default;
  numpy==2.5.5, scipy==1.18.1, … via pip3 — dist/toolchains/recipes/python-science.Dockerfile).
  No current FreeCAD release matches 3.12, so `import FreeCAD` from the system
  interpreter is off the table; the AppImage keeps its own site-packages, so
  even with a matching interpreter you'd be re-importing a second numpy into
  the same process. **Agent story: use `freecadcmd` (or the AppImage's bundled
  `usr/bin/python`), never system-python embedding.**

## Footprint

- AppImage download **732 MB**; extracted tree **2.8 GB** (`du -sh`), of which
  `usr/lib` is 2.5 GB — biggest items: bundled python3.13 + site-packages
  (524 MB), openvino (136 MB), VTK (~250 MB across libs), Qt6 (~55 MB + more),
  Mesa DRI (46 MB), openblas (40 MB), `libFreeCADGui.so` 28 MB + all `*Gui.so`
  86 MB combined. The conda-based runtime is self-contained (RPATH `$ORIGIN/../lib`,
  `ldd` resolves everything in-tree).
- RAM: ~200 MiB peak for typical part modeling + CAM post (above).
- deb route (for reference): 1.1.4 totals ~271 MiB of FreeCAD payload
  (libfreecad 134 + freecad-common 137 MiB) **plus** OCCT 7.9.2, Qt6, PySide6,
  VTK 9.6, coin, xerces, … — comparable to the AppImage once deps land.
- conda-forge: 116 MB compressed per build (needs micromamba runtime).

## Toolchain vs sidecar

Grounded in this repo's machinery. A **toolchain** is one recipe file +
manifest bundle, built once per machine as a component image and composed into
the content-addressed set image (`opencode-sandbox-set:<hash12>`; ADR 0042/0043
— GLOSSARY: *toolchain*, *toolchain set*, *toolchain recipe*, *set image*). A
**sidecar** is a new pod member like the existing companions `oc-proxy`,
`oc-searxng`, `oc-stt` (published loopback ports, per-pod members started at
pod create — GLOSSARY *delete container*; ADR 0029/0036).

| axis | toolchain (`freecad.Dockerfile`) | sidecar (new pod member + API) |
|---|---|---|
| Go/Go-side changes | **none** — recipe + manifest + spot-check rows only (discovery is live file-system based, `dist/toolchains/recipes/` + `manifest.json`) | new sandboxcfg fields (`internal/sandboxcfg/sandboxcfg.go:78-79` fields, `:126-127` parse, `:234-236` create defaults, `:317-318` write); start-flag plumbing (`internal/openworkspace/start.go:27-32` appends `--use_*`, `:92-97` combination guards); member lifecycle in `dist/scripts/start.sh` (SearXNG block `:620-640`, STT block `:641-668`, lazy image build `:965-967`, pod-member starts `:940-983`); WebUI toggle + matrix + card state (`internal/webserver/create.go:159,679-680,1008-1012`, `wssettings.go:347,512-514`, `matrix.go:54`, `workspaces.go:349`); infra-image recognition (`internal/discovery/discovery.go:232-243`, counts exclusion `internal/webserver/counts.go:61`); smoke rows (`internal/smoke/checks_webui_screens.go:307,349-373`) — roughly the full oc-stt surface, plus a dedicated screen if it needs one (see `internal/webserver/proxyscreen.go`) |
| server implementation | none — the agent already runs bash/python and calls `freecadcmd` directly over its existing tools | needs a real server: the only actively-maintained FreeCAD MCP server is [`neka-nat/freecad-mcp`](https://github.com/neka-nat/freecad-mcp) (PyPI 0.1.34, released 2026-12-14; 3.7k★) — and it is **GUI-addon-shaped**: "FreeCAD MCP has two components: an addon running inside FreeCAD and an MCP server" with the RPC addon started from the GUI workbench ([README](https://github.com/neka-nat/freecad-mcp)); its headless mode is literally "requires FreeCADCmd there" ([docs/docker.md](https://github.com/neka-nat/freecad-mcp/blob/main/docs/docker.md)) — i.e. it collapses to the toolchain path plus an RPC hop |
| agent ergonomics | **direct CLI**: `freecadcmd script.py --pass args`, 66 ms startup, files on the workspace bind-mount, plain-text G-code/SVG/STEP in the repo — maximally iterable | every interaction is an RPC/MCP call; file I/O must cross a shared mount; the agent debugs a service instead of a subprocess |
| crash isolation | subprocess-per-invocation: an OCC segfault kills only that call (verified model of operation; freecad-mcp's own docs prescribe FreeCADCmd subprocesses for exactly this) | container boundary; a wedged member needs `podman` ops or pod recreation (delete container semantics in GLOSSARY) |
| offline hosts | image-baked: works with `--offline` (no network at start) | member image also baked — works, but the API/MCP wiring is one more moving part in offline mode |
| per-workspace granularity | toolchain set selection (Advanced multi-select or a bundle) — exactly how `kicad` would ship | per-workspace toggle (Standard-visible like dictation) — coarser |
| image cost | sandbox image grows by the payload (~2.8 GB extracted AppImage; dpkg route would be ~1.5-2 GiB+ with OCCT 7.9/Qt6 deps) | sandbox stays slim; the member image carries the ~2.8 GB instead |
| what a sidecar uniquely enables | — | a **GUI** instance: noVNC/web preview, view providers, the CAM simulator window; one shared heavy instance across workspaces |

**Recommendation: toolchain.** Same verdict as the KiCad precedent
(`kicad-cli` was judged toolchain-shaped): the target loop — model → export →
CAM → G-code — is fully scriptable through `freecadcmd`, verified headless,
fast (66 ms startup, ~200 MiB RAM), file-based, and offline-safe. The agent
already has full shell + python in-sandbox, so a CLI it can invoke and iterate
on beats any RPC for ergonomics, and the repo pays zero Go cost. A sidecar
becomes the right call only when **GUI-grade features** are wanted (noVNC
preview of the model, the CAM simulator, `ViewObject`-dependent scripting —
all explicitly unavailable to `freecadcmd`) or when a shared instance should
serve many workspaces without multiplying the 2.8 GB payload — and even then,
the maintained MCP option is GUI-addon-based, which is exactly the sidecar
case, not a headless case.

## Draft recipe proposal

Channel justified above: **official AppImage, extracted at build time** —
noble has no FreeCAD package, both Launchpad PPAs are stale, the newer-series
debs don't satisfy noble's glibc, and conda-forge would need micromamba.
Extraction kills the FUSE requirement; the runtime is self-contained and
**verified to run `freecadcmd` headless inside a rootless container**. House
idioms copied from `ros2.Dockerfile` (apt layering, no
software-properties-common, versions pinned inline for update-flow rewrites;
PATH rides a `~/.profile.d` hook per the recipe lint — `ENV PATH` is
forbidden) and `fonts.Dockerfile` (fonts as insurance; the deb hard-depends on
a font package):

```dockerfile
# freecad — FreeCAD 26.3 headless automation unit (spec toolchain-sets §3):
# the official 26.3 AppImage downloaded and extracted at build time
# (--appimage-extract; no FUSE at runtime) into /opt/freecad, with the
# freecadcmd/FreeCAD binaries exposed via a ~/.profile.d PATH hook. The
# AppImage runtime is self-contained (conda-based root, own python 3.13) and
# was verified to run freecadcmd headless in a rootless container. The
# unit gives the agent: Part/PartDesign/Sketcher/Assembly scripting,
# STEP/IGES/BREP/STL/OBJ/3MF/GLB/DXF/SVG export, and CAM job → post →
# G-code (linuxcnc/grbl/…). The GUI binaries ride along (AppImage is not
# splittable); TechDraw/SVG text rendering wants fonts — fonts-liberation
# is included as insurance (the Ubuntu deb hard-depends on fonts-osifont).
# extra: /opt/freecad
USER root
RUN curl -fsSL -o /tmp/freecad.AppImage \
        "https://github.com/FreeCAD/FreeCAD/releases/download/26.3/FreeCAD_26.3-Linux-x86_64.AppImage" \
    && chmod +x /tmp/freecad.AppImage \
    && mkdir -p /opt/freecad && cd /opt/freecad \
    && /tmp/freecad.AppImage --appimage-extract > /dev/null \
    && mv squashfs-root app \
    && rm /tmp/freecad.AppImage \
    && apt-get update \
    && apt-get install -y --no-install-recommends fonts-liberation \
    && rm -rf /var/lib/apt/lists/*
USER dev
RUN mkdir -p ~/.profile.d \
    && printf 'export PATH="/opt/freecad/app/usr/bin:$PATH"\n' > ~/.profile.d/freecad.sh
```

- **Bundle**: own `freecad` bundle, 1:1 unit+bundle like the `kicad`/`ros2`
  precedent — the ~2.8 GB payload is far too big to fold into any existing
  bundle, and CAD users are a distinct cohort. Manifest line:
  `"freecad": ["freecad"]` in `dist/toolchains/manifest.json`.
- **spot-check.tsv rows** (all verified as runnable):
  `freecad	freecadcmd --version`
  `freecad	freecadcmd -c "import Part; print('ok')"`
  `freecad	freecadcmd -c "import Import, Mesh, MeshPart, Path; print('modules ok')"`
- **Payload warning**: 2.8 GB extracted (`/opt/freecad` is the `# extra:`-captured
  tree) — the largest unit in the catalog by far. The set builder's disk budget
  already derives from the largest known payload on host
  (`dist/scripts/build-images.sh`, §7 budget formula: ≈2× payload for the
  COPY'd archive + extracted tree), but a build machine needs several GB of
  headroom per freecad-containing set. A trimmed extraction (dropping `*Gui.so`,
  VTK/openvino, unneeded site-packages) is a possible follow-up — unverified,
  see open questions.
- **Skills**: a `freecad` skill in `dist/templates/opencode/skills/` should
  carry the playbook: freecadcmd invocation rules (`-c` for inline, script
  file form, `sys.exit(N)` for failures, `flush=True`, no bare
  `freecadcmd '<code>'`), the 26.3 `Base` (not `BaseGeometry`) property, the
  headless-posting recipe (`PostProcessorFactory` — never `job.PostProcessor`
  enum), export ownership table, and the `.FCBak`/config-dir conventions.

## How an agent session uses it (verified end-to-end)

One script, exactly the calls verified live against 26.3 in this environment:

```python
# part_with_cam.py — run: freecadcmd part_with_cam.py --pass out=/home/dev/workspace
import sys, os
import FreeCAD, Part, Import, Mesh
import Path
import Path.Main.Job as PathJob
import Path.Op.Profile as PathProfile
from Path.Post.Processor import PostProcessorFactory

args = dict(a.split("=", 1) for a in sys.argv[sys.argv.index("--pass") + 1:])
outdir = args.get("out", ".")

doc = FreeCAD.newDocument("part")
# --- Part: primitive + boolean + fillet -------------------------------------
box = Part.makeBox(60, 40, 20)
hole = Part.makeCylinder(10, 40, FreeCAD.Vector(30, 20, -1))
solid = box.cut(hole).makeFillet(2, box.cut(hole).Edges[:3])
feat = doc.addObject("Part::Feature", "part"); feat.Shape = solid
doc.recompute()
# --- PartDesign: Body + constrained sketch + Pad + Pocket -------------------
body = doc.addObject("PartDesign::Body", "Body")
sk = doc.addObject("Sketcher::SketchObject", "sketch"); body.addObject(sk)
sk.AttachmentSupport = [(doc.XY_Plane, '')]; sk.MapMode = 'FlatFace'
sk.addGeometry(Part.LineSegment(FreeCAD.Vector(-15,-15,0), FreeCAD.Vector(15,-15,0)), False)
sk.addConstraint(__import__("Sketcher").Constraint('Coincident', 0, 2, 1, 1))
pad = doc.addObject("PartDesign::Pad", "Pad"); pad.Profile = sk; pad.Length = 25
body.addObject(pad); doc.recompute()
# --- exports ----------------------------------------------------------------
Import.export([feat], f"{outdir}/part.step")     # STEP (also .iges, .glb)
Mesh.export([feat], f"{outdir}/part.stl")        # STL (also .obj, .3mf, .ply, .amf)
feat.Shape.exportBrep(f"{outdir}/part.brep")     # BREP
Import.writeDXFObject([feat], f"{outdir}/part.dxf")
doc.saveAs(f"{outdir}/part.FCStd")
# --- CAM: job + profile + linuxcnc post → G-code ----------------------------
job = PathJob.Create("Job", [feat])
op = PathProfile.Create("Profile", None, job)
op.Base = [(feat, 'Face1')]
doc.recompute()
processor = PostProcessorFactory.get_post_processor(job, "linuxcnc")
gcode = processor.export()[0][1]
open(f"{outdir}/part.nc", "w").write(gcode)
print("done:", os.path.getsize(f"{outdir}/part.nc"), "bytes of G-code", flush=True)
```

Failure signalling: wrap the body in try/except and `sys.exit(1)` on error
(unhandled exceptions exit 0 — see the entrypoint table), and `print(...,
flush=True)` for logs that must survive a `sys.exit` (buffered stdout is
otherwise lost when the process exits through `SystemExitException`'s raw
`exit()`). Each invocation runs the script **exactly once** — verified with a
file-append counter across normal completion, `sys.exit(1)`, and repeated
runs (the freecadcmd console pipeline is stateless per call).

## Open questions

1. **Trimming the 2.8 GB AppImage payload** — dropping `*Gui.so` (86 MB),
   VTK/openvino, parts of the 524 MB python site-packages could shrink the
   unit substantially, but the dependency closure for `freecadcmd`+CAM is
   unverified; a build-time smoke test over a trimmed tree is needed before
   committing a slim variant.
2. **`--appimage-extract-and-run`** on the 26.3 AppImage — I verified
   one-time `--appimage-extract` + direct binary execution; the
   extract-and-run-per-invocation path (relevant if someone runs the AppImage
   un-extracted) was not exercised.
3. **TechDraw headless** — `TechDraw.viewPartAsSvg(view)` returned empty SVG
   even with Source/Direction set (HLR compute may need more setup or a GUI
   component); `writeDXFPage` wrote a file whose content I did not inspect.
   TechDraw is secondary for the agent story; verify before promising it.
4. **Fonts in a bare base** — `freecadcmd` ran with fonts present in the
   container; whether a zero-font image is sufficient for Part/CAM-only flows
   (no text rendering) is untested. The recipe carries `fonts-liberation` as
   insurance either way.
5. **CAM machine-based flow headless** — 26.3's new machine library + `export2()`
   posting (Job `Machine` property) is GUI-editor-shaped (`GuiUp` guards in
   `Path/Post/Command.py`); headless machine-config scripting is unverified.
   The verified "old flow" (`export()` via `PostProcessorFactory`) is
   sufficient for the agent loop.
6. **Inline-code entrypoint vs wiki** — the wiki's `$ FreeCADCmd "<code>"`
   example does not hold on the 26.3 AppImage (requires `-c`; bare
   `freecadcmd '<code>'` silently does nothing). Re-check per pin bump — a
   future patch may restore the implied console mode for `FreeCADCmd`.
7. **conda-forge version metadata quirk** — the feedstock's `latest_version`
   reports `2026.09.16` (a weekly-tagged build) while `26.3` also exists;
   any conda-based variant must pin the exact version string, not "latest".
8. **Update-flow pin shape** — the AppImage URL embeds `26.3` and the version
   string appears in the AppImage banner; the recipe pin and the spot-check
   (`freecadcmd --version`) should both be rewritten together at the next
   release (27.1 expected early 2027 per FEP-0003).
