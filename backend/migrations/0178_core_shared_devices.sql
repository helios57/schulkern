-- 0178_core_shared_devices: what the review of the paired tablets asked for (slice 3A.5; REQ-CUST-GOV-020; UJ-11.S6, E27): the list names
-- the kind of device and its browser, and whoever signs in personally on a shared tablet is signed out after a short time without use. The
-- previous binary neither reads nor writes the new columns.
ALTER TABLE device_codes ADD COLUMN device text NOT NULL DEFAULT '', ADD COLUMN browser text NOT NULL DEFAULT '';
ALTER TABLE device_pairings ADD COLUMN device text NOT NULL DEFAULT '', ADD COLUMN browser text NOT NULL DEFAULT '';
ALTER TABLE school_settings ADD COLUMN device_person_minutes integer NOT NULL DEFAULT 15 CHECK (device_person_minutes BETWEEN 5 AND 240);
-- The minutes without use after which this session ends; NULL for a session on the person's own device.
ALTER TABLE auth_sessions ADD COLUMN idle_minutes integer CHECK (idle_minutes > 0);
