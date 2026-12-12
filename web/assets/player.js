(function () {
  "use strict";
  var API = window.PlatformAPI;
  var isPreview = document.body.getAttribute("data-page") === "preview";

  var els = {};
  var state = {
    sessionId: "",
    launchToken: "",
    gameUrl: "",
    gameOrigin: "",
    sdkVersion: "1",
    opaqueOrigin: false,
    iframe: null,
    chain: Promise.resolve(),
    events: 0,
    awards: 0,
    ended: false,
    startedAt: 0,
    timer: null,
    initSent: false
  };

  function byId(id) { return document.getElementById(id); }

  function setStatus(text, kind) {
    var el = byId("stageStatus");
    el.textContent = text || "";
    el.className = "status-text" + (kind ? " " + kind : "");
  }

  function overlay(text, isError) {
    var el = byId("overlay");
    el.classList.remove("hidden");
    el.innerHTML = '<div><p style="max-width:420px;margin:0 auto">' + API.esc(text) + "</p>" +
      (isError ? '<p style="margin-top:1rem"><a class="btn small" href="/">Back to catalogue</a></p>' : "") + "</div>";
    if (!isError && state.iframe) el.classList.add("hidden");
  }

  function hideOverlay() { byId("overlay").classList.add("hidden"); }

  function fillGameInfo(game, version) {
    byId("gameTitle").textContent = game.name;
    if (byId("minimizedTitle")) byId("minimizedTitle").textContent = game.name;
    if (byId("crumbGame")) byId("crumbGame").textContent = game.name;
    document.title = game.name + " — PlayGrid";
    byId("gameDesc").textContent = game.shortDescription || game.description || "No description provided.";
    if (game.instructions) {
      byId("gameInstructions").textContent = game.instructions;
      byId("instructionsWrap").hidden = false;
    }
    byId("orientation").textContent = game.orientation || "either";
    byId("gameVersion").textContent = version && version.version ? version.version : "—";
    var stage = byId("stage");
    stage.classList.toggle("portrait", game.orientation === "portrait");
    if (byId("adminLink") && ["SUPER_ADMIN", "GAME_ADMIN", "GAME_REVIEWER", "ANALYST"].indexOf((API.user() || {}).role) >= 0) {
      byId("adminLink").hidden = false;
    }
  }

  async function createSession(slug) {
    var created = await API.request("/game-sessions", {
      method: "POST",
      body: { gameSlug: slug }
    });
    return created;
  }

  async function createPreview(gameId) {
    return API.request("/admin/games/" + encodeURIComponent(gameId) + "/preview-sessions", {
      method: "POST",
      body: {}
    });
  }

  async function boot() {
    if (!API.token()) {
      window.location.replace(API.loginUrl(window.location.pathname + window.location.search));
      return;
    }
    try {
      var created;
      if (isPreview) {
        var gameId = new URLSearchParams(window.location.search).get("gameId");
        if (!gameId) throw new Error("Missing gameId for preview.");
        var game = await API.request("/admin/games/" + encodeURIComponent(gameId));
        created = await createPreview(gameId);
        fillGameInfo(game, created.version);
        byId("endBtn").textContent = "End preview";
      } else {
        var parts = window.location.pathname.split("/");
        var slug = decodeURIComponent(parts[parts.length - 1] || "");
        if (!slug) throw new Error("No game specified.");
        var detail = await API.request("/games/" + encodeURIComponent(slug), { auth: false });
        created = await createSession(slug);
        fillGameInfo(detail.game, created.version || detail.version);
        byId("endBtn").textContent = "End session";
      }

      state.sessionId = created.session.id;
      state.launchToken = created.launchToken;
      state.gameUrl = created.gameUrl;
      state.gameOrigin = new URL(created.gameUrl, window.location.href).origin;
      state.sdkVersion = created.sdkVersion || "1";
      state.startedAt = Date.now();

      byId("sessionId").textContent = state.sessionId.slice(0, 8) + "…";
      byId("sessionStatus").textContent = "Active";
      byId("endBtn").disabled = false;
      startTimer();
      await mountGame();
    } catch (e) {
      overlay(e.message || "Could not start the game session.", true);
      setStatus(e.message || "Could not start the session.", "bad");
      if (e.status === 401) {
        window.location.replace(API.loginUrl(window.location.pathname + window.location.search));
      }
    }
  }

  function startTimer() {
    state.timer = setInterval(function () {
      var seconds = Math.floor((Date.now() - state.startedAt) / 1000);
      byId("elapsed").textContent = Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0");
    }, 1000);
  }

  async function mountGame() {
    var config = {};
    try { config = await API.config(); } catch (e) { /* defaults */ }
    var sandbox = config.iframeSandbox || "allow-scripts allow-pointer-lock allow-downloads";
    // Without allow-same-origin the frame has an opaque origin: postMessage
    // reads its origin as "null" and messages must be sent with target "*".
    // The source check on the iframe window remains the authenticity boundary.
    state.opaqueOrigin = sandbox.indexOf("allow-same-origin") < 0;

    var iframe = document.createElement("iframe");
    iframe.setAttribute("sandbox", sandbox);
    iframe.setAttribute("allow", "fullscreen; pointer-lock");
    iframe.setAttribute("title", "Game");
    iframe.setAttribute("referrerpolicy", "no-referrer");
    state.iframe = iframe;
    overlay("Loading the game…");
    iframe.src = state.gameUrl;
    byId("stage").appendChild(iframe);
    window.addEventListener("message", onMessage);
    setStatus("Waiting for the game to connect to the Platform SDK…");

    setTimeout(function () {
      if (!state.initSent && !state.ended) {
        setStatus("This game has not loaded the Platform Game SDK yet. If it is a packaged build, check that game-sdk.js was injected into its entry HTML.", "bad");
      }
    }, 9000);
  }

  function frameTargetOrigin() {
    return state.opaqueOrigin ? "*" : state.gameOrigin;
  }

  function onMessage(event) {
    if (!state.iframe || event.source !== state.iframe.contentWindow) return;
    if (!state.opaqueOrigin && event.origin !== state.gameOrigin) return;
    if (state.opaqueOrigin && event.origin !== "null" && event.origin !== state.gameOrigin) return;
    var data = event.data;
    if (!data || typeof data !== "object") return;

    if (data.type === "platform:sdk-ready") {
      state.initSent = true;
      hideOverlay();
      state.iframe.contentWindow.postMessage({
        type: "platform:init",
        payload: {
          sessionId: state.sessionId,
          gameId: state.gameUrl.split("/").slice(-3, -2)[0] || "",
          sdkVersion: state.sdkVersion,
          apiBase: window.location.origin,
          preview: isPreview
        }
      }, frameTargetOrigin());
      setStatus("Game connected. Play on — eligible events are validated and queued for the Points Engine.", "ok");
      return;
    }

    if (data.type === "platform:event" && data.payload) {
      forwardEvent(data.payload);
      return;
    }

    if (data.type === "platform:lifecycle") {
      if (data.action === "start") setStatus("Game started.", "ok");
      if (data.action === "end" || data.action === "exit") endSession(false);
    }
  }

  function validEnvelope(env) {
    return env && typeof env.eventId === "string" && typeof env.eventType === "string" &&
      typeof env.sequence === "number" && env.sequence > 0;
  }

  function forwardEvent(envelope) {
    if (state.ended || !validEnvelope(envelope)) return;
    state.chain = state.chain.then(async function () {
      var res = await API.request("/game-sessions/" + state.sessionId + "/events", {
        method: "POST",
        body: {
          eventId: envelope.eventId,
          eventType: envelope.eventType,
          occurredAt: envelope.occurredAt,
          sequence: envelope.sequence,
          payload: envelope.payload || {}
        },
        launchToken: state.launchToken
      });
      state.events += 1;
      byId("eventCount").textContent = String(state.events);
      if (res.award) {
        state.awards += 1;
        byId("awardCount").textContent = String(state.awards);
      }
      if (state.iframe) {
        state.iframe.contentWindow.postMessage({
          type: "platform:event-result",
          payload: { eventId: envelope.eventId, accepted: true, duplicate: !!res.duplicate, awardQueued: !!res.award }
        }, frameTargetOrigin());
      }
    }).catch(function (err) {
      setStatus("Event could not be accepted: " + err.message, "bad");
      if (state.iframe) {
        state.iframe.contentWindow.postMessage({
          type: "platform:error",
          payload: { eventId: envelope.eventId, message: err.message }
        }, frameTargetOrigin());
      }
    });
  }

  async function endSession(manual) {
    if (state.ended) return;
    state.ended = true;
    byId("endBtn").disabled = true;
    setStatus("Flushing events and closing the session…");
    try {
      await state.chain;
      var session = await API.request("/game-sessions/" + state.sessionId + "/complete", { method: "POST", body: {} });
      byId("sessionStatus").textContent = session.status;
      if (state.iframe) {
        state.iframe.contentWindow.postMessage({ type: "platform:end-session" }, frameTargetOrigin());
      }
      setStatus(manual ? "Session ended. Checking award status…" : "Session complete. Checking award status…", "ok");
      pollAwards();
    } catch (e) {
      byId("endBtn").disabled = false;
      state.ended = false;
      setStatus("Could not end the session: " + e.message, "bad");
    }
  }

  async function pollAwards() {
    var attempts = 0;
    var poll = async function () {
      attempts += 1;
      try {
        var data = await API.request("/game-sessions/" + state.sessionId + "/awards");
        renderAwards(data.items || []);
        var pending = (data.items || []).some(function (a) {
          return a.status === "PENDING" || a.status === "PROCESSING";
        });
        if (pending && attempts < 6) setTimeout(poll, 1500);
      } catch (e) {
        if (attempts < 3) setTimeout(poll, 1500);
      }
    };
    setTimeout(poll, 700);
  }

  function renderAwards(items) {
    var list = byId("awardList");
    if (!items.length) {
      list.innerHTML = "<li><span>No points awarded for this session.</span></li>";
      return;
    }
    list.innerHTML = items.map(function (a) {
      return "<li><span>" + API.esc(a.pointsAction) + "</span><span>" + API.badge(a.status) + "</span></li>";
    }).join("");
    var anyProcessed = items.some(function (a) { return a.status === "PROCESSED"; });
    if (anyProcessed) setStatus("Points result received from the Points Engine.", "ok");
  }

  function setupStageControls() {
    var stage = byId("stage");
    var layout = byId("playerLayout");
    var wideBtn = byId("wideBtn");
    var minBtn = byId("minimizeBtn");
    var fsBtn = byId("fullscreenBtn");
    var stageMinBtn = byId("stageMinimizeBtn");
    var stageExitFsBtn = byId("stageExitFsBtn");
    var restoreBtn = byId("restoreBtn");
    var minimizedFsBtn = byId("minimizedFsBtn");

    function fullscreenEl() {
      return document.fullscreenElement || document.webkitFullscreenElement || null;
    }

    function isFullscreen() {
      return fullscreenEl() === stage || stage.classList.contains("is-expanded");
    }

    function syncButtons() {
      var fs = isFullscreen();
      var min = stage.classList.contains("is-minimized");
      var wide = layout && layout.classList.contains("wide-mode");
      if (fsBtn) fsBtn.textContent = fs ? "Exit fullscreen" : "Fullscreen";
      if (minBtn) minBtn.textContent = min ? "Restore" : "Minimize";
      if (wideBtn) wideBtn.textContent = wide ? "Default view" : "Wide view";
    }

    async function exitFullscreen() {
      stage.classList.remove("is-expanded");
      if (fullscreenEl() === stage) {
        var exitFn = document.exitFullscreen || document.webkitExitFullscreen;
        if (exitFn) {
          try { await exitFn.call(document); } catch (e) { /* ignore */ }
        }
      }
      syncButtons();
    }

    async function enterFullscreen() {
      stage.classList.remove("is-minimized");
      var reqFn = stage.requestFullscreen || stage.webkitRequestFullscreen;
      if (reqFn) {
        try {
          await reqFn.call(stage);
          syncButtons();
          return;
        } catch (e) { /* fallback to CSS expanded overlay */ }
      }
      stage.classList.add("is-expanded");
      syncButtons();
    }

    function toggleFullscreen() {
      if (isFullscreen()) exitFullscreen();
      else enterFullscreen();
    }

    async function setMinimized(minimized) {
      if (minimized && isFullscreen()) {
        await exitFullscreen();
      }
      stage.classList.toggle("is-minimized", minimized);
      syncButtons();
    }

    if (wideBtn && layout) {
      wideBtn.addEventListener("click", function () {
        if (stage.classList.contains("is-minimized")) {
          stage.classList.remove("is-minimized");
        }
        layout.classList.toggle("wide-mode");
        syncButtons();
      });
    }
    if (minBtn) {
      minBtn.addEventListener("click", function () {
        setMinimized(!stage.classList.contains("is-minimized"));
      });
    }
    if (stageMinBtn) {
      stageMinBtn.addEventListener("click", function () { setMinimized(true); });
    }
    if (restoreBtn) {
      restoreBtn.addEventListener("click", function () { setMinimized(false); });
    }
    if (fsBtn) fsBtn.addEventListener("click", toggleFullscreen);
    if (stageExitFsBtn) stageExitFsBtn.addEventListener("click", exitFullscreen);
    if (minimizedFsBtn) minimizedFsBtn.addEventListener("click", enterFullscreen);

    document.addEventListener("fullscreenchange", syncButtons);
    document.addEventListener("webkitfullscreenchange", syncButtons);
    document.addEventListener("keydown", function (e) {
      if (e.key === "Escape" && stage.classList.contains("is-expanded")) {
        exitFullscreen();
      }
    });
    syncButtons();
  }

  byId("endBtn").addEventListener("click", function () { endSession(true); });
  window.addEventListener("pagehide", function () {
    if (!state.ended && state.sessionId) {
      fetch("/api/v1/game-sessions/" + state.sessionId + "/complete", {
        method: "POST",
        keepalive: true,
        headers: { "Authorization": "Bearer " + API.token() }
      });
    }
  });

  setupStageControls();
  boot();
})();
