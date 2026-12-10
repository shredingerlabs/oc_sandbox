#!/usr/bin/env bash
#
# Tests for configure-workspace.sh pi-config (#219): the Pi AI-provider
# mirror — .pi_data/models.json shape (same provider id, endpoint,
# OpenAI-compatible api, apiKey as a !cat reference to the mounted
# credential file), model fetch against a stub endpoint (success writes
# ids with the embedding/rerank exclusions applied; unreachable keeps
# the previous list and never fails), mirror ownership (removed
# provider's entry disappears, hand-added entries survive), the empty
# default, idempotence, and the pi-agent gating.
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

printf 'pi-config tests passed\n'
