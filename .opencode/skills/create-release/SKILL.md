---
name: create-release
description: Create a published GitHub release — regular or prerelease — from the dist/ folder via scripts/create-release.sh, bumping the patch digit when no version is given. Use when the user asks to create, cut, publish, or bump a release (e.g. "release v0.2.0", "new release from dist", "cut an rc"). Use ONLY when the user explicitly asks for a release.
---

# Create release from dist/

Run `scripts/create-release.sh` (details: `scripts/RELEASE_README.md`). It creates an orphan branch `release-dist-<version>` holding only `dist/` contents, cross-compiles the Go TUI into `dist/bin/` (Go 1.22+ required), pushes branch + tag, and publishes the GitHub release. Requires `gh` authenticated.

## Steps

1. **Resolve the version.**
   - Given (with or without `v` prefix): normalize to `v`-prefixed semver — `0.2.0` → `v0.2.0`.
   - Not given: take the latest tag and increment its last numeric segment by one — `v0.1.2` → `v0.1.3`:
     ```
     git tag -l 'v*' --sort=-v:refname | head -1
     ```
   - Remember that latest tag: it is the notes-diff base in step 4.
   - **Decide the channel** — regular or prerelease. The user's ask marks it ("cut an rc", "as a prerelease" → this release runs with `--pre-release`); the flag is the only prerelease identity (ADR-0046 — no tag-shape detection), so a suffixed version (`v0.3.0-rc.1`) from an ask that never said prerelease gets a confirmation instead of a silent regular publish.
   - Done when a `v`-prefixed semver is fixed and stated to the user, with the channel explicit.
2. **Check for collision.** The tag and the GitHub release must both be absent:
   ```
   git rev-parse --verify --quiet refs/tags/<version>   # must fail
   gh release view <version>                            # must fail
   ```
   If either exists, stop and report instead of overwriting.
   - Done when both are confirmed absent.
3. **Bump the toolchain pins** — regular releases only; a prerelease skips this step untouched (an rc may deliberately carry stale pins).
   The release branch is cut from the working tree's `dist/`, so every pin in `dist/toolchains/` (`base.Dockerfile` + `recipes/*.Dockerfile`) must hold its tool's latest released version. Pins: pip `==x.y.z`, npm `@x.y.z`, rustup `--default-toolchain <ver>`, and the version-embedded download URLs (glab, opencode, codebase-memory-mcp, arduino-cli). Suite pins stay: apt packages, `FROM ubuntu:24.04`, the nodesource `setup_22.x` line.
   - Look each latest up where the pin installs from: pypi `/pypi/<name>/json`, npm `/<name>/latest`, GitHub `/repos/<owner>/<repo>/releases/latest` (the github-URL pins and rust; arduino-cli's repo is `arduino/arduino-cli` even though its asset URL is downloads.arduino.cc), GitLab's API for glab (`projects/gitlab-org%2Fcli/releases?per_page=1`).
   - Never downgrade: GitHub's `releases/latest` sorts by release-object creation date and can report an old maintenance line while a newer line still ships — when the shipped pin already beats the reported latest, list `/releases?per_page=10` and take the newest tag on the pin's own line.
   - Bump only the version inside each pin's exact shape (the URL path, the `==`/`@` token). Fix in the same edit what the new version invalidates: `# extra:` paths the package stopped installing, scoped dep dirs it newly installs (`/usr/lib/node_modules/@<scope>` — the playwright `@playwright` precedent), and the matching keep-pins in `tests/test-build-images.sh`.
   - Re-check the hardcoded tools list: `internal/webserver/tctools.go`'s `toolchainTools` map feeds the New / Workspace-settings unit tooltips and mirrors README's "The shipped toolchains" table. A bump that adds, drops, renames a package, or changes a version named in a summary (OpenJDK 21, ROS 2 Jazzy, the arduino cores, …) rewrites that entry in both places — map and README row. Every recipe in `dist/toolchains/recipes/` has a map entry; a missing one renders the "user-authored recipe" fallback tooltip, and no test asserts the sync — this check is the only guard.
   - Gate and commit: `go test ./internal/discovery/ ./internal/webserver/` (discovery runs the extract+splice+re-lint over the real shipped catalog). Commit on the current branch, one line listing each bump old→new — the commit rides the notes range, so step 4 can account for it. Nothing outdated → say so and move on without a commit.
   - Done when every pin holds its latest, the tools list matches the bumped recipes, the tests pass, and the pin changes are committed — or, on a prerelease, when this step was skipped.
4. **Compose the release notes** — always, without being asked. The user never has to mention them; their absence never triggers the script's "Release <version> from dist/ folder" filler.
   - Diff against the pre-release tag from step 1 (if a version was given explicitly, diff against the latest existing tag):
     ```
     git log <base>..main --oneline
     ```
   - Write the body to a temp file, following the **Notes style** (below). Every entry of the log must land in a section, translated to user-facing prose (reference commits only by their `#<issue>`/PR refs, never by hash).
   - Done when every commit in the range is accounted for in a section.
5. **Run the script**, passing the notes through the env-var hook and confirming its prompt:
   ```
   printf 'y\n' | release_notes="$(cat <notes-file>)" ./scripts/create-release.sh --version <version> --title "Release <version>"
   ```
   A prerelease adds `--pre-release` (step 1's channel). The script has no `--notes` flag: its flag mode takes the body only from the `release_notes` env var, defaulting to the filler when that var is unset or empty. It reads a "Proceed? (y/N)" prompt from stdin even in flag mode; a run without piped input hits EOF and cancels silently with exit code 1. The piped `y` answers the script's *first* prompt — step 3's commit keeps the tree clean so it lands on the Proceed? prompt; a dirty tree or an old local `release-dist-*` branch (its own cleanup prompt) eats the answer first and the run cancels at EOF — delete a stale local release branch before running (`git branch -D`, a stale copy; remote branches stay).
   - Done when output ends with a published-release URL for `<version>`.
6. **Verify, then report:**
   ```
   git status --short --branch
   git tag -l <version>
   gh release view <version> --json isDraft,isPrerelease,url,body
   ```
   All must show: back on `main` with a clean tree, tag present, release published (not draft; `isPrerelease` true only when step 1's channel was prerelease), and `body` starting with the composed notes — any first-line filler means step 4 was skipped; fix with `gh release edit <version> --notes-file <notes-file>`. Report the release URL and that the release branch contains only `dist/` files.
   - Done when every check passes and the URL is in the reply.

## Notes style

Fixed house style — release notes in this shape every time, in english:

- `##` sections grouped by user-facing theme, most user-impacting first (e.g. `Update (TUI)`, `Containers / pods`, `Projects`, `Editions / images`, `Docs`). Reuse a section name from previous releases when its topic recurs (check one: `gh release view v* --json body -q .body`).
- Plain prose, no filler lead-in. Fix-bullets lead with the defect before the fix ("previously … exit 1"); feature-bullets lead with the capability.
- One bullet per user-visible change; short section-lead sentences allowed where a topic needs a frame (e.g. multi-ticket epics), otherwise none.
- Issue refs ride on the bullet (`#126`, ADR numbers).
- Skim (≤ one screen): trim process/test work to a line under a last section unless it is user-visible.

## Old release branches

Each release leaves a remote branch `release-dist-<old-version>`. List with `git branch -r | grep release-dist-`, delete with `git push origin --delete <branch>`. Clean these only when the user asks — except a stale *local* branch that would eat step 5's piped confirm; that one goes on the spot (`git branch -D`).

The script performs every git operation itself; change nothing else while running it.
