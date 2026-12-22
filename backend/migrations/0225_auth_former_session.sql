-- 0225_auth_former_session: one browser has one session (UJ-01.S6, AUTH-AND-SECURITY §2). Two sign-ins learn only later what the browser held:
-- with Google or Microsoft the browser comes back from another site, so its strict cookies are missing, and a sign-in that still owes its
-- second factor leaves the person's full session alone until the code is right. The previous binary leaves both columns empty.

ALTER TABLE auth_oauth_states ADD COLUMN former_session_id uuid REFERENCES auth_sessions (session_id) ON DELETE SET NULL;
COMMENT ON COLUMN auth_oauth_states.former_session_id IS 'the session this browser held at the start: renewed or ended when somebody signs in with the attempt';
ALTER TABLE auth_sessions ADD COLUMN former_session_id uuid REFERENCES auth_sessions (session_id) ON DELETE SET NULL;
COMMENT ON COLUMN auth_sessions.former_session_id IS 'the full session of the same person this browser held; renewed with this one once its second factor is given';
