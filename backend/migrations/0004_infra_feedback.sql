-- 0004_infra_feedback: feedback on a test build (REQ-TECH-QA-011, ADR-25; DATA-MODEL §1 Infra).
-- Written only where feedback is on (SCHULKERN_ENV test or development); it survives the nightly
-- reset of the test instance (slice K10). The image is a file of the blob store (internal/core/blob),
-- named by its SHA-256; the row holds only that name.
-- Every timestamp is an instant from clock.Clock passed as a parameter (REQ-TECH-SYS-007).
CREATE TABLE feedback_items (
    feedback_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    -- The number a tester sees ("Feedback Nr. 27") and the export and the close route use.
    number       bigint      GENERATED ALWAYS AS IDENTITY UNIQUE,
    user_id      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    note         text        NOT NULL CHECK (note <> '' AND length(note) <= 4000),
    route        text        NOT NULL CHECK (length(route) <= 500),
    build        text        NOT NULL CHECK (length(build) <= 64),
    locale       text        NOT NULL CHECK (locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    viewport     text        NOT NULL CHECK (length(viewport) <= 32),
    image_sha256 text        CHECK (image_sha256 ~ '^[0-9a-f]{64}$'),
    image_type   text        CHECK (image_type IN ('image/png', 'image/jpeg', 'image/webp')),
    created_at   timestamptz NOT NULL,
    closed_at    timestamptz,
    closed_ref   text        CHECK (closed_ref ~ '^[0-9a-f]{7,40}$'),
    row_version  bigint      NOT NULL DEFAULT 1,
    CHECK ((image_sha256 IS NULL) = (image_type IS NULL)),
    CHECK ((closed_at IS NULL) = (closed_ref IS NULL))
);
CREATE INDEX feedback_items_user_id_idx ON feedback_items (user_id, number DESC);
CREATE INDEX feedback_items_open_idx ON feedback_items (number) WHERE closed_at IS NULL;

COMMENT ON TABLE feedback_items IS 'retention: OPERATIONAL (test instance only; deleted with its sender, kept through the nightly reset)';
