-- 0472_logins_who_has_left: who has left the school is asked of core attending.At alone (issue #499; REQ-CUST-GOV-072, -061), which counts nobody as gone
-- before the new school year is settled. logins_gone_from (0396) decided it on its own and is read by the previous binary only; it stays until no binary
-- that can be rolled back to reads it. Nothing else changes.

COMMENT ON FUNCTION logins_gone_from(uuid) IS 'only for the binary before 0472: who has left is asked of core attending.At';
COMMENT ON TABLE student_logins IS 'retention: LOGINS (30 days after the child left, core attending.At)';
COMMENT ON TABLE student_login_values IS 'retention: LOGINS (30 days after the child left, core attending.At)';
