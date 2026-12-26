-- 0620_core_demo_seed_stamp: which example data a test instance holds (REQ-TECH-QA-012; UJ-13.S6). `schulkern demo-reset` writes the stamp
-- of its binary when everything is loaded; `demo-reset --if-unseeded`, which runs with every rollout, loads the data again when the stamp of
-- its binary is another one. No row: loaded by a binary without a stamp, or not to the end. The previous binary neither reads nor writes it.
CREATE TABLE demo_seed_stamp (
    only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    stamp text NOT NULL CHECK (stamp <> ''),
    loaded_at timestamptz NOT NULL
);

COMMENT ON TABLE demo_seed_stamp IS 'retention: NONE (no personal data: the checksum of the example data of a test instance)';
