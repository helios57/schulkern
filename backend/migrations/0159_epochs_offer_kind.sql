-- 0159_epochs_offer_kind: the sixth kind of a module, OFFER (*Modulform Angebot*), and the Art chosen at the module (wishes
-- #184 and #354; REQ-CUST-ACAD-007, -039; UJ-14.S33, S34, E33; ADR-27, DATA-MODEL §4). An OFFER is a course of interest:
-- its offerings always have a fixed time (checked by the service, which locks the module) and it has no weekly hours, like
-- STUDY_TIME, but it is evaluated like every other module. The previous binary neither writes the kind nor reads the column.

ALTER TABLE modules DROP CONSTRAINT modules_kind_check;
ALTER TABLE modules ADD CONSTRAINT modules_kind_check
    CHECK (kind IN ('GUIDED', 'GUIDED_TASKS', 'TASKS', 'SELF', 'STUDY_TIME', 'OFFER'));
ALTER TABLE modules DROP CONSTRAINT modules_check;
ALTER TABLE modules ADD CONSTRAINT modules_check CHECK ((kind IN ('STUDY_TIME', 'OFFER')) = (workload_ws IS NULL));

-- The label of the Art its offerings take over, by name: the Arten belong to a grid, a module to none. NULL is none.
ALTER TABLE modules ADD COLUMN type_label text CHECK (btrim(type_label) <> '' AND char_length(type_label) <= 30);

ALTER TABLE offering_types DROP CONSTRAINT offering_types_kind_check;
ALTER TABLE offering_types ADD CONSTRAINT offering_types_kind_check
    CHECK (kind IN ('GUIDED', 'GUIDED_TASKS', 'TASKS', 'SELF', 'STUDY_TIME', 'OFFER'));
