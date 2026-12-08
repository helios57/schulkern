-- 0029_core_audit_truncate_guard: TRUNCATE cannot empty the administrative audit trail
-- (REQ-CUST-GOV-015; UJ-13.S6). The row trigger of 0020 refuses UPDATE and DELETE, but TRUNCATE
-- fires no row trigger. This statement trigger refuses it unless the database is a demo instance's
-- own (a row in demo_seed, 0007): `schulkern demo-reset` writes that row first and then starts the
-- trail afresh. A database initialised with `schulkern init` never has the row.
--
-- The previous binary never truncates the table outside a demo reset, so it works with this schema.
-- The number lies below 0030 on purpose: the runner applies every file it has not recorded.
CREATE FUNCTION admin_audit_log_no_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM demo_seed) THEN
        RETURN NULL;
    END IF;
    RAISE EXCEPTION 'admin_audit_log is append-only' USING ERRCODE = 'insufficient_privilege';
END $$;
CREATE TRIGGER admin_audit_log_no_truncate BEFORE TRUNCATE ON admin_audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION admin_audit_log_no_truncate();
