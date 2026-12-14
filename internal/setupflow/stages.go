package setupflow

import (
	"fmt"
	"strings"

	"github.com/shredingerlabs/oc-sandbox/internal/cmdrun"
	"github.com/shredingerlabs/oc-sandbox/internal/discovery"
	"github.com/shredingerlabs/oc-sandbox/internal/identity"
	"github.com/shredingerlabs/oc-sandbox/internal/openworkspace"
	"github.com/shredingerlabs/oc-sandbox/internal/registry"
	"github.com/shredingerlabs/oc-sandbox/internal/sandboxcfg"
)

// container Dirname conventions (start-tui.sh container_name_for_project).
const containerPrefix = "opencode-sandbox-"

// RunnerFactory builds a per-workspace PipelineStager; main wiring passes
// the app's cmdrun.Runner and script paths here. It is the thin ops seam
// this flow launches its stages through (#82's task-manager retrofit
// sweeps this factory).
type RunnerFactory func(root string) Stager

// NewStagerFor returns the production stage runner for a workspace root.
// The script paths are constructor args so the wiring decides the
// install layout (the wiring resolves it via webserver.LayoutFor), not this package.
func NewStagerFor(run cmdrun.Runner, home string, reg *registry.Registry, startScript, configureScript, toolchains string) RunnerFactory {
	return func(root string) Stager {
		return &PipelineStager{
			Home: home, Root: root, Reg: reg, Runner: run,
			StartScript:     startScript,
			ConfigureScript: configureScript,
			Toolchains:      toolchains,
		}
	}
}

// PipelineStager drives the in-container stages by shelling out to
// start.sh (container start, detached) and podman exec (probe, clone,
// CBM config); the skills stage is interactive and therefore launched by
// the view's Exec seam. All logic tested here against fakes — the
// in-container behavior is verified on a podman machine later.
type PipelineStager struct {
	Home, Root string
	Reg        *registry.Registry
	Runner     cmdrun.Runner

	StartScript     string
	ConfigureScript string
	Toolchains      string // toolchains dir — the config read's bundle-map root

	cloned bool // memoized from sandbox config on first Run
}

var _ Stager = (*PipelineStager)(nil)

// Name implements Stager (context titles, ADR 0011).
func (p *PipelineStager) Name(stage Stage) string { return stageTitles[stage] }

// Interactive implements Stager: only the skills stage needs a raw
// terminal (ADR 0014).
func (p *PipelineStager) Interactive(stage Stage) bool { return stage == StageSkills }

// ExecFor implements Stager: the skills command argv for tea.ExecProcess
// (nil for all non-interactive stages).
func (p *PipelineStager) ExecFor(stage Stage, root string) []string {
	if stage != StageSkills {
		return nil
	}
	config, err := p.config()
	if err != nil {
		return nil
	}
	name, err := p.containerName()
	if err != nil {
		return nil
	}
	return p.skillsArgv(name, config.RepoURL)
}

// Run implements Stager: executes one stage's host-side command chain,
// streaming its combined output line by line through emit.
func (p *PipelineStager) Run(stage Stage, emit func(string)) error {
	switch stage {
	case StageStart:
		return p.startContainer(emit)
	case StageClone:
		return p.cloneStage(emit)
	case StageCBM:
		return p.cbmStage(emit)
	default: // StageSkills is impossible through Run — ref-guard
		return fmt.Errorf("setupflow: stage %q is interactive and runs via ExecFor", stage)
	}
}

// config reads the sandbox config lazily (fresh per call) through the
// toolchain-sets migration read path (spec §10).
func (p *PipelineStager) config() (sandboxcfg.Config, error) {
	return sandboxcfg.Read(sandboxcfg.Path(p.Root), p.Toolchains)
}

func (p *PipelineStager) workspace() (registry.Workspace, error) {
	return p.Reg.ByPath(p.Root)
}

func (p *PipelineStager) containerName() (string, error) {
	proj, err := p.workspace()
	if err != nil {
		return "", err
	}
	return containerPrefix + proj.ContainerID, nil
}

// skillsPrompt is the exact interactive skills-setup prompt (ADR 0014):
// the setup skill asks the user questions in a real terminal — no
// non-interactive variant exists. The @-mention targets the skill
// directly even though its SKILL.md sets disable-model-invocation.
const skillsPrompt = "@setup-matt-pocock-skills"

func (p *PipelineStager) skillsArgv(container string, _ string) []string {
	// v2 regular TUI supports --prompt (root flag), so no `mini` drop-in and
	// no -m: the model comes from the config default (ADR 0014/0024).
	return []string{"podman", "exec", "-it", "--user", "dev", container,
		"opencode", "--prompt", skillsPrompt}
}

// SkillsShellCommand renders the skills stage as ONE shell command line
// — the exact podman-exec prompt (ADR 0014). The WebUI appends the
// status-file exit relay to it (#161) and hands the whole line to a
// host terminal window (or shows it copyable on the headless fallback).
func SkillsShellCommand(container string) string {
	return "podman exec -it --user dev " + container +
		` opencode --prompt "` + skillsPrompt + `"`
}

// startContainer implements build-or-reuse (data-map §3, the start
// path): a container already running the stored selection's derived set
// image is reused (set-tag refs only — WP-6/§10; a stale or old-world
// ref refuses with the mismatch note, the web's Open screen is the
// prompt); a missing set image refuses with the Images hint (Build now
// rides setup/retry's build=1 in the web).
func (p *PipelineStager) startContainer(emit func(string)) error {
	name, err := p.containerName()
	if err != nil {
		return err
	}
	config, err := p.config()
	if err != nil {
		return err
	}
	// The §10 unresolved refusal (WP-10): before any machinery — one
	// refusal everywhere, the old image/container never touched.
	if !config.Resolved {
		return config.UnresolvedError()
	}
	// The stored selection's derived set tag (spec §6): the reuse
	// verdict and the image check key on it.
	tag, tagOK := "", false
	if config.Resolved {
		tag, tagOK = openworkspace.SetTagFor(p.Toolchains, config.Toolchains)
	}

	running, rerr := runningSet(p.Runner)
	if rerr != nil {
		return fmt.Errorf("podman ps reconciliation failed: %v", rerr)
	}
	liveRef := ""
	for _, c := range discovery.RunningContainersWithImages(p.Runner) {
		if c.Name == name {
			liveRef = c.Image
		}
	}
	if running[name] {
		if tagOK {
			if parsed := discovery.ParseImageRef(liveRef); parsed.Kind == discovery.RefSet &&
				parsed.Tag == strings.TrimPrefix(tag, identity.SetRepo+":") {
				emit("Container already running — reusing " + name)
				return p.Reg.UpdateStatus(p.Root, "running")
			}
			ref := liveRef
			if parsed := discovery.ParseImageRef(liveRef); parsed.Kind == discovery.RefLegacy {
				if _, known := sandboxcfg.ExpandBundle(p.Toolchains, parsed.ID); known {
					ref = parsed.ID + " (predates toolchain sets)"
				} else {
					ref = parsed.ID + " (predates toolchain sets, members unknown)"
				}
			}
			return fmt.Errorf("container runs %s — the workspace's set is %s; open the workspace to use it or switch", ref, tag)
		}
		emit("Container already running — reusing " + name)
		return p.Reg.UpdateStatus(p.Root, "running")
	}
	if tagOK {
		if _, err := p.Runner.Output("podman", "image", "exists", tag); err != nil {
			return fmt.Errorf("set image %s is not built yet — build it under Settings → Images, or retry and choose Build now", tag)
		}
	} else if config.Resolved {
		return fmt.Errorf("the set image could not be derived from the stored selection — check the toolchain recipes")
	}

	proj, err := p.workspace()
	if err != nil {
		return err
	}
	args := append([]string{"bash", p.StartScript, p.Root},
		openworkspace.SelectionFlags(config)...)
	args = append(args, "--container-id", proj.ContainerID)
	args = append(args, containerModeFlags(config.ContainerModes)...)
	if config.UseProxy {
		args = append(args, "--use_proxy")
	}
	if config.UseStt {
		args = append(args, "--use_stt")
	}
	args = append(args, openworkspace.SearchFlags(config.UseWebsearch, config.UseSearxng, config.UseContext7)...)
	if config.StartOption == "web" {
		args = append(args, "--start_web")
	}
	args = append(args, "--detach")

	out, err := p.Runner.Output(args[0], args[1:]...)
	for _, l := range cmdrun.Lines(out) {
		emit(l)
	}
	if err != nil {
		return fmt.Errorf("start.sh failed: %v (last: %s)", err, lastLines(out, 3))
	}
	// container_status running only after a verified start op (data-map
	// §3): the runner reports success, so the mirror flips here.
	return p.Reg.UpdateStatus(p.Root, "running")
}

func containerModeFlags(modes []string) []string {
	var out []string
	for _, m := range modes {
		out = append(out, "--"+m)
	}
	return out
}

// runningSet reconciles the live podman ps set against a workspace
// container (discovery.RunningContainers with a distinguishable error).
func runningSet(run cmdrun.Runner) (map[string]bool, error) {
	out, err := run.Output("podman", "ps", "--format", "{{.Names}}", "--filter", "name=opencode-sandbox-")
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, l := range cmdrun.Lines(out) {
		set[l] = true
	}
	return set, nil
}

func lastLines(out string, n int) string {
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// probeScript / cloneScript mirror the in-container bash of
// run_first_run_clone (start-tui.sh:1452): URL match marks the flag
// without re-cloning; the clone cleans the target first. For a pkm
// workspace ($2 == pkm) the creation-time vault skeleton (notes/raw/
// wiki with the OKF wiki/index.md bundle metadata, #122) is stashed
// before the wipe and restored no-clobber after the clone — the repo
// content wins over the seed, matching init-workspace.sh's
// "seed index.md only when absent" guard; a failed clone restores for
// the retry.
const probeScript = `[[ "$(git -C /home/dev/workspace config --get remote.origin.url 2>/dev/null)" == "$1" ]] && git -C /home/dev/workspace rev-parse --verify -q HEAD >/dev/null 2>&1`

const cloneScript = `stash=/tmp/pkm_vault_preserve; kind="${2:-}"
if [[ "$kind" == pkm ]]; then
  rm -rf "$stash"; mkdir -p "$stash"
  for d in notes raw wiki; do
    [[ -e /home/dev/workspace/$d ]] && cp -a /home/dev/workspace/$d "$stash/"
  done
fi
rm -rf /home/dev/workspace/* /home/dev/workspace/.[!.]* 2>/dev/null || true
git clone -- "$1" /home/dev/workspace; rc=$?
if [[ "$kind" == pkm ]]; then
  for d in notes raw wiki; do
    if [[ -d "$stash/$d" ]]; then
      if [[ -e /home/dev/workspace/$d ]]; then
        cp -an "$stash/$d/." /home/dev/workspace/$d/ 2>/dev/null || true
      else
        cp -a "$stash/$d" /home/dev/workspace/
      fi
    fi
  done
fi
rm -rf "$stash"; exit $rc`

// cbmConfigScript is the hardcoded CBM configuration (start-tui.sh:1543):
// auto_index / auto_index_limit / auto_watch.
const cbmConfigScript = `codebase-memory-mcp config set auto_index true && codebase-memory-mcp config set auto_index_limit 50000 && codebase-memory-mcp config set auto_watch true`

// cbmIndexScript seeds the project before anyone can use the CBM UI
// (cbm_ui). CBM derives a session's project from the whole container path
// (/home/dev/workspace → home-dev-workspace), while the UI's setup wizard
// defaults the name to the path's basename (workspace). A UI-created
// basename project owns the same root, so session auto-index adopts that
// name while the watcher only ever looks for the path-derived db — the
// project then never auto-syncs. Seeding the derived name first makes the
// wizard's same-root check refuse a second project.
const cbmIndexScript = `codebase-memory-mcp cli --quiet index_repository '{"repo_path":"/home/dev/workspace"}'`

// cloneStage runs the in-container probe and, when needed, the clone.
// A URL match returns ErrURLMatch, which the machine treats as success
// without writing a new clone.
func (p *PipelineStager) cloneStage(emit func(string)) error {
	config, err := p.config()
	if err != nil {
		return err
	}
	repoURL := config.RepoURL
	if strings.TrimSpace(repoURL) == "" {
		return fmt.Errorf("no repo URL recorded for this workspace")
	}
	name, err := p.containerName()
	if err != nil {
		return err
	}

	emit("Probing repo URL: " + repoURL)
	out, err := p.Runner.Output("podman", "exec", "--user", "dev", name,
		"bash", "-c", probeScript, "_", repoURL)
	for _, l := range cmdrun.Lines(out) {
		emit(l)
	}
	if err == nil {
		emit("Repository already cloned.")
		return ErrURLMatch
	}

	emit("Cloning repository…")
	out, err = p.Runner.Output("podman", "exec", "--user", "dev", name,
		"bash", "-c", cloneScript, "_", repoURL, config.WorkspaceKind)
	for _, l := range cmdrun.Lines(out) {
		emit(l)
	}
	if err != nil {
		return fmt.Errorf("git clone failed for %s: %v (last: %s)", repoURL, err, lastLines(out, 5))
	}
	emit("Clone complete.")
	return nil
}

func (p *PipelineStager) cbmStage(emit func(string)) error {
	name, err := p.containerName()
	if err != nil {
		return err
	}
	out, err := p.Runner.Output("podman", "exec", "--user", "dev", name, "bash", "-c", cbmConfigScript)
	for _, l := range cmdrun.Lines(out) {
		emit(l)
	}
	if err != nil {
		return fmt.Errorf("Codebase Memory configuration failed: %v (last: %s)", err, lastLines(out, 5))
	}
	// Best-effort seed: a failed initial index must not fail setup —
	// auto_index retries from the configured session on the next MCP
	// connection. Surface the failure lines, then continue.
	emit("Indexing the workspace for the code graph…")
	out, err = p.Runner.Output("podman", "exec", "--user", "dev", name, "bash", "-c", cbmIndexScript)
	if err != nil {
		for _, l := range cmdrun.Lines(out) {
			emit(l)
		}
		emit("CBM initial index failed (auto-index retries on the next session).")
	}
	emit("CBM configuration done.")
	return nil
}
