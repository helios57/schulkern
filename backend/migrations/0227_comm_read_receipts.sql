-- 0227_comm_read_receipts: who opened an announcement (feature comm, slice 8A.2; REQ-CUST-COMM-001; UJ-04.S9; DATA-MODEL §3).
-- One row per person; a household has read an announcement once one of its guardians who are told has opened it, so a household that is
-- entered or changed later needs no change here.
CREATE TABLE read_receipts (
    announcement_id uuid        NOT NULL REFERENCES announcements (announcement_id) ON DELETE CASCADE,
    user_id         uuid        NOT NULL REFERENCES users (user_id) ON DELETE CASCADE,
    first_read_at   timestamptz NOT NULL,
    PRIMARY KEY (announcement_id, user_id)
);
COMMENT ON TABLE read_receipts IS 'retention: OPERATIONAL';
