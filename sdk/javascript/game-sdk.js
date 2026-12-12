/**
 * Platform Game SDK, integration version 1.
 *
 * The SDK never talks to the network directly and never receives a launch
 * token or Points Engine credentials. It exchanges messages with the platform
 * player page, which owns the authenticated session and forwards validated
 * gameplay events to the API.
 *
 *   const game = new PlatformGameSDK();
 *   game.onReady(() => game.start());
 *   game.submitScore({ score: 1200, level: 4 });
 *   game.end({ result: "completed", score: 1200 });
 */
(function (global) {
  "use strict";

  var MAX_PAYLOAD_BYTES = 16 * 1024;
  var HANDSHAKE_RETRY_MS = 400;
  var HANDSHAKE_TIMEOUT_MS = 30000;

  try {
    void global.localStorage;
  } catch (e) {
    var memStorage = Object.create(null);
    try {
      Object.defineProperty(global, "localStorage", {
        configurable: true,
        value: {
          getItem: function (k) { return Object.prototype.hasOwnProperty.call(memStorage, String(k)) ? memStorage[String(k)] : null; },
          setItem: function (k, v) { memStorage[String(k)] = String(v); },
          removeItem: function (k) { delete memStorage[String(k)]; },
          clear: function () { memStorage = Object.create(null); },
          key: function (i) { var keys = Object.keys(memStorage); return i >= 0 && i < keys.length ? keys[i] : null; },
          get length() { return Object.keys(memStorage).length; }
        }
      });
    } catch (e2) { /* ignore if non-configurable */ }
  }

  function uuid() {
    if (global.crypto && typeof global.crypto.randomUUID === "function") {
      return global.crypto.randomUUID();
    }
    var bytes = new Uint8Array(16);
    if (global.crypto && global.crypto.getRandomValues) {
      global.crypto.getRandomValues(bytes);
    } else {
      for (var i = 0; i < 16; i++) bytes[i] = Math.floor(Math.random() * 256);
    }
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    var hex = Array.prototype.map.call(bytes, function (b) {
      return ("0" + b.toString(16)).slice(-2);
    }).join("");
    return hex.slice(0, 8) + "-" + hex.slice(8, 12) + "-" + hex.slice(12, 16) +
      "-" + hex.slice(16, 20) + "-" + hex.slice(20);
  }

  function byteLength(value) {
    try {
      return new TextEncoder().encode(JSON.stringify(value)).length;
    } catch (e) {
      return Infinity;
    }
  }

  function PlatformGameSDK(options) {
    this.options = options || {};
    this.session = null;
    this.sequence = 0;
    this._parentOrigin = null;
    this._initResolvers = [];
    this._readyCallbacks = [];
    this._eventCallbacks = [];
    this._errorCallbacks = [];
    this._buffer = [];
    this._ended = false;

    var self = this;
    this._onMessage = function (event) {
      if (event.source !== global.parent) return;
      var data = event.data;
      if (!data || typeof data !== "object") return;
      if (data.type === "platform:init") {
        if (!data.payload || typeof data.payload.sessionId !== "string") return;
        if (self._parentOrigin && self._parentOrigin !== event.origin) return;
        self._parentOrigin = event.origin;
        self.session = data.payload;
        self._flushInit();
        self._post({ type: "platform:lifecycle", action: "ready" });
        return;
      }
      if (self._parentOrigin && event.origin !== self._parentOrigin) return;
      if (data.type === "platform:event-result") {
        self._eventCallbacks.forEach(function (cb) { cb(data.payload); });
      } else if (data.type === "platform:error") {
        self._errorCallbacks.forEach(function (cb) { cb(data.payload); });
      } else if (data.type === "platform:end-session") {
        self._ended = true;
      }
    };
    global.addEventListener("message", this._onMessage);
    this._announce();
  }

  PlatformGameSDK.prototype._announce = function () {
    var self = this;
    var started = Date.now();
    var attempt = function () {
      if (self.session || Date.now() - started > HANDSHAKE_TIMEOUT_MS) return;
      self._post({ type: "platform:sdk-ready", sdkVersion: "1" });
      global.setTimeout(attempt, HANDSHAKE_RETRY_MS);
    };
    attempt();
  };

  PlatformGameSDK.prototype._post = function (message) {
    if (global.parent === global) return;
    var target = this._parentOrigin || "*";
    global.parent.postMessage(message, target);
  };

  PlatformGameSDK.prototype._flushInit = function () {
    var self = this;
    this._initResolvers.splice(0).forEach(function (resolve) { resolve(self.session); });
    this._readyCallbacks.splice(0).forEach(function (cb) {
      try { cb(self.session); } catch (e) { self._reportInternal(e); }
    });
    var buffered = this._buffer.splice(0);
    buffered.forEach(function (envelope) { self._send(envelope); });
  };

  PlatformGameSDK.prototype._reportInternal = function (err) {
    if (global.console && console.error) console.error("[PlatformSDK]", err);
  };

  PlatformGameSDK.prototype.onInit = function (cb) {
    if (typeof cb !== "function") return this;
    if (this.session) cb(this.session); else this._initResolvers.push(cb);
    return this;
  };

  PlatformGameSDK.prototype.onReady = function (cb) {
    if (typeof cb !== "function") return this;
    if (this.session) cb(this.session); else this._readyCallbacks.push(cb);
    return this;
  };

  PlatformGameSDK.prototype.whenReady = function () {
    var self = this;
    if (this.session) return Promise.resolve(this.session);
    return new Promise(function (resolve) { self._onInit(function (s) { resolve(s); }); });
  };

  PlatformGameSDK.prototype.onEventResult = function (cb) {
    if (typeof cb === "function") this._eventCallbacks.push(cb);
    return this;
  };

  PlatformGameSDK.prototype.onError = function (cb) {
    if (typeof cb === "function") this._errorCallbacks.push(cb);
    return this;
  };

  PlatformGameSDK.prototype._event = function (eventType, payload) {
    if (this._ended && eventType !== "game_exit") return null;
    var body = payload && typeof payload === "object" ? payload : {};
    if (byteLength(body) > MAX_PAYLOAD_BYTES) {
      this._reportInternal("event payload exceeds 16 KiB and was not sent: " + eventType);
      return null;
    }
    var envelope = {
      eventId: uuid(),
      eventType: eventType,
      occurredAt: new Date().toISOString(),
      sequence: ++this.sequence,
      payload: body
    };
    if (this.session) this._send(envelope);
    else if (this._buffer.length < 100) this._buffer.push(envelope);
    return envelope;
  };

  PlatformGameSDK.prototype._send = function (envelope) {
    this._post({ type: "platform:event", payload: envelope });
  };

  PlatformGameSDK.prototype.start = function (payload) {
    this._post({ type: "platform:lifecycle", action: "start" });
    return this._event("game_start", payload);
  };

  PlatformGameSDK.prototype.submitScore = function (data) {
    return this._event("score_submitted", data || {});
  };

  PlatformGameSDK.prototype.levelCompleted = function (data) {
    return this._event("level_completed", data || {});
  };

  PlatformGameSDK.prototype.complete = function (data) {
    var envelope = this._event("game_completed", data || {});
    this._post({ type: "platform:lifecycle", action: "end", data: data || {} });
    this._ended = true;
    return envelope;
  };

  PlatformGameSDK.prototype.end = function (data) {
    var info = data || {};
    if (info.result === "failed") {
      return this.fail(info);
    }
    return this.complete(info);
  };

  PlatformGameSDK.prototype.fail = function (data) {
    var envelope = this._event("game_failed", data || {});
    this._post({ type: "platform:lifecycle", action: "end", data: data || {} });
    this._ended = true;
    return envelope;
  };

  PlatformGameSDK.prototype.pause = function (data) {
    this._post({ type: "platform:lifecycle", action: "pause" });
    return this._event("game_pause", data || {});
  };

  PlatformGameSDK.prototype.resume = function (data) {
    this._post({ type: "platform:lifecycle", action: "resume" });
    return this._event("game_resume", data || {});
  };

  PlatformGameSDK.prototype.emit = function (eventType, payload) {
    if (typeof eventType !== "string" || !eventType) {
      throw new Error("emit(eventType, payload) requires an event type");
    }
    return this._event(eventType, payload);
  };

  PlatformGameSDK.prototype.reportError = function (message) {
    return this._event("game_error", { message: String(message || "unknown error").slice(0, 500) });
  };

  PlatformGameSDK.prototype.exit = function () {
    var envelope = this._event("game_exit", {});
    this._post({ type: "platform:lifecycle", action: "exit" });
    this._ended = true;
    return envelope;
  };

  PlatformGameSDK.prototype.destroy = function () {
    global.removeEventListener("message", this._onMessage);
  };

  global.PlatformGameSDK = PlatformGameSDK;
})(window);
