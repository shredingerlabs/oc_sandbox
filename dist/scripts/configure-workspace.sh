#!/usr/bin/env bash
#
# OpenCode Sandbox - Workspace configuration backend
#
# Per-concern subcommands for workspace configuration, migrated from the
# inline logic of the former bash TUI (start-tui.sh, deleted in #99). The
# WebUI calls this script instead of holding its own copy; prompts stay
# in the browser, this script only validates and writes.
#
# Nutzung:
#   scripts/configure-workspace.sh <subcommand> ... (non-interactive flags)
#
# Subcommands:
#   git-identity <workspace-root> --name <n> --email <e>
#   vcs-credentials github <workspace-root> --token <t>
#   vcs-credentials gitlab <workspace-root> --token <t> [--host <h>]
#   vcs-credentials custom <workspace-root> --token <t> --host <h>
#   ai-provider <workspace-root> --name <n> --endpoint <u> --token <t> [--replace]
#   opencode-config <workspace-root> --id <i> --name <n> --endpoint <u>
#   ai-provider-remove <workspace-root> --id <i>
#   search-mode <workspace-root> --use_websearch <on|off> --use_searxng <on|off> --use_context7 <on|off>
#   migrate-opencode-config <workspace-root>
#   pi-config <workspace-root>
#
# Exit codes: 0 success, 1 error, 2 usage error.
#
set -euo pipefail
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# The in-container mount path of the OpenCode config dir (start.sh
# mounts .opencode_config there). Symlink targets must be the
# IN-CONTAINER paths: they dangle harmlessly on the host, where the
# seeder runs, and resolve where Pi runs. PI_OPENCODE_CONFIG_DIR exists
# only so the tests can point the mirror at a temporary fake.
PI_OPENCODE_CONFIG_DIR="${PI_OPENCODE_CONFIG_DIR:-/home/dev/.config/opencode}"

die() {
  echo "Error: $1" >&2
  exit "${2:-1}"
}

usage() {
  sed -n '2,26p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
  exit 2
}

validate_workspace_root() {
  local workspace_path="$1"
  [[ -d "$workspace_path" ]] || die "Workspace root does not exist: ${workspace_path}"
}

# Validates a bare hostname: no scheme, no path, no spaces.
validate_vcs_host() {
  local host="$1"
  [[ "$host" =~ ^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)+$ ]]
}

# Writes content atomically with restrictive permissions. Credential and
# secret files are never backed up (ADR 0009/0010: secrets are excluded
# from general configuration backups). The caller owns the replacement
# decision; existing files are overwritten.
write_secret_file() {
  local filepath="$1"
  local content="$2"
  local parent_dir
  parent_dir=$(dirname "$filepath")
  mkdir -p "$parent_dir"
  chmod 700 "$parent_dir"
  case "$filepath" in
    */.git_local/*) chmod 700 "${filepath%%/.git_local/*}/.git_local" ;;
    */.opencode_data/*) chmod 700 "${filepath%%/.opencode_data/*}/.opencode_data" ;;
  esac
  local temp_file
  temp_file=$(mktemp "${filepath}.tmp.XXXXXX")
  chmod 600 "$temp_file"
  printf '%s\n' "$content" > "$temp_file"
  mv -f -- "$temp_file" "$filepath"
  chmod 600 "$filepath"
}

# Writes a workspace config file atomically without creating a backup
# (same behavior as the previous inline implementation).
write_config_without_backup() {
  local filepath="$1"
  local content="$2"
  local parent_dir
  parent_dir=$(dirname "$filepath")
  mkdir -p "$parent_dir"
  local temp_file
  temp_file=$(mktemp "${filepath}.tmp.XXXXXX")
  printf '%s\n' "$content" > "$temp_file"
  if [[ -e "$filepath" ]]; then
    chmod "$(stat -c '%a' "$filepath")" "$temp_file"
  fi
  mv -f -- "$temp_file" "$filepath"
}

# Credential path prefix as seen inside the container: .opencode_data/
# mounts at /home/dev/.local/share/opencode (start.sh bind-mounts). The
# {file:...} substitution in opencode.json must use the container view.
credential_file_ref() {
  printf '%s' "/home/dev/.local/share/opencode/credentials/$1"
}

# migrate_opencode_config rewrites a v1-shaped workspace opencode.json to the
# v2 schema (ADR 0025): permission map -> permissions rule array, flat mcp ->
# mcp.servers, plugin -> plugins, provider.<id> (npm/options) ->
# providers.<id> (package/settings). Legacy auth.json tokens are extracted
# into per-provider credential files and wired as settings.apiKey
# {file:...} references where a provider section lacks one — independent of
# the config's shape (mixed v2-config/auth.json states are covered too);
# auth.json is renamed aside afterwards. On every run the config is also
# seeded with the idle-eviction override (experimental.location_idle_timeout:
# false), each existing modelsDiscovery section with the slow-discovery
# self-heal (timeoutMs: 15000), and the CBM MCP server with HOME=/home/dev,
# plus the secret-deny permission rules (read denies on the in-container
# mounts of the credential stores, shell denies on token-printing commands —
# docs/research/credential-broker-member.md, "cheap mitigations"), all
# absent-key-only so a user's own value wins. Idempotent: the config is
# only rewritten when its content changes.
migrate_opencode_config() {
  local workspace_path="$1"
  local config_file="${workspace_path}/.opencode_config/opencode.json"
  command -v jq >/dev/null 2>&1 || return 0

  local original="" doc=""
  if [[ -f "$config_file" ]]; then
    original=$(< "$config_file")
    doc="$original"
    local legacy
    legacy=$(printf '%s' "$doc" | jq -r '
      [has("provider"), has("plugin"), has("permission"),
       (.mcp? | type == "object" and (has("servers") | not))] | any' \
      2>/dev/null) || legacy="false"
    if [[ "$legacy" == "true" ]]; then
      doc=$(printf '%s' "$doc" | jq '
    def v1resource: if endswith("/**") then sub("/\\*\\*$"; "/*")
                    elif endswith("*") then . else . + "/*" end;
    def normmcp: (.enabled? == false) as $dis | del(.enabled)
                  | if $dis then . + {disabled: true} else . end;
    def normprovider: (if (.npm? // "") == "@ai-sdk/openai-compatible"
                       then .package = "@opencode/ai/providers/openai-compatible"
                       elif has("npm") then .package = .npm
                       else . end)
                     | del(.npm)
                     | if has("options") then .settings = ((.settings // {}) * .options) | del(.options) else . end;
    (if has("permission") and (.permission | type) == "object"
     then .permissions = [(.permission.external_directory // {}) | to_entries[]
            | {action: "external_directory", resource: (.key | v1resource), effect: .value}]
     else . end)
    | (if has("mcp") and ((.mcp? // null) | type) == "object" and ((.mcp | has("servers")) | not)
       then .mcp = {servers: (.mcp | with_entries(.value |= normmcp))}
       else . end)
    | (if has("plugin")
       then .plugins = ((.plugins // []) + (.plugin | map(select(type == "string"))) | unique)
       else . end)
    | (if has("provider") and ((.provider? // null) | type) == "object"
       then .providers = ((.providers // {}) * (.provider | with_entries(.value |= normprovider)))
       else . end)
    | del(.provider) | del(.plugin) | del(.permission)
  ') || die "Migrating opencode.json to the v2 schema failed"
    fi
  fi

  # The idle-eviction seed (why: the function header above + ADR 0025).
  # Absent-key-only: a user's own location_idle_timeout override (duration
  # or false) and a user-set modelsDiscovery.timeoutMs are never touched;
  # provider sections without modelsDiscovery stay untouched entirely.
  # The CBM HOME seed restores the real user home for the CBM MCP server
  # only: the detached service boots with HOME=/home/dev/workspace (ADR 0024
  # registration pin), CBM inherits it and then refuses to index or watch the
  # workspace itself ("path is a home ... directory" — its classifier denies
  # $HOME as an index root). A user-set environment.HOME is never touched.
  if [[ -n "$doc" ]]; then
    doc=$(printf '%s' "$doc" | jq '
      (if has("experimental") and ((.experimental | type) == "object") and (.experimental | has("location_idle_timeout") | not)
       then .experimental.location_idle_timeout = false
       elif (has("experimental") | not) or .experimental == null
       then .experimental = {location_idle_timeout: false}
       else . end)
      | (if has("providers") and ((.providers | type) == "object")
         then .providers |= with_entries(
                if ((.value.settings? // null) | type) == "object"
                   and ((.value.settings.modelsDiscovery? // null) | type) == "object"
                   and (.value.settings.modelsDiscovery | has("timeoutMs") | not)
                then .value.settings.modelsDiscovery.timeoutMs = 15000
                else . end)
         else . end)
      | (if ((.mcp.servers["codebase-memory-mcp"]? // null) | type) == "object"
          and ((.mcp.servers["codebase-memory-mcp"].environment? // null) | type) == "object"
          and (.mcp.servers["codebase-memory-mcp"].environment | has("HOME") | not)
         then .mcp.servers["codebase-memory-mcp"].environment.HOME = "/home/dev"
         elif ((.mcp.servers["codebase-memory-mcp"]? // null) | type) == "object"
          and (((.mcp.servers["codebase-memory-mcp"] | has("environment") | not)
                or .mcp.servers["codebase-memory-mcp"].environment == null))
         then .mcp.servers["codebase-memory-mcp"].environment = {HOME: "/home/dev"}
         else . end)
      | (. as $doc | .permissions = (($doc.permissions // []) + ([
          {action: "read",  resource: "/home/dev/.git_local/*",                        effect: "deny"},
          {action: "read",  resource: "/home/dev/.local/share/opencode/credentials/*", effect: "deny"},
          {action: "read",  resource: "/home/dev/.local/share/opencode/auth.json",     effect: "deny"},
          {action: "read",  resource: "/home/dev/.ssh/*",                              effect: "deny"},
          {action: "read",  resource: "/home/dev/.config/opencode/service.json",        effect: "deny"},
          {action: "shell", resource: "gh auth token *",                                effect: "deny"},
          {action: "shell", resource: "git credential fill *",                          effect: "deny"}
        ]
        | map(select(. as $r |
            (($doc.permissions // []) | any(.action == $r.action and .resource == $r.resource)) | not)))))') || die "Seeding the config overrides into opencode.json failed"
  fi

  # Credential extraction: legacy auth.json {id: {type: "api", key}} moves
  # to per-provider token files; provider sections missing a settings.apiKey
  # get a {file:...} reference. auth.json is renamed aside (never deleted)
  # only after the config write has succeeded, so a failed write retries.
  local auth_file="${workspace_path}/.opencode_data/auth.json"
  local cred_dir="${workspace_path}/.opencode_data/credentials"
  if [[ -e "$auth_file" ]]; then
    local ids id tok
    ids=$(jq -r 'to_entries[] | select(.value.type? == "api" and (.value.key? | length > 0)) | .key' \
      "$auth_file" 2>/dev/null) || ids=""
    while IFS= read -r id; do
      [[ -n "$id" ]] || continue
      tok=$(jq -r --arg id "$id" '.[$id].key // empty' "$auth_file")
      [[ -n "$tok" ]] || continue
      if [[ ! -e "$cred_dir/$id" ]]; then
        write_secret_file "$cred_dir/$id" "$tok"
      fi
      if [[ -n "$doc" ]]; then
        doc=$(printf '%s' "$doc" | jq --arg id "$id" --arg ref "$(credential_file_ref "$id")" '
          if ((.providers[$id] | type) == "object")
             and ((.providers[$id].settings.apiKey // "") == "") then
            .providers[$id].settings = ((.providers[$id].settings // {})
              + {apiKey: ("{file:" + $ref + "}")})
          else . end') || die "Wiring ${id}'s credential into opencode.json failed"
      fi
    done <<< "$ids"
  fi

  if [[ -f "$config_file" && "$doc" != "$original" ]]; then
    write_config_without_backup "$config_file" "$doc"
  fi

  if [[ -e "$auth_file" ]]; then
    mv -f -- "$auth_file" "${auth_file}.v1-migrated"
    chmod 600 "${auth_file}.v1-migrated" 2>/dev/null || true
  fi
}

# migrate-opencode-config: the standalone migration entry point, called by
# start.sh before every container start (the lazy pre-step below covers the
# TUI-driven subcommands).
cmd_migrate_opencode_config() {
  local workspace_path="${1:-}"
  [[ -n "$workspace_path" ]] || die "Usage: $0 migrate-opencode-config <workspace-root>" 2
  migrate_opencode_config "$workspace_path"
}

# git-identity: writes user.name / user.email into the workspace-local
# gitconfig. Values are supplied by the calling TUI's prompts.
cmd_git_identity() {
  local workspace_path="" name="" email=""

  if [[ $# -ge 1 ]]; then
    workspace_path="$1"
    shift
  fi

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value" 2; name="$2"; shift 2 ;;
      --email) [[ $# -ge 2 ]] || die "--email requires a value" 2; email="$2"; shift 2 ;;
      *) die "Unknown argument: $1" 2 ;;
    esac
  done

  [[ -n "$workspace_path" ]] || die "Usage: $0 git-identity <workspace-root> --name <n> --email <e>" 2
  [[ -n "$name" ]] || die "Missing --name" 2
  [[ -n "$email" ]] || die "Missing --email" 2
  [[ "$name" != *$'\n'* && "$email" != *$'\n'* ]] || die "--name and --email must not contain newlines" 2

  local git_config="${workspace_path}/.git_local/gitconfig"
  mkdir -p "$(dirname "$git_config")" || die "Cannot create config directory under: ${workspace_path}"
  chmod 700 "${workspace_path}/.git_local"
  touch "$git_config"
  git config --file "$git_config" user.name "$name"
  git config --file "$git_config" user.email "$email"
  chmod 600 "$git_config"
}

# vcs-credentials: writes the CLI host file plus the git credential-store
# bridge entry for the captured token.
cmd_vcs_credentials() {
  local provider="${1:-}"
  shift 2>/dev/null || true

  local workspace_path="" token="" host="" replace=false
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --token) [[ $# -ge 2 ]] || die "--token requires a value" 2; token="$2"; shift 2 ;;
      --host) [[ $# -ge 2 ]] || die "--host requires a value" 2; host="$2"; shift 2 ;;
      --replace) replace=true; shift ;;
      -*) die "Unknown argument: $1" 2 ;;
      *) [[ -z "$workspace_path" ]] || die "Unexpected argument: $1" 2; workspace_path="$1"; shift ;;
    esac
  done

  [[ -n "$provider" ]] || die "Usage: $0 vcs-credentials github|gitlab|custom <workspace-root> --token <t> [--host <h>] [--replace]" 2
  [[ -n "$workspace_path" ]] || die "Missing workspace root" 2
  [[ -n "$token" ]] || die "Missing --token" 2
  [[ "$token" != *[[:space:]]* && "$token" != *$'\n'* ]] || die "Token must not contain whitespace or newlines" 2

  local credentials_file git_user config
  case "$provider" in
    github)
      host="github.com"
      credentials_file="${workspace_path}/.git_local/gh-cli/hosts.yml"
      git_user="oauth2"
      [[ "$replace" != "true" ]] || die "--replace is not needed for github (file is overwritten with a fresh token)" 2
      ;;
    gitlab)
      host="${host:-gitlab.com}"
      credentials_file="${workspace_path}/.git_local/glab-cli/config.yml"
      git_user="token"
      ;;
    custom)
      [[ -n "$host" ]] || die "custom provider requires --host" 2
      credentials_file="${workspace_path}/.git_local/vcs/hosts.yml"
      git_user="token"
      ;;
    *) die "Unknown provider: ${provider} (use github|gitlab|custom)" 2 ;;
  esac

  validate_vcs_host "$host" || die "Invalid VCS host: ${host}"

  case "$provider" in
    github) config=$(VCS_TOKEN="$token" jq -n --arg host "$host" \
      '{($host): {user: "oauth2", oauth_token: $ENV.VCS_TOKEN, git_protocol: "https"}}') ;;
    gitlab) config=$(VCS_TOKEN="$token" jq -n --arg host "$host" \
      '{editor: "vi", hosts: {($host): {token: $ENV.VCS_TOKEN}}}') ;;
    custom) config=$(VCS_TOKEN="$token" jq -n --arg host "$host" \
      '{($host): {token: $ENV.VCS_TOKEN}}') ;;
  esac

  write_secret_file "$credentials_file" "$config"

  local git_credentials_file="${workspace_path}/.git_local/credentials"
  write_secret_file "$git_credentials_file" "https://${git_user}:${token}@${host}"
}

# slugify_provider_id derives the provider id from the typed display name:
# lowercase, every run of non-[a-z0-9] becomes '-', leading/trailing '-' trimmed.
slugify_provider_id() {
  local name="$1"
  local id
  id=$(printf '%s' "$name" | tr '[:upper:]' '[:lower:]' | sed -e 's/[^a-z0-9]\+/-/g' -e 's/^-\+//' -e 's/-\+$//')
  printf '%s' "$id"
}

# Validates provider inputs shared by ai-provider/opencode-config.
validate_provider_name() {
  local name="$1"
  [[ -n "$name" ]] || die "Provider name must not be empty" 2
  [[ "$name" == *[a-zA-Z0-9]* ]] || die "Provider name must contain at least one letter or digit" 2
  [[ "$name" != *$'\n'* ]] || die "Provider name must not contain newlines" 2
}

validate_provider_endpoint() {
  local endpoint="$1"
  [[ "$endpoint" =~ ^https?://[^[:space:]]+$ ]] ||
    die "Endpoint must be an http:// or https:// URL without whitespace (e.g. https://api.example.com/v1)" 2
}

validate_provider_token() {
  local token="$1"
  [[ -n "$token" ]] || die "Missing --token" 2
  [[ "$token" != *[[:space:]]* && "$token" != *$'\n'* ]] || die "Token must not contain whitespace or newlines" 2
}

# ai-provider: writes the OpenAI-compatible provider's token into the
# workspace-local credential file under the slugified provider id (v2: the
# {file:...} reference in opencode.json resolves this file; ADR 0025).
# --replace is required when the id already has a credential file (the
# calling TUI confirms replacement with the user first).
cmd_ai_provider() {
  local workspace_path="" name="" endpoint="" token="" replace=false
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --name) [[ $# -ge 2 ]] || die "--name requires a value" 2; name="$2"; shift 2 ;;
      --endpoint) [[ $# -ge 2 ]] || die "--endpoint requires a value" 2; endpoint="$2"; shift 2 ;;
      --token) [[ $# -ge 2 ]] || die "--token requires a value" 2; token="$2"; shift 2 ;;
      --replace) replace=true; shift ;;
      *) [[ -z "$workspace_path" ]] || die "Unexpected argument: $1" 2; workspace_path="$1"; shift ;;
    esac
  done

  [[ -n "$workspace_path" ]] || die "Usage: $0 ai-provider <workspace-root> --name <n> --endpoint <u> --token <t> [--replace]" 2
  [[ -n "$name" ]] || die "Missing --name" 2
  [[ -n "$endpoint" ]] || die "Missing --endpoint" 2
  validate_provider_name "$name"
  validate_provider_endpoint "$endpoint"
  validate_provider_token "$token"

  migrate_opencode_config "$workspace_path"

  local provider_id
  provider_id=$(slugify_provider_id "$name")
  [[ -n "$provider_id" ]] || die "Provider name has no usable characters: ${name}" 2

  local cred_file="${workspace_path}/.opencode_data/credentials/${provider_id}"
  if [[ -e "$cred_file" && "$replace" != "true" ]]; then
    die "A credential file already exists for ${provider_id}; pass --replace to overwrite" 2
  fi

  write_secret_file "$cred_file" "$token"
}

# opencode-config: merges the models-discovery plugin entry plus a generated
# providers.<id> block into the workspace-local opencode.json (v2 schema, ADR
# 0025); when the file does not exist it is built from the basic template
# plus plugin plus the provider block. Merging replaces older versions of an
# injected plugin (same name@, different version — a config written by an
# earlier release keeps pinning @2.0.0/@1.5.3) instead of accumulating; The modelsDiscovery options keep the
# unchanged GWDG-era settings and add the slow-discovery self-heal
# (timeoutMs: 15000 — an endpoint slower than the plugin's 3s default
# self-heals via provider.updated instead of zero-filling the provider);
# the apiKey is a {file:...} reference to the
# provider's credential file and is only written when that file exists.
cmd_opencode_config() {
  local workspace_path="" p_id="" name="" endpoint=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --id) [[ $# -ge 2 ]] || die "--id requires a value" 2; p_id="$2"; shift 2 ;;
      --name) [[ $# -ge 2 ]] || die "--name requires a value" 2; name="$2"; shift 2 ;;
      --endpoint) [[ $# -ge 2 ]] || die "--endpoint requires a value" 2; endpoint="$2"; shift 2 ;;
      -*) die "Unknown argument: $1" 2 ;;
      *) [[ -z "$workspace_path" ]] || die "Unexpected argument: $1" 2; workspace_path="$1"; shift ;;
    esac
  done

  [[ -n "$workspace_path" ]] || die "Usage: $0 opencode-config <workspace-root> --id <i> --name <n> --endpoint <u>" 2
  [[ -n "$p_id" ]] || die "Missing --id" 2
  [[ -n "$name" ]] || die "Missing --name" 2
  [[ -n "$endpoint" ]] || die "Missing --endpoint" 2
  validate_provider_endpoint "$endpoint"

  migrate_opencode_config "$workspace_path"

  local config_file="${workspace_path}/.opencode_config/opencode.json"
  local basic_template="${SCRIPT_DIR}/../templates/opencode/opencode-basic.json"
  local config
  local provider_block
  local cred_ref=""
  if [[ -e "${workspace_path}/.opencode_data/credentials/${p_id}" ]]; then
    cred_ref="$(credential_file_ref "$p_id")"
  fi
  provider_block=$(PROVIDER_ID="$p_id" PROVIDER_NAME="$name" PROVIDER_ENDPOINT="$endpoint" \
    PROVIDER_CREF="$cred_ref" jq -n '
    {plugins: ["opencode-models-discovery@2.4.0"],
     providers: {($ENV.PROVIDER_ID): {
       package: "@opencode/ai/providers/openai-compatible",
       name: $ENV.PROVIDER_NAME,
       settings: (({
         baseURL: $ENV.PROVIDER_ENDPOINT,
         timeout: false,
         modelsDiscovery: {
           enabled: true,
           smartModelName: true,
           timeoutMs: 15000,
           models: {
             excludeBy: [
               {field: "id", match: "embed|e5-|bge-|gte-|nomic-|instructor|rerank"}
             ]
           },
           cache: {enabled: true, ttlSeconds: 3600}
         }
       }) + (if ($ENV.PROVIDER_CREF | length) > 0
             then {apiKey: ("{file:" + $ENV.PROVIDER_CREF + "}")}
             else {} end))
     }}}')

  if [[ -f "$config_file" ]]; then
    config=$(jq --argjson block "$provider_block" '
      def base: (rindex("@") // -1) as $i | if $i < 0 then . else .[0:$i] end;
      .plugins = (
        (.plugins // [])
        | map(select((base) as $b | ($block.plugins | map(base) | index($b)) | not))
        + $block.plugins | unique) |
      .providers = ((.providers // {}) * $block.providers)
    ' "$config_file") || die "Merging provider block into opencode.json failed"
  else
    if [[ ! -f "$basic_template" ]]; then
      die "Basic OpenCode template not found: ${basic_template}"
    fi
    config=$(jq -c '. * $block' --argjson block "$provider_block" "$basic_template") ||
      die "Merging provider block into opencode.json failed"
  fi
  write_config_without_backup "$config_file" "$config"
}

# search-mode: brings the workspace's opencode.json into the configured
# add-on shape (ADR 0049) — additive per toggle, driven by the three
# toggles (the shaping does NOT read the retired search_mode):
# --use_websearch on keeps/seeds {"provider": "random"} only when the
# key is absent (a user pin survives), off removes it; --use_searxng on
# keeps/seeds mcp.servers["searxng-mcp"] (other servers and .mcp members
# stay), off removes only that entry; both off strips both;
# --use_context7 on keeps/seeds mcp.servers["context7"] only when the
# entry is absent (a user-shaped entry survives), off removes only that
# entry. All three values are required. The doc is written back only
# when its content changes; a missing opencode.json is a no-op
# (init-workspace.sh seeds the basic template).
cmd_search_mode() {
  local workspace_path="" websearch="" searxng="" context7=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --use_websearch) [[ $# -ge 2 ]] || die "--use_websearch requires a value" 2; websearch="$2"; shift 2 ;;
      --use_searxng)   [[ $# -ge 2 ]] || die "--use_searxng requires a value" 2; searxng="$2"; shift 2 ;;
      --use_context7)  [[ $# -ge 2 ]] || die "--use_context7 requires a value" 2; context7="$2"; shift 2 ;;
      -*) die "Unknown argument: $1" 2 ;;
      *) [[ -z "$workspace_path" ]] || die "Unexpected argument: $1" 2; workspace_path="$1"; shift ;;
    esac
  done

  [[ -n "$workspace_path" ]] || die "Usage: $0 search-mode <workspace-root> --use_websearch <on|off> --use_searxng <on|off> --use_context7 <on|off>" 2
  [[ -n "$websearch" ]] || die "Missing --use_websearch" 2
  [[ -n "$searxng" ]] || die "Missing --use_searxng" 2
  [[ -n "$context7" ]] || die "Missing --use_context7" 2
  case "$websearch" in
    on|off) ;;
    *) die "Unknown --use_websearch value: ${websearch} (use on|off)" 2 ;;
  esac
  case "$searxng" in
    on|off) ;;
    *) die "Unknown --use_searxng value: ${searxng} (use on|off)" 2 ;;
  esac
  case "$context7" in
    on|off) ;;
    *) die "Unknown --use_context7 value: ${context7} (use on|off)" 2 ;;
  esac
  command -v jq >/dev/null 2>&1 || return 0

  migrate_opencode_config "$workspace_path"

  local config_file="${workspace_path}/.opencode_config/opencode.json"
  [[ -f "$config_file" ]] || return 0
  local original
  original=$(< "$config_file")

  local config
  config=$(USE_WEBSEARCH="$websearch" USE_SEARXNG="$searxng" USE_CONTEXT7="$context7" jq '
    def has_mcp: ((.mcp? // null) | type) == "object";
    # The websearch toggle: on keeps/seeds the seed (absent-key-only —
    # a user pin survives), off strips it.
    if $ENV.USE_WEBSEARCH == "on" then
      (if (.websearch? // null) == null
       then . + {"websearch": {"provider": "random"}}
       else . end)
    else
      del(.websearch)
    end
    # The SearXNG toggle: on keeps/seeds the MCP beside the others, off
    # removes only its own entry (additive; the other toggle state is
    # untouched).
    | if $ENV.USE_SEARXNG == "on" then
        .mcp = ((if has_mcp then .mcp else {} end)
                | .servers = (((.servers // {}) +
                    {"searxng-mcp": {type: "local", command: ["mcp-searxng"]}})))
      elif has_mcp then
        .mcp.servers = ((.mcp.servers // {}) | del(."searxng-mcp"))
      else
        .
      end
    # The Context7 toggle: on keeps/seeds the docs MCP (absent-key-only —
    # a user-shaped entry survives), off removes only its own entry.
    | if $ENV.USE_CONTEXT7 == "on" then
        (if ((.mcp.servers["context7"]? // null) | type) == "object"
         then .
         else .mcp = ((if has_mcp then .mcp else {} end)
                      | .servers = (((.servers // {}) +
                          {"context7": {url: "https://mcp.context7.com/mcp"}})))
         end)
      elif has_mcp then
        .mcp.servers = ((.mcp.servers // {}) | del(."context7"))
      else
        .
      end
  ' "$config_file") || die "Applying the add-on toggles (websearch=${websearch}, searxng=${searxng}, context7=${context7}) to opencode.json failed"

  if [[ "$config" != "$original" ]]; then
    write_config_without_backup "$config_file" "$config" ||
      die "Writing opencode.json failed; search toggles not applied"
  fi
}

# ai-provider-remove: deletes one provider entry from the workspace's own
# config files — the credential file under .opencode_data/credentials/ and
# the providers.<id> section in opencode.json. Unknown ids fail loudly;
# other entries, unrelated sections and the legacy sandbox_config record
# are untouched (ADR-0023).
cmd_ai_provider_remove() {
  local workspace_path="" p_id=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --id) [[ $# -ge 2 ]] || die "--id requires a value" 2; p_id="$2"; shift 2 ;;
      -*) die "Unknown argument: $1" 2 ;;
      *) [[ -z "$workspace_path" ]] || die "Unexpected argument: $1" 2; workspace_path="$1"; shift ;;
    esac
  done

  [[ -n "$workspace_path" ]] || die "Usage: $0 ai-provider-remove <workspace-root> --id <i>" 2
  [[ -n "$p_id" ]] || die "Missing --id" 2

  migrate_opencode_config "$workspace_path"

  local cred_file="${workspace_path}/.opencode_data/credentials/${p_id}"
  local config_file="${workspace_path}/.opencode_config/opencode.json"
  local in_cred=false in_config=false

  [[ -e "$cred_file" ]] && in_cred=true
  if [[ -f "$config_file" ]]; then
    jq -e --arg id "$p_id" '.providers | type == "object" and has($id)' \
      "$config_file" >/dev/null 2>&1 && in_config=true
  fi

  if [[ "$in_cred" != "true" && "$in_config" != "true" ]]; then
    die "Unknown provider id: ${p_id}" 2
  fi

  if [[ "$in_cred" == "true" ]]; then
    rm -f -- "$cred_file" || die "Removing the ${p_id} credential file failed"
  fi

  if [[ "$in_config" == "true" ]]; then
    local config
    config=$(jq --arg id "$p_id" 'del(.providers[$id])' "$config_file") ||
      die "Removing providers.${p_id} from opencode.json failed"
    write_config_without_backup "$config_file" "$config" ||
      die "Writing opencode.json failed; providers.${p_id} section kept"
  fi
}

# pi_credential_ref mirrors credential_file_ref — the container view of
# a provider's credential file, the path Pi's `!cat` apiKey executes
# against (the OpenCode data dir is already mounted at that path when
# the sandbox runs).
pi_credential_ref() {
  credential_file_ref "$1"
}

# pi_fetch_model_ids <endpoint> <token> — fetches the OpenAI-compatible
# model listing (GET <endpoint>/models; a failed request retries the
# bare base) with a bearer token when one is given, and prints the
# filtered ids as a JSON array. The exclusion mirrors OpenCode's
# modelsDiscovery excludeBy regexp (the opencode-config block above):
# embedding/rerank models are not usable chat models. Any failure —
# timeout, non-2xx, unparsable body, empty listing — prints nothing and
# returns nonzero, so the caller keeps the previous list and never
# fails the seed.
pi_fetch_model_ids() {
  local endpoint="$1" token="$2"
  command -v curl >/dev/null 2>&1 || return 1
  local base="${endpoint%/}"
  local auth=()
  [[ -n "$token" ]] && auth=(-H "Authorization: Bearer ${token}")
  local body
  body=$(curl -fsS --max-time 8 "${auth[@]}" "${base}/models" 2>/dev/null) ||
    body=$(curl -fsS --max-time 8 "${auth[@]}" "$base" 2>/dev/null) ||
    return 1
  local ids
  ids=$(printf '%s' "$body" | jq -e '
    [try (.data[]? | select(((.id // "") | test("embed|e5-|bge-|gte-|nomic-|instructor|rerank")) | not) | {id: .id})]
    | sort_by(.id)' 2>/dev/null) || return 1
  [[ "$ids" == "[]" ]] && return 1
  printf '%s' "$ids"
}

# pi_write_atomic <path> <content> — the shared write-if-changed writer for
# the mirror files: replaces <path> (mktemp + mv, chmod 600) only when the
# content differs, so repeated seeds are idempotent and user mtime
# churn-free.
pi_write_atomic() {
  local file="$1" doc="$2"
  [[ -f "$file" ]] && [[ "$(cat "$file" 2>/dev/null)" == "$doc" ]] && return 0
  local temp_file
  temp_file=$(mktemp "${file}.tmp.XXXXXX")
  printf '%s\n' "$doc" > "$temp_file"
  mv -f -- "$temp_file" "$file"
  chmod 600 "$file"
}

# pi_ensure_symlink <link-path> <target> — creates or replaces a mirror
# symlink so it points exactly at <target>. A symlink is seeder-owned
# infrastructure: replacing it deletes nothing. A real file or
# directory in the way is user data — it stays untouched (the mirror
# never overwrites user files) and a warning points at the conflict.
pi_ensure_symlink() {
  local link="$1" target="$2"
  if [[ -L "$link" ]]; then
    [[ "$(readlink -- "$link")" == "$target" ]] && return 0
    rm -- "$link"
  elif [[ -e "$link" ]]; then
    echo "Warning: ${link} exists and is not a symlink — left untouched (the mirror does not overwrite user files)." >&2
    return 0
  fi
  ln -s -- "$target" "$link"
}

# cmd_pi_config seeds the Pi config mirror (#219/#220), all inside
# .pi_data (mounted as Pi's agent dir /home/dev/.pi/agent):
#
# models.json — one provider entry per opencode.json provider — the same
# provider id, baseUrl = settings.baseURL, the OpenAI-compatible
# "openai-completions" api, and an apiKey expressed as a `!cat`
# reference to the already-mounted OpenCode credential file (Pi
# executes it at request time, uncached — token rotations apply without
# re-seeding, no second secret copy). Model ids are fetched from the
# provider endpoint (pi_fetch_model_ids above); a failed or unreachable
# fetch keeps the previous list (empty on first seed) and never fails
# the seed. A provider without a credential file seeds without an
# apiKey.
#
# mcp.json (#220) — MCP parity with OpenCode, shapes verified against
# Pi 1.9.0 (schemas/mcp.schema.json + docs/mcp.md in the npm tarball):
# top level { $schema, mcpServers }; codebase-memory-mcp (OpenCode's
# local server converted per Pi's OpenCode conversion table: command
# array -> command string, environment -> env) always; context7 (remote
# -> URL entry) and searxng-mcp exactly when opencode.json carries them
# — search-mode seeds/removes them there before this seeder runs at the
# same call site, so the mirror tracks every add-on-toggle change and
# the agents stay in lockstep (ADR 0049 amends ADR 0048's "Context7
# always"). OpenCode's websearch built-in is an OpenCode
# tool, not an MCP server — never seeded. Pi's project config (.pi/
# under the working dir) is deliberately NOT seeded: project config
# loads only after project trust, so seeding the agent dir only keeps
# Pi's project-trust prompt away entirely.
#
# Symlinks (#220) — skills/ and AGENTS.md into the mounted OpenCode
# config dir (in-container paths; they dangle harmlessly on the host):
# one source of truth, so a skill or instruction added/edited on the
# OpenCode side (e.g. by the first-run setup's skills stage) is visible
# to Pi on the next start without re-seeding. init-workspace.sh seeds
# the kind-specific template AS .opencode_config/AGENTS.md for every
# workspace kind (chat copies AGENTS_chat.md there, pkm the pkm
# AGENTS.md), so the single AGENTS.md path is the workspace's
# instructions for every kind. A fresh/adopted workspace that does not
# have the targets yet still gets the links — they resolve once the
# OpenCode side seeds the files.
#
# Gating: the stored toolchain set (sandbox_config.json toolchains key,
# spec §10) must contain pi-agent — the same condition that gates the
# .pi_data mount in start.sh. A legacy container_edition can never
# carry pi-agent (it joins no shipped bundle), so the legacy read is a
# no-op; a missing/foreign config is one too.
#
# Mirror ownership: managed entries (tracked in the ledgers
# .pi_data/.managed-providers and .pi_data/.managed-mcp-servers) track
# the OpenCode side — a provider removed from opencode.json disappears
# from the mirror, a search-toggle switch away from searxng removes the
# SearXNG entry and the Context7 toggle removes the Context7 entry (the
# mirror tracks the OpenCode side: search-mode drops it from
# opencode.json, the seeder follows) — while entries the user
# hand-added to models.json or
# mcp.json survive every re-seed untouched. Idempotent: written only
# when the content changes; symlinks are replaced only when their
# target differs (a real file or directory in the way is user data and
# stays).
cmd_pi_config() {
  local workspace_path="${1:-}"
  [[ -n "$workspace_path" ]] || die "Usage: $0 pi-config <workspace-root>" 2
  # A missing jq skips the seed — warned, never a start blocker (the same
  # retry-on-next-start contract as the failure path in start.sh).
  command -v jq >/dev/null 2>&1 || {
    echo "Warning: pi-config skipped — jq missing; it retries on the next start." >&2
    return 0
  }
  validate_workspace_root "$workspace_path"

  local sb_cfg="${workspace_path}/.opencode_config/sandbox_config.json"
  [[ -f "$sb_cfg" ]] || return 0
  jq -e '.toolchains? // [] | index("pi-agent")' "$sb_cfg" >/dev/null 2>&1 || return 0

  local pi_dir="${workspace_path}/.pi_data"
  local models_file="${pi_dir}/models.json"
  local ledger_file="${pi_dir}/.managed-providers"
  local config_file="${workspace_path}/.opencode_config/opencode.json"
  local cred_dir="${workspace_path}/.opencode_data/credentials"
  mkdir -p "$pi_dir"
  chmod 700 "$pi_dir"

  # The previous mirror (the keep-last-list source and the hand-added
  # survivor pool); an unparsable file reads empty.
  local prev="{}"
  if [[ -f "$models_file" ]]; then
    prev=$(jq -c '.providers // {}' "$models_file" 2>/dev/null) || prev="{}"
  fi

  # The OpenCode side: the provider ids the mirror tracks.
  local oc_ids="[]"
  if [[ -f "$config_file" ]]; then
    oc_ids=$(jq -c '[.providers? // {} | keys[]] | sort' "$config_file" 2>/dev/null) || oc_ids="[]"
  fi
  local managed_now=""
  [[ -f "$ledger_file" ]] && managed_now="$(< "$ledger_file")"

  # out starts from the previous providers: hand-added entries (not in
  # opencode.json, never managed) survive untouched; managed entries
  # are refreshed below; stale managed entries are dropped last.
  local out="$prev"
  local managed_new=()
  local id
  while IFS= read -r id; do
    [[ -n "$id" ]] || continue
    managed_new+=("$id")
    local endpoint=""
    if [[ -f "$config_file" ]]; then
      endpoint=$(jq -r --arg id "$id" '.providers[$id].settings.baseURL // empty' "$config_file" 2>/dev/null) || endpoint=""
    fi
    local api_ref=""
    local cred_file="${cred_dir}/${id}"
    if [[ -f "$cred_file" ]]; then
      api_ref="!cat $(pi_credential_ref "$id")"
    fi
    # The model list: last good list by default (empty on first seed),
    # refreshed by the fetch when the endpoint answers.
    local models_json="[]"
    if jq -e --arg id "$id" 'has($id)' <<<"$prev" >/dev/null 2>&1; then
      models_json=$(jq -c --arg id "$id" '.[$id].models // []' <<<"$prev" 2>/dev/null) || models_json="[]"
    fi
    if [[ -n "$endpoint" ]]; then
      local token=""
      [[ -f "$cred_file" ]] && token="$(< "$cred_file")"
      local fetched=""
      fetched=$(pi_fetch_model_ids "$endpoint" "$token") || fetched=""
      if [[ -n "$fetched" ]]; then
        models_json="$fetched"
      else
        echo "Warning: fetching ${id}'s model list failed — the previous list stays in the mirror." >&2
      fi
    fi
    local entry
    entry=$(jq -n --arg baseUrl "$endpoint" --arg apiRef "$api_ref" --argjson models "$models_json" '
      ((if ($baseUrl | length) > 0 then {baseUrl: $baseUrl} else {} end)
       + {api: "openai-completions"}
       + (if ($apiRef | length) > 0 then {apiKey: $apiRef} else {} end)
       + {models: $models})') || die "Building the ${id} mirror entry failed"
    out=$(jq -c --arg id "$id" --argjson entry "$entry" '.[$id] = $entry' <<<"$out") ||
      die "Merging the ${id} mirror entry failed"
  done < <(printf '%s' "$oc_ids" | jq -r '.[]')

  # Managed entries whose provider left opencode.json are removed from
  # the mirror (the mirror tracks the OpenCode side).
  if [[ -n "$managed_now" ]]; then
    local mid mids=()
    read -ra mids <<< "$managed_now"
    for mid in "${mids[@]}"; do
      if ! printf '%s' "$oc_ids" | jq -e --arg id "$mid" 'index($id)' >/dev/null 2>&1; then
        out=$(jq -c --arg id "$mid" 'del(.[$id])' <<<"$out") || die "Removing the stale ${mid} mirror entry failed"
      fi
    done
  fi

  local doc
  doc=$(printf '%s' "$out" | jq -c '{providers: .}') || die "Serializing the Pi mirror failed"
  pi_write_atomic "$models_file" "$doc"

  # The managed-id ledger (space-separated ids): the ownership record
  # that separates seeder-written entries from hand-added ones.
  local ledger_new
  ledger_new="$(IFS=' '; echo "${managed_new[*]:-}")"
  if [[ "$ledger_new" != "$managed_now" ]]; then
    printf '%s\n' "$ledger_new" > "$ledger_file"
    chmod 600 "$ledger_file"
  fi

  # --- mcp.json (#220): MCP parity with OpenCode -----------------------------------
  # The gate is the OpenCode side's applied state: searxng-mcp is
  # mirrored exactly when opencode.json carries it — search-mode writes
  # it there before this seeder runs at the same call site (start.sh),
  # so the mirror tracks every search-toggle change and the agents stay
  # in lockstep. Context7 is gated the same way (ADR 0049 amends ADR
  # 0048's "Context7 always"): mirrored exactly when the OpenCode side
  # carries it, so the ledgered managed entry disappears with the
  # toggle. The managed set: codebase-memory-mcp always + the two
  # toggled servers when present. Managed entries are refreshed every
  # seed; stale managed entries (a toggled-off SearXNG MCP / Context7
  # removed on the OpenCode side) are removed; entries the user
  # hand-added to mcp.json survive untouched.
  local mcp_file="${pi_dir}/mcp.json"
  local mcp_ledger="${pi_dir}/.managed-mcp-servers"
  local mcp_managed='{"codebase-memory-mcp": {"command": "/usr/local/bin/codebase-memory-mcp", "env": {"HOME": "/home/dev"}}}'
  if [[ -f "$config_file" ]] && jq -e '.mcp.servers? // {} | has("context7")' "$config_file" >/dev/null 2>&1; then
    mcp_managed=$(jq -c '. + {"context7": {"url": "https://mcp.context7.com/mcp"}}' <<<"$mcp_managed")
  fi
  if [[ -f "$config_file" ]] && jq -e '.mcp.servers? // {} | has("searxng-mcp")' "$config_file" >/dev/null 2>&1; then
    mcp_managed=$(jq -c '. + {"searxng-mcp": {"command": "mcp-searxng"}}' <<<"$mcp_managed")
  fi

  local mcp_prev="{}"
  if [[ -f "$mcp_file" ]]; then
    mcp_prev=$(jq -c '.mcpServers // {}' "$mcp_file" 2>/dev/null) || mcp_prev="{}"
  fi
  local mcp_managed_now=""
  [[ -f "$mcp_ledger" ]] && mcp_managed_now="$(< "$mcp_ledger")"

  local mcp_out="$mcp_prev"
  if [[ -n "$mcp_managed_now" ]]; then
    local msrv msvrs=()
    read -ra msvrs <<< "$mcp_managed_now"
    for msrv in "${msvrs[@]}"; do
      if ! jq -e --arg id "$msrv" 'has($id)' <<<"$mcp_managed" >/dev/null 2>&1; then
        mcp_out=$(jq -c --arg id "$msrv" 'del(.[$id])' <<<"$mcp_out") ||
          die "Removing the stale ${msrv} MCP mirror entry failed"
      fi
    done
  fi
  mcp_out=$(jq -c --argjson managed "$mcp_managed" '. + $managed' <<<"$mcp_out") ||
    die "Merging the managed MCP mirror entries failed"

  local mcp_doc
  mcp_doc=$(printf '%s' "$mcp_out" | jq -c '{"$schema": "https://pi.dev/schemas/mcp.schema.json", mcpServers: .}') ||
    die "Serializing the Pi MCP mirror failed"
  pi_write_atomic "$mcp_file" "$mcp_doc"

  local mcp_ledger_new
  mcp_ledger_new="$(jq -r 'keys | join(" ")' <<<"$mcp_managed")"
  if [[ "$mcp_ledger_new" != "$mcp_managed_now" ]]; then
    printf '%s\n' "$mcp_ledger_new" > "$mcp_ledger"
    chmod 600 "$mcp_ledger"
  fi

  # --- shared skills + instructions (#220): symlinks into the mounted
  # OpenCode config dir (in-container paths — see pi_ensure_symlink and
  # the function comment above).
  pi_ensure_symlink "${pi_dir}/skills" "${PI_OPENCODE_CONFIG_DIR}/skills"
  pi_ensure_symlink "${pi_dir}/AGENTS.md" "${PI_OPENCODE_CONFIG_DIR}/AGENTS.md"
}

main() {
  local subcommand="${1:-}"
  shift 2>/dev/null || true

  case "$subcommand" in
    git-identity) cmd_git_identity "$@" ;;
    vcs-credentials) cmd_vcs_credentials "$@" ;;
    ai-provider) cmd_ai_provider "$@" ;;
    opencode-config) cmd_opencode_config "$@" ;;
    search-mode) cmd_search_mode "$@" ;;
    ai-provider-remove) cmd_ai_provider_remove "$@" ;;
    migrate-opencode-config) cmd_migrate_opencode_config "$@" ;;
    pi-config) cmd_pi_config "$@" ;;
    -h|--help|help|"") usage ;;
    *) die "Unknown subcommand: ${subcommand} (see --help)" 2 ;;
  esac
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main "$@"
fi
