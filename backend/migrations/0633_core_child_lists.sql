-- 0633_core_child_lists: the lists of children that the team puts together itself (package childlists; slice 9B.21; REQ-CUST-GOV-090 to -092; UJ-17.S210, S211, E210 to
-- E212; DATA-MODEL §4). A list holds what it is made of and never a value: what it shows is worked out from the directory of the data of a child at every read.

-- owner_id: an own list is there for its owner alone; NULL is a template for the whole team.
CREATE TABLE child_lists (
    list_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    owner_id    uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    title       text        NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 80),
    sort_key    text        NOT NULL DEFAULT '' CHECK (length(sort_key) <= 80),
    descending  boolean     NOT NULL DEFAULT false,
    group_key   text        NOT NULL DEFAULT '' CHECK (length(group_key) <= 80),
    shows       text        NOT NULL DEFAULT 'CHILDREN' CHECK (shows IN ('CHILDREN', 'BOTH', 'NUMBERS')),
    landscape   boolean     NOT NULL DEFAULT false,
    row_version bigint      NOT NULL DEFAULT 1
);
CREATE INDEX child_lists_owner_idx ON child_lists (owner_id);
CREATE UNIQUE INDEX child_lists_template_title_idx ON child_lists (lower(title)) WHERE owner_id IS NULL;
COMMENT ON TABLE child_lists IS 'retention: OPERATIONAL (a view of its owner, or a setting of the school; no value of a child)';

-- field_key is the key of a field of the directory, which no table holds as a row, so nothing refers to it: a field that is gone leaves its column behind, and the page says so.
CREATE TABLE child_list_columns (
    list_id   uuid     NOT NULL REFERENCES child_lists (list_id) ON DELETE CASCADE,
    place     smallint NOT NULL CHECK (place BETWEEN 0 AND 20),
    field_key text     CHECK (length(field_key) BETWEEN 1 AND 80),
    heading   text     CHECK (length(heading) <= 40),
    filter    text[]   NOT NULL DEFAULT '{}',
    PRIMARY KEY (list_id, place),
    UNIQUE (list_id, field_key),
    CHECK (num_nonnulls(field_key, heading) = 1 AND (field_key IS NOT NULL OR filter = '{}'))
);
COMMENT ON TABLE child_list_columns IS 'retention: OPERATIONAL (with its list)';

-- Which sensitive values an opening of a list has shown already, so that the log keeps each once however often the page asks again. Rows go after a day.
CREATE TABLE child_list_openings (
    opening_id uuid        NOT NULL,
    user_id    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    field_key  text        NOT NULL,
    student_id uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    opened_at  timestamptz NOT NULL,
    PRIMARY KEY (opening_id, user_id, field_key, student_id)
);
CREATE INDEX child_list_openings_user_idx ON child_list_openings (user_id);
CREATE INDEX child_list_openings_student_idx ON child_list_openings (student_id);
CREATE INDEX child_list_openings_opened_idx ON child_list_openings (opened_at);
COMMENT ON TABLE child_list_openings IS 'retention: OPERATIONAL (a day)';

-- The start templates, which the office changes and removes like its own. Whatever the school itself asks (the village at noon, taking away a phone) is a topic of its own, so
-- a template for it can only be made there.
WITH t AS (
    INSERT INTO child_lists (title, sort_key, group_key, shows) VALUES
        ('Klassenliste', '', 'core.class', 'CHILDREN'),
        ('Mein Coach', '', 'core.coach', 'CHILDREN'),
        ('Geburtstage', 'core.birth_date', '', 'CHILDREN'),
        ('GA oder Halbtax', '', '', 'BOTH'),
        ('Fotos und Videos', '', '', 'BOTH')
    RETURNING list_id, title)
INSERT INTO child_list_columns (list_id, place, field_key)
SELECT t.list_id, c.place, c.field_key FROM t JOIN (VALUES
    ('Klassenliste', 0, 'core.class'), ('Klassenliste', 1, 'core.level'), ('Klassenliste', 2, 'core.coach'),
    ('Mein Coach', 0, 'core.coach'),
    ('Geburtstage', 0, 'core.birth_date'),
    ('GA oder Halbtax', 0, 'form.travelcard'),
    ('Fotos und Videos', 0, 'permissions.class'), ('Fotos und Videos', 1, 'permissions.school'), ('Fotos und Videos', 2, 'permissions.public')
) AS c (title, place, field_key) USING (title);
