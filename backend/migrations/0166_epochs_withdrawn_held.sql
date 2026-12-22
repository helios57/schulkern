-- 0166_epochs_withdrawn_held: only a held place ends as WITHDRAWN (issue #105, feature epochs; REQ-CUST-ACAD-012, -047;
-- DATA-MODEL, enrolments). Earlier builds also wrote WITHDRAWN when an entry that still waited was removed while its epoch ran,
-- so the reports would count it as withdrawn. This corrects the rows whose own columns prove that they waited; a row that leaves
-- a doubt stays (DATA-MODEL names those). The previous binary reads REMOVED as before.
-- A row is used again when the student enrols again (UNIQUE plan and offering), so its columns speak of its last entry only: they
-- prove that this entry never held a place, not that no earlier entry of the row did.
--
-- PENDING: nobody decided it, and it carries a note, which only a waiting entry keeps, or the family entered it with a warning
-- (what staff enter or move with a warning can be held without a decision, so an audit row of theirs leaves a doubt; also an older
-- one of an earlier entry, so the family's own waiting entry without a note after it stays WITHDRAWN).
-- WAITLISTED: its position is behind the places of its draw run; a promotion clears the position. A completion sheet proves
-- that the place was held.
UPDATE enrolments en
   SET cancel_reason = 'REMOVED', row_version = row_version + 1
 WHERE en.cancel_reason = 'WITHDRAWN' AND NOT en.trial
   AND NOT EXISTS (SELECT 1 FROM module_completions c WHERE c.enrolment_id = en.enrolment_id)
   AND ((en.decided_at IS NULL
         AND (en.student_note IS NOT NULL
              OR (cardinality(en.warnings) > 0 AND en.entered_by IS NULL AND en.override_at IS NULL
                  AND NOT EXISTS (SELECT 1 FROM admin_audit_log a JOIN epoch_plans pl ON pl.student_id = a.subject_id
                                  WHERE pl.plan_id = en.plan_id AND a.related_id = en.offering_id
                                    AND a.action IN ('ENROLLED_ON_BEHALF', 'ENROLLED_OVER_MAXIMUM', 'ENROLMENT_MOVED')))))
        OR EXISTS (SELECT 1 FROM draw_runs d WHERE d.draw_run_id = en.draw_run_id AND en.draw_position > d.places));
