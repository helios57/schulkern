-- 0707_epochs_survey_settings: the surveys have no settings any more (issue 586, point 3; REQ-CUST-ACAD-032, -033; DATA-MODEL §4). The questions, the
-- words of the scale and the five statements about the coaches are part of the program, so no survey keeps a copy of them.
DROP TABLE survey_settings;
ALTER TABLE surveys DROP COLUMN form;

-- A survey about the coaches that was asked with another number of statements cannot be read with the five.
DELETE FROM surveys s WHERE s.kind = 'COACH'
    AND EXISTS (SELECT 1 FROM survey_answers a WHERE a.survey_id = s.survey_id AND cardinality(a.ratings) <> 5);
ALTER TABLE survey_answers ADD CONSTRAINT survey_answers_statements CHECK (subject_kind <> 'COACH' OR cardinality(ratings) = 5);

-- The automatic reminder is gone; the one by hand stays.
DELETE FROM background_jobs WHERE kind = 'epochs.survey_remind';
