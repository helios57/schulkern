-- 0153_epochs_coaching_settings: the coaching settings of a time grid (slice 2F.9c, feature epochs; REQ-CUST-ACAD-054;
-- UJ-17.S90, E74; ADR-27, DATA-MODEL §4). A grid without a row has Coaching-Termine off. max_per_week is NULL for no maximum.
-- coaching_windows holds the windows of the grid that take offerings and in which coaching may lie (Coaching wählbar); the
-- service refuses a fixed block (coaching_fixed_block). The previous binary neither reads nor writes the tables.

CREATE TABLE coaching_grid_settings (
    grid_id          uuid        PRIMARY KEY REFERENCES time_grids (time_grid_id) ON DELETE CASCADE,
    enabled          boolean     NOT NULL DEFAULT false,
    max_per_week     smallint    CHECK (max_per_week BETWEEN 1 AND 10),
    notify_guardians boolean     NOT NULL DEFAULT true,
    updated_by       uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at       timestamptz NOT NULL
);
COMMENT ON TABLE coaching_grid_settings IS 'retention: NONE (no personal data)';

CREATE TABLE coaching_windows (
    window_id uuid PRIMARY KEY REFERENCES time_windows (time_window_id) ON DELETE CASCADE
);
COMMENT ON TABLE coaching_windows IS 'retention: NONE (no personal data)';
