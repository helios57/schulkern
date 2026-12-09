-- 0110_plans_enrolments: the epoch plan of a student and her enrolments (slice 2B.1, feature epochs;
-- REQ-CUST-ACAD-008; UJ-15.S1, S3, S4; DATA-MODEL §4). One plan per student and epoch, a DRAFT with the
-- target band copied from the student's latest plan (else the school's lowest band) when it is made. An
-- enrolment is one offering in a plan; a removed one stays as CANCELLED with its reason. The states are
-- the ones of AGENTS.md §5; the slices that build warnings, places, the draw and submitting use the
-- others. Every instant is a value from clock.Clock. The previous binary neither reads nor writes
-- these tables.
CREATE TABLE epoch_plans (
    plan_id       uuid         PRIMARY KEY DEFAULT uuidv7(),
    student_id    uuid         NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    epoch_id      uuid         NOT NULL REFERENCES epochs (epoch_id) ON DELETE CASCADE,
    state         text         NOT NULL DEFAULT 'DRAFT' CHECK (state IN ('DRAFT', 'SUBMITTED', 'CONFIRMED')),
    target_min_ws numeric(3,1) NOT NULL CHECK (target_min_ws > 0),
    target_max_ws numeric(3,1) NOT NULL,
    created_at    timestamptz  NOT NULL,
    updated_at    timestamptz  NOT NULL,
    row_version   bigint       NOT NULL DEFAULT 1,
    CHECK (target_min_ws <= target_max_ws),
    UNIQUE (student_id, epoch_id)
);

CREATE TABLE enrolments (
    enrolment_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    plan_id       uuid        NOT NULL REFERENCES epoch_plans (plan_id) ON DELETE CASCADE,
    offering_id   uuid        NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    status        text        NOT NULL CHECK (status IN ('PENDING', 'REQUESTED', 'CONFIRMED', 'WAITLISTED', 'REJECTED', 'CANCELLED')),
    warnings      text[]      NOT NULL DEFAULT '{}',
    cancelled_at  timestamptz,
    cancel_reason text        CHECK (cancel_reason IN ('REMOVED', 'WITHDRAWN', 'MOVED', 'PROMOTED', 'OFFERING_CANCELLED')),
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    row_version   bigint      NOT NULL DEFAULT 1,
    CHECK ((status = 'CANCELLED') = (cancel_reason IS NOT NULL AND cancelled_at IS NOT NULL)),
    CHECK (status <> 'PENDING' OR cardinality(warnings) > 0),
    UNIQUE (plan_id, offering_id)
);
CREATE INDEX enrolments_offering_idx ON enrolments (offering_id);

COMMENT ON TABLE epoch_plans IS 'retention: ACADEMIC (the epoch plan of a student)';
COMMENT ON TABLE enrolments IS 'retention: ACADEMIC (the enrolments of an epoch plan; pending and rejected ones OPERATIONAL)';
