-- 0640_core_letters: the letters and confirmations of the school, who signs them, and the children who only come for a trial (package letters; slice 9B.49;
-- REQ-CUST-COMM-031 to -034; UJ-19.S50 to S53, E50 to E52; DATA-MODEL §4).

-- One row: how long a trial child who does not enrol is kept, counted from her last day; how many years the letters of a child who has left are
-- kept, counted from the later of the day she had left (attending.At) and the day of the letter, and at least 30 days after it was written and sent; and whether the window of the envelopes is on the left. row_version is that of the form with who signs.
CREATE TABLE letter_settings (
    singleton    boolean  PRIMARY KEY DEFAULT true CHECK (singleton),
    trial_months smallint NOT NULL CHECK (trial_months BETWEEN 1 AND 60),
    letter_years smallint NOT NULL DEFAULT 1 CHECK (letter_years BETWEEN 0 AND 50),
    window_left  boolean  NOT NULL DEFAULT false,
    row_version  bigint   NOT NULL DEFAULT 1
);
COMMENT ON TABLE letter_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO letter_settings (trial_months) VALUES (6);

CREATE TABLE letter_templates (
    template_id uuid   PRIMARY KEY DEFAULT uuidv7(),
    name        text   NOT NULL CHECK (name <> '' AND char_length(name) <= 80),
    row_version bigint NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX letter_templates_name_key ON letter_templates (lower(name));
COMMENT ON TABLE letter_templates IS 'retention: NONE (a school setting, no personal data)';

-- The texts of a template by language; the German one is always there (core/letters). What stands in braces is one of the placeholders of core/letters.
CREATE TABLE letter_template_texts (
    template_id uuid NOT NULL REFERENCES letter_templates (template_id) ON DELETE CASCADE,
    locale      text NOT NULL CHECK (locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    title       text NOT NULL CHECK (title <> '' AND char_length(title) <= 160),
    body        text NOT NULL CHECK (body <> '' AND char_length(body) <= 4000),
    PRIMARY KEY (template_id, locale)
);
COMMENT ON TABLE letter_template_texts IS 'retention: NONE (a school setting, no personal data)';

WITH t AS (INSERT INTO letter_templates (name) VALUES ('Schnupperbestätigung'), ('Anmeldebestätigung'), ('Schulbestätigung'), ('Austrittsbestätigung') RETURNING template_id, name)
INSERT INTO letter_template_texts (template_id, locale, title, body)
SELECT t.template_id, 'de-CH', x.title, x.body FROM t JOIN (VALUES
    ('Schnupperbestätigung', 'Bestätigung Schnuppern für {Vorname} {Name}',
     E'Wir bestätigen hiermit, dass {Vorname} {Name} {Schnupperdaten} an der {Schule} schnuppern wird.'),
    ('Anmeldebestätigung', 'Anmeldebestätigung',
     E'{Briefanrede}\n\nIch bestätige Ihnen hiermit die Anmeldung von {Vorname} an der {Schule} ab dem {Eintrittsdatum}.\n\nIch danke Ihnen für Ihr Vertrauen und freue mich auf das gemeinsame Begleiten von {Vorname}.\n\nMit herzlichen Grüssen'),
    ('Schulbestätigung', 'Schulbestätigung für {Vorname} {Name}',
     E'Wir bestätigen hiermit, dass {Vorname} {Name}, geboren am {Geburtsdatum}, im Schuljahr {Schuljahr} die {Schule} besucht.'),
    ('Austrittsbestätigung', 'Austrittsbestätigung für {Vorname} {Name}',
     E'Wir bestätigen hiermit, dass {Vorname} {Name}, geboren am {Geburtsdatum}, bis zum {Letzter Schultag} die {Schule} besucht hat.')
) AS x (name, title, body) USING (name);

-- What a person of the school leadership signs with: her function in words, '' for the usual one, and her signature as a JPEG, sealed with
-- AAD = user_id ":signature". She alone writes the row; it goes with her function.
CREATE TABLE letter_signatures (
    user_id          uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    function         text        NOT NULL DEFAULT '' CHECK (char_length(function) <= 80),
    signature_sealed bytea       CHECK (octet_length(signature_sealed) > 30),
    set_at           timestamptz NOT NULL
);
COMMENT ON TABLE letter_signatures IS 'retention: OPERATIONAL (as long as she belongs to the school leadership)';

-- Who signs the letters about the children of a site; without a site, those of every site that has nobody.
CREATE TABLE letter_signers (
    site_id uuid REFERENCES sites (site_id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    UNIQUE NULLS NOT DISTINCT (site_id)
);
CREATE INDEX letter_signers_user_idx ON letter_signers (user_id);
COMMENT ON TABLE letter_signers IS 'retention: NONE (a school setting; a row goes with the person)';

-- A child who only comes for a trial: a record of its own, so she stands in no list, count, alarm, kitchen or bus. student_id is the child she became; the
-- row then keeps the address of her parents until a guardian has one (core/letters Maintain): nobody gets it without the word of the office.
CREATE TABLE trial_children (
    trial_child_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    first_name      text        NOT NULL CHECK (first_name <> '' AND char_length(first_name) <= 80),
    last_name       text        NOT NULL CHECK (last_name <> '' AND char_length(last_name) <= 80),
    site_id         uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    first_day       date        NOT NULL,
    last_day        date        NOT NULL CHECK (last_day >= first_day),
    -- The parents as they stand on a letter ("Anna und Peter Muster"), and their address (Type S).
    parents         text        NOT NULL DEFAULT '' CHECK (char_length(parents) <= 160),
    street          text        NOT NULL DEFAULT '' CHECK (char_length(street) <= 70),
    building_number text        NOT NULL DEFAULT '' CHECK (char_length(building_number) <= 16),
    postal_code     text        NOT NULL DEFAULT '' CHECK (char_length(postal_code) <= 16),
    town            text        NOT NULL DEFAULT '' CHECK (char_length(town) <= 35),
    country_code    text        NOT NULL DEFAULT '' CHECK (country_code = '' OR country_code ~ '^[A-Z]{2}$'),
    student_id      uuid        UNIQUE REFERENCES students (student_id) ON DELETE CASCADE,
    entered_at      timestamptz NOT NULL,
    row_version     bigint      NOT NULL DEFAULT 1
);
CREATE INDEX trial_children_last_day_idx ON trial_children (last_day);
CREATE INDEX trial_children_site_idx ON trial_children (site_id);
COMMENT ON TABLE trial_children IS 'retention: APPLICANT (letter_settings.trial_months after the last trial day; of a child who is admitted once a guardian has an address, or with her letters)';

-- A written letter: nobody changes it. pdf_sealed is the finished A4 file, sealed because a signature stands in it, with AAD = letter_id ":pdf". It belongs
-- to a child or to a trial child, whose letters go over to the child she becomes.
CREATE TABLE letters (
    letter_id      uuid        PRIMARY KEY,
    student_id     uuid        REFERENCES students (student_id) ON DELETE CASCADE,
    trial_child_id uuid        REFERENCES trial_children (trial_child_id) ON DELETE CASCADE,
    -- The name of the template as it was.
    name           text        NOT NULL CHECK (name <> ''),
    title          text        NOT NULL CHECK (title <> ''),
    -- To whom it is addressed, in one line.
    addressed_to   text        NOT NULL,
    dated_on       date        NOT NULL,
    pdf_sealed     bytea       NOT NULL CHECK (octet_length(pdf_sealed) > 30),
    written_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    written_at     timestamptz NOT NULL,
    CHECK (num_nonnulls(student_id, trial_child_id) = 1)
);
CREATE INDEX letters_student_idx ON letters (student_id, written_at);
CREATE INDEX letters_trial_child_idx ON letters (trial_child_id, written_at);
COMMENT ON TABLE letters IS 'retention: OPERATIONAL (letter_settings.letter_years after the child has left or the letter was written, whichever is later, and at least 30 days after it was written or sent; those of a trial child with her)';

-- The guardians a letter is addressed to; sent_at is when it was sent to her in Schulkern, NULL while she has it only on paper or not yet.
CREATE TABLE letter_recipients (
    letter_id   uuid        NOT NULL REFERENCES letters (letter_id) ON DELETE CASCADE,
    guardian_id uuid        NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    sent_at     timestamptz,
    PRIMARY KEY (letter_id, guardian_id)
);
CREATE INDEX letter_recipients_guardian_idx ON letter_recipients (guardian_id);
COMMENT ON TABLE letter_recipients IS 'retention: OPERATIONAL (with the letter)';

-- The office said that the address of the trial is that of the guardian it named with a child who waits (schoolyear.Guardian).
ALTER TABLE student_entries ADD COLUMN guardian_trial_address boolean NOT NULL DEFAULT false;
