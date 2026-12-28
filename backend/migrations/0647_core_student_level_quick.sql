-- 0647_core_student_level_quick: the level of a child without a search for one by hand that she does not have (issue #563; REQ-CUST-GOV-028, UJ-17.S101).
-- Hardly any child has a level set by hand, but student_level_id (0162) looked for the class, the school year and the first day of each to find out:
-- 13 ms for 560 children, on every list, twice in some. Now the two tables are asked first whether they name her at all: 4 ms. The answer is the
-- same (the tests of the levels compare both after every change): without a row of hers student_hand_level_id is NULL.

CREATE OR REPLACE FUNCTION student_level_id(p_student uuid, p_day date, p_since date) RETURNS uuid LANGUAGE sql STABLE AS $$
    SELECT coalesce(CASE WHEN EXISTS (SELECT 1 FROM student_levels sl WHERE sl.student_id = p_student)
                           OR EXISTS (SELECT 1 FROM student_level_history h WHERE h.student_id = p_student)
                         THEN student_hand_level_id(p_student, p_day, p_since) END,
                    (SELECT l.level_id FROM school_levels l WHERE se.grade BETWEEN l.grade_from AND l.grade_to))
    FROM student_enrollments se WHERE se.student_id = p_student AND se.active_period @> p_day
$$;
