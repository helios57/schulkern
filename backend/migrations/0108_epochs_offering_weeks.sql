-- 0108_epochs_offering_weeks: the week programme of an offering (slice 2A.10, feature epochs;
-- REQ-CUST-ACAD-030; UJ-14.S24, E16, E19, E20; DATA-MODEL §4). One row per school week that has a text:
-- week_start is the Monday of a calendar week overlapping the epoch; the five texts are optional, at
-- most 200 characters each; a row without any text is not stored (the service deletes it). Editable in
-- every state and tells nobody. The previous binary does not know the table.
CREATE TABLE offering_weeks (
    offering_id uuid NOT NULL REFERENCES module_offerings (offering_id) ON DELETE CASCADE,
    week_start  date NOT NULL CHECK (extract(isodow FROM week_start) = 1),
    topic       text NOT NULL DEFAULT '' CHECK (char_length(topic) <= 200),
    input       text NOT NULL DEFAULT '' CHECK (char_length(input) <= 200),
    tasks       text NOT NULL DEFAULT '' CHECK (char_length(tasks) <= 200),
    hand_in     text NOT NULL DEFAULT '' CHECK (char_length(hand_in) <= 200),
    time_needed text NOT NULL DEFAULT '' CHECK (char_length(time_needed) <= 200),
    CHECK (topic <> '' OR input <> '' OR tasks <> '' OR hand_in <> '' OR time_needed <> ''),
    PRIMARY KEY (offering_id, week_start)
);

COMMENT ON TABLE offering_weeks IS 'retention: ACADEMIC (the week programme of an offering)';
