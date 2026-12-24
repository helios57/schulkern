-- 0406_core_school_days: the one rule for which days are school days (REQ-CUST-OPS-001, REQ-CUST-OPS-006): Monday to Friday inside a school year,
-- without the holidays. core/presence and the queries of the features ask here. The previous binary does not call it.
CREATE FUNCTION school_days(p_first date, p_last date) RETURNS SETOF date LANGUAGE sql STABLE AS $$
    SELECT d::date FROM generate_series(p_first, p_last, interval '1 day') d
    WHERE extract(isodow FROM d) < 6
      AND EXISTS (SELECT 1 FROM academic_years y WHERE y.period @> d::date)
      AND NOT EXISTS (SELECT 1 FROM school_holidays x WHERE d::date BETWEEN x.first_day AND x.last_day)
$$;
