-- Written, but read by nothing: the ticks of the letters before date_letter_receipts, who sent a reminder of a year report (the notice names her),
-- the size of a print and who last saved a menu.
DROP TABLE date_letters;
ALTER TABLE year_report_reminders DROP COLUMN reminded_by;
-- Takes its CHECK with it.
ALTER TABLE year_report_prints DROP COLUMN pdf_bytes;
ALTER TABLE year_report_prints ADD CHECK ((state = 'READY') = (pdf_sha256 IS NOT NULL AND expires_at IS NOT NULL));
ALTER TABLE menus DROP COLUMN updated_by;
