-- 0107_epochs_module_archive: archived modules (slice 2A.9, feature epochs; REQ-CUST-ACAD-029;
-- UJ-14.S23, E14; DATA-MODEL §4). A module that was offered is archived, never deleted: NULL is in
-- use, a timestamp is the moment it was archived. The previous binary neither reads nor writes it.
ALTER TABLE modules ADD COLUMN archived_at timestamptz;
