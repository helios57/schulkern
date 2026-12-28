-- 0681_epochs_no_priority: the lottery alone decides who gets a place of a limited offering (issue 581; REQ-CUST-ACAD-009).
DROP FUNCTION stands_behind(uuid, uuid);
DROP FUNCTION offering_priority_grades(uuid);
DROP FUNCTION priority_offering(uuid);
DROP FUNCTION school_priority_grades(uuid);
DROP TABLE epoch_priority_settings;
ALTER TABLE module_offerings DROP COLUMN priority_grades, DROP COLUMN settled_priority;
