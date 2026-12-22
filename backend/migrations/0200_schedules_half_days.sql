-- 0200_schedules_half_days: the half-day timetables of the students and the requests to change them (feature schedules,
-- slice 5B.1; REQ-CUST-ACAD-003, -004, -005, -013, REQ-CUST-GOV-040, REQ-TECH-DB-001, -002; UJ-02.S1, S30, S36, S37, E1, E2;
-- ADR-06, ADR-23, ADR-24; DATA-MODEL §4). A week has ten half-days, bit(10): Monday to Friday morning, then Monday to Friday
-- afternoon. Every instant and day is a parameter from the injected clock. The previous binary neither reads nor writes these
-- tables. A student without a row attends all ten half-days.

-- The school's rules, one row. They warn and never block; an approved timetable stays valid when they change. min_halfdays: the
-- least number of half-days a week. notice_days: how many days before its first day a change is asked for (0: no notice period).
-- epoch_start_only: a change should start with an epoch (it warns only while the feature that keeps the epochs is on).
CREATE TABLE schedule_settings (
    singleton        boolean  PRIMARY KEY DEFAULT true CHECK (singleton),
    min_halfdays     smallint NOT NULL DEFAULT 5 CHECK (min_halfdays BETWEEN 1 AND 10),
    notice_days      smallint NOT NULL DEFAULT 0 CHECK (notice_days BETWEEN 0 AND 365),
    epoch_start_only boolean  NOT NULL DEFAULT false,
    row_version      bigint   NOT NULL DEFAULT 1
);
INSERT INTO schedule_settings DEFAULT VALUES;
COMMENT ON TABLE schedule_settings IS 'retention: NONE (a school setting, no personal data)';

-- The half-days every student of a level attends (*Pflicht-Halbtage*). A level without a row has none.
CREATE TABLE schedule_level_halfdays (
    level_id       uuid    PRIMARY KEY REFERENCES school_levels (level_id) ON DELETE CASCADE,
    mandatory_mask bit(10) NOT NULL CHECK (bit_count(mandatory_mask) > 0)
);
COMMENT ON TABLE schedule_level_halfdays IS 'retention: NONE (a school setting, no personal data)';

-- A guardian's request. base_mask is the week she started from, wished_mask the week she wants: the request is their
-- difference, so a change someone else got approved meanwhile is kept. decided_from and decided_to are the weeks before and
-- after an approval. reason is the guardian's, reject_reason goes to the family, override_reason to the audit trail.
CREATE TABLE schedule_change_requests (
    request_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    requested_by    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    requested_at    timestamptz NOT NULL,
    base_mask       bit(10)     NOT NULL,
    wished_mask     bit(10)     NOT NULL,
    effective_from  date        NOT NULL,
    reason          text        NOT NULL CHECK (reason <> '' AND char_length(reason) <= 500),
    state           text        NOT NULL DEFAULT 'SUBMITTED' CHECK (state IN ('SUBMITTED', 'APPROVED', 'REJECTED', 'WITHDRAWN')),
    decided_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at      timestamptz,
    decided_from    bit(10),
    decided_to      bit(10),
    reject_reason   text        CHECK (reject_reason <> '' AND char_length(reject_reason) <= 500),
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    row_version     bigint      NOT NULL DEFAULT 1,
    CHECK (base_mask <> wished_mask),
    CHECK ((state = 'SUBMITTED') = (decided_at IS NULL)),
    CHECK ((state = 'REJECTED') = (reject_reason IS NOT NULL)),
    CHECK ((state = 'APPROVED') = (decided_from IS NOT NULL AND decided_to IS NOT NULL)),
    CHECK (state = 'APPROVED' OR override_reason IS NULL)
);
-- One open request per child and guardian; the other guardian may ask for something else at the same time.
CREATE UNIQUE INDEX schedule_change_requests_open ON schedule_change_requests (student_id, requested_by) WHERE state = 'SUBMITTED';
CREATE INDEX schedule_change_requests_student ON schedule_change_requests (student_id, requested_at DESC);
CREATE INDEX schedule_change_requests_decided ON schedule_change_requests (decided_at DESC) WHERE state <> 'SUBMITTED';
COMMENT ON TABLE schedule_change_requests IS 'retention: ACADEMIC';

-- The timetable of a student over time, inside her enrolment. A row keeps the minimum and the mandatory half-days of the day of
-- its decision, so the CHECK needs no other table and a later change of the settings leaves the row valid. row_version grows with
-- every change of any row of the student: a decision names the one its preview was computed on.
CREATE TABLE student_weekly_schedules (
    student_id      uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    valid_period    daterange   NOT NULL CHECK (NOT isempty(valid_period) AND lower(valid_period) IS NOT NULL AND upper(valid_period) IS NOT NULL),
    halfdays_mask   bit(10)     NOT NULL,
    min_halfdays    smallint    NOT NULL CHECK (min_halfdays BETWEEN 1 AND 10),
    mandatory_mask  bit(10)     NOT NULL DEFAULT B'0000000000',
    override_reason text        CHECK (override_reason <> '' AND char_length(override_reason) <= 500),
    request_id      uuid        REFERENCES schedule_change_requests (request_id) ON DELETE SET NULL,
    decided_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at      timestamptz NOT NULL,
    row_version     bigint      NOT NULL DEFAULT 1,
    PRIMARY KEY (student_id, valid_period WITHOUT OVERLAPS),
    CONSTRAINT schedules_enrollment FOREIGN KEY (student_id, PERIOD valid_period)
        REFERENCES student_enrollments (student_id, PERIOD active_period) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT schedules_rules CHECK (
        (bit_count(halfdays_mask) >= min_halfdays AND (halfdays_mask & mandatory_mask) = mandatory_mask)
        OR override_reason IS NOT NULL)
);
COMMENT ON TABLE student_weekly_schedules IS 'retention: ACADEMIC';
