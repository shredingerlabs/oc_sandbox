// oc_sandbox WebUI shell script (#150 skeleton): theme + display-mode
// toggles, sidebar folding, and the one multiplexed SSE stream per tab
// (spec §9 — GET /events; event classes line / workspace / update /
// shutdown). Screens re-render reactively in the per-screen tickets.

(function () {
  "use strict";

  // The page lives under /t/<token>/ — the token stays in the URL, so
  // the SSE stream resolves relative to it (EventSource cannot send
  // headers; the token-in-path choice holds).
  var base = location.pathname;
  if (!base.endsWith("/")) base += "/";

  var root = document.documentElement;
  var screenEl = document.querySelector('[data-role="screen"]');

  // --- screen title (Signal header: crumb above the h1) ---
  var crumbEl = document.querySelector('[data-role="crumb"]');
  var titleEl = document.querySelector('.titlebar h1');
  var SCREEN_TITLES = {
    "ws-open":       ["Workspace", "Open"],
    "ws-new":        ["Workspace", "New Workspace"],
    "set-ws":        ["Workspace › Settings", "Workspace Settings"],
    "set-proxy":     ["Workspace › Settings", "Proxy"],
    "set-vcs":       ["Workspace", "VCS Tracker"],
    "set-ai":        ["Workspace", "AI-Provider"],
    "set-import":    ["Workspace › Settings", "Import Workspace"],
    "set-config":    ["Workspace › Settings", "Export / Restore Config"],
    "set-images":    ["Workspace › Settings", "Images"],
    "set-containers": ["Workspace › Settings", "Containers"],
    "set-update":    ["Workspace › Settings", "Update"],
    "set-uninstall": ["Workspace › Settings", "Uninstall"]
  };
  function setTitle(nav) {
    var t = SCREEN_TITLES[nav];
    if (!t) return; // stubs and unknown screens keep the shell title
    crumbEl.textContent = t[0];
    titleEl.textContent = t[1];
  }
  setTitle("ws-open");

  // --- theme toggle (client preference; no ambient authority) ---
  var saved = null;
  try { saved = localStorage.getItem("oc_sandbox.theme"); } catch (e) {}
  if (saved === "bright" || saved === "dark") root.dataset.theme = saved;
  document.querySelector('[data-role="theme-toggle"]').addEventListener("click", function () {
    root.dataset.theme = root.dataset.theme === "dark" ? "bright" : "dark";
    try { localStorage.setItem("oc_sandbox.theme", root.dataset.theme); } catch (e) {}
  });

  // --- Standard/Advanced display mode (#152, spec §6): stored truth
  // lives in global_config.json via GET/POST /settings — no localStorage.
  // A switch applies immediately: data-display flips on <html> (CSS
  // hides advanced-only rows) and screens re-render on `displaychange`.
  var seg = document.querySelector('[data-role="display-mode"]');
  var modeSub = document.querySelector('[data-role="mode-sub"]');

  function applyDisplay(mode) {
    root.dataset.display = mode;
    modeSub.textContent = mode === "advanced" ? "Advanced" : "Standard";
    seg.querySelectorAll("button").forEach(function (b) {
      b.setAttribute("aria-pressed", String(b.dataset.mode === mode));
    });
    document.dispatchEvent(new CustomEvent("displaychange", { detail: { mode: mode } }));
  }

  fetch(base + "settings").then(function (r) { return r.json(); }).then(function (s) {
    applyDisplay(s.display_mode === "advanced" ? "advanced" : "standard");
  }).catch(function () { /* defaults hold: data-display="standard" */ });

  seg.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-mode]");
    if (!btn) return;
    var form = new FormData();
    form.append("display_mode", btn.dataset.mode);
    fetch(base + "settings", { method: "POST", body: new URLSearchParams(form) })
      .then(function (r) { if (!r.ok) throw new Error("settings POST " + r.status); return r.json(); })
      .then(function (s) { applyDisplay(s.display_mode === "advanced" ? "advanced" : "standard"); })
      .catch(function () { /* UI keeps the stored mode — never pin */ });
  });

  // --- sidebar tree folding + active state ---
  document.querySelectorAll(".treehead[data-fold]").forEach(function (head) {
    head.addEventListener("click", function () {
      var section = head.closest(".group");
      section.classList.toggle("open");
      var list = section.querySelector("ul");
      list.hidden = !section.classList.contains("open");
    });
  });
  document.querySelectorAll(".tree [data-nav]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      document.querySelectorAll(".tree [data-nav]").forEach(function (b) {
        b.classList.toggle("active", b === btn);
      });
      var nav = btn.dataset.nav;
      currentNav = nav;
      setTitle(nav);
      // A menu navigation is a screen change: bump the screen epoch so
      // an in-flight loadScreen fetch (the slow discovery screens) can
      // no longer swap its stale fragment over the new screen (the
      // view jumped back to the long-loading page while the menu kept
      // the selected entry). loadScreen re-bumps at its own entry —
      // newest load wins.
      screenSeq++;
      // currentScreen names the last loadScreen URL — the SSE re-render's
      // target. Every non-loadScreen navigation leaves it stale (the
      // displayed screen is NOT that URL), so clear it here; the branches
      // that route through loadScreen re-seed it at once. Without the
      // clear, the first workspace SSE event while the wizard (or any
      // htmx-swapped screen) is open swapped the view to the stale
      // screen — the create Build now switched to Settings → Images.
      currentScreen = null;
      // htmx swaps its own fragment in (Update, #160) — after the state
      // updates above. The early return used to sit first, so the update
      // menu kept a stale currentNav/currentScreen and the next
      // workspace SSE event swapped it away (the ws-open reactive cards
      // or the stale loadScreen fallback).
      if (btn.hasAttribute("hx-get")) return;
      // Workspace → Open (#153): the card grid loads as a fragment.
      if (nav === "ws-open" && window.htmx) {
        renderWorkspaces();
        return;
      }
      // Workspace Settings (#157): the menu entry loads the name-less
      // alias — the most recent workspace jumps in preselected.
      if (nav === "set-ws" && window.htmx) {
        renderWsSettings(null);
        return;
      }
      // Workspace → New (#156): the wizard loads as a fragment.
      if (nav === "ws-new" && window.htmx) {
        htmx.ajax("GET", base + "workspaces/new", { target: '[data-role="screen"]', swap: "innerHTML" });
        return;
      }
      // Catalog screens (#155, split per the menu; #227: Workspace group
      // beneath New): VCS Tracker and AI-Provider each load their own
      // fragment now.
      if (nav === "set-vcs" && window.htmx) {
        htmx.ajax("GET", base + "catalogs/trackers", { target: '[data-role="screen"]', swap: "innerHTML" });
        return;
      }
      if (nav === "set-ai" && window.htmx) {
        htmx.ajax("GET", base + "catalogs/providers", { target: '[data-role="screen"]', swap: "innerHTML" });
        return;
      }
      // Container center + images (#158): fragment screens with the
      // reactive workspace re-render; both show the spinner while the
      // (blocking) discovery fragment loads.
      if (screenPaths[nav]) {
        loadScreen(screenPaths[nav], screenPaths[nav] === "containers" || screenPaths[nav] === "images" || screenPaths[nav] === "proxy");
        return;
      }
      renderStub(nav);
    });
  });

  var currentNav = "ws-open"; // the Open screen is the primary (#153)

  // --- Workspace → Open screen (#153, spec §7): the card grid loads as
  // a fragment; cards re-render reactively from the SSE workspace
  // events and the display-mode switch — no polling (§6/§9).
  function renderWorkspaces() {
    if (currentNav !== "ws-open" || !window.htmx) return;
    var search = document.querySelector('[data-role="ws-search"]');
    var url = base + "workspaces";
    if (search && search.value) url += "?q=" + encodeURIComponent(search.value);
    htmx.ajax("GET", url, { target: '[data-role="screen"]', swap: "innerHTML" });
  }
  document.addEventListener("displaychange", renderWorkspaces);

  // --- Workspace Settings screen (#157, spec §7): reachable from a
  // card's settings icon and via the menu — the menu entry carries the
  // letter-tinted workspace selector dropdown (running state shown);
  // cards jump in preselected. loadScreen re-renders reactively from
  // the SSE workspace events and the display-mode switch.
  var settingsURL = null; // the loaded settings screen's URL
  function setActiveNav(nav) {
    document.querySelectorAll(".tree [data-nav]").forEach(function (b) {
      b.classList.toggle("active", b.dataset.nav === nav);
    });
  }
  function renderWsSettings(name) {
    currentNav = "set-ws";
    setActiveNav("set-ws");
    settingsURL = name ? "workspaces/" + encodeURIComponent(name) + "/settings" : "workspace-settings";
    loadScreen(settingsURL);
  }
  document.addEventListener("displaychange", function () {
    if (currentNav === "set-ws" && settingsURL) loadScreen(settingsURL);
  });

  // The settings screen's own htmx forms (save, VCS credentials,
  // provider actions, remove-from-list) swap the fragment in place —
  // re-seed settingsURL/currentScreen from the swapped section, or the
  // next SSE workspace event re-loads the stale URL (a removed
  // workspace's settings URL answers 404). data-ws names the section's
  // workspace; the empty state carries none (→ the menu alias).
  document.body.addEventListener("htmx:afterSwap", function () {
    if (currentNav !== "set-ws") return;
    var sec = screenEl.querySelector('[data-screen="ws-settings"]');
    if (!sec) return;
    var name = sec.getAttribute("data-ws");
    settingsURL = name ? "workspaces/" + encodeURIComponent(name) + "/settings" : "workspace-settings";
    currentScreen = settingsURL;
  });

  // hostlessKind: the VCS Host field only applies to own GitLab — plus
  // the grandfathered "other" kind of pre-ADR-0038 workspaces.
  function hostlessKind(kind) {
    return kind === "github" || kind === "gitlab" || kind === "none";
  }

  // deviceLoginHidden: the Web login (device-flow) button does not
  // apply to own GitLab — the instance needs an admin OAuth app — so
  // the button hides when the Tracker kind is gitlab_self; the initial
  // hidden state renders server-side, like the Host field's.
  function deviceLoginHidden(kind) {
    return kind === "gitlab_self";
  }

  // Catalog prefill selects (#157): picking an entry prefills the form
  // fields from the option's data-* attributes — free-form stays.
  document.addEventListener("change", function (ev) {
    var sel = ev.target;
    if (!sel.matches) return;
    if (sel.matches('[data-role="ws-selector"]')) { // the dropdown drives the screen
      if (sel.value) renderWsSettings(sel.value);
      return;
    }
    if (sel.matches('[data-role="provider-prefill"]') && sel.value) {
      var f = sel.closest("form");
      if (!f) return;
      var opt = sel.options[sel.selectedIndex];
      var nameIn = f.querySelector('[name="name"]');
      var epIn = f.querySelector('[name="endpoint"]');
      if (nameIn) nameIn.value = sel.value;
      if (epIn) epIn.value = opt.getAttribute("data-endpoint") || "";
      return;
    }
    if (sel.matches('[data-role="vcs-prefill"]') && sel.value) {
      var f = sel.closest("form");
      if (!f) return;
      var opt = sel.options[sel.selectedIndex];
      var kindIn = f.querySelector('[name="kind"]');
      var hostIn = f.querySelector('[name="host"]');
      if (kindIn) kindIn.value = opt.getAttribute("data-kind") || "";
      if (hostIn) hostIn.value = opt.getAttribute("data-host") || "";
      // The kind moved programmatically — the change event above never
      // fires, so sync the Host field's visibility with it here.
      var hostField = f.querySelector('[data-field="host"]');
      if (hostField) hostField.hidden = hostlessKind(kindIn.value);
      var loginBtn = f.querySelector('[data-field="device-login"]');
      if (loginBtn) loginBtn.hidden = deviceLoginHidden(kindIn.value);
      return;
    }
    // VCS Tracker: the Host field only applies to gitlab_self — plus the
    // grandfathered "other" kind of pre-ADR-0038 workspaces — github /
    // gitlab trackers are hostless and "none" tracks nothing. The field
    // hides (value kept); the initial hidden state renders server-side
    // (Catalog menu and Workspace settings alike).
    if (sel.matches('select[name="kind"]')) {
      var f = sel.closest("form");
      var host = f && f.querySelector('[data-field="host"]');
      if (host) host.hidden = hostlessKind(sel.value);
      var loginBtn = f && f.querySelector('[data-field="device-login"]');
      if (loginBtn) loginBtn.hidden = deviceLoginHidden(sel.value);
      return;
    }
  });

  // Card actions: Open (Standard always web; Advanced honors the
  // configured start option), Web access (fresh pair link → new tab
  // under the click gesture), console/OpenCode host-terminal access,
  // and the Stop/Delete confirm rows running the real ops (#154).
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button");
    if (!btn || btn.closest("[data-action]") || btn.disabled) return;
    var card = btn.closest(".card");
    if (!card) return;

    if (btn.dataset.act === "settings") {
      // #157: the card settings icon jumps into the settings screen
      // preselected.
      renderWsSettings(card.dataset.ws);
      return;
    }

    if (btn.dataset.act === "stt") {
      // Dictation sidecar: the tab opens synchronously under the click
      // gesture (popup blockers, the §10 pair-link pattern), then
      // navigates once the member's live published port resolves; a
      // missing member answers the refusal sidecar as a card note.
      var stab = openSidecarTab();
      fetch(post(card, "stt-link"), { referrerPolicy: "no-referrer" })
        .then(function (r) { return r.json(); })
        .then(function (v) {
          if (v.ok && v.url) {
            if (stab) stab.location.href = v.url;
            else showNote(card, v.url); // popup blocked: the URL stays reachable
            return;
          }
          if (stab) stab.close();
          showNote(card, v.error || "dictation sidecar failed — retry");
        })
        .catch(function () {
          if (stab) stab.close();
          showNote(card, "dictation sidecar failed — retry");
        });
      return;
    }

    if (btn.dataset.act === "favorite") {
      // #175: one click flips the stored favorite flag — the workspace
      // SSE event re-renders the screen and the card's section move is
      // the feedback (no confirmation, no toast).
      runWorkspaceOp(card, "favorite");
      return;
    }

    if (btn.dataset.confirm === "restart") {
      showRestartConfirm(card);
      return;
    }
    if (btn.dataset.act === "confirm-restart") {
      // ADR-0033: the restart confirm runs the verified stop →
      // fresh-start replacement; the sidecar surfaces refusals.
      runWorkspaceOp(card, "restart");
      return;
    }
    if (btn.dataset.confirm === "stop") {
      showStopConfirm(card);
      return;
    }
    if (btn.dataset.act === "confirm-stop") {
      // ADR-0033 update: the stop confirm runs the pod-as-unit stop —
      // companions go down with it; the sidecar surfaces refusals.
      runWorkspaceOp(card, "stop");
      return;
    }
    if (btn.dataset.act === "mismatch-use") {
      // Use current (#115): route into the requested access — the
      // running container is untouched.
      renderWorkspaces();
      continueAccess(cardByWs(card.dataset.ws) || card, btn.dataset.variant);
      return;
    }
    if (btn.dataset.act === "mismatch-switch") {
      // Switch to <saved> (#116): the running-container replacement —
      // the adopt confirm gates it (§9); the replacement is built
      // inline before anything stops (WP-6).
      adoptConfirm(card, btn.dataset.variant,
        "Switch to " + btn.dataset.saved + "?",
        "The set image is built if missing, then the running container is stopped and restarted with the stored set — an agent may be mid-task.",
        "Switch");
      return;
    }
    if (btn.dataset.act === "build-now") {
      // Build now (WP-6): one queued op builds the set (missing
      // components + assembly), then the start continues into the
      // originally requested access.
      var variant = btn.dataset.variant || "";
      renderWorkspaces();
      buildNow(cardByWs(card.dataset.ws) || card, variant);
      return;
    }
    if (btn.dataset.act === "build-later") {
      // Build later (WP-6): stays stopped — the Images screen is the
      // escape.
      showNote(card, "stayed stopped — build the set image under Settings → Images");
      return;
    }
    if (btn.dataset.act === "cancel-confirm") {
      renderWorkspaces(); // restore the plain card rows
      return;
    }
    if (btn.dataset.act === "copy-command") {
      var text = btn.getAttribute("data-command");
      if (navigator.clipboard) navigator.clipboard.writeText(text);
      btn.textContent = "copied";
      return;
    }
    if (btn.dataset.act === "retry-web") {
      var rcard = cardByWs(card.dataset.ws) || card;
      openPairTab(rcard);
      pairInto(rcard, tabFor(rcard));
      return;
    }
    // First-run setup (#161, spec §11): Copy manual command copies the
    // exact wrapper; Cancel setup marks the pending session abandoned.
    // The SSE workspace push re-renders the card after each POST.
    if (btn.dataset.act === "setup-copy") {
      var cmd = btn.getAttribute("data-command");
      if (navigator.clipboard) navigator.clipboard.writeText(cmd);
      btn.textContent = "copied";
      return;
    }
    if (btn.dataset.act === "setup-cancel") {
      fetch(post(card, "setup/cancel"), { method: "POST", referrerPolicy: "no-referrer" })
        .catch(function () { renderWorkspaces(); });
      return;
    }
    if (btn.dataset.act !== "web" &&
        btn.dataset.act !== "console" && btn.dataset.act !== "opencode" &&
        btn.dataset.act !== "pi") return;

    var act = btn.dataset.act;
    var variant = act;

    if (variant === "web") {
      // The new tab opens synchronously under the click gesture (§10),
      // then navigates once the fresh pair link arrives.
      openPairTab(card);
      chainStart(card, variant, function (fresh) { pairInto(fresh, tabFor(fresh)); });
    } else {
      chainStart(card, variant, function (fresh) {
        accessVariant(fresh, variant);
      });
    }
  });

  // First-run setup retry (#161 owns POST …/setup/retry — #157's stub
  // replaced): works from the card's Run setup row and the workspace
  // settings screen alike — the nearest [data-ws] names the workspace;
  // the machine (re-)runs from the stored flags and the SSE workspace
  // push re-renders. Refusals (an op or session holds the workspace)
  // surface as a warning toast; a missing set image answers the {build}
  // sidecar (WP-6) — Build now re-POSTs with build=1 (one queued op:
  // the builder's missing components + assembly, then the stages),
  // Build later stays stopped with the Images hint.
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest('[data-act="setup-retry"]');
    if (!btn || btn.disabled) return;
    ev.preventDefault();
    var holder = btn.closest('[data-ws]');
    if (!holder || !holder.dataset.ws) return;
    fetch(base + "workspaces/" + encodeURIComponent(holder.dataset.ws) + "/setup/retry", {
      method: "POST",
      referrerPolicy: "no-referrer"
    })
      .then(function (r) { return r.text(); })
      .then(function (txt) {
        if (!txt) return; // plain 200: the machine launched
        var v;
        try { v = JSON.parse(txt); } catch (e) { return; }
        if (v.build) {
          var card = cardByWs(holder.dataset.ws) || holder;
          showRow(card,
            '<span class="note">The set image (' + v.set + ') is not built — build it now?</span>' +
            '<button class="btn" data-act="setup-build-now">Build now</button>' +
            '<button class="btn" data-act="setup-build-later">Build later</button>' +
            '<button class="btn" data-act="cancel-confirm">Go back</button>');
          return;
        }
      })
      .catch(function () {
        toast("setup refused — an op or session holds this workspace", "warn");
      });
  });

  // The setup retry build row's moves: Build now re-POSTs with build=1
  // (the setup op pre-builds, then the machine runs — streamed into the
  // busy pane); Build later stays stopped with the Images hint.
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest('[data-act="setup-build-now"]');
    if (!btn || btn.disabled) return;
    ev.preventDefault();
    var holder = btn.closest('[data-ws]');
    if (!holder || !holder.dataset.ws) return;
    fetch(base + "workspaces/" + encodeURIComponent(holder.dataset.ws) + "/setup/retry", {
      method: "POST",
      body: "build=1",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      referrerPolicy: "no-referrer"
    }).catch(function () {
      toast("setup refused — an op or session holds this workspace", "warn");
    });
  });
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest('[data-act="setup-build-later"]');
    if (!btn || btn.disabled) return;
    ev.preventDefault();
    var holder = btn.closest('[data-ws]');
    var card = holder ? (cardByWs(holder.dataset.ws) || holder) : null;
    if (card) showNote(card, "stayed stopped — build the set image under Settings → Images");
  });

  // VCS login panel (ADR 0035): copy the one-time code — the card-grid
  // copy-command handler is .card-scoped, the settings screen needs its
  // own delegated copy.
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest('[data-act="copy-login-code"]');
    if (!btn || btn.disabled) return;
    var code = btn.getAttribute("data-command") || "";
    if (navigator.clipboard) navigator.clipboard.writeText(code);
    btn.textContent = "copied";
  });

  // chainStart runs the start op (queued-not-refused on the shared
  // opRunner) and continues the access chain once the workspace drains.
  // The requested access rides the POST (#154): a running container
  // whose image diverges from the stored selection's derived set tag
  // answers the mismatch verdict instead of silently reusing — the card
  // prompts (#115, WP-6); a missing set image answers the build sidecar
  // (Build now / Build later / Go back, WP-6).
  function chainStart(card, variant, then) {
    fetch(post(card, "start"), {
      method: "POST",
      body: "variant=" + encodeURIComponent(variant),
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      referrerPolicy: "no-referrer"
    })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (v.mismatch) {
          showMismatchRow(card, variant, v);
          return;
        }
        if (v.build) {
          showBuildRow(card, variant, v);
          return;
        }
        if (v.ok === false) {
          showNote(card, v.error || "start refused");
          return;
        }
        return waitForIdle(card).then(then);
      })
      .catch(function () { showNote(card, "start failed — retry"); });
  }

  // showMismatchRow renders the mismatch prompt (#115, WP-6 re-key):
  // Use current / Switch to <saved> / Cancel — the body is the member
  // delta the server derived (added/removed ids, "toolchain recipes
  // updated", the predates line for old-world refs, or the
  // members-unknown line). The switch is the replacement the adopt
  // confirm gates; the replacement is built inline before anything
  // stops (never stop without a replacement, WP-6). Variant-aware
  // (#218): the Pi variant offers Switch + Cancel only — "Use current"
  // would land on a container whose image lacks the pi binary.
  function showMismatchRow(card, variant, v) {
    var use = '<button class="btn" data-act="mismatch-use" data-variant="' + variant + '">Use current</button>';
    if (variant === "pi") use = "";
    showRow(card,
      '<span class="note">Set mismatch — the container runs ' + v.running +
      ', the workspace is set to "' + v.saved + '"</span>' +
      '<span class="note">' + v.body + '</span>' +
      use +
      '<button class="btn danger" data-act="mismatch-switch" data-variant="' + variant +
      '" data-saved="' + v.saved + '">Switch to ' + v.saved + '</button>' +
      '<button class="btn" data-act="cancel-confirm">Cancel</button>');
  }

  // showBuildRow renders the missing-set prompt (WP-6): Build now
  // re-POSTs the start with build=1 — one queued op (missing components
  // + assembly via build-images.sh) streamed into the card, then the
  // start continues; Build later stays stopped with the Images hint;
  // Go back closes the row.
  function showBuildRow(card, variant, v) {
    showRow(card,
      '<span class="note">The set image (' + v.set + ') is not built — build it now?</span>' +
      '<button class="btn" data-act="build-now" data-variant="' + variant + '">Build now</button>' +
      '<button class="btn" data-act="build-later">Build later</button>' +
      '<button class="btn" data-act="cancel-confirm">Go back</button>');
  }

  // The build row's moves ride the card's delegated click handler
  // (data-act build-now / build-later below): Build now carries the
  // originally requested variant so the access chain continues.
  function buildNow(card, variant) {
    fetch(post(card, "start"), {
      method: "POST",
      body: "variant=" + encodeURIComponent(variant) + "&build=1",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      referrerPolicy: "no-referrer"
    })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (v.ok === false) {
          showNote(card, v.error || "build refused");
          return;
        }
        waitForIdle(card).then(function (fresh) {
          if (variant) continueAccess(fresh, variant);
        });
      })
      .catch(function () { showNote(card, "build failed — retry"); });
  }

  // The web-native adopt confirm (§9): both running-container
  // replacements — the toolchain-mismatch switch and the web re-adopt —
  // confirm first, because an agent may be mid-task inside the
  // container being replaced.
  function adoptConfirm(card, variant, title, body, okLabel) {
    showConfirm(title, body, okLabel, function () { runAdopt(card, variant); });
  }

  // runAdopt POSTs the adopt route and continues into the originally
  // requested access once the verified stop → start chain drains.
  function runAdopt(card, variant) {
    if (variant === "web" && !tabFor(card)) openPairTab(card);
    fetch(post(card, "adopt"), {
      method: "POST",
      body: "variant=" + encodeURIComponent(variant),
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      referrerPolicy: "no-referrer"
    })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (v.ok === false) {
          showNote(card, v.error || "adopt refused");
          return;
        }
        waitForIdle(card).then(function (fresh) { continueAccess(fresh, variant); });
      })
      .catch(function () { showNote(card, "adopt failed — retry"); });
  }

  // continueAccess resolves the requested access on the (now running)
  // workspace: web as the fresh pair link in the tab opened under the
  // click gesture, console/OpenCode as the host-terminal handoff.
  function continueAccess(card, variant) {
    if (variant === "web") {
      if (!tabFor(card)) openPairTab(card);
      pairInto(card, tabFor(card));
    } else {
      accessVariant(card, variant);
    }
  }

  // runWorkspaceOp fires the confirm row's op; the refusal sidecar
  // surfaces as a note, an accepted op re-renders the card busy.
  function runWorkspaceOp(card, action) {
    fetch(post(card, action), { method: "POST", referrerPolicy: "no-referrer" })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (v.ok === false) showNote(card, v.error || "refused");
      })
      .catch(function () { showNote(card, action + " failed — retry"); });
  }

  // waitForIdle polls (bounded) until the workspace's op drains — the
  // access chain continues only after the verified start.
  function waitForIdle(card, tries) {
    tries = tries === undefined ? 30 : tries;
    if (!tries) return Promise.resolve(cardByWs(card.dataset.ws) || card);
    return fetch(base + "workspaces", { referrerPolicy: "no-referrer" })
      .then(function (r) { return r.text(); })
      .then(function (doc) {
        if (cardBlock(doc, card.dataset.ws).indexOf("data-busy") < 0) {
          return cardByWs(card.dataset.ws) || card;
        }
        return promiseDelay(800).then(function () { return waitForIdle(card, tries - 1); });
      })
      .catch(function () { return cardByWs(card.dataset.ws) || card; });
  }

  function post(card, action) {
    return base + "workspaces/" + encodeURIComponent(card.dataset.ws) + "/" + action;
  }

  function cardByWs(ws) { return document.querySelector('.card[data-ws="' + ws + '"]'); }

  function cardBlock(doc, ws) {
    var i = doc.indexOf('data-ws="' + ws + '"');
    if (i < 0) return "";
    var end = doc.indexOf("</article>", i);
    return end < 0 ? "" : doc.slice(i, end);
  }

  function promiseDelay(ms) {
    return new Promise(function (res) { setTimeout(res, ms); });
  }

  // Access variants: console/OpenCode ride the host-terminal spawn —
  // the headless fallback renders the exact copyable command (§3).
  function accessVariant(card, variant) {
    fetch(post(card, "access"), {
      method: "POST",
      body: "variant=" + encodeURIComponent(variant),
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      referrerPolicy: "no-referrer"
    })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (!v.opened && v.command) showCommand(card, v.command);
      })
      .catch(function () { showNote(card, "access failed — retry"); });
  }

  // Pair-link handoff (§10): a fresh one-time link per request; the tab
  // opened under the click gets it. The plain URL is the fallback when
  // pairing fails or the v2 service is mid-boot; Retry rows stay on the
  // card.
  var tabs = {};
  function tabFor(card) { return tabs[card.dataset.ws]; }

  function openPairTab(card) {
    var tab = window.open("", "_blank");
    if (tab) {
      tab.document.body.innerHTML =
        '<p style="font:14px system-ui;padding:2em">Pairing OpenCode web…</p>';
      tabs[card.dataset.ws] = tab;
    }
    return tab;
  }

  // The mic button's tab: opened synchronously under the click gesture
  // (popup blockers), navigated once the sidecar URL resolves and closed
  // on the refusal — the note lands on the card instead.
  function openSidecarTab() {
    var tab = window.open("", "_blank");
    if (tab) {
      tab.document.body.innerHTML =
        '<p style="font:14px system-ui;padding:2em">Opening the dictation sidecar…</p>';
    }
    return tab;
  }

  function pairInto(card, tab, tries) {
    tries = tries === undefined ? 5 : tries;
    fetch(post(card, "pair-link"), { method: "POST", referrerPolicy: "no-referrer" })
      .then(function (r) { return r.json(); })
      .then(function (v) {
        if (v.pair_link) {
          if (tab) tab.location.href = v.pair_link;
          return;
        }
        if (tries > 0) { // service mid-boot: keep trying quietly
          promiseDelay(1000).then(function () { pairInto(card, tab, tries - 1); });
          return;
        }
        if (v.plain_url && tab) {
          tab.document.body.innerHTML = '<p style="font:14px system-ui;padding:2em">OpenCode web: <a href="' +
            v.plain_url + '">' + v.plain_url + '</a></p>';
          showRetry(card);
          return;
        }
        // No published web port at all: the live container runs without
        // one (started as console/TUI) — offer the web re-adopt, the
        // replacement behind the adopt confirm (§9). The Retry row
        // stays as the non-adopting path.
        showRetry(card);
        adoptConfirm(card, "web",
          "Start OpenCode Web?",
          "The running container has no published web port. Adopting web stops and restarts it — an agent may be mid-task.",
          "Start web");
      })
      .catch(function () {
        if (tab) tab.document.body.innerHTML =
          '<p style="font:14px system-ui;padding:2em">Pairing failed.</p>';
        showRetry(card);
      });
  }

  function showRetry(card) {
    var acts = card.querySelector(".acts");
    if (!acts || acts.querySelector("[data-act='retry-web']")) return;
    var b = document.createElement("button");
    b.className = "btn";
    b.setAttribute("data-act", "retry-web");
    b.textContent = "Retry web access";
    acts.appendChild(b);
  }

  // Headless fallback (§3): the exact copyable command, session pending.
  function showCommand(card, command) {
    showRow(card, '<code class="cmd">' + command + '</code> ' +
      '<button class="btn" data-act="copy-command" data-command="' + command + '">Copy</button>');
  }

  function showNote(card, text) {
    showRow(card, '<span class="note">' + text + '</span>');
  }

  function showRow(card, html) {
    var log = card.querySelector("[data-oplog]");
    if (!log) return;
    log.hidden = false;
    log.innerHTML = '<div class="row note-row">' + html + '</div>' + log.innerHTML;
  }

  // Card confirm rows (§9 confirm set): the confirm-gate ask before
  // acting — the question on its own line, Confirm/Cancel underneath
  // (ADR-0037 layout). Confirm posts the workspace op, Cancel restores
  // the plain card (delete left the cards; Container center owns it).
  function showRestartConfirm(card) {
    var box = card.querySelector(".confirms");
    if (!box) return;
    box.innerHTML =
      '<span class="card-confirm" data-confirm-row="restart">' +
      '<span class="card-confirm-label">Restart this workspace?</span>' +
      '<span class="card-confirm-acts">' +
      '<button class="btn danger" data-act="confirm-restart">Confirm</button>' +
      '<button class="btn ghost" data-act="cancel-confirm">Cancel</button>' +
      '</span>' +
      '</span>';
  }

  // Stop confirm row (ADR-0033 update): the session-kill warning rides
  // the question — stopping the pod terminates its agent sessions
  // (OpenCode and the Pi TUI alike, #218).
  function showStopConfirm(card) {
    var box = card.querySelector(".confirms");
    if (!box) return;
    box.innerHTML =
      '<span class="card-confirm" data-confirm-row="stop">' +
      '<span class="card-confirm-label">Stop this workspace? Running agent sessions will be terminated.</span>' +
      '<span class="card-confirm-acts">' +
      '<button class="btn danger" data-act="confirm-stop">Confirm</button>' +
      '<button class="btn ghost" data-act="cancel-confirm">Cancel</button>' +
      '</span>' +
      '</span>';
  }

  // The grid re-render keeps busy card logs and the sidebar count pill
  // in step with what streamed while the fragment was in flight.
  // The swap destroys the focused ws-search input (it sits inside the
  // swapped fragment), so keep focus in it across every swap: capture
  // value + caret before, re-focus and restore after. A response that
  // lands mid-typing echoes the request-time query — keep the live
  // value instead so keystrokes are never clobbered.
  var searchFocus = null; // {value, start, end} | null
  screenEl.addEventListener("htmx:beforeSwap", function () {
    var a = document.activeElement;
    if (a && a.matches && a.matches('[data-role="ws-search"]')) {
      searchFocus = { value: a.value, start: a.selectionStart, end: a.selectionEnd };
    } else {
      searchFocus = null;
    }
  });
  screenEl.addEventListener("htmx:afterSwap", function () {
    if (searchFocus) {
      var inp = screenEl.querySelector('[data-role="ws-search"]');
      if (inp) {
        if (inp.value !== searchFocus.value) inp.value = searchFocus.value;
        inp.focus();
        try {
          inp.setSelectionRange(searchFocus.start, searchFocus.end);
        } catch (e) {
          inp.setSelectionRange(inp.value.length, inp.value.length);
        }
      }
      searchFocus = null;
    }
    refreshCounts();
    document.querySelectorAll(".card[data-op-id]").forEach(applyCardLog);
  });

  // --- sidebar count pills (#162): one GET /counts fragment fills all
  // five pills — fetched after every navigation/op swap (the first
  // screen's swap fires it too). A count the fragment omits (no fresh
  // number) keeps the pill's value.
  function refreshCounts() {
    fetch(base + "counts", { referrerPolicy: "no-referrer" })
      .then(function (r) { return r.text(); })
      .then(function (html) {
        var src = new DOMParser().parseFromString(html, "text/html")
          .querySelector("[data-counts]");
        if (!src) return;
        [["ws-count", "data-ws"],
         ["vcs-count", "data-trackers"],
         ["ai-count", "data-providers"],
         ["containers-count", "data-containers"],
         ["images-count", "data-images"]].forEach(function (p) {
          var v = src.getAttribute(p[1]);
          if (v === null) return; // fail-soft: keep the last value
          var pill = document.querySelector('[data-role="' + p[0] + '"]');
          if (pill) pill.textContent = v;
        });
      })
      .catch(function () { /* server may be gone; pills keep their value */ });
  }

  function applyCardLog(card) {
    var lines = logLines[card.getAttribute("data-op-id")];
    if (!lines || !lines.length) return;
    var log = card.querySelector("[data-oplog]");
    if (!log) return;
    log.hidden = false;
    log.textContent = lines.join("\n");
    log.scrollTop = log.scrollHeight;
  }

  // --- New Workspace wizard (#156, spec §7/§8): live derivation and
  // row toggles ride delegated events — HTMX swaps the fragments, so
  // nothing is bound to specific nodes here.

  // deriveName mirrors the server's newworkspace rule: the repo URL's
  // basename, .git suffix stripped.
  function deriveName(url) {
    var u = url;
    if (u.indexOf("https://") === 0) u = u.slice("https://".length);
    else if (u.indexOf("ssh://") === 0) u = u.slice("ssh://".length);
    else if (u.indexOf("git@") === 0) { var c = u.indexOf(":"); if (c >= 0) u = u.slice(c + 1); }
    if (!u) return "";
    var li = u.lastIndexOf("/");
    if (li >= 0) u = u.slice(li + 1);
    return u.replace(/\.git$/, "");
  }

  function wizardForm(el) {
    var f = el.closest('[data-role="new-workspace-form"]');
    if (f) return f;
    // The pagehead source segment (signed-off prototype placement) sits
    // outside the form and rides the form="" attribute — route its
    // change events onto the wizard form all the same.
    if (el.name === "source" && el.form &&
        el.form.dataset.role === "new-workspace-form") return el.form;
    return null;
  }
  function q(form, sel) { return form.querySelector(sel); }
  // repoSourceRadio: the source radios are form-attribute-associated
  // (pagehead placement) — they are not descendants of the form, so the
  // lookup must be document-scoped.
  function repoSourceRadio() {
    return document.querySelector('[data-screen="ws-new"] [name="source"][value="repo"]');
  }
  // name derivation: the workspace name derives live from the repo URL
  // in From Repo until hand-edited (the TUI's prefill rule).
  document.addEventListener("input", function (ev) {
    var form = wizardForm(ev.target);
    if (!form) return;
    if (ev.target.name === "name") form.dataset.nameManual = "1";
    var radio = repoSourceRadio();
    if (ev.target.name === "repo_url" && radio && radio.checked &&
        !form.dataset.nameManual) {
      q(form, '[name="name"]').value = deriveName(ev.target.value);
    }
  });

  function applySource(form) {
    var radio = repoSourceRadio();
    if (!radio) return;
    var repo = radio.checked;
    var row = q(form, '[data-row="repo_url"]');
    if (row) {
      if (repo) row.removeAttribute("data-repo-only");
      else row.setAttribute("data-repo-only", "1");
    }
    if (repo && !form.dataset.nameManual) {
      q(form, '[name="name"]').value = deriveName(q(form, '[name="repo_url"]').value);
    }
  }

  function applyAgent(form) {
    var agentSel = q(form, '[data-role="wizard-agent"]');
    var pinned = q(form, '[data-row="bundle"]');
    if (agentSel.value === "pkm") {
      // pkm pins the set to base only (ADR-0027) — the rows hide and the
      // prior selection is remembered, restored on un-pin.
      if (pinned && pinned.getAttribute("data-pkm-pin") === null) {
        wizardPriorUnits = checkedUnits(form).join(",");
      }
      if (pinned) pinned.setAttribute("data-pkm-pin", "1");
      var unitsRow = q(form, '[data-row="toolchains"]');
      if (unitsRow) unitsRow.setAttribute("data-pkm-pin", "1");
      setUnits(form, []);
      syncBundleRow(form);
      return;
    }
    if (pinned && pinned.getAttribute("data-pkm-pin") !== null) {
      // un-pin restores the prior selection — never a hard-coded default
      pinned.removeAttribute("data-pkm-pin");
      var urow = q(form, '[data-row="toolchains"]');
      if (urow) urow.removeAttribute("data-pkm-pin");
      setUnits(form, (wizardPriorUnits || "").split(",").filter(Boolean));
    }
    syncBundleRow(form);
    applyHILPreset(form);
  }
  // --- the toolchain set rows (toolchain sets #205, spec §9 WP-3): the
  // bundle row is a chip preselect over the units multi-select — the
  // multi-select is the payload, a bundle chip overwrites it, and
  // editing it flips the bundle row to Custom (never auto-back).

  // hilUnits are the §3 HIL hardware units: the HIL checkbox presets ON
  // iff the selection contains any of them — a preset, not a pin.
  var hilUnits = ["arm-embedded", "arduino", "platformio", "micropython",
                  "picoscope", "pyvisa", "usb"];
  // wizardPriorUnits remembers the selection across a pkm pin (the
  // un-pin restores it) — in-memory like the drafts, same lifetime.
  var wizardPriorUnits = "";

  function wizardUnits(form) {
    return Array.prototype.slice.call(
      form.querySelectorAll('[data-role="wizard-units"] input[name="toolchain"]'));
  }
  function checkedUnits(form) {
    return wizardUnits(form).filter(function (c) { return c.checked; })
                            .map(function (c) { return c.value; });
  }
  function setUnits(form, ids) {
    wizardUnits(form).forEach(function (c) {
      c.checked = ids.indexOf(c.value) >= 0;
    });
  }
  function sameSet(a, b) {
    return a.slice().sort().join(",") === b.slice().sort().join(",");
  }
  function syncUnitsCount(form) {
    var el = q(form, '[data-role="units-count"]');
    if (!el) return;
    el.textContent = checkedUnits(form).length + " of " +
      wizardUnits(form).length + " selected";
  }
  // syncBundleRow derives the chips' pressed state from the selection:
  // the bundle matching it exactly, else the Custom chip.
  function syncBundleRow(form) {
    var row = q(form, '[data-role="wizard-bundle"]');
    if (!row) return;
    syncChipRow(row.querySelectorAll(".edopt"),
      row.querySelector('.edopt[data-bundle="custom"]'),
      checkedUnits(form));
    syncUnitsCount(form);
  }

  // syncChipRow re-derives a bundle-chip row's pressed states from the
  // picked set — the one derivation behind both chip rows (the wizard's
  // and the workspace settings', #205/#208): the chip whose members
  // match the picked set exactly presses, the Custom chip presses when
  // nothing matched (the same derivation the Go identity renders).
  function syncChipRow(chips, customChip, picked) {
    var custom = true;
    chips.forEach(function (chip) {
      var match = chip.dataset.members !== undefined &&
        sameSet((chip.dataset.members || "").split(",").filter(Boolean), picked);
      if (match) custom = false;
      chip.setAttribute("aria-pressed", String(match));
    });
    if (customChip) customChip.setAttribute("aria-pressed", String(custom));
  }

  // applyHILPreset: the §3 rule — ON iff the selection contains any
  // hardware unit. A preset, not a pin: the user can toggle it right
  // back off in the same row.
  function applyHILPreset(form) {
    var hil = q(form, '[name="hil"]');
    if (!hil) return;
    hil.checked = checkedUnits(form).some(function (id) {
      return hilUnits.indexOf(id) >= 0;
    });
  }

  // Bundle chips (#205) overwrite the wizard's units multi-select and
  // fire the HIL preset rule; the Workspace-settings chips (#208) run
  // their own settings-toolchains handler below.
  document.addEventListener("click", function (ev) {
    var chip = ev.target.closest(".edopt");
    if (!chip || chip.disabled) return;
    var holder = chip.closest('[data-role="wizard-bundle"]');
    if (!holder) return;
    var form = holder.closest('[data-role="new-workspace-form"]');
    if (!form) return;
    setUnits(form, (chip.dataset.members || "").split(",").filter(Boolean));
    syncBundleRow(form);
    applyHILPreset(form);
  });

  // --- Toolchains row (Workspace settings, #208, WP-4): the bundle
  // chips are presets over the multi-select — a chip click checks
  // exactly its members; editing the multi-select re-derives the pressed
  // chip (exact member match, else Custom; the empty selection is the
  // base-only ∅ the base chip stands for). The stored truth still posts
  // as the checkbox list — the chips never carry a payload of their own.
  function syncToolchainsRow(form) {
    var holder = form && form.querySelector('[data-role="settings-toolchains"]');
    if (!holder) return;
    var picked = Array.prototype.slice.call(holder.querySelectorAll('input[name="toolchains"]:checked'))
      .map(function (el) { return el.value; }).sort();
    var count = holder.querySelector('[data-role="tc-count"]');
    if (count) {
      count.textContent = picked.length + " of " +
        holder.querySelectorAll('input[name="toolchains"]').length + " selected";
    }
    syncChipRow(holder.querySelectorAll('[data-role="settings-bundles"] .edopt'),
      holder.querySelector('[data-role="settings-bundles"] .edopt[data-bundle="custom"]'),
      picked);
  }

  document.addEventListener("click", function (ev) {
    var chip = ev.target.closest('[data-role="settings-bundles"] .edopt');
    if (!chip || chip.disabled) return;
    var holder = chip.closest('[data-role="settings-toolchains"]');
    var members = (chip.dataset.members || "").split(",").filter(Boolean);
    holder.querySelectorAll('input[name="toolchains"]').forEach(function (el) {
      if (el.disabled) return;
      el.checked = members.indexOf(el.value) >= 0;
    });
    syncToolchainsRow(holder.closest("form"));
  });

  document.addEventListener("change", function (ev) {
    if (ev.target.name !== "toolchains") return;
    var holder = ev.target.closest('[data-role="settings-toolchains"]');
    if (holder) syncToolchainsRow(holder.closest("form"));
  });

  document.addEventListener("change", function (ev) {
    var form = wizardForm(ev.target);
    if (!form) return;
    if (ev.target.name === "source") applySource(form);
    else if (ev.target.name === "agent") applyAgent(form);
    else if (ev.target.name === "toolchain") { // an edit flips the row to
      syncBundleRow(form);                     // Custom and re-aims HIL
      applyHILPreset(form);
    }
  });

  // --- Mode exclusions live in the forms (openworkspace.toggleMode
  // parity): the mode switches auto-drop conflicting modes with a toast
  // instead of refusing at save — the just-acted-on control wins. The
  // server-side refusals (validateWizard, wssettings POST) stay as the
  // backstop. Both forms carry the same rows: the wizard (#156) and the
  // Workspace settings next-start form (#157); rows the §6 matrix hides
  // (Standard, wssettings renders none at all) are simply absent, so
  // every lookup tolerates null. The ADR-0026 search exclusions ride
  // the server-side refusals (the Add Ons toggles have no client-side
  // auto-flip — the old search radios and their handlers are gone).
  document.addEventListener("change", function (ev) {
    var el = ev.target;
    if (!el.matches) return;
    var name = el.name;
    if (name !== "cbm_ui" && name !== "offline") return;
    var form = el.closest("form");
    if (!form) return;
    if (!el.checked) return; // toggling a mode OFF carries no rules
    if (name === "cbm_ui") { // offline and cbm_ui never stage together —
      var offlineBox = q(form, '[name="offline"]'); // silent, toggleMode parity
      if (offlineBox) offlineBox.checked = false;
      return;
    }
    // offline ON: cbm_ui drops (silent, toggleMode parity).
    var cbmBox = q(form, '[name="cbm_ui"]');
    if (cbmBox) cbmBox.checked = false;
  });

  // onCreateWorkspace reacts to the create chain's terminal workspace
  // event ({op, state}): success swaps a fresh empty wizard (the TUI
  // resets the form too); failure wakes the form for a retry while the
  // pane stays readable.
  function onCreateWorkspace(data) {
    if (!data.op) return; // plain card re-render (Open screen ticket)
    var pane = document.querySelector('[data-role="create-log"][data-op-id="' + data.op + '"]');
    if (!pane) return;
    if (data.state === "done") {
      // success: a fresh empty wizard (the TUI resets the form too);
      // the htmx swap leaves currentScreen stale — clear it like the
      // nav handler does (the wizard is not the stale screen)
      currentScreen = null;
      htmx.ajax("GET", base + "workspaces/new", { target: "#new-workspace", swap: "outerHTML" });
    } else {
      // failure: the pane stays readable, the form wakes for a retry
      var fs = document.querySelector('[data-role="wizard-fields"]');
      if (fs) fs.disabled = false;
    }
  }


  // Stub screen (#152 foundation): per-screen tickets replace it —
  // catalogs (#155) and the New Workspace wizard (#156) already do.
  // --- screens (#158): containers + images load as HTML fragments; the
  // log pane's streamed lines live in JS memory, so the reactive
  // workspace re-renders never lose build output ---
  var screenPaths = { "set-containers": "containers", "set-images": "images",
    "set-proxy": "proxy",
    // global settings screens (#159)
    "set-import": "import", "set-config": "config", "set-uninstall": "uninstall" };
  var currentScreen = null;
  // The screen epoch: bumped on every menu navigation and every
  // loadScreen call. An in-flight loadScreen fetch that resolves after
  // a newer bump drops its swap instead of painting a stale fragment
  // over the screen the user moved to.
  var screenSeq = 0;
  var logLines = {};   // op id → array of streamed lines
  var lastLineId = 0;  // SSE id dedupe across reconnect replay

  // screenDirty reports user-modified form values on the loaded
  // screen: typed text/password/textarea content, moved selects,
  // toggled checkboxes. The SSE re-render yields to these (the
  // loadScreen swap would replace the DOM wholesale) — a re-render is
  // never worth the typed values it would discard.
  function screenDirty() {
    var els = screenEl.querySelectorAll("input, select, textarea");
    for (var i = 0; i < els.length; i++) {
      var el = els[i];
      var t = el.type;
      if (t === "hidden" || t === "submit" || t === "button" || t === "file") continue;
      if (el.disabled || el.readOnly) continue;
      if (t === "checkbox" || t === "radio") {
        if (el.checked !== el.defaultChecked) return true;
      } else if (el.tagName === "SELECT") {
        // HTMLSelectElement has no defaultValue (a property of inputs
        // and textareas only) — comparing against it made every select
        // read as user-modified, so the SSE re-render was permanently
        // skipped and a stopped container's warning never re-rendered
        // in. The HTML default-selected rules: the option carrying
        // selected, else the first option.
        var def = el.querySelector("option[selected]");
        if (def ? el.value !== def.value : el.selectedIndex !== 0) return true;
      } else if (el.value !== el.defaultValue) {
        return true;
      }
    }
    return false;
  }

  // --- form drafts: unsaved form values survive same-tab screen swaps.
  // In-memory only (page change = HTMX/loadScreen swap, never a reload).
  // A draft is keyed by the screen root (data-screen + data-ws) plus the
  // form's data-draft-key; only fields the user changed from the
  // server-rendered defaults are stored, so fresh server truth is never
  // overridden. Wizard derivations and host visibility replay after a
  // restore. The server's X-Oc-Draft-Clear header is the only signal
  // that drops a draft (validation errors and refused writes keep it).
  var drafts = {};            // "screen|ws|formKey" -> {fields, checks, flags}
  var draftRequests = [];     // in-flight HTMX submissions carrying draft keys
  var activeDraftPrefix = ""; // last screen root — confirms render without one
  var createDraftOp = 0;      // the create chain whose success releases the wizard draft

  function draftRoot(el) {
    return el.closest ? el.closest("[data-screen]") : null;
  }
  function draftPrefix(el) {
    var root = draftRoot(el);
    if (root) {
      return (root.getAttribute("data-screen") || "") + "|" +
             (root.getAttribute("data-ws") || "") + "|";
    }
    return activeDraftPrefix;
  }
  function noteActivePrefix() {
    var root = screenEl.querySelector("[data-screen]");
    if (root) {
      activeDraftPrefix = (root.getAttribute("data-screen") || "") + "|" +
                          (root.getAttribute("data-ws") || "") + "|";
    }
  }
  // form.elements includes form-attribute-associated controls outside
  // the form (the wizard's source radios in the pagehead).
  function formControls(form) {
    var out = [];
    var els = form.elements;
    for (var i = 0; i < els.length; i++) {
      var el = els[i];
      if (!el.name) continue;
      var t = (el.type || "").toLowerCase();
      if (t === "submit" || t === "button" || t === "file" || t === "reset" || t === "image") continue;
      out.push(el);
    }
    return out;
  }
  function namedControls(form, name) {
    var out = [];
    var els = form.elements;
    for (var i = 0; i < els.length; i++) {
      if (els[i].name === name) out.push(els[i]);
    }
    return out;
  }
  function selectDefault(el) {
    var def = el.querySelector("option[selected]");
    return def ? def.value : (el.options.length ? el.options[0].value : "");
  }
  function hiddenValue(form, name) {
    var el = form.querySelector('input[name="' + name + '"]');
    return el ? el.value : "";
  }

  // captureDrafts merges into any existing draft: controls currently
  // not in the DOM (advanced rows hidden in Standard, another display
  // mode's fragment) keep their stored values instead of being wiped.
  function captureDrafts() {
    noteActivePrefix();
    var forms = screenEl.querySelectorAll("form[data-draft-key]");
    for (var fi = 0; fi < forms.length; fi++) {
      var form = forms[fi];
      var key = draftPrefix(form) + form.getAttribute("data-draft-key");
      var els = formControls(form);
      if (!els.length) continue;
      var groups = {};
      els.forEach(function (el) {
        (groups[el.name] = groups[el.name] || []).push(el);
      });
      var d = drafts[key] || { fields: {}, checks: {}, flags: {} };
      Object.keys(groups).forEach(function (name) {
        var group = groups[name].filter(function (el) { return !el.disabled && !el.readOnly; });
        if (!group.length) return; // inert/hidden controls: keep stored
        var first = group[0];
        var t = (first.type || "").toLowerCase();
        // A tracked field keeps its draft value even when a server echo
        // (validation error, confirm Back) makes it equal the current
        // default — the next fresh render defaults differently.
        var tracked = Object.prototype.hasOwnProperty.call(d.fields, name);
        if (t === "checkbox" || t === "radio") {
          tracked = Object.prototype.hasOwnProperty.call(d.checks, name);
          var dirty = group.some(function (el) { return el.checked !== el.defaultChecked; });
          if (!dirty && !tracked) return;
          d.checks[name] = group.filter(function (el) { return el.checked; })
                                .map(function (el) { return el.value; });
          return;
        }
        if (first.tagName === "SELECT") {
          if (!tracked && first.value === selectDefault(first)) return;
          d.fields[name] = first.value;
          return;
        }
        if (!tracked && first.value === first.defaultValue) return;
        d.fields[name] = first.value;
      });
      if (groups["name"] && form.dataset.nameManual === "1") {
        d.flags.nameManual = true; // never cleared by a re-render
      }
      if (!Object.keys(d.fields).length && !Object.keys(d.checks).length &&
          !d.flags.nameManual) {
        delete drafts[key];
      } else {
        drafts[key] = d;
      }
    }
  }

  function restoreDrafts() {
    noteActivePrefix();
    var forms = screenEl.querySelectorAll("form[data-draft-key]");
    for (var fi = 0; fi < forms.length; fi++) {
      var form = forms[fi];
      var key = draftPrefix(form) + form.getAttribute("data-draft-key");
      var d = drafts[key];
      if (!d) continue;
      var applied = false;
      var present = false; // a stored control exists here, changed or not
      Object.keys(d.fields).forEach(function (name) {
        var controls = namedControls(form, name);
        if (controls.length) present = true;
        controls.forEach(function (el) {
          if (el.disabled || el.readOnly) return;
          if (el.tagName === "SELECT") {
            for (var oi = 0; oi < el.options.length; oi++) {
              if (el.options[oi].value === d.fields[name]) {
                if (el.value !== d.fields[name]) {
                  el.value = d.fields[name];
                  applied = true;
                }
                return;
              }
            }
            return; // option vanished — keep the server default
          }
          if (el.value !== d.fields[name]) {
            el.value = d.fields[name];
            applied = true;
          }
        });
      });
      Object.keys(d.checks).forEach(function (name) {
        var els = namedControls(form, name);
        if (els.length) present = true;
        var vals = d.checks[name];
        var found = els.some(function (el) { return vals.indexOf(el.value) >= 0; });
        if (vals.length && !found) return; // option vanished — keep default
        els.forEach(function (el) {
          if (el.disabled || el.readOnly) return;
          var want = vals.indexOf(el.value) >= 0;
          if (el.checked !== want) { el.checked = want; applied = true; }
        });
      });
      if (d.flags.nameManual) {
        if (namedControls(form, "name").length) present = true;
        if (form.dataset.nameManual !== "1") {
          form.dataset.nameManual = "1";
          applied = true;
        }
      }
      if (!applied && !present) continue;
      applyDraftDerivations(form);
      var details = form.closest("details");
      if (details) details.open = true; // a kept edit must be visible
    }
    var pane = screenEl.querySelector('[data-role="create-log"][data-op-id]');
    if (pane) createDraftOp = parseInt(pane.getAttribute("data-op-id"), 10) || 0;
  }

  // Restore only replays the view state the controls drive (source row,
  // pkm pin, chip pressed state, units count) — never the live presets:
  // the restored HIL checkbox is itself draft data and must not be reset
  // by applyHILPreset.
  function syncWizardDraftView(form) {
    var radio = repoSourceRadio();
    var repoRow = q(form, '[data-row="repo_url"]');
    if (radio && repoRow) {
      if (radio.checked) repoRow.removeAttribute("data-repo-only");
      else repoRow.setAttribute("data-repo-only", "1");
    }
    var agentSel = q(form, '[data-role="wizard-agent"]');
    var pinned = q(form, '[data-row="bundle"]');
    if (!agentSel || !pinned) return;
    if (agentSel.value === "pkm") { // pkm pins the set to base only
      pinned.setAttribute("data-pkm-pin", "1");
      var urow = q(form, '[data-row="toolchains"]');
      if (urow) urow.setAttribute("data-pkm-pin", "1");
    } else {
      pinned.removeAttribute("data-pkm-pin");
      var urow2 = q(form, '[data-row="toolchains"]');
      if (urow2) urow2.removeAttribute("data-pkm-pin");
    }
    syncBundleRow(form);
  }

  function applyDraftDerivations(form) {
    if (form.getAttribute("data-role") === "new-workspace-form") {
      syncWizardDraftView(form);
    }
    syncToolchainsRow(form); // the settings multi-select re-derives its pressed chip
    var kind = form.querySelector('select[name="kind"]');
    if (kind) { // VCS Host visibility follows the restored tracker kind
      var host = form.querySelector('[data-field="host"]');
      if (host) host.hidden = hostlessKind(kind.value);
    }
    // Typed confirmations arm a button only on an input event; a restored
    // draft must leave the Uninstall button in the same state.
    form.querySelectorAll("[data-arms]").forEach(function (input) {
      var btn = document.getElementById(input.getAttribute("data-arms"));
      if (!btn) return;
      var match = input.getAttribute("data-arms-match") || "uninstall";
      btn.disabled = input.value.trim().toLowerCase() !== match.toLowerCase();
    });
  }

  function dropDraft(key) {
    if (!key) return;
    delete drafts[key];
  }

  // A confirmed write clears the submitted form's draft (and the
  // draft a confirm-popup form was carrying), plus the subject's
  // dependent drafts when the subject itself was removed.
  function clearSavedDrafts(info) {
    dropDraft(info.key);
    dropDraft(info.clearKey);
    if (info.action === "remove" && info.orig) {
      dropDraft(info.prefix + "edit:" + info.orig);
      dropDraft(info.prefix + "provider-edit:" + info.orig);
    }
    if (info.post.indexOf("remove-from-list") >= 0 && info.ws) {
      var prefix = "ws-settings|" + info.ws + "|";
      Object.keys(drafts).forEach(function (k) {
        if (k.indexOf(prefix) === 0 || k === "proxy||allowlist:" + info.ws) dropDraft(k);
      });
    }
  }

  // The response header is read before the swap (htmx 2.x runs the
  // handler — beforeSwap/afterSwap — before htmx:afterRequest). The
  // clear must land between capture and restore, or the fresh form
  // would be refilled with the values just saved.
  function savedFromXhr(xhr) {
    if (!xhr) return null;
    for (var i = 0; i < draftRequests.length; i++) {
      var info = draftRequests[i];
      if (info.xhr !== xhr) continue;
      if (xhr.getResponseHeader("X-Oc-Draft-Clear") === "1") {
        info.saved = true;
        clearSavedDrafts(info);
      }
      return info;
    }
    return null;
  }

  document.body.addEventListener("htmx:beforeRequest", function (ev) {
    var elt = ev.target || (ev.detail && ev.detail.elt);
    var form = elt && elt.closest ? elt.closest("form") : null;
    if (!form) return;
    var prefix = draftPrefix(form);
    var formKey = form.getAttribute("data-draft-key");
    var submitKey = form.getAttribute("data-draft-submit-key");
    var post = form.getAttribute("hx-post") || "";
    var action = hiddenValue(form, "action");
    var orig = hiddenValue(form, "orig");
    if (!formKey && !submitKey && action !== "remove" &&
        post.indexOf("remove-from-list") < 0) return;
    draftRequests.push({
      xhr: ev.detail.xhr,
      key: formKey ? prefix + formKey : null,
      clearKey: submitKey ? prefix + submitKey : null,
      action: action,
      orig: orig,
      post: post,
      prefix: prefix,
      ws: prefix.split("|")[1] || "",
      saved: false
    });
  });

  document.body.addEventListener("htmx:afterRequest", function (ev) {
    var info = savedFromXhr(ev.detail.xhr);
    if (!info) return;
    setTimeout(function () {
      draftRequests = draftRequests.filter(function (r) { return r !== info; });
    }, 2000);
  });

  document.body.addEventListener("htmx:beforeSwap", function (ev) {
    captureDrafts();
    savedFromXhr(ev.detail && ev.detail.xhr); // clear between capture and restore
  });
  document.body.addEventListener("htmx:afterSwap", function () {
    draftRequests.forEach(function (info) {
      if (info.saved) clearSavedDrafts(info); // idempotent
    });
    draftRequests = draftRequests.filter(function (r) { return !r.saved; });
    restoreDrafts();
  });

  function loadScreen(name, spin) {
    var seq = ++screenSeq; // this load is newest — a later bump drops its swap
    captureDrafts();
    if (spin) { // slow discovery screens answer the wait visibly
      currentScreen = name;
      screenEl.innerHTML =
        '<div class="loading"><span class="spinner" aria-hidden="true"></span>Loading…</div>';
    }
    fetch(base + name, { referrerPolicy: "no-referrer" })
      .then(function (r) {
        // Never swap an error body in — a stale screen URL (the removed
        // workspace's settings) lands here via the SSE re-render and
        // would paint the stock "404 page not found" over the screen.
        if (!r.ok) throw new Error("http " + r.status);
        return r.text();
      })
      .then(function (html) {
        // A newer screen change (menu navigation, another loadScreen —
        // the SSE re-render, the error recovery) superseded this fetch
        // while it was in flight: drop the stale fragment, never paint
        // it over the screen the user moved to (the view jumped back
        // to the long-loading page while the menu kept the selected
        // entry).
        if (seq !== screenSeq) return;
        currentScreen = name;
        screenEl.innerHTML = html;
        restoreDrafts();
        restoreLog();
        refreshCounts(); // the count pills ride every screen load
        // htmx processes only its own swaps — a fragment landed through
        // raw innerHTML (the settings/config screens, SSE re-renders)
        // must be initialized explicitly or its hx-post forms submit
        // natively (full reload → back to the Open screen, §9).
        if (window.htmx) htmx.process(screenEl);
      })
      .catch(function () {
        // The registry name is the settings URL's identity — a removed
        // workspace's URL refuses with 404. Recover to the menu alias
        // (the MRU workspace jumps in preselected), never a dead end;
        // every other screen keeps its content (SSE shutdown covers a
        // dead server).
        if (currentNav === "set-ws" && name === settingsURL && name !== "workspace-settings") {
          settingsURL = "workspace-settings";
          loadScreen("workspace-settings");
        }
      });
  }

  // restoreLog re-fills the current log pane from streamed memory.
  function restoreLog() {
    var pane = screenEl.querySelector('[data-role="log"]');
    if (!pane) return;
    var op = parseInt(pane.getAttribute("data-op"), 10) || 0;
    if (!op) return;
    var lines = logLines[op] || [];
    pane.textContent = lines.join("\n");
    if (lines.length) pane.scrollTop = pane.scrollHeight;
  }

  // #159: confirm-gated HTMX actions carry data-confirm-popup + per-action
  // copy in data-confirm-* attributes — the htmx:confirm hook opens the
  // shared popup; the request issues only on OK.
  document.body.addEventListener("htmx:confirm", function (evt) {
    var elt = evt.detail.elt;
    if (!elt || !elt.hasAttribute || !elt.hasAttribute("data-confirm-popup")) return;
    evt.preventDefault();
    showConfirm(
      elt.getAttribute("data-confirm-title") || "Are you sure?",
      elt.getAttribute("data-confirm-question") || "",
      elt.getAttribute("data-confirm-label") || "Confirm",
      function () { evt.detail.issueRequest(true); },
      elt.hasAttribute("data-confirm-danger") // ADR-0046: danger confirms render a red OK
    );
  });

  // #159: typed confirmations arm their submit button (delegated, so it
  // survives fragment swaps): data-arms="<button id>" gates on the exact
  // data-arms-match text (default "uninstall").
  document.addEventListener("input", function (ev) {
    var input = ev.target.closest("[data-arms]");
    if (!input) return;
    var btn = document.getElementById(input.getAttribute("data-arms"));
    if (!btn) return;
    var match = input.getAttribute("data-arms-match") || "uninstall";
    btn.disabled = input.value.trim().toLowerCase() !== match.toLowerCase();
  });

  // --- shared confirm popup (ADR-0021 set): per-action copy, Cancel-safe ---
  var confirmEl = document.querySelector('[data-role="confirm"]');
  var confirmState = null;
  function showConfirm(title, body, okLabel, onOk, danger) {
    confirmState = onOk;
    confirmEl.querySelector('[data-role="confirm-title"]').textContent = title;
    confirmEl.querySelector('[data-role="confirm-body"]').textContent = body;
    var okBtn = confirmEl.querySelector('[data-role="confirm-ok"]');
    okBtn.textContent = okLabel;
    okBtn.className = danger ? "btn danger" : "btn primary";
    confirmEl.hidden = false;
    confirmEl.querySelector('[data-role="confirm-cancel"]').focus();
  }
  confirmEl.addEventListener("click", function (ev) {
    if (confirmState && ev.target.closest('[data-role="confirm-ok"]')) {
      var ok = confirmState;
      confirmState = null;
      confirmEl.hidden = true;
      ok();
    } else if (ev.target.closest('[data-role="confirm-cancel"]') || ev.target === confirmEl) {
      confirmState = null;
      confirmEl.hidden = true;
    }
  });

  // --- toasts ---
  var toastsEl = document.querySelector('[data-role="toasts"]');
  function toast(text, kind) {
    var el = document.createElement("div");
    el.className = "toast" + (kind ? " " + kind : "");
    el.textContent = text;
    toastsEl.appendChild(el);
    setTimeout(function () { el.remove(); }, 6000);
  }

  // --- container/image actions (#158): buttons carry data-action +
  // data-href (+ optional data-confirm / data-danger / data-tag).
  // Confirmed actions fire the POST only on confirm — the popup set
  // carried 1:1 (stop/delete container, build, delete image; the
  // deletes the danger ones). Confirms refuse while an op is
  // queued/running: the busy fragment comes back from the server and
  // swaps in like any other response.
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-action]");
    if (!btn || btn.disabled) return;
    ev.preventDefault();
    var href = btn.dataset.href;
    function go(form) {
      fetch(base + href, {
        method: "POST",
        body: form || null,
        headers: form ? { "Content-Type": "application/x-www-form-urlencoded" } : undefined,
        referrerPolicy: "no-referrer"
      })
        .then(function (r) { return r.text(); })
        .then(function (html) {
          screenEl.innerHTML = html;
          restoreLog();
          refreshCounts(); // stop/delete/build/delete-image move the counts
          if (window.htmx) htmx.process(screenEl); // raw innerHTML swap: re-init hx-*
          var refused = screenEl.querySelector('[data-toast]');
          if (refused) toast(refused.textContent, "warn");
        })
        .catch(function () { /* SSE shutdown covers a dead server */ });
    }
    if (btn.dataset.confirm) {
      showConfirm(
        btn.dataset.confirm,
        "",
        btn.dataset.danger !== undefined ? "Delete" : "Confirm",
        function () {
          go(tagParam(btn));
        }
      );
      return;
    }
    go(btn.dataset.form || tagParam(btn));
  });

  // The Containers screen's missing-set prompt (WP-6): Build later and
  // Go back both reload the plain screen — stay-stopped, the Images
  // hint rides the prompt note.
  screenEl.addEventListener("click", function (ev) {
    var btn = ev.target.closest('[data-act="containers-reload"]');
    if (!btn || btn.disabled) return;
    ev.preventDefault();
    loadScreen(screenPaths["set-containers"] || "containers");
  });

  // tagParam renders the images payload of a tagged screen button
  // (single-image build/delete); untagged buttons post bare. data-form
  // carries a custom form body (the Containers screen's Build now row).
  function tagParam(btn) {
    return btn.dataset.tag ? "tag=" + encodeURIComponent(btn.dataset.tag) : null;
  }

  // --- §12 update phases: footer banner + Update card render purely
  //     from the one SSE `update` event; the run streams its log into
  //     the pane under the card; there is no in-WebUI restart.
  var bannerEl = document.querySelector('[data-role="update-banner"]');
  var updateOp = null; // the running/last update op — the log pane's filter
  // #225: the version tags anchor to their GitHub release page — the
  // tag appended exactly as stored (no normalization), the link blind.
  // The SSE path builds markup, so the tag escapes first (no server
  // auto-escape here); only the tag links — markers stay outside.
  var RELEASE_BASE = "https://github.com/shredingerlabs/oc_sandbox/releases/tag/";
  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }
  function tagAnchor(tag) {
    return '<a href="' + RELEASE_BASE + escapeHtml(tag) + '" target="_blank" rel="noopener noreferrer">' + escapeHtml(tag) + "</a>";
  }
  // ADR-0046 channel helpers — the Go side's grammar mirrored for the
  // SSE render: a prerelease tag carries a "-" suffix after its numeric
  // base; "preNewer" orders two tags' segments (the exit-hatch verdict
  // stays honest about direction).
  function preSuffix(tag) {
    return /^v?\d+(\.\d+)*-/.test(tag || "");
  }
  function tagSegs(tag) {
    var m = /^v?(\d+(?:\.\d+)*)/.exec(tag || "");
    return m ? m[1].split(".").map(Number) : null;
  }
  function preNewer(a, b) {
    var x = tagSegs(a), y = tagSegs(b);
    if (!x || !y) return false;
    var n = Math.min(x.length, y.length); // shorter-as-older, the Go cmpSegments grammar
    for (var i = 0; i < n; i++) {
      if (x[i] !== y[i]) return x[i] > y[i];
    }
    return x.length > y.length;
  }
  function onUpdate(ev) {
    var st;
    try { st = JSON.parse(ev.data); } catch (e) { return; }
    if (st.op) updateOp = st.op;
    renderBanner(st);
    renderUpdateCard(st);
    if (st.phase === "applied") {
      toast("Update installed — restart oc-sandbox to apply.", "ok");
    } else if (st.phase === "failed") {
      toast("Update failed: " + (st.error || "see the log"), "warn");
    }
  }
  function renderBanner(st) {
    if (st.phase === "available") {
      bannerEl.textContent = "Update available: " + (st.latest || "");
      bannerEl.className = "banner";
      bannerEl.hidden = false;
    } else if (st.phase === "installing") {
      bannerEl.textContent = "Updating oc-sandbox…";
      bannerEl.className = "banner";
      bannerEl.hidden = false;
    } else if (st.phase === "failed") {
      bannerEl.textContent = "Update failed — see Settings → Update.";
      bannerEl.className = "banner danger";
      bannerEl.hidden = false;
    } else { // up-to-date / applied: the banner clears (§12)
      bannerEl.hidden = true;
    }
  }
  function renderUpdateCard(st) {
    var card = document.querySelector('[data-role="update-card"]');
    if (!card) return;
    var rowVerdict = card.querySelector('[data-role="update-verdict"]');
    var rowInstalled = card.querySelector('[data-role="update-installed"]');
    var rowLatest = card.querySelector('[data-role="update-latest"]');
    var rowPre = card.querySelector('[data-role="update-prerelease"]');
    var rowPreNote = card.querySelector('[data-role="update-pre-note"]');
    var rowError = card.querySelector('[data-role="update-error"]');
    var rowNote = card.querySelector('[data-role="update-note"]');
    var runBtn = card.querySelector('[data-role="update-run"]');
    var preBtn = card.querySelector('[data-role="update-run-prerelease"]');
    if (st.installed && rowInstalled) {
      if (st.installed === "unknown") rowInstalled.textContent = "Installed version: " + st.installed; // #225: the fallback links to nothing
      else rowInstalled.innerHTML = "Installed version: " + tagAnchor(st.installed);
    }
    if (st.latest && rowLatest && st.phase !== "installing") rowLatest.innerHTML = "Latest version: " + tagAnchor(st.latest);
    // ADR-0046: the prerelease tag rides the event only while the row
    // renders; the row marks current when installed is exactly it, and
    // the prerelease build note stays lit on any prerelease install.
    if (rowPre) {
      rowPre.hidden = !st.pre;
      if (st.pre) rowPre.innerHTML = "Latest prerelease: " + tagAnchor(st.pre) + (st.installed === st.pre ? " (current)" : "");
    }
    if (rowPreNote) rowPreNote.hidden = !preSuffix(st.installed);
    if (preBtn) {
      preBtn.hidden = !st.pre || st.installed === st.pre;
      if (st.phase === "installing") preBtn.setAttribute("disabled", "");
      else preBtn.removeAttribute("disabled");
    }
    var verdict = { "available": "Update available!", "up-to-date": "You are up to date.", "installing": "Updating…" }[st.phase] || "";
    if (st.phase === "available" && preSuffix(st.installed) && preNewer(st.installed, st.latest)) {
      verdict = "Update available! (downgrade to the latest stable release)";
    }
    if (rowVerdict) {
      rowVerdict.textContent = verdict;
      rowVerdict.dataset.phase = st.phase;
    }
    if (rowError) { // the failure stays visible until the next attempt
      if (st.phase === "failed") {
        rowError.textContent = "Update failed: " + (st.error || "");
        rowError.hidden = false;
      } else if (st.phase === "installing" || st.phase === "applied") {
        rowError.hidden = true; // the next attempt started / succeeded
      }
    }
    if (rowNote) rowNote.hidden = st.phase !== "applied";
    if (runBtn) {
      if (st.phase === "installing") runBtn.setAttribute("disabled", "");
      else runBtn.removeAttribute("disabled");
    }
  }

  // --- the update run behind the shared confirm popup (§12): the popup
  //     copy carries the keep-note; the POST answers at once, phases
  //     stream via /events ---
  document.addEventListener("click", function (ev) {
    var runBtn = ev.target.closest('[data-role="update-run"]');
    if (!runBtn || runBtn.hasAttribute("disabled")) return;
    ev.preventDefault();
    showConfirm(
      runBtn.dataset.confirmTitle || "Update oc-sandbox?",
      runBtn.dataset.confirmBody || "",
      "Update",
      function () {
        htmx.ajax("POST", base + "update/run", { target: '[data-role="update-card"]', swap: "outerHTML" });
      }
    );
  });

  // Stub screen (#152 foundation): one Standard row, one advanced-only
  // row (stored value survives the Standard view — presets, not
  // pinning), and the presets hint. Per-screen tickets (#153,
  // #155–#157) replace this with real rows driven by the Go matrix.
  function renderStub(nav) {
    screenEl.innerHTML =
      '<div class="stub">Screen "' + nav + '" arrives with its ticket.</div>' +
      '<div class="row"><span class="label">AI-Provider</span>(none)</div>' +
      '<div class="row" data-advanced-only><span class="label">Search mode</span>searxng</div>' +
      '<div class="row hint">presets, see Advanced</div>';
  }

  // --- SSE hub: one stream per tab, reconnect replay via line serial ---
  function connect() {
    var es = new EventSource(base + "events");
    // Crash path (§12): a hard crash pushes no shutdown — EventSource
    // reconnects on its own; a bounded watch swaps to the same
    // server-stopped screen the quit push renders once reconnects stay
    // dead. The watch bounds ONE continuous failure episode (armed at
    // the first error, open clears it) — and its expiry decides on
    // evidence, never on the deadline alone: a healthz probe runs, and
    // a transient outage — the laptop asleep over an inactive period,
    // or the wake race where an expired timer fires before the first
    // reconnect lands — finds the server alive and reopens a fresh
    // stream. Only a browser that is online yet cannot reach the server
    // it loaded from has lost its server and gets the stub (§12). While
    // the browser itself reports offline the verdict waits; the network
    // coming back lets the stream reconnect (open clears the watch) or
    // the next expiry re-probe decide.
    var downWatch = null;
    function showServerStopped() {
      es.close();
      screenEl.innerHTML =
        '<div class="stub">Server stopped — relaunch oc-sandbox.</div>'; // §12 screen stub
    }
    function checkDown() {
      downWatch = null;
      fetch(location.origin + "/healthz", { cache: "no-store" }).then(
        function (r) {
          if (r.ok) { es.close(); connect(); } // transient outage — recover, no stub
          else downWatch = setTimeout(checkDown, 15000);
        },
        function () {
          if (navigator.onLine) showServerStopped(); // online loopback refused — server gone
          else downWatch = setTimeout(checkDown, 15000); // browser offline (asleep) — wait
        }
      );
    }
    es.addEventListener("open", function () {
      if (downWatch) { clearTimeout(downWatch); downWatch = null; }
    });
    es.addEventListener("error", function () {
      if (!downWatch) downWatch = setTimeout(checkDown, 15000);
    });
    es.addEventListener("line", function (ev) { onLine(ev); });
    es.addEventListener("workspace", function (ev) {
      // reactive re-render (#158, spec §9): fresh rows/markers after
      // every op state change — the log pane re-fills from memory
      var d = null;
      try { d = JSON.parse(ev.data); } catch (e) {}
      if (d && d.op && d.op === createDraftOp) {
        // The create chain's terminal event: a done chain has a
        // workspace, so the wizard draft is spent; a failed chain
        // keeps it for the retry (the form re-enables).
        if (d.state === "done") dropDraft("ws-new||new-workspace");
        createDraftOp = 0;
      }
      if (d && d.state) onCreateWorkspace(d); // the create chain's terminal event (#156)
      else if (currentNav === "ws-open") renderWorkspaces(); // #153: reactive cards
      // An op ending anywhere publishes one of these — a settings
      // screen mid-edit must not be re-rendered under the cursor or
      // the typed token/host values die before Save (the VCS login
      // paste path died exactly here). While the form is dirty the
      // screen just holds: the user's own next action (submit, nav)
      // re-renders authoritatively, and a later publish catches up.
      else if (currentScreen && !screenDirty()) loadScreen(currentScreen);
    });
    es.addEventListener("update", function (ev) { onUpdate(ev); });
    es.addEventListener("shutdown", function () {
      if (downWatch) clearTimeout(downWatch);
      showServerStopped();
    });
    return es;
  }

  // Line events stream into the embedded log pane under the Update card
  // while the update op runs (spec §12) — keyed by the op ID the update
  // event carries. #158: build lines stream the same way into the image
  // screen's log pane, buffered in JS memory across re-renders.
  function onLine(ev) {
    var id = parseInt(ev.lastEventId, 10) || 0;
    var replayed = lastLineId > 0 && id > 0 && id <= lastLineId;
    if (id > lastLineId) lastLineId = id;
    var line;
    try { line = JSON.parse(ev.data); } catch (e) { return; }
    // buffered copy for the container/image log panes (#158); replayed
    // lines are already in memory, so they are not appended twice
    if (line.op && !replayed) {
      if (!logLines[line.op]) logLines[line.op] = [];
      logLines[line.op].push(line.text);
      var pane = screenEl.querySelector('[data-role="log"]');
      if (pane && (parseInt(pane.getAttribute("data-op"), 10) || 0) === line.op) {
        pane.textContent = logLines[line.op].join("\n");
        pane.scrollTop = pane.scrollHeight;
      }
      // the create chain streams into the log pane under the wizard (#156)
      // #153: the busy card's log streams by the same op id
      var opcard = document.querySelector('.card[data-op-id="' + line.op + '"]');
      if (opcard) {
        var oplog = opcard.querySelector("[data-oplog]");
        if (oplog) {
          oplog.hidden = false;
          oplog.textContent += line.text + "\n";
          oplog.scrollTop = oplog.scrollHeight;
        }
      }
      var cpane = document.querySelector('[data-role="create-log"][data-op-id="' + line.op + '"]');
      if (cpane) {
        var div = document.createElement("div");
        div.className = "logline";
        div.textContent = line.text;
        cpane.appendChild(div);
        cpane.scrollTop = cpane.scrollHeight;
      }
    }
    var card = document.querySelector('[data-role="update-card"]');
    var upane = card && card.querySelector('[data-role="update-log"]');
    if (upane && updateOp !== null && line.op === updateOp) {
      upane.hidden = false;
      upane.textContent += (upane.textContent ? "\n" : "") + line.text;
      upane.scrollTop = upane.scrollHeight;
    }
  }

  function stubEvent(kind, ev) {
    // The per-screen tickets consume these; the shell only holds the door.
    if (window.console && console.debug) console.debug("sse " + kind, ev.data);
  }

  // Open Workspace is the primary screen — load it at start (#153).
  var openBtn = document.querySelector('[data-nav="ws-open"]');
  if (openBtn) openBtn.classList.add("active");
  renderWorkspaces();

  connect();
})();
