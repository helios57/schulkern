-- 0682_epochs_no_series: the series (*Reihe*) of offerings are gone (issue 581): an offering belongs to its epoch alone. Whoever attends a module
-- all year is enrolled in each epoch, for example with the copy of an epoch.

DELETE FROM taken_along WHERE reason = 'SERIES';
ALTER TABLE taken_along DROP CONSTRAINT taken_along_reason_check;
ALTER TABLE taken_along ADD CONSTRAINT taken_along_reason_check
    CHECK (reason IN ('LEFT', 'OTHER_GRID', 'HALF_DAY', 'GRADE', 'CLASH', 'LEVEL', 'PLAN_CONFIRMED'));

-- The one draw of a whole-year series stands under its first offering. Without the series an enrolment in a later one would read as moved there by
-- the draw of another offering (Plan.moved_by_draw): it keeps its place and names no run.
UPDATE enrolments en SET draw_run_id = NULL FROM draw_runs d
WHERE d.draw_run_id = en.draw_run_id AND d.series_id IS NOT NULL AND d.offering_id <> en.offering_id;

ALTER TABLE draw_runs DROP COLUMN series_id;
ALTER TABLE module_offerings DROP COLUMN series_id;
DROP TABLE offering_series;
