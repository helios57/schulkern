-- 0397_core_school_start: the rule by which a child enters the first school year of the canton (REQ-CUST-GOV-068; UJ-17.S140, S141, E140): whoever has reached the
-- starting age on the cut-off day enters 1H in August of that year. It is the school's setting, never code, and only computes a hint for the school
-- admin: the class of a child is what the school decides. The defaults are the HarmoS rule (4 years on 31 July). The previous binary reads none of it.
ALTER TABLE school_settings
    ADD COLUMN start_cutoff_month smallint NOT NULL DEFAULT 7  CHECK (start_cutoff_month BETWEEN 1 AND 12),
    ADD COLUMN start_cutoff_day   smallint NOT NULL DEFAULT 31 CHECK (start_cutoff_day BETWEEN 1 AND 31),
    ADD COLUMN start_age          smallint NOT NULL DEFAULT 4  CHECK (start_age BETWEEN 3 AND 7);
