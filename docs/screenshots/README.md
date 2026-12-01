# Screenshots

WebUI and TUI screenshots for the README and user docs (`docs/index.html`).

Paths when embedding:

- Repo root `README.md` / docs: `docs/screenshots/<file>`
- `docs/index.html`: `screenshots/<file>`

## Index

| File | Shows | Doc destination |
| --- | --- | --- |
| `tui-launcher.png` | TUI launcher: `Open WebUI` / `Quit`, tokenized WebUI URL | README § Launch and WebUI |
| `tui-quit-confirm.png` | Quit confirmation: stop running containers? | README § Launch and WebUI |
| `workspaces-open.png` | Workspace → Open; favorites and registered cards (light) | README § Open Workspace |
| `workspaces-open-dark.png` | Same Open screen in dark theme | README § The screens (theme toggle) |
| `workspaces-open-starting.png` | Card queued/starting behind a running op | README § Open Workspace |
| `workspaces-open-dictation.png` | Card with dictation-sidecar (mic) icon | README § Dictation |
| `new-workspace-standard.png` | New Workspace wizard, Standard mode | README § New Workspace |
| `new-workspace-advanced.png` | New Workspace wizard, Advanced (toolchains, modes, search) | README § New Workspace |
| `new-workspace-modes-search.png` | Closeup: Modes / Dictation / Search rows | README § New Workspace, § Dictation |
| `new-workspace-from-repo.png` | From Repo source with repo URL | README § New Workspace |
| `new-workspace-confirm.png` | "Create this workspace?" summary confirm | README § New Workspace |
| `new-workspace-building-toolchains.png` | "Building toolchain set" progress banner | README § Toolchain sets |
| `settings-workspace.png` | Full Workspace Settings page | README § Workspace settings |
| `settings-vcs-tracker.png` | Settings → VCS Tracker catalog and add form | README § The screens (reusable catalogs) |
| `settings-ai-provider.png` | Settings → AI-Provider catalog and add form | README § The screens (reusable catalogs) |
| `settings-images.png` | Settings → Images list, nothing built | README § The screens (Images/Containers) |
| `settings-images-recipe-pins.png` | Base recipe expanded: version pins, apply/search/check | README § Toolchain sets |
| `settings-images-build-running.png` | Image build in progress (`op running`, cached base) | README § The screens (Images/Containers) |
| `settings-images-built-sets.png` | Built set images with sizes and in-use/unused markers | README § Toolchain sets |
| `settings-update.png` | Update card with prerelease available | README § Update / Uninstall |
| `opencode-skills-setup.png` | First-run skills setup in the OpenCode TUI | README § New Workspace (first-run setup) |
| `opencode-skills-setup-issue-tracker.png` | Skills setup question: issue tracker choice | README § New Workspace (first-run setup) |
| `opencode-skills-setup-agents-md.png` | Skills setup question: AGENTS.md vs CLAUDE.md | README § New Workspace (first-run setup) |
| `opencode-command-palette.png` | OpenCode TUI slash-command palette | OpenCode usage docs |
| `opencode-dictation-review.png` | Dictation transcript review overlay | README § Dictation |
| `opencode-webui.png` | OpenCode Web UI in the browser | README § Open Workspace (Web) |

## Naming

`<area>-<screen>[-<state>].png` — `tui-`, `workspaces-`, `new-workspace-`, `settings-`, `opencode-`.
Keep names descriptive; add a row here when adding a screenshot.
