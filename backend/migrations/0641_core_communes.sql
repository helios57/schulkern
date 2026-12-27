-- 0641_core_communes: the communes of the children and the confirmations of school and of leaving that they get (package letters; slice 9B.50; REQ-CUST-COMM-035 to -039;
-- UJ-19.S54 to S57, E53 to E55; DATA-MODEL §4). A confirmation is a letter of 0640 with a commune in the place of a household.

-- A commune (Schulgemeinde) as the office keeps it. Its email and its address may be missing.
CREATE TABLE communes (
    commune_id      uuid   PRIMARY KEY DEFAULT uuidv7(),
    name            text   NOT NULL CHECK (name <> '' AND char_length(name) <= 80),
    email           text   NOT NULL DEFAULT '' CHECK (char_length(email) <= 254),
    street          text   NOT NULL DEFAULT '' CHECK (char_length(street) <= 70),
    building_number text   NOT NULL DEFAULT '' CHECK (char_length(building_number) <= 16),
    postal_code     text   NOT NULL DEFAULT '' CHECK (char_length(postal_code) <= 16),
    town            text   NOT NULL DEFAULT '' CHECK (char_length(town) <= 35),
    country_code    text   NOT NULL DEFAULT '' CHECK (country_code = '' OR country_code ~ '^[A-Z]{2}$'),
    row_version     bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX communes_name_key ON communes (lower(name));
COMMENT ON TABLE communes IS 'retention: NONE (a list of the school, no personal data)';

-- The commune of a child; a child without a row has none yet.
CREATE TABLE student_communes (
    student_id uuid PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    commune_id uuid NOT NULL REFERENCES communes (commune_id) ON DELETE CASCADE
);
CREATE INDEX student_communes_commune_idx ON student_communes (commune_id);
COMMENT ON TABLE student_communes IS 'retention: OPERATIONAL (with the child)';

-- One row. Without a day the school sends nothing to communes, and nobody hears of it. since is the day on which a day was set where there was none: who entered or left
-- before is no concern of it. After which grade a child leaves without a confirmation when the school year ends is school_settings.last_grade (0511).
CREATE TABLE commune_settings (
    singleton          boolean  PRIMARY KEY DEFAULT true CHECK (singleton),
    prepare_month      smallint CHECK (prepare_month BETWEEN 1 AND 12),
    prepare_day        smallint CHECK (prepare_day BETWEEN 1 AND 31),
    since              date,
    school_template_id uuid     REFERENCES letter_templates (template_id) ON DELETE SET NULL,
    exit_template_id   uuid     REFERENCES letter_templates (template_id) ON DELETE SET NULL,
    row_version        bigint   NOT NULL DEFAULT 1,
    CHECK (num_nonnulls(prepare_month, prepare_day, since) IN (0, 3)),
    CHECK (prepare_month IS NULL OR num_nonnulls(school_template_id, exit_template_id) = 2)
);
COMMENT ON TABLE commune_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO commune_settings (school_template_id, exit_template_id)
VALUES ((SELECT template_id FROM letter_templates WHERE name = 'Schulbestätigung'), (SELECT template_id FROM letter_templates WHERE name = 'Austrittsbestätigung'));

-- The school years whose confirmations the office was given to check: one row is all that preparing writes, so a second run changes nothing.
CREATE TABLE commune_preparations (
    academic_year_id uuid PRIMARY KEY REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    prepared_on      date NOT NULL
);
COMMENT ON TABLE commune_preparations IS 'retention: NONE (no personal data)';

-- What was finished for a commune at once and goes to it as one file. letters is how many letters belonged to it, so the page can say how many are not in the file.
CREATE TABLE commune_sendings (
    sending_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    commune_id   uuid        REFERENCES communes (commune_id) ON DELETE SET NULL,
    commune_name text        NOT NULL,
    letters      integer     NOT NULL CHECK (letters > 0),
    finished_at  timestamptz NOT NULL,
    finished_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL
);
CREATE INDEX commune_sendings_commune_idx ON commune_sendings (commune_id);
CREATE INDEX commune_sendings_finished_by_idx ON commune_sendings (finished_by);
COMMENT ON TABLE commune_sendings IS 'retention: OPERATIONAL (two years after it was finished)';

-- What the office decided about a confirmation that was due: it belongs to a sending, or it was discarded. What is due is computed at every read and stands nowhere;
-- a last school day that is corrected makes another one due. commune_id is the one it was decided for, and says is a hash of what it said: while it is not sent it holds only as long as the
-- same is true (letters.stand). Of what is not sent there is one for each child, kind, year and last day; what was sent stays when the same is confirmed again. sent_at and sent_by: when it went to the commune, and who noted it. A school year with a row here is not removed (schoolyear.Remove).
CREATE TABLE commune_confirmations (
    confirmation_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    kind             text        NOT NULL CHECK (kind IN ('SCHOOL', 'EXIT')),
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    last_day         date        CHECK ((kind = 'EXIT') = (last_day IS NOT NULL)),
    sending_id       uuid        REFERENCES commune_sendings (sending_id) ON DELETE CASCADE,
    commune_id       uuid        REFERENCES communes (commune_id) ON DELETE SET NULL,
    says             text        NOT NULL,
    decided_at       timestamptz NOT NULL,
    decided_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    sent_at          timestamptz CHECK (sent_at IS NULL OR sending_id IS NOT NULL),
    sent_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL
);
CREATE UNIQUE INDEX commune_confirmations_open_key ON commune_confirmations (student_id, kind, academic_year_id, last_day) NULLS NOT DISTINCT WHERE sent_at IS NULL;
CREATE INDEX commune_confirmations_student_idx ON commune_confirmations (student_id);
CREATE INDEX commune_confirmations_commune_idx ON commune_confirmations (commune_id);
CREATE INDEX commune_confirmations_sending_idx ON commune_confirmations (sending_id);
CREATE INDEX commune_confirmations_year_idx ON commune_confirmations (academic_year_id);
CREATE INDEX commune_confirmations_decided_by_idx ON commune_confirmations (decided_by);
CREATE INDEX commune_confirmations_sent_by_idx ON commune_confirmations (sent_by);
COMMENT ON TABLE commune_confirmations IS 'retention: OPERATIONAL (two years after the decision)';

-- The letters of a confirmation: the one to the commune (for_commune) and, once it is sent, the copies for the households of the child.
ALTER TABLE letters ADD COLUMN confirmation_id uuid REFERENCES commune_confirmations (confirmation_id) ON DELETE SET NULL,
                    ADD COLUMN for_commune boolean NOT NULL DEFAULT false;
CREATE UNIQUE INDEX letters_confirmation_key ON letters (confirmation_id) WHERE for_commune;
CREATE INDEX letters_confirmation_idx ON letters (confirmation_id);
