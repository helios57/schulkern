-- 0105_epochs_module_rules: the rules of a module (slice 2A.3, feature epochs; REQ-CUST-ACAD-007;
-- UJ-14.S3, S4, E8, UJ-02.E3; DATA-MODEL §4, ADR-27). A rule never blocks an enrolment, it only
-- warns later (slice 2B.4). The previous binary neither reads nor writes this table.

-- GRADE_RANGE: HarmoS grades (0 playgroup, 1-11, 12 the 10th year), at most one per module, both
-- bounds set in the service. PREREQUISITE: one row per module that must have been attended before;
-- the service rejects a cycle in the same transaction (an advisory lock serializes the checks).
-- AGREEMENT: *Nur nach Absprache*, at most one per module.
CREATE TABLE module_rules (
    rule_id            uuid     PRIMARY KEY DEFAULT uuidv7(),
    module_id          uuid     NOT NULL REFERENCES modules (module_id) ON DELETE CASCADE,
    kind               text     NOT NULL CHECK (kind IN ('GRADE_RANGE', 'PREREQUISITE', 'AGREEMENT')),
    grade_from         smallint CHECK (grade_from BETWEEN 0 AND 12),
    grade_to           smallint CHECK (grade_to BETWEEN 0 AND 12),
    requires_module_id uuid     REFERENCES modules (module_id) ON DELETE CASCADE,
    CHECK (kind <> 'GRADE_RANGE' OR (grade_from IS NOT NULL AND grade_to IS NOT NULL AND grade_from <= grade_to)),
    CHECK (kind = 'GRADE_RANGE' OR (grade_from IS NULL AND grade_to IS NULL)),
    CHECK ((kind = 'PREREQUISITE') = (requires_module_id IS NOT NULL)),
    CHECK (requires_module_id IS DISTINCT FROM module_id)
);
CREATE UNIQUE INDEX module_rules_grade_idx ON module_rules (module_id) WHERE kind = 'GRADE_RANGE';
CREATE UNIQUE INDEX module_rules_agreement_idx ON module_rules (module_id) WHERE kind = 'AGREEMENT';
CREATE UNIQUE INDEX module_rules_prerequisite_idx ON module_rules (module_id, requires_module_id) WHERE kind = 'PREREQUISITE';
CREATE INDEX module_rules_requires_idx ON module_rules (requires_module_id) WHERE requires_module_id IS NOT NULL;

COMMENT ON TABLE module_rules IS 'retention: ACADEMIC (the rules of a module of the catalog)';
