#!/usr/bin/env bash
#
# Tests for configure-workspace.sh pi-config (#219/#220): the Pi AI-provider
# mirror — .pi_data/models.json shape (same provider id, endpoint,
# OpenAI-compatible api, apiKey as a !cat reference to the mounted
# credential file), model fetch against a stub endpoint (success writes
# ids with the embedding/rerank exclusions applied; unreachable keeps
# the previous list and never fails), mirror ownership (removed
# provider's entry disappears, hand-added entries survive), the empty
# default, idempotence, and the pi-agent gating. #220 adds the MCP
# parity mirror (.pi_data/mcp.json: codebase-memory-mcp always,
# context7 and searxng-mcp exactly when the OpenCode side carries them
# — the add-on toggles, ADR 0049; shapes verified against Pi 1.9.0's
# mcp.schema.json) and the shared-skills/instructions symlinks into the
# OpenCode config dir.
#
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CONF_SCRIPT="$PROJECT_ROOT/dist/scripts/configure-workspace.sh"

test_home=$(mktemp -d)
trap 'rm -rf "$test_home"' EXIT

fail() { printf '%s\n' "$1" >&2; exit 1; }

# new_root seeds a Pi workspace skeleton: stored toolchain set with
# pi-agent + an empty opencode.json.
new_root() {
  local root="$test_home/$1"
  mkdir -p "$root/.opencode_config" "$root/.opencode_data/credentials"
  printf '%s' '{"toolchains": ["pi-agent"]}' > "$root/.opencode_config/sandbox_config.json"
  printf '%s' '{"providers": {}}' > "$root/.opencode_config/opencode.json"
  printf '%s' "$root"
}

# set_provider writes one providers.<id> section (the opencode-config
# merge result: settings.baseURL).
set_provider() {
  local root="$1" id="$2" endpoint="$3" file="$root/.opencode_config/opencode.json"
  jq --arg id "$id" --arg e "$endpoint" \
    '.providers[$id] = {name: $id, settings: {baseURL: $e}}' "$file" > "$file.tmp" \
    && mv "$file.tmp" "$file"
}

# set_search_mode flips the OpenCode side through the real search-mode
# subcommand (the pairing pi-config mirrors: search-mode seeds/removes
# searxng-mcp and context7 in opencode.json, pi-config follows — the
# additive toggle shaping, ADR 0049). searxng maps to searxng on/
# websearch off; none to both off; websearch to websearch on/searxng
# off. The optional third argument is the Context7 toggle (default on).
set_search_mode() {
  local mode="$2" context7="${3:-on}"
  local websearch="on" searxng="off"
  case "$mode" in
    searxng) websearch="off" searxng="on" ;;
    none)    websearch="off" searxng="off" ;;
  esac
  bash "$CONF_SCRIPT" search-mode "$1" --use_websearch "$websearch" --use_searxng "$searxng" --use_context7 "$context7"
}

# set_cred writes the provider's credential file (the ai-provider
# result, ADR 0025).
set_cred() {
  local root="$1" id="$2" token="$3"
  local file="$root/.opencode_data/credentials/$id"
  printf '%s\n' "$token" > "$file"
  chmod 600 "$file"
}

# start_stub serves GET /v1/models (and /models) with MODELS as
# {"data":[{"id":...}]} for a Bearer stub-token, 401 otherwise; a 404
# for everything else (the seeder then retries the bare base, which is
# also 404 → the fetch fails). Sets STUB_PORT; mode "bare" moves the
# listing to / so only the /v1/models-404 fallback finds it.
start_stub() {
  local models="$1" mode="${2:-models}" file
  STUB_PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')"
  file="$test_home/stub-$STUB_PORT.py"
  MODELS="$models" MODE="$mode" PORT="$STUB_PORT" python3 -c '
import json, os
from http.server import BaseHTTPRequestHandler, HTTPServer
MODELS, MODE, PORT = json.loads(os.environ["MODELS"]), os.environ["MODE"], int(os.environ["PORT"])
class H(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.headers.get("Authorization", "") != "Bearer stub-token":
            self.send_response(401); self.end_headers(); return
        if MODE == "models" and self.path in ("/v1/models", "/models"):
            body = json.dumps({"data": [{"id": i} for i in MODELS]}).encode()
        elif MODE == "bare" and self.path in ("/", "/v1"):
            body = json.dumps({"data": [{"id": i} for i in MODELS]}).encode()
        else:
            self.send_response(404); self.end_headers(); return
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def log_message(self, *a): pass
HTTPServer(("127.0.0.1", PORT), H).serve_forever()
' >"$test_home/stub-$STUB_PORT.log" 2>&1 &
  STUB_PIDS+=("$!")
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    curl -fsS -o /dev/null -H 'Authorization: Bearer stub-token' "http://127.0.0.1:$STUB_PORT/v1/models" 2>/dev/null && break
    sleep 0.2
  done
}
STUB_PIDS=()
STUB_PORT=""
kill_stubs() { [[ ${#STUB_PIDS[@]} -eq 0 ]] || kill "${STUB_PIDS[@]}" 2>/dev/null; true; }
trap 'kill_stubs; rm -rf "$test_home"' EXIT

# --- models.json shape + model fetch (success path) ------------------------------
# One entry per workspace provider: same id, baseUrl = settings.baseURL,
# api "openai-completions", apiKey as the exact !cat reference to the
# mounted credential file; model ids fetched from the provider endpoint
# with the embedding/rerank exclusions applied, sorted, minimal entries.
root=$(new_root shape)
start_stub '["z-model","b-model","a-model","text-embed-3","rerank-v2","e5-base","bge-large","gte-x","nomic-embed","instructor-large"]'
set_provider "$root" stub "http://127.0.0.1:$STUB_PORT/v1"
set_provider "$root" nokey "http://127.0.0.1:$STUB_PORT/v1"
set_cred "$root" stub "stub-token"

bash "$CONF_SCRIPT" pi-config "$root" || fail "pi-config failed on the seeded Pi workspace"

models="$root/.pi_data/models.json"
[[ -f "$models" ]] || fail "no .pi_data/models.json seeded"
jq -e '.providers.stub.baseUrl == "http://127.0.0.1:'"$STUB_PORT"'/v1"' "$models" >/dev/null \
  || fail "baseUrl must mirror the provider endpoint"
jq -e '.providers.stub.api == "openai-completions"' "$models" >/dev/null \
  || fail "api must be the OpenAI-compatible completions endpoint"
jq -e '.providers.stub.apiKey == "!cat /home/dev/.local/share/opencode/credentials/stub"' "$models" >/dev/null \
  || fail "apiKey must be the exact !cat reference to the mounted credential file"
jq -e '[.providers.stub.models[].id] == ["a-model","b-model","z-model"]' "$models" >/dev/null \
  || fail "model ids must be fetched (exclusions applied, sorted, minimal entries)"
jq -e '.providers.stub.models[0] | keys == ["id"]' "$models" >/dev/null \
  || fail "model entries must be minimal {\"id\": ...} shapes"
# A provider without a credential file: entry still seeded, apiKey omitted.
jq -e '.providers.nokey | has("apiKey") | not' "$models" >/dev/null \
  || fail "a provider without a credential file must seed without an apiKey"
[[ "$(stat -c '%a' "$models")" == "600" ]] || fail "models.json must be chmod 600 (credential-adjacent)"

# --- unreachable endpoint: keeps the previous list, never fails -------------------
# First seed against a dead endpoint: empty model list, exit 0.
root=$(new_root unreachable)
set_provider "$root" dead "http://127.0.0.1:1/v1"
set_cred "$root" dead "stub-token"
bash "$CONF_SCRIPT" pi-config "$root" || fail "an unreachable endpoint must never fail the seed"
jq -e '.providers.dead.models == []' "$root/.pi_data/models.json" >/dev/null \
  || fail "first seed against an unreachable endpoint must keep the empty default"

# A previously fetched list survives an endpoint that goes down.
start_stub '["m-one","m-embed-two"]'
set_provider "$root" dead "http://127.0.0.1:$STUB_PORT/v1"
bash "$CONF_SCRIPT" pi-config "$root" || fail "pi-config failed against the live stub"
jq -e '[.providers.dead.models[].id] == ["m-one"]' "$root/.pi_data/models.json" >/dev/null \
  || fail "the fetched list must exclude embedding models"
set_provider "$root" dead "http://127.0.0.1:1/v1"
bash "$CONF_SCRIPT" pi-config "$root" || fail "a downed endpoint must never fail the seed"
jq -e '[.providers.dead.models[].id] == ["m-one"]' "$root/.pi_data/models.json" >/dev/null \
  || fail "an unreachable endpoint must keep the previous model list"

# --- mirror ownership -------------------------------------------------------------
# A provider removed from opencode.json disappears from the mirror.
root=$(new_root ownership)
start_stub '["keep-1"]'
set_provider "$root" keeper "http://127.0.0.1:$STUB_PORT/v1"
set_provider "$root" gonner "http://127.0.0.1:$STUB_PORT/v1"
set_cred "$root" keeper "stub-token"
set_cred "$root" gonner "stub-token"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.providers | has("gonner")' "$root/.pi_data/models.json" >/dev/null \
  || fail "the seeded managed entry is missing"
jq 'del(.providers.gonner)' "$root/.pi_data/models.json" > "$root/.pi_data/models.json.tmp" \
  && mv "$root/.pi_data/models.json.tmp" "$root/.pi_data/models.json"
set_provider "$root" gonner "http://127.0.0.1:$STUB_PORT/v1" # re-add just the section, then remove again — the mirror must track removals
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.providers | has("gonner")' "$root/.pi_data/models.json" >/dev/null \
  || fail "a managed re-added entry must re-seed"
file="$root/.opencode_config/opencode.json"
jq 'del(.providers.gonner)' "$file" > "$file.tmp" && mv "$file.tmp" "$file"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.providers | has("gonner") | not' "$root/.pi_data/models.json" >/dev/null \
  || fail "a provider removed from opencode.json must disappear from the mirror"

# A hand-added entry (never managed) survives every re-seed.
root=$(new_root handadd)
set_provider "$root" managed "http://127.0.0.1:1/v1"
bash "$CONF_SCRIPT" pi-config "$root"
jq '.providers["hand-added"] = {baseUrl: "https://mine.example.com/v1", api: "openai-completions", apiKey: "hunter2", models: [{"id": "mine-1"}]}' \
  "$root/.pi_data/models.json" > "$root/.pi_data/models.json.tmp" \
  && mv "$root/.pi_data/models.json.tmp" "$root/.pi_data/models.json"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.providers["hand-added"].apiKey == "hunter2"' "$root/.pi_data/models.json" >/dev/null \
  || fail "a hand-added provider must survive the re-seed"
jq -e '.providers["hand-added"].models == [{"id": "mine-1"}]' "$root/.pi_data/models.json" >/dev/null \
  || fail "a hand-added entry's models list must survive untouched"

# --- empty default ----------------------------------------------------------------
root=$(new_root empty)
bash "$CONF_SCRIPT" pi-config "$root" || fail "pi-config failed on a provider-less workspace"
jq -e '.providers == {}' "$root/.pi_data/models.json" >/dev/null \
  || fail "a workspace with no provider entries must seed an empty mirror"
[[ "$(stat -c '%a' "$root/.pi_data/models.json")" == "600" ]] || fail "the empty mirror must be chmod 600"

# --- gating -----------------------------------------------------------------------
# pi-agent not in the stored set: no .pi_data, no seed (a legacy
# container_edition workspace reads the same way).
root=$(new_root gating)
printf '%s' '{"toolchains": ["cpp", "go"]}' > "$root/.opencode_config/sandbox_config.json"
bash "$CONF_SCRIPT" pi-config "$root" || fail "a non-Pi workspace must not fail the seeder"
[[ ! -e "$root/.pi_data" ]] || fail "a non-Pi workspace must not get .pi_data"
printf '%s' '{"toolchains": ["pi-agent"]}' > "$root/.opencode_config/sandbox_config.json"
bash "$CONF_SCRIPT" pi-config "$root"
[[ -f "$root/.pi_data/models.json" ]] || fail "a Pi workspace must seed on the next call"

# --- idempotence ------------------------------------------------------------------
root=$(new_root idempotent)
start_stub '["i-1"]'
set_provider "$root" idem "http://127.0.0.1:$STUB_PORT/v1"
set_cred "$root" idem "stub-token"
bash "$CONF_SCRIPT" pi-config "$root"
touch -d "2026-01-01" "$root/.pi_data/models.json"
bash "$CONF_SCRIPT" pi-config "$root"
[[ "$(stat -c '%y' "$root/.pi_data/models.json")" == "2026-01-01 00:00:00.000000000 +0000" ]] \
  || fail "an unchanged mirror must not be rewritten (idempotence)"

# --- 404 fallback: the bare base serves the listing -------------------------------
root=$(new_root bare)
start_stub '["bare-1","bare-embed"]' bare
set_provider "$root" bare "http://127.0.0.1:$STUB_PORT/v1"
set_cred "$root" bare "stub-token"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '[.providers.bare.models[].id] == ["bare-1"]' "$root/.pi_data/models.json" >/dev/null \
  || fail "a /v1/models 404 must retry the bare base"

# --- mcp.json (#220): MCP parity with OpenCode ------------------------------------
# codebase-memory-mcp (OpenCode's local server converted per Pi's
# OpenCode conversion table: command array -> command string, environment
# -> env) is always seeded; context7 (remote -> URL entry) and
# searxng-mcp are seeded exactly when the OpenCode side carries them
# (the add-on toggles; ADR 0049 amends ADR 0048's "Context7 always");
# OpenCode's
# websearch built-in is an OpenCode tool, not an MCP server — never
# seeded. Shapes verified against Pi 1.9.0's mcp.schema.json (npm pack
# @earendil-works/pi-coding-agent@1.9.0, schemas/mcp.schema.json): top
# level { $schema, mcpServers } with additionalProperties false; a
# stdio entry takes command (string) + args (array) + env (object); a
# URL entry takes url (string); the optional `type` is omitted (a
# command selects stdio, a url selects streamable HTTP).
root=$(new_root mcp)
# The OpenCode side carries Context7 (the creation template seeds it,
# search-mode keeps it) — the mirror follows it.
jq '.mcp.servers = {"context7": {"url": "https://mcp.context7.com/mcp"}}' \
  "$root/.opencode_config/opencode.json" > "$root/.opencode_config/opencode.json.tmp" \
  && mv "$root/.opencode_config/opencode.json.tmp" "$root/.opencode_config/opencode.json"
bash "$CONF_SCRIPT" pi-config "$root" || fail "pi-config failed seeding mcp.json"
mcp="$root/.pi_data/mcp.json"
[[ -f "$mcp" ]] || fail "no .pi_data/mcp.json seeded"
[[ "$(stat -c '%a' "$mcp")" == "600" ]] || fail "mcp.json must be chmod 600"
jq -e 'keys == ["$schema","mcpServers"]' "$mcp" >/dev/null \
  || fail "mcp.json top level must be exactly { \$schema, mcpServers }"
jq -e '."$schema" == "https://pi.dev/schemas/mcp.schema.json"' "$mcp" >/dev/null \
  || fail "mcp.json must pin Pi's own schema"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","context7"]' "$mcp" >/dev/null \
  || fail "the default state mirrors codebase-memory-mcp + context7 (no searxng — websearch mode)"
jq -e '.mcpServers["codebase-memory-mcp"] == {"command":"/usr/local/bin/codebase-memory-mcp","env":{"HOME":"/home/dev"}}' "$mcp" >/dev/null \
  || fail "codebase-memory-mcp must be the converted stdio entry (command string + env)"
jq -e '.mcpServers.context7 == {"url":"https://mcp.context7.com/mcp"}' "$mcp" >/dev/null \
  || fail "context7 must be the converted URL entry"

# Pi's project config (.pi/ under the working dir) is never seeded:
# project config loads only after project trust — the agent dir keeps
# the project-trust prompt away entirely.
[[ ! -e "$root/workspace/.pi" ]] || fail "the seeder must not create .pi/ in the workspace (project trust)"
[[ ! -e "$root/.pi" ]] || fail "the seeder must not create .pi/ in the workspace root"

# The SearXNG toggle on: the OpenCode side (the real search-mode seeder)
# carries searxng-mcp; pi-config mirrors it with the same shape
# (mcp-searxng).
set_search_mode "$root" searxng
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","context7","searxng-mcp"]' "$mcp" >/dev/null \
  || fail "searxng toggle on must add searxng-mcp beside the always-on two"
jq -e '.mcpServers["searxng-mcp"] == {"command":"mcp-searxng"}' "$mcp" >/dev/null \
  || fail "searxng-mcp must be the local stdio entry {\"command\":\"mcp-searxng\"}"

# A search-toggle switch away from searxng removes the SearXNG entry
# (the mirror tracks the OpenCode side); the always-on two stay. Both
# off and websearch-on behave the same.
set_search_mode "$root" none
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","context7"]' "$mcp" >/dev/null \
  || fail "switching searxng off must remove searxng-mcp"
set_search_mode "$root" websearch
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","context7"]' "$mcp" >/dev/null \
  || fail "websearch toggle must not seed searxng-mcp (no Pi equivalent of the built-in)"

# The Context7 toggle follows the OpenCode side exactly like the SearXNG
# one (ADR 0049 amends ADR 0048's "Context7 always"): the ledgered
# managed entry disappears with the toggle and returns when it is
# flipped on again — the hand-added entry below survives every re-seed
# throughout.
jq '.mcpServers["hand-mcp"] = {"command":"my-mcp"}' "$mcp" > "$mcp.tmp" && mv "$mcp.tmp" "$mcp"
set_search_mode "$root" websearch off
[[ "$(jq -r '.mcp.servers["context7"] | not' "$root/.opencode_config/opencode.json")" == "true" ]] \
  || fail "context7 toggle off must remove the OpenCode-side context7 entry"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","hand-mcp"]' "$mcp" >/dev/null \
  || fail "context7 toggle off must remove the managed context7 entry (codebase-memory-mcp + hand-added stay)"
[[ "$(cat "$root/.pi_data/.managed-mcp-servers")" == "codebase-memory-mcp" ]] \
  || fail "the mcp ledger must drop context7 with the toggle"
set_search_mode "$root" websearch
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers | keys == ["codebase-memory-mcp","context7","hand-mcp"]' "$mcp" >/dev/null \
  || fail "context7 toggle on must re-seed the managed entry beside the others"
[[ "$(cat "$root/.pi_data/.managed-mcp-servers")" == "codebase-memory-mcp context7" ]] \
  || fail "the mcp ledger must track context7 again when the toggle is on"

# Ownership: a hand-added MCP server survives every re-seed; a
# managed entry deleted by hand is re-seeded (the seeder owns it).
jq '.mcpServers["hand-mcp"] = {"command":"my-mcp"}' "$mcp" > "$mcp.tmp" && mv "$mcp.tmp" "$mcp"
jq 'del(.mcpServers["codebase-memory-mcp"])' "$mcp" > "$mcp.tmp" && mv "$mcp.tmp" "$mcp"
bash "$CONF_SCRIPT" pi-config "$root"
jq -e '.mcpServers["hand-mcp"] == {"command":"my-mcp"}' "$mcp" >/dev/null \
  || fail "a hand-added MCP server must survive the re-seed"
jq -e '.mcpServers | has("codebase-memory-mcp")' "$mcp" >/dev/null \
  || fail "a managed (always-on) entry must be re-seeded when hand-deleted"

# mcp.json idempotence: an unchanged mirror is not rewritten.
touch -d "2026-01-01" "$mcp"
bash "$CONF_SCRIPT" pi-config "$root"
[[ "$(stat -c '%y' "$mcp")" == "2026-01-01 00:00:00.000000000 +0000" ]] \
  || fail "an unchanged mcp.json must not be rewritten (idempotence)"

# --- shared skills + AGENTS.md symlinks (#220) -------------------------------------
# The links point INTO the mounted OpenCode config dir (the in-container
# paths; they dangle harmlessly on the host). PI_OPENCODE_CONFIG_DIR
# exists only for the tests: it swaps the in-container mount path for a
# fake so the read-through check can resolve here.
root=$(new_root symlinks)
export PI_OPENCODE_CONFIG_DIR="$root/.opencode_config"
bash "$CONF_SCRIPT" pi-config "$root" || fail "pi-config failed seeding the symlinks"
[[ "$(readlink "$root/.pi_data/skills")" == "$root/.opencode_config/skills" ]] \
  || fail "skills must be a symlink into the OpenCode config dir"
[[ "$(readlink "$root/.pi_data/AGENTS.md")" == "$root/.opencode_config/AGENTS.md" ]] \
  || fail "AGENTS.md must be a symlink into the OpenCode config dir"
# Read-through: the links are created even when the OpenCode side has
# not seeded the targets yet (fresh/adopted workspace) — they resolve
# once the files appear, without a re-seed ("visible on the next start").
mkdir -p "$root/.opencode_config/skills/new-skill"
printf '# The Skill\n' > "$root/.opencode_config/skills/new-skill/SKILL.md"
printf '# Instructions\n' > "$root/.opencode_config/AGENTS.md"
[[ "$(cat "$root/.pi_data/skills/new-skill/SKILL.md")" == "# The Skill" ]] \
  || fail "a skill added on the OpenCode side must be readable through the symlink"
[[ "$(cat "$root/.pi_data/AGENTS.md")" == "# Instructions" ]] \
  || fail "the instructions must be readable through the symlink"
# Idempotence: the same target is not replaced; a wrong-target symlink
# is corrected; a real file/dir in the way is user data — left untouched.
[[ "$(readlink "$root/.pi_data/skills")" == "$root/.opencode_config/skills" ]] \
  || fail "the skills symlink target must stay stable across re-seeds"
ln -sf "$root/.opencode_data" "$root/.pi_data/skills"
bash "$CONF_SCRIPT" pi-config "$root"
[[ "$(readlink "$root/.pi_data/skills")" == "$root/.opencode_config/skills" ]] \
  || fail "a wrong-target symlink must be corrected on the next seed"
rm "$root/.pi_data/skills" # the test replaces the link with a real file
printf 'user skills live here' > "$root/.pi_data/skills"
bash "$CONF_SCRIPT" pi-config "$root" || fail "a regular file in the way must not fail the seed"
[[ "$(cat "$root/.pi_data/skills")" == "user skills live here" ]] \
  || fail "a real file in the way must be left untouched (never delete user files)"
[[ "$(readlink "$root/.pi_data/AGENTS.md")" == "$root/.opencode_config/AGENTS.md" ]] \
  || fail "the AGENTS.md symlink must be unaffected by the skills collision"
unset PI_OPENCODE_CONFIG_DIR

# Default (no PI_OPENCODE_CONFIG_DIR): the targets are the fixed
# in-container mount paths from start.sh.
root=$(new_root default-targets)
bash "$CONF_SCRIPT" pi-config "$root"
[[ "$(readlink "$root/.pi_data/skills")" == "/home/dev/.config/opencode/skills" ]] \
  || fail "the skills symlink must target the in-container OpenCode config dir by default"
[[ "$(readlink "$root/.pi_data/AGENTS.md")" == "/home/dev/.config/opencode/AGENTS.md" ]] \
  || fail "the AGENTS.md symlink must target the in-container OpenCode config dir by default"

printf 'pi-config tests passed\n'
