-- REQ-CUST-ACAD-114: an offering without children that a special day covers does not take place, and nobody keeps it any more.
DELETE FROM offering_covers WHERE decision = 'KEPT';
ALTER TABLE offering_covers DROP CONSTRAINT offering_covers_decision_check, ADD CONSTRAINT offering_covers_decision_check CHECK (decision IN ('DROPPED', 'SUBSTITUTE'));
