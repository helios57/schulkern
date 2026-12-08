-- 0042_auth_account: account security (REQ-CUST-GOV-012, REQ-TECH-SEC-010, REQ-TECH-SEC-011;
-- AUTH-AND-SECURITY §2, §4; UJ-11.S1, S9, S12, S2, E12, S16). Every timestamp is an instant from
-- clock.Clock passed as a parameter (REQ-TECH-SYS-007).
--
-- The session list shows each session's device and browser family (REQ-TECH-SEC-010). They are
-- derived from the User-Agent when the session opens and stored as a code each, never the header
-- itself; the page names them in the reader's language. '' means not recognised. The previous
-- binary does not write them, so its sessions keep the default.
ALTER TABLE auth_sessions
    ADD COLUMN device  text NOT NULL DEFAULT '' CHECK (device IN ('', 'IPHONE', 'IPAD', 'ANDROID_PHONE',
                                                                 'ANDROID_TABLET', 'MAC', 'WINDOWS', 'LINUX')),
    ADD COLUMN browser text NOT NULL DEFAULT '' CHECK (browser IN ('', 'SAFARI', 'CHROME', 'FIREFOX', 'EDGE'));

-- A recovery link (`schulkern recover-admin`, UJ-11.S16): a single-use email token like the
-- sign-in link, valid 15 minutes. The previous binary reads only MAGIC_LINK tokens and ignores it.
ALTER TABLE auth_email_tokens DROP CONSTRAINT auth_email_tokens_kind_check;
ALTER TABLE auth_email_tokens ADD CONSTRAINT auth_email_tokens_kind_check CHECK (kind IN ('MAGIC_LINK', 'RECOVERY'));
