-- 0028_core_invitation_waves: invitation waves and the delivery of their emails (REQ-CUST-GOV-009,
-- REQ-CUST-COMM-010, REQ-TECH-DB-007; UJ-17.S14, S15, S16, E11). Every timestamp is an instant from
-- clock.Clock passed as a parameter (REQ-TECH-SYS-007).
--
-- A wave is what the office sends at once: from the invitations page or from the people list. Its
-- number counts the waves of the school; sent is how many invitations left with it (a fact of the
-- day, it does not change); groups names the groups they belonged to. resent_at is the last time its
-- open invitations were sent again.
CREATE TABLE invitation_waves (
    wave_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    number     integer     NOT NULL UNIQUE CHECK (number > 0),
    sent_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    sent_at    timestamptz NOT NULL,
    sent       integer     NOT NULL CHECK (sent >= 0),
    groups     text[]      NOT NULL CHECK (groups <@ ARRAY['STUDENTS', 'GUARDIANS', 'TEACHERS', 'STAFF']),
    resent_at  timestamptz
);

-- The wave that last invited an account: one row per account, moved by a later wave. sent_at is when
-- its link last left (a resend moves it); accepted_at when the invitation was accepted.
CREATE TABLE invitation_wave_members (
    user_id     uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    wave_id     uuid        NOT NULL REFERENCES invitation_waves (wave_id) ON DELETE CASCADE,
    sent_at     timestamptz NOT NULL,
    accepted_at timestamptz
);
CREATE INDEX invitation_wave_members_wave_idx ON invitation_wave_members (wave_id);

-- What became of the last invitation email of an account: SENT when the mail server took it,
-- REJECTED when it refused the address for good (a 5xx answer to RCPT TO, a hard bounce). No body,
-- no token and no address. Correcting the address deletes the row.
CREATE TABLE email_delivery_status (
    user_id    uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    status     text        NOT NULL CHECK (status IN ('SENT', 'REJECTED')),
    updated_at timestamptz NOT NULL
);
CREATE INDEX email_delivery_status_rejected_idx ON email_delivery_status (user_id) WHERE status = 'REJECTED';

-- The previous binary neither reads nor writes these tables; its invitations simply join no wave.
COMMENT ON TABLE invitation_waves IS 'retention: OPERATIONAL';
COMMENT ON TABLE invitation_wave_members IS 'retention: OPERATIONAL (goes with the account)';
COMMENT ON TABLE email_delivery_status IS 'retention: OPERATIONAL (goes with the account)';
