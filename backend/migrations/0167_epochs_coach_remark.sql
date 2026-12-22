-- 0167_epochs_coach_remark: the coach's remark on the report of an epoch (slice 2G.3, feature epochs; REQ-CUST-ACAD-019; UJ-16.S16, S76,
-- E9), the only stored part of a report, with its writer (the coach, her deputy or the school admin) and the time, which the report
-- shows. An empty text is no remark. The previous binary neither reads nor writes the columns.

ALTER TABLE epoch_plans
    ADD COLUMN coach_remark    text        CHECK (coach_remark <> '' AND char_length(coach_remark) <= 500),
    ADD COLUMN coach_remark_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    ADD COLUMN coach_remark_at timestamptz,
    ADD CONSTRAINT epoch_plans_coach_remark CHECK ((coach_remark IS NULL) = (coach_remark_at IS NULL) AND (coach_remark IS NOT NULL OR coach_remark_by IS NULL));
