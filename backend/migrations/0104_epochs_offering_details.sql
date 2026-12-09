-- 0104_epochs_offering_details: the texts of a module and the further fields of an offering (slice
-- 2A.6, feature epochs; REQ-CUST-ACAD-007, REQ-CUST-ACAD-012; UJ-14.S10, E2, E3, E10; DATA-MODEL §4).
-- Every instant is a value from clock.Clock passed as a parameter. The previous binary neither reads
-- nor writes the new columns; its inserts get their defaults.

-- *Mehr zum Modul*: all optional, '' (or no goal) for none. At most 15 learning goals of at most 200
-- characters each, in the author's order (the service checks the length of each line).
ALTER TABLE modules
    ADD COLUMN completion_criteria text   NOT NULL DEFAULT '' CHECK (char_length(completion_criteria) <= 2000),
    ADD COLUMN learning_goals      text[] NOT NULL DEFAULT '{}' CHECK (cardinality(learning_goals) <= 15),
    ADD COLUMN additional_info     text   NOT NULL DEFAULT '' CHECK (char_length(additional_info) <= 2000);

-- The group (*G1*), the epoch's topic and the pass mark, all optional and changeable in every state.
-- A release over the soft rule TEACHER_BUSY (a teacher already teaches then) carries the teacher's
-- reason, who gave it and when (the Override chip; the audit row is written with it).
ALTER TABLE module_offerings
    ADD COLUMN group_label     text     CHECK (group_label <> '' AND char_length(group_label) <= 20),
    ADD COLUMN topic           text     CHECK (topic <> '' AND char_length(topic) <= 120),
    ADD COLUMN pass_percent    smallint CHECK (pass_percent BETWEEN 1 AND 100),
    ADD COLUMN override_reason text     CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    ADD COLUMN override_by     uuid     REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN override_at     timestamptz;

-- lead: the teacher who offers it (true) or the second teacher (false); at most one second teacher.
ALTER TABLE module_offering_teachers
    ADD COLUMN lead boolean NOT NULL DEFAULT true;
CREATE UNIQUE INDEX module_offering_teachers_second_idx ON module_offering_teachers (offering_id) WHERE NOT lead;
