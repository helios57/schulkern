-- REQ-CUST-ACAD-018: no installation holds a sheet with a second attempt or a reason from before 0152, nor epochs that overlap from before 0644.
ALTER TABLE module_completions DROP COLUMN retake_on, DROP COLUMN retake_percent, DROP COLUMN late_reason;
UPDATE module_completions SET upgrades = '' WHERE upgrades IS NULL;
ALTER TABLE module_completions ALTER COLUMN upgrades SET DEFAULT '', ALTER COLUMN upgrades SET NOT NULL;

ALTER TABLE epochs DROP CONSTRAINT epochs_no_overlap;
ALTER TABLE epochs DROP COLUMN overlap_kept;
ALTER TABLE epochs ADD CONSTRAINT epochs_no_overlap EXCLUDE USING gist (academic_year_id WITH =, active_period WITH &&) WHERE (override_at IS NULL);
