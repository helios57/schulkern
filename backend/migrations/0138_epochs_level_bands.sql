-- 0138_epochs_level_bands: the workload bands of each level and the individual target of a plan (slice 2D.25;
-- REQ-CUST-ACAD-048; UJ-17.S83, UJ-16.S41; ADR-27; DATA-MODEL §4, "Workload"). The migration only adds: the school's
-- bands (school_settings.workload_bands) are copied to every level and stay where they are for the previous binary, which
-- keeps creating plans from them; the new binary no longer reads that column. A level without rows (also one created later)
-- uses the defaults 16-18, 22-24 and 28 WS. A plan whose target is an individual one carries the flag and the level it was
-- set for; both default so that the previous binary still inserts plans.

CREATE TABLE level_workload_bands (
    level_id uuid         NOT NULL REFERENCES school_levels (level_id) ON DELETE CASCADE,
    position smallint     NOT NULL CHECK (position BETWEEN 1 AND 3),
    from_ws  numeric(3,1) NOT NULL,
    to_ws    numeric(3,1) NOT NULL,
    PRIMARY KEY (level_id, position),
    CHECK (from_ws > 0 AND from_ws <= to_ws)
);
COMMENT ON TABLE level_workload_bands IS 'retention: NONE (a school setting, no personal data)';

INSERT INTO level_workload_bands (level_id, position, from_ws, to_ws)
SELECT l.level_id, p, s.workload_bands[2 * p - 1], s.workload_bands[2 * p]
FROM school_levels l CROSS JOIN school_settings s CROSS JOIN generate_series(1, 3) p;

ALTER TABLE epoch_plans
    ADD COLUMN target_individual boolean NOT NULL DEFAULT false,
    ADD COLUMN target_level_id uuid REFERENCES school_levels (level_id) ON DELETE SET NULL;
