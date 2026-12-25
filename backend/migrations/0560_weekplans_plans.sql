-- 0560_weekplans_plans: the week plan of a child, *Wochenplan* (feature weekplans; issue #518; REQ-CUST-ACAD-095 to -098; UJ-16.S100 to S106, UJ-15.S90,
-- S91): her personal tasks from one coaching to the next, made by her coach, ticked off online, with a look back that is sealed. It is another thing than the
-- plan of an epoch. The previous binary neither reads nor writes these tables.

-- Which levels work with week plans, and the areas a new plan of the level begins with. A level without a row does not.
CREATE TABLE week_plan_levels (
    level_id    uuid    PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    enabled     boolean NOT NULL,
    areas       text[]  NOT NULL CHECK (cardinality(areas) <= 12 AND (NOT enabled OR cardinality(areas) > 0)),
    row_version bigint  NOT NULL DEFAULT 1
);
COMMENT ON TABLE week_plan_levels IS 'retention: NONE (a school setting, no personal data)';

CREATE TABLE week_plans (
    plan_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    first_day       date        NOT NULL,
    last_day        date        NOT NULL,
    -- NULL: a draft, which only the coach, her deputy and the school admin know of.
    released_at     timestamptz,
    released_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    -- Then only the child, her coach and the school admin know of the look back.
    reflection_hidden boolean   NOT NULL DEFAULT false,
    -- The open tasks of the plan before that the coach decided not to take over.
    left_out        uuid[]      NOT NULL DEFAULT '{}',
    created_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL,
    -- Counts the changes of what the coach writes; a tick or a task of the child is none, so it never makes her form stale.
    row_version     bigint      NOT NULL DEFAULT 1,
    CONSTRAINT week_plans_days_check CHECK (last_day >= first_day AND last_day - first_day <= 31),
    CONSTRAINT week_plans_first_day_key UNIQUE (student_id, first_day)
);
COMMENT ON TABLE week_plans IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

CREATE TABLE week_plan_areas (
    area_id uuid     PRIMARY KEY DEFAULT uuidv7(),
    plan_id uuid     NOT NULL REFERENCES week_plans (plan_id) ON DELETE CASCADE,
    name    text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    place   smallint NOT NULL,
    UNIQUE (plan_id, area_id)
);
COMMENT ON TABLE week_plan_areas IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

CREATE TABLE week_plan_tasks (
    task_id    uuid        PRIMARY KEY DEFAULT uuidv7(),
    plan_id    uuid        NOT NULL REFERENCES week_plans (plan_id) ON DELETE CASCADE,
    -- NULL: a task of the child whose area the coach removed.
    area_id    uuid,
    place      smallint    NOT NULL,
    text       text        NOT NULL CHECK (btrim(text) <> '' AND char_length(text) <= 300),
    important  boolean     NOT NULL DEFAULT false,
    goal       text        NOT NULL DEFAULT '' CHECK (char_length(goal) <= 500),
    material   text        NOT NULL DEFAULT '' CHECK (char_length(material) <= 500),
    link       text        NOT NULL DEFAULT '' CHECK (link = '' OR link ~ '^https?://[^[:space:]]+$' AND char_length(link) <= 500),
    -- *von mir*: the child wrote it.
    own        boolean     NOT NULL DEFAULT false,
    done_at    timestamptz,
    done_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    -- The open task of the plan before it was taken over from.
    taken_from uuid        REFERENCES week_plan_tasks (task_id) ON DELETE SET NULL,
    CHECK (own OR area_id IS NOT NULL),
    FOREIGN KEY (plan_id, area_id) REFERENCES week_plan_areas (plan_id, area_id)
);
CREATE INDEX week_plan_tasks_plan_idx ON week_plan_tasks (plan_id, area_id);
CREATE INDEX week_plan_tasks_taken_idx ON week_plan_tasks (taken_from) WHERE taken_from IS NOT NULL;
COMMENT ON TABLE week_plan_tasks IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

CREATE TABLE week_plan_steps (
    step_id uuid     PRIMARY KEY DEFAULT uuidv7(),
    task_id uuid     NOT NULL REFERENCES week_plan_tasks (task_id) ON DELETE CASCADE,
    place   smallint NOT NULL,
    text    text     NOT NULL CHECK (btrim(text) <> '' AND char_length(text) <= 300),
    done    boolean  NOT NULL DEFAULT false
);
CREATE INDEX week_plan_steps_task_idx ON week_plan_steps (task_id);
COMMENT ON TABLE week_plan_steps IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

-- The look back on the week, *Rückblick*: insights, progress and challenges in one value, sealed for the child and the plan
-- (AAD = student_id ":" place).
CREATE TABLE week_plan_reflections (
    plan_id         uuid        PRIMARY KEY REFERENCES week_plans (plan_id) ON DELETE CASCADE,
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    place           text        GENERATED ALWAYS AS ('week_plan_reflection/' || plan_id::text) STORED,
    value_sealed    bytea       NOT NULL CHECK (octet_length(value_sealed) > 14),
    row_version     bigint      NOT NULL DEFAULT 1,
    UNIQUE (student_id, place) -- what `schulkern rotate-keys` names a value by
);
COMMENT ON TABLE week_plan_reflections IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

-- The site, the level and the coach a member of the staff narrowed the overview to last. A row is a choice, also all of them.
CREATE TABLE week_plan_choices (
    user_id       uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    site_id       uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id      uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    coach_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at    timestamptz NOT NULL
);
COMMENT ON TABLE week_plan_choices IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';
