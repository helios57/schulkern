-- 0399_epochs_plan_overview: the overview of the week plans (wish #457, feature epochs; REQ-CUST-ACAD-091; UJ-16.S81 to UJ-16.S84): on which
-- levels it exists, and what each person narrowed it to last. A level without a row has none. The previous binary neither reads nor writes the
-- tables.

CREATE TABLE plan_overview_levels (
    level_id   uuid        PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    enabled    boolean     NOT NULL,
    updated_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL
);
COMMENT ON TABLE plan_overview_levels IS 'retention: NONE (no personal data)';

-- A row is a choice, also all of everything; without one the page opens with the person's own coachees. What is removed counts as all.
CREATE TABLE plan_overview_choices (
    user_id       uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    site_id       uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id      uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    coach_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    class_id      uuid        REFERENCES classes (class_id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL
);
COMMENT ON TABLE plan_overview_choices IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';
