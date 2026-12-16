-- 0137_epochs_series_draw: the one draw of a whole-year series with a maximum (slice 2D.24; REQ-CUST-ACAD-047; UJ-15.S43,
-- UJ-14.E28; ADR-27; DATA-MODEL §4, "Places"). A series gets its maximum at max_set_at; its draw is due at the close of the
-- earliest enrolment window of its epochs after that instant, and settled_at tells that its places are settled: the draw has
-- run, or every window had closed when it got the maximum. The draw writes one draw_runs row under the offering of the
-- earliest epoch, with the series. The previous binary neither reads nor writes the columns.

ALTER TABLE offering_series
    ADD COLUMN max_set_at timestamptz,
    ADD COLUMN settled_at timestamptz;

ALTER TABLE draw_runs
    ADD COLUMN series_id uuid;
CREATE INDEX draw_runs_series_idx ON draw_runs (series_id) WHERE series_id IS NOT NULL;
COMMENT ON COLUMN draw_runs.series_id IS 'the whole-year series this run drew; kept as a plain ID when the series is dissolved, so its enrolments stay decided';
