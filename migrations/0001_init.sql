CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT NOT NULL UNIQUE,
    display_name  TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL DEFAULT 'USER'
                  CHECK (role IN ('USER','SUPER_ADMIN','GAME_ADMIN','GAME_REVIEWER','ANALYST')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE game_categories (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL UNIQUE,
    sort_order INT NOT NULL DEFAULT 0,
    status     TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','HIDDEN'))
);

CREATE TABLE games (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name                TEXT NOT NULL,
    slug                TEXT NOT NULL UNIQUE,
    short_description   TEXT NOT NULL DEFAULT '',
    description         TEXT NOT NULL DEFAULT '',
    category_id         UUID REFERENCES game_categories(id),
    thumbnail_url       TEXT NOT NULL DEFAULT '',
    developer           TEXT NOT NULL DEFAULT '',
    age_rating          TEXT NOT NULL DEFAULT '',
    orientation         TEXT NOT NULL DEFAULT 'either'
                        CHECK (orientation IN ('portrait','landscape','either')),
    instructions        TEXT NOT NULL DEFAULT '',
    estimated_play_duration TEXT NOT NULL DEFAULT '',
    tags                TEXT[] NOT NULL DEFAULT '{}',
    status              TEXT NOT NULL DEFAULT 'DRAFT'
                        CHECK (status IN ('DRAFT','UPLOADED','VALIDATING','REJECTED',
                                          'CONFIGURATION','REVIEW','PUBLISHED',
                                          'UNPUBLISHED','ARCHIVED')),
    is_featured         BOOLEAN NOT NULL DEFAULT false,
    sort_order          INT NOT NULL DEFAULT 0,
    active_version_id   UUID,
    created_by          UUID REFERENCES users(id),
    published_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE game_versions (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    game_id        UUID NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    version        TEXT NOT NULL,
    manifest_json  JSONB NOT NULL DEFAULT '{}'::jsonb,
    storage_prefix TEXT NOT NULL,
    entry_path     TEXT NOT NULL,
    checksum       TEXT NOT NULL,
    size_bytes     BIGINT NOT NULL DEFAULT 0,
    status         TEXT NOT NULL DEFAULT 'UPLOADED'
                   CHECK (status IN ('UPLOADED','VALIDATING','READY','REJECTED')),
    validation_errors JSONB NOT NULL DEFAULT '[]'::jsonb,
    sdk_version    TEXT NOT NULL DEFAULT '',
    created_by     UUID REFERENCES users(id),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (game_id, version)
);

ALTER TABLE games
    ADD CONSTRAINT games_active_version_fk
    FOREIGN KEY (active_version_id) REFERENCES game_versions(id);

CREATE TABLE game_points_policies (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    game_id            UUID NOT NULL REFERENCES games(id) ON DELETE CASCADE,
    game_version_id    UUID REFERENCES game_versions(id),
    version            INT NOT NULL,
    enabled            BOOLEAN NOT NULL DEFAULT false,
    configuration_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    status             TEXT NOT NULL DEFAULT 'DRAFT'
                       CHECK (status IN ('DRAFT','ACTIVE','SUPERSEDED')),
    created_by         UUID REFERENCES users(id),
    approved_by        UUID REFERENCES users(id),
    effective_at       TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (game_id, version)
);

CREATE TABLE game_sessions (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id),
    game_id             UUID NOT NULL REFERENCES games(id),
    game_version_id     UUID NOT NULL REFERENCES game_versions(id),
    points_policy_id    UUID REFERENCES game_points_policies(id),
    launch_token_hash   TEXT NOT NULL,
    status              TEXT NOT NULL DEFAULT 'ACTIVE'
                        CHECK (status IN ('ACTIVE','COMPLETED','EXPIRED','ABANDONED')),
    started_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at            TIMESTAMPTZ,
    expires_at          TIMESTAMPTZ NOT NULL,
    last_event_sequence INT NOT NULL DEFAULT 0,
    event_count         INT NOT NULL DEFAULT 0,
    max_events          INT NOT NULL DEFAULT 500,
    metadata_json       JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX game_sessions_user_idx ON game_sessions (user_id, started_at DESC);
CREATE INDEX game_sessions_game_idx ON game_sessions (game_id, started_at DESC);

CREATE TABLE game_events (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id        UUID NOT NULL REFERENCES game_sessions(id) ON DELETE CASCADE,
    client_event_id   UUID NOT NULL,
    event_type        TEXT NOT NULL,
    sequence          INT NOT NULL,
    payload_json      JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at       TIMESTAMPTZ NOT NULL,
    received_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    validation_status TEXT NOT NULL DEFAULT 'ACCEPTED'
                      CHECK (validation_status IN ('ACCEPTED','REJECTED')),
    rejection_reason  TEXT,
    UNIQUE (session_id, client_event_id),
    UNIQUE (session_id, sequence)
);

CREATE INDEX game_events_session_idx ON game_events (session_id, sequence);

CREATE TABLE points_award_outbox (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    game_event_id           UUID NOT NULL UNIQUE REFERENCES game_events(id) ON DELETE CASCADE,
    session_id              UUID NOT NULL REFERENCES game_sessions(id) ON DELETE CASCADE,
    user_id                 UUID NOT NULL REFERENCES users(id),
    game_id                 UUID NOT NULL REFERENCES games(id),
    event_type              TEXT NOT NULL,
    points_action           TEXT NOT NULL,
    idempotency_key         TEXT NOT NULL UNIQUE,
    status                  TEXT NOT NULL DEFAULT 'PENDING'
                            CHECK (status IN ('PENDING','PROCESSING','PROCESSED','FAILED','DEAD')),
    attempt_count           INT NOT NULL DEFAULT 0,
    next_attempt_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error              TEXT,
    points_engine_reference TEXT,
    processed_at            TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX points_award_outbox_due_idx ON points_award_outbox (status, next_attempt_at);
CREATE INDEX points_award_outbox_session_idx ON points_award_outbox (session_id);

CREATE TABLE admin_audit_logs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id UUID REFERENCES users(id),
    action        TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id   TEXT NOT NULL,
    before_json   JSONB,
    after_json    JSONB,
    ip_address    TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX admin_audit_logs_resource_idx ON admin_audit_logs (resource_type, resource_id, created_at DESC);
