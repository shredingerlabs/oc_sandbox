//
// Dictation controller — the pure, dependency-free core of the dictation
// TUI plugin (ticket #169, spec #164). Plain ESM, no solid-js, no plugin
// SDK: all host interaction goes through injected ports, which makes this
// module the feature's JS unit seam (node --test tests/dictation/).
//
// It also hosts the client-agnostic recording + transcription ports
// (createParecordPort / postWavToStt, node builtins only): every client
// shell (the OpenCode TUI plugin, the Pi extension) imports them instead
// of carrying its own copy, so the parecord recording shape and the
// /inference request stay single-sourced.
//
// Segmented state machine (ADR-0036 amendment): idle → recording →
// transcribing → delivery. Every stop transcribes the segment and APPENDS
// its text to the open review dialog — the dialog content is the source of
// truth, so manual edits survive every append; a press while the dialog is
// open and idle starts the next segment. The first stop opens the dialog
// (session route → dialog there; home route → create + navigate first; any
// other route → warning toast + discard). A press during transcribing is a
// no-op with an info toast; submit (ctrl+enter) while a segment is still
// recording is refused; esc discards everything, killing a live recording.
// Terminal dialog-path failure → OSC52 clipboard fallback + paste toast.
// Audio is persisted nowhere beyond the transcription request: the record
// port's temp artifact is discarded after transcription, success or
// failure.
//
// Port interface (all injected by tui.tsx):
//   record.start()            → handle; throws on spawn failure.
//     handle.path             → temp WAV file the child writes.
//     handle.done             → Promise<{code, stderr}>; resolves on close
//                               (spontaneous or killed), rejects on spawn
//                               error (ENOENT, dead PulseAudio).
//     handle.kill()           → stop the child (best effort).
//     handle.audioBytes()     → size of the captured artifact.
//     handle.discard()        → delete the temp artifact (best effort).
//   transcribe({url, file})   → Promise<{text}>; may reject. Set
//                               err.kind = "unreachable" for network-level
//                               failures (host down / fetch failed).
//   dialog.open({sessionID, text, onSubmit, onClosed})
//                             → opens (or, on an append, re-shows) the
//                               review dialog; returns a live handle
//                               { getText() } reading the CURRENT —
//                               possibly hand-edited — dialog content
//                               (the append base). onSubmit(edited) fires
//                               on ctrl+enter with the current text,
//                               onClosed on esc or a host-side close (a
//                               stale onClosed of a dialog replaced by an
//                               append is ignored by the controller).
//   dialog.close()            → closes the dialog.
//   promptSend({sessionID, text}) → Promise; the session.prompt submit route.
//   sessionCreate()           → Promise<{id}> (home-route bootstrap).
//   navigate(dest)            → ui.router.navigate.
//   getRoute()                → ui.router.current().
//   clipboard(text)           → OSC52 copy; return false when refused.
//   toast({title, message, variant, duration?}) → fire and forget.
//   sttUrl()                  → bare STT member base URL (STT_URL env).
//   timers {set, clear}       → optional injectable clock for the cap.
//   onPhase(phase)            → optional phase callback (footer status).
//   onDialog(open)            → optional callback when the review dialog
//                               opens/closes (the footer's "continues" state).

import { spawn } from "node:child_process"
import { statSync, unlink } from "node:fs"

export const RECORDING_CAP_MS = 300_000 // ~5 min auto-stop (ADR 0036, D4: constant)
// WAV header (44 B) + 1 s of 16 kHz mono s16le. Below that the capture is
// "empty" — the first-attempt capture health check (spec stories 7/25).
export const MIN_CAPTURE_BYTES = 44 + 32_000

// --- client-agnostic recording + transcription ports ---------------------------

// parecord → 16 kHz mono s16le WAV (whisper-ready, no conversion); the
// file argument (last position) is parecord's supported output form.
const parecordArgs = (wavPath) => [
  "--file-format=wav",
  "--format=s16le",
  "--rate=16000",
  "--channels=1",
  wavPath,
]

const tmpWavPath = () => `/tmp/dictation-${process.pid}-${Date.now()}.wav`

/** The `record` port for createDictationController: parecord in the
 * workspace container (the PulseAudio socket is bind-mounted by start.sh,
 * PULSE_SERVER set accordingly). */
export function createParecordPort() {
  const start = () => {
    const wavPath = tmpWavPath()
    const child = spawn("parecord", parecordArgs(wavPath), {
      stdio: ["ignore", "ignore", "pipe"],
    })
    let stderr = ""
    child.stderr?.on("data", (data) => {
      if (stderr.length < 2048) stderr += data.toString()
    })
    let killEscalation
    const done = new Promise((resolve, reject) => {
      child.once("error", (error) => reject(error)) // spawn failure (ENOENT etc.)
      child.once("close", (code) => {
        if (killEscalation) clearTimeout(killEscalation)
        resolve({ code: code ?? -1, stderr })
      })
    })
    return {
      path: wavPath,
      done,
      kill: () => {
        // SIGTERM, not SIGKILL: parecord writes the WAV via libsndfile and
        // only its exit path (signal handler → sf_close) patches the RIFF
        // and data chunk size fields. SIGKILL leaves them unfinalized and
        // whisper-server's decoder rejects the file → HTTP 400 on every
        // transcription. Grace escalation to SIGKILL covers a kill arriving
        // before parecord installs its signal handler.
        try {
          child.kill("SIGTERM")
        } catch {
          // already gone
        }
        killEscalation = setTimeout(() => {
          try {
            child.kill("SIGKILL")
          } catch {
            // already gone
          }
        }, 2000)
      },
      audioBytes: () => {
        try {
          return statSync(wavPath).size
        } catch {
          return 0
        }
      },
      // Audio is persisted nowhere beyond the transcription request:
      // best-effort unlink after transcription, success or failure.
      discard: () => {
        unlink(wavPath, () => {})
      },
    }
  }
  return { start }
}

/** The `transcribe` port for createDictationController: multipart WAV POST
 * to the workspace's STT member (whisper.cpp /inference). */
export async function postWavToStt({ url, file }) {
  const { readFile } = await import("node:fs/promises")
  const form = new FormData()
  form.append("file", new Blob([await readFile(file)], { type: "audio/wav" }), "dictation.wav")
  form.append("response_format", "json")
  let response
  try {
    response = await fetch(url, { method: "POST", body: form })
  } catch (error) {
    const unreachable = new Error(error instanceof Error ? error.message : String(error))
    unreachable.kind = "unreachable" // controller maps this distinctly
    throw unreachable
  }
  if (!response.ok) throw new Error(`HTTP ${response.status}`)
  const data = await response.json()
  return { text: typeof data?.text === "string" ? data.text : "" }
}

export function createDictationController(ports) {
  const timers = ports.timers ?? globalThisTimers()
  let phase = "idle"
  let active = null // the live record handle, if any
  let capTimer
  let run = 0 // stale-async guard: dispose()/new runs invalidate old flows
  let disposed = false
  // Review dialog state: the seq guard ignores stale host events from a
  // dialog replaced by a segment append; dialogSession/dialogText mirror
  // the live dialog for ports whose open() returns no getText handle.
  let dialogOpen = false
  let openSeq = 0
  let dialogSession = null
  let dialogText = ""
  let dialogHandle = null
  let sendBusy = false

  const toast = (message, variant = "info") =>
    ports.toast({ title: "Dictation", message, variant })

  const setPhase = (next) => {
    phase = next
    ports.onPhase?.(next)
  }

  const clearCapTimer = () => {
    if (capTimer !== undefined) {
      timers.clear(capTimer)
      capTimer = undefined
    }
  }

  const isInferenceUrl = (base) => `${String(base).replace(/\/+$/, "")}/inference`

  // --- recording ---------------------------------------------------------------

  /** Spontaneous child death (device gone, spawn error, PulseAudio died):
   * the capture health check lives exactly here. */
  const onUnexpectedClose = (handle, res) => {
    if (active !== handle || phase !== "recording") return // we stopped it ourselves
    active = null
    clearCapTimer()
    setPhase("idle")
    handle.discard()
    const hint = (res.stderr || "").trim().slice(0, 120)
    toast(
      `No audio input — recording ended unexpectedly${hint ? `: ${hint}` : ""}`,
      "warning",
    )
  }

  const startRecording = () => {
    if (phase !== "idle" || disposed) return
    let handle
    try {
      handle = ports.record.start()
    } catch (error) {
      // spawn failure: parecord missing or PulseAudio dead (story 7)
      toast(`No audio input — microphone unavailable (${messageOf(error)})`, "warning")
      return
    }
    active = handle
    setPhase("recording")
    capTimer = timers.set(() => {
      if (phase === "recording" && active === handle) void stopRecording()
    }, RECORDING_CAP_MS)
    handle.done
      .then((res) => onUnexpectedClose(handle, res))
      .catch((error) => onUnexpectedClose(handle, { code: -1, stderr: messageOf(error) }))
  }

  const stopRecording = async () => {
    if (phase !== "recording") return
    const current = ++run
    setPhase("transcribing")
    clearCapTimer()
    const handle = active
    active = null
    try {
      handle?.kill()
    } catch {
      // already gone
    }
    let res = { code: 0, stderr: "" }
    try {
      res = await handle.done
    } catch (error) {
      res = { code: -1, stderr: messageOf(error) }
    }
    if (current !== run || disposed) return

    if (handle.audioBytes() < MIN_CAPTURE_BYTES) {
      // Empty/too-short WAV: immediate close or dead audio session — the
      // capture health check (spec story 25).
      setPhase("idle")
      handle.discard()
      toast("No audio input — the capture produced no usable audio", "warning")
      return
    }

    let text
    try {
      const result = await ports.transcribe({
        url: isInferenceUrl(ports.sttUrl()),
        file: handle.path,
      })
      text = typeof result?.text === "string" ? result.text : ""
    } catch (error) {
      if (current !== run || disposed) {
        handle.discard()
        return
      }
      setPhase("idle")
      handle.discard()
      if (error?.kind === "unreachable") {
        toast(`STT member unreachable — transcription skipped (${messageOf(error)})`, "error")
      } else {
        toast(`Transcription failed: ${messageOf(error)}`, "error")
      }
      return
    }
    if (current !== run || disposed) {
      handle.discard()
      return
    }
    handle.discard() // audio persisted nowhere beyond the request (story 10)

    if (!text.trim()) {
      setPhase("idle")
      toast("No speech recognized", "warning") // an open dialog stays open — only this empty segment is lost
      return
    }

    setPhase("idle")
    const segment = text.trim()
    if (dialogOpen) {
      appendSegment(segment)
      return
    }
    await deliver(segment, current)
  }

  // --- delivery ---------------------------------------------------------------

  /** The live dialog content (edits included) is the append base — the
   * semantic twin of the sidecar's joinTranscript (dist/stt/public/app.js);
   * change both together. */
  const appendSegment = (segment) => {
    let base = dialogText
    try {
      base = dialogHandle?.getText?.() ?? dialogText
    } catch {
      // destroyed renderable — fall back to the mirror
    }
    openReview(dialogSession, base ? `${base.replace(/\s+$/, "")} ${segment}` : segment)
  }

  const deliver = async (segment, current) => {
    const route = ports.getRoute()
    if (route?.type === "session") {
      openReview(route.sessionID, segment)
      return
    }
    if (route?.type === "home") {
      let created
      try {
        created = await ports.sessionCreate()
      } catch (error) {
        if (current !== run || disposed) return
        toast(`Session start failed: ${messageOf(error)}`, "error")
        return
      }
      if (current !== run || disposed) return
      ports.navigate({ type: "session", sessionID: created.id })
      openReview(created.id, segment)
      return
    }
    // No composer on this route — discard rather than lose the text silently.
    toast("No composer on this screen — transcript discarded", "warning")
  }

  const openReview = (sessionID, text) => {
    const seq = ++openSeq
    dialogSession = sessionID
    dialogText = text
    if (!dialogOpen) {
      dialogOpen = true
      ports.onDialog?.(true)
    }
    const spec = {
      sessionID,
      text,
      onSubmit: (edited) => void submit(seq, edited),
      onClosed: () => {
        if (seq !== openSeq) return // stale close of a dialog replaced by an append
        dialogClosed()
      },
    }
    let handle
    try {
      handle = ports.dialog.open(spec)
    } catch {
      // Terminal dialog-path failure (plugin-API drift after an update):
      // the failure-only clipboard fallback (spec story 33).
      closeDialogState()
      fallbackToClipboard(text)
      return
    }
    dialogHandle = handle ?? null
  }

  /** The dialog-lifecycle teardown, shared by the open-failure catch, the
   * close event, and dispose. */
  const closeDialogState = () => {
    dialogOpen = false
    dialogHandle = null
    sendBusy = false
    ports.onDialog?.(false)
  }

  const submit = async (seq, edited) => {
    if (seq !== openSeq || disposed) return
    if (phase === "recording" || phase === "transcribing") {
      // Refuse while a segment is still in flight: submitting now would
      // close the dialog and the resolving stop would re-deliver the
      // trailing segment as a fresh dialog (a second session on the home
      // route) instead of appending it.
      toast(phase === "recording" ? "Stop the segment first — ctrl+alt+s" : "Still transcribing — one moment", "info")
      return
    }
    const text = String(edited ?? "").trim()
    if (!text) {
      ports.dialog.close() // empty → close silently (the close event cleans up)
      return
    }
    if (sendBusy) return // double-submit guard while the send is in flight
    sendBusy = true
    try {
      await ports.promptSend({ sessionID: dialogSession, text })
    } catch (error) {
      sendBusy = false // explicit retry on the next submit — never auto-retry
      toast(`Send failed: ${messageOf(error)} — the dialog stays open, submit again to retry`, "error")
      return
    }
    ports.dialog.close()
  }

  /** Esc / host-side close / post-submit close: nothing is ever sent from
   * here. Esc while a segment is still recording discards everything. */
  const dialogClosed = () => {
    if (!dialogOpen) return
    closeDialogState()
    if (phase === "recording") {
      clearCapTimer()
      const handle = active
      active = null
      try {
        handle?.kill()
      } catch {
        // already gone
      }
      handle?.discard()
      setPhase("idle")
    }
  }

  const fallbackToClipboard = (text) => {
    let copied = false
    try {
      copied = ports.clipboard(text) !== false
    } catch {
      copied = false
    }
    if (copied) {
      toast("Transcript copied to the clipboard — paste it into the prompt with ctrl+v", "info")
    } else {
      toast("Clipboard copy failed — the transcript could not be delivered", "error")
    }
  }

  // --- public surface -----------------------------------------------------------

  const toggle = () => {
    if (disposed) return
    if (phase === "recording") return stopRecording()
    if (phase === "transcribing") {
      toast("Still transcribing — one moment", "info")
      return
    }
    startRecording()
  }

  const dispose = () => {
    disposed = true
    run++
    clearCapTimer()
    const handle = active
    active = null
    setPhase("idle")
    closeDialogState()
    if (handle) {
      try {
        handle.kill()
      } catch {
        // already gone
      }
      handle.discard()
    }
  }

  return {
    toggle,
    dispose,
    phase: () => phase,
  }
}

function messageOf(error) {
  return error instanceof Error ? error.message : String(error)
}

function globalThisTimers() {
  return {
    set: (fn, ms) => setTimeout(fn, ms),
    clear: (id) => clearTimeout(id),
  }
}
