-- 0023_core_notifications: the notification list (REQ-CUST-COMM-005; DATA-MODEL §1, *Notifications &
-- calendar*; PROFILES §3, *Changes and who is informed*; UJ-17.S8, S18, S49, UJ-01.S11). One row per
-- recipient, written by core notify in the transaction of the change; the neutral email is a
-- background job of the same transaction. The text is rendered on the server when the list is read
-- (slice 1A.9); a row holds only the kind, its subject and the kind's parameters.

CREATE TABLE notifications (
    notification_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id         uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    created_at      timestamptz NOT NULL,
    -- The topic a person chooses how to be told about (slice 2E.3): people, epochs, …
    category        text        NOT NULL CHECK (category <> ''),
    -- What happened: core.coach_changed, core.guardian_flags, …
    kind            text        NOT NULL CHECK (kind <> ''),
    -- What it is about: a student (listed only while the reader may see her) or the own account.
    subject_kind    text        NOT NULL CHECK (subject_kind IN ('STUDENT', 'ACCOUNT')),
    subject_id      uuid        NOT NULL,
    -- The other record of the notice (the child of a guardian's link); no reference, like the audit trail.
    related_id      uuid,
    -- Who made the change; NULL for the school (an import, a job) or a deleted account.
    actor_user_id   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    -- The kind's parameters in Protobuf wire format (notify.Params: before, after, message).
    payload         bytea       NOT NULL,
    read_at         timestamptz
);
-- The list of one person, newest first.
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at DESC, notification_id DESC);

COMMENT ON TABLE notifications IS 'retention: OPERATIONAL';
