-- 0120_epochs_draw_moved: the result of a draw as it ran (slice 2D.7; UJ-02.S16, UJ-17.E17). draw_runs keeps
-- how many waitlisted students the run moved to the alternative they named and the titles of those
-- alternatives, so the status line of the offering stays what the draw wrote, whatever happens to the moved
-- enrolments later (a new pick or an edit by staff clears their draw_run_id). The previous binary does not
-- write the columns: a run it makes during a rolling update keeps the defaults and its status line shows no
-- move even if it moved students; a window closing in that short span is the only case.
ALTER TABLE draw_runs
    ADD COLUMN moved    integer NOT NULL DEFAULT 0 CHECK (moved >= 0),
    ADD COLUMN moved_to text[]  NOT NULL DEFAULT '{}';

-- Runs that exist: what the enrolments carrying the run say today.
UPDATE draw_runs d SET
    moved    = (SELECT count(*) FROM enrolments mv WHERE mv.draw_run_id = d.draw_run_id AND mv.offering_id <> d.offering_id),
    moved_to = coalesce((SELECT array_agg(DISTINCT am.title || coalesce(' · ' || ao.group_label, '')
                                          ORDER BY am.title || coalesce(' · ' || ao.group_label, ''))
                         FROM enrolments mv JOIN module_offerings ao ON ao.offering_id = mv.offering_id
                         JOIN modules am ON am.module_id = ao.module_id
                         WHERE mv.draw_run_id = d.draw_run_id AND mv.offering_id <> d.offering_id), '{}');

COMMENT ON TABLE draw_runs IS 'retention: ACADEMIC (the result of a draw: counts, a checksum and the titles of the alternatives, no names)';
