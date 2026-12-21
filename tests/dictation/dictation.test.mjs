// JS unit seam for the dictation controller (ticket #169, spec #164).
//
// The controller is the pure, dependency-free core of the dictation plugin
// (dist/templates/opencode/plugins/dictation/dictation.mjs). All host
// interaction goes through injected ports; these tests drive exactly the
// behavior the ticket's JS-seam criterion lists: the toggle state machine,
// the ~5-min cap, the first-attempt health check + error mapping, and the
// delivery flow (review dialog → prompt send, esc/empty/failure/terminal
// fallback, home-route session bootstrap, audio cleanup), plus the
// segmented-dictation model (ADR-0036 amendment): every stop appends to
// the live dialog, dialog-open presses start the next segment, esc
// discards everything, submit is refused while recording.
//
// Run: node --test tests/dictation/

import test from "node:test"
import assert from "node:assert/strict"
import { createServer } from "node:http"
import { mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"

import {
  createDictationController,
  postWavToStt,
  RECORDING_CAP_MS,
  MIN_CAPTURE_BYTES,
} from "../../dist/templates/opencode/plugins/dictation/dictation.mjs"

const flush = () => new Promise((resolve) => setImmediate(resolve))

// --- fakes -----------------------------------------------------------------

function deferred() {
  let resolve, reject
  const promise = new Promise((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

function fakeTimers() {
  const pending = new Map()
  let nextId = 1
  return {
    set(fn, ms) {
      const id = nextId++
      pending.set(id, { fn, ms })
      return id
    },
    clear(id) {
      pending.delete(id)
    },
    /** Fire every pending callback scheduled within `ms` (synchronously). */
    advance(ms) {
      for (const { fn, ms: at } of [...pending.values()]) {
        if (at <= ms) {
          pending.clear()
          fn()
        }
      }
    },
  }
}

/** A record port that hands out scripted handles. */
function fakeRecordPort(handles = []) {
  const starts = []
  return {
    starts,
    start() {
      const next = handles.shift()
      starts.push(Date.now())
      if (!next) throw new Error("no scripted record handle")
      if (next.throwSync) throw next.error ?? new Error("spawn failed")
      return next.handle
    },
  }
}

/** Record handle whose lifecycle the test controls. `done` stays pending
 * until the child exits: kill() settles it (SIGKILL always closes), the
 * spontaneous-close test settles it explicitly. */
function fakeHandle({
  path = "/tmp/fake-dictation.wav",
  bytes = 32044 + 10,
  doneValue = { code: 0, stderr: "" },
} = {}) {
  const done = deferred()
  let settled = false
  const handle = {
    path,
    done: done.promise,
    settle(value) {
      if (settled) return
      settled = true
      done.resolve({ ...doneValue, ...value })
    },
    killCalls: 0,
    kill() {
      this.killCalls++
      this.settle()
      return Promise.resolve()
    },
    audioBytes() {
      return bytes
    },
    discards: 0,
    discard() {
      this.discards++
    },
  }
  return handle
}

/** All ports, with call records for every assertion. */
function makePorts(overrides = {}) {
  const calls = {
    toasts: [],
    recordStarts: [],
    kills: [],
    discards: [],
    transcribes: [],
    promptSends: [],
    sessionCreates: [],
    navigates: [],
    clipboards: [],
    dialogOpens: [],
    dialogCloses: [],
    dialogToggles: [],
    phases: [],
  }
  // A host-faithful fake dialog: open() installs the spec's text as the
  // (editable) live content and returns a getText handle; close() fires the
  // current spec's onClosed exactly like the host's close event.
  const dialogState = { content: "" }
  let currentSpec = null
  const fakeDialog = {
    open(spec) {
      calls.dialogOpens.push(spec)
      currentSpec = spec
      dialogState.content = spec.text
      return { getText: () => dialogState.content }
    },
    close() {
      calls.dialogCloses.push(true)
      const spec = currentSpec
      currentSpec = null
      spec?.onClosed?.()
    },
  }
  const port = {
    record: { start: () => fakeHandle() },
    transcribe: async () => ({ text: "hello from the microphone" }),
    dialog: fakeDialog,
    promptSend: async ({ sessionID, text }) => ({ sessionID, text }),
    sessionCreate: async () => ({ id: "created-session" }),
    navigate: (dest) => calls.navigates.push(dest),
    getRoute: () => ({ type: "session", sessionID: "existing-session" }),
    clipboard: () => true,
    toast: (t) => calls.toasts.push(t),
    sttUrl: () => "http://127.0.0.1:8090",
    timers: fakeTimers(),
    onPhase: (p) => calls.phases.push(p),
    onDialog: (open) => calls.dialogToggles.push(open),
    ...overrides,
  }
  // Count every record start (even a throwing one) on the shared record.
  const baseStart = port.record.start
  port.record = {
    ...port.record,
    start: (...args) => {
      calls.recordStarts.push(1)
      return baseStart(...args)
    },
  }
  const wrapAsync = (obj, key, record) => {
    const base = obj[key].bind(obj)
    obj[key] = (...args) => {
      calls[record].push(args.length === 1 ? args[0] : args)
      return base(...args)
    }
  }
  wrapAsync(port, "transcribe", "transcribes")
  wrapAsync(port, "promptSend", "promptSends")
  wrapAsync(port, "sessionCreate", "sessionCreates")
  wrapAsync(port, "clipboard", "clipboards")
  return { calls, port, dialogState }
}

const lastToast = (calls) => calls.toasts[calls.toasts.length - 1]

// --- toggle state machine ----------------------------------------------------

test("toggle from idle starts recording", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({ record: fakeRecordPort([{ handle }]) })
  const controller = createDictationController(port)

  await controller.toggle()

  assert.equal(calls.recordStarts.length, 1)
  assert.equal(controller.phase(), "recording")
  assert.deepEqual(calls.phases, ["recording"])
})

test("second press stops and transcribes, dialog opens on a session route", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle() // start
  await controller.toggle() // stop → transcribe → deliver

  assert.equal(handle.killCalls, 1)
  assert.equal(calls.transcribes.length, 1)
  assert.deepEqual(calls.transcribes[0], {
    url: "http://127.0.0.1:8090/inference",
    file: "/tmp/fake-dictation.wav",
  })
  assert.equal(calls.dialogOpens.length, 1)
  assert.equal(calls.dialogOpens[0].sessionID, "s1")
  assert.equal(calls.dialogOpens[0].text, "hello from the microphone")
  assert.equal(calls.promptSends.length, 0) // never without explicit submit
  assert.equal(controller.phase(), "idle")
})

test("sttUrl trailing slash is normalized when building the /inference URL", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    sttUrl: () => "http://127.0.0.1:8090/",
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  assert.equal(calls.transcribes[0].url, "http://127.0.0.1:8090/inference")
})

test("press during transcribing shows an info toast and changes nothing", async () => {
  const handle = fakeHandle()
  const transcribing = deferred()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    transcribe: () => transcribing.promise,
  })
  const controller = createDictationController(port)

  await controller.toggle() // start
  const stopping = controller.toggle() // stop → transcribing (transcribe hangs)
  await flush()
  assert.equal(controller.phase(), "transcribing")

  const toastsBefore = calls.toasts.length
  await controller.toggle() // press during transcribing

  const toast = lastToast(calls)
  assert.equal(toast.variant, "info")
  assert.equal(calls.recordStarts.length, 1) // no new recording
  assert.equal(calls.toasts.length, toastsBefore + 1)
  assert.equal(controller.phase(), "transcribing")

  transcribing.resolve({ text: "late" })
  await flush()
  await stopping
})

// --- ~5-min cap ---------------------------------------------------------------

test("RECORDING_CAP_MS is the 5-minute constant", () => {
  assert.equal(RECORDING_CAP_MS, 300_000)
})

test("cap auto-stop triggers stop + transcribe", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  port.timers.advance(RECORDING_CAP_MS) // the auto-stop fires
  await flush()

  assert.equal(handle.killCalls, 1, "cap must stop the recording")
  assert.equal(calls.transcribes.length, 1)
  assert.equal(calls.dialogOpens.length, 1)
  assert.equal(controller.phase(), "idle")
})

test("cap timer is cleared on a manual stop", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle() // manual stop
  port.timers.advance(RECORDING_CAP_MS) // stale cap must do nothing
  await flush()

  assert.equal(calls.transcribes.length, 1, "no second transcription run")
})

// --- health check / error mapping -----------------------------------------------

test("record spawn error → 'no audio input' warning toast, no transcription", async () => {
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ throwSync: true, error: new Error("spawn parecord ENOENT") }]),
  })
  const controller = createDictationController(port)

  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "warning")
  assert.match(toast.message, /no audio input/i)
  assert.equal(calls.transcribes.length, 0)
  assert.equal(controller.phase(), "idle")
})

test("too-short capture → 'no audio input' warning, artifact discarded, no transcription", async () => {
  const handle = fakeHandle({ bytes: MIN_CAPTURE_BYTES - 1 })
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "warning")
  assert.match(toast.message, /no audio input/i)
  assert.equal(calls.transcribes.length, 0)
  assert.ok(handle.discards >= 1, "temp artifact must be deleted")
  assert.equal(controller.phase(), "idle")
})

test("spontaneous close with pulse-ish stderr while recording → 'no audio input' toast", async () => {
  const handleDone = deferred()
  const handle = fakeHandle({
    done: handleDone,
    doneValue: { code: 1, stderr: "Connection to PulseAudio failed" },
  })
  const { calls, port } = makePorts({ record: fakeRecordPort([{ handle }]) })
  const controller = createDictationController(port)

  await controller.toggle()
  assert.equal(controller.phase(), "recording")
  handle.settle() // the child died on its own
  await flush()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "warning")
  assert.match(toast.message, /no audio input/i)
  assert.match(toast.message, /PulseAudio/)
  assert.equal(calls.transcribes.length, 0)
  assert.ok(handle.discards >= 1)
  assert.equal(controller.phase(), "idle")
})

test("member unreachable → dedicated error toast, artifact discarded, no dialog", async () => {
  const handle = fakeHandle()
  const fail = new Error("fetch failed")
  fail.kind = "unreachable"
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    transcribe: async () => {
      throw fail
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "error")
  assert.match(toast.message, /STT member unreachable/i)
  assert.equal(calls.dialogOpens.length, 0)
  assert.ok(handle.discards >= 1)
  assert.equal(controller.phase(), "idle")
})

test("other transcription failure → distinct error toast (not the unreachable one)", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    transcribe: async () => {
      throw new Error("HTTP 500")
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "error")
  assert.match(toast.message, /HTTP 500/)
  assert.doesNotMatch(toast.message, /unreachable/i)
  assert.equal(calls.dialogOpens.length, 0)
})

test("empty transcript (no speech) → warning toast, no dialog", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    transcribe: async () => ({ text: "  " }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "warning")
  assert.equal(calls.dialogOpens.length, 0)
  assert.ok(handle.discards >= 1)
})

// --- delivery flow: review dialog ------------------------------------------------

test("submit sends the EDITED text and closes the dialog", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const spec = calls.dialogOpens[0]
  await spec.onSubmit("edited transcript with fixes\n")
  await flush()

  assert.deepEqual(calls.promptSends, [{ sessionID: "s1", text: "edited transcript with fixes" }])
  assert.equal(calls.dialogCloses.length, 1)
  assert.equal(calls.clipboards.length, 0, "clipboard must never be touched when the dialog route succeeds")
})

test("esc sends nothing", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const spec = calls.dialogOpens[0]
  spec.onClosed() // esc (or host close): nothing sent
  await flush()

  assert.equal(calls.promptSends.length, 0)
  assert.equal(calls.dialogCloses.length, 0, "controller does not fight the host's close")
})

test("empty submit (after trim) closes the dialog silently", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const spec = calls.dialogOpens[0]
  await spec.onSubmit("   \n")
  await flush()

  assert.equal(calls.promptSends.length, 0)
  assert.equal(calls.dialogCloses.length, 1)
  const toast = lastToast(calls)
  assert.notEqual(toast?.variant, "error")
})

test("send failure: error toast, dialog retained, no auto-retry; next submit retries", async () => {
  const handle = fakeHandle()
  const sendAttempt1 = deferred()
  const attempts = [sendAttempt1.promise, Promise.resolve({ ok: true })]
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
    promptSend: () => attempts.shift(),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const spec = calls.dialogOpens[0]

  const firstSubmit = spec.onSubmit("my transcript")
  await flush()
  sendAttempt1.reject(new Error("pod hiccup"))
  await flush()
  await firstSubmit

  const toast = lastToast(calls)
  assert.equal(toast.variant, "error")
  assert.match(toast.message, /send failed/i)
  assert.equal(calls.dialogCloses.length, 0, "dialog stays open after a failure")
  assert.equal(calls.promptSends.length, 1)

  await spec.onSubmit("my transcript") // explicit retry
  await flush()
  assert.equal(calls.promptSends.length, 2)
  assert.equal(calls.dialogCloses.length, 1)
})

test("double submit while in flight sends only once", async () => {
  const handle = fakeHandle()
  const inFlight = deferred()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
    promptSend: () => inFlight.promise,
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const spec = calls.dialogOpens[0]

  spec.onSubmit("once")
  spec.onSubmit("once") // second press while the first send is in flight
  await flush()

  assert.equal(calls.promptSends.length, 1)
  inFlight.resolve()
  await flush()
  assert.equal(calls.dialogCloses.length, 1)
})

// --- delivery flow: session targeting ---------------------------------------------

test("home route: session created and navigated BEFORE the dialog opens", async () => {
  const handle = fakeHandle()
  const order = []
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "home" }),
    sessionCreate: async () => {
      order.push("create")
      return { id: "fresh-session" }
    },
    dialog: {
      open(spec) {
        order.push("dialog")
        calls.dialogOpens.push(spec)
      },
      close() {
        calls.dialogCloses.push(true)
      },
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  assert.deepEqual(order, ["create", "dialog"])
  assert.deepEqual(calls.navigates, [{ type: "session", sessionID: "fresh-session" }])
  assert.equal(calls.dialogOpens[0].sessionID, "fresh-session")

  await calls.dialogOpens[0].onSubmit("from home")
  await flush()
  assert.deepEqual(calls.promptSends, [{ sessionID: "fresh-session", text: "from home" }])
})

test("home route session-create failure → error toast, no dialog, no send", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "home" }),
    sessionCreate: async () => {
      throw new Error("server gone")
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "error")
  assert.equal(calls.dialogOpens.length, 0)
  assert.equal(calls.navigates.length, 0)
  assert.equal(calls.promptSends.length, 0)
})

test("other route → warning toast, no dialog, no send, no session create", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "plugin", id: "x", name: "x" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "warning")
  assert.equal(calls.dialogOpens.length, 0)
  assert.equal(calls.sessionCreates.length, 0)
  assert.equal(calls.promptSends.length, 0)
})

// --- delivery flow: terminal fallback ----------------------------------------------

test("terminal dialog failure (dialog.open throws) → clipboard + paste toast, no send", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
    dialog: {
      open() {
        throw new Error("dialog API drifted")
      },
      close() {
        calls.dialogCloses.push(true)
      },
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  assert.deepEqual(calls.clipboards, ["hello from the microphone"])
  const toast = lastToast(calls)
  assert.match(toast.message, /clipboard/i)
  assert.match(toast.message, /paste/i)
  assert.equal(calls.promptSends.length, 0)
})

test("clipboard refusing the copy (OSC52 false) → error toast, no dialog send", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
    dialog: {
      open() {
        throw new Error("dialog API drifted")
      },
      close() {},
    },
    clipboard: () => false,
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  const toast = lastToast(calls)
  assert.equal(toast.variant, "error")
  assert.match(toast.message, /clipboard/i)
})

// --- audio persisted nowhere --------------------------------------------------------

test("artifact is discarded after a successful transcription too", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()

  assert.ok(handle.discards >= 1, "delete after transcription, success or failure")
})

// --- stale async / dispose ------------------------------------------------------------

test("dispose during transcription aborts delivery", async () => {
  const handle = fakeHandle()
  const transcribing = deferred()
  const { calls, port } = makePorts({
    record: fakeRecordPort([{ handle }]),
    transcribe: () => transcribing.promise,
  })
  const controller = createDictationController(port)

  await controller.toggle() // start
  const stopping = controller.toggle() // stop → transcribing (hung)
  await flush()
  controller.dispose()

  transcribing.resolve({ text: "too late" })
  await flush()
  await stopping

  assert.equal(calls.dialogOpens.length, 0)
  assert.equal(calls.promptSends.length, 0)
  assert.ok(handle.discards >= 1)
})

test("dispose kills an active recording and discards its artifact", async () => {
  const handle = fakeHandle()
  const { calls, port } = makePorts({ record: fakeRecordPort([{ handle }]) })
  const controller = createDictationController(port)

  await controller.toggle()
  controller.dispose()

  assert.equal(handle.killCalls, 1)
  assert.ok(handle.discards >= 1)
  assert.equal(controller.phase(), "idle")

  await controller.toggle() // after dispose: no-op
  assert.equal(calls.recordStarts.length, 1)
})

// --- segmented dictation (ADR-0036 amendment) ---------------------------------------

/** Two record handles + a scripted transcript per segment. */
function segmentPorts(segments, overrides = {}) {
  const handles = [fakeHandle(), fakeHandle()]
  const pool = [...segments]
  const { calls, port, dialogState } = makePorts({
    record: fakeRecordPort([{ handle: handles[0] }, { handle: handles[1] }]),
    transcribe: async () => ({ text: pool.shift() ?? "" }),
    getRoute: () => ({ type: "session", sessionID: "s1" }),
    ...overrides,
  })
  return { calls, port, dialogState, handles }
}

test("a press while the dialog is open starts the next segment", async () => {
  const { calls, port, handles } = segmentPorts(["first bit"])
  const controller = createDictationController(port)

  await controller.toggle() // segment 1
  await controller.toggle() // stop → dialog opens
  await controller.toggle() // dialog open + idle → next segment

  assert.equal(calls.recordStarts.length, 2)
  assert.equal(controller.phase(), "recording")
  assert.deepEqual(calls.dialogToggles, [true], "dialog never closed between segments")
  assert.equal(handles[1].killCalls, 0)
})

test("a later stop appends to the live dialog text — manual edits survive", async () => {
  const { calls, port, dialogState } = segmentPorts(["first bit", "second bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  dialogState.content = "first bit EDITED" // the user fixed the transcript
  await controller.toggle()
  await controller.toggle()

  assert.equal(calls.dialogOpens.length, 2)
  assert.equal(calls.dialogOpens[1].text, "first bit EDITED second bit")
  assert.equal(calls.dialogOpens[1].sessionID, "s1", "the dialog's session wins")
  assert.equal(calls.promptSends.length, 0)
  assert.equal(controller.phase(), "idle")
  assert.deepEqual(calls.dialogToggles, [true], "no open/close churn on append")
})

test("submit while a segment is recording is refused with an info toast", async () => {
  const { calls, port, handles } = segmentPorts(["first bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await controller.toggle() // segment 2 recording
  await calls.dialogOpens[0].onSubmit("early submit")
  await flush()

  assert.equal(calls.promptSends.length, 0)
  assert.equal(handles[1].killCalls, 0, "the recording continues")
  assert.equal(controller.phase(), "recording")
  assert.match(lastToast(calls).message, /stop the segment/i)
})

test("esc while a segment is recording discards everything", async () => {
  const { calls, port, handles } = segmentPorts(["first bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await controller.toggle() // segment 2 recording
  calls.dialogOpens[0].onClosed() // esc
  await flush()

  assert.equal(handles[1].killCalls, 1)
  assert.ok(handles[1].discards >= 1)
  assert.equal(calls.transcribes.length, 1, "only segment 1 was transcribed")
  assert.equal(calls.promptSends.length, 0)
  assert.equal(controller.phase(), "idle")
  assert.deepEqual(calls.dialogToggles, [true, false])
})

test("an empty segment while the dialog is open changes nothing", async () => {
  const { calls, port, dialogState } = segmentPorts(["first bit", "   "])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await controller.toggle()
  await controller.toggle() // empty segment 2

  assert.equal(calls.dialogOpens.length, 1, "no re-open with joined text")
  assert.equal(dialogState.content, "first bit", "the dialog text survives")
  assert.deepEqual(calls.dialogToggles, [true])
  assert.match(lastToast(calls).message, /no speech recognized/i)
  assert.equal(controller.phase(), "idle")
})

test("a failed transcription while the dialog is open keeps the dialog", async () => {
  const fail = new Error("fetch failed")
  fail.kind = "unreachable"
  const attempts = [Promise.resolve({ text: "first bit" }), Promise.reject(fail)]
  const { calls, port } = segmentPorts([], {
    transcribe: () => attempts.shift(),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await controller.toggle()
  await controller.toggle() // segment 2 unreachable

  assert.equal(calls.dialogOpens.length, 1)
  assert.deepEqual(calls.dialogToggles, [true])
  assert.match(lastToast(calls).message, /STT member unreachable/i)
  assert.equal(controller.phase(), "idle")
})

test("a stale onClosed from a dialog replaced by an append is ignored", async () => {
  const { calls, port, dialogState } = segmentPorts(["first bit", "second bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  const first = calls.dialogOpens[0]
  await controller.toggle()
  await controller.toggle() // append → re-open (seq 2)
  first.onClosed() // the host's late close event for the replaced dialog

  assert.deepEqual(calls.dialogToggles, [true], "the live dialog stays open")
  assert.equal(calls.promptSends.length, 0)
  await calls.dialogOpens[1].onSubmit(dialogState.content) // the live dialog still works
  await flush()
  assert.deepEqual(calls.promptSends, [{ sessionID: "s1", text: "first bit second bit" }])
})

test("after a successful submit the next dictation starts fresh", async () => {
  const { calls, port } = segmentPorts(["first bit", "second bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await calls.dialogOpens[0].onSubmit("first bit")
  await flush()
  await controller.toggle()
  await controller.toggle()

  assert.equal(calls.dialogOpens.length, 2)
  assert.equal(calls.dialogOpens[1].text, "second bit", "no old text leaks in")
  assert.deepEqual(calls.promptSends, [{ sessionID: "s1", text: "first bit" }])
  // the double-submit guard must not survive the closed dialog
  await calls.dialogOpens[1].onSubmit("second bit")
  await flush()
  assert.deepEqual(calls.promptSends, [
    { sessionID: "s1", text: "first bit" },
    { sessionID: "s1", text: "second bit" },
  ])
})

test("submit during transcribing is refused; the resolving stop still appends", async () => {
  const seg2 = deferred()
  const attempts = [Promise.resolve({ text: "first bit" }), seg2.promise]
  const { calls, port } = segmentPorts([], { transcribe: () => attempts.shift() })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle() // dialog opens with segment 1
  await controller.toggle() // segment 2
  const stopping = controller.toggle() // stop → transcribing (hung)
  await flush()

  await calls.dialogOpens[0].onSubmit("early submit")
  await flush()

  assert.equal(calls.promptSends.length, 0)
  assert.equal(calls.dialogCloses.length, 0, "the dialog stays open")
  assert.match(lastToast(calls).message, /still transcribing/i)

  seg2.resolve({ text: "second bit" }) // the stop resolves → must APPEND
  await flush()
  await stopping

  assert.equal(calls.dialogOpens.length, 2)
  assert.equal(calls.dialogOpens[1].text, "first bit second bit", "no re-delivery as a fresh dialog")
  assert.deepEqual(calls.dialogToggles, [true])
})

test("append after a home-route bootstrap keeps the created session, route changes don't matter", async () => {
  let route = { type: "home" }
  const { calls, port } = segmentPorts(["first bit", "second bit"], {
    getRoute: () => route,
    sessionCreate: async () => ({ id: "fresh-session" }),
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle() // home → session created → dialog there
  route = { type: "plugin", id: "x", name: "x" } // the user navigated away
  await controller.toggle()
  await controller.toggle() // append

  assert.equal(calls.sessionCreates.length, 1)
  assert.equal(calls.dialogOpens[1].sessionID, "fresh-session")
  assert.equal(calls.dialogOpens[1].text, "first bit second bit")
})

test("dialog.open throwing on an append falls back to the clipboard with the joined text", async () => {
  let opens = 0
  const { calls, port } = segmentPorts(["first bit", "second bit"], {
    dialog: {
      open(spec) {
        if (++opens > 1) throw new Error("dialog API drifted")
        calls.dialogOpens.push(spec)
        return { getText: () => spec.text }
      },
      close() {
        calls.dialogCloses.push(true)
      },
    },
  })
  const controller = createDictationController(port)

  await controller.toggle()
  await controller.toggle()
  await controller.toggle()
  await controller.toggle() // append → open throws

  assert.deepEqual(calls.clipboards, ["first bit second bit"])
  assert.deepEqual(calls.dialogToggles, [true, false])
  assert.match(lastToast(calls).message, /clipboard/i)
})

test("the recording cap applies per segment", async () => {
  const { calls, port, handles } = segmentPorts(["first bit", "second bit"])
  const controller = createDictationController(port)

  await controller.toggle()
  port.timers.advance(RECORDING_CAP_MS) // auto-stops segment 1
  await flush()
  await controller.toggle() // segment 2 — fresh cap timer
  port.timers.advance(RECORDING_CAP_MS) // auto-stops segment 2
  await flush()

  assert.equal(handles[0].killCalls, 1)
  assert.equal(handles[1].killCalls, 1)
  assert.equal(calls.transcribes.length, 2)
  assert.equal(calls.dialogOpens[1].text, "first bit second bit")
  assert.equal(controller.phase(), "idle")
})

test("postWavToStt uploads the recorded WAV as multipart and returns the transcript", async () => {
  const dir = mkdtempSync(join(tmpdir(), "dictation-stt-"))
  const file = join(dir, "segment.wav")
  const wavBytes = Buffer.from("RIFF....WAVEfmt ")
  writeFileSync(file, wavBytes)

  let received
  const server = createServer((req, res) => {
    const chunks = []
    req.on("data", (chunk) => chunks.push(chunk))
    req.on("end", () => {
      received = {
        method: req.method,
        url: req.url,
        contentType: req.headers["content-type"] ?? "",
        body: Buffer.concat(chunks).toString("latin1"),
      }
      res.writeHead(200, { "content-type": "application/json" })
      res.end(JSON.stringify({ text: "hello from whisper" }))
    })
  })
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve))
  const { port } = server.address()
  try {
    const result = await postWavToStt({
      url: `http://127.0.0.1:${port}/inference`,
      file,
    })
    assert.deepEqual(result, { text: "hello from whisper" })
    assert.equal(received.method, "POST")
    assert.equal(received.url, "/inference")
    assert.match(received.contentType, /^multipart\/form-data; boundary=/)
    assert.match(received.body, /name="file"; filename="dictation\.wav"/)
    assert.match(received.body, /name="response_format"\r\n\r\njson/)
    assert.ok(received.body.includes(wavBytes.toString("latin1")))
  } finally {
    await new Promise((resolve) => server.close(resolve))
    rmSync(dir, { recursive: true, force: true })
  }
})
