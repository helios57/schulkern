-- 0168_epochs_excluded_modules: a module that does not count in the evaluation, and the levels whose reports list such modules (slice 2G.6,
-- feature epochs; REQ-CUST-ACAD-012, -015, -019; UJ-14.S22, E15, UJ-17.S108). The mark takes the module out of every sum; it keeps its
-- completion sheet. The previous binary neither reads nor writes the columns and counts every module.

ALTER TABLE modules ADD COLUMN excluded_from_evaluation boolean NOT NULL DEFAULT false;
ALTER TABLE level_evaluations ADD COLUMN shows_excluded_modules boolean NOT NULL DEFAULT false;
