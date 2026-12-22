-- Slice 6A.3 (REQ-TECH-OPS-007): the field keys the server started with last, so `schulkern rotate-keys` and a restore can tell whether the running server knows
-- them. The number and a short check value of each, never a key. position 1 seals. The previous binary neither reads nor writes it.
CREATE TABLE field_keys_in_use (
    version     integer     PRIMARY KEY CHECK (version BETWEEN 1 AND 65535),
    check_value text        NOT NULL CHECK (check_value ~ '^[0-9a-f]{8}$'),
    position    integer     NOT NULL UNIQUE CHECK (position > 0),
    started_at  timestamptz NOT NULL
);
COMMENT ON TABLE field_keys_in_use IS 'retention: NONE (no personal data)';
