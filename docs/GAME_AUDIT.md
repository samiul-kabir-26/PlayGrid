# Phase 0 — Game and Integration Audit

Date: 7 December 2026

This audit covers the ten supplied game directories. It records what each game actually is, whether it can be hosted as a static browser bundle, how it exposes results, and what is required before it can earn points. The platform repositories and game sources were not modified.

## Method

- Inspected `package.json`, build tooling, entry HTML, server directories and source hooks.
- Built the five buildable, non-server games in isolated temp copies (their own `node_modules`, no changes to source).
- Packaged six static candidates with `scripts/package-game.sh` and validated every ZIP with `cmd/bundlecheck`, which uses the same rules as upload.
- Ran the complete browser flow for Thief Puzzle and for the instrumented Save the Pets build, including session creation, SDK handshake, event ingestion and award processing.
- The existing Points Engine API is not present in this workspace, so its contract could not be audited.

## Compatibility matrix

| Game | Stack / build | Static browser bundle? | Result hooks found | Point-ready now? | Platform treatment |
|---|---|---|---|---|---|
| Thief Puzzle | Plain ES modules, no build step | **Yes** — relative paths, self-contained | `winLevel()` → `recordCompletion(progress, levelId, timeMs)`; no score | Lifecycle yes; level event needs small hook | **Pilot — verified** |
| Save the Pet | Vite + TypeScript | **Yes** — builds with `base: "./"` | `completeLevel()` with `sim.stars`, `sim.inkUsed`; `failLevel()` | **Instrumented and verified end-to-end** | Static + instrument |
| Crowd Control | Vite + TypeScript + Three.js | **Yes** — builds with `base: "./"` | `UIManager.showResult(victory, survivors, multiplier, coinsEarned)` | **Instrumented and verified end-to-end** | Static + instrument |
| Going Balls | Vite + JavaScript + Three.js + cannon-es | **Yes** — builds with `base: "./"` | Win modal receives collected, multiplier, bonus, total | Needs calls on level completion | Static + instrument |
| Scooter Xtreme | Vite + Three.js (default base `/`) | **Yes after `--base=./`** | Finish line (`finished`, `finishZ`), coins, crashes | Needs calls on finish/crash | Static + rebuild + instrument |
| Stealth Master | Plain JS/Canvas, no build, no dist | **Yes** — package entry + `js/` + styles | Level completion array, mission start/end | Needs calls on mission complete | Static + instrument |
| Pizza Inc | Vite + TypeScript + Three.js (default base `/`) | **Yes after `--base=./`** | Continuous idle simulation: cash, customers, offline earnings; no discrete run end | **No** — no reliable completion event | Defer until a reward moment is defined |
| Doodle Jump | Vite client + Express/SQLite backend, auth, uploads, leaderboards, sessions | **No** — client calls `/api/v1/*` on its own server | Rich: sessions, events, score, leaderboards already in client | Only through its backend contract | Requires approved game backend adapter |
| Fruit Ninja | Static public frontend + Express/SQLite backend, auth, uploads, themes, leaderboards, sessions | **No** — API-dependent | Sessions/events/score already in client | Only through its backend contract | Requires approved game backend adapter |
| Plappy Bird (`Flappy Bird` in plan) | Static frontend + Express/SQLite backend, uploads, leaderboard | **No** — API-dependent | API-driven scores; server required | Only through its backend contract | Requires approved game backend adapter |

Classification per the plan: seven **Static HTML5 / JavaScript with build step**, three **Game requiring a backend**, none currently **incompatible**. Stealth Master is static but not yet packaged; Pizza Inc is static but not reward-ready.

## Bundle verification

The platform's packager produced these six ZIPs and `cmd/bundlecheck` accepted all of them:

| Bundle | Size (zip) | Files | Uncompressed | Entry |
|---|---:|---:|---:|---|
| `crowd-control.zip` | 147 KB | 7 | 564,305 B | `index.html` |
| `going-balls.zip` | 167 KB | 6 | 649,760 B | `index.html` |
| `pizza-inc.zip` | 140 KB | 6 | 554,956 B | `index.html` |
| `save-the-pet.zip` | 19 KB | 6 | 57,084 B | `index.html` |
| `scooter-xtreme.zip` | 155 KB | 6 | 602,257 B | `index.html` |
| `thief-puzzle.zip` | 52 KB | 18 | 185,876 B | `index.html` |

Build verification:

- `Crowd Control/Crowd-Control`: `npm run build` → 560 KB dist, already relative.
- `Going Balls/Going-Balls`: `npm run build` → 640 KB dist, already relative.
- `Save the pet`: `npm run build` → 60 KB dist, already relative.
- `Pizza Inc`: `npx vite build --base=./` → 548 KB dist, relative after rebuild.
- `Scooter Xtreme`: `npx vite build --base=./` → 596 KB dist, relative after rebuild.
- `Thief Puzzle`: existing `dist/` used, packaged and validated.
- `Stealth Master`: no build needed; audit only, not yet packaged.
- Server-backed games were not turned into static bundles.

Thief Puzzle, Save the Pets and Crowd Control were run end-to-end in a browser (headless Chrome): game rendered, SDK connected, events accepted by the API, awards processed, and the admin console rendered the game's versions and policy. Save the Pets and Crowd Control were played to a real level win behind a `level_completed` policy.

## Findings per game

### Thief Puzzle — selected pilot

- `package.json` has no runtime dependencies; `scripts/build.js` copies source into `dist/`.
- Entry uses relative paths (`styles.css`, `src/main.js`), so it works under `/game-assets/<game>/<version>/`.
- Completion path: `Thief Puzzle/src/game.js` → `winLevel()` and `recordCompletion()` in `storage.js`. It knows `levelId` and elapsed time.
- No score/leaderboard backend.
- Packaging injects `game-sdk.js` and the auto-adapter. The auto-adapter currently reports only lifecycle; a small source hook is still needed before `level_completed` can be rewarded.

### Save the Pet — instrumented and verified

- Vite + TypeScript, no backend, relative build output.
- `src/main.ts` calls `completeLevel()` / `failLevel()`; `src/platform.ts` bridges to the injected `window.platformGame` and no-ops when the game runs standalone.
- `completeLevel()` emits `level_completed` with `{ level, score, stars, inkUsed, durationSeconds }` (`score` is the star rating, 1–3). Clearing the final level also emits `game_completed` with the run's total stars and ends the session.
- `failLevel()` emits `game_failed` with `{ level, reason, stars }` as a plain event, not an SDK failure: the player can retry, and ending the session on every failed attempt would drop the rest of the run.
- Session start/pause/exit stay with the packaged auto-adapter, so `game_start` is not sent twice.
- Verified: `npm run build` → 60 KB dist; packaged as `save-the-pets.zip` (6 files, 57,753 B uncompressed) and accepted by `cmd/bundlecheck`; uploaded, published with a `level_completed` policy, played in headless Chrome to a level win; the API recorded `level_completed` `{level:1, score:3, stars:3, inkUsed:120, durationSeconds:10}` and returned a `PROCESSED` award.

### Crowd Control — instrumented and verified

- Vite + TypeScript + Three.js, no backend, relative build output.
- `GameApp.finishLevel(victory)` is the single result point; it calls `UIManager.showResult(victory, survivors, multiplier, coinsEarned)` after computing rewards.
- `src/platform/PlatformBridge.ts` bridges to the injected `window.platformGame` and no-ops when the game runs standalone.
- Victory emits `level_completed` with `{ level, score, coinsEarned, survivors, multiplier, durationSeconds }` (`score` is the coins earned on the run). Defeat emits `game_failed` with `{ level, coinsEarned, durationSeconds }` as a plain event, so a retry does not end the session.
- Levels are endless and there is no run-wide completion moment, so no `game_completed` is emitted.
- Session start/pause/exit stay with the packaged auto-adapter, so `game_start` is not sent twice.
- Verified: `npm run build` (dist 547 KB) and 14 tests pass; packaged as `crowd-control.zip` (7 files, 564,305 B uncompressed) and accepted by `cmd/bundlecheck`; uploaded, published with a `level_completed` policy, played in headless Chrome to a level win; the API recorded `level_completed` `{level:1, score:1805, coinsEarned:1805, survivors:125, multiplier:5, durationSeconds:19}` and the `MINI_GAME_LEVEL` award reached `PROCESSED`.

### Going Balls

- Vite + JavaScript + Three.js + cannon-es, no backend.
- The win modal already receives collected, multiplier, bonus and total. Hook the level-complete handler to emit a score event.
- Relative build output; no rebase needed.

### Scooter Xtreme

- Vite + Three.js; default Vite base requires `--base=./`.
- Run completion is represented by `finished` / `finishZ`; coins and crashes exist in `save.js` / `racer.js`.
- Emit completion at the finish and failure on crash if that is the configured reward moment.

### Stealth Master

- Plain JS/Canvas with `index.html`, `js/`, `styles.css`; no build and no dist.
- `js/game.js` maintains `completed`, mission start and end states.
- Packaging must include only the runtime files (not `tests/`); then add SDK calls at mission completion.

### Pizza Inc

- Vite + TypeScript + Three.js, no backend.
- It is a continuous idle/restaurant simulation (`cash`, customers, offline earnings), not a run-based game. There is no game-over or completion point today.
- **Do not enable score rewards** until the product defines what a rewarded moment is (e.g. a daily shift close). Lifecycle telemetry is still possible.

### Doodle Jump

- Client is prebuilt in `dist/` and calls `/api/v1/config`, `/players/identify`, `/sessions`, `/sessions/:id/events`, `/sessions/:id/end`, and leaderboards.
- The Express server owns SQLite, auth, uploads, moderation and leaderboards. It cannot be dropped behind the static bundle route.
- Options: (a) treat it as an approved game backend with a service-to-service adapter into the platform, or (b) extract the scoring logic into a rewritten static client. Both are post-MVP work.

### Fruit Ninja

- `public/game` is static-looking but depends on its Express API for identity, config/theme, sessions, events, leaderboards and uploads.
- Same backend-adapter decision as Doodle Jump.

### Plappy Bird

- Frontend and admin are static, but the game uses its Express API for scores/uploads/leaderboards.
- Requires the same backend decision. Do not run arbitrary game servers inside the platform API.

## Recommended onboarding order

1. **Thief Puzzle** — already published and verified end-to-end.
2. **Save the Pet** — instrumented, packaged and verified end-to-end.
3. **Crowd Control** — instrumented, packaged and verified end-to-end.
4. **Going Balls** — rich win totals already present.
5. **Scooter Xtreme** — finish-line instrumentation and rebase.
6. **Stealth Master** — plain static bundle plus completion hook.
7. **Pizza Inc** — needs a product decision on the rewarded moment.
8. **Doodle Jump / Fruit Ninja / Plappy Bird** — only after a backend adapter or client rewrite; keep them out of points until then.

For each instrumented game, use the existing standard events:

- `game_start` on run start
- `level_completed` with `{ level, score, durationSeconds }`
- `game_completed` / `game_failed` on run end
- no client-supplied points or policy IDs

## Open audit item

The Points Engine contract from §8.6 remains unconfirmed because no Points Engine source or API documentation exists in this workspace. The platform adapter intentionally isolates that contract in `internal/pointsengine`; production integration must wait for the real endpoint, auth scheme, idempotency behaviour and limit semantics.
