-- 0233_comm_phone_list: the phone list of a class, opt-in per guardian and child (feature comm, slice 8A.10; REQ-CUST-COMM-017; UJ-04.S12,
-- E11, E53).

-- *Telefonliste anbieten*: whether the school has phone lists at all.
ALTER TABLE comm_settings ADD COLUMN phone_list boolean NOT NULL DEFAULT true;

-- What a guardian agreed to: this number on the list of the class of this child, on the day and with the version of the text she read. It
-- ends for good when she withdraws it, when her number changes, when the school stops its lists and when she no longer looks after the
-- child; then the number goes, and the days stay for a year as the proof that there was a consent.
CREATE TABLE phone_list_consents (
    consent_id   uuid     PRIMARY KEY DEFAULT uuidv7(),
    guardian_id  uuid     NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    student_id   uuid     NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    kind         text     NOT NULL CHECK (kind IN ('MOBILE', 'PRIVATE', 'WORK')),
    number       text     CHECK (number ~ '^\+[1-9][0-9]{6,14}$'),
    text_version smallint NOT NULL CHECK (text_version > 0),
    granted_on   date     NOT NULL,
    ended_on     date     CHECK (ended_on >= granted_on),
    CHECK ((ended_on IS NULL) = (number IS NOT NULL))
);
CREATE UNIQUE INDEX phone_list_consents_open_idx ON phone_list_consents (guardian_id, student_id) WHERE ended_on IS NULL;
CREATE INDEX phone_list_consents_student_idx ON phone_list_consents (student_id);
COMMENT ON TABLE phone_list_consents IS 'retention: OPERATIONAL';
