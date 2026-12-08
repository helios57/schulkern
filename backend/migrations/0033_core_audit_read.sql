-- 0033_core_audit_read: reading the administrative audit trail (slice 1B.3; REQ-CUST-GOV-015,
-- REQ-TECH-DB-010; UJ-17.S25, E12) and the app role's rights on it.
--
-- The trail is filtered by period, by the person who acted and by action, newest first, and paged
-- by its key (at, entry_id): the index of 0020 serves the period, this one the person.
CREATE INDEX admin_audit_log_actor_idx ON admin_audit_log (actor_user_id, at DESC, entry_id DESC);

-- The app role writes the trail by INSERT only (REQ-TECH-DB-010, UJ-17.E12). It owns the table,
-- because it runs the migrations; an owner may give up its own rights, and PostgreSQL then checks
-- them like anyone else's: UPDATE, DELETE and TRUNCATE are refused with "permission denied" before
-- the triggers of 0020 and 0029 are reached. It keeps SELECT (the trail is read) and INSERT.
-- The retention purge of before and after (DATA-MODEL §6) arrives with the retention job, which
-- grants itself the column right it needs in its own migration.
--
-- A demo instance's database (a row in demo_seed, 0007) keeps TRUNCATE: `schulkern demo-reset`
-- empties the trail every night, also with the previous binary, so this migration stays compatible
-- with it; the trigger of 0029 lets TRUNCATE through only there. A school's database never has
-- the row. On a test database the migrations run as the superuser, who is not checked at all.
REVOKE UPDATE, DELETE, REFERENCES, TRIGGER ON admin_audit_log FROM CURRENT_USER;
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM demo_seed) THEN
        REVOKE TRUNCATE ON admin_audit_log FROM CURRENT_USER;
    END IF;
END $$;
