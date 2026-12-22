-- 0301_comm_offering_audience: a teacher writes to the participants of her offerings (feature comm; REQ-CUST-COMM-001; UJ-04.S62).
--
-- The offering belongs to a feature of its own, so only its ID stands here, without a reference (ADR-24), and its name as it was when the
-- announcement was saved: announcements.group_name.
ALTER TABLE announcements DROP CONSTRAINT announcements_audience_kind_check;
ALTER TABLE announcements ADD CONSTRAINT announcements_audience_kind_check CHECK (audience_kind IN ('SCHOOL', 'LEVELS', 'CLASSES', 'COACHEES', 'GROUP', 'OFFERING'));
ALTER TABLE announcements DROP CONSTRAINT announcements_group_name_check;
ALTER TABLE announcements ADD CONSTRAINT announcements_group_name_check
    CHECK (btrim(group_name) <> '' AND char_length(group_name) <= CASE WHEN audience_kind = 'OFFERING' THEN 600 ELSE 60 END);
ALTER TABLE announcements DROP CONSTRAINT announcements_check;
ALTER TABLE announcements ADD CONSTRAINT announcements_named_check CHECK ((audience_kind IN ('GROUP', 'OFFERING')) = (group_name IS NOT NULL));

ALTER TABLE announcement_audiences ADD COLUMN offering_id uuid;
ALTER TABLE announcement_audiences DROP CONSTRAINT announcement_audiences_check;
ALTER TABLE announcement_audiences ADD CONSTRAINT announcement_audiences_one_check CHECK (num_nonnulls(level_id, class_id, student_id, offering_id) = 1);
ALTER TABLE announcement_audiences DROP CONSTRAINT announcement_audiences_announcement_id_level_id_class_id_st_key;
ALTER TABLE announcement_audiences ADD CONSTRAINT announcement_audiences_once UNIQUE NULLS NOT DISTINCT (announcement_id, level_id, class_id, student_id, offering_id);
