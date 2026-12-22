-- Slice 6A.3 (REQ-TECH-OPS-007, REQ-TECH-SEC-001): the secret of a new authenticator app while the old one, which the operator gave up, is still owed: only the first right
-- code puts it in the place of the old one. Sealed like secret. The previous binary neither reads nor writes it.
ALTER TABLE auth_totp ADD COLUMN next_secret bytea;
