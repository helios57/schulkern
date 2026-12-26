-- 0610_core_year_parts_children: the parts that name children, the coaches and the classes of the next school year (REQ-CUST-GOV-079, -080; UJ-07.S41 to
-- S44, E40).

-- The child an entry of COACHES or CLASSES is; NULL for an entry of another part. With it whoever a pickup restriction names finds the row nowhere
-- (people.Keeper), and it goes with the child. state of these parts is schulkern.core.v1.YearPartChild.
ALTER TABLE year_part_told ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_told_student_idx ON year_part_told (student_id);
ALTER TABLE year_part_feedback ADD COLUMN student_id uuid REFERENCES students (student_id) ON DELETE CASCADE;
CREATE INDEX year_part_feedback_student_idx ON year_part_feedback (student_id);
