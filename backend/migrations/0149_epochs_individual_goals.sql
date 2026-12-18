-- 0149_epochs_individual_goals: the individual learning goals of one participant (slice 2F.5, feature epochs; REQ-CUST-ACAD-031;
-- UJ-16.S28, E15, E16, E17, E18, E19). NULL: the participant uses the module's goals; an array (also an empty one): her own goals,
-- each at most 200 characters, at most 15. The previous binary neither reads nor writes the column (it has no default to keep).
ALTER TABLE enrolments
    ADD COLUMN individual_goals text[] CHECK (individual_goals IS NULL OR cardinality(individual_goals) <= 15);
