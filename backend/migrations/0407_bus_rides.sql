-- 0407_bus_rides: who rides the school bus on which day (REQ-CUST-OPS-006; UJ-03.S70, S71, E70, E71; DATA-MODEL §3), the one rule for the pages,
-- the questions, the notices, the seats and the lists of a trip.
--
-- For each school day from p_first to p_last and each child who is enrolled on it: what was agreed for that weekday and direction. stops_at and
-- school_time come from the timetable that is valid on the day; they are NULL when no trip makes the ride (the line does not run, or does not
-- stop there), so a list of who is on the bus takes only the rows with a time. An agreement holds at most until the end of the school year in
-- which it begins: for the next one the office enters it again.
CREATE FUNCTION bus_rides(p_first date, p_last date)
RETURNS TABLE (day date, subscription_id uuid, student_id uuid, weekday smallint, direction text, route_id uuid, stop_id uuid, stop text, stops_at time, school_time time)
LANGUAGE sql STABLE AS $$
    WITH days AS MATERIALIZED (SELECT day, extract(isodow FROM day)::smallint AS weekday FROM school_days(p_first, p_last) AS s(day)),
    years AS MATERIALIZED (SELECT lower(period) AS begins, upper(period) AS ends, lag(upper(period), 1, '-infinity') OVER (ORDER BY period) AS since FROM academic_years)
    SELECT d.day, b.subscription_id, b.student_id, b.weekday, b.direction, s.route_id, b.stop_id, c.name, c.stops_at, CASE WHEN c.stops_at IS NOT NULL THEN t.school_time END
    FROM bus_subscriptions b
    JOIN years y ON lower(b.valid_period) >= y.since AND lower(b.valid_period) < y.ends
    JOIN days d ON d.weekday = b.weekday AND d.day >= lower(b.valid_period) AND d.day < y.ends AND (upper_inf(b.valid_period) OR d.day < upper(b.valid_period))
    JOIN bus_stops s ON s.stop_id = b.stop_id
    JOIN student_enrollments e ON e.student_id = b.student_id AND d.day >= lower(e.active_period) AND (upper_inf(e.active_period) OR d.day < upper(e.active_period))
    LEFT JOIN (bus_timetables t JOIN bus_timetable_stops c ON c.timetable_id = t.timetable_id)
           ON c.stop_id = b.stop_id AND t.direction = b.direction AND t.weekdays & (1 << (b.weekday - 1)) <> 0
          AND d.day >= lower(t.valid_period) AND (upper_inf(t.valid_period) OR d.day < upper(t.valid_period))
$$;

-- bus_afternoon: on which half-day a child is at the school who takes this trip, with the school's *Mittag* as the border. The way out belongs to
-- the half-day that begins when the bus arrives. The way home belongs to the afternoon when a lesson of the afternoon has begun before the bus
-- leaves; a bus that leaves after the morning takes the children who were there in the morning. Without lessons of the weekday in the default
-- grid the time alone decides.
CREATE FUNCTION bus_afternoon(p_direction text, p_weekday smallint, p_school_time time) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT CASE
        WHEN p_direction = 'OUT' OR NOT EXISTS (SELECT 1 FROM time_windows w WHERE w.grid_id = default_time_grid_id() AND w.weekday = p_weekday)
            THEN p_school_time >= n.noon
        ELSE EXISTS (SELECT 1 FROM time_windows w WHERE w.grid_id = default_time_grid_id() AND w.weekday = p_weekday AND w.starts_at >= n.noon AND w.starts_at < p_school_time)
        END
    FROM (SELECT coalesce((SELECT noon FROM school_settings), '12:00'::time) AS noon) n
$$;
