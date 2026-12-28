-- 0661_core_date_meetings: a meeting of members of the team that one of them enters (#565, REQ-CUST-GOV-103; UJ-17.S248, E247) is a date for the team alone.

-- meeting: it was entered on the view *Team* of the day sheet. Whoever takes part (school_date_team) changes it there and has it in her calendar, nobody
-- else of the team; it is not copied into the next school year and does not count towards the number of dates of a year.
ALTER TABLE school_dates
    ADD COLUMN meeting boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT school_dates_meeting CHECK (NOT meeting OR team_only AND NOT draft AND starts_at IS NOT NULL AND first_day = last_day);
