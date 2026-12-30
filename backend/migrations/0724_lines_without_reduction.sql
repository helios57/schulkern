-- 0724_lines_without_reduction: no line has a percentage reduction any more (issue 586); what one cost stands in its amount and its calculation.
ALTER TABLE billable_lines DROP COLUMN discount_percent;
