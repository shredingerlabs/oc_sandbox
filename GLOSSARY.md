# oc-sandbox

A container manager that runs OpenCode inside per-workspace sandboxes, managed end-to-end through its WebUI.

## Language

### Workspace & registry

**workspace**:
The unit oc-sandbox manages for a user: a registered folder (the workspace root) holding its content, configuration, and container fleet; the central domain noun of this project.
_Avoid_: project (the pre-rename noun; survives only until the one-time migration and in the archival record), project folder, project root (say workspace root), app, instance, sandbox (oc-sandbox is the whole tool, not one workspace), container (a workspace is not its container), repo (a repo is a git source/folder inside a workspace — a single repo sits at the `workspace/` content-dir root today, and the future multi-repo workspace puts further repos in `workspace/` subfolders; not every workspace contains code or a repo).

**workspace source**:
Where a new workspace's code comes from: "Blank Workspace" (wizard-created scaffolding) or "From Repo" (clone existing repo via URL, in-container clone during first-run setup; the data values stay `empty`/`cloned`).
_Avoid_: project source (the pre-rename term), import repo, repo migration, connect repo.

**workspace kind**:
What a workspace is for, chosen by the New Workspace wizard's Agent row (identical for both workspace sources): `code` (default, standard agent rules), `chat` — the "Chat Agent (NO_CODE)" option for a non-code workspace that behaves like plain AI chat — or `pkm` — the "PKM (Personal Knowledge Wiki)" option, which additionally pins its toolchain set (base-only) and seeds the PKM templates (see pkm bundle, ADR 0027). Decided and recorded once at creation (`workspace_kind` in sandbox_config.json, absent reads as code); never re-applied or offered in the revisit sequence — later changes are a hand edit of `.opencode_config/AGENTS.md`. Only `code` workspaces run the first-run skills setup; `chat` and `pkm` skip it (see first-run setup, ADR 0041).
_Avoid_: project kind (the pre-rename term), nocode workspace, agent template, NO_CODE workspace.

**OKF (Open Knowledge Format)**:
The format the PKM wiki follows (`wiki/` in a pkm-kind workspace is an OKF v0.3 bundle, ADR 0040): Markdown files with YAML frontmatter, `type` as the required concept key, bundle metadata (`okf_version`, `title`, `description`) in `wiki/index.md`, date-grouped `wiki/log.md`, provenance via `sources` entries (`{id, resource, title, author, last_modified}`) with `[^id]` claim footnotes, trust via `generated`/`verified`, lifecycle via `status`/`superseded_by`/`stale_after`. PKM-private frontmatter keys carry the `x-pkm-` prefix; standard Markdown links replace wikilinks because OKF consumers only resolve those as graph edges.
_Avoid_: wiki format, Obsidian schema, OKF certification (the format has none).

**repo URL**:
The git remote URL recorded at workspace creation for a `cloned` workspace; stored in sandbox_config.json and the workspace registry, and used to derive git tracking and re-check repo reachability.
_Avoid_: repo link, clone URL (ambiguous with the act of cloning).

**in-container clone**:
Cloning the repo URL inside the workspace container during first-run setup, after container start and before CBM configuration, using the container-side VCS credentials; chosen so host machines need no git/SSH setup.
_Avoid_: host clone, URL import.

**workspace import**:
WebUI flow (Settings → Import Workspace) that registers an existing folder as a workspace *only when it is a sandbox workspace root* (valid `sandbox_config.json` plus a `workspace/` git worktree; missing infra directories like `.cbm_cache` are no obstacle — start.sh re-creates them at every container start); a summary screen confirms it and only the registry changes. Non-matching, legacy-layout (`project/`, pre-migration roots — see the migration plan), or broken-config folders are never migrated/copied — the flow shows an informational prompt and offers a jump into the New Workspace wizard, where code comes in via the ordinary new-workspace sources. An already-registered path hits the registered guard regardless of its folder's state. There is no "import" workspace source; `workspace/` content of a matching root is left untouched.
_Avoid_: project import (the pre-rename term), folder migration, import repo.

**git init heal**:
Host-side `git init` performed at container start when `workspace/` has no `.git`, guaranteeing OpenCode-Web always finds a worktree; skipped for workspaces whose workspace source is `cloned`.

**workspaces.json**:
Global workspace registry stored in `$HOME/.config/oc-sandbox/` with workspace metadata including names, paths, container states, and last-used timestamps for ordering. Pre-rename name `projects.json` (top key `projects`) is migrated one-time.
_Avoid_: projects.json (the pre-rename filename), project registry.

**first-run setup**:
Automated container initialization including in-container full clone for cloned workspaces, then CBM configuration and — for `code` workspaces — skills setup, tracked via `setup_clone_complete`, `setup_cbm_complete`, and `setup_skills_complete` flags in sandbox_config.json, offering granular recovery for partial failures (the machine's Retry / Change URL / Exit; the WebUI renders them as the card's Run setup row and, while a session is pending, Cancel setup). `chat` and `pkm` workspaces skip the skills setup entirely: their setup completes after CBM with `setup_skills_complete` legitimately still false (ADR 0041).

**setup-complete marker**:
Boolean flag in sandbox_config.json tracking whether first-run setup has been completed for a workspace — the sole completion authority, whatever the kind: on `chat`/`pkm` workspaces it flips after CBM without the skills setup (ADR 0041), so `setup_skills_complete` may read false on a setup-complete workspace.

**workspace display name**:
Unique user-facing name for a registered workspace, used in WebUI menus and registry selection.

**setup recovery**:
Explicit retry path for incomplete first-run setup while preserving setup-complete as false until every planned stage has succeeded — CBM always, plus the skills setup on `code` workspaces only (ADR 0041).

**retry flow**:
Error recovery pattern where users who choose "Retry" after a failure remain in the recovery loop even if intermediate steps (like settings adjustment) fail. Failures show context-aware error messages and return to the retry menu, except for explicit user aborts (exit code 2) which are respected throughout.

**remove workspace from list**:
Deregistering a registered workspace from the Edit Workspace settings screen: deletes the workspace's entry from workspaces.json only (registry metadata). Untouched: global_config.json, the workspace's files, sandbox_config.json, and the workspace's container — a running container keeps running, simply no longer tracked. Gated two-step: the selected card's remove button opens a right pane with info text and warning, and only the pane's "Remove workspace from list" button behind the shared confirmation popup (red Confirm, default focus Cancel) performs the write.
_Avoid_: delete workspace (reads like delete container or file deletion), unregister workspace, project list (the pre-rename label).

**favorite**:
Per-workspace display-only flag recorded as `favorite` in workspaces.json (absent reads as false) that moves the workspace into the Favorite workspaces section at the top of the Workspace › Open screen, independent of the last-used sort: sections are disjoint (a favorite is removed from the Registered workspaces list), favorites keep the same last-used comparator among themselves, and an empty section renders no heading. Toggled by the card's always-visible star button (outline when not favorited, filled when favorited) in the card icon grid's top-right cell — a fixed slot, kept whether or not the mic renders (a stopped or dictation-off card leaves the mic's cell empty; the star never shifts). Affects nothing else — not default_workspace_path, not the sidebar count pill, not start behavior; the flag dies with the registry entry on remove workspace from list.
_Avoid_: pin/pinned (the favorite is grouping, not pinning), starred, bookmark.

### Catalogs

**catalog**:
The global pair of reusable-settings lists managed in Workspace → VCS Tracker / AI-Provider (a 2026-12-14 move out of the Settings group; screens, routes and count pills unchanged): the **tracker catalog** and the **provider catalog**. Catalog entries are reusable starting points picked at workspace creation, never workspace-specific state; a token is typed per workspace at creation and a catalog entry never holds a secret. Stored in `catalogs.json` in `$HOME/.config/oc-sandbox/` (third general config file: atomic writes, backups, restore), seeded one-time from existing workspaces during the rename migration. Entries are created and edited only in the catalog screens; the creation form's selects pick, never create — an empty catalog leaves "none" the only choice there.
_Avoid_: registry (workspaces.json's noun, and the per-entry global registry ADR-0023 rejected), preset (the removed GWDG flow), template (implementation metaphor).

**catalog entry**:
One reusable row of a catalog: a **tracker entry** (display name, git name/mail, tracker kind — GitHub / public GitLab / own GitLab — and a bare host, required for own GitLab) or a **provider entry** (display name, OpenAI-compatible endpoint). The retired generic *other* kind (ADR-0038) persists only on stale catalog entries and grandfathered existing workspaces. Picking one at creation materializes today's per-workspace configuration unchanged (provider section + credential file; VCS credentials + gitconfig identity) and the entry is never referenced again: editing a catalog entry does not cascade to workspaces created from it. Catalogs are the source at creation; workspace edit flows keep their free-form add (with a pick-from-catalog prefill), and a workspace may still hold several provider entries. "No tracker" / "no provider" is the empty default, never a catalog entry.
_Avoid_: catalog item, template entry.

### AI provider

**MCP server config**:
OpenCode (v2, ADR 0025) uses `mcp.servers.<name>` with `type: "local"` and `command` as an array. The v1 flat `mcp` map is migrated at workspace start; legacy `enabled: true` is dropped (`disabled: false` is default). Claude Desktop's `mcpServers`/`command`-string/`args` schema is incompatible.

**AI provider**:
The OpenCode model backend available to a workspace, managed as provider entries inside the workspace's own config files; which provider's models are used is chosen inside OpenCode at runtime, not by the WebUI. A configured provider is an `@opencode/ai/providers/openai-compatible` section in `opencode.json` (v2 `providers.<id>`, ADR 0025) with its credential in the per-provider token file under `.opencode_data/credentials/`. The sandbox_config.json `ai_provider` field is legacy: creation still records it, but the workspace edit flows neither read nor write it.
_Avoid_: GWDG preset (removed; `gwdg-saia` survives as a legacy entry that coexists with others; entries lacking a credential render read-only with an orphan hint), vendor preset, assigned provider.

**custom provider**:
Name / Endpoint / Token captured as one block (wizard at creation, Edit Workspace settings screen for edits). Name is display name and id source; Endpoint is the OpenAI-compatible baseURL; Token is the API key. A workspace may hold several at the same time. Stored without any vendor preset.
_Avoid_: GWDG flow, preset provider.

**provider entry**:
One configured provider inside a workspace: the `providers.<id>` section in opencode.json (v2; the legacy `provider.<id>` shape is read for pre-migration display only, ADR 0025) plus its matching credential file. The smallest manageable unit of AI provider configuration; add, edit and remove act on entries, never across workspaces.
_Avoid_: provider record (ambiguous with the legacy sandbox_config entry), active provider.

**provider list**:
The set of provider entries of the currently selected workspace, shown by the Edit Workspace settings screen; defined entirely by opencode.json. Not a global or cross-workspace registry.
_Avoid_: global provider list, provider registry.

**provider id**:
Slugified key derived from the typed provider name (lowercase, non-alphanumeric runs → `-`, trimmed) used as the credential-file name under `.opencode_data/credentials/` and the `providers.<id>` section key in `opencode.json`. Renaming an entry moves its id (the old section is replaced by the slugified new one). Legacy sandbox_config values may reference `gwdg-saia`.
_Avoid_: provider name (the display name is separate), auth key.

**provider endpoint**:
The OpenAI-compatible API base URL (scheme `http://`/`https://`, no whitespace, path allowed) offered by a custom provider, mapped to OpenCode `settings.baseURL` (v2).
_Avoid_: provider URL (ambiguity with the recorded provider id), host (no scheme/path implied).

**v2 config migration**:
One-time in-place rewrite of a workspace's v1-shaped `opencode.json` (flat `mcp`, `permission` map, `plugin`/`provider` keys) to the OpenCode v2 schema, plus extraction of legacy `auth.json` tokens into per-provider credential files (the old file is renamed `auth.json.v1-migrated`, never deleted). Idempotent; runs before every container start and lazily before each provider subcommand, so a routine image rebuild restores providers instead of silently dropping them.
_Avoid_: config upgrade (reads as general tool updates), re-import.

**shared background service**:
The OpenCode v2 client-server runtime model inside a workspace container: one background server owns sessions, config reload, permissions, and tool execution; every client (TUI, mini, run, web browser) connects to it. Auto-starts on first `opencode` use; the web start option pins and starts it explicitly. Never shipped disabled (`service set disabled true` is forbidden in the image) and `--standalone` (a private server per client) is never the standard.
_Avoid_: standalone mode, per-client server.

### VCS

**VCS integration**:
Version Control System setup (GitHub, GitLab, or custom host) creating host token files (`gh-cli/hosts.yml`, `glab-cli/config.yml` with a `hosts:` block — glab ignores a separate `hosts.yml`, or `vcs/hosts.yml`) in `.git_local/` subdirectories, separate from AI provider configuration.

**VCS login**:
Re-establishing a registered workspace's VCS credentials from Workspace Settings (WebUI): replacing an expired or invalid token, or switching token/host/account. Fresh workspaces get their credentials at creation instead (see VCS integration). Never the pair-link sign-in (see pair link) and never a WebUI access login.
_Avoid_: re-authentication, sign-in, token replace (that is the write step inside the flow).

**credential bridge**:
Activated `[credential] helper = store` block in the gitconfig template plus `configure_vcs_credentials` writing a host-scoped `https://<user>:<token>@<host>` entry into `.git_local/credentials` whenever a VCS token is captured — regardless of workspace source — so HTTPS clone and later push work with the same token in every workspace.
_Avoid_: credential-store side effect, token persistence.

### Containers, images & toolchain sets

**pkm bundle**:
The base-only bundle a `pkm`-kind workspace is pinned to at creation: the wizard hides the bundle and toolchain rows and stores `toolchains: []` (pkm has no toolchains, like chat); un-pinning the kind restores the *prior* selection. The kind, not the set, is the single selector; the PKM seeding — `AGENTS.md` (the wiki schema, overriding the code/chat swap), `agents/`/`commands/`/`skills/` templates, `default_agent` + `permissions` appended into opencode.json, pkm `.gitignore` entries appended with dedupe, and the `notes/`/`raw/`/`wiki/` vault skeleton with the OKF `wiki/index.md` bundle metadata in `workspace/` — happens only at creation; switching the set later yields the image, never a re-seed. Templates also seed over anything an in-container clone brought (same as chat).
_Avoid_: PKM workspace type (it is a workspace kind, not a separate type axis), pkm edition (the superseded stage-era term), wiki edition.

**concurrent containers**:
Multiple workspace containers can run simultaneously using workspace-specific naming (opencode-sandbox-WORKSPACENAME), with the WebUI using podman exec for accessing running containers instead of starting new ones.

**stop container**:
Graceful shutdown of a running workspace container — via `podman pod stop` on the workspace's pod (`opencode-sandbox-pod-<container-id>`; running containers inside it, companions and all, go down as one unit, #125) or via plain `podman stop` (SIGTERM, then SIGKILL after the default timeout) when no pod exists (pre-upgrade runs), initiated from the workspace card's stop confirm (ADR-0033's update) or the WebUI Containers screen for a single selected workspace. Because containers run with `--rm`, a stopped container is removed automatically; the registry's container_status (keyed to the workspace container name) is set to "stopped" only after the container is verified gone.

**start container (Containers screen)**:
Starting a registered workspace's container from the WebUI Containers screen (distinct from the Open Workspace flow): start.sh runs with the values stored in sandbox_config.json (toolchain set, modes, start_option, proxy, `--detach`; identical arg rebuild to the Open Workspace start). Already-running containers are reused, not restarted; a missing set image joins the start-time build prompt like every start path. The registry's container_status is set to "running" only after every started container is verified live via `podman ps`.
_Avoid_: silent restart (the reuse is explicit).

**restart**:
Explicit, confirmed WebUI replacement of a RUNNING workspace container (ADR-0033's verified chain, ADR-0037's activation; deliberately overturns both the earlier never-killed rule and the stale-only gate): the card's Restart stops the running container and starts a fresh one with the saved settings, registry flipping truthful like every op (stopped after the verified stop, running after the verified fresh start). Always accessible on the card — no staleness gate, no started-config evidence (the machinery is deleted); a stopped container, busy op key, or pending first-run setup session answers the confirm with a sidecar refusal (the start options are the recovery), and a pending setup session also disables the button with the refusal title. Set mismatches preflight the ensure-built step (inline Build now) before anything stops; the set-mismatch Switch stays the set-specific path. A restart recreates the workspace's pod, so it also re-mounts the current workspace allowlist (ADR-0034's Rebuild stays the lighter path). Distinct from a Server restart (oc-sandbox the process, never itself restartable in-WebUI).
_Avoid_: server restart, reload, reattach (session re-entry without any container change).

**delete container**:
Removing an existing oc-sandbox unit from the WebUI Containers screen: one row per registered workspace (the row carries the workspace's container name and the live state of its pod when one exists; members are never listed separately) alongside delete-only rows for leftover sandbox pods (`podman pod ps` filtered by the `opencode-sandbox-pod-` naming convention) and pod-less legacy containers in any state (`podman ps -a` filtered by the `opencode-sandbox-` convention), including exited/created leftovers of gone workspaces, with the workspace name echoed for registered ones. Pod-aware (ADR 0029): the delete resolves the workspace's pod when one exists and removes the pod as the unit — `podman pod rm` takes the workspace container, its companions (oc-proxy/oc-searxng/oc-stt) and the infra member down together; pod-less runs (pre-upgrade, `--offline`) fall back to a bare `podman rm` of the container. Running units are refused with a stop-first hint (`podman pod stop <pod>` when the pod exists — the pod's running state covers the workspace container and any member still up — `podman stop <name>` for pod-less containers); deleting a running unit would be an ungraceful kill, and pods are never force-killed. Removal verifies gone against a fresh `podman pod ps` / `podman ps -a` before any registry touch, then only flips a stale container_status (keyed to the workspace container name, `running` → `stopped`). The running unit's delete button stays clickable and the server answers the confirm with the fresh-state refusal (inline toast / sidecar); delete always works on non-running units in any state (stopped/created/missing). It frees the unit's writable layer only (real data lives in host bind-mounts; images are untouched).
_Avoid_: force delete, image delete.

**toolchain**:
The fine-grained installable unit of the image system (ADR 0042): one language/ecosystem/toolset (`go`, `playwright`, `cpp`, `pdf-tools`, …), defined by exactly one recipe file, discovered live at each render, built once per machine as a component image. The runtime content is the unit's boundary; build-only dependencies (e.g. gnupg for a repo key) are transient steps inside the recipe, never members. Ids match `[a-z0-9-]`; `base` is reserved.
_Avoid_: feature (the devcontainer term), package, edition (the superseded bundle-era noun for a unit).

**toolchain set**:
A workspace's own selection of toolchains, stored as `toolchains: []` in sandbox_config.json — the only stored truth (ADR 0042); the array is semantically unordered and the canonical order (alphabetical by id) is derived at every use, never stored. Each set composes one workspace image; chat/pkm kinds store the empty set (base only). The WebUI renders the empty set as **base** everywhere (#226): the card chip, the wizard's and Workspace Settings' one base chip, with the workspace kind riding the hue and the "base only — <kind> kind" subtitle; `chat`/`pkm` persist in the manifest as legacy aliases only.
_Avoid_: container edition (the superseded stored value), edition config, per-workspace edition.

**Pi Agent**:
The workspace's second coding agent, shipped as the toolchain `pi-agent` (the 25th catalog unit: a global npm install of `@earendil-works/pi-coding-agent` at a pinned version with `--ignore-scripts`, `PI_OFFLINE=1` baked into the image — no pi.dev startup calls, updates only via the pinned recipe — and a build-time Node ≥ 22.19 assertion). It joins no bundle and is reachable only through the Advanced-display toolchain multi-select (and `--toolchains pi-agent` on start.sh); the toolchain set is its single selector — there is no separate agent setting (ADR 0048). A workspace whose set carries `pi-agent` gets the card's **Pi** start button (see card start buttons) and the **config mirror**: the workspace root's `.pi_data` is mounted as Pi's agent dir (`/home/dev/.pi/agent`) whenever the stored set contains `pi-agent` and seeded at every start — providers mirrored from opencode.json (same ids, `baseUrl`, the OpenAI-compatible `openai-completions` api, apiKey a per-request `!cat` of the already-mounted OpenCode credential file, so no second secret copy exists and token rotations apply without re-seeding), the model list fetched from the provider endpoint (embedding/rerank models excluded; a failed fetch keeps the last list and never blocks the start), MCP parity with OpenCode (codebase-memory-mcp always, Context7 exactly when the Context7 toggle is on, the SearXNG MCP exactly when the SearXNG toggle is on), and `skills/` + `AGENTS.md` symlinks into the mounted OpenCode config dir — one source of truth for both agents. Hand-added entries in `models.json`/`mcp.json` survive every re-seed (the `.managed-providers`/`.managed-mcp-servers` ledgers mark the managed ones, which track the OpenCode side). Pi has no permission system — accepted, Advanced-only with console-session-equivalent exposure (ADR 0048).
_Avoid_: pi toolchain (the id is `pi-agent`), Pi Web (no web interface exists — the card's Web button keeps opening OpenCode Web), second agent setting.

**edition**:
A named bundle of toolchains offered as a starting selection (ADR 0042): the nine shipped bundles (web, embedded, swdev, matlab, ros2, writing, latex, chat, pkm) are declared bundles-only in `dist/toolchains/manifest.json` — no version fields, no toolchain list; the recipe files are the registry. Never stored per-workspace: the bundle row derives the shown bundle by exact member-match against the live manifest, and no match shows Custom.
_Avoid_: container edition (the superseded Dockerfile-stage term), stage, editions.json.

**toolchain category**:
The declared functional grouping behind the New Workspace wizard's and Workspace Settings' toolchain multi-select: a `categories` map in `dist/toolchains/manifest.json` alongside `bundles` (ADR 0050) — presentation metadata, not registry truth; the recipe files stay the registry of content, and a category never touches set identity, the stored set, or the canonical order. Seven shipped categories — `agents` (Agents and MCP Tools), `software` (Software toolchains), `scientific` (Scientific computing), `embedded` (Embedded & Robotics), `bench` (Bench setup and measuring), `documents` (Documents tooling), `browser` (Browser automation) — rendered as fixed-order group headings, alphabetical by id within a group; a category with no discovered members renders no heading. Units with no category (user-authored recipes, ids the map misses) fall into the trailing **Custom recipes** group.
_Avoid_: bundle (a bundle is a starting selection, not a grouping axis), group (the display object is the group heading; the category is the declared metadata), tags.

**toolchain recipe**:
The Dockerfile-fragment file that defines a toolchain (`dist/toolchains/recipes/<id>.Dockerfile`, user-authored in `custom/`): exactly `RUN`/`ENV`/`USER` plus comments and `# extra: <absolute path>` lines — anything else is a lint error. User switching is monotonic root→dev; ENV values are literal-only and `ENV PATH` is forbidden (PATH rides base's `~/.profile.d/*.sh` hook; direct `~/.profile`/`~/.bashrc` writes are lint errors); versions are pinned everywhere, enforced by the builder's lint (apt exempt via the suite pin), so new versions arrive only via update-flow rewrites. An invalid recipe is refused by the builder and surfaced by discovery visibly-with-reason.
_Avoid_: edition stage, Dockerfile.custom stage, feature definition.

**recipe dirs**:
Where recipes live (ADR 0042): `dist/toolchains/recipes/` (shipped, wholesale-overwritten on update) and `dist/toolchains/custom/` (user-authored, always-keep on update, recreated from a commented example template when absent). A user/shipped id collision → the user recipe is skipped with a warning, shipped wins. `toolchains/snapshots/` is never-discovered (write-once pristine backups, see recipe snapshot).
_Avoid_: Dockerfile.custom (the superseded single file), stage registry.

**runtime detection**:
Dynamic discovery of available toolchains, bundles, and modes at runtime, avoiding hardcoded lists (the ADR-0019 stage grep's successor, ADR 0042): list + parse + lint of the recipe dirs plus a manifest read, live at each menu render. Invalid recipes and bundles render visibly-with-reason, never silently skipped; a member id without a recipe file invalidates the bundle, a manifest parse failure invalidates all bundles. Modes are still parsed from start.sh help text.
_Avoid_: stage grep, hardcoded edition/toolchain lists, help-text edition parsing.

**base image**:
The shared root image every component builds `FROM` and every set assembles from (ADR 0043), content-addressed `opencode-sandbox-base:<hash12>` over `dist/toolchains/base.Dockerfile`'s content: infrastructure, never a selectable toolchain. The base recipe hash feeds every component and set identity — a base bump re-addresses everything at next build. Its Images-screen row is never in-use-pinned; delete carries the honest line "needed for every component/set build". Legacy `container_edition: "base"` expands to the empty set.
_Avoid_: base edition (the superseded stage term), base stage, selectable base.

**component image**:
The once-per-machine build of one toolchain: `opencode-sandbox-tc-<id>:<hash12>` (ADR 0043), hash over the recipe content plus the base recipe hash. "A toolchain is cached" means its tagged component image exists in podman — the layer cache is never the cache; assembly checks member tags, builds missing ones, then assembles. Components are never runtime-pinned: set images are self-contained after assembly.
_Avoid_: toolchain image (ambiguous with the set), edition image, stage target.

**set image**:
The per-workspace composed image `opencode-sandbox-set:<hash12>` (ADR 0043), assembled from the set's members' payload archives — extract in canonical order, dpkg stanza-union merge, ENV re-emission, uniform `USER dev` + `ENTRYPOINT ["/bin/bash","-l"]` footer — always under `--network=none`. A set image is the reuse surface everywhere (reuse-running, mismatch detection): the running container's image ref equals the derived set tag or it does not. Self-contained: deleting components never breaks a built set.
_Avoid_: workspace image (the container's writable layer is not this), edition image, composed stage.

**set identity**:
The content-addressing scheme of set images (ADR 0043): first 12 hex of the hash over sorted (toolchain id, recipe content hash) pairs plus the base recipe content hash — recipe *content*, not version fields, so any edit re-addresses automatically; identical member ids with changed recipe content produce a different tag (and the mismatch prompt, honestly). Always re-derived from the stored set, never stored itself; Images enumerates set rows by label (sorted member list), never by parsing tags. A base bump re-addresses every set.
_Avoid_: edition name, image version, stored hash.

**delta assembly**:
The two assembly paths of set images (ADR 0043): **full canonical** (COPY every member's payload archive, extract all in alphabetical order, stanza-union merge) is the sole semantics — fresh sets, member drops, base bumps/recipe changes, deleted or pre-label parents, any contested package. **Incremental** (build `FROM` the parent set image, extract only new members) is an optimization that runs iff a valid parent exists (members form a strict subset by component hash, same base/component versions) and the contest check passes — new members' dpkg/pip names disjoint from the parent union label; a detected contest forces full canonical, and an incremental sanity-gate failure auto-falls-back to it. Multi-add applies new members alphabetically.
_Avoid_: second build semantics, history-dependent image, layered chain build.

**sanity gates**:
The four hard coherence checks every assembled set must pass (ADR 0043): dpkg `--audit` clean; full `dpkg -l` keeps the base's and every member's packages (the gcc case naive merging lost); pip RECORD metadata intact; member binaries run. Parameterized by image + member list in `tests/verify-set-image.sh` — a standing acceptance check run on a real-podman host, never a build flag. Full-vs-incremental file-list equivalence rides the same script.
_Avoid_: smoke test, image validation flag, post-build hook.

**cached marker**:
The Images-screen row state `● cached` / `○ not cached` on base and component rows: the tagged image exists in podman, checked fresh on every render and re-rendered after every build/delete op (a check that fails reads as not cached). Also carries the honest cost line of build-plan rows — counts of cached/missing members, never time estimates.
_Avoid_: built/missing marker (the superseded edition-era term), image-existence marker, existence check.

**build images (Images screen)**:
The WebUI Images screen: base row, component rows (union of discovered recipes and tagged component images — an invalid recipe renders its row with the reason, an orphan image shows "recipe missing", a user/shipped collision shows its warning line), set rows, the infra rows, and the Legacy group; cached markers throughout. Base/components/infra rows carry per-row Build/Rebuild; set rows are Delete-only (derived artifacts, rebuilt by their workspace's start path); Build all = base + every discovered component — the infra rows drop out and keep their lazy auto-build at member start. Ops run sequentially on the shared images queue key, streamed into the embedded log pane; a rebuild never disturbs running containers. Footer shows host free space; the Clean intermediates button shows the reclaimable estimate; row sizes are logical (podman counts shared layers per row) and are never summed into a usage claim.
_Avoid_: build container (misnomer — podman builds images), Build Images tab (the full-TUI name), build prompt (the start-time prompt is a separate flow).

**set row**:
An Images-screen row per built set image, enumerated by label (never tag parsing; title = the sorted member list): tag, size, use marker — `● in use` when any container in any state references the set image — and Delete only, behind the danger confirm. No Build/Rebuild: sets are derived artifacts re-addressed on recipe change anyway; their workspace's start path (start-time build prompt, mismatch Switch, restart preflight) is the rebuild surface.
_Avoid_: edition row, buildable row, image family row.

**Legacy row**:
An Images-screen row for an old-world image — an `opencode-sandbox-*` ref that is no current base/tc/set tag, the old base included: Delete-only (recipes gone; the confirm's honest label says "superseded by toolchain sets — delete freely"), in-use pinned like every row, in an own group that hides when empty. Nothing is ever auto-deleted; unreferenced rows also sweep away with clean intermediates.
_Avoid_: old edition row, stale image, migration row.

**delete image**:
The danger-confirmed Delete on Images-screen rows, verified gone against a fresh image list. Base and component rows are never in-use-pinned — the cache, not a dependency — and the confirm carries the honest cost ("one rebuild when next needed"; base: "needed for every component/set build"). Set and Legacy rows keep the use pin (any container in any state references the image). Parent-having rows are refusal-first: `podman rmi` refuses images with children (exit 2), the refusal surfaces with the honest reason ("build parent of newer images — shares their layers, holds no space of its own; remove the newer ones first"), and no preflight children query exists — podman's CLI exposes none. Every successful `podman rmi` also prunes the target's dangling parents.
_Avoid_: image delete (ambiguous with delete container), force delete, image prune (the clean-intermediates op is the sanctioned sweep).

**clean intermediates**:
The danger-confirmed host-wide dangling sweep on the Images screen (`podman image prune` semantics, never `-a`): removes untagged and unreferenced images of any origin, never tagged images, never container-referenced ones, never host files. The confirm context line shows the reclaimable estimate ("~X GB reclaimable — removes dangling (untagged, unused) images from all projects on this machine"), fresh per render; the op runs on the shared images key. Chosen host-wide because the motivating pile is old-world stage-era intermediates carrying no label we control.
_Avoid_: image prune button (the underlying podman op), deep clean, family-filtered prune (rejected).

**image GC pass**:
The automatic reclaim routine with two triggers — update completion (summary line in the update log pane) and a recipe-editor save (its own follow-up op on the shared images key, skip-if-busy, never queued): removes family-tagged images whose hash is no longer derivable from current recipes and have zero container refs (exit-2 child targets skipped — shared layers, zero reclaim lost), plus the same host-wide dangling sweep as clean intermediates. Abandoned sets (no stored workspace derives them, no container refs) die at the next pass; a workspace returning to a swept set pays one rebuild. No grace period, no timestamps, no reaper.
_Avoid_: auto-prune (targets, not schedules), background reaper, update cleanup.

**build preflight**:
The refuse-with-reason gate before every build op (row build, Build all, create chain, mismatch/restart preflight): free space on the podman store path vs what the op will build — missing components only (lazy build), estimated as same-id existing image size else the budget formula with the largest known payload floored at 1 GB, sets via the formula — refusing when free < estimate + 20 % headroom, the reason naming both numbers and pointing at clean intermediates; plus a native-Go network probe (one HEAD per distinct source host of the plan's download needs, host-proxy-env aware), refusing offline Build-now for download-needing plans only — fully-cached plans build offline by construction. Skipped for assembly-only plans.
_Avoid_: disk check (one of two entries), offline mode, warn-and-proceed.

**native script enhancement**:
Strategy of extending existing scripts (start.sh, init-workspace.sh) with additional parameters (like --start_opencode) rather than creating parallel screen-specific implementations, preserving backward compatibility and avoiding code duplication.

**container identity**:
Stable workspace-specific identifier derived from the canonical workspace root, persisted with the workspace, and used to avoid container-name collisions.

**deferred build**:
Registered workspace state in which the container image is not yet built; the workspace remains stopped until a later build and start.

**web start option**:
Launch style that runs the workspace container as a web server: the OpenCode v2 background service, pinned via the mounted service config (`service.json` hostname `0.0.0.0` / port 4096, pre-seeded on the host by start.sh before first start) with a single `opencode service start`, then a keep-alive (ADR 0024). Selectable at workspace creation and in settings; the server runs from the first start (first-run setup executes alongside via exec). Following the detached+exec start architecture, the detached container runs the service as its main process, the host port is auto-scanned upward from 4096 (like the CBM-UI range), and access announces a one-time pair link rather than opening a browser (the browser tab opens within the Web access click — see pair link). The server is stopped via normal container stop. Direct CLI usage of start.sh with `--start_web` and without `--detach` runs `opencode serve` foreground, where Ctrl+C stops and removes the container (`--rm`). Implemented via the `--start_web` flag on start.sh, mirroring `--start_opencode`.

**next-start apply**:
Contract that any settings change (including a toolchain-set change) is only recorded and never reconfigures a running container; applying requires a later stop/start, where a missing set image gets the Build now / Build later / Go back prompt at start time (see start-time build prompt). If the stored set's derived tag differs from a running container's image ref, the next Open Workspace start surfaces the set-mismatch prompt (see set mismatch) instead of silently reusing the old container.
_Avoid_: live apply, hot reload.

**set mismatch**:
Divergence between the set a workspace's sandbox_config.json derives and the set its running container actually runs — the derived `opencode-sandbox-set:<hash12>` tag compared against the container's image ref (ADR 0043). Surfaced by the start paths as a three-way prompt: **Switch** (Build now — missing components plus assembly — then explicitly confirmed stop of the old container and a normal start with rebuilt args, all current settings riding along, continuing into the requested access), **Use current** (access the old container unchanged; the prompt returns next touch), **Cancel**. The Pi variant is the exception — its prompt offers Switch and Cancel only, since "Use current" could land on a container whose image predates `pi-agent` and lacks the `pi` binary. The body shows the member delta (added X / removed Y; same members, new hash → "toolchain recipes updated"); an old-world-ref container gets "this container predates toolchain sets" with the bundle-map-expanded delta. The old container is never stopped before the new image exists; a failed switch leaves the workspace stopped with the error in the busy pane. Restart's preflight is the same ensure-built step; the Containers screen's Start keeps reuse-running.
_Avoid_: live apply (the switch is an explicit, confirmed replacement, never a silent one), edition mismatch (the superseded term).

**unresolved state**:
The state of a workspace whose stored legacy `container_edition` maps to no bundle (ADR 0044) — former `Dockerfile.custom` stages, catalog-removed editions, corruption: start refuses with a visible reason and a settings pointer ("stored edition 'X' maps to no bundle — choose toolchains"), settings renders a warning with nothing preselected, and picking a set materializes `toolchains` — nothing destroyed, the old image and container never touched. One refusal everywhere, before any prompt machinery runs.
_Avoid_: broken workspace, failed migration, silent empty set.

**start-time build prompt**:
The three-way WebUI sidecar answering a start whose set image is missing — **Build now** (one queued op: build missing components + assembly, streamed into the card/busy log pane, then continue the start), **Build later** (stays stopped, Images hint), **Go back** (cancel) — restored deliberately (ADR 0043/#183): under sets a missing image is the norm (a newly added toolchain is an unbuilt component), and every start path surfaces it (Open Workspace card buttons, Containers-screen start, setup retry); offline hosts get the preflight refusal instead. The mismatch Switch and restart preflight use the same inline Build now — "never stop without a replacement" becomes "build the replacement, then stop".
_Avoid_: errImageMissing refusal (the superseded hard refusal), build wizard, deferred build (the stored Build-later workspace state).

**build-images.sh**:
The CLI build script `dist/scripts/build-images.sh` (ADR 0042/#183), successor of the deleted `build-container.sh`: `--base`, `--tc <id>[,<id>…]`, `--set <ids>` (assembly — the path every start flow calls), `--all` (base + every discovered component, what Build all invokes). Owns recipe lint, generation, preflight refusals, component builds and set assembly; validates ids against live discovery, refuses invalid recipes, never runs inside start.sh.
_Avoid_: build-container.sh (deleted at cutover), stage builder.

**version editor**:
The Advanced-only per-row **Edit recipe** affordance on the Images screen's component and base rows (ADR 0044/#191; the proxy-editor pattern): edits the host-global recipe file in place (`recipes/<id>.Dockerfile`, `custom/<id>.Dockerfile`, or `base.Dockerfile`) — recipes are host-global, so workspace Settings is the wrong home, and set rows get nothing (derived, not authored). Save runs the builder's same loud lint (pin enforcement rides it; an edit that un-pins is refused) then an atomic write, synchronous, no task key; a follow-up image GC pass launches on the shared images key (skip-if-busy). Honest durability copy: shipped and base edits are ephemeral by design — the next update wholesale-overwrites them — custom edits are durable by nature; the durable path for shipped units stays manual (fork to `custom/<new-id>.Dockerfile`). Base rows add: a base bump re-addresses every image at next build. **Reset from shipped** per row, confirm-gated, restores the pristine snapshot when one exists and differs. The editor also renders the **tools table** (ADR 0045): every version-pinned tool parsed from the recipe (the lint's own pin grammar) with an editable version field — **Apply** splices the pin in place through the same save pipeline — and the advisory **Search latest** lookups (user-triggered, never applied, apt packages render as one suite-pinned line); the recipe text stays the only registry.
_Avoid_: fork-to-new-id button (rejected), pin bumper, per-workspace version pinning (out of scope), version store / structured registry (rejected — ADR 0045).

**recipe snapshot**:
The write-once pristine backup created on the first save against a shipped/base recipe (never at editor-open — browsing creates nothing): `toolchains/snapshots/<id>.Dockerfile`, preserved on update, never-discovered, excluded from image GC by construction. Later saves never overwrite it; after an update re-ships pristine files, snapshot == live and Reset from shipped disables itself ("not edited"); the odd case (the update changed the shipped file) gets truthful confirm copy ("restores the version from before your last edit — may be older than the latest update"). Custom rows have no snapshot, no reset.
_Avoid_: recipe backup (generic), restore point, shipped copy.

### Proxy & egress

**squid allowlist scope**:
The squid egress proxy governs outbound traffic from inside the container only. Host-browser access to published container ports (web UI, CBM UI) never traverses squid, so allowlist entries are never needed for ingress.

**proxy toggle**:
Per-workspace yes/no setting recorded as `use_proxy` in sandbox_config.json, passed to start.sh as `--use_proxy` on next start. Governs container-level proxy use only; it stays in the settings flows — the per-pod proxy member's lifecycle (`oc-proxy-<container-id>` inside the workspace's pod, ADR 0029) and the workspace allowlist are managed from the proxy screen (WebUI, advanced-only, ADR 0034).
_Avoid_: proxy settings (the screen is named Proxy and never touches the toggle), global proxy (members and allowlists are per-workspace).

**proxy screen**:
WebUI-only settings submenu (Settings → Proxy, AdvancedOnly in the presentation matrix): one card per workspace with `use_proxy=true`, showing the proxy member's state with Start / Stop (stop is confirm-warned that the workspace's containers lose egress while squid is down) and Rebuild, plus the inline workspace-allowlist editor and its Reset from shared action. WebUI-first (no full-TUI era counterpart).
_Avoid_: proxy settings menu, allowlist editor as a separate screen (editing happens inline here), global proxy dashboard (per-workspace only).

**shared allowlist**:
The seed/baseline egress allowlist at `proxy/allowlist.txt` in the install folder, baked into the oc-proxy image by its Dockerfile (start.sh builds the image on every proxy start) and preserved across updates (see special file handling). Read-only in the proxy screen and never edited from the UI — the install/update flow owns it; each workspace derives its workspace allowlist from it.
_Avoid_: global allowlist, master/base allowlist, default allowlist.

**workspace allowlist**:
A workspace's own copy of the shared allowlist at `<workspace-root>/.opencode_config/allowlist.txt` (alongside sandbox_config.json): seeded from the shared allowlist when `use_proxy` is enabled, independently editable per workspace, re-derivable via Reset from shared (ADR 0034). start.sh bind-mounts it into the workspace's proxy member; a member started without a workspace file falls back to the image's baked-in copy. Squid syntax is validated on save via a throwaway `squid -k parse` container; a save that cannot be verified proceeds with a warning.
_Avoid_: local allowlist, per-container allowlist (per-workspace, not per-container), allowlist override (it is a full copy, not a delta).

**rebuild proxy member**:
Per-workspace op on the proxy screen: stop and recreate the workspace's `oc-proxy-<container-id>` member with the current workspace allowlist re-mounted, while the workspace container keeps running (brief egress blip); confirm-gated. Deliberately not an image rebuild — the oc-proxy image build stays a start.sh concern on every proxy start.
_Avoid_: rebuild image, proxy restart (restart is the workspace-container op, ADR 0033).

### Search & dictation

**CBM (codebase-memory-mcp)**:
Knowledge-graph indexing tool. Uses `auto_index` and `auto_watch` config (persisted to `.cbm_cache/`) instead of manual entrypoint hooks. UI variant is always installed; `--cbm_ui` flag toggles runtime behavior only. The MCP server runs with `HOME=/home/dev` (seeded `environment` in the OpenCode config): CBM's classifier denies a path equal to `$HOME` as an index root, so inheriting the service's pinned `HOME=/home/dev/workspace` would make the workspace itself unindexable and unwatchable.

**OpenCode Websearch**:
OpenCode's built-in web-search tool (display name — the stored value, config seed key and start.sh plumbing stay `websearch`), available when the workspace's OpenCode Websearch toggle is on (see **Add Ons**) via the `OPENCODE_ENABLE_EXA=1` and `OPENCODE_ENABLE_PARALLEL=1` container env vars set by start.sh, with `"websearch": {"provider": "random"}` seeded into the OpenCode config (random backend pick, auto-switch on rate limit). Needs no API key. Backend endpoints are Exa (`https://mcp.exa.ai/mcp`) and Parallel (`https://search.parallel.ai/mcp`); `OPENCODE_WEBSEARCH_PROVIDER=exa`/`parallel` env or config pin overrides the random pick. Under `--use_proxy` it requires the squid allowlist entries `mcp.exa.ai` and `search.parallel.ai`. OpenCode-only by design: a built-in OpenCode tool, not an MCP server — the **Pi Agent** never gets it (the Add Ons hint says so).
_Avoid_: Exa search, web search tool, websearch (the stored value — say OpenCode Websearch for the feature).

**Context7**:
Remote MCP server (`mcp.context7.com/mcp`) for documentation search; keyless (rate-limited free tier). Seeded into the workspace's OpenCode config while the **Context7 toggle** is on — OFF removes the seeding and the **Pi Agent** mirror follows the OpenCode side. Under `--use_proxy` it requires the squid allowlist entry `mcp.context7.com`.
_Avoid_: docs MCP, exa MCP (OpenCode Websearch is a built-in tool, not an MCP server).

**oc-searxng**:
The SearXNG image (`dist/searxng/Dockerfile`, outside the toolchain recipe dirs, so never offered as a workspace toolchain) run as a **per-workspace pod member** (ADR 0029): start.sh starts one detached `oc-searxng-<container-id>` container inside the workspace's pod (`opencode-sandbox-pod-<container-id>`, network mode `pasta:--ipv4-only`, with a dual-stack-pasta then slirp4netns retry when the host has no usable pasta interface — ADR 0029 amendment) when the SearXNG toggle is on — image auto-built if missing, settings.yml bind mount, generated secret, no port publish. The workspace container reaches it over pod-internal loopback via the `SEARXNG_URL=http://127.0.0.1:8080 (bare base URL — mcp-searxng appends /search itself)` constant — no shared host-side instance, no service-port scan, no hosts-entry (under pasta, `host.containers.internal` resolves to the container's own address and can never reach loopback-published ports). The member is recreated with the pod on every start and goes down with it on stop/delete. Listed on the WebUI Images screen as an infra row (build/rebuild/delete included) and pinned only by a direct member container ref. Never runs under the squid proxy: SearXNG search is mutually exclusive with `use_proxy` (the SearXNG MCP reads arbitrary URLs, so the allowlist could not bound the agent — incompatible, not unproxied-by-exception, ADR 0026).
_Avoid_: searxng image (the upstream image), shared searxng container (the retired host-side topology).

**oc-stt**:
The local speech-to-text image (`dist/stt/Dockerfile`, outside the toolchain recipe dirs, so never offered as a workspace toolchain) running the whisper.cpp server (pinned v1.9.5) with the small multilingual ggml model baked in (zero runtime downloads). Run as a **per-workspace pod member** (ADR 0029/0036): start.sh starts one detached `oc-stt-<container-id>` container inside the workspace's pod when the dictation toggle is on — image rebuilt/updated on every dictation-enabled start (proxy precedent: entrypoint/sidecar COPY layers must not stay stale across updates; layer cache keeps unchanged rebuilds cheap), the workspace's `stt.json` bind-mounted read-only (the ADR-0034 allowlist pattern), no publish on the member itself (the one loopback publish `-p 127.0.0.1:<scan>:8090` lives on `pod create`, the web/CBM precedent, ADR 0029; the host scan starts at **8091** — the WebUI deterministically holds 8090 as the host's single instance, so members pack upward from 8091). In-pod port constant **8090** — deliberately not searxng's 8080, so both pod members coexist in one pod (the dictation toggle is independent of the SearXNG toggle). The workspace container reaches it over pod-internal loopback via the `STT_URL=http://127.0.0.1:8090` env constant (bare pod-internal constant like `SEARXNG_URL`, never the scanned host port). The member is recreated with the pod on every start and goes down with it on stop/delete, and never runs under `--offline` (SearXNG exclusion pattern: offline + dictation is a silent skip, not an error). Request shape: `POST /inference` multipart (`file=@audio.wav`, `response_format=json`).
_Avoid_: whisper container (the implementation), STT server (reads as one shared host instance — it is per-workspace), shared STT container.

**SearXNG MCP**:
The npm package `mcp-searxng` (ihor-sokoliuk, pre-installed globally in the base image together with the node runtime it needs, so every set image can serve the server) registered as a local MCP server inside the workspace container: tools `searxng_web_search` (query → the pod's SearXNG member's JSON API) and `web_url_read` (fetches page content). Seeded into the workspace's opencode.json when the **SearXNG toggle** is on, removed otherwise (applied at next container start). Its base URL is never written into opencode.json — start.sh carries it per container in the `SEARXNG_URL=http://127.0.0.1:8080 (bare base URL — mcp-searxng appends /search itself)` env constant (the per-pod instance's loopback address, ADR 0029), so nothing about the address can go stale.
_Avoid_: websearch MCP (OpenCode Websearch is the built-in Exa/Parallel tool), fetch MCP (web_url_read is one tool of this server, not the server's identity).

**Add Ons**:
The WebUI's per-workspace add-on group — one switch row positioned directly after **Modes** in both the New Workspace wizard and workspace settings, with four independent toggles: **dictation** (the dictation toggle), **OpenCode Websearch**, **SearXNG** (the SearXNG toggle) and **Context7** (the Context7 toggle). Rendered with the Modes row's mixed visibility: Standard shows the dictation switch only, Advanced reveals all four (ADR-0036's stance and the former Advanced-only search row both preserved). Dictation leaves the Modes row — Modes keeps proxy/offline/CBM-UI/HIL. Stored as three booleans in sandbox_config.json (`use_websearch`, `use_searxng`, `use_context7`) beside the dictation toggle's `use_stt`; a settings save materializes all three keys and drops the retired `search_mode` key (the write-is-the-migration pattern). OpenCode Websearch and SearXNG are independent — both on is legal (parallel search: built-in tool and SearXNG MCP side by side), both off is no search tooling (the tri-state's former `none`); SearXNG stays mutually exclusive with the proxy toggle and offline mode (ADR 0026). All toggles apply on next container start (next-start apply).
_Avoid_: search settings, search mode (the retired tri-state), addons list (no single list is stored), use_searxng toggle (the old single-toggle design the tri-state superseded — the toggles are per-tooling).

**search_mode (retired)**:
The superseded tri-state stored key (`none`/`websearch`/`searxng`, ADR 0026 era), still read lazily on workspaces whose add-on booleans are absent: `websearch` → OpenCode Websearch on/SearXNG off, `searxng` → SearXNG on/OpenCode Websearch off, `none` → both off (absent `use_context7` reads on either way). Any settings save drops the key — see **Add Ons**.
_Avoid_: recording it on any write; the none/websearch/searxng choice row.

**SearXNG toggle**:
The per-workspace yes/no setting recorded as `use_searxng` in sandbox_config.json that turns the SearXNG search tooling on: the **oc-searxng** member starts and the **SearXNG MCP** is seeded into opencode.json; off removes the seeding (the member is then never started). Independent of the **OpenCode Websearch** toggle (both on is legal); mutually exclusive with the proxy toggle and offline mode (ADR 0026 — refused in the settings flows, hard-exited by start.sh). Applies on next container start.
_Avoid_: searxng mode, SearXNG setting.

**Context7 toggle**:
The per-workspace yes/no setting recorded as `use_context7` in sandbox_config.json that governs the **Context7** seeding: recorded ON at creation (an opt-out of the pre-toggle always-seeded behavior), absent reads ON for pre-toggle workspaces, applies on next container start (next-start apply). OFF removes the OpenCode config seeding; the **Pi Agent** mirror's Context7 entry follows the OpenCode side.
_Avoid_: docs toggle, context7 flag.

**dictation**:
The speak-into-prompt feature of a workspace: toggled from inside an agent client (an OpenCode client — TUI or web — or the Pi TUI when the workspace's toolchain set carries pi-agent), it records audio, has it transcribed locally by the workspace's STT member, and delivers the transcript for explicit user confirmation — in a TUI as an editable review dialog submitted only by an explicit submit key (never auto-sent; clipboard + paste is the failure-only fallback), on the web by copy from the dictation sidecar. Batch model: transcription runs once when recording stops; no live partial preview. Availability is governed by the dictation toggle.
_Avoid_: voice mode, speech mode, STT mode (STT names the machinery, dictation names the feature), whisper (the server implementation), dictation plugin (client shells — the OpenCode plugin and the Pi extension — are implementations of the one feature, not the feature).

**STT member**:
The per-workspace pod member `oc-stt-<container-id>` (image `oc-stt`, a dist/ Dockerfile outside the toolchain recipe dirs, like oc-searxng and oc-proxy) running the local whisper transcription server: started by start.sh inside the workspace pod when the dictation toggle is on, reached by the workspace container over pod-internal loopback, recreated with the pod on every start and gone with it on stop/delete, and never started under `--offline` (the SearXNG exclusion pattern, ADR 0026/0029).
_Avoid_: whisper container (the implementation), STT server (reads as one shared host instance — it is per-workspace), STT container.

**dictation toggle**:
The per-workspace yes/no setting recorded as `use_stt` in sandbox_config.json that turns dictation and its STT member on: recorded OFF at creation (ADR-0036 amendment 2026-11-30 — the member costs ~≤1.5 GB RAM, so dictation is an explicit opt-in), visible in both display modes as a switch (inside the **Add Ons** row in both the New Workspace wizard and workspace settings — Standard reveals it alone), absent reads as OFF for pre-feature workspaces, and applies on next container start only (next-start apply).
_Avoid_: STT mode (not a container_modes member), dictation setting, STT toggle.

**dictation keybind**:
The OpenCode TUI's dictation shortcut: `ctrl+alt+s` ("Talk"). The chord is verified free against the shipped opencode keybind defaults and legacy-decodable — terminals that do not report modifiers (SSH/tmux/legacy encoding) collapse every `ctrl+shift+<letter>` to the single swallowed control byte `0x13`, so a shift chord can never deliver there (verified against opencode v2.2.6 in a PTY rig; ADR-0036 amended 2026-11-16; the earlier `ctrl+t` and `ctrl+shift+s` chords were retired with the requester-confirmed chord switches). No stock keybind is touched and the workspace cli.json is left alone (a hand-set value is never clobbered). The web client has no keybind equivalent (third-party GUI plugins never run in web tabs).
_Avoid_: dictation shortcut, record key.

**dictation segment**:
One continuous microphone capture in the **dictation** TUI flow — everything recorded between two `ctrl+alt+s` presses. Each stop transcribes the segment against the STT member immediately and appends its text to the open review dialog (the dialog content is the source of truth, so manual edits survive every append; the prompt is built from repeated segments — segmented dictation); `esc` in the dialog discards all segments. The 5-minute recording cap applies per segment. This model replaced the one-capture-one-transcript flow and the rejected second chord idea (pause/wait) — nothing is ever paused; every press ends a capture.
_Avoid_: pause, wait, take, transcript buffer (the review dialog holds the accumulated text; there is no separate buffer).

**dictation sidecar**:
The dictation web page the STT member serves on its published loopback port: the browser records audio, posts it to the same member, and shows the transcript with a copy button; pasting into the OpenCode web composer stays manual, because the web client runs only built-in GUI plugins. Opened from the Open Workspace card's mic button — rendered for a running dictation-enabled workspace (stored truth), resolving the member's live published port on click (never persisted, the pair-link pattern) and refusing with a toast when the sidecar is down.
_Avoid_: STT web UI, recorder page.

### HIL & hardware

**HIL mode**:
The hardware-in-the-loop workspace mode (recorded as `hil_mode` in the container modes): `start.sh` passes USB oscilloscope and serial MCU devices through to the workspace container — the scope via the USB device mirror, serial devices via the HIL device directory, an onboard UART via a classic device bind. A per-workspace toggle like the dictation toggle, applied on next container start (ADR 0047).
_Avoid_: hil flag, USB passthrough (reads as the whole USB bus).

**live mount**:
A host directory bind-mounted into the container whose contents stay live: udev-made changes on the host (new or removed device nodes) are visible inside the running container immediately, without a restart — possible because the mount is pinned to the directory inode, which the udev rules never delete.
_Avoid_: hotplug mount, dynamic mount.

### WebUI screens & controls

**WebUI**:
Primary user interaction method: the browser interface served by the single Go binary `oc-sandbox` on `127.0.0.1` behind a per-launch tokenized URL (embedded via `go:embed`), covering workspace management end-to-end (spec §7). The terminal shows only the minimal launcher face (BubbleTea): full tokenized URL, Open WebUI button, Quit. The former full BubbleTea TUI was flipped away (#151/#98) and deleted after the B-list parity gate passed (#162/#163); the earlier gum/bash TUI (`start-tui.sh`) was deleted the same way after the entry-point flip (#99).

**draft**:
A WebUI form's unsaved values, kept for the lifetime of the browser tab so leaving a screen and returning restores what the user typed. A draft belongs to one form and, where the screen selects a subject, one workspace or catalog entry; it holds the fields the user changed from the server-rendered defaults (a tracked field keeps its value across server echoes), and tokens are included because a draft never leaves page memory. It is dropped on a confirmed save, removal of its subject, or tab close; a failed save keeps it.
_Avoid_: entry (a catalog entry is stored data), form state, session state, autosave.

**build plan (New Workspace)**:
Recorded Build now / Build later radio choice of the New Workspace form: while the selected set's image is missing, an inline "Image build" row sits directly under the toolchain rows (existence memoized per set tag for row visibility; create re-checks fresh), with the honest cost line from the cached markers — counts of cached/missing members, never time estimates. The create confirm popup lists it ("image build: <members summary>") and the Create button executes it: Build now runs build-images.sh (missing components + assembly), revalidates the set image, then proceeds; Build later registers the workspace stopped (deferred build). While the create chain runs (build, init, credentials), the New Workspace view streams every step into an embedded log pane below the form card — the form stays visible but inert until the chain ends; the pane stays readable after a failure. Replaces the former create-time Build now / Build later / Go back prompt (Go back dropped — the form itself is home); the start-time prompt keeps its Go back.
_Avoid_: build prompt (start-time prompt unchanged), build wizard.

**server-stopped screen**:
The browser screen an open WebUI tab ends on when the WebUI server is gone: pushed best-effort via SSE on quit, and rendered by the client itself when reconnect attempts exhaust (hard crash, no push possible). It reads "server stopped — relaunch oc-sandbox" and never auto-redirects or reconnects — the per-launch token dies with the process, and the relaunched instance opens its own fresh tab. One screen for both causes.
_Avoid_: dead tab, stale tab, reconnect prompt.

**display mode**:
The WebUI's Standard/Advanced presentation switch: a segmented control in the header of every screen, persisted as `display_mode` (`standard` / `advanced`, default `standard`) in global_config.json, applied immediately by reactive re-render with no reload. Standard preselects at creation, hides preset rows everywhere and hides the advanced-only menu entries (Proxy, Export / Restore Config); Advanced always reveals the stored values — presets, not pinning: the stored sandbox_config.json is the single truth, and Advanced edits of Standard-hidden options are sticky.
_Avoid_: theme (dark/bright colors are a separate toggle), fixed mode (nothing is fixed; rows are preset and hidden).

**change workspace settings**:
WebUI flow (Settings → Workspace Settings) re-editing the full stored settings set (bundle row and toolchain multi-select, modes, VCS, AI provider, proxy toggle) for any registered workspace, including running containers and workspaces with incomplete first-run setup. Changes are persisted to sandbox_config.json immediately and take effect on next container start; no live-apply.
_Avoid_: project settings (the pre-rename label), edit settings, live settings.

**revisit sequence**:
The shared prefilled settings chain (bundle and toolchain selection → modes → VCS → AI provider, plus proxy) used by both the change-workspace-settings flow and the failure-recovery retry path; one implementation, reachable from either entry point.
_Avoid_: settings redo, reconfigure loop.

**embedded log pane**:
WebUI region streaming live output of long-running container operations (build/start/stop/delete/first-run) while the app stays interactive elsewhere, replacing the bash "simple status messages" UX. Rendered on the screen that launched the op — the New Workspace create chain (build/init/credentials steps), the Images screen's build/delete, the Proxy screen's member ops, the uninstall/update/settings flows — as an op-keyed block the task manager's streamed lines feed over SSE.

**background op**:
Long-running operation through the task manager (the op queue): workspace start/stop/delete/restart/adopt, image build/delete, the New Workspace create chain, first-run setup, proxy member ops, VCS login, uninstall, and update. The confirm POST answers a JSON sidecar carrying the op id at once; streamed lines ride SSE into the embedded log pane, the owning row shows the busy marker (◌ op running), and every other confirm on the same key refuses while an op is queued or running — one op at a time per key (the workspace's container name; one shared key for images), parallel across workspaces. Navigation stays free while it runs; completion surfaces through the SSE re-render (statuses flip truthful only after verified state). Config export/restore is synchronous, never an op.
_Avoid_: background task (the full TUI's name), export op (config export/restore is synchronous).

**confirmation popup**:
Shared centered modal (shell package) shown over the dimmed card to confirm a triggered action before it runs. Keyboard: ←/→/Tab switch buttons, Enter activates the focused button, esc/q cancels anytime. Pointer: click outside cancels; default focus is Cancel. One-line title + one context line per action; fires only when no op is queued/running. Applied to Create Workspace (content summary with Confirm/Back), Restore Config, Build (Container view button/card double-click), Uninstall (after the typed confirm, on button click, red Confirm), Update (update menu, plain Confirm, glossary "update menu"), and Remove workspace from list (Edit Workspace settings removal pane, red Confirm). Quit keeps the existing guarded-exit footer prompt; start-time Build-now prompt (Build now / Build later / Go back) stays separate.
_Avoid_: yes/no dialog (Create Workspace uses Confirm/Back), exit prompt (reserved for guarded exit).

**card start buttons**:
The Open Workspace card's start-button row (Web / OpenCode / Pi / Console; OpenCode, Pi and Console are Advanced-display — Standard shows Web) that chains start + access in one gesture: clicking a button starts a stopped container, waits for verified success, and lands in the chosen variant — no separate access prompt. On a running container the chosen variant is entered directly (Web announces a fresh pair link, never a browser; OpenCode/Pi/Console open a host terminal window). The Pi button renders only when the stored toolchain set carries `pi-agent`, between OpenCode and Console; a pending first-run setup session disables all four with the refusal title. The start-option row is retired (ADR-0033) — the card buttons own the variant.
_Avoid_: access prompt (removed from the card flow), per-card start menu.

**card icon grid**:
The Open Workspace card's fixed 3×2 button grid anchoring the card's top-right corner: top row empty cell / mic / star, bottom row settings / restart / stop. Slots are fixed — the top-left cell is always empty, an absent mic (stopped or dictation-off card) leaves its cell empty, and the star never shifts. A layout-only reflow of the card's five existing icon buttons: same actions and handlers, keyboard and screen-reader order follows the visual row-major order.
_Avoid_: icon cluster (the pre-grid one-row toprow layout), flow wrap (slots are placed explicitly, not wrapped).

**card last-used row**:
The Open Workspace card's second content row: the registry's last_used stamp rendered as a relative date — `never used` (no stamp), `a while ago` (unparseable stamp), `just now` (under a minute), `n min ago`, `nh ago` (under a day), `nd ago` (up to six days), else `on YYYY-MM-DD`; never a raw timestamp.
_Avoid_: path row (superseded), last open date, Today/Yesterday bucketing (the renderer has no same-day/next-day cases).

**muted card frame**:
Frame treatment of unselected cards in the card grids: the rounded border renders in the unfocused border color instead of the accent (workspace cards via `shell.CardMuted`). Content is untouched; only the frame is muted.
_Avoid_: dimmed card (reserved for modal popup overlay), disabled card (buttons of unselected cards still select).

**panel**:
The WebUI's raised surface object (Signal design language, prototype variant C): a rounded card sitting in soft elevation (shadow, never a hairline outline) grouping one screen segment; the segments inside are separated by hairline rules, not per-segment boxes. The catalog screens' add forms render as their own small panels.
_Avoid_: card (Workspace › Open's per-workspace object with the bundle accent bar), unit (the Containers screen's grey strip), box.

**row**:
One full-width segment of a panel: icon tile (a Lucide glyph on the accent hue), title with sub line, right-aligned actions — separated from sibling rows by a hairline. Never the left sidebar menu (text-only by design) and never the Standard/Advanced control.
_Avoid_: entry (a generic form or list item), unit (the Containers screen's strip), line.

**switch**:
The WebUI's on/off control for boolean rows: a 36×21 pill with a sliding knob (prototype variant C) that replaced the former checked-pill checkbox; implemented as pure CSS on the underlying checkbox, so form semantics stay.
_Avoid_: toggle button, checkbox pill, on/off selector.

**sidebar count pill**:
The small numeric pill at the right edge of five left-sidebar menu entries — Workspace › Open (registered workspaces), VCS Tracker (tracker catalog entries), AI-Provider (provider catalog entries), Containers (running sandbox containers), Images (sandbox-family images — the screen's own row count, base/components/sets included, infra and Legacy never counted). Always rendered, 0 included; all five numbers ride one counts fetch per navigation. A count the server cannot produce fresh keeps the pill's last value rather than breaking the sidebar (unreadable workspace registry); the podman-backed counts read fresh-or-zero, exactly what their own screens render on the same failure. A count always mirrors what the entry's own screen would list.
_Avoid_: badge (the footer update-available banner is a separate object), menu counter.

### Launcher & terminal

**host terminal window**:
A terminal window oc-sandbox opens on the host to host an interactive session that must live in a real terminal: the console/OpenCode/Pi start variants launched from the WebUI (the last opens the Pi TUI), and the first-run setup's skills stage, whose window opens automatically when the stage arrives. Windows Terminal via `cmd.exe` interop runs it on WSL (`wt.exe wsl.exe --exec bash <script>`; the default distro, the same assumption the Start-menu shortcut makes — ADR 0015), with the Linux probe list and the OC_SANDBOX_TERMINAL override still available; when no window can be opened (headless machine, SSH), the WebUI shows the exact copyable command instead and the session stays pending until it completes in the user's own terminal or is cancelled.
_Avoid_: terminal handoff (the deleted full TUI's suspension mechanic — never a WebUI feature), in-browser terminal, popup.

**pair link**:
One-time web sign-in link printed by `opencode pair` (v2): opening it in a browser signs the session in (30-day session after that; links expire in 5 minutes). The WebUI's web access runs `opencode pair --url http://<published-host>` inside the container so the link carries the reachable published authority, fetched fresh at every web access and opened in a new tab within the click (a plain-URL fallback appears when pairing fails). Not a stored credential; nothing about it is persisted. If pairing fails (or the access is part of first-run setup), web access falls back to announcing the plain web URL.
_Avoid_: web URL (the plain published URL alone does not sign in), login URL, Login WEB button (the full TUI's pair-link button — the WebUI opens the tab within the click).

**console session**:
Interactive bash shell attached to a running container via `podman exec -it --user dev <container> bash`, chosen by the WebUI at access time. Independent of the configured start option (launch behavior) and of any other session already inside the container.

**Launcher face**:
The minimal terminal face of `oc-sandbox` (BubbleTea, Charm libraries: BubbleTea application/controller and Lip Gloss styling): the tokenized WebUI URL line, the **Open WebUI** button (covers a closed tab or a failed auto-open), and **Quit** with the guarded exit and the containers prompt. The sole terminal face since the WebUI-first flip (#151) and the full-TUI deletion (#163); gum remains in use by the helper scripts only.
_Avoid_: GPU TUI, full TUI (deleted).

**terminal minimum size**:
_Removed with the full-TUI deletion (#163):_ the BubbleTea TUI's too-small overlay guard (80×24) and the startup grow request went with it; the launcher face is a tiny altscreen view with no layout minimum.

**start variant**:
The access a single open-workspace start resolves to: one of console, OpenCode TUI, Pi, or Web. The stored `start_option` is retired as a selector (it stays stored as `web`, ADR-0033 — the card buttons own the variant); the clicked card start button picks the variant for just that start (e.g. Web on a workspace without a published web port launches the container with --start_web) without touching the saved settings. Web picked while a container runs without a published 4096 port adopts web: the running container is replaced with a verified --start_web relaunch (verified stop → start, one attempt per access chain) — a console container can never switch to web live.
_Avoid_: access mode, session kind, per-start override.

**minimal TUI launcher**:
The binary's terminal face after the WebUI-first flip (end state of the WebUI-first effort): exactly two buttons — Open WebUI and Quit — with the URL/status line beneath them (one blank line apart), showing the running WebUI's full tokenized URL, and the status-prompt line at the bottom. The embedded WebUI server starts at binary launch and stops on quit; all workspace management lives in the WebUI, and the update check with its badge/menu moves there too (version stays reachable via `--version` and WebUI Settings). A second concurrent launch detects the already-running WebUI and exits with a pointer to that session's window.
_Avoid_: start screen (nothing is started — the server runs from launch), Start WebUI button (renamed Open WebUI).

**Open WebUI button**:
One of the minimal TUI launcher's two buttons: (re)opens the WebUI tab in the browser. The tab auto-opens at binary launch; the button covers a closed tab, a failed auto-open (headless machine, SSH), or later re-entry — opening via the platform opener (`xdg-open` / macOS `open` / Windows `cmd /c start`; WSL: `wslview`, else the `cmd.exe` start interop — see browser opener), with the URL left in the TUI for manual copy when the opener fails.
_Avoid_: Start WebUI (the webserver is not started by the button), Login WEB button (the per-workspace pair-link button of the full TUI).

**browser opener**:
The platform browser open of the launcher face (opener package): Linux `xdg-open`, macOS `open`, Windows `cmd /c start`. On WSL the Linux-GOOS binary probes the Windows interop binaries first — `wslview` (wslu), else `cmd.exe /c start` — because a WSL distro without xdg-utils/WSLg opens nothing through `xdg-open` while the interop binaries reach the Windows default browser (the still-clickable URL in the terminal is the manual-copy backup). With no interop binary offered, the `xdg-open` attempt stays (WSLg covers it when present); its failure surfaces the copy fallback.
_Avoid_: WSL browser (not a separate tool — the same §3 opener, WSL-aware).

**per-launch token**:
The unguessable token carried in the WebUI's URL path, generated fresh at every binary launch and validated per request; never persisted, it dies with the process, so tokenized URLs from a previous launch are dead. Always visible in the minimal TUI launcher's URL/status line for manual copy.
_Avoid_: pair token (opencode's one-time pair-link token, unrelated), stored credential.

**quit containers prompt**:
The minimal TUI launcher's quit question, "Stop N oc-sandbox container(s) before quitting?", answered by three buttons: Yes (stop via the graceful stop-container flow), No (default — leave them running; detached containers outlive the launcher; an agent may be mid-task), and Cancel (abort the quit). Keyboard: focus starts on No, Tab/arrows cycle, Enter/Space activate, with `y`/`n`/`esc` as one-key shortcuts; mouse: clicks land on the rendered buttons. Scope is every running oc-sandbox container (name-convention discovery). Runs after the guarded exit (background work → press quit again, or its Cancel button); when quitting, the WebUI server pushes a best-effort server-shutdown event so open browser tabs end on a "server stopped — relaunch oc-sandbox" screen instead of a dead connection.
_Avoid_: exit prompt (the guarded-exit footer prompt), confirmation popup.

### Install & update

**install script**:
Script that downloads and sets up the opencode-sandbox files to a designated installation directory.

**installation folder**:
Directory where opencode-sandbox files are stored, defaulting to `$HOME/.oc-sandbox` but configurable via `--install_path`.

**bash one-liner**:
Single bash command that downloads and executes the install script from GitHub.

**latest release**:
The most recent regular (non-prerelease) release on GitHub, used as the default version for installation and as the regular Update's target; prereleases are excluded (see prerelease, latest prerelease).

**prerelease**:
A GitHub release marked pre-release by the release tooling (create-release.sh --pre-release); never part of the regular update stream — excluded from latest release by GitHub's own definition, never a footer-badge trigger, reachable only through the update menu's prerelease row (see latest prerelease). An installed prerelease tag in the VERSION file makes the regular Update the exit hatch: the latest release is offered whenever the tags differ, up or down (see version comparison).
_Avoid_: pre-release (spelling — the literal create-release.sh flag name excepted), beta, nightly, prerelease channel (the stream-name reading; "channel-aware" as an adjective stays fine).

**latest prerelease**:
The most recent prerelease on GitHub — newest created, the first marked entry of the releases list — captured by the update check alongside latest release; the update menu renders its prerelease row only while it is strictly newer than the latest release (ignoring the prerelease suffix), and Update to prerelease always targets it, whatever is installed — the danger confirm with its warning line gates it, and the footer badge never fires for it.
_Avoid_: newest prerelease, prerelease channel, beta build.

**update mode**:
Installation behavior when the installation folder already exists; interactively prompts [y/N] to confirm the update, or runs non-interactively when the caller pre-confirms (WebUI-invoked updates).

**version flag**:
Optional `--version` parameter to install a specific release tag instead of latest.

**VERSION file**:
Install-folder marker holding the installed release tag, rewritten by the install script on every install and update; the version shown in the update menu comes from it, falling back to the binary's compiled version when absent.
_Avoid_: version number, release tag (the tag value itself).

**update check**:
server-side background query of the latest GitHub release plus the latest prerelease, run at every startup (webserver start and the launcher's face) and on the update card's Check now, compared against the installed version; failure (offline, rate limit) is silent and leaves no badge and no prerelease row, and the result is never persisted between runs; the footer badge stays keyed to the regular stream only.
_Avoid_: auto-update (nothing is installed automatically), update detection.

**update menu**:
Settings sub-tab directly left of Uninstall, showing installed and available oc-sandbox versions with the Update action behind the confirmation popup (ADR-0021); while a latest prerelease strictly newer than the latest release exists, a prerelease row offers Update to prerelease behind the danger confirm (red Confirm, warning line: prereleases may be unstable; the regular Update returns to the latest stable release); an installed prerelease keeps a persistent prerelease-build note on the card; while an update is available, a footer badge appears that jumps here on click, and after an update the menu notes that restarting oc-sandbox applies it.
_Avoid_: update tab, upgrade menu, beta menu.

**update phase**:
The state of the self-update surface, one of `up-to-date`, `available`, `installing`, `applied`, `failed`: the footer banner and the update card render from it. `available` carries the badge; `installing` means the update op is running (the task queue accepts nothing else until it ends); `applied` is installed-but-not-running — the banner clears, and the persistent "Update installed — restart oc-sandbox to apply" note stays on the update card, with a completion toast; `failed` keeps the error visible until the next attempt.
_Avoid_: update state, badge status.

**github API fallback**:
Uses GitHub releases API to detect latest release; falls back to HTML scraping if API fails.

**git clone method**:
Uses `git clone --depth 1 --branch <tag>` for clean repository handling.

**fallback method**:
If git is not available, downloads release tarball from GitHub as alternative.

**cleanup**:
Removes `.git` directory after installation to save space and prevent accidental git operations.

**executable permissions**:
Automatically sets executable permissions on all `.sh` files during installation.

**update prompt**:
When installation folder exists, prompts user with [y/N] (default no) to confirm update.

**temporary directory**:
Uses system temp directory (`/tmp` or `$TMPDIR`) for downloads and extraction; cleans up after installation.

**verbose output**:
`--verbose` flag enables detailed logging; default is minimal progress information.

**permissions**:
Never uses sudo automatically; fails with clear error messages on permission issues.

**network retry**:
Retries network operations automatically 3 times with exponential backoff before failing.

**disk space check**:
Validates minimum 500MB available disk space before starting installation.

**convenience artifacts**:
The two launcher-bits the install script creates by default so the tool is reachable everywhere: the entry-point symlink and the desktop shortcut. Both are opt-out, never fail the installation, and can be deselected individually via `--no_symlinks` / `--no_shortcut`.
_Avoid_: convenience features, extra flags.

**symlinks**:
The symlink artifact of the convenience artifacts: a single symlink `oc-sandbox` → `bin/oc-sandbox` (the binary) in `$HOME/.local/bin` for easier command access. Created by default; deselected with `--no_symlinks` (the former opt-in `--symlinks` flag is accepted as a no-op). Desktop shortcut points at the binary too. Default entry point since the parity-gate flip (#98); the former `--bash-tui` escape hatch went away with the bash TUI deletion (#99, ADR-0020).

**color output**:
Install script output uses plain text only for maximum compatibility. Helper scripts may use gum for prompts (e.g. the uninstall wizard's red confirmation input), with plain-text fallback; the launcher face renders via Lip Gloss.

**exit codes**:
Standard exit codes: 0 (success), 1 (general error), 2 (user abort), 3 (missing dependencies).

**configuration preservation**:
During updates, the preserve list is root-level flattened runtime paths: `toolchains/custom/` and `toolchains/snapshots/` are always-keep (never prompted — user-authored and pristine backups), `proxy/allowlist.txt` is prompted default-keep, `searxng/settings.yml` is preserved; everything else in the installation folder is wholesale-overwritten (recipes/, manifest.json, base.Dockerfile included — pinned-version refreshes arrive via these rewrites).

**shell compatibility**:
Written for bash specifically (`#!/usr/bin/env bash`) for cleaner syntax and better feature support.

**dependency checking**:
Checks for required tools: curl or wget, tar, grep, awk, sed; fails with clear error if any missing.

**user prompts**:
Uses basic `read -p` prompts with explicit Enter key instructions.

**help documentation**:
Supports `--help` flag showing usage, available flags, and examples.

**curl fallback**:
Bash one-liner prefers `curl` but falls back to `wget` if curl is not available.

**script execution**:
Bash one-liner uses pipe directly (`curl ... | bash`) for simplicity; security implications documented.

**installation validation**:
Validates key files exist and are executable after installation; reports issues if found.

**progress indicators**:
Uses simple status messages during operations; no progress bars or spinners.

**signal handling**:
Handles SIGINT (Ctrl+C) gracefully to clean up temporary files before exiting.

**symlink creation**:
Creates a single entry-point symlink `oc-sandbox` → `bin/oc-sandbox` (the binary, default since the parity-gate flip #98) unless deselected with `--no_symlinks`; removes stale symlinks in `$HOME/.local/bin` pointing into the install path first (ADR-0020). Fail-soft: a failing symlink (e.g. unwritable `$HOME/.local/bin`) warns with a manual `ln -s` hint and continues the installation.

**symlink overwriting**:
Overwrites existing symlinks without prompting (default behavior; deselect with `--no_symlinks`).

**temporary file naming**:
Uses random names with `mktemp` for temporary files to avoid conflicts.

**error message paths**:
Uses absolute paths for all error messages to avoid confusion.

**logging**:
Only outputs to stdout/stderr; no log files created during installation.

**github API authentication**:
Stays unauthenticated for simplicity; handles rate limit failures gracefully with fallback to HTML scraping.

**user agent**:
Sets a simple user agent identifying the opencode-sandbox install script for GitHub API requests.

**version comparison**:
The update check's comparison of the installed release tag against the latest regular release; channel-aware: an installed prerelease offers the regular Update whenever the tags differ, regardless of direction (the exit hatch back to stable — suffix-blind equality never reads as up-to-date), a stable install compares by numeric segments (older means offered, newer or equal means up-to-date), and non-comparable or unknown tags count as outdated (update offered). The interactive install script itself still prompts regardless of versions.

**special file handling**:
The update flow's file-disposition rules (ADR 0044): preserve checks run against the flattened runtime layout (`$target_dir/toolchains/custom/`, `$target_dir/searxng/settings.yml`, …), never `dist/`-prefixed paths — the former `dist/`-prefixed checks missed real flattened installs and clobbered user-edited searxng settings (fixed alongside the toolchain-sets cutover, install tests follow); see configuration preservation for the list itself.

**post-installation message**:
Shows brief reminder about system requirements (podman, etc.) and suggests next steps after successful installation.

**uninstall wizard**:
Guided WebUI flow in Settings (warning screen with running containers and their stop commands, option checkboxes for symlinks/config/backup, summary screen with a typed `uninstall` confirmation). Every screen can be cancelled; the choices are mapped to uninstall.sh flags and run with `--force`.

**UNINSTALL confirmation**:
Typed text confirmation required on the uninstall summary before anything is removed; rendered as a red gum input when gum is available, plain `read` fallback otherwise.

**skipped files**:
Files that could not be removed during uninstallation because of missing permissions; tracked during removal and reported at the end with a hint to clean them up manually (e.g. with sudo).

**desktop shortcut**:
OS menu launcher for oc-sandbox created by the install script by default (one of the convenience artifacts, opt-out via `--no_shortcut`); exactly one platform-appropriate artifact per OS: a `.desktop` file named `oc-sandbox.desktop` with `Terminal=true` under `$HOME/.local/share/applications/` (Linux), a `.lnk` named `OC Sandbox.lnk` in the current Windows user's Start Menu written from inside WSL (Windows), or a minimal `.app` bundle named `OC Sandbox.app` in `~/Applications` (macOS). Display name is `OC Sandbox` on all platforms. Independent of symlinks.

**shortcut flag**:
The former opt-in `--shortcut` parameter on the install script, now accepted as a no-op: the desktop shortcut is created by default and only deselected via `--no_shortcut`; it overwrites an existing artifact silently on re-install.

**shortcut removal**:
Uninstall path for desktop shortcuts, offered as a wizard checkbox mapped to an uninstall.sh flag; removes shortcut artifacts pointing into the installation folder.

**shortcut icon**:
Icon material for the desktop shortcut, provided under `dist/icons/` in platform subfolders (`linux/`, `windows/`, `macos/`) and processed at shortcut creation time: Linux installs the bundled hicolor PNG set into `$HOME/.local/share/icons/hicolor/` and the `.desktop` file references it by bare theme name (`Icon=oc-sandbox`, no path); Windows copies `icons/windows/oc-sandbox.ico` to `%LOCALAPPDATA%\oc-sandbox\oc-sandbox.ico` and points the `.lnk`'s `IconLocation` there (the Start Menu shell cannot render icons from `\\wsl.localhost\...` UNC paths; UNC is only a fallback); macOS generates the `.icns` from `icons/macos/oc-sandbox.iconset` with `iconutil` at install time and embeds it in the `.app` bundle. Missing icons never fail the shortcut — it is created without one.

**hicolor icon install**:
Linux shortcut step copying `icons/linux/share/icons/hicolor/` into `$HOME/.local/share/icons/hicolor/` so the desktop entry resolves `Icon=oc-sandbox` through the icon theme. Best-effort: failures fall back to an icon-less shortcut.

**icns generation**:
macOS shortcut step converting the bundled `.iconset` to `AppIcon.icns` using `iconutil` (ships with macOS); on failure the `.app` is created without an icon.

**release-time build**:
Cross-compilation of the Go TUI happens in create-release.sh before the orphan release branch is cut: `dist/bin/oc-sandbox_<goos>_<goarch>` (linux/darwin × amd64/arm64, CGO off), tag injected via `-X main.Version`. Go source lives at repo root outside `dist/` and never enters the release branch. `dist/bin/` is gitignored.
_Avoid_: committing binaries, duplicating Go source into dist/.

### Config & storage

**sandbox_config.json**:
Per-workspace configuration file stored in `<workspace_root>/.opencode_config/` containing the workspace's toolchain set, modes, auto-start options, CBM settings, and setup completion status.

**global_config.json**:
Global user preferences stored in `$HOME/.config/oc-sandbox/` containing `default_workspace_path` and user-specific settings not tied to individual workspaces.

**credential file**:
Workspace-local VCS or AI secret configuration stored separately from the tool's global metadata, with restrictive permissions and excluded from general configuration backups. AI provider tokens live one file per provider id under `.opencode_data/credentials/` and are referenced from `opencode.json` via the v2 `{file:...}` substitution (ADR 0025), not in `auth.json`.

**atomic config write**:
Configuration update method using temporary files and atomic rename operations to prevent corruption during crashes, with automatic backup creation.

### Hardware in the loop

**HIL mode**:
Start-time workspace mode for hardware-in-the-loop testing: host-side udev rules (99-hil.rules) map the rig's USB oscilloscope to a bus anchor (`/dev/scope0`) and serial MCU devices to nodes under `/dev/hil`, and the sandbox start mounts them live into the container (scope bus dir, `/dev/hil`, `ttyAMA` devices). Enabled per workspace via the modes toggle in Workspace Settings or `--hil_mode`; applies only at container start (see next-start apply).
_Avoid_: human-in-the-loop approval gates — those must not be abbreviated HIL (the embedded-edition prototype's usage is the wrong term).

**rig**:
The live bench hardware under test — MCU(s), oscilloscope, probes, wiring, voltages. What HIL mode exposes to the sandbox and what the hardware-in-loop discipline operates on.
_Avoid_: bench (the workbench/setup as a whole), device (each rig member is a device, not the rig).
