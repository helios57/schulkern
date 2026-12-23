-- 0396_logins_services: the children's logins for the external services a school gives out (feature logins; issue #398; REQ-CUST-GOV-059 to
-- -061; UJ-17.S130 to S136; ADR-07). A service is data of the school: its name, its address, its fields and the levels it holds for. Every
-- value of a child is sealed on its own (AAD = student_id ":" service_id "/" field_id) and rotates with the field keys. The log says who saw,
-- changed, printed or deleted which service of which child, and holds no value. The previous binary neither reads nor writes these tables.

CREATE TABLE login_services (
    service_id  uuid    PRIMARY KEY DEFAULT uuidv7(),
    name        text    NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    address     text    CHECK (address ~ '^https?://[^[:space:]]+$' AND char_length(address) <= 300),
    -- False: only the levels of login_service_levels. A flag of its own, so a level that is removed never widens a service to everybody.
    all_levels  boolean NOT NULL,
    row_version bigint  NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX login_services_name_key ON login_services (lower(name));
COMMENT ON TABLE login_services IS 'retention: NONE (a school setting, no personal data)';

CREATE TABLE login_service_levels (
    service_id uuid NOT NULL REFERENCES login_services (service_id) ON DELETE CASCADE,
    level_id   uuid NOT NULL REFERENCES school_levels (level_id) ON DELETE CASCADE,
    PRIMARY KEY (service_id, level_id)
);
CREATE INDEX login_service_levels_level_idx ON login_service_levels (level_id);
COMMENT ON TABLE login_service_levels IS 'retention: NONE (a school setting, no personal data)';

-- What a login of the service consists of. A secret field is shown only when somebody uncovers it.
CREATE TABLE login_fields (
    field_id   uuid     PRIMARY KEY DEFAULT uuidv7(),
    service_id uuid     NOT NULL REFERENCES login_services (service_id) ON DELETE CASCADE,
    name       text     NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 40),
    secret     boolean  NOT NULL,
    place      smallint NOT NULL CHECK (place > 0),
    UNIQUE (service_id, field_id),
    CONSTRAINT login_fields_place_key UNIQUE (service_id, place) DEFERRABLE INITIALLY DEFERRED
);
COMMENT ON TABLE login_fields IS 'retention: NONE (a school setting, no personal data)';

-- The login of a child for a service. The row stays when its last value is emptied, so its version only grows.
CREATE TABLE student_logins (
    student_id  uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    service_id  uuid        NOT NULL REFERENCES login_services (service_id) ON DELETE CASCADE,
    row_version bigint      NOT NULL DEFAULT 1,
    updated_at  timestamptz NOT NULL,
    PRIMARY KEY (student_id, service_id)
);
CREATE INDEX student_logins_service_idx ON student_logins (service_id);
COMMENT ON TABLE student_logins IS 'retention: LOGINS (30 days after the child left, logins_gone_from)';

CREATE TABLE student_login_values (
    student_id   uuid  NOT NULL,
    service_id   uuid  NOT NULL,
    field_id     uuid  NOT NULL,
    -- The name of the field in the AAD: the service and the field, so a value opens only for its child, its service and its field.
    place        text  GENERATED ALWAYS AS (service_id::text || '/' || field_id::text) STORED,
    value_sealed bytea NOT NULL CHECK (octet_length(value_sealed) > 14),
    PRIMARY KEY (student_id, field_id),
    UNIQUE (student_id, place), -- what `schulkern rotate-keys` names a value by
    FOREIGN KEY (student_id, service_id) REFERENCES student_logins (student_id, service_id) ON DELETE CASCADE,
    FOREIGN KEY (service_id, field_id) REFERENCES login_fields (service_id, field_id) ON DELETE CASCADE
);
CREATE INDEX student_login_values_field_idx ON student_login_values (service_id, field_id);
COMMENT ON TABLE student_login_values IS 'retention: LOGINS (30 days after the child left, logins_gone_from)';

-- The first day a child counts as gone, NULL while she is enrolled or a later enrolment is entered. Her logins go 30 days later.
-- Whoever left before the others of her school year did (the day on which most enrolments of the year end) and before the year ended is gone on the day
-- after her last one. Everybody else's enrolment ended with the school year, and the new classes may not be made yet: such a child is gone on the first
-- day of the next school year that has pupils, at the latest 90 days after the end, so her logins go never later than 120 days after it. The end is the
-- later one of her enrolment and of the year: a year that is made longer or shorter in the settings makes nobody leave (people.MoveYear lets the
-- enrolments follow it).
CREATE FUNCTION logins_gone_from(p_student uuid) RETURNS date LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN upper_inf(e.active_period) THEN NULL
                WHEN upper(e.active_period) < least(upper(y.period), u.usual) THEN upper(e.active_period)
                ELSE least(o.over + 90, (SELECT min(greatest(o.over, lower(n.period))) FROM academic_years n WHERE lower(n.period) > lower(y.period)
                        AND EXISTS (SELECT 1 FROM classes nc JOIN student_enrollments ne ON ne.class_id = nc.class_id WHERE nc.academic_year_id = n.academic_year_id))) END
    FROM (SELECT * FROM student_enrollments WHERE student_id = p_student ORDER BY upper(active_period) DESC NULLS FIRST LIMIT 1) e
    JOIN classes c ON c.class_id = e.class_id JOIN academic_years y ON y.academic_year_id = c.academic_year_id
    CROSS JOIN LATERAL (SELECT mode() WITHIN GROUP (ORDER BY upper(m.active_period)) AS usual FROM student_enrollments m JOIN classes mc ON mc.class_id = m.class_id
                        WHERE mc.academic_year_id = y.academic_year_id) u
    CROSS JOIN LATERAL (SELECT greatest(upper(e.active_period), upper(y.period)) AS over) o
$$;

-- Who saw, changed, printed or deleted which login of which child. The services stand by name, so an entry outlives its service; the actor is
-- NULL for the nightly deletion. Entries are never changed; the retention deletes them after a year.
CREATE TABLE login_log (
    entry_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    at            timestamptz NOT NULL,
    actor_user_id uuid,
    actor_role    text        NOT NULL CHECK (actor_role <> ''),
    action        text        NOT NULL CHECK (action IN ('VIEWED', 'UNREADABLE', 'CHANGED', 'PRINTED', 'DELETED')),
    student_id    uuid        NOT NULL,
    services      text[]      NOT NULL CHECK (cardinality(services) > 0),
    -- What gave the actor the right then. For a teacher: since when she teaches the child, and the member of the staff who entered the child into her
    -- lesson (NULL: the child or her family did), so that whoever entered a child herself to see her logins stands out.
    reason        text        NOT NULL CHECK (reason IN ('OFFICE', 'COACH', 'DEPUTY', 'TEACHES', 'OWN', 'CUSTODY', 'RETENTION')),
    since         date        CHECK ((since IS NOT NULL) = (reason = 'TEACHES')),
    entered_by    uuid        CHECK (entered_by IS NULL OR reason = 'TEACHES')
);
CREATE INDEX login_log_at_idx ON login_log (at DESC, entry_id DESC);
CREATE INDEX login_log_student_idx ON login_log (student_id, at DESC);
CREATE INDEX login_log_actor_idx ON login_log (actor_user_id, at DESC);
COMMENT ON TABLE login_log IS 'retention: AUDIT_LOGINS (one year)';

CREATE FUNCTION login_log_unchanged() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'login_log is never changed' USING ERRCODE = 'insufficient_privilege';
END $$;
CREATE TRIGGER login_log_unchanged BEFORE UPDATE ON login_log FOR EACH ROW EXECUTE FUNCTION login_log_unchanged();

-- The site and the level a person narrowed the list to last (REQ-CUST-GOV-050). A row is a choice, also all and all.
CREATE TABLE login_list_scopes (
    user_id    uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    site_id    uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    level_id   uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL
);
COMMENT ON TABLE login_list_scopes IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';
