-- 0179_core_line_days: a line names the days it bills, so a later correction bills exactly the days it is about, at their site
-- (REQ-CUST-OPS-004; DATA-MODEL §4). NULL for a line that bills no single days.
ALTER TABLE billable_lines ADD COLUMN service_days date[] CHECK (cardinality(service_days) = quantity);
COMMENT ON COLUMN billable_lines.service_days IS 'the days the line bills or credits, one per unit of the quantity; service_from and service_to are the first and the last of them';
