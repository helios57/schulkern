-- 0321_core_coaches: who can be a coach, and the short time in which a change of a coach can be undone (slice 9B.7; REQ-CUST-GOV-065; UJ-17.S128,
-- E128, E129; DATA-MODEL §2 *Coaches*). The previous binary neither reads nor writes the tables: every teacher can be a coach for it, and a change it
-- makes is told at once.

-- The setting of the school: only a person with the role coach can be chosen as one, or every teacher. One row.
CREATE TABLE coach_settings (
    one           boolean PRIMARY KEY DEFAULT true CHECK (one),
    role_required boolean NOT NULL DEFAULT false,
    row_version   bigint  NOT NULL DEFAULT 1
);
COMMENT ON TABLE coach_settings IS 'retention: NONE (a school setting, no personal data)';
INSERT INTO coach_settings DEFAULT VALUES;

-- The role coach stands beside the role as a teacher. It is no bit of users.roles, because it grants nothing: what a coach sees and does follows from
-- the children she coaches (internal/core/authz knows nothing of it).
CREATE TABLE coach_roles (
    user_id  uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    given_at timestamptz NOT NULL,
    given_by uuid        REFERENCES users (user_id) ON DELETE SET NULL
);
COMMENT ON TABLE coach_roles IS 'retention: OPERATIONAL (goes with the account)';

-- may_coach is the one answer to who can be chosen as a coach: a teacher whose account is not locked, with the role where the school asks for it.
CREATE FUNCTION may_coach(p_user uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM users u WHERE u.user_id = p_user AND u.roles & 4 <> 0 AND u.status <> 'LOCKED'
                   AND (NOT (SELECT role_required FROM coach_settings) OR EXISTS (SELECT 1 FROM coach_roles r WHERE r.user_id = u.user_id)))
$$;

-- A change of a coach that can still be undone, and whose notices leave when it cannot any more (due_at): one row per student. before_* is the coach
-- the people concerned know of, own_id, was_message and was_by what the last change (move_id) found: her own assignment (NULL for the class
-- teacher), and the message of the change before it and who made that one, set_id the coach it set. coaches is everybody who was her coach since before_*: what a feature keeps of the
-- student and a coach (coaching appointments) ends when the row goes, not before. The notices go from before_* to the coach of that moment, so
-- several changes make one.
CREATE TABLE coach_moves (
    student_id  uuid        PRIMARY KEY REFERENCES students (student_id) ON DELETE CASCADE,
    move_id     uuid        NOT NULL UNIQUE,
    before_id   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    before_name text        NOT NULL,
    own_id      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    was_message text        NOT NULL CHECK (char_length(was_message) <= 200),
    was_by      uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    coaches     uuid[]      NOT NULL,
    set_id      uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    message     text        NOT NULL CHECK (char_length(message) <= 200),
    moved_by    uuid        REFERENCES users (user_id) ON DELETE CASCADE,
    due_at      timestamptz NOT NULL
);
COMMENT ON TABLE coach_moves IS 'retention: OPERATIONAL (a minute, then the notices go and the row with them)';
