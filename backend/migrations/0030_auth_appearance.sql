-- 0030_auth_appearance: each person's appearance, next to the language users.preferred_locale
-- already holds (REQ-CUST-GOV-023, REQ-CUST-COMM-010; UJ-11.S8, S13, E9; FRONTEND-AND-UX §3).
--
-- users.appearance is the Protobuf schulkern.core.v1.Appearance (scheme, contrast, text size); NULL
-- means the person never chose: device, normal, 100. appearance_version counts the changes of the
-- appearance and the language, so a client drops a live change that is older than what it holds.
-- auth_sessions.demo_appearance is the choice of a demo session (schulkern.account.v1.AppearanceChanged):
-- the demo visitors share a persona's account, so one visitor's choice stays with her session. The
-- previous binary neither reads nor writes the new columns.
ALTER TABLE users
    ADD COLUMN appearance         bytea,
    ADD COLUMN appearance_version bigint NOT NULL DEFAULT 0 CHECK (appearance_version >= 0);

ALTER TABLE auth_sessions
    ADD COLUMN demo_appearance bytea;
