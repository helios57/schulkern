-- 0255_core_pickup_restrictions: whom a court or the KESB forbids to collect a child (core; REQ-CUST-SAFE-012; DATA-MODEL §2 *Pickup
-- restrictions*). The table comes with the first features that must obey it (slices 6C.0 and 6C.1: who is told of a ride or an absence,
-- and whose report waits for the office); slice 7A.5 records, changes and ends a restriction. person_name names somebody without an
-- account. The restricted person never learns of the row. The previous binary neither reads nor writes it.
CREATE TABLE pickup_restrictions (
    restriction_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id     uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    guardian_id    uuid        REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    person_name    text        CHECK (btrim(person_name) <> '' AND char_length(person_name) <= 120),
    reference      text        NOT NULL CHECK (btrim(reference) <> '' AND char_length(reference) <= 200),
    valid_period   daterange   NOT NULL CHECK (NOT isempty(valid_period)),
    recorded_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    recorded_at    timestamptz NOT NULL,
    row_version    bigint      NOT NULL DEFAULT 1,
    CHECK (num_nonnulls(guardian_id, person_name) = 1)
);
CREATE INDEX pickup_restrictions_student ON pickup_restrictions (student_id);
CREATE INDEX pickup_restrictions_guardian ON pickup_restrictions (guardian_id);
COMMENT ON TABLE pickup_restrictions IS 'retention: SAFETY (a court or KESB decision about who may collect a child)';

-- pickup_restricted is the one rule about whom a restriction keeps from the whereabouts of a child: a guardian whom one names that holds on
-- any of the days, also one that begins later. Who is told, what the notification list still shows and what a page holds ask here.
CREATE FUNCTION pickup_restricted(p_student uuid, p_user uuid, p_days daterange) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM pickup_restrictions r JOIN guardians g USING (guardian_id)
                   WHERE r.student_id = p_student AND g.user_id = p_user AND r.valid_period && p_days)
$$;
