-- 0024_people_contact_statistics: a family's address and phone numbers and a student's data for the
-- official statistics (slice 1A.10, REQ-CUST-GOV-025, REQ-TECH-SEC-005; DATA-MODEL §2, Roster files;
-- UJ-17.S58, S59, S60, E30). Every column is new and nullable, so the previous binary reads and
-- writes the tables as before.

-- A guardian's phone numbers: at most one of each kind, stored in E.164 ("+41790001122"); the pages
-- format them.
CREATE TABLE guardian_phones (
    guardian_id uuid NOT NULL REFERENCES guardians (guardian_id) ON DELETE CASCADE,
    kind        text NOT NULL CHECK (kind IN ('MOBILE', 'PRIVATE', 'WORK')),
    number      text NOT NULL CHECK (number ~ '^\+[1-9][0-9]{6,14}$'),
    PRIMARY KEY (guardian_id, kind)
);

-- The data of the official pupil statistics, all optional: sex, nationality (ISO 3166 alpha-2),
-- first language (ISO 639-1), curriculum status, and the AHV number sealed with AES-256-GCM
-- (AAD = student_id ":" "ahv_number", internal/crypto): 13 digits with the EAN-13 check digit,
-- checked before sealing. Only the office's person page and the statistics export open it.
ALTER TABLE students
    ADD COLUMN sex               text  CHECK (sex IN ('F', 'M')),
    ADD COLUMN nationality       text  CHECK (nationality ~ '^[A-Z]{2}$'),
    ADD COLUMN first_language    text  CHECK (first_language ~ '^[a-z]{2}$'),
    ADD COLUMN curriculum_status text  CHECK (curriculum_status IN ('REGULAR', 'ADAPTED_GOALS')),
    ADD COLUMN ahv_number_sealed bytea CHECK (octet_length(ahv_number_sealed) > 14);

-- A household's address keeps the Type S limits of the QR-bill (DATA-MODEL §6: 70/16/16/35/2).
ALTER TABLE households
    ADD CONSTRAINT households_postal_code_length CHECK (char_length(postal_code) <= 16),
    ADD CONSTRAINT households_town_length CHECK (char_length(town) <= 35),
    ADD CONSTRAINT households_country_code_check CHECK (country_code ~ '^[A-Z]{2}$');

-- A dry run now keeps its uploaded files sealed with the field keys (AAD run_id:roster_file), so
-- the families' addresses and AHV numbers never rest in clear text. A dry run the previous binary
-- stored holds them in clear text: its files go, and it can no longer be committed (the office
-- uploads the files again).
UPDATE sync_runs SET files = NULL, committable = false WHERE status = 'DRY_RUN';

-- A class list export is audited (UJ-17.S60): its subject is the school (subject_kind SCHOOL, 0031).

COMMENT ON TABLE guardian_phones IS 'retention: ACADEMIC';
