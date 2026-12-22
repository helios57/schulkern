-- 0176_core_device_pairings: shared tablets that show one view without a personal sign-in (slice 3A.5; REQ-CUST-GOV-020,
-- REQ-TECH-SEC-002, ADR-18; UJ-11.S6, E6, E26, E27). A device is no account and shares no table with the sessions of people, so nothing
-- that reads a person's session can ever find one. The previous binary neither reads nor writes these tables and the new column.
CREATE TABLE device_pairings (
    device_id          uuid        PRIMARY KEY DEFAULT uuidv7(),
    name               text        NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    scope              text        NOT NULL CHECK (scope ~ '^[a-z_]+(:[0-9a-f-]{36})?$'),
    paired_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    paired_at          timestamptz NOT NULL,
    -- The last refresh: after the school's days without one the pairing is over.
    last_seen_at       timestamptz NOT NULL,
    -- The device's session: the hashes of its two tokens, derived like a person's (internal/core/auth).
    refresh_hash       bytea       NOT NULL UNIQUE,
    session_hash       bytea       UNIQUE,
    session_expires_at timestamptz,
    generation         integer     NOT NULL DEFAULT 0,
    -- The tablet's own look (protobuf Appearance) and language.
    appearance         bytea,
    locale             text        NOT NULL DEFAULT 'de-CH',
    appearance_version bigint      NOT NULL DEFAULT 0
);
COMMENT ON TABLE device_pairings IS 'retention: OPERATIONAL (deleted when revoked, or after the school''s days without use)';

-- The code a tablet shows, valid 10 minutes and used once. Only hashes are stored: of the code, and of the token in the tablet's cookie
-- that becomes its refresh token.
CREATE TABLE device_codes (
    code_hash    bytea       PRIMARY KEY,
    refresh_hash bytea       NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL
);
CREATE INDEX device_codes_expires_at_idx ON device_codes (expires_at);
COMMENT ON TABLE device_codes IS 'retention: OPERATIONAL (deleted when used or expired)';

-- The single-use tickets of the devices' sockets (as auth_ws_tickets for people).
CREATE TABLE device_tickets (
    ticket_hash bytea       PRIMARY KEY,
    device_id   uuid        NOT NULL REFERENCES device_pairings (device_id) ON DELETE CASCADE,
    expires_at  timestamptz NOT NULL
);
CREATE INDEX device_tickets_device_idx ON device_tickets (device_id);
CREATE INDEX device_tickets_expires_at_idx ON device_tickets (expires_at);
COMMENT ON TABLE device_tickets IS 'retention: OPERATIONAL (deleted when redeemed, when expired and with their device)';

ALTER TABLE school_settings ADD COLUMN device_days integer NOT NULL DEFAULT 90 CHECK (device_days BETWEEN 1 AND 365);
