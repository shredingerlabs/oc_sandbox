#!/usr/bin/env bash
#
# Tests für init-workspace.sh (dist/)
# Prüft externes Verhalten: Projekt-Root-Struktur, Git-Heal für OpenCode-Web,
# Template-Kopien und Fehler bei nicht-leerem Ziel.
#
set -euo pipefail

PROJECT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INIT_SCRIPT="$PROJECT_ROOT/dist/scripts/init-workspace.sh"

test_home=$(mktemp -d)
trap 'rm -rf "$test_home"' EXIT

# git mocken: nur 'clone' ablehnen (offline-Szenario), Rest an echtes git
fake_bin="$test_home/bin"
mkdir -p "$fake_bin"
cat > "$fake_bin/git" <<'EOF'
#!/usr/bin/env bash
if [[ "$1" == "clone" ]]; then
  printf 'Mock: git clone blockiert (offline)\n' >&2
  exit 1
fi
exec /usr/bin/git "$@"
EOF
chmod +x "$fake_bin/git"
# Podman-Mock (lifecycle tests #124): Argumente protokollieren, alles
# gelingt; ss minimal antworten (start.sh Portprobe).
cat > "$fake_bin/podman" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "${PODMAN_LOG}"
exit 0
EOF
chmod +x "$fake_bin/podman"
cat > "$fake_bin/ss" <<'EOF'
#!/usr/bin/env bash
exit 0
EOF
chmod +x "$fake_bin/ss"
export PODMAN_LOG="$test_home/podman.log"
export PATH="$fake_bin:$PATH"

# --- Frischer Projekt-Root -----------------------------------------------------
root1="$test_home/kunde-a"

if ! bash "$INIT_SCRIPT" "$root1" > "$test_home/init-output" 2>&1; then
  printf 'init-workspace.sh failed on fresh root\n' >&2
  cat "$test_home/init-output" >&2
  exit 1
fi

# Git-Heal: OpenCode-Web braucht ein Git-Repo in project/ (sonst worktree "/"
# und Weboberflaeche ohne neue Sessions)
[[ -e "$root1/workspace/.git" ]]
[[ "$(git -C "$root1/workspace" rev-parse --is-inside-work-tree 2>/dev/null)" == "true" ]]

# Struktur
[[ -d "$root1/.opencode_config" ]]
[[ -f "$root1/.opencode_config/opencode.json" ]]
# `.env`-Schutz als Basisregel (alle Projekt-Arten)
jq -e '.permissions | any(.action == "read" and .resource == "*.env" and .effect == "deny")' \
  "$root1/.opencode_config/opencode.json" > /dev/null
jq -e '.permissions | any(.action == "read" and .resource == "*.env.*" and .effect == "deny")' \
  "$root1/.opencode_config/opencode.json" > /dev/null
# Secret-Deny als Basisregel (alle Projekt-Arten): gemountete Credential-Stores
# (.git_local, .ssh, Provider-Keys, OpenCode-auth, Service-Passwort) per
# read-Deny sperren; Shell-Kommandos, die Token ausgeben, per shell-Deny.
for res in \
  '/home/dev/.git_local/*' \
  '/home/dev/.local/share/opencode/credentials/*' \
  '/home/dev/.local/share/opencode/auth.json' \
  '/home/dev/.ssh/*' \
  '/home/dev/.config/opencode/service.json'
do
  jq -e --arg r "$res" '.permissions | any(.action == "read" and .resource == $r and .effect == "deny")' \
    "$root1/.opencode_config/opencode.json" > /dev/null
done
for cmd in 'gh auth token *' 'git credential fill *'; do
  jq -e --arg c "$cmd" '.permissions | any(.action == "shell" and .resource == $c and .effect == "deny")' \
    "$root1/.opencode_config/opencode.json" > /dev/null
done
[[ -f "$root1/.opencode_config/AGENTS.md" ]]
[[ -d "$root1/.opencode_config/skills" ]]
[[ -d "$root1/.opencode_data" ]]
[[ -d "$root1/.opencode_state" ]]
[[ -d "$root1/.cbm_cache" ]]
[[ -f "$root1/.git_local/gitconfig" ]]
# Credential store bridge: credentials file is written by the wizard only
# when a VCS token is captured — no token, no file (issue #38).
[[ ! -e "$root1/.git_local/credentials" ]]
# glab-cli/config.yml is created by the wizard (configure-workspace.sh
# vcs-credentials) on demand — no seed, no false "already exists" prompt.
[[ ! -e "$root1/.git_local/glab-cli" ]]
[[ -f "$root1/.ssh_local/config" ]]
[[ -f "$root1/.bash_local/bash_profile" ]]
# templates/scripts seeding was removed (5f032ac) — no project/scripts anymore
[[ ! -e "$root1/workspace/scripts" ]]

# Rechte
[[ "$(stat -c '%a' "$root1/.git_local")" == "700" ]]
[[ "$(stat -c '%a' "$root1/.opencode_state")" == "700" ]]
[[ "$(stat -c '%a' "$root1/.git_local/gitconfig")" == "600" ]]
[[ "$(stat -c '%a' "$root1/.ssh_local")" == "700" ]]
[[ "$(stat -c '%a' "$root1/.ssh_local/config")" == "600" ]]
[[ "$(stat -c '%a' "$root1/.bash_local/bash_profile")" == "644" ]]

# .gitignore-Empfehlung
grep -q '^\.git_local/$' "$root1/.gitignore"
grep -q '^\.opencode_state/$' "$root1/.gitignore"

# Offline-Clone bricht init nicht ab
grep -q 'Workspace root created' "$test_home/init-output"

printf 'init-workspace fresh root tests passed\n'

# --- Leeres, bereits existierendes Verzeichnis -----------------------------------
root2="$test_home/kunde-b"
mkdir -p "$root2"

if ! bash "$INIT_SCRIPT" "$root2" > /dev/null 2>&1; then
  printf 'init-workspace.sh failed on empty existing directory\n' >&2
  exit 1
fi
[[ -e "$root2/workspace/.git" ]]

printf 'init-workspace empty-dir tests passed\n'

# --- Nicht-leeres Verzeichnis -----------------------------------------------------
root3="$test_home/kunde-c"
mkdir -p "$root3"
touch "$root3/belegt"

if bash "$INIT_SCRIPT" "$root3" > /dev/null 2>&1; then
  printf 'init-workspace.sh should fail on non-empty existing directory\n' >&2
  exit 1
fi
[[ ! -e "$root3/workspace" ]]

printf 'init-workspace non-empty-dir tests passed\n'

# --- cloned-Quelle (--repo_url): project/ bleibt leer, kein git init ---------------
root4="$test_home/kunde-d"

if ! bash "$INIT_SCRIPT" "$root4" --repo_url https://example.com/repo.git > /dev/null 2>&1; then
  printf 'init-workspace.sh failed with --repo_url\n' >&2
  exit 1
fi
[[ ! -e "$root4/workspace/.git" ]]
[[ ! -e "$root4/workspace/scripts" ]]
[[ -f "$root4/.opencode_config/opencode.json" ]]
[[ -f "$root4/.git_local/gitconfig" ]]

printf 'init-workspace cloned-repo tests passed\n'

# --- Chat-Agent-Vorlage (--workspace_kind chat) ---------------------------------
root5="$test_home/kunde-e"

if ! bash "$INIT_SCRIPT" "$root5" --workspace_kind chat > /dev/null 2>&1; then
  printf 'init-workspace.sh failed with --workspace_kind chat\n' >&2
  exit 1
fi
grep -q 'Chat assistant' "$root5/.opencode_config/AGENTS.md"
# Standard-Root (root1) trägt die normale Vorlage ohne den Chat-Marker
! grep -q 'Chat assistant' "$root1/.opencode_config/AGENTS.md"

# Unbekannter Vorlagenwert wird abgewiesen
if bash "$INIT_SCRIPT" ""$test_home/kunde-f"" --workspace_kind nope > /dev/null 2>&1; then
  printf 'init-workspace.sh should reject an unknown --workspace_kind\n' >&2
  exit 1
fi

printf 'init-workspace chat-template tests passed\n'

# --- PKM (issue #122): Seeding für --workspace_kind pkm ---------------------------
# Wiki-Schema-Marker aus dist/templates/pkm/AGENTS.md
pkm_tpl="$PROJECT_ROOT/dist/templates/pkm"
[[ -f "$pkm_tpl/AGENTS.md" ]]
root_pkm="$test_home/pkm-a"

if ! bash "$INIT_SCRIPT" "$root_pkm" --workspace_kind pkm > "$test_home/pkm-output" 2>&1; then
  printf 'init-workspace.sh failed with --workspace_kind pkm\n' >&2
  cat "$test_home/pkm-output" >&2
  exit 1
fi

# AGENTS.md ist immer das Wiki-Schema
grep -q 'Personal Knowledge Wiki' "$root_pkm/.opencode_config/AGENTS.md"
! grep -q 'Chat assistant' "$root_pkm/.opencode_config/AGENTS.md"

# agents/commands/skills aus den PKM-Templates sind kopiert
for d in agents commands skills; do
  [[ -d "$root_pkm/.opencode_config/$d" ]]
done
for a in wiki researcher linter; do
  [[ -f "$root_pkm/.opencode_config/agents/${a}.md" ]]
done
for c in ingest query lint synthesize review; do
  [[ -f "$root_pkm/.opencode_config/commands/${c}.md" ]]
done
for s in wiki-ingest wiki-lint wiki-review wiki-synthesize; do
  [[ -f "$root_pkm/.opencode_config/skills/${s}/SKILL.md" ]]
done

# wiki.md-Frontmatter: beschränkt nur notes/ und raw/ (Rechte-Angleichung)
grep -q 'resource: "notes/\*"' "$root_pkm/.opencode_config/agents/wiki.md"
grep -q 'resource: "raw/\*"' "$root_pkm/.opencode_config/agents/wiki.md"
! grep -q 'only agent with write access' "$root_pkm/.opencode_config/agents/wiki.md"
# Schema: notes/raw bleibt read-only, die globale Wiki-Sperre entfällt
grep -q 'READ-ONLY' "$root_pkm/.opencode_config/AGENTS.md"
! grep -q 'Never edit outside' "$root_pkm/.opencode_config/AGENTS.md"
# researcher/linter bleiben vollständig read-only (5 deny-Regeln, unverändert)
[[ "$(grep -c 'effect: deny' "$root_pkm/.opencode_config/agents/researcher.md")" == 5 ]]
[[ "$(grep -c 'effect: deny' "$root_pkm/.opencode_config/agents/linter.md")" == 5 ]]
grep -q 'resource: "\*"' "$root_pkm/.opencode_config/agents/researcher.md"

# opencode.json: default_agent + Basis-Rechte + pkm-Edit-Denies (Rechte-Angleichung)
oc_json="$root_pkm/.opencode_config/opencode.json"
[[ "$(jq -r '.default_agent' "$oc_json")" == "wiki" ]]
# Basis-Rechte wie in anderen Modi: external_directory allows + .env/Secret-Denies
# (7 Basisregeln + 2 .env + 5 external_directory = 14, plus 2 pkm-Edit-Denies)
[[ "$(jq -r '.permissions | length' "$oc_json")" == 16 ]]
jq -e '.permissions | any(.action == "external_directory" and .resource == "/home/dev/*" and .effect == "allow")' \
  "$oc_json" > /dev/null
jq -e '.permissions | any(.action == "read" and .resource == "*.env" and .effect == "deny")' \
  "$oc_json" > /dev/null
jq -e '.permissions | any(.action == "read" and .resource == "*.env.*" and .effect == "deny")' \
  "$oc_json" > /dev/null
# Einschränkung: nur edit auf notes/ und raw/
jq -e '.permissions | any(.action == "edit" and .resource == "notes/*" and .effect == "deny")' \
  "$oc_json" > /dev/null
jq -e '.permissions | any(.action == "edit" and .resource == "raw/*" and .effect == "deny")' \
  "$oc_json" > /dev/null
# Alte Sperren entfallen: globales edit-Deny, Wiki-Regeln, Shell-ask-all; die
jq -e 'all(.permissions[]; .action != "edit" or .resource != "*")' "$oc_json" > /dev/null
jq -e 'all(.permissions[]; .resource != "wiki/*")' "$oc_json" > /dev/null
# Alte Sperren entfallen: globales edit-Deny, Wiki-Regeln, Shell-ask-all; die
# Shell-Regeln aus dem Basis-Seed sind reine Token-Denies
jq -e 'all(.permissions[]; .action != "shell" or .effect == "deny")' "$oc_json" > /dev/null
jq -e 'all(.permissions[]; .action != "external_directory" or .resource != "*" or .effect != "ask")' \
  "$oc_json" > /dev/null
# Basis-Seed bleibt erhalten
jq -e '.mcp.servers["codebase-memory-mcp"], .websearch' "$oc_json" > /dev/null
# Idle-Eviction-Seed aus dem Template (Second-Tab-Modell-Bug)
jq -e '.experimental.location_idle_timeout == false' "$oc_json" > /dev/null
# CBM-HOME-Seed aus dem Template (CBM verweigert "$HOME" als Index-Root)
jq -e '.mcp.servers["codebase-memory-mcp"].environment.HOME == "/home/dev"' "$oc_json" > /dev/null

# .gitignore: PKM-Einträge angehängt, ohne Duplikate
for entry in '.obsidian/workspace*.json' '.obsidian/cache' '.trash/' '.DS_Store'; do
  grep -qxF "$entry" "$root_pkm/.gitignore"
done
[[ "$(grep -c '^\.opencode_config/$' "$root_pkm/.gitignore")" == 1 ]]

# Vault-Skelett: notes/, raw/, wiki/ — index.md mit OKF-Bundle-Metadaten
for d in notes raw wiki; do
  [[ -d "$root_pkm/workspace/$d" ]]
done
grep -q 'okf_version: "0.3"' "$root_pkm/workspace/wiki/index.md"
grep -q 'title: Personal Knowledge Wiki' "$root_pkm/workspace/wiki/index.md"

printf 'init-workspace pkm seeding tests passed\n'

# --- PKM cloned flow: Seed überlebt den In-Container-Clone ----------------------
# Der Clone (im Container, später) schreibt project/AGENTS.md — der Seed in
# .opencode_config/ bleibt das Wiki-Schema (creation-time seeding, kein Re-Run).
root_pkm_clone="$test_home/pkm-b"

if ! bash "$INIT_SCRIPT" "$root_pkm_clone" --workspace_kind pkm \
  --repo_url https://example.com/repo.git > /dev/null 2>&1; then
  printf 'init-workspace.sh failed with pkm --repo_url\n' >&2
  exit 1
fi

# Clone-Simulation: das geklonte Repo bringt seine eigene AGENTS.md mit
printf '# fremde AGENTS.md aus dem Repo\n' > "$root_pkm_clone/workspace/AGENTS.md"

grep -q 'Personal Knowledge Wiki' "$root_pkm_clone/.opencode_config/AGENTS.md"
! cmp -s "$root_pkm_clone/workspace/AGENTS.md" "$root_pkm_clone/.opencode_config/AGENTS.md"
[[ "$(jq -r '.default_agent' "$root_pkm_clone/.opencode_config/opencode.json")" == "wiki" ]]

printf 'init-workspace pkm cloned-repo tests passed\n'

# --- PKM-Lebenszyklus (#124): angelegt → Start auf pkm-Edition → Editionswechsel
# Volle Kette mit gemocktem Podman: das geseedete Projekt startet auf
# opencode-sandbox-pkm, und ein spaeterer Editionswechsel (next-start-Apply
# des Settings-Flows) seedet nie neu und entfernt die PKM-Dateien nicht.
seed_files=(
  ".opencode_config/AGENTS.md"
  ".opencode_config/opencode.json"
  ".opencode_config/agents/wiki.md"
  ".opencode_config/commands/ingest.md"
  ".opencode_config/skills/wiki-ingest/SKILL.md"
  ".gitignore"
  "workspace/notes"
  "workspace/raw"
  "workspace/wiki"
  "workspace/wiki/index.md"
)
seed_state() {
  ( cd "$root_pkm" && for f in "${seed_files[@]}"; do
      if [[ -d "$f" ]]; then printf 'dir %s\n' "$f"
      else sha256sum "$f"; fi
    done )
}

# Das Go-Wizard (sandboxcfg.Create + PatchString) legt die sandbox_config.json
# an, bevor der erste Start laeuft — hier nachgebildet (jq-Spiegel des
# Create-Payloads fuer ein pkm-Projekt, ADR 0049: die Add-Ons-Booleans,
# search_mode wird nie geschrieben).
jq -n '{container_edition: "pkm", container_modes: ["skills"], start_option: "opencode",
        cbm_auto_index: true, cbm_auto_watch: true, ai_provider: "none",
        workspace_source: "empty", repo_url: "", workspace_kind: "pkm",
        use_websearch: true, use_searxng: false, use_context7: true,
        setup_complete: false, version: "2.0"}' \
  > "$root_pkm/.opencode_config/sandbox_config.json"

if ! bash "$PROJECT_ROOT/dist/scripts/start.sh" "$root_pkm" --edition pkm --detach \
  > "$test_home/pkm-start" 2>&1; then
  printf 'start.sh failed for the pkm edition\n' >&2
  cat "$test_home/pkm-start" >&2
  exit 1
fi
# toolchain sets (#200, spec §8): the container runs the derived
# opencode-sandbox-set:<hash12> — pkm expands to the base-only set
# shellcheck source=../dist/scripts/lib-identity.sh
source "$PROJECT_ROOT/dist/scripts/lib-identity.sh"
baseonly_tag="$(tc_set_tag "$PROJECT_ROOT/dist/toolchains/base.Dockerfile")"
grep -q -- "opencode-sandbox-set:" "$PODMAN_LOG"
grep -q -- " $baseonly_tag " "$PODMAN_LOG"
printf 'pkm start on the base-only set passed\n'

baseline="$(seed_state)"
# Und zurueck... (vorerst) — Switch: das Settings-Rewrite der Go-TUI aendert
# nur container_edition in sandbox_config.json; hier gespiegelt mit jq.
tmp_cfg="$(mktemp)"
jq '.container_edition = "swdev"' "$root_pkm/.opencode_config/sandbox_config.json" > "$tmp_cfg"
mv "$tmp_cfg" "$root_pkm/.opencode_config/sandbox_config.json"

swdev_tag="$(tc_set_tag "$PROJECT_ROOT/dist/toolchains/base.Dockerfile" \
  cpp "$PROJECT_ROOT/dist/toolchains/recipes/cpp.Dockerfile" \
  go "$PROJECT_ROOT/dist/toolchains/recipes/go.Dockerfile" \
  java "$PROJECT_ROOT/dist/toolchains/recipes/java.Dockerfile" \
  rust "$PROJECT_ROOT/dist/toolchains/recipes/rust.Dockerfile")"
if ! bash "$PROJECT_ROOT/dist/scripts/start.sh" "$root_pkm" --edition swdev --detach \
  > "$test_home/pkm-switch" 2>&1; then
  printf 'start.sh failed for the switched-away pkm project\n' >&2
  cat "$test_home/pkm-switch" >&2
  exit 1
fi
[[ "$(seed_state)" == "$baseline" ]]
grep -q -- " $swdev_tag " "$PODMAN_LOG"

# und zurueck auf pkm — ebenfalls ohne Re-Seed (Rewrite der Go-TUI gespiegelt)
jq '.container_edition = "pkm"' "$root_pkm/.opencode_config/sandbox_config.json" > "$tmp_cfg"
mv "$tmp_cfg" "$root_pkm/.opencode_config/sandbox_config.json"

if ! bash "$PROJECT_ROOT/dist/scripts/start.sh" "$root_pkm" --edition pkm --detach \
  > /dev/null 2>&1; then
  printf 'start.sh failed switching back to the pkm edition\n' >&2
  exit 1
fi
[[ "$(seed_state)" == "$baseline" ]]

# project_kind bleibt im Config-Dokument vermerkt (einmalig bei Erstellung festgelegt)
[[ "$(jq -r '.workspace_kind' "$root_pkm/.opencode_config/sandbox_config.json")" == "pkm" ]]

printf 'init-workspace pkm lifecycle tests passed\n'
