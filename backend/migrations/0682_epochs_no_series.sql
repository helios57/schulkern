-- 0682_epochs_no_series: the series (*Reihe*) of offerings are gone (issue 581): an offering belongs to its epoch alone. Whoever attends a module
-- all year is enrolled in each epoch, for example with the copy of an epoch.

DELETE FROM taken_along WHERE reason = 'SERIES';
ALTER TABLE taken_along DROP CONSTRAINT taken_along_reason_check;
ALTER TABLE taken_along ADD CONSTRAINT taken_along_reason_check
    CHECK (reason IN ('LEFT', 'OTHER_GRID', 'HALF_DAY', 'GRADE', 'CLASH', 'LEVEL', 'PLAN_CONFIRMED'));

ALTER TABLE draw_runs DROP COLUMN series_id;
ALTER TABLE module_offerings DROP COLUMN series_id;
DROP TABLE offering_series;
