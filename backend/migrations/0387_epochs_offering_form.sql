-- 0387_epochs_offering_form: the Modulform chosen at an offering (wish #427; REQ-CUST-ACAD-088; UJ-02.S112, S113, E106, E107; ADR-27,
-- DATA-MODEL §4). The module is only the template: module_offerings.kind holds the form of the offering when it differs from the
-- module's, and kind_chosen says that somebody chose it there. Without the mark, kind is what an offering of an ended epoch was held
-- with (0159). The previous binary reads kind already and never writes the mark.

ALTER TABLE module_offerings ADD COLUMN kind_chosen boolean NOT NULL DEFAULT false;
