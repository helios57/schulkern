-- 0646_core_permission_choices: what every topic allows for many children, in one question (issue #563; REQ-CUST-GOV-083, -084; UJ-17.S196).
-- permission_choice (0601) answers for one child and one topic; a list that asked it for each worked out the level of the child up to five
-- times for every topic: 820 ms for 570 children and six topics. This one works out the level, the answers and who decides once for each child:
-- 27 ms. It says the same as permission_asked, permission_child and permission_choice (TestChoices_likeOneByOne compares them).
CREATE FUNCTION permission_choices(students uuid[], today date) RETURNS TABLE (topic_id uuid, student_id uuid, asked boolean, child boolean, choice smallint) LANGUAGE sql STABLE AS $$
    WITH kids AS MATERIALIZED (SELECT k.id, permission_level(k.id, today) AS level_id FROM (SELECT DISTINCT s AS id FROM unnest(students) s) k),
    rules AS MATERIALIZED (
        SELECT t.topic_id, t.text_version, k.id, coalesce(l.asked, true) AS asked, CASE WHEN k.level_id IS NOT NULL THEN coalesce(l.child_answers, false) END AS child
        FROM kids k CROSS JOIN permission_texts t LEFT JOIN permission_levels l ON l.topic_id = t.topic_id AND l.level_id = k.level_id),
    held AS MATERIALIZED (SELECT a.topic_id, a.student_id, a.user_id, a.choice, a.text_version FROM permission_held a WHERE a.student_id = ANY(students)),
    deciding AS MATERIALIZED (SELECT g.user_id, g.student_id, may_consent(g.user_id, g.student_id, today) AS may
        FROM (SELECT DISTINCT h.user_id, h.student_id FROM held h WHERE h.user_id IS NOT NULL) g),
    counted AS (
        SELECT r.topic_id, r.id, min(h.choice) AS least, bool_or(h.user_id IS NOT NULL) AS family, bool_or(h.user_id IS NULL) AS herself
        FROM rules r JOIN held h ON h.topic_id = r.topic_id AND h.student_id = r.id AND (h.choice = 0 OR h.text_version = r.text_version)
        LEFT JOIN deciding d ON d.user_id = h.user_id AND d.student_id = h.student_id
        WHERE CASE WHEN h.user_id IS NULL THEN coalesce(r.child, true) ELSE d.may END
        GROUP BY r.topic_id, r.id)
    SELECT r.topic_id, r.id, r.asked, r.child,
           CASE WHEN NOT r.asked THEN NULL WHEN c.least = 0 THEN 0::smallint WHEN c.family AND (c.herself OR r.child IS NOT TRUE) THEN c.least END
    FROM rules r LEFT JOIN counted c ON c.topic_id = r.topic_id AND c.id = r.id
$$;
