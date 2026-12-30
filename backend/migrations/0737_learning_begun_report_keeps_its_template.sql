-- A report that was begun keeps its template (REQ-CUST-ACAD-071), so none remembers the one it had before; nobody is reminded of a single field by hand.
-- What stands in a section of a template the report followed before has no page any more and goes with it. A finished version keeps its own copy.
DELETE FROM year_report_fields f USING year_reports r, year_report_blocks b, year_report_sections s
WHERE r.report_id = f.report_id AND b.block_id = f.block_id AND s.section_id = b.section_id AND s.template_id <> r.template_id;
DELETE FROM year_report_extras x USING year_reports r, year_report_sections s
WHERE r.report_id = x.report_id AND s.section_id = x.section_id AND s.template_id <> r.template_id;
DELETE FROM year_report_notes n USING year_reports r, year_report_sections s
WHERE r.report_id = n.report_id AND s.section_id = n.section_id AND s.template_id <> r.template_id;
ALTER TABLE year_reports DROP COLUMN previous_template_id;
DROP TABLE year_report_reminders;
DELETE FROM notifications WHERE kind = 'learning.year_report_reminded';
