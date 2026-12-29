-- 0705_epochs_no_import_runs: the import of the existing modules and offerings is a command of the binary (REQ-CUST-ACAD-022,
-- #586), whose report is its output; no page reads the stored runs any more. The imported modules and offerings keep their IDs.
DELETE FROM sync_runs WHERE kind = 'catalog';
