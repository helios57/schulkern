-- 0235_comm_consents: the photo consent and the consent forms of the school (feature comm, slice 8A.8; REQ-CUST-COMM-013, -001;
-- UJ-04.S5, S55, E3, E10, E54, E55).
--
-- Both follow one rule: a decision holds for the version of the text the guardian read, one refusal of a guardian who may consent is enough,
-- and it holds until she changes it. A decision of a guardian who may not consent any more, or a yes to an older text, stays as a record and
-- decides nothing. The no to photos outlives another text of the audience; the answers to a form all end with another version of it.

-- A consent form is an announcement with one question. A change of its title, text, question or files after publication is a new version.
ALTER TABLE announcements
    ADD COLUMN consent_question text CHECK (btrim(consent_question) <> '' AND char_length(consent_question) <= 300),
    ADD COLUMN answer_until     date,
    ADD COLUMN consent_version  integer NOT NULL DEFAULT 1 CHECK (consent_version > 0);
ALTER TABLE announcements DROP CONSTRAINT announcements_kind_check;
ALTER TABLE announcements ADD CONSTRAINT announcements_kind_check CHECK (kind IN ('LETTER', 'EVENT', 'CONSENT'));
-- Only an event has a day, a place and a registration; an event and a consent form can be taken back.
ALTER TABLE announcements DROP CONSTRAINT announcements_check3;
ALTER TABLE announcements ADD CONSTRAINT announcements_event_only_check
    CHECK (kind = 'EVENT' OR (event_day IS NULL AND starts_at IS NULL AND ends_at IS NULL AND place IS NULL AND NOT registration));
ALTER TABLE announcements ADD CONSTRAINT announcements_cancelled_check CHECK (state <> 'CANCELLED' OR kind IN ('EVENT', 'CONSENT'));
ALTER TABLE announcements ADD CONSTRAINT announcements_consent_check
    CHECK ((kind = 'CONSENT') = (consent_question IS NOT NULL) AND (kind = 'CONSENT') = (answer_until IS NOT NULL));

-- What each guardian answered to which version for a child; the retention begins when the child leaves the school. announcement_responses holds what follows from it: a yes, a no, or no row.
CREATE TABLE consent_answers (
    announcement_id uuid        NOT NULL REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    user_id         uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    agrees          boolean     NOT NULL,
    version         integer     NOT NULL,
    answered_at     timestamptz NOT NULL,
    -- The office entered it from a paper, with a note.
    entered_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    note            text        CHECK (char_length(note) <= 300),
    PRIMARY KEY (announcement_id, student_id, user_id)
);
CREATE INDEX consent_answers_student_idx ON consent_answers (student_id);
COMMENT ON TABLE consent_answers IS 'retention: OPERATIONAL';

-- The photos of an announcement are files of their own section, each with the children one recognises, or with the word that there are none.
-- When a student is deleted her tag stays without her: the photo was hidden or would need her consent, and it never comes back.
ALTER TABLE announcement_attachments
    ADD COLUMN photo  boolean NOT NULL DEFAULT false,
    ADD COLUMN nobody boolean NOT NULL DEFAULT false;
CREATE TABLE photo_tags (
    tag_id        uuid PRIMARY KEY DEFAULT uuidv7(),
    attachment_id uuid NOT NULL REFERENCES announcement_attachments (attachment_id) ON DELETE CASCADE,
    student_id    uuid REFERENCES students (student_id) ON DELETE SET NULL,
    UNIQUE (attachment_id, student_id)
);
CREATE INDEX photo_tags_student_idx ON photo_tags (student_id);
COMMENT ON TABLE photo_tags IS 'retention: OPERATIONAL';

-- The audiences a family consents to: how far a photo goes is fixed, the school names it and says who that is, and may leave one out. Another
-- name or description is another text: the consents to the old one end.
CREATE TABLE photo_audiences (
    reach        text     PRIMARY KEY CHECK (reach IN ('CLASS', 'SCHOOL', 'PUBLIC')),
    position     smallint NOT NULL UNIQUE,
    name         text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    description  text     NOT NULL DEFAULT '' CHECK (char_length(description) <= 120),
    offered      boolean  NOT NULL DEFAULT true,
    text_version integer  NOT NULL DEFAULT 1 CHECK (text_version > 0)
);
COMMENT ON TABLE photo_audiences IS 'retention: NONE';
INSERT INTO photo_audiences (reach, position, name, description) VALUES
    ('CLASS', 1, 'Klasse', 'Familien und Lehrpersonen der eigenen Klasse'),
    ('SCHOOL', 2, 'Schule', 'Alle Familien und Mitarbeitenden'),
    ('PUBLIC', 3, 'Öffentlich', 'Website, Flyer und Zeitung');

-- What each guardian decided for a child and an audience, with the version of the text she read; the retention begins when the child leaves the
-- school. What was before is in the audit trail.
CREATE TABLE photo_consents (
    student_id   uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    reach        text        NOT NULL REFERENCES photo_audiences (reach),
    user_id      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    granted      boolean     NOT NULL,
    text_version integer     NOT NULL,
    decided_at   timestamptz NOT NULL,
    entered_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    note         text        CHECK (char_length(note) <= 300),
    PRIMARY KEY (student_id, reach, user_id)
);
COMMENT ON TABLE photo_consents IS 'retention: OPERATIONAL';

-- While the consent for the public holds, photos of the child may stand outside Schulkern (the website, a flyer), where nothing can be hidden: a
-- row without asked_at. When it ends, whatever the reason, the office is asked to look and ticks it off.
CREATE TABLE photo_takedowns (
    takedown_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    asked_at    timestamptz,
    done_at     timestamptz,
    done_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    CHECK (done_at IS NULL OR asked_at IS NOT NULL)
);
CREATE UNIQUE INDEX photo_takedowns_open_idx ON photo_takedowns (student_id) WHERE done_at IS NULL;
COMMENT ON TABLE photo_takedowns IS 'retention: OPERATIONAL';

-- Whether a person may consent for a student on the day.
CREATE FUNCTION may_consent(person uuid, student uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (
        SELECT 1 FROM student_guardians sg JOIN guardians g USING (guardian_id)
        WHERE g.user_id = person AND sg.student_id = student AND sg.valid_period @> today AND sg.consent_authority AND NOT sg.info_only)
$$;

-- The photo consent of a child for an audience on the day: true, false (one refusal is enough, whatever text it was about) or NULL while
-- nobody decided.
CREATE FUNCTION photo_consent(student uuid, for_reach text, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT bool_and(c.granted) FROM photo_consents c JOIN photo_audiences a USING (reach)
    WHERE c.student_id = student AND c.reach = for_reach AND (NOT c.granted OR c.text_version = a.text_version) AND may_consent(c.user_id, student, today)
$$;

-- The day whose classes hold: today within a school year. Between two school years, in the summer, that is the first day of the year that comes,
-- and before the office has entered it the last day of the last one.
CREATE FUNCTION school_day(today date) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN EXISTS (SELECT 1 FROM academic_years WHERE period @> today) THEN today
                ELSE coalesce((SELECT min(lower(period)) FROM academic_years WHERE lower(period) > today),
                              (SELECT max(upper(period)) - 1 FROM academic_years), today) END
$$;

-- How far a photo of a child goes in an announcement, from who can read it now: it stays in her class while every child it reached was in one
-- class with her at some time since it was published, and goes to the school as soon as one was not, also one who joined later. What was
-- published in the holidays counts from the last day of the year before, whatever year is entered since.
CREATE FUNCTION photo_reach(announcement uuid, student uuid, today date) RETURNS text LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN a.audience_kind = 'SCHOOL' OR EXISTS (
        SELECT 1 FROM announcement_students r WHERE r.announcement_id = a.announcement_id AND NOT EXISTS (
            SELECT 1 FROM student_enrollments x JOIN student_enrollments y USING (class_id)
            WHERE x.student_id = student AND y.student_id = r.student_id
              AND x.active_period * y.active_period && daterange(p.first, school_day(today), '[]')))
        THEN 'SCHOOL' ELSE 'CLASS' END
    FROM announcements a CROSS JOIN LATERAL (SELECT (a.published_at AT TIME ZONE 'Europe/Zurich')::date AS day) d
    CROSS JOIN LATERAL (SELECT coalesce(max(least(upper(period) - 1, d.day)), d.day) AS first FROM academic_years WHERE lower(period) <= d.day) p
    WHERE a.announcement_id = announcement
$$;

-- The children on a photo, each with how far it goes for her and what her consent for that comes to.
CREATE FUNCTION photo_children(attachment uuid, today date) RETURNS TABLE (student uuid, reach text, consent boolean) LANGUAGE sql STABLE AS $$
    WITH tag AS MATERIALIZED (
        SELECT t.student_id, photo_reach(f.announcement_id, t.student_id, today) AS reach
        FROM photo_tags t JOIN announcement_attachments f USING (attachment_id) WHERE t.attachment_id = attachment)
    SELECT student_id, tag.reach, photo_consent(student_id, tag.reach, today) FROM tag
$$;

-- A photo is shown while every child on it has the consent for its reach: a revoked one hides it at once, everywhere, and a child who was
-- deleted hides it for good.
CREATE FUNCTION photo_hidden(attachment uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM photo_children(attachment, today) c WHERE c.consent IS NOT TRUE) AND EXISTS (
        SELECT 1 FROM announcement_attachments f JOIN announcements a USING (announcement_id) WHERE f.attachment_id = attachment AND a.state <> 'DRAFT')
$$;

-- What the answers of the guardians of a child to a consent form come to on the day: true, false or NULL.
CREATE FUNCTION form_consent(announcement uuid, student uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT bool_and(c.agrees) FROM consent_answers c JOIN announcements a USING (announcement_id)
    WHERE c.announcement_id = announcement AND c.student_id = student AND c.version = a.consent_version AND may_consent(c.user_id, student, today)
$$;
