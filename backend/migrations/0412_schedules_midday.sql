-- 0412_schedules_midday: the midday in the week of a child (REQ-CUST-ACAD-003, -004, slice 7B.1; UJ-03.S86, E86). On a weekday with both half-days the
-- midday is included by itself, with one of them it can be added, alone it does not exist. middays holds only what was added, Monday to Friday, so
-- the rows of before, and those the previous binary still writes, say what they said. The check needs both columns of the row and nothing else.
CREATE FUNCTION middays_fit(p_middays bit(5), p_halfdays bit(10)) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
    SELECT p_middays & ~(substring(p_halfdays FROM 1 FOR 5) # substring(p_halfdays FROM 6 FOR 5)) = B'00000'
$$;

ALTER TABLE student_weekly_schedules
    ADD COLUMN middays bit(5) NOT NULL DEFAULT B'00000',
    ADD CONSTRAINT schedules_middays CHECK (middays_fit(middays, halfdays_mask));

-- A request is the difference between two weeks, the added middays among it: one that changes nothing but a midday is a request too.
ALTER TABLE schedule_change_requests
    ADD COLUMN base_middays    bit(5) NOT NULL DEFAULT B'00000',
    ADD COLUMN wished_middays  bit(5) NOT NULL DEFAULT B'00000',
    ADD COLUMN decided_from_middays bit(5),
    ADD COLUMN decided_to_middays   bit(5),
    ADD CONSTRAINT schedule_requests_middays CHECK (middays_fit(base_middays, base_mask) AND middays_fit(wished_middays, wished_mask)),
    DROP CONSTRAINT schedule_change_requests_check,
    ADD CONSTRAINT schedule_requests_difference CHECK (base_mask <> wished_mask OR base_middays <> wished_middays);
