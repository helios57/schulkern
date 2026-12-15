-- 0129_core_override_requests: the requests to the owner of a soft rule (slice 2D.4; ADR-23, REQ-CUST-GOV-021;
-- UJ-15.E2, UJ-16.S24, UJ-17.S45, S46). A command that someone may not override herself (a removal after the
-- enrolment window, a place over the maximum) is stored here and decided by the owner of the rule or the school
-- admin. The table is core's and knows no feature: `kind` names the command a feature registered, `payload` is its
-- stored request as Protobuf (opaque to core), `student_id` and `target_id` say whose rule it is (the owner is
-- read from them when the list is read, so a coach move takes the request along); `target_id` is a plain ID
-- because the record it names (an offering) belongs to a feature. A request may name no student (a teacher's cancellation of an
-- offering with enrolments concerns many): then `student_id` is empty and `target_id` says what it is about. `also_requested_by`
-- holds the further people who asked for the same thing while it was open; they get the decision too. The previous binary neither reads nor writes it.
CREATE TABLE override_requests (
    request_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind            text        NOT NULL CHECK (kind <> ''),
    payload         bytea       NOT NULL,
    warnings        text[]      NOT NULL DEFAULT '{}',
    status          text        NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'DECLINED')),
    student_id      uuid        REFERENCES students (student_id) ON DELETE CASCADE,
    target_id       uuid,
    requested_by    uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    also_requested_by uuid[]    NOT NULL DEFAULT '{}',
    requested_at    timestamptz NOT NULL,
    request_reason  text        CHECK (request_reason <> '' AND char_length(request_reason) <= 500),
    decided_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    decided_at      timestamptz,
    decision_reason text        CHECK (decision_reason <> '' AND char_length(decision_reason) <= 500),
    row_version     bigint      NOT NULL DEFAULT 1,
    CHECK ((status = 'PENDING') = (decided_at IS NULL)),
    CHECK (status = 'PENDING' OR decision_reason IS NOT NULL)
);

CREATE INDEX override_requests_open ON override_requests (requested_at, request_id) WHERE status = 'PENDING';
CREATE INDEX override_requests_student ON override_requests (student_id, kind) WHERE status = 'PENDING';
CREATE INDEX override_requests_decided ON override_requests (decided_at DESC) WHERE status <> 'PENDING';

COMMENT ON TABLE override_requests IS 'retention: ACADEMIC (a request to the owner of a soft rule about a student''s plan: the command, the reasons and the decision)';
