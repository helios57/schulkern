-- 0703_plans_no_requests: a removal after the window, a place over the maximum and the cancel of an offering with enrolments are no requests
-- any more (issue 586): whoever may not decide reads whom to talk to. The requests of these kinds, open and decided, go.
DELETE FROM override_requests WHERE kind IN ('epochs.withdraw', 'epochs.enrol_over_maximum', 'epochs.cancel_offering');
