-- 0404_core_school_phone: the phone number of the school office (REQ-CUST-GOV-024, REQ-CUST-SAFE-012; UJ-03.E73): a page that asks a family
-- to talk to the school shows it instead of the address with which somebody signs in. The previous binary neither reads nor writes it.
ALTER TABLE school_settings ADD COLUMN phone text CHECK (phone ~ '^\+[1-9][0-9]{6,14}$');
