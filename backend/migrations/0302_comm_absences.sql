-- 0302_comm_absences: a teacher is away and a colleague reads and answers for her (feature comm, slice 8A.4; REQ-CUST-COMM-014; UJ-04.S8;
-- DATA-MODEL §3).
CREATE SEQUENCE out_of_office_version;
CREATE TABLE out_of_office (
    absence_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    period           daterange   NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    -- It holds from here on: the beginning of the first day, or when she entered it on that day. Her stand-in reads nothing from before.
    starts_at        timestamptz NOT NULL,
    -- NULL once the account is deleted: then nobody stands in, and the messages wait.
    delegate_user_id uuid        REFERENCES users (user_id) ON DELETE SET NULL CHECK (delegate_user_id <> user_id),
    -- Her own words, with {Datum} and {Vertretung}; empty: the text of the school in the language of whoever writes.
    reply            text        NOT NULL DEFAULT '' CHECK (char_length(reply) <= 500),
    row_version      bigint      NOT NULL DEFAULT nextval('out_of_office_version'),
    -- She was told that messages wait for her because her stand-in cannot read them.
    waits_told_at    timestamptz,
    -- She and the office were told that her stand-in cannot stand in any more.
    gone_told_at     timestamptz,
    -- The two were told that it is over.
    ended_told_at    timestamptz,
    UNIQUE (user_id, period WITHOUT OVERLAPS)
);
CREATE INDEX out_of_office_delegate_idx ON out_of_office (delegate_user_id);
COMMENT ON TABLE out_of_office IS 'retention: OPERATIONAL';

-- What a family reads at once when the teacher is away, by language; {Datum} is her last day, {Vertretung} her colleague.
CREATE TABLE auto_replies (
    locale text PRIMARY KEY CHECK (locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    body   text NOT NULL CHECK (btrim(body) <> '' AND char_length(body) <= 500)
);
COMMENT ON TABLE auto_replies IS 'retention: NONE';
INSERT INTO auto_replies (locale, body) VALUES
    ('de-CH', 'Ich bin bis {Datum} abwesend. {Vertretung} vertritt mich, liest mit und antwortet dir.'),
    ('fr-CH', 'Je suis absent·e jusqu''au {Datum}. {Vertretung} me remplace, lit tes messages et te répond.'),
    ('it-CH', 'Sono assente fino al {Datum}. {Vertretung} mi sostituisce, legge i messaggi e ti risponde.'),
    ('en', 'I am away until {Datum}. {Vertretung} stands in for me, reads along and answers you.');

ALTER TABLE messages
    -- An automatic answer of this absence; a conversation gets another one when it would say something new.
    ADD COLUMN automatic   boolean NOT NULL DEFAULT false,
    ADD COLUMN absence_id  uuid REFERENCES out_of_office (absence_id) ON DELETE SET NULL,
    -- Whom its author stood in for when she wrote it.
    ADD COLUMN for_user_id uuid REFERENCES users (user_id) ON DELETE SET NULL;

-- A message has one row for each person it is for (seat_user_id); user_id is who reads it on her place, she herself or her stand-in, and may
-- change until it has arrived.
ALTER TABLE message_deliveries
    ADD COLUMN seat_user_id uuid REFERENCES users (user_id) ON DELETE CASCADE,
    -- It waits over an absence, because nobody can read for the teacher.
    ADD COLUMN waits        boolean NOT NULL DEFAULT false;
UPDATE message_deliveries SET seat_user_id = user_id;
ALTER TABLE message_deliveries
    ALTER COLUMN seat_user_id SET NOT NULL,
    DROP CONSTRAINT message_deliveries_pkey,
    ADD PRIMARY KEY (message_id, seat_user_id);
