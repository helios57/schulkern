-- 0240_epochs_surveys: the anonymous surveys of an epoch (slice 2H.1, feature epochs; REQ-CUST-ACAD-032, -033, -068; UJ-19.S14–S18,
-- S40; DATA-MODEL §4). The previous binary neither reads nor writes these tables.
--
-- survey_settings: the one row with the questions, who answers, the proposed period and the automatic reminder (a Protobuf
-- SurveySettings); none while the school keeps the built-in ones.
CREATE TABLE survey_settings (
    the_one     boolean     PRIMARY KEY DEFAULT true CHECK (the_one),
    payload     bytea       NOT NULL,
    row_version bigint      NOT NULL CHECK (row_version > 0),
    updated_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL
);
COMMENT ON TABLE survey_settings IS 'retention: NONE (no personal data)';

-- surveys: one per kind and epoch. `form` holds the settings it opened with, so a later change of the questions never reaches answers
-- that were given to the earlier ones. A survey with closed_at takes no answer any more, and only then are its results served.
CREATE TABLE surveys (
    survey_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind        text        NOT NULL CHECK (kind IN ('OFFERING', 'COACH')),
    epoch_id    uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    opens_on    date        NOT NULL,
    closes_on   date        NOT NULL,
    form        bytea,
    opened_at   timestamptz,
    closed_at   timestamptz,
    reminded_on date,
    created_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1,
    UNIQUE (kind, epoch_id),
    CHECK (closes_on >= opens_on),
    CHECK ((form IS NULL) = (opened_at IS NULL))
);
COMMENT ON TABLE surveys IS 'retention: NONE (no personal data)';

-- survey_participation: the only record of who answered. It holds no time, no order and no reference to an answer; for a coach survey
-- the coach the student has, so that the count *8 von 10* stays right when she changes her coach.
CREATE TABLE survey_participation (
    survey_id     uuid NOT NULL REFERENCES surveys (survey_id) ON DELETE CASCADE,
    student_id    uuid NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    coach_user_id uuid REFERENCES users (user_id) ON DELETE SET NULL,
    PRIMARY KEY (survey_id, student_id)
);
COMMENT ON TABLE survey_participation IS 'retention: OPERATIONAL (that a student answered a survey, never what)';

-- survey_counts: how many were asked and how many answered, counted once when the survey closes: in total (no coach) and, for a survey
-- about the coaches, per coach. The results read these numbers and never count again, because a count that moves when a student changes her
-- coach or her offerings or leaves the school would say whether she had answered.
CREATE TABLE survey_counts (
    survey_id     uuid    NOT NULL REFERENCES surveys (survey_id) ON DELETE CASCADE,
    coach_user_id uuid    REFERENCES users (user_id) ON DELETE CASCADE,
    asked         integer NOT NULL,
    answered      integer NOT NULL,
    UNIQUE NULLS NOT DISTINCT (survey_id, coach_user_id),
    CHECK (answered BETWEEN 0 AND asked)
);
COMMENT ON TABLE survey_counts IS 'retention: OPERATIONAL (numbers in total and per coach, never a student)';

-- survey_offerings: the offerings a closed survey has results for, written when it closes: those somebody was asked about or that have an
-- answer. The results list them, also with 0 answers, whatever happens to the enrolments afterwards.
CREATE TABLE survey_offerings (
    survey_id   uuid NOT NULL REFERENCES surveys (survey_id) ON DELETE CASCADE,
    offering_id uuid NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    PRIMARY KEY (survey_id, offering_id)
);
COMMENT ON TABLE survey_offerings IS 'retention: NONE (no personal data)';

-- survey_answers: one row per rated offering, per comment on the surroundings or per rated coach. Never a student, a guardian, a time or
-- a sequence: the key is random, and every new answer rewrites the rows of its survey in a random order under new keys, so neither the
-- place of a row nor its transaction tells which answers came together (domain package surveys, mix).
CREATE TABLE survey_answers (
    answer_id     uuid       PRIMARY KEY DEFAULT gen_random_uuid(),
    survey_id     uuid       NOT NULL REFERENCES surveys (survey_id) ON DELETE CASCADE,
    subject_kind  text       NOT NULL CHECK (subject_kind IN ('OFFERING', 'ENVIRONMENT', 'COACH')),
    offering_id   uuid       REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    coach_user_id uuid       REFERENCES users (user_id) ON DELETE CASCADE,
    ratings       smallint[] NOT NULL DEFAULT '{}',
    comment       text       NOT NULL DEFAULT '',
    CHECK ((subject_kind = 'OFFERING') = (offering_id IS NOT NULL)),
    CHECK ((subject_kind = 'COACH') = (coach_user_id IS NOT NULL)),
    CHECK (subject_kind <> 'OFFERING' OR cardinality(ratings) = 1),
    CHECK (subject_kind <> 'ENVIRONMENT' OR (cardinality(ratings) = 0 AND comment <> '')),
    CHECK (1 <= ALL (ratings) AND 5 >= ALL (ratings)),
    CHECK (char_length(comment) <= 500)
);
CREATE INDEX survey_answers_survey_idx ON survey_answers (survey_id);
COMMENT ON TABLE survey_answers IS 'retention: OPERATIONAL (anonymous answers of a survey; the free text may name somebody)';
