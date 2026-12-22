-- 0303_core_push: Web Push (core, slice 8A.5; REQ-CUST-COMM-012, REQ-TECH-RPC-009; UJ-04.S11, E6; ADR-12).

-- The pair of keys the server signs its pushes with (RFC 8292), made when the first device asks for it. private_key is sealed with
-- internal/crypto like a TOTP secret, AAD push_key_id:push_key. A device that subscribed knows the public key, so the pair never changes.
CREATE TABLE push_keys (
    push_key_id        uuid        PRIMARY KEY,
    the_only_one       boolean     NOT NULL DEFAULT true UNIQUE CHECK (the_only_one),
    private_key_sealed bytea       NOT NULL CHECK (octet_length(private_key_sealed) > 14),
    public_key         bytea       NOT NULL CHECK (octet_length(public_key) = 65),
    created_at         timestamptz NOT NULL
);
COMMENT ON TABLE push_keys IS 'retention: NONE (no personal data)';

-- One device that gets pushes, on the session it was last used in. Whatever deletes the session (signing out here or everywhere, a revoked device,
-- a new password, a lock, an exit, somebody else who signs in) deletes the subscription. A session that only ran out stays for it, so the pushes
-- go on until seen_at, the last start of the app on this device, is 90 days ago. refused_at: the push service takes nothing for it any more; the
-- switch says so.
CREATE TABLE push_subscriptions (
    subscription_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    session_id      uuid        NOT NULL UNIQUE REFERENCES auth_sessions (session_id) ON DELETE CASCADE,
    endpoint        text        NOT NULL UNIQUE CHECK (char_length(endpoint) <= 1000),
    p256dh          bytea       NOT NULL CHECK (octet_length(p256dh) = 65),
    auth            bytea       NOT NULL CHECK (octet_length(auth) = 16),
    created_at      timestamptz NOT NULL,
    seen_at         timestamptz NOT NULL,
    refused_at      timestamptz
);
COMMENT ON TABLE push_subscriptions IS 'retention: OPERATIONAL (deleted with its session, when the push service no longer knows it, and 90 days after the last visit)';
