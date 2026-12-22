-- 0310_core_restricted_persons: a pickup restriction is about a person, whatever she is at the school (core; REQ-CUST-SAFE-012; DATA-MODEL §2
-- *Pickup restrictions*). It needs only 0255. The previous binary writes the table by its column names.

-- user_id: the account the school admin chose for somebody who is no guardian of the child: a member of the staff, or a guardian of other
-- children. person_name stays the name as it stands in the decision. A restriction is never deleted: ended_at with the reason of the school admin
-- where she gave one, and mistaken where it was recorded by mistake.
ALTER TABLE pickup_restrictions
    ADD COLUMN user_id    uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN ended_at   timestamptz,
    ADD COLUMN ended_by   uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN mistaken   boolean NOT NULL DEFAULT false,
    ADD COLUMN end_reason text CHECK (btrim(end_reason) <> '' AND char_length(end_reason) <= 300),
    ADD CONSTRAINT pickup_restrictions_account CHECK (user_id IS NULL OR person_name IS NOT NULL),
    ADD CONSTRAINT pickup_restrictions_mistaken CHECK (NOT mistaken OR ended_at IS NOT NULL AND end_reason IS NOT NULL);
CREATE INDEX pickup_restrictions_user ON pickup_restrictions (user_id);

-- pickup_restricted is the one rule about whom a restriction keeps from the whereabouts of a child: the account it names, in every role it has,
-- when it holds on any of the days, also when it begins later.
CREATE OR REPLACE FUNCTION pickup_restricted(p_student uuid, p_user uuid, p_days daterange) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM pickup_restrictions r
                   WHERE r.student_id = p_student AND r.ended_at IS NULL AND r.valid_period && p_days
                     AND (r.user_id = p_user OR r.guardian_id = (SELECT g.guardian_id FROM guardians g WHERE g.user_id = p_user)))
$$;
