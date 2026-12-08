-- 0043_core_chores: the chore lists of a class (*Ämtli*; REQ-CUST-OPS-019; DATA-MODEL *School life*;
-- UJ-19.S1–S3, S20, E1). The class teacher (the school admin for every class) keeps the chores of a
-- school year, assigns students of the class for whole school weeks and checks them week by week.
-- Weeks are stored as their Monday. Every instant is a value from clock.Clock passed as a parameter.
-- The previous binary neither reads nor writes these tables.

-- A chore of a class in a school year. A chore with checks is archived (archived_at), never deleted.
CREATE TABLE chores (
    chore_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    class_id         uuid        NOT NULL REFERENCES classes (class_id),
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    name             text        NOT NULL CHECK (name <> '' AND char_length(name) <= 60),
    note             text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
    archived_at      timestamptz,
    created_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL,
    row_version      bigint      NOT NULL DEFAULT 1,
    UNIQUE (class_id, academic_year_id, name)
);

-- A student assigned to a chore for the school weeks first_week to last_week (Mondays, inclusive).
-- That the student belongs to the chore's class is a service check. Overlapping weeks for the same
-- chore and student are a service warning (slice 1D.8), not a constraint; the override columns hold
-- its reason.
CREATE TABLE chore_assignments (
    assignment_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    chore_id        uuid        NOT NULL REFERENCES chores (chore_id) ON DELETE CASCADE,
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    first_week      date        NOT NULL CHECK (extract(isodow FROM first_week) = 1),
    last_week       date        NOT NULL CHECK (extract(isodow FROM last_week) = 1),
    override_reason text,
    override_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL,
    row_version     bigint      NOT NULL DEFAULT 1,
    CHECK (last_week >= first_week)
);
CREATE INDEX chore_assignments_chore_idx ON chore_assignments (chore_id);
CREATE INDEX chore_assignments_student_idx ON chore_assignments (student_id);

-- The weekly check of an assignment: erledigt (done) or nicht erledigt. The week lies inside the
-- assignment and not after the business week (service check against clock.Clock).
CREATE TABLE chore_checks (
    assignment_id uuid        NOT NULL REFERENCES chore_assignments (assignment_id) ON DELETE CASCADE,
    week_start    date        NOT NULL CHECK (extract(isodow FROM week_start) = 1),
    done          boolean     NOT NULL,
    checked_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    checked_at    timestamptz NOT NULL,
    PRIMARY KEY (assignment_id, week_start)
);

COMMENT ON TABLE chores IS 'retention: OPERATIONAL';
COMMENT ON TABLE chore_assignments IS 'retention: OPERATIONAL';
COMMENT ON TABLE chore_checks IS 'retention: OPERATIONAL';
