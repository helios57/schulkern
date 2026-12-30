-- 0730_core_import_at_the_start: the import of the people fills the school at the start, afterwards Schulkern leads (REQ-CUST-GOV-009, issue 586). What is
-- stored stays as it stands, a corrected value too; what only served a sync that goes on goes: the local corrections, the marks "not in the file",
-- the time of the last sync and whether a class came from a file. A guardian is found by her email address, so she needs no ID of the source.
DROP TABLE field_overrides;

ALTER TABLE students DROP COLUMN external_synced_at, DROP COLUMN missing_since;
ALTER TABLE users DROP COLUMN external_synced_at, DROP COLUMN missing_since;
ALTER TABLE guardians DROP COLUMN external_source, DROP COLUMN external_id, DROP COLUMN external_synced_at;

-- A report of before lists corrections and missing people, and a dry run of before would not do what it showed.
DELETE FROM sync_runs;

CREATE OR REPLACE FUNCTION prepare_year(p_year uuid) RETURNS void LANGUAGE sql AS $$
    INSERT INTO classes (academic_year_id, name, site_id, class_teacher_user_id, places, copied_from)
    SELECT p_year, c.name, c.site_id, CASE WHEN staff_goes_before(c.class_teacher_user_id, lower(y.period)) THEN NULL ELSE c.class_teacher_user_id END,
           c.places, c.class_id
    FROM classes c JOIN academic_years b ON b.academic_year_id = c.academic_year_id JOIN academic_years y ON y.academic_year_id = p_year
    WHERE NOT year_released(p_year) AND c.archived_at IS NULL AND b.period @> year_base_day(p_year)
      AND NOT EXISTS (SELECT 1 FROM classes k WHERE k.academic_year_id = p_year AND k.copied_from = c.class_id)
    ON CONFLICT (academic_year_id, name) DO UPDATE SET copied_from = EXCLUDED.copied_from WHERE classes.copied_from IS NULL;

    INSERT INTO year_class_moves (academic_year_id, from_class_id, new_grade, to_class_id, proposed_class_id)
    SELECT p_year, g.class_id, g.grade, proposed_class(p_year, g.class_id, g.grade), proposed_class(p_year, g.class_id, g.grade)
    FROM (SELECT DISTINCT e.class_id, e.grade + 1 AS grade FROM student_enrollments e CROSS JOIN school_settings s
          WHERE NOT year_released(p_year) AND e.active_period @> year_base_day(p_year) AND e.grade < s.last_grade) g
    ON CONFLICT DO NOTHING;
$$;

ALTER TABLE classes DROP COLUMN from_import;
