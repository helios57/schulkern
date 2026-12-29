-- 0708_epochs_copied_enrolments_seen: what came with a copy stands in the plan of the family like any other enrolment (issue #586; REQ-CUST-ACAD-104).
-- The column enrolments.quiet stays: it says that the family hears nothing of it before the coach confirms the plan. places_taken and waitlist_end stay
-- too: they count everybody, also a child a pickup restriction keeps from the caller.
DROP FUNCTION plan_unseen(uuid);
DROP FUNCTION enrolment_picked(uuid, uuid);
DROP FUNCTION student_family(uuid, uuid, date);

-- Whether staff submitted the plan as it is: a family that did nothing with a plan of copied enrolments does not hear that it came back.
ALTER TABLE epoch_plans ADD COLUMN submitted_on_behalf boolean NOT NULL DEFAULT false;
