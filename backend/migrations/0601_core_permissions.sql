-- The permissions a family gives (REQ-CUST-GOV-083 and -084; UJ-17.S194 to S197, E192, E193; slice 9B.20): photos and videos, the village at noon, taking away
-- a phone, and whatever else a school asks. The school decides which one on which level is asked with which answers, and where the child answers too. What
-- somebody answers waits until the office takes it over. What holds is one rule for core and every feature: permission_choice.
-- The texts of the photo audiences and what guardians decided about photos stay where 0235 put them; from here on both tables belong to core.

CREATE TABLE permission_settings (
    singleton        boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    withdraw_at_once boolean NOT NULL DEFAULT false, -- a withdrawal holds at once, not only when the office has taken it over
    row_version      bigint  NOT NULL DEFAULT 1
);
INSERT INTO permission_settings DEFAULT VALUES;
COMMENT ON TABLE permission_settings IS 'retention: NONE';

-- The answers of a topic stand in their order, the most careful first: 0 is always the no. The photos of an audience are yes or no (NULL here).
CREATE TABLE permission_topics (
    topic_id     uuid     PRIMARY KEY DEFAULT uuidv7(),
    reach        text     UNIQUE REFERENCES photo_audiences (reach),
    name         text     CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    description  text     CHECK (char_length(description) <= 600),
    options      text[]   CHECK (cardinality(options) BETWEEN 2 AND 6),
    position     smallint NOT NULL,
    offered      boolean  NOT NULL DEFAULT true,
    text_version integer  NOT NULL DEFAULT 1 CHECK (text_version > 0),
    row_version  bigint   NOT NULL DEFAULT 1,
    CHECK ((reach IS NULL) = (name IS NOT NULL) AND (reach IS NULL) = (description IS NOT NULL) AND (reach IS NULL) = (options IS NOT NULL))
);
COMMENT ON TABLE permission_topics IS 'retention: NONE';
INSERT INTO permission_topics (reach, position) SELECT reach, position FROM photo_audiences;

-- What a level does otherwise than asking the guardians alone; a level without a row asks them.
CREATE TABLE permission_levels (
    topic_id      uuid    NOT NULL REFERENCES permission_topics (topic_id) ON DELETE CASCADE,
    level_id      uuid    NOT NULL REFERENCES school_levels (level_id) ON DELETE CASCADE,
    asked         boolean NOT NULL,
    child_answers boolean NOT NULL,
    PRIMARY KEY (topic_id, level_id)
);
CREATE INDEX permission_levels_level_idx ON permission_levels (level_id);
COMMENT ON TABLE permission_levels IS 'retention: NONE';

-- What the office has taken over: of a guardian, or of the child herself (user_id NULL). What a guardian said about photos stands in photo_consents.
CREATE TABLE permission_answers (
    topic_id     uuid        NOT NULL REFERENCES permission_topics (topic_id) ON DELETE CASCADE,
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id      uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    choice       smallint    NOT NULL CHECK (choice >= 0),
    text_version integer     NOT NULL,
    decided_at   timestamptz NOT NULL,
    entered_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    note         text        CHECK (char_length(note) <= 300),
    UNIQUE NULLS NOT DISTINCT (student_id, topic_id, user_id)
);
CREATE INDEX permission_answers_topic_idx ON permission_answers (topic_id);
COMMENT ON TABLE permission_answers IS 'retention: OPERATIONAL (until a year after the child has left)';

-- What waits for the office, at most one answer of a person to a topic; a taken over one is gone.
CREATE TABLE permission_requests (
    request_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    topic_id     uuid        NOT NULL REFERENCES permission_topics (topic_id) ON DELETE CASCADE,
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id      uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    choice       smallint    NOT NULL CHECK (choice >= 0),
    text_version integer     NOT NULL,
    asked_at     timestamptz NOT NULL,
    entered_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    note         text        CHECK (char_length(note) <= 300),
    UNIQUE NULLS NOT DISTINCT (student_id, topic_id, user_id)
);
CREATE INDEX permission_requests_topic_idx ON permission_requests (topic_id);
COMMENT ON TABLE permission_requests IS 'retention: OPERATIONAL (until the office has taken it over or the child has left)';

-- Every topic with its text, and every answer that was taken over, wherever it stands.
CREATE VIEW permission_texts AS
    SELECT t.topic_id, t.reach, coalesce(t.name, a.name) AS name, coalesce(t.description, a.description) AS description, t.options,
           coalesce(a.offered, t.offered) AS offered, coalesce(a.text_version, t.text_version) AS text_version, t.position, t.row_version
    FROM permission_topics t LEFT JOIN photo_audiences a ON a.reach = t.reach;
CREATE VIEW permission_held AS
    SELECT topic_id, student_id, user_id, choice, text_version, decided_at, entered_by, note FROM permission_answers
    UNION ALL
    SELECT t.topic_id, c.student_id, c.user_id, c.granted::integer::smallint, c.text_version, c.decided_at, c.entered_by, c.note
    FROM photo_consents c JOIN permission_topics t ON t.reach = c.reach;

-- Whether a topic is asked for a child, and whether she answers herself, by her level on the day. Between two school years she has none: then it is asked.
CREATE FUNCTION permission_asked(topic uuid, student uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT l.asked FROM permission_levels l WHERE l.topic_id = topic AND l.level_id = student_level_id(student, today, today)), true)
$$;
CREATE FUNCTION permission_child(topic uuid, student uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT coalesce((SELECT l.child_answers FROM permission_levels l WHERE l.topic_id = topic AND l.level_id = student_level_id(student, today, today)), false)
$$;

-- What is allowed: the most careful answer of everybody who decides. A no counts whatever text it was about, any other answer only for the text that holds
-- now. NULL while a guardian, or the child where she is asked too, has not answered: that is never a yes. With by and says it is what would hold if that person
-- (NULL is the child) answered so.
CREATE FUNCTION permission_choice_with(topic uuid, student uuid, by uuid, says smallint, today date) RETURNS smallint LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN NOT permission_asked(topic, student, today) THEN NULL
                WHEN min(h.choice) = 0 THEN 0::smallint
                WHEN bool_or(h.user_id IS NOT NULL) AND (bool_or(h.user_id IS NULL) OR NOT permission_child(topic, student, today)) THEN min(h.choice) END
    FROM (SELECT a.user_id, a.choice FROM permission_held a JOIN permission_texts t ON t.topic_id = a.topic_id
          WHERE a.topic_id = topic AND a.student_id = student AND (a.choice = 0 OR a.text_version = t.text_version) AND (says IS NULL OR a.user_id IS DISTINCT FROM by)
          UNION ALL SELECT by, says WHERE says IS NOT NULL) h
    WHERE CASE WHEN h.user_id IS NULL THEN permission_child(topic, student, today) ELSE may_consent(h.user_id, student, today) END
$$;
CREATE FUNCTION permission_choice(topic uuid, student uuid, today date) RETURNS smallint LANGUAGE sql STABLE AS $$
    SELECT permission_choice_with(topic, student, NULL, NULL, today)
$$;

-- What waits for the office and still counts: from somebody who decides, about a topic that is asked, for the text that holds now (a no for any).
CREATE FUNCTION permission_waiting(today date) RETURNS SETOF permission_requests LANGUAGE sql STABLE AS $$
    SELECT q.* FROM permission_requests q JOIN permission_texts t ON t.topic_id = q.topic_id
    WHERE (q.choice = 0 OR q.text_version = t.text_version) AND permission_asked(q.topic_id, q.student_id, today)
      AND CASE WHEN q.user_id IS NULL THEN permission_child(q.topic_id, q.student_id, today) ELSE may_consent(q.user_id, q.student_id, today) END
$$;

-- The photos ask the same rule, so whatever shows one follows by itself.
CREATE OR REPLACE FUNCTION photo_consent(student uuid, for_reach text, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT (SELECT permission_choice(t.topic_id, student, today) > 0 FROM permission_topics t WHERE t.reach = for_reach)
$$;
