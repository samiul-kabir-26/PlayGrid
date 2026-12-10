# Implementation status against the plan

This document maps the project plan to the current codebase so remaining work is explicit.

## Phase status

| Phase | Status | Notes |
|---|---|---|
| 0 — Game / Points Engine audit | **Games audited; Points Engine blocked** | `docs/GAME_AUDIT.md`. Six static bundles built, packaged and validated; Stealth Master is static but unpackaged; three games require their own backends. No Points Engine source was available. |
| 1 — Platform foundation | **Done** | Go service, chi, pgx, embedded migrations, config, JSON logs, auth/roles, catalogue, game metadata/lifecycle, health/readiness, OpenAPI. |
| 2 — Upload, versioning, runtime hosting | **Done (local disk)** | Private upload to temp, validation before storage, immutable versions and checksums, version history, iframe player, preview sessions, publish workflow, pilot game integrated. S3/CDN driver is still a `storage.Store` implementation away. |
| 3 — SDK, sessions, events | **Done** | SDK v1 + auto-adapter, launch-token hashing and verification, session lifecycle and expiry, postMessage handshake, event schema/sequence/payload validation, duplicate protection, play history. |
| 4 — Points Engine integration | **Done against a configurable adapter; real contract unconfirmed** | Constrained policy versions, transactional outbox, worker, idempotency keys, backoff/jitter, dead state, award status. A dev client is used when `POINTS_ENGINE_URL` is empty. |
| 5 — Admin workflow and remaining games | **Admin workflow done; games partially onboarded** | Registration, validation results, preview, policy editor, audit log, session/event/award explorer, catalogue search/categories/featured. Thief Puzzle, Save the Pets and Crowd Control are integrated (the latter two verified end-to-end through processed awards); audit defines the next order and required hooks. |
| 6 — Production hardening | **Partial** | Docker, graceful shutdown, timeouts, pooling, upload limits, CSP/sandbox, audit logs, unit + smoke + browser tests. Missing: Prometheus metrics, OpenTelemetry tracing, Redis/distributed rate limits, S3/CDN, load tests, backups/restore, alerting. |

## Deliberate deviations from the recommended stack

- **Built-in identity** instead of an existing auth service: no identity service was available. User IDs are isolated in the `users` table so an external identity can replace it later.
- **Vanilla HTML/CSS/JS admin and catalogue** instead of Next.js: keeps the MVP in one deployable service. The API is UI-agnostic.
- **Local disk storage** instead of S3 + CDN: the `Store` interface is in place; the local driver is production-shaped but not durable across hosts. Set `GAME_PUBLIC_BASE_URL` to move assets to a CDN path/origin.
- **Configurable Points Engine HTTP adapter** instead of a confirmed contract: field names and path are documented in `README.md` and isolated in `internal/pointsengine`.
- **Synchronous upload validation** instead of an asynchronous validation state machine: versions are created only after validation succeeds; invalid archives are rejected without being installed.
- **Process-local rate limits** instead of Redis: adequate for a single replica; the middleware marks where a shared limiter belongs.

## Plan decisions still open (§19)

1. Whether an existing authentication/identity service will replace the built-in accounts.
2. The real Points Engine endpoint, auth, idempotency and limit semantics.
3. Which gameplay moments earn points per game (completion, level, threshold).
4. Reward caps and which games can provide server-verifiable results.
5. Whether Doodle Jump, Fruit Ninja and Plappy Bird get approved backends or static rewrites.
6. Whether the admin UI stays in this service or moves to an existing panel.
7. Object storage and CDN provider.
8. Whether users see game-earned points only or their total Points Engine balance.

## Recommended next increments

1. Confirm the Points Engine contract and replace `DevClient` in deployment.
2. Add the Going Balls / Scooter Xtreme / Stealth Master SDK hooks and verify their awards end-to-end. (Save the Pets and Crowd Control are done.)
3. Add an S3-compatible `Store` and CDN serving path.
4. Add Prometheus metrics, tracing and outbox-backlog alerting.
5. Add integration tests for the outbox retry/dead paths and policy trigger limits.
