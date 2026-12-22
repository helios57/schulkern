-- 0278_learning_year_report_versions: a finished year report is a version with a full copy of its own, and all finished ones print as one PDF
-- (slice 6B.3; REQ-CUST-ACAD-075, REQ-TECH-SYS-009; UJ-02.S93, S94, S95, E87, E88, E97; YEAR-REPORT §6). The previous binary knows neither table;
-- the history of the exports knows one more kind, which it shows without a name of its own.
CREATE TABLE year_report_versions (
    report_id       uuid        NOT NULL REFERENCES year_reports (report_id) ON DELETE CASCADE,
    version         integer     NOT NULL CHECK (version >= 1),
    -- StoredYearReport (Protobuf): title, headings and texts in order, the names of child, class, coach and school, the language, which logo.
    content         bytea       NOT NULL,
    -- The SHA-256 of the content.
    content_checksum text       NOT NULL,
    -- The files in the blob store: the PDF, and the logo of the school as it was (NULL without one), which a print draws again.
    pdf_sha256      text        NOT NULL,
    logo_sha256     text,
    finished_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    finished_at     timestamptz NOT NULL,
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    -- The first day the family reads it; NULL for a version it never reads, because a correction began before that day.
    visible_from    date,
    -- When the family was told.
    told_at         timestamptz,
    PRIMARY KEY (report_id, version)
);
CREATE INDEX year_report_versions_due_idx ON year_report_versions (visible_from) WHERE told_at IS NULL AND visible_from IS NOT NULL;
COMMENT ON TABLE year_report_versions IS 'retention: ACADEMIC (finished year reports)';

-- A finished report never changes. Only the day the family reads it moves, while nobody was told, and an account that is deleted leaves its
-- version without a name. A version goes only with the retention job, the erasure the DPO decided or the reset of a demo, which say so first.
CREATE FUNCTION year_report_version_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF current_setting('schulkern.retention', true) IS DISTINCT FROM 'on' THEN
            RAISE EXCEPTION 'a finished year report is never deleted' USING ERRCODE = 'check_violation';
        END IF;
        RETURN OLD;
    END IF;
    IF (NEW.report_id, NEW.version, NEW.content, NEW.content_checksum, NEW.pdf_sha256, NEW.logo_sha256, NEW.finished_at, NEW.override_reason)
       IS DISTINCT FROM (OLD.report_id, OLD.version, OLD.content, OLD.content_checksum, OLD.pdf_sha256, OLD.logo_sha256, OLD.finished_at, OLD.override_reason)
       OR (NEW.finished_by IS DISTINCT FROM OLD.finished_by AND NEW.finished_by IS NOT NULL)
       OR (OLD.told_at IS NOT NULL AND (NEW.told_at, NEW.visible_from) IS DISTINCT FROM (OLD.told_at, OLD.visible_from)) THEN
        RAISE EXCEPTION 'a finished year report never changes' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER year_report_version_frozen BEFORE UPDATE OR DELETE ON year_report_versions
    FOR EACH ROW EXECUTE FUNCTION year_report_version_frozen();

-- TRUNCATE fires no row trigger: it is refused as for the audit trail (0029), but for the reset of a demo.
CREATE FUNCTION year_report_versions_no_truncate() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM demo_seed) THEN
        RETURN NULL;
    END IF;
    RAISE EXCEPTION 'a finished year report is never deleted' USING ERRCODE = 'insufficient_privilege';
END $$;
CREATE TRIGGER year_report_versions_no_truncate BEFORE TRUNCATE ON year_report_versions
    FOR EACH STATEMENT EXECUTE FUNCTION year_report_versions_no_truncate();

CREATE TABLE year_report_prints (
    print_id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    requested_by     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    -- The filter; NULL for all.
    site_id          uuid        REFERENCES sites (site_id) ON DELETE CASCADE,
    class_id         uuid        REFERENCES classes (class_id) ON DELETE CASCADE,
    template_id      uuid        REFERENCES year_report_templates (template_id) ON DELETE CASCADE,
    state            text        NOT NULL DEFAULT 'QUEUED' CHECK (state IN ('QUEUED', 'READY', 'FAILED')),
    reports          integer     NOT NULL DEFAULT 0,
    pdf_sha256       text,
    pdf_bytes        integer,
    created_at       timestamptz NOT NULL,
    expires_at       timestamptz,
    CHECK ((state = 'READY') = (pdf_sha256 IS NOT NULL AND pdf_bytes IS NOT NULL AND expires_at IS NOT NULL))
);
CREATE INDEX year_report_prints_requested_idx ON year_report_prints (requested_by, created_at);
COMMENT ON TABLE year_report_prints IS 'retention: OPERATIONAL (a print of finished year reports, deleted after a day)';

ALTER TABLE export_runs DROP CONSTRAINT export_runs_kind_check;
ALTER TABLE export_runs ADD CONSTRAINT export_runs_kind_check
    CHECK (kind IN ('PARTICIPANTS_CSV', 'PARTICIPANTS_PDF', 'ENROLMENTS_CSV', 'TEACHER_YEAR_CSV', 'MEAL_LINES_CSV', 'YEAR_REPORTS_PDF'));
