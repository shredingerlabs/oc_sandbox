# Credential broker member — git + AI-provider proxy pod member (concept sheet)

**Date:** 2026-12-07
**Status:** Concept — pre-grilling, nothing decided, no code changed.
**Scope:** A fourth per-workspace pod member (ADR 0029 pattern) that holds the VCS token and the AI-provider keys and brokers their *use* to the workspace container, so the agent can never read them. Input for a grilling session; the open questions in §9 are the frontier.
**Companion facts:** gathered from the repo + GitHub/GitLab/OpenCode docs on 2026-12-07 (see §10/§11 — verified vs unverified is marked).

## Executive summary

Today three secret classes sit bind-mounted inside the agent container, one `cat` away: the VCS token (`.git_local/`), the AI-provider keys (`.opencode_data/credentials/`) and SSH keys (`.ssh_local/`). OpenCode permission rules only catch accidents; they are pattern-based and bypassable. The concept: one small pod member — `oc-broker-<container-id>`, ADR 0029 shape, pod-internal `127.0.0.1:<port>` — that alone mounts the secret dirs and exposes three narrow surfaces: a token-injecting git smart-HTTP proxy, a header-injecting MCP forwarder, and an Authorization-injecting OpenAI-compatible forwarder for AI providers. The agent can *use* the credentials within those surfaces but never *read* them. This is deliberately not a vault: secrets stay plaintext on the host, only the container boundary moves. It reverses an explicit out-of-scope decision (`specs/tui-workflow-and-credential-safety-spec.md:84`, "credential manager / secret vault") and costs roughly 1.5–2.5 weeks. Gate question first (§9 Q1): is prompt-injection credential theft in the threat model at all?

## Problem — what the agent can read today

All bind mounts from `dist/scripts/start.sh:1055-1062`, all rw except `.ssh`:

| Secret                      | Host location                       | In container at                                | Read via                                                 |
| --------------------------- | ----------------------------------- | ---------------------------------------------- | -------------------------------------------------------- |
| VCS PAT (credential bridge) | `.git_local/credentials`            | `/home/dev/.git_local/credentials`             | `cat`, `git credential fill`                             |
| gh token                    | `.git_local/gh-cli/hosts.yml`       | same dir                                       | `cat`, `gh auth token`                                   |
| glab token                  | `.git_local/glab-cli/config.yml`    | same dir                                       | `cat`                                                    |
| AI-provider keys            | `.opencode_data/credentials/<slug>` | `/home/dev/.local/share/opencode/credentials/` | `cat` (referenced from `opencode.json` via `{file:...}`) |
| SSH private keys            | `.ssh_local/id_*`                   | `/home/dev/.ssh` (ro)                          | `cat`                                                    |

- `dist/templates/git_local/gitconfig:34-35` makes git itself read `.git_local/credentials` (`credential.helper = store`), so the token must be agent-readable for plain `git push` to work.
- gh/glab ship in the base image (`dist/toolchains/base.Dockerfile`), so the agent uses them directly with full token authority — no per-operation gating.
- The README "Security principles" claim "strictly separates code from secrets" holds on the *host*; from the agent's seat inside the container there is no separation.
- Consequence of any read: the secret transits the model context (and provider) and can be committed, logged or exfiltrated. PATs are long-lived and account-wide — theft survives the session and is invisible until revocation.

## Proposal — one more pod member

### Shape

- `oc-broker-<container-id>`, started in the pod-creation block of `start.sh` exactly like the searxng/proxy/stt members (`start.sh:924-961`), no publishes (pod-internal only — host exposure stays loopback-only).
- In-pod loopback constant, e.g. `127.0.0.1:8095` (8080 searxng and 8090 stt taken; host scan range starts at 8091, pod-internal constants never collide). Reaches the agent container because pod members share the pasta namespace (ADR 0029); `NO_PROXY` already covers `127.0.0.1` (`start.sh:489`), so it works under `--use_proxy` too.
- Lifecycle rides the pod's deterministic recreate (`start.sh:860-861`); offline starts (`--offline`, no pod) simply get no broker — no git-remote ops, no MCP, which offline already implies.
- Image: ~one small Go binary (stdlib `httputil.ReverseProxy`) on a minimal base — same weight class as `oc-proxy`. The repo is already a Go repo with a release-time binary build (ADR 0020); the broker binary rides that path. Not a toolchain recipe — an infra image like searxng/stt (outside the ADR 0045 pin-splice machinery, but the glab pin *moves* here, see Q8).

### Surfaces

1. **Git transport (HTTPS, token-injecting).** `start.sh` passes env-only git config so `url."http://127.0.0.1:8095/git/<host>/".insteadOf = "https://<host>/"` for the workspace's tracker host. The broker adds the auth header per host and forwards to the real host over TLS. `git clone/fetch/push` in the agent container — including the first-run in-container clone — work unchanged, token never present. Public clones from *other* hosts are untouched (no rewrite for them).
2. **MCP forwarder.** Same broker, path `/mcp`: forwards to the tracker's MCP endpoint with the token header injected — GitHub remote MCP (`api.githubcp.com/mcp`, PAT as `Authorization: Bearer`) and GitLab's native MCP (`<host>/api/v4/mcp`). OpenCode gains `mcp.servers` entries of `type: "remote"` pointing at the broker (precedent: context7 in `dist/templates/opencode/opencode-basic.json:25-28`). No MCP server software runs in the broker — nothing new to pin. -> Issue: no gitlab mcp on onw gitlab!
3. **AI-provider forwarder.** Provider entries in `opencode.json` get `settings.baseURL = http://127.0.0.1:8095/ai/<slug>/v1` and a placeholder `apiKey`; the broker maps the slug to the real endpoint (both stored next to the keys in the member-only mount) and injects the real `Authorization` header. Every provider is OpenAI-compatible by design (ADR 0022), so one mechanism covers all. The models-discovery plugin and OpenCode itself call the same `baseURL`, so they are covered automatically.

### Enforcement the broker can apply (and the agent cannot override)

- **Repo-path allowlist for git:** only the paths git needs (`/*/info/refs`, `/*/git-upload-pack`, `/*/git-receive-pack`, LFS) — *not* the REST API — and optionally only the workspace's recorded `repo_url` (`sandbox_config.json`).
- **Pinned MCP headers:** read-only flag and toolset selection set by the broker, not the client (GitHub remote MCP exposes `/readonly` + toolset headers; GitLab exposes `X-Gitlab-Enabled-Mcp-Server-Toolsets`). Write tools additionally land under OpenCode's per-tool permission `ask`.
- **Provider endpoint allowlist:** only the endpoints in the workspace's provider config.
- Host-side secret storage is unchanged (same dirs, same 600 perms, same backup exclusion) — only *which container mounts them* changes, so there is no on-disk migration (ADR 0044 lazy-migration style). `configure-workspace.sh vcs-credentials` and the provider writer keep writing the same files; the agent container just stops mounting them.

## What it would improve

- **Token value becomes unreadable** in the agent container: `cat`, `gh auth token`, `git credential fill`, `env` all come up empty. Cannot be committed, logged or pasted into model context.
- **Git authority can be confined** to the one allowlisted repo — an injected agent cannot push to your other repos (classic PATs are account-wide; this narrows what the stolen *authority* can do in-session).
- **MCP becomes enforceably narrower** than today's full-power `gh`/`glab` shell: read-only default, toolsets pinned, per-tool asks.
- **Covers all three secret classes that matter per Q2** (VCS + AI keys; SSH optional) with one mechanism.
- Pattern matches the industry direction ("auth-injecting egress proxies" for agents); no new trust anchor — the broker is our own ~250-line binary, auditable in one sitting.

## What it would NOT improve

- **In-session abuse stays possible.** An injected agent can still `git push` (within the allowlisted repo) and call write MCP tools that pass their `ask`. The broker protects the *credential*, not the *authority* — it converts "steal the permanent key" into "misuse the session".
- **Private-code exfiltration via allowed reads** (MCP repo tools, `git fetch`) is unchanged.
- **Secrets at rest on the host stay plaintext** — same as today; not a vault, no encryption, no rotation.
- **The broker's path filter becomes a security boundary**: a loose filter silently hands the agent full API access with no permission prompts; it needs its own tests as a seam.
- **New dependency chain:** clone/push/MCP/AI calls all require the member to be up; a broker crash fails git and AI traffic mid-session (pod recreate self-heals at next start).

## Costs and risks

| Piece                                                                                                                                           | Rough effort |
| ----------------------------------------------------------------------------------------------------------------------------------------------- | ------------ |
| Broker binary (3 surfaces, allowlists, header pinning) + tests                                                                                  | 2–3 d        |
| Image, pod-member start, `insteadOf` env, mount split in `start.sh` + bash tests                                                                | 1–2 d        |
| VCS-login exec target moves (`internal/webserver/vcslogin.go`) + Go tests                                                                       | 1 d          |
| `opencode.json` MCP + provider `baseURL`/`apiKey` wiring (writer + lazy migration)                                                              | 1–2 d        |
| ADR (new; amends 0006/0035/0010), README security principles, GLOSSARY (credential bridge narrows; new term), dist/README, docs/index.html §5.2 | 2–3 d        |
| **Total**                                                                                                                                       | **7–11 d**   |

- Reverses `specs/tui-workflow-and-credential-safety-spec.md:84` (out-of-scope: "credential manager, secret vault, or encryption layer") — the grilling must own this reversal explicitly.
- Human regression: `gh`/`glab` stop working in the workspace terminal (no token there). Mitigation: humans `podman exec` into the broker (it's their pod) — Q8.
- GitLab MCP needs a token type the current login may not mint (§11) — possibly GitLab gets the git half first.
- Docs discipline in this repo is heavy; the doc line above is a real cost, not padding.
- Cheap mitigations that should ship regardless (hours, not days): OpenCode `read` deny for `.git_local/*` and `.opencode_data/credentials/*` (precedent: `*.env` deny in `opencode-basic.json:12-13`), `shell` deny for `gh auth token *` / `git credential fill*`, and fine-grained expiring tokens in the login flows.

## Alternatives considered

- **OpenCode permission rules only** (no new container): catches accidents, bypassable by any syntactic variation; cannot stop deliberate exfiltration. Necessary but insufficient — ship anyway.
- **Fine-grained/expiring tokens only:** shrinks blast radius but GitHub fine-grained PATs still live ~up to a year; GitLab fine-grained PATs max 365 d; gh device-flow tokens don't expire. Reduces, doesn't remove. Ship anyway.
- **MCP server sidecar (run GitHub's official server / GitLab server in the member):** only the API half — git transport still needs the token in the agent container, so the leak survives. GitLab has no runnable server anyway (it's in the instance). Subsumed by the forwarder.
- **Hosted remote MCP straight from OpenCode (no broker):** OAuth token then lives *inside* the container in OpenCode's store — fails the goal; also no git-transport coverage.
- **Docker MCP Gateway:** same idea generalized with a secrets vault, but Docker-centric — not a fit for rootless Podman.
- **ssh-agent socket forwarding:** canonical use-not-read for git, but the repo deliberately chose HTTPS+PAT ("host machines need no git/SSH setup"); gh's device flow yields OAuth tokens, not SSH keys; would need key upload via API. The HTTPS broker is the smaller change here.

## Verified facts (2026-12-07)

In-repo: mounts and envs (`dist/scripts/start.sh:489, 1046-1048, 1055-1062`), credential helper (`dist/templates/git_local/gitconfig:34-35`), plaintext token files (`dist/templates/git_local/{credentials,gh-cli/hosts.yml,glab-cli/config.yml}`), permissions precedent and remote-MCP precedent (`dist/templates/opencode/opencode-basic.json:6-14, 18-29`), member/pod lifecycle (`start.sh:860-961`, ADR 0029), login exec (`internal/webserver/vcslogin.go`, ADR 0035), provider config shape (`settings.baseURL` + `apiKey {file:...}`, ADR 0022/0025).

External:

- **GitHub MCP:** official remote server accepts PAT via `Authorization: Bearer`; read-only via `/readonly` URL suffix; toolset selection via headers; official image exists (`github/github-mcp-server`, README 2026-12).
- **GitLab MCP:** built into GitLab, GA 19.5 (Free tier) at `<host>/api/v4/mcp`, HTTP transport; toolsets via `X-Gitlab-Enabled-Mcp-Server-Toolsets`; auth = OAuth token with `mcp` scope or fine-grained PAT with `mcp` resource; legacy/project/group PATs rejected (`docs.gitlab.com/user/model_context_protocol/mcp_server/`).
- **OpenCode:** `permissions` supports `read` deny patterns and `shell` command patterns ("git push *" deny example in docs); remote MCP via `type: "remote"` + `url` (already used for context7). V2 action is `shell` (v1 `bash`).
- **Podman/pod facts:** per ADR 0029 probes — members share the namespace, `--userns` lives on the pod, deterministic recreate.

## Unverified assumptions (verify before/while speccing)

1. OpenCode's openai-compatible provider accepts a placeholder `apiKey` while the real key never reaches the client (does anything require the key to be valid-looking? does anything else read it client-side?).
2. Exact GitHub remote-MCP header names for toolset/read-only pinning (docs say headers exist; names to confirm against `docs/remote-server.md`).
3. glab device-flow OAuth token scopes vs GitLab MCP's required `mcp` scope (Q7).
4. `git` + `insteadOf` + LFS/submodules through a plain-HTTP reverse proxy on loopback (expected fine; needs a probe), incl. `git-receive-pack` via `httputil.ReverseProxy` streaming.
5. Squid-mode interaction: broker egress must bypass the squid allowlist only for allowlisted upstreams (the broker doesn't set `HTTP_PROXY`; confirm no allowlist expectation breaks).
6. Whether removing gh/glab from the base image disturbs the toolchain-sets manifest bundles (search extras) and `tests/test-build-images.sh` keep-pins.
