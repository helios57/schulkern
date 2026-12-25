-- 0561_weekplans_pictures: the second part of the week plans (feature weekplans; issue #518; REQ-CUST-ACAD-095, -096, -099, -100; UJ-16.S107 to S109, E104,
-- E105): a picture and a small table at a task, and how long the plans stay after a child has left. The previous binary neither reads nor writes them; the new
-- columns of a task have defaults, so its writes go on.

-- A picture of the collection of the school, or one a coach added for a task. It is stored redrawn, so nothing of the camera is in it. One that no task and no
-- collection has any more goes with the nightly maintenance.
CREATE TABLE week_plan_pictures (
    picture_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    -- What it shows; only a picture of the collection needs it.
    name         text        NOT NULL DEFAULT '' CHECK (char_length(name) <= 80),
    -- In the collection of the school, for every coach.
    school       boolean     NOT NULL DEFAULT false,
    file_sha256  text        NOT NULL CHECK (file_sha256 ~ '^[0-9a-f]{64}$'),
    width        integer     NOT NULL CHECK (width > 0),
    height       integer     NOT NULL CHECK (height > 0),
    uploaded_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    uploaded_at  timestamptz NOT NULL,
    CHECK (NOT school OR btrim(name) <> '')
);
CREATE INDEX week_plan_pictures_school_idx ON week_plan_pictures (lower(name)) WHERE school;
COMMENT ON TABLE week_plan_pictures IS 'retention: WEEK_PLANS (with the last task that has it; the collection of the school holds no personal data)';

ALTER TABLE week_plan_tasks
    ADD COLUMN picture_id    uuid     REFERENCES week_plan_pictures (picture_id),
    -- The small table to fill in: its headings, and how many lines it has; none without headings.
    ADD COLUMN table_columns text[]   NOT NULL DEFAULT '{}',
    ADD COLUMN table_rows    smallint NOT NULL DEFAULT 0,
    ADD CONSTRAINT week_plan_tasks_table_check CHECK (cardinality(table_columns) = 0 AND table_rows = 0 OR cardinality(table_columns) BETWEEN 1 AND 4 AND table_rows BETWEEN 1 AND 15);
CREATE INDEX week_plan_tasks_picture_idx ON week_plan_tasks (picture_id) WHERE picture_id IS NOT NULL;

-- What the child filled in, or the coach for her; an empty cell has no row.
CREATE TABLE week_plan_cells (
    task_id  uuid     NOT NULL REFERENCES week_plan_tasks (task_id) ON DELETE CASCADE,
    line     smallint NOT NULL CHECK (line BETWEEN 1 AND 15),
    position smallint NOT NULL CHECK (position BETWEEN 1 AND 4),
    text     text     NOT NULL CHECK (btrim(text) <> '' AND char_length(text) <= 100),
    PRIMARY KEY (task_id, line, position)
);
COMMENT ON TABLE week_plan_cells IS 'retention: WEEK_PLANS (one year after the child left, core attending.At)';

-- How many years the week plans stay after a child has left.
CREATE TABLE week_plan_settings (
    only_row    boolean  PRIMARY KEY DEFAULT true CHECK (only_row),
    keep_years  smallint NOT NULL DEFAULT 1 CHECK (keep_years BETWEEN 1 AND 10),
    row_version bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE week_plan_settings IS 'retention: OPERATIONAL (no personal data)';
INSERT INTO week_plan_settings DEFAULT VALUES;
