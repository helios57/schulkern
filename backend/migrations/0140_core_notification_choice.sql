-- 0140_core_notification_choice: how a person wants to be told by email, per topic (slice 2E.3; REQ-CUST-COMM-011; UJ-11.S10,
-- E10). The portal entry always comes at once and live; only the email follows the choice: IMMEDIATE (the neutral email of the
-- notice at once, the default without a row), DAILY (one summary at 18:00 Europe/Zurich with everything collected since the
-- last one) or PORTAL (no email). A topic is the category of a notice (notifications.category): "people" is core's and cannot
-- be muted; an enabled feature adds its own ("epochs"). The notice itself remembers what became of its email in mail_state:
-- IMMEDIATE and PORTAL are settled when it is written, DAILY waits for the summary, SENT is a notice the summary has carried.
-- The previous binary neither reads nor writes either: its notices stay IMMEDIATE.
CREATE TABLE notification_preferences (
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    category   text        NOT NULL CHECK (category <> ''),
    choice     text        NOT NULL CHECK (choice IN ('IMMEDIATE', 'DAILY', 'PORTAL')),
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (user_id, category)
);

COMMENT ON TABLE notification_preferences IS 'retention: OPERATIONAL (a person''s own choice per topic; no notice content)';

ALTER TABLE notifications
    ADD COLUMN mail_state text NOT NULL DEFAULT 'IMMEDIATE' CHECK (mail_state IN ('IMMEDIATE', 'DAILY', 'PORTAL', 'SENT'));

-- The notices a summary still has to carry, per person.
CREATE INDEX notifications_digest_idx ON notifications (user_id, created_at) WHERE mail_state = 'DAILY';
