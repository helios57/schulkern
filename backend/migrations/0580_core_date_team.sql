-- 0580_core_date_team: who of the team is there on a date of the school year (REQ-CUST-COMM-030; UJ-17.S183, S184, E165, E166).

-- date_id is a row of school_dates or of school_holidays: a date is one of both, and the release of a draft of a day off moves it over under its ID, so there
-- is no key. told: she has heard that she is entered, or needs not (it was she). While she may not see the date yet, nobody tells her.
CREATE TABLE school_date_team (
    date_id uuid    NOT NULL,
    user_id uuid    NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    told    boolean NOT NULL DEFAULT false,
    PRIMARY KEY (date_id, user_id)
);
CREATE INDEX school_date_team_user_idx ON school_date_team (user_id);
COMMENT ON TABLE school_date_team IS 'retention: OPERATIONAL';
