-- Nobody reads or writes these: the bands stand per level (level_workload_bands), who of the team reads the preparation in the released parts of the year. No year has been released
-- by a click yet; who does it will stand with the release.
ALTER TABLE school_settings DROP COLUMN workload_bands, DROP COLUMN preparation_readers;
ALTER TABLE academic_years DROP COLUMN released_by;
