-- 0201_core_logo_stored: a logo just under the 200 KB of an upload is no longer refused because the server writes it again a little
-- larger (REQ-CUST-GOV-022; UJ-11.S7). The limit of the upload stays; the column gets room for the PNG as it is stored. The previous
-- binary stores at most 200 KB, which the new CHECK allows.
ALTER TABLE school_settings DROP CONSTRAINT school_settings_logo_check;
ALTER TABLE school_settings ADD CONSTRAINT school_settings_logo_check CHECK (octet_length(logo) BETWEEN 1 AND 1048576);
