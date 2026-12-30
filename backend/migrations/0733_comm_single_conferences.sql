-- 0733_comm_single_conferences: beside a round a teacher offers one appointment for one child (REQ-CUST-COMM-006, -007; issue 586). Of the slots she offered
-- to a class, her coachees, a group or an offering what is booked stays, each as an appointment of its own; the free ones go with the series.
CREATE TEMPORARY TABLE single_conferences (new_id uuid PRIMARY KEY DEFAULT uuidv7(), old_id uuid, slot_id uuid, student_id uuid) ON COMMIT DROP;
INSERT INTO single_conferences (old_id, slot_id, student_id)
    SELECT c.series_id, s.slot_id, b.student_id
    FROM conference_series c JOIN conference_slots s USING (series_id) JOIN conference_bookings b ON b.slot_id = s.slot_id AND b.status = 'CONFIRMED'
    WHERE c.group_id IS NULL AND ((SELECT count(*) FROM conference_series_students x WHERE x.series_id = c.series_id) <> 1
        OR (SELECT count(*) FROM conference_slots y WHERE y.series_id = c.series_id AND NOT y.removed) <> 1);
INSERT INTO conference_series (series_id, teacher_user_id, audience_kind, day, room_id, minutes, separate_parents, created_by, created_at, round_id)
    SELECT n.new_id, c.teacher_user_id, 'GROUP', c.day, c.room_id, c.minutes, c.separate_parents, c.created_by, c.created_at, c.round_id
    FROM single_conferences n JOIN conference_series c ON c.series_id = n.old_id;
INSERT INTO conference_series_students (series_id, student_id, left_on)
    SELECT n.new_id, n.student_id, (SELECT x.left_on FROM conference_series_students x WHERE x.series_id = n.old_id AND x.student_id = n.student_id) FROM single_conferences n;
UPDATE conference_slots s SET series_id = n.new_id FROM single_conferences n WHERE s.slot_id = n.slot_id;
INSERT INTO conference_series_team (series_id, user_id, position)
    SELECT n.new_id, t.user_id, t.position FROM single_conferences n JOIN conference_series_team t ON t.series_id = n.old_id;

-- The look of the morning goes on for each of them (the payload is a protobuf StringValue with the ID).
CREATE TEMPORARY TABLE follow_jobs ON COMMIT DROP AS
    SELECT job_id, run_at, created_at, convert_from(substring(payload FROM 3), 'UTF8')::uuid AS series_id
    FROM background_jobs WHERE kind = 'comm.follow_conferences' AND status = 'QUEUED';
INSERT INTO background_jobs (feature, kind, payload, idempotency_key, status, run_at, created_at)
    SELECT 'comm', 'comm.follow_conferences', '\x0a24'::bytea || convert_to(n.new_id::text, 'UTF8'),
           'comm.follow_conferences:' || n.new_id || ':' || (j.run_at AT TIME ZONE 'Europe/Zurich')::date, 'QUEUED', j.run_at, j.created_at
    FROM single_conferences n JOIN follow_jobs j ON j.series_id = n.old_id;

DELETE FROM conference_series c WHERE c.group_id IS NULL AND NOT EXISTS (SELECT 1 FROM single_conferences n WHERE n.new_id = c.series_id)
    AND ((SELECT count(*) FROM conference_series_students x WHERE x.series_id = c.series_id) <> 1
        OR (SELECT count(*) FROM conference_slots y WHERE y.series_id = c.series_id AND NOT y.removed) <> 1);
DELETE FROM background_jobs WHERE job_id IN (SELECT j.job_id FROM follow_jobs j WHERE NOT EXISTS (SELECT 1 FROM conference_series c WHERE c.series_id = j.series_id));
DELETE FROM comm_sendings s WHERE kind = 'comm.conferences_open' AND NOT EXISTS (SELECT 1 FROM conference_series c WHERE c.series_id = s.related_id);
DELETE FROM notifications n WHERE kind = 'comm.conference_day_off'
    OR kind = 'comm.conferences_open' AND NOT EXISTS (SELECT 1 FROM conference_series c WHERE c.series_id = n.related_id);

ALTER TABLE conference_series DROP COLUMN audience_kind, DROP COLUMN audience_name, DROP COLUMN audience_ids;
ALTER TABLE conference_series_students DROP COLUMN offerings;
-- An appointment is for one household; who comes together in a round is settled per child.
ALTER TABLE comm_settings DROP COLUMN separate_conferences;
