-- 0225_auth_former_session: the session a browser holds when somebody starts to sign in with Google or Microsoft (UJ-01.S6, AUTH-AND-SECURITY §2).
-- The provider sends the browser back from another site, so its strict cookies are missing then; a session of another person that was open
-- there is ended from this row. The previous binary leaves the column empty.

ALTER TABLE auth_oauth_states ADD COLUMN former_session_id uuid REFERENCES auth_sessions (session_id) ON DELETE SET NULL;
COMMENT ON COLUMN auth_oauth_states.former_session_id IS 'the session this browser held at the start; ended when somebody else signs in with the attempt';
