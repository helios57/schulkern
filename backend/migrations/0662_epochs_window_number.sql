-- 0662_epochs_window_number: the number of a time window that people read (W1, W2, …; REQ-CUST-ACAD-034, UJ-17.S245).

-- Only the module windows of a weekday count; a fixed block (noon, coaching) has none: 0. position stays what offerings are stored by. This is the one
-- definition for every page and PDF.
CREATE FUNCTION window_number(p_grid uuid, p_weekday smallint, p_position smallint) RETURNS integer LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN bool_or(position = p_position) THEN count(*)::int ELSE 0 END
    FROM time_windows WHERE grid_id = p_grid AND weekday = p_weekday AND position <= p_position AND kind = 'MODULE'
$$;
