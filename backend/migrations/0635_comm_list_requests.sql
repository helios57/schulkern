-- 0635_comm_list_requests: the request to the parents to fill in the own fields of a list of children (feature comm, slice 9B.22; REQ-CUST-GOV-094, REQ-CUST-COMM-002;
-- UJ-17.S213, S214, E213 to E216; DATA-MODEL §3). It is an announcement of its own kind with a last day for the answer; the answers stand on the list (0634).

-- list_id: the list with the questions; a list that is deleted takes its open request back first. hint_days: how many days before the last day the owner is reminded that
-- answers are missing, 0 for never; hinted_for is the last day for which that has happened.
ALTER TABLE announcements
    ADD COLUMN list_id    uuid     REFERENCES child_lists (list_id) ON DELETE SET NULL,
    ADD COLUMN hint_days  smallint NOT NULL DEFAULT 3 CHECK (hint_days BETWEEN 0 AND 30),
    ADD COLUMN hinted_for date,
    DROP CONSTRAINT announcements_kind_check,
    DROP CONSTRAINT announcements_cancelled_check,
    DROP CONSTRAINT announcements_consent_check,
    ADD CONSTRAINT announcements_kind_check CHECK (kind IN ('LETTER', 'EVENT', 'CONSENT', 'REQUEST')),
    ADD CONSTRAINT announcements_cancelled_check CHECK (state <> 'CANCELLED' OR kind <> 'LETTER'),
    ADD CONSTRAINT announcements_consent_check
        CHECK ((kind = 'CONSENT') = (consent_question IS NOT NULL) AND (kind IN ('CONSENT', 'REQUEST')) = (answer_until IS NOT NULL)),
    ADD CONSTRAINT announcements_list_check CHECK (list_id IS NULL OR kind = 'REQUEST');
-- A list asks its families once at a time.
CREATE UNIQUE INDEX announcements_list_idx ON announcements (list_id) WHERE state = 'PUBLISHED';
CREATE INDEX announcements_list_all_idx ON announcements (list_id);
