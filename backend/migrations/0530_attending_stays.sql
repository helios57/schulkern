-- 0530_attending_stays: before the classes of a new school year are entered a child is at the school there too (issue #105; REQ-CUST-GOV-072). The rule
-- of core attending.At for whatever joins the days of a child in SQL: the absences, the presence, the rides of the bus. A school year in preparation
-- says nothing about anybody (released_years, 0511; REQ-CUST-GOV-062).

-- attending_years: of each school year with enrolments the day most of them end (at the latest its last one), and when the next one is settled: 30 days after
-- the latest one of its first day, its first enrolment and its release. NULL while no later year has any.
CREATE FUNCTION attending_years() RETURNS TABLE (year uuid, until date, settled date) LANGUAGE sql STABLE AS $$
    WITH enrolled AS MATERIALIZED (
        SELECT e.student_id, c.academic_year_id AS year, lower(e.active_period) AS since, coalesce(upper(e.active_period), 'infinity') AS until
        FROM student_enrollments e JOIN classes c ON c.class_id = e.class_id),
    ends AS (SELECT DISTINCT ON (x.year) x.year, x.until FROM (SELECT student_id, year, max(until) AS until FROM enrolled GROUP BY student_id, year) x
        GROUP BY x.year, x.until ORDER BY x.year, count(*) DESC, x.until DESC),
    starts AS (SELECT year, min(since) AS since FROM enrolled GROUP BY year)
    SELECT y.academic_year_id, least(n.until, upper(y.period)),
           min(greatest(s.since, lower(y.period), y.released_on)) OVER (ORDER BY lower(y.period) ROWS BETWEEN 1 FOLLOWING AND UNBOUNDED FOLLOWING) + 30
    FROM released_years y JOIN starts s ON s.year = y.academic_year_id JOIN ends n ON n.year = y.academic_year_id
$$;

-- attending_stays: the stretches of days on which a child is at the school, as it is known on p_day: her enrolments; the days between two of them, because
-- whoever comes back never left (an import on the fourth school day, or an entry for a later one), with the class she goes to; and for a child whose last
-- enrolment ended with its school year the rest of the released school years, until the next one is settled without her, with the class she comes from.
CREATE FUNCTION attending_stays(p_day date) RETURNS TABLE (student_id uuid, class_id uuid, period daterange) LANGUAGE sql STABLE AS $$
    WITH e AS MATERIALIZED (
        SELECT x.student_id, x.class_id, x.active_period, lag(upper(x.active_period)) OVER w AS before, lead(x.student_id) OVER w IS NULL AS last
        FROM student_enrollments x WINDOW w AS (PARTITION BY x.student_id ORDER BY lower(x.active_period)))
    SELECT e.student_id, e.class_id, e.active_period FROM e
    UNION ALL
    SELECT e.student_id, e.class_id, daterange(e.before, lower(e.active_period)) FROM e WHERE e.before < lower(e.active_period)
    UNION ALL
    SELECT e.student_id, e.class_id, daterange(upper(e.active_period), r.until)
    FROM e JOIN classes c ON c.class_id = e.class_id JOIN attending_years() y ON y.year = c.academic_year_id
    CROSS JOIN (SELECT max(upper(period)) AS until FROM released_years) r
    WHERE e.last AND NOT upper_inf(e.active_period) AND upper(e.active_period) >= y.until AND upper(e.active_period) < r.until AND coalesce(y.settled > p_day, true)
$$;

-- bus_rides as in 0407, for the days on which a child is at the school as it is known on p_first.
CREATE OR REPLACE FUNCTION bus_rides(p_first date, p_last date)
RETURNS TABLE (day date, subscription_id uuid, student_id uuid, weekday smallint, direction text, route_id uuid, stop_id uuid, stop text, stops_at time, school_time time)
LANGUAGE sql STABLE AS $$
    WITH days AS MATERIALIZED (SELECT day, extract(isodow FROM day)::smallint AS weekday FROM school_days(p_first, p_last) AS s(day)),
    years AS MATERIALIZED (SELECT lower(period) AS begins, upper(period) AS ends, lag(upper(period), 1, '-infinity') OVER (ORDER BY period) AS since FROM academic_years),
    stays AS MATERIALIZED (SELECT a.student_id, a.period FROM attending_stays(p_first) a)
    SELECT d.day, b.subscription_id, b.student_id, b.weekday, b.direction, s.route_id, b.stop_id, c.name, c.stops_at, CASE WHEN c.stops_at IS NOT NULL THEN t.school_time END
    FROM bus_subscriptions b
    JOIN years y ON lower(b.valid_period) >= y.since AND lower(b.valid_period) < y.ends
    JOIN days d ON d.weekday = b.weekday AND d.day >= lower(b.valid_period) AND d.day < y.ends AND (upper_inf(b.valid_period) OR d.day < upper(b.valid_period))
    JOIN bus_stops s ON s.stop_id = b.stop_id
    JOIN stays e ON e.student_id = b.student_id AND d.day >= lower(e.period) AND (upper_inf(e.period) OR d.day < upper(e.period))
    LEFT JOIN (bus_timetables t JOIN bus_timetable_stops c ON c.timetable_id = t.timetable_id)
           ON c.stop_id = b.stop_id AND t.direction = b.direction AND t.weekdays & (1 << (b.weekday - 1)) <> 0
          AND d.day >= lower(t.valid_period) AND (upper_inf(t.valid_period) OR d.day < upper(t.valid_period))
$$;
