-- 0229_core_request_reasons: whoever joins the open request of another person keeps her own message (ADR-23; REQ-CUST-GOV-021; UJ-04.E8).

-- The messages of also_requested_by, in the same order; '' for none, and a missing entry (a row of the previous binary) is none.
ALTER TABLE override_requests ADD COLUMN also_reasons text[] NOT NULL DEFAULT '{}';
