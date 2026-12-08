-- 0102_epochs_offerings: a module offered for an epoch (slice 2A.4, feature epochs; REQ-CUST-ACAD-007,
-- REQ-CUST-ACAD-012; UJ-14.S15, E5, E7; DATA-MODEL §4, ADR-27). An offering starts as DRAFT and is
-- RELEASED by its teacher or the school admin; only released offerings are visible to families. Every
-- instant is a value from clock.Clock passed as a parameter. The previous binary neither reads nor
-- writes these tables. The further columns of DATA-MODEL §4 (group, topic, own times, pass mark,
-- minimum, personal offering, external IDs) arrive with their slices.

-- weekday NULL is *Ohne feste Zeit*; otherwise the offering takes the time windows first_window to
-- last_window (positions of time_windows of that weekday, checked by the service when written, since
-- the weekly grid is saved whole). room_id NULL is *Kein Raum* (also after its room was removed from
-- the settings). workload_ws is the module's when the offering is created (NULL for STUDY_TIME).
-- max_participants NULL is no maximum.
CREATE TABLE module_offerings (
    offering_id      uuid         PRIMARY KEY DEFAULT uuidv7(),
    module_id        uuid         NOT NULL REFERENCES modules (module_id) ON DELETE CASCADE,
    epoch_id         uuid         NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    weekday          smallint     CHECK (weekday BETWEEN 1 AND 5),
    first_window     smallint     CHECK (first_window >= 1),
    last_window      smallint,
    room_id          uuid         REFERENCES rooms (room_id) ON DELETE SET NULL,
    workload_ws      numeric(3,1) CHECK (workload_ws > 0),
    max_participants integer      CHECK (max_participants BETWEEN 1 AND 999),
    status           text         NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'RELEASED', 'CANCELLED')),
    released_at      timestamptz,
    created_at       timestamptz  NOT NULL,
    updated_at       timestamptz  NOT NULL,
    row_version      bigint       NOT NULL DEFAULT 1,
    CHECK ((weekday IS NULL) = (first_window IS NULL) AND (first_window IS NULL) = (last_window IS NULL)),
    CHECK (first_window <= last_window),
    CHECK ((status = 'DRAFT') = (released_at IS NULL))
);
CREATE INDEX module_offerings_module_idx ON module_offerings (module_id);
CREATE INDEX module_offerings_epoch_idx ON module_offerings (epoch_id);

-- The teachers of an offering (one now; a second one with slice 2A.5).
CREATE TABLE module_offering_teachers (
    offering_id uuid NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    PRIMARY KEY (offering_id, user_id)
);
CREATE INDEX module_offering_teachers_user_idx ON module_offering_teachers (user_id);

COMMENT ON TABLE module_offerings IS 'retention: ACADEMIC (the offerings of the module catalog per epoch)';
COMMENT ON TABLE module_offering_teachers IS 'retention: ACADEMIC (who teaches an offering)';
