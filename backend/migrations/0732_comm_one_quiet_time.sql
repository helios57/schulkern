-- 0732_comm_one_quiet_time: the school sets one quiet time for all teachers (REQ-CUST-COMM-004), and nobody reads or answers messages in the place of a
-- colleague who is away (REQ-CUST-COMM-014, issue 586). What waited for a stand-in goes to the teacher at the same time; the answers a stand-in wrote stay as
-- hers. The automatic answers go: they name somebody who does not read any more.
ALTER TABLE comm_settings
    -- When messages to a teacher wait. No times: no quiet hours at night; quiet_weekend: Saturday and Sunday are quiet all day.
    ADD COLUMN quiet_from    time    DEFAULT '17:30',
    ADD COLUMN quiet_until   time    DEFAULT '07:30',
    ADD COLUMN quiet_weekend boolean NOT NULL DEFAULT true,
    ADD CHECK ((quiet_from IS NULL) = (quiet_until IS NULL)),
    ADD CHECK (quiet_from <> quiet_until);
UPDATE comm_settings SET quiet_from = q.starts_at, quiet_until = q.ends_at, quiet_weekend = q.weekend FROM quiet_hours q WHERE q.user_id IS NULL;
DROP TABLE quiet_hours;
DROP SEQUENCE quiet_hours_version;

DELETE FROM messages WHERE automatic;
ALTER TABLE messages DROP COLUMN automatic, DROP COLUMN absence_id, DROP COLUMN for_user_id;
DROP TABLE out_of_office;
DROP SEQUENCE out_of_office_version;
DROP TABLE auto_replies;

ALTER TABLE message_deliveries DROP CONSTRAINT message_deliveries_pkey;
UPDATE message_deliveries SET user_id = seat_user_id WHERE user_id <> seat_user_id;
ALTER TABLE message_deliveries DROP COLUMN seat_user_id, DROP COLUMN waits, ADD PRIMARY KEY (message_id, user_id);

DELETE FROM background_jobs WHERE kind = 'comm.absence';
DELETE FROM notifications WHERE kind IN ('comm.stand_in', 'comm.stand_in_over', 'comm.back', 'comm.delegate_away', 'comm.delegate_gone', 'comm.delegate_gone_office',
    'comm.message_waits', 'comm.message_for');
