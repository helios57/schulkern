-- 0135_epochs_year_planning: the date from which every epoch of a school year takes enrolments, *Einschreibung für das
-- ganze Schuljahr ab* (slice 2D.21; REQ-CUST-ACAD-045; UJ-17.S82, E63, UJ-15.S40, E29; ADR-24, ADR-27). One row per school
-- year that has a date or has sent its notice; no row or a NULL date means each epoch takes enrolments only from its own
-- window. opened_notice_at is when the one neutral notice *Einschreibung für das ganze Schuljahr offen* went out: once
-- sent it is never sent again for that school year. The previous binary neither reads nor writes the table: it keeps
-- judging each epoch by its own window.

CREATE TABLE epoch_year_settings (
    academic_year_id uuid        PRIMARY KEY REFERENCES academic_years (academic_year_id) ON DELETE CASCADE,
    year_planning_from date,
    opened_notice_at timestamptz,
    updated_at       timestamptz NOT NULL
);
COMMENT ON TABLE epoch_year_settings IS 'retention: OPERATIONAL';
