-- 0642_learning_year_report_end: what a year report ends with (who signs, a line of the school, the date), a reading that its reader takes up again, and
-- the notes of a reading that stay after the report is finished (feature learning, slice 9B.51; REQ-CUST-ACAD-069, -074, -075, -076, -101, REQ-CUST-COMM-031;
-- UJ-02.S120 to S126, E109 to E112; YEAR-REPORT §1, §5, §6). The previous binary neither reads nor writes the new columns: its reports end without a signature.
-- It still deletes the notes of a report that it finishes.

-- Nobody signs until the school says who: the reports of the templates there are look as before.
ALTER TABLE year_report_templates
    ADD COLUMN signed_by   text    NOT NULL DEFAULT 'NOBODY' CHECK (signed_by IN ('NOBODY', 'LEADERSHIP', 'COACH')),
    -- The school's own line above the signature; '' for none.
    ADD COLUMN sign_line   text    NOT NULL DEFAULT '' CHECK (char_length(sign_line) <= 120),
    -- The day the reports are dated with; dated_month: only its month and year, stored as the first of the month.
    ADD COLUMN dated_on    date,
    ADD COLUMN dated_month boolean NOT NULL DEFAULT false,
    ADD CHECK (NOT dated_month OR (dated_on IS NOT NULL AND EXTRACT(DAY FROM dated_on) = 1));

-- The coach (or whoever acts for her) changed the report since its reader was done: then the reader does not take it up again. It counts from the last close on.
ALTER TABLE year_reports ADD COLUMN changed_since_read boolean NOT NULL DEFAULT false;
-- Nobody wrote down what happened before: a report that is read already is not opened again.
UPDATE year_reports SET changed_since_read = true WHERE state = 'READ';

-- The picture of the signature as it was when the version was finished, sealed with AAD report_id ":" version; NULL without one. The content names its SHA-256.
ALTER TABLE year_report_versions ADD COLUMN signature_sealed bytea;

-- The reports a print left out, because the picture of their signature did not open: who prints reads whose they are.
ALTER TABLE year_report_prints ADD COLUMN left_out uuid[] NOT NULL DEFAULT '{}';

-- As in 0278, and a version neither gets a signature nor loses one: only another key seals it anew.
CREATE OR REPLACE FUNCTION year_report_version_frozen() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF current_setting('schulkern.retention', true) IS DISTINCT FROM 'on' THEN
            RAISE EXCEPTION 'a finished year report is never deleted' USING ERRCODE = 'check_violation';
        END IF;
        RETURN OLD;
    END IF;
    IF (NEW.report_id, NEW.version, NEW.content, NEW.content_checksum, NEW.pdf_sha256, NEW.logo_sha256, NEW.finished_at, NEW.override_reason, NEW.signature_sealed IS NULL)
       IS DISTINCT FROM (OLD.report_id, OLD.version, OLD.content, OLD.content_checksum, OLD.pdf_sha256, OLD.logo_sha256, OLD.finished_at, OLD.override_reason, OLD.signature_sealed IS NULL)
       OR (NEW.finished_by IS DISTINCT FROM OLD.finished_by AND NEW.finished_by IS NOT NULL)
       OR (OLD.told_at IS NOT NULL AND (NEW.told_at, NEW.visible_from) IS DISTINCT FROM (OLD.told_at, OLD.visible_from)) THEN
        RAISE EXCEPTION 'a finished year report never changes' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;

COMMENT ON TABLE year_report_notes IS 'retention: ACADEMIC (the notes of the second reading, with their report; read by the coach and the school leadership alone)';
COMMENT ON TABLE letter_signatures IS 'retention: OPERATIONAL (function and signature of whoever belongs to the school leadership or coaches a child, deleted when she is neither school leadership nor teacher any more)';
