/**
 * Optional lifecycle adapter for games that do not call the SDK themselves.
 *
 * It reports readiness, first interaction and page exit. It does NOT guess a
 * score, level or completion result: games that award points must report those
 * explicitly through PlatformGameSDK.
 */
(function (global) {
  "use strict";
  if (!global.PlatformGameSDK || global.platformGame) return;

  var game = new global.PlatformGameSDK();
  global.platformGame = game;
  var started = false;

  function startOnce() {
    if (started) return;
    started = true;
    game.start({ source: "auto-adapter" });
  }

  game.onReady(function () {
    if (global.document) {
      global.document.addEventListener("pointerdown", startOnce, { once: true, passive: true });
      global.document.addEventListener("keydown", startOnce, { once: true });
      global.document.addEventListener("visibilitychange", function () {
        if (global.document.hidden && started) game.pause({ source: "auto-adapter" });
        else if (started) game.resume({ source: "auto-adapter" });
      });
      global.addEventListener("pagehide", function () {
        if (started) game.exit();
      });
    }
  });
})(window);
