-- 0112_epochs_draw: places and the draw (slice 2B.5, feature epochs; REQ-CUST-ACAD-009; UJ-15.S10, E4,
-- UJ-02.S16, E11; DATA-MODEL §4, "Places"). One draw_runs row per limited offering, written by the draw
-- job at window close: the same seed and input give the same result_sha256. An enrolment keeps the
-- alternative the student named, the run that decided it (draw_run_id: the run of its own offering, or,
-- for an enrolment the draw made in an alternative, the run of the offering it came from) and its
-- position in the lottery order (the waitlist order). The previous binary neither reads nor writes
-- the new tables and columns.
CREATE TABLE draw_runs (
    draw_run_id   uuid        PRIMARY KEY DEFAULT uuidv7(),
    epoch_id      uuid        NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    offering_id   uuid        NOT NULL UNIQUE REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    run_at        timestamptz NOT NULL,
    requests      integer     NOT NULL CHECK (requests >= 0),
    places        integer     NOT NULL CHECK (places >= 0),
    result_sha256 text        NOT NULL CHECK (result_sha256 ~ '^[0-9a-f]{64}$')
);
CREATE INDEX draw_runs_epoch_idx ON draw_runs (epoch_id);

ALTER TABLE enrolments
    ADD COLUMN alternative_offering_id uuid REFERENCES module_offerings (offering_id) ON DELETE SET NULL,
    ADD COLUMN draw_run_id             uuid REFERENCES draw_runs (draw_run_id) ON DELETE SET NULL,
    ADD COLUMN draw_position           integer CHECK (draw_position > 0),
    ADD CONSTRAINT enrolments_alternative_other CHECK (alternative_offering_id IS DISTINCT FROM offering_id);

COMMENT ON TABLE draw_runs IS 'retention: ACADEMIC (the result of a draw: counts and a checksum, no names)';
