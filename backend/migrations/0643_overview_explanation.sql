-- 0643_overview_explanation: the explanation of the module overview and what the school asks for a completion (feature epochs), the whole yearly evaluation
-- as the enclosure of a year report, and an earlier version of a report that a correction takes back from the family (feature learning, slice 9B.52;
-- REQ-CUST-ACAD-075, -078, -102, -103; UJ-02.S127 to S129, E113, E114, UJ-14.S44, UJ-17.S215, E217; YEAR-REPORT §1, §3a, §6).
-- The previous binary neither reads nor writes the new columns: it encloses the overview alone, and it does not know that a version was withdrawn.

-- One row for the school; without it the text of the program holds, in the language of whoever reads it, and 60 per cent.
CREATE TABLE overview_settings (
    only_row     boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    -- NULL: the text of the program; an empty body hides the box.
    title        text        CHECK (char_length(title) <= 120),
    body         text        CHECK (char_length(body) <= 4000),
    -- What a new offering proposes as *Verlangt für den Abschluss*. Nothing is computed with it.
    pass_percent int         NOT NULL DEFAULT 60 CHECK (pass_percent BETWEEN 1 AND 100),
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1,
    CHECK ((title IS NULL) = (body IS NULL))
);
COMMENT ON TABLE overview_settings IS 'retention: NONE (no personal data)';

-- With encloses_overview: the whole yearly evaluation goes with the report, not its table alone. The templates there are keep what they give today.
ALTER TABLE year_report_templates ADD COLUMN encloses_year boolean NOT NULL DEFAULT false;

-- Chosen while a correction is open: when it is finished, what the family could read before is withdrawn.
ALTER TABLE year_reports ADD COLUMN withdraws_earlier boolean NOT NULL DEFAULT false;

-- The family reads a withdrawn version no more; the school leadership does.
ALTER TABLE year_report_versions
    ADD COLUMN withdrawn_at timestamptz,
    ADD COLUMN withdrawn_by uuid REFERENCES users (user_id) ON DELETE SET NULL,
    ADD CHECK (withdrawn_by IS NULL OR withdrawn_at IS NOT NULL);

-- The versions a print holds, "<report_id>/<version>": one that holds a withdrawn version is given out no more. NULL: made by the previous binary, which
-- did not say; it is out of date once any version of its school year is withdrawn.
ALTER TABLE year_report_prints ADD COLUMN holds text[];

-- As in 0642, and a version is withdrawn once and for good.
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
       OR (OLD.told_at IS NOT NULL AND (NEW.told_at, NEW.visible_from) IS DISTINCT FROM (OLD.told_at, OLD.visible_from))
       OR (OLD.withdrawn_at IS NOT NULL AND NEW.withdrawn_at IS DISTINCT FROM OLD.withdrawn_at)
       OR (OLD.withdrawn_at IS NOT NULL AND NEW.withdrawn_by IS DISTINCT FROM OLD.withdrawn_by AND NEW.withdrawn_by IS NOT NULL) THEN
        RAISE EXCEPTION 'a finished year report never changes' USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
