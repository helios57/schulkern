-- 0388_core_staff_roles: roles from and until a day, and the school's own names of the roles (slice 9B.9; REQ-CUST-GOV-066; UJ-11.S60, S61, E60 to E62;
-- DATA-MODEL §2 *Roles*). users.roles stays the mask of the roles of today, for this binary and the previous one. The previous binary neither reads nor
-- writes these tables: while it runs, a role neither begins nor ends by itself.

-- A role with a day: one that begins later (valid_from; its bit is not set yet) or that ends (valid_until, the last day, inclusive), or both. A role
-- without a day has no row. The job people.role_terms carries a day out and removes what is done.
CREATE TABLE role_terms (
    user_id     uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    role        integer     NOT NULL CHECK (role IN (4, 8, 16, 32, 64, 128, 256, 512)),
    valid_from  date,
    valid_until date,
    given_by    uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    given_at    timestamptz NOT NULL,
    -- The school admins were told that the day could not be carried out.
    told_at     timestamptz,
    PRIMARY KEY (user_id, role),
    CHECK (valid_from IS NOT NULL OR valid_until IS NOT NULL),
    CHECK (valid_from <= valid_until)
);
CREATE INDEX role_terms_given_by_idx ON role_terms (given_by);
COMMENT ON TABLE role_terms IS 'retention: OPERATIONAL (goes when the role holds without an end or has ended, or with the account)';

-- roles_at is the mask p_roles without what has ended by the day of p_at in the school's time zone, whether the job has carried it out or not. The
-- session, the ticket and the API key read the roles of a person through it. It never adds a role.
CREATE FUNCTION roles_at(p_user uuid, p_roles integer, p_at timestamptz) RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT p_roles & ~coalesce((SELECT bit_or(t.role) FROM role_terms t
                                WHERE t.user_id = p_user AND t.valid_until < (p_at AT TIME ZONE 'Europe/Zurich')::date), 0)
$$;

-- The school's own names of the roles of the staff, the same in every language; a role without a row has its built-in name.
CREATE TABLE role_names (
    role text PRIMARY KEY CHECK (role IN ('TEACHER', 'SECRETARY', 'KITCHEN_STAFF', 'CARE_STAFF', 'BUS_DRIVER', 'FINANCE_ADMIN', 'SCHOOL_ADMIN', 'DPO_AUDITOR')),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40)
);
CREATE UNIQUE INDEX role_names_name_idx ON role_names (lower(name));
COMMENT ON TABLE role_names IS 'retention: NONE (a school setting, no personal data)';
