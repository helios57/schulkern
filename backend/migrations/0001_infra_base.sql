-- 0001_infra_base: migration bookkeeping, commit-ordered outbox, job queue, command idempotency.
-- REQ-TECH-DB-003, REQ-TECH-DB-004, REQ-TECH-DB-009; REALTIME-AND-TRANSPORT §2; PROTO-CONTRACTS §2.
-- Every timestamp is an instant from clock.Clock passed as a parameter; no column defaults to the
-- database clock (REQ-TECH-SYS-007). The one stated exception: a primary key may default to
-- uuidv7(), which embeds the instant of its creation. An ID is not business time; nothing reads a
-- time out of it. The time gate (ci/check-now.mjs) allows exactly that form.

-- Written by the migration runner (internal/migrate) after each file.
CREATE TABLE schema_migrations (
    version    integer     PRIMARY KEY,
    name       text        NOT NULL,
    checksum   text        NOT NULL,
    applied_at timestamptz NOT NULL
);

-- Outbox for live updates. Rows are inserted in the business transaction with published_seq NULL;
-- the single-leader relay stamps published_seq in commit order. Never read in IDENTITY order.
CREATE TABLE domain_events (
    event_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    created_at    timestamptz NOT NULL,
    published_seq bigint,
    scopes        text[]      NOT NULL,
    type          text        NOT NULL,
    entity_id     uuid        NOT NULL,
    row_version   bigint      NOT NULL,
    payload       bytea       NOT NULL
);
CREATE UNIQUE INDEX domain_events_published_seq_key ON domain_events (published_seq) WHERE published_seq IS NOT NULL;
CREATE INDEX domain_events_unpublished_idx ON domain_events (created_at, event_id) WHERE published_seq IS NULL;

-- Exactly one row: the last published_seq handed out by the relay.
CREATE TABLE outbox_cursor (
    id       boolean PRIMARY KEY DEFAULT true CHECK (id),
    last_seq bigint  NOT NULL
);
INSERT INTO outbox_cursor (last_seq) VALUES (0);

-- Job queue (FOR UPDATE SKIP LOCKED). A job belongs to core or to one feature; jobs of a disabled
-- feature stay queued. last_error holds an error class, never names, bodies or reasons.
CREATE TABLE background_jobs (
    job_id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    feature         text        NOT NULL,
    kind            text        NOT NULL,
    payload         bytea       NOT NULL,
    idempotency_key text        UNIQUE,
    status          text        NOT NULL CHECK (status IN ('QUEUED', 'RUNNING', 'DONE', 'DEAD')),
    attempts        integer     NOT NULL DEFAULT 0,
    run_at          timestamptz NOT NULL,
    created_at      timestamptz NOT NULL,
    locked_at       timestamptz,
    finished_at     timestamptz,
    last_error      text
);
CREATE INDEX background_jobs_due_idx ON background_jobs (run_at) WHERE status = 'QUEUED';

-- One row per committed mutating command, written in the command's own transaction, so a retry
-- with the same idempotency_key returns the stored response (ADR-23: a response with warnings or
-- STEP_UP_REQUIRED writes nothing).
CREATE TABLE processed_commands (
    idempotency_key uuid        PRIMARY KEY,
    user_id         uuid        NOT NULL,
    method          text        NOT NULL,
    response        bytea       NOT NULL,
    created_at      timestamptz NOT NULL
);
CREATE INDEX processed_commands_created_at_idx ON processed_commands (created_at);
