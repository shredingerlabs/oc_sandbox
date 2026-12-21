# Dictation (local STT) — verification matrix

Spec: [#164](https://github.com/shredingerlabs/oc_sandbox/issues/164) · ADR: [0036](../adr/0036-dictation-stt-member-and-mic-capture.md)

Most of dictation's external behavior lives inside the OpenCode TUI, a real
browser, and a real PulseAudio/WSLg audio session — none of which a CI
environment has. ADR-0036 therefore maps these items to a **manual pass**;
this file is the checklist. Items marked **pending** need a machine with
audio hardware (and, for the TUI/plugin items, a workspace with dictation
enabled and the `oc-stt` image built).

Machine-verifiable parts (test seams, per the spec's testing decisions) are
already wired into the repo suites and listed at the bottom.

## Manual pass (pending — needs real hardware)

| #     | Item                            | How to verify                                                                                                                                                                                                                           | Result  |
| ----- | ------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| 1[x]  | Image builds                    | Build the `oc-stt` image on a real host (`podman build --network host -t oc-stt -f dist/stt/Dockerfile dist/stt/`, or the Images screen's STT row): whisper.cpp v1.9.5 compiles, `ggml-small.bin` passes its sha256 check, image ≈ ≤1.5 GB  | pending |
| 2     | Transcription round-trip        | Run a workspace with dictation on; `curl -F file=@16k-mono.wav -F response_format=json http://127.0.0.1:8091/inference` returns `{"text": …}`                                                                                           | pending |
| 3     | Sidecar page                    | Open `http://127.0.0.1:8091/` in a browser; the dictation page is served by the member (same port)                                                                                                                                      | pending |
| 4 [X] | Plugin auto-loads               | Start a dictation workspace; the TUI shows the seeded plugin (palette: "Dictate: start/stop recording", `/dictate` slash). Probes whether the shipped opencode resolves `@opencode/plugin/tui` without an npm install in the config dir | pending |
| 5     | ctrl+alt+s toggle + recording | `ctrl+alt+s` starts recording (🔴 REC footer), second press stops and transcribes; parecord flags work in the real container (16 kHz mono s16 WAV); `ctrl+shift+s` must NOT be re-adopted — on modifier-less terminals (SSH/tmux) it collapses to swallowed `0x13` and silently no-ops (verified against v2.2.6, ADR-0036 D1) | pending |
| 6     | ~5-min cap                      | Leave a recording running; it auto-stops and transcribes at ~5 minutes                                                                                                                                                                  | pending |
| 7     | Review dialog + submit          | Dialog opens (large, centered, cursor at end); edit the text; `ctrl+enter` submits it to the session (the `session.prompt` probe, D7); `esc` discards; empty text closes silently                                                       | pending |
| 8     | Home-route bootstrap            | From the home route, dictation creates a session and lands the dialog in it (like typing a prompt on the start screen)                                                                                                                  | pending |
| 9     | Send-failure retention          | Force a send failure (e.g. stop the server mid-submit): error toast, dialog stays open with the edited text, second submit retries; no auto-retry                                                                                       | pending |
| 10    | Clipboard fallback              | Simulate dialog-path failure (API drift): transcript copied via OSC52 + paste toast; probe whether the OSC52 write is honored by the real terminal; fallback-only paste-trigger probe                                                   | pending |
| 11    | Capture health check            | Start recording with no microphone / dead audio session → "no audio input" toast (not an empty transcript)                                                                                                                              | pending |
| 12    | Member unreachable              | Stop the `oc-stt` member, then dictate → "STT member unreachable" toast                                                                                                                                                                 | pending |
| 13    | Native Linux capture            | Desktop Linux with PulseAudio: socket found under `$XDG_RUNTIME_DIR/pulse`, `parecord` captures, transcription works                                                                                                                    | pending |
| 14    | WSLg capture                    | WSL2: `/mnt/wslg/PulseServer` auto-detected, no manual setup; include the WSLg privacy-toggle failure mode (mic blocked → "no audio input")                                                                                             | pending |
| 15    | Headless degradation            | Host without any audio socket: no mount, member still runs, sidecar works, TUI path toasts                                                                                                                                              | pending |
| 16    | Offline exclusion               | `--offline --use_stt`: no member, no publish, start succeeds (silent skip + note)                                                                                                                                                       | pending |
| 17    | Safari sidecar                  | Sidecar in Safari: mp4/AAC fallback path records and transcribes                                                                                                                                                                        | pending |
| 18    | Chrome/Firefox sidecar          | webm/opus recording, transcript + copy button, paste into the web composer                                                                                                                                                              | pending |
| 19    | SearXNG coexistence             | Workspace with searxng + dictation: both members run, no port conflict (8080 vs 8090)                                                                                                                                                   | pending |
| 20    | Image rows                      | Build Images lists `oc-stt` (existence marker); Delete Images lists it with in-use marking and refuses while a workspace uses it                                                                                                        | pending |
| 21    | Language pinning                | Set `stt.json` `{"language": "de"}`, restart → member args carry `--language de`, transcription honors it; the hand-edited file survives re-seeding                                                                                     | pending |
| 22    | Toggle surfaces                 | WebUI wizard row (default-checked, advanced-only; Standard hides + records ON); ws-settings row POSTs both ways (next-start apply, restart always available); TUI settings row toggles                                                   | pending |
| 23    | Recordings persist nowhere      | During/after dictation: no WAV files left in the workspace container (`/tmp` clean), no server-side storage                                                                                                                             | pending |
| 24    | Card mic button                 | Workspace → Open: a running dictation-enabled workspace shows the mic, then the star, then the settings gear (the star marks the stored favorite flag — #174); the click opens the sidecar in a new tab (live port); stopped or dictation-off cards show none                                          | pending |
| 25    | Segmented dictation (TUI)       | Dictate, stop (dialog opens), think, `ctrl+alt+s` again: the next segment appends to the dialog text (manual edits survive, cursor at end, footer "ctrl+alt+s continues"); a third stop appends again; `ctrl+enter` submits the joined text; `esc` mid-recording discards everything; submit while recording is refused with a toast (ADR-0036 D10 — keymap-under-dialog verified live on v2.4.3) | pending |
| 26    | Segmented cap                   | The ~5-min cap applies per segment: a multi-segment dictation auto-stops each segment after ~5 min of its own recording, appends, and the dialog stays open | pending |
| 27    | Failed segment retention        | Stop the `oc-stt` member between segments: the failed segment's transcription errors with a toast, the dialog keeps the earlier segments' text, and the next segment appends normally once the member is back                                                                                          | pending |
| 28    | Sidecar append                  | Sidecar page: record → stop → transcript appears; record again → the new segment appends with a single space; empty segment appends nothing ("No speech recognized — nothing appended."); Copy yields the joined text                                                                                 | pending |
| 29    | Segmented dictation (Pi TUI)    | pi-agent workspace, dictation on, Pi start button: `ctrl+alt+s` in the Pi TUI records (footer REC status), stop → review overlay opens with the transcript; a second segment appends (manual edits survive); Enter submits via sendUserMessage (nothing auto-sent); Esc discards everything; submit refused with a toast while a segment records and while a turn runs; `/dictate` fires the same toggle; overlay-path failure falls back to the OSC52 clipboard | pending |

## Machine-verified (already in the repo suites)

| Item                                                                                                                                                                                     | Suite                                            | State              |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ | ------------------ |
| `oc-stt` infra build vector (podman build, the start.sh parity — direct + smoke)                                                                                                           | `go test ./...` (webserver + smoke)              | pass               |
| start.sh member run vector, pod-create publish, STT_URL, offline skip, socket cascade (all branches), seeding idempotence (stt.json, plugins, cli.json, the Pi extension for pi-agent sets), language pin (mount + STT_LANG) | `bash tests/test-start.sh`                       | pass               |
| Config semantics (Create OFF — ADR-0036 amendment, absent OFF), `--use_stt` argv carriers, restart-fingerprint flip, wizard row + preset + settings POST + matrix visibility (Standard shows the switch), summary mode lines, image rows                             | `go test ./...` (smoke + unit)                   | pass               |
| Card mic button render (running && use_stt, mic · star · gear order) + stt-link live-port resolution and not-running refusal                                                                | `go test ./...` (webserver)                      | pass               |
| Dictation controller state machine, cap (per segment), health check, error mapping, delivery flow (dialog open/submit/discard/retain/fallback, home-route session-create), segmented dictation (append to the live dialog with edits preserved, dialog-open press starts the next segment, esc discards everything, submit refused while recording, stale-onClosed guard, failed/empty segment retention), `postWavToStt` multipart upload | `node --test tests/dictation/dictation.test.mjs` | pass (39)          |
| Sidecar pure seam: WAV encoder (header from the actual sample rate, mono downmix), codec pick (webm/opus, mp4/AAC, none), transcript join (segmented append)                                                                                           | `node --test tests/dictation/sidecar.test.mjs`   | pass (11)          |

## Dist completeness

Everything the feature needs ships in `dist/` (the release carries `dist/`
wholesale — `scripts/create-release.sh` publishes the tree as-is):

- `dist/stt/Dockerfile`, `dist/stt/entrypoint.sh`, `dist/stt/public/{index.html,app.js}` — the oc-stt image + sidecar page
- `dist/templates/opencode/plugins/dictation/{index.ts,tui.tsx,dictation.mjs}` — the TUI plugin (seeded by start.sh)
- `dist/templates/pi/extensions/dictation/index.ts` — the Pi TUI extension (seeded by start.sh for pi-agent workspaces; the controller `dictation.mjs` is copied in from the OpenCode plugin dir)
- `dist/scripts/start.sh` — `--use_stt` engine, socket cascade, seeding, language pin, the per-start `oc-stt` image rebuild (`podman build` from `dist/stt/Dockerfile`)

Layout documented in `dist/README.md`. Verified 2026-11-16 (all files present
on the integration branch).
