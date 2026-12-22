-- 0276_learning_year_report_templates: the template of the year report (feature learning, slice 6B.2; REQ-CUST-ACAD-069, -070; UJ-02.S80,
-- S81; YEAR-REPORT §1, §2; DATA-MODEL *Year Report*). One template per school year and scope (a level or all, a site or all); nothing
-- names a level, site or grade in code. A section, block or sentence that is removed is archived. row_version counts the changes of a
-- part, order_version those of the order of all parts of a template. The previous binary neither reads nor writes these tables.

CREATE TABLE year_report_templates (
    template_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    academic_year_id  uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    level_id          uuid        REFERENCES school_levels (level_id),
    site_id           uuid        REFERENCES sites (site_id),
    title             text        NOT NULL CHECK (title <> '' AND char_length(title) <= 60),
    language          text        NOT NULL CHECK (language IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    guide             text        NOT NULL DEFAULT '' CHECK (char_length(guide) <= 4000),
    team_teachers     boolean     NOT NULL DEFAULT true,
    team_care         boolean     NOT NULL DEFAULT false,
    encloses_overview boolean     NOT NULL DEFAULT false,
    opens_on          date        NOT NULL,
    visible_from      date,
    copied_from       uuid        REFERENCES year_report_templates (template_id) ON DELETE SET NULL,
    created_by        uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL,
    updated_by        uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at        timestamptz NOT NULL,
    row_version       bigint      NOT NULL DEFAULT 1,
    order_version     bigint      NOT NULL DEFAULT 1,
    UNIQUE NULLS NOT DISTINCT (academic_year_id, level_id, site_id)
);
COMMENT ON TABLE year_report_templates IS 'retention: NONE (a school setting, no personal data)';

-- The school year, level and site of a template never change: its reports follow it.
CREATE FUNCTION year_report_template_scope_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.academic_year_id, NEW.level_id, NEW.site_id) IS DISTINCT FROM (OLD.academic_year_id, OLD.level_id, OLD.site_id) THEN
        RAISE EXCEPTION 'the school year, level and site of a template never change' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER year_report_template_scope_fixed BEFORE UPDATE ON year_report_templates
    FOR EACH ROW EXECUTE FUNCTION year_report_template_scope_fixed();

CREATE TABLE year_report_sections (
    section_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    template_id uuid        NOT NULL REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    position    integer     NOT NULL,
    title       text        NOT NULL DEFAULT '' CHECK (char_length(title) <= 120),
    archived_at timestamptz,
    updated_by  uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at  timestamptz NOT NULL,
    row_version bigint      NOT NULL DEFAULT 1
);
CREATE INDEX year_report_sections_template_idx ON year_report_sections (template_id);
COMMENT ON TABLE year_report_sections IS 'retention: NONE (a school setting, no personal data)';

-- The seven kinds of blocks. The CHECKs keep the columns of the other kinds empty.
CREATE TABLE year_report_blocks (
    block_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    section_id     uuid        NOT NULL REFERENCES year_report_sections (section_id) ON DELETE CASCADE,
    position       integer     NOT NULL,
    kind           text        NOT NULL CHECK (kind IN ('SENTENCE', 'STANDARD_TEXT', 'FREE_TEXT', 'MODULES', 'OFFERINGS', 'SELF_MODULES', 'RUNNING_TEXT')),
    name           text        NOT NULL CHECK (name <> '' AND char_length(name) <= 80),
    heading        text        NOT NULL DEFAULT '' CHECK (char_length(heading) <= 120),
    begins_with    text        CHECK (begins_with IN ('FIRST_NAME', 'PRONOUN', 'NOTHING')),
    text           text        CHECK (char_length(text) <= 4000),
    check_text     boolean     NOT NULL DEFAULT false,
    max_length     integer,
    optional       boolean     NOT NULL DEFAULT false,
    modules_of     text        CHECK (modules_of IN ('SUBJECT', 'EVERY_SUBJECT', 'OTHER_LEVEL')),
    subject_id     uuid        REFERENCES subjects (subject_id),
    shows_feedback boolean     NOT NULL DEFAULT false,
    opening_one    text        CHECK (char_length(opening_one) <= 600),
    opening_many   text        CHECK (char_length(opening_many) <= 600),
    responsible    text        CHECK (responsible IN ('COACH', 'CLASS_TEACHER', 'TEACHERS', 'PEOPLE')),
    archived_at    timestamptz,
    updated_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at     timestamptz NOT NULL,
    row_version    bigint      NOT NULL DEFAULT 1,
    CONSTRAINT year_report_blocks_begins CHECK ((kind = 'SENTENCE') = (begins_with IS NOT NULL)),
    CONSTRAINT year_report_blocks_text CHECK ((kind = 'STANDARD_TEXT') = (text IS NOT NULL) AND (NOT check_text OR kind = 'STANDARD_TEXT')),
    CONSTRAINT year_report_blocks_length CHECK (
        CASE WHEN kind IN ('FREE_TEXT', 'SELF_MODULES') THEN max_length IS NOT NULL AND max_length BETWEEN 100 AND 4000
             WHEN kind = 'RUNNING_TEXT' THEN max_length IS NOT NULL AND max_length BETWEEN 100 AND 12000
             ELSE max_length IS NULL END),
    CONSTRAINT year_report_blocks_optional CHECK (NOT optional OR kind = 'FREE_TEXT'),
    CONSTRAINT year_report_blocks_modules CHECK ((kind = 'MODULES') = (modules_of IS NOT NULL)
        AND (subject_id IS NOT NULL) = (modules_of IS NOT DISTINCT FROM 'SUBJECT')),
    CONSTRAINT year_report_blocks_feedback CHECK (NOT shows_feedback OR kind = 'RUNNING_TEXT'),
    CONSTRAINT year_report_blocks_opening CHECK ((kind IN ('MODULES', 'OFFERINGS', 'SELF_MODULES')) = (opening_one IS NOT NULL)
        AND (kind IN ('MODULES', 'OFFERINGS', 'SELF_MODULES')) = (opening_many IS NOT NULL)),
    CONSTRAINT year_report_blocks_responsible CHECK (
        CASE WHEN kind IN ('MODULES', 'OFFERINGS') THEN responsible IS NOT DISTINCT FROM 'TEACHERS'
             WHEN kind = 'STANDARD_TEXT' THEN responsible IS NULL
             ELSE responsible IS NOT NULL AND responsible <> 'TEACHERS' END)
);
CREATE INDEX year_report_blocks_section_idx ON year_report_blocks (section_id);
CREATE INDEX year_report_blocks_subject_idx ON year_report_blocks (subject_id) WHERE subject_id IS NOT NULL;
COMMENT ON TABLE year_report_blocks IS 'retention: NONE (a school setting, no personal data)';

-- The sentences of a list; suggest_* say when a sentence is suggested (used from slice 6B.4 on).
CREATE TABLE year_report_sentences (
    sentence_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    block_id            uuid        NOT NULL REFERENCES year_report_blocks (block_id) ON DELETE CASCADE,
    position            integer     NOT NULL,
    text                text        NOT NULL CHECK (text <> '' AND char_length(text) <= 600),
    suggest_other_level boolean     NOT NULL DEFAULT false,
    suggest_from_grade  smallint    CHECK (suggest_from_grade BETWEEN 0 AND 12),
    archived_at         timestamptz,
    updated_by          uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at          timestamptz NOT NULL,
    row_version         bigint      NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX year_report_sentences_once ON year_report_sentences (block_id, md5(text)) WHERE archived_at IS NULL;
COMMENT ON TABLE year_report_sentences IS 'retention: NONE (a school setting, no personal data)';

-- The named people of a block (responsible = PEOPLE) and the team that writes in every report of the template. A person's row counts
-- only while her account is active and she has the role.
CREATE TABLE year_report_people (
    block_id uuid NOT NULL REFERENCES year_report_blocks (block_id) ON DELETE CASCADE,
    user_id  uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (block_id, user_id)
);
CREATE INDEX year_report_people_user_idx ON year_report_people (user_id);
COMMENT ON TABLE year_report_people IS 'retention: OPERATIONAL (who writes which part)';

CREATE TABLE year_report_team (
    template_id uuid NOT NULL REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (template_id, user_id)
);
CREATE INDEX year_report_team_user_idx ON year_report_team (user_id);
COMMENT ON TABLE year_report_team IS 'retention: OPERATIONAL (who writes in the reports of a template)';
