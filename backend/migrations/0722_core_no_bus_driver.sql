-- 0722_core_no_bus_driver: the role of the bus driver is gone with the pages of the school bus (issue 586). Its bit 64 stays free. Whoever holds other
-- roles keeps them; whoever held this one alone is locked, because no other right follows from it.
UPDATE users SET roles = roles - 64 WHERE roles & 64 <> 0 AND roles <> 64;
DELETE FROM auth_sessions s USING users u WHERE u.user_id = s.user_id AND u.roles = 64;
UPDATE users SET status = 'LOCKED' WHERE roles = 64;
UPDATE api_keys SET roles = roles - 64 WHERE roles & 64 <> 0 AND roles <> 64;
DELETE FROM api_keys WHERE roles = 64;
DELETE FROM auth_ws_tickets WHERE roles & 64 <> 0;
DELETE FROM role_terms WHERE role = 64;
ALTER TABLE role_terms DROP CONSTRAINT role_terms_role_check, ADD CONSTRAINT role_terms_role_check CHECK (role IN (4, 8, 16, 32, 128, 256, 512));
DELETE FROM role_names WHERE role = 'BUS_DRIVER';
ALTER TABLE role_names DROP CONSTRAINT role_names_role_check,
    ADD CONSTRAINT role_names_role_check CHECK (role IN ('TEACHER', 'SECRETARY', 'KITCHEN_STAFF', 'CARE_STAFF', 'FINANCE_ADMIN', 'SCHOOL_ADMIN', 'DPO_AUDITOR'));
