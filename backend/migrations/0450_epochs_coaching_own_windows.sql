-- 0450_epochs_coaching_own_windows: coaching windows of a time grid that are no windows of the grid, for example over noon, and the colour of
-- the coaching cards of a grid (feature epochs; REQ-CUST-ACAD-054; UJ-17.S150, UJ-16.S85; wishes #465, #467; DATA-MODEL §4). An
-- appointment keeps its time as its own, so it stays when the window goes. colour is NULL for the look of the theme. The previous binary
-- neither reads nor writes them.

CREATE TABLE coaching_own_windows (
    grid_id   uuid     NOT NULL REFERENCES time_grids (time_grid_id) ON DELETE CASCADE,
    weekday   smallint NOT NULL CHECK (weekday BETWEEN 1 AND 5),
    starts_at time     NOT NULL,
    ends_at   time     NOT NULL,
    CHECK (starts_at < ends_at),
    PRIMARY KEY (grid_id, weekday, starts_at, ends_at)
);
COMMENT ON TABLE coaching_own_windows IS 'retention: NONE (no personal data)';

ALTER TABLE coaching_grid_settings ADD COLUMN colour smallint CHECK (colour BETWEEN 1 AND 12);
