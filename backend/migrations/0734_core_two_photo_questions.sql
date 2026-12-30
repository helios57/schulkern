-- 0734_core_two_photo_questions: about photos and videos a school asks two questions, inside the school and in public, as permissions like every other (issue 586,
-- wish 450; REQ-CUST-COMM-013, REQ-CUST-GOV-083). Their texts and answers stand where those of every permission stand.
ALTER TABLE permission_topics DROP CONSTRAINT permission_topics_reach_fkey, DROP CONSTRAINT permission_topics_check;
UPDATE permission_topics t SET name = a.name, description = a.description, offered = a.offered, text_version = a.text_version FROM photo_audiences a WHERE a.reach = t.reach;
INSERT INTO permission_answers (topic_id, student_id, user_id, choice, text_version, decided_at, entered_by, note)
SELECT t.topic_id, c.student_id, c.user_id, c.granted::integer, c.text_version, c.decided_at, c.entered_by, c.note FROM photo_consents c JOIN permission_topics t USING (reach);

-- The own class was a question of its own. A no to it is a no inside the school, whether it holds or waits; a yes to it alone is no yes to more.
DELETE FROM permission_requests q USING permission_topics s, permission_topics c
WHERE s.reach = 'SCHOOL' AND c.reach = 'CLASS' AND q.topic_id = s.topic_id AND q.choice > 0
  AND EXISTS (SELECT 1 FROM permission_answers a WHERE a.topic_id = c.topic_id AND a.student_id = q.student_id AND a.user_id IS NOT DISTINCT FROM q.user_id AND a.choice = 0);
INSERT INTO permission_answers (topic_id, student_id, user_id, choice, text_version, decided_at, entered_by, note)
SELECT s.topic_id, a.student_id, a.user_id, 0, s.text_version, a.decided_at, a.entered_by, a.note
FROM permission_answers a JOIN permission_topics c ON c.topic_id = a.topic_id AND c.reach = 'CLASS' JOIN permission_topics s ON s.reach = 'SCHOOL' WHERE a.choice = 0
ON CONFLICT (student_id, topic_id, user_id) DO UPDATE SET choice = 0, text_version = EXCLUDED.text_version, decided_at = EXCLUDED.decided_at, entered_by = EXCLUDED.entered_by, note = EXCLUDED.note
WHERE permission_answers.choice > 0;
INSERT INTO permission_requests (topic_id, student_id, user_id, choice, text_version, asked_at, entered_by, note)
SELECT s.topic_id, q.student_id, q.user_id, 0, s.text_version, q.asked_at, q.entered_by, q.note
FROM permission_requests q JOIN permission_topics c ON c.topic_id = q.topic_id AND c.reach = 'CLASS' JOIN permission_topics s ON s.reach = 'SCHOOL' WHERE q.choice = 0
ON CONFLICT (student_id, topic_id, user_id) DO UPDATE SET choice = 0, text_version = EXCLUDED.text_version, asked_at = EXCLUDED.asked_at, entered_by = EXCLUDED.entered_by, note = EXCLUDED.note;

-- A level is asked, and the child answers too, where that was so for one of the two; a level without a row asks the guardians alone.
WITH both_topics AS (
    SELECT l.level_id, bool_or(coalesce(p.asked, true)) AS asked, bool_or(coalesce(p.child_answers, false)) AS child_answers
    FROM school_levels l CROSS JOIN permission_topics t LEFT JOIN permission_levels p ON p.topic_id = t.topic_id AND p.level_id = l.level_id
    WHERE t.reach IN ('CLASS', 'SCHOOL') GROUP BY l.level_id)
INSERT INTO permission_levels (topic_id, level_id, asked, child_answers)
SELECT t.topic_id, b.level_id, b.asked, b.child_answers FROM both_topics b JOIN permission_topics t ON t.reach = 'SCHOOL'
ON CONFLICT (topic_id, level_id) DO UPDATE SET asked = EXCLUDED.asked, child_answers = EXCLUDED.child_answers;
DELETE FROM permission_topics WHERE reach = 'CLASS';

-- The texts of the program say what the two questions are about now. Where somebody has said yes, the text she read stays, and with it her answer.
UPDATE permission_topics t SET name = d.name, description = d.description
FROM (VALUES ('SCHOOL', 'Schule', 'Alle Familien und Mitarbeitenden', 'Schulintern', 'Klassenfotos, Fotos und Videos aus dem Unterricht und von Anlässen, für die Familien und das Team der Schule'),
             ('PUBLIC', 'Öffentlich', 'Website, Flyer und Zeitung', 'Öffentlich', 'Website, Flyer und Zeitung, Videos der Schule im Internet und Vorträge über die Schule'))
     d (reach, old_name, old_description, name, description)
WHERE t.reach = d.reach AND t.name = d.old_name AND t.description = d.old_description
  AND NOT EXISTS (SELECT 1 FROM permission_answers a WHERE a.topic_id = t.topic_id AND a.choice > 0)
  AND NOT EXISTS (SELECT 1 FROM permission_requests q WHERE q.topic_id = t.topic_id AND q.choice > 0);

DROP VIEW permission_held;
DROP VIEW permission_texts;
DROP TABLE photo_consents;
DROP TABLE photo_audiences;
-- The answers to a photo have no words of the school: they are no or yes.
ALTER TABLE permission_topics ALTER COLUMN name SET NOT NULL, ALTER COLUMN description SET NOT NULL,
    ADD CHECK (reach IN ('SCHOOL', 'PUBLIC')), ADD CHECK ((reach IS NULL) = (options IS NOT NULL));

-- The rules of 0601 and 0646 as they were, on the two tables themselves.
CREATE OR REPLACE FUNCTION permission_choice_with(topic uuid, student uuid, by uuid, says smallint, today date) RETURNS smallint LANGUAGE sql STABLE AS $$
    SELECT CASE WHEN NOT permission_asked(topic, student, today) THEN NULL
                WHEN min(h.choice) = 0 THEN 0::smallint
                WHEN bool_or(h.user_id IS NOT NULL) AND (bool_or(h.user_id IS NULL) OR permission_child(topic, student, today) IS NOT TRUE) THEN min(h.choice) END
    FROM (SELECT a.user_id, a.choice FROM permission_answers a JOIN permission_topics t ON t.topic_id = a.topic_id
          WHERE a.topic_id = topic AND a.student_id = student AND (a.choice = 0 OR a.text_version = t.text_version) AND (says IS NULL OR a.user_id IS DISTINCT FROM by)
          UNION ALL SELECT by, says WHERE says IS NOT NULL) h
    WHERE permission_decides(h.user_id, topic, student, today)
$$;
CREATE OR REPLACE FUNCTION permission_waiting(today date) RETURNS SETOF permission_requests LANGUAGE sql STABLE AS $$
    SELECT q.* FROM permission_requests q JOIN permission_topics t ON t.topic_id = q.topic_id
    WHERE (q.choice = 0 OR q.text_version = t.text_version) AND permission_asked(q.topic_id, q.student_id, today) AND permission_decides(q.user_id, q.topic_id, q.student_id, today)
$$;
CREATE OR REPLACE FUNCTION permission_ending(topic uuid, today date) RETURNS SETOF uuid LANGUAGE sql STABLE AS $$
    SELECT h.student_id FROM permission_answers h JOIN permission_topics t ON t.topic_id = h.topic_id
    WHERE h.topic_id = topic AND h.choice > 0 AND h.text_version = t.text_version AND permission_asked(topic, h.student_id, today) AND permission_decides(h.user_id, topic, h.student_id, today)
    UNION SELECT q.student_id FROM permission_waiting(today) q WHERE q.topic_id = topic AND q.choice > 0
$$;
CREATE OR REPLACE FUNCTION permission_choices(students uuid[], today date) RETURNS TABLE (topic_id uuid, student_id uuid, asked boolean, child boolean, choice smallint) LANGUAGE sql STABLE AS $$
    WITH kids AS MATERIALIZED (SELECT k.id, permission_level(k.id, today) AS level_id FROM (SELECT DISTINCT s AS id FROM unnest(students) s) k),
    rules AS MATERIALIZED (
        SELECT t.topic_id, t.text_version, k.id, coalesce(l.asked, true) AS asked, CASE WHEN k.level_id IS NOT NULL THEN coalesce(l.child_answers, false) END AS child
        FROM kids k CROSS JOIN permission_topics t LEFT JOIN permission_levels l ON l.topic_id = t.topic_id AND l.level_id = k.level_id),
    held AS MATERIALIZED (SELECT a.topic_id, a.student_id, a.user_id, a.choice, a.text_version FROM permission_answers a WHERE a.student_id = ANY(students)),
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

-- What an announcement shows needs the permission inside the school, whoever reads it.
DROP FUNCTION photo_hidden(uuid, date);
DROP FUNCTION photo_children(uuid, date);
DROP FUNCTION photo_reach(uuid, uuid, date);
-- The children on a photo, each with what is allowed; a child who was deleted has no answer any more.
CREATE FUNCTION photo_children(attachment uuid, today date) RETURNS TABLE (student uuid, consent boolean) LANGUAGE sql STABLE AS $$
    SELECT t.student_id, photo_consent(t.student_id, 'SCHOOL', today) FROM photo_tags t WHERE t.attachment_id = attachment
$$;
-- A photo is shown while every child on it has the permission: a revoked one hides it at once, everywhere, and a child who was deleted hides it for good.
CREATE FUNCTION photo_hidden(attachment uuid, today date) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM photo_children(attachment, today) c WHERE c.consent IS NOT TRUE) AND EXISTS (
        SELECT 1 FROM announcement_attachments f JOIN announcements a USING (announcement_id) WHERE f.attachment_id = attachment AND a.state <> 'DRAFT')
$$;

-- The lists of children: the column of the class is the one of the school.
DELETE FROM child_list_columns c WHERE c.field_key = 'permissions.class' AND EXISTS (SELECT 1 FROM child_list_columns o WHERE o.list_id = c.list_id AND o.field_key = 'permissions.school');
UPDATE child_list_columns SET field_key = 'permissions.school' WHERE field_key = 'permissions.class';
UPDATE child_lists SET narrowed = array_replace(narrowed, 'permissions.class', 'permissions.school') WHERE 'permissions.class' = ANY(narrowed);

DELETE FROM notifications WHERE kind IN ('comm.photo_consent_revoked', 'comm.photo_consent_decided', 'comm.photo_consent_again');
DELETE FROM background_jobs j USING comm_sendings s WHERE j.kind = 'comm.send' AND s.kind = 'comm.photo_consent_again' AND j.idempotency_key = 'comm.send:' || s.sending_id;
DELETE FROM comm_sendings WHERE kind = 'comm.photo_consent_again';
