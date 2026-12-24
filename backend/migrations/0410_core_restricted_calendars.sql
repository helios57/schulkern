-- 0410_core_restricted_calendars: the child's own calendar link ends with a pickup restriction (core; slice 9B.2, REQ-CUST-SAFE-012, UJ-10.E50).
-- calendar_ended: this restriction ended one, so the page of the restrictions says that a new link is needed. The previous binary writes no column of
-- this name, so the default holds for it.
ALTER TABLE pickup_restrictions
    ADD COLUMN calendar_ended boolean NOT NULL DEFAULT false;
