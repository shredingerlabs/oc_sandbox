//
// Dictation extension for the Pi TUI (ADR-0036 Pi-client parity) — the Pi
// twin of the OpenCode TUI plugin (dist/templates/opencode/plugins/
// dictation/tui.tsx). Seeded by start.sh into .pi_data/extensions/
// dictation/ (→ ~/.pi/agent/extensions/dictation/, auto-discovered: a
// subdirectory with an index.ts entry point) and refreshed on every start;
// the controller dictation.mjs is copied in from the OpenCode template dir
// (single source for the state machine and the record/transcribe ports).
//
// Same feature contract as the OpenCode client: segmented dictation
// (ctrl+alt+s starts/stops a segment; every stop appends to the open
// review dialog, manual edits included), explicit submit only — never
// auto-sent — esc discards everything, and the OSC52 clipboard is the
// failure-only fallback. The chords follow Pi's native editor instead of
// the OpenCode dialog's: Enter submits, ctrl+enter inserts a newline (the
// Pi editor's own convention), Esc discards.
//
// Pi API used: pi.registerShortcut + pi.registerCommand ("/dictate"),
// ctx.ui.custom(overlay) hosting a CustomEditor review dialog,
// pi.sendUserMessage for the submit, ctx.ui.notify for toasts, and
// ctx.ui.setStatus for the footer REC status.

import { CustomEditor, type ExtensionAPI } from "@earendil-works/pi-coding-agent"
import { matchesKey, truncateToWidth } from "@earendil-works/pi-tui"
import { createDictationController, createParecordPort, postWavToStt } from "./dictation.mjs"

const DICTATION_KEYBIND = "ctrl+alt+s"

type ToastVariant = "info" | "success" | "warning" | "error"

// Minimal structural shapes of the extension context we touch (the host
// types are richer; the guards keep a print/JSON-mode context harmless).
type ExtCtx = {
  mode?: string
  ui?: {
    custom?: (factory: unknown, options?: unknown) => Promise<unknown>
    notify?: (message: string, level?: string) => void
    setStatus?: (key: string, text: string | undefined) => void
  }
}

type DialogSpec = {
  sessionID: string
  text: string
  onSubmit: (edited: string) => void
  onClosed: () => void
}

// ctx.ui.custom's factory receives the full Theme (with fg); CustomEditor
// expects an EditorTheme ({ borderColor, selectList }) — build it the same
// way Pi's own extensions do (see examples/extensions/question.ts).
type ExtTheme = {
  fg: (token: string, text: string) => string
}

/** The review dialog component: Pi's own CustomEditor (multiline editing,
 * app keybindings) under a title line. Escape discards via done(); Enter
 * routes through the CURRENT spec's onSubmit WITHOUT resolving done() —
 * the overlay stays mounted so a refused submit (segment in flight, agent
 * busy) can be retried on the same dialog; the controller closes it via
 * the dialog.close port when the send lands. */
class ReviewDialog {
  private editor: InstanceType<typeof CustomEditor>
  constructor(
    tui: unknown,
    theme: unknown,
    keybindings: unknown,
    initialText: string,
    private state: { spec: DialogSpec; done: () => void; closed: boolean; onToggle: () => void },
  ) {
    const t = theme as ExtTheme
    const editorTheme = {
      borderColor: (text: string) => t.fg("borderMuted", text),
      selectList: {
        selectedPrefix: (text: string) => t.fg("accent", text),
        selectedText: (text: string) => t.fg("accent", text),
        description: (text: string) => t.fg("muted", text),
        scrollInfo: (text: string) => t.fg("muted", text),
        noMatch: (text: string) => t.fg("muted", text),
      },
    }
    this.editor = new CustomEditor(tui as never, editorTheme as never, keybindings as never)
    this.editor.setText(initialText)
    this.editor.onSubmit = (text: string) => {
      if (!this.state.closed) this.state.spec.onSubmit(text)
    }
  }
  getText(): string {
    try {
      return this.editor.getText()
    } catch {
      return "" // destroyed renderable — the controller mirrors keep state
    }
  }
  setText(text: string): void {
    try {
      this.editor.setText(text)
    } catch {
      // destroyed renderable — the controller reopens instead
    }
  }
  render(width: number): string[] {
    return [
      truncateToWidth("🎤 Review transcript · Enter submits · Esc discards", width),
      ...this.editor.render(width),
    ]
  }
  handleInput(data: string): void {
    if (this.state.closed) return
    // A focused overlay receives its own input; Pi only wires extension
    // shortcuts onto the main editor, so the chord must be matched here to
    // start/stop the next segment while the review dialog is open.
    if (matchesKey(data, DICTATION_KEYBIND)) {
      this.state.onToggle()
      return
    }
    if (matchesKey(data, "escape")) {
      this.state.done()
      return
    }
    this.editor.handleInput(data)
  }
  invalidate(): void {
    this.editor.invalidate()
  }
}

export default function (pi: ExtensionAPI) {
  let ctxRef: ExtCtx | undefined
  let agentBusy = false
  let reviewOpen = false

  // The submit port refuses while a turn is running (deliverAs steering is
  // deliberately not used — nothing is queued behind an unseen dialog).
  pi.on("agent_start", () => {
    agentBusy = true
  })
  pi.on("agent_end", () => {
    agentBusy = false
  })
  pi.on("session_start", (_event, ctx) => {
    ctxRef = ctx as ExtCtx
  })

  const toggleDictation = (ctx: ExtCtx) => {
    ctxRef = ctx
    void controller.toggle()
  }

  // Shared entry for the shortcut and the /dictate command (identical bodies).
  const handleToggle = (rawCtx: unknown) => {
    const ctx = rawCtx as ExtCtx
    if (ctx.mode && ctx.mode !== "tui") {
      ctx.ui?.notify("Dictation requires interactive mode", "warning")
      return
    }
    toggleDictation(ctx)
  }

  // OSC52 clipboard write — the failure-only fallback (same semantics as
  // the OpenCode client; Pi's own copy path is not exposed to extensions).
  const writeClipboardOsc52 = (text: string): boolean => {
    try {
      process.stdout.write(`\x1b]52;c;${Buffer.from(text, "utf8").toString("base64")}\x07`)
      return true
    } catch {
      return false
    }
  }

  // --- review dialog overlay -------------------------------------------------
  // The controller's dialog port, adapted to ctx.ui.custom: open() either
  // mounts the overlay (first segment) or — on a segmented append while it
  // is already mounted — updates the live editor's text and swaps in the
  // newest spec (the controller ignores stale onSubmit/onClosed via its
  // seq guard). done() resolves the custom() promise; the resolution is
  // routed to the CURRENT spec's callbacks.

  type LiveDialog = {
    spec: DialogSpec
    dialog: ReviewDialog | null
    done: (() => void) | null
    closed: boolean
    onToggle: () => void
  }
  let live: LiveDialog | null = null

  const openReviewOverlay = (spec: DialogSpec): { getText: () => string } => {
    if (!ctxRef?.ui?.custom) throw new Error("dialog API unavailable") // controller → clipboard fallback
    if (live && !live.closed) {
      live.spec = spec
      live.dialog?.setText(spec.text)
      return { getText: () => live?.dialog?.getText() ?? "" }
    }
    const state: LiveDialog = {
      spec,
      dialog: null,
      done: null,
      closed: false,
      onToggle: () => void controller.toggle(),
    }
    live = state
    void ctxRef.ui
      .custom(
        (tui: unknown, theme: unknown, keybindings: unknown, done: () => void) => {
          const dialog = new ReviewDialog(tui, theme, keybindings, spec.text, state)
          state.dialog = dialog
          state.done = done
          return dialog
        },
        { overlay: true, overlayOptions: { width: "80%", maxHeight: "60%" } },
      )
      .then(() => {
        if (state.closed) return // the close port dismissed it — onClosed already fired
        state.closed = true
        if (live === state) live = null
        state.spec.onClosed() // user esc: nothing is ever sent from here
      })
      .catch(() => {
        if (state.closed) return
        state.closed = true
        if (live === state) live = null
        // Terminal overlay failure (API drift after an update): the same
        // failure-only fallback the controller applies to synchronous
        // dialog.open throws.
        if (writeClipboardOsc52(state.spec.text)) {
          ctxRef?.ui?.notify("Transcript copied to the clipboard — paste it into the prompt with ctrl+v", "info")
        } else {
          ctxRef?.ui?.notify("Clipboard copy failed — the transcript could not be delivered", "error")
        }
      })
    return { getText: () => state.dialog?.getText() ?? "" }
  }

  // The close port — the host-close event (OpenCode: dialog.clear fires the
  // show callback): the controller routes BOTH post-submit and empty-text
  // closes through here, so spec.onClosed must fire exactly once, clearing
  // the controller's dialog state for the next dictation.
  const closeReviewOverlay = () => {
    const closing = live
    live = null
    if (!closing || closing.closed) return
    closing.closed = true
    try {
      closing.done?.()
    } catch {
      // overlay already gone
    }
    closing.spec.onClosed()
  }

  // --- footer status -----------------------------------------------------------

  const updateStatus = () => {
    const ui = ctxRef?.ui
    if (!ui?.setStatus) return
    const p = controller.phase()
    if (p === "recording") ui.setStatus("dictation", "🔴 REC · ctrl+alt+s stops")
    else if (p === "transcribing") ui.setStatus("dictation", "🟡 Transcribing…")
    else if (reviewOpen) ui.setStatus("dictation", "🎤 ctrl+alt+s continues · Esc discards")
    else ui.setStatus("dictation", undefined)
  }

  // --- controller ---------------------------------------------------------------

  const controller = createDictationController({
    record: createParecordPort(),
    transcribe: postWavToStt,
    dialog: {
      open: openReviewOverlay,
      close: closeReviewOverlay,
    },
    promptSend: ({ text }) => {
      if (agentBusy) {
        throw new Error("Pi is still working — wait for the current turn to end, then submit again")
      }
      return pi.sendUserMessage(text)
    },
    // Pi always runs inside a session (no home route to bootstrap); the
    // sessionID is a placeholder — sendUserMessage targets the live one.
    sessionCreate: async () => {
      throw new Error("not available in Pi")
    },
    navigate: () => {},
    getRoute: () => ({ type: "session", sessionID: "pi" }),
    clipboard: writeClipboardOsc52,
    toast: ({ message, variant }: { message: string; variant: ToastVariant }) => {
      ctxRef?.ui?.notify(message, variant === "success" ? "info" : variant)
    },
    sttUrl: () => process.env.STT_URL ?? "",
    onPhase: () => updateStatus(),
    onDialog: (open) => {
      reviewOpen = open
      updateStatus()
    },
  })

  // --- keybind + command ------------------------------------------------------------

  // Same chord as the OpenCode client (ADR-0036 D1 amendment). No
  // ctrl+alt+s default exists in Pi's shipped keybinding defaults
  // (keybindings.md) — /hotkeys is the live cross-check.
  pi.registerShortcut(DICTATION_KEYBIND, {
    description: "Dictate: start/stop recording",
    handler: handleToggle,
  })
  pi.registerCommand("dictate", {
    description: "Dictate: start/stop recording",
    handler: (_args: string, ctx: unknown) => handleToggle(ctx),
  })

  // --- cleanup -------------------------------------------------------------------

  // Extensions are rebound per session: dispose the controller (kills any
  // active child + clears the cap timer) and dismiss a live review overlay.
  pi.on("session_shutdown", () => {
    controller.dispose()
    closeReviewOverlay()
  })
}
