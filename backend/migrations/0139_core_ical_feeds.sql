-- 0139_core_ical_feeds: the calendar subscriptions (slice 2E.2; REQ-CUST-COMM-009, REQ-TECH-SEC-004; UJ-15.S19, UJ-16.S14,
-- UJ-11.S11). One row per person and kind: a student's own feed, a guardian's family feed, a teacher's feed. Only the
-- SHA-256 of the secret in the subscription URL is stored; renewing replaces the hash, so the old URL is unknown at once.
-- The table is core's (ADR-24) and knows no feature: what a feed holds comes from the CalendarSource of the enabled
-- features at every fetch. The previous binary neither reads nor writes it.
CREATE TABLE ical_feeds (
    feed_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('STUDENT', 'FAMILY', 'TEACHER')),
    token_hash bytea       NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    created_at timestamptz NOT NULL,
    renewed_at timestamptz,
    UNIQUE (user_id, kind)
);

COMMENT ON TABLE ical_feeds IS 'retention: OPERATIONAL (the calendar subscriptions of a person: kind and the SHA-256 of the secret of the URL; no calendar content)';
