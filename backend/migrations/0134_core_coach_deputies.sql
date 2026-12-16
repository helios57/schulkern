-- 0134_core_coach_deputies: a deputy for a coach for a first and a last day, *Stellvertretung im Coaching* (slice 2D.19;
-- REQ-CUST-GOV-030; UJ-17.S81, E59, E60, E61, UJ-16.S35, E29; ADR-24, ADR-27). From the first day to the end of the last
-- day the deputy holds the coach's rights on the coach's coachees of that day; the coach keeps hers. A coach has at most
-- one deputy on a day (deputy_overlap). The period is checked at every call against the day of the injected clock, so it
-- starts and ends without a job. The previous binary neither reads nor writes the table or the function.

CREATE TABLE coach_deputies (
    deputy_id      uuid        PRIMARY KEY DEFAULT uuidv7(),
    coach_user_id  uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    deputy_user_id uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    period         daterange   NOT NULL CHECK (NOT isempty(period) AND lower(period) IS NOT NULL AND upper(period) IS NOT NULL),
    set_by         uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    set_at         timestamptz NOT NULL,
    CHECK (coach_user_id <> deputy_user_id),
    CONSTRAINT coach_deputies_overlap EXCLUDE USING gist (coach_user_id WITH =, period WITH &&)
);
CREATE INDEX coach_deputies_deputy_idx ON coach_deputies (deputy_user_id);
COMMENT ON TABLE coach_deputies IS 'retention: OPERATIONAL';

-- Whether a user acts as the coach p_coach on a day: the coach herself, or her deputy of that day. NULL for no coach.
CREATE FUNCTION acts_as_coach(p_coach uuid, p_user uuid, p_day date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT p_coach = p_user OR EXISTS (
        SELECT 1 FROM coach_deputies d WHERE d.coach_user_id = p_coach AND d.deputy_user_id = p_user AND d.period @> p_day)
$$;
