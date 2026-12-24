-- 0431_health_emergency_list: the emergency list to hang up (feature health, slice 9B.16; REQ-CUST-GOV-071; UJ-06.S83, S84). The previous binary
-- neither reads nor writes the tables.

-- The foot of the printed list: the telephone number of the school (NULL while nobody entered it), the other emergency numbers and the sentence. NULL is the wording the list starts with, in the language of whoever prints.
CREATE TABLE emergency_list_settings (
    only_row    boolean PRIMARY KEY DEFAULT true CHECK (only_row),
    phone       text    CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'),
    numbers     text    CHECK (char_length(numbers) BETWEEN 1 AND 300),
    sentence    text    CHECK (char_length(sentence) BETWEEN 1 AND 300),
    row_version bigint  NOT NULL DEFAULT 1
);
COMMENT ON TABLE emergency_list_settings IS 'retention: OPERATIONAL (no personal data)';
INSERT INTO emergency_list_settings DEFAULT VALUES;

-- The last print of each list that was narrowed the same way. content is a digest of the children, the numbers and the versions of the texts on it,
-- never of a text: when the list has another one today, the print is out of date. The row goes when the list is taken down; who printed what and
-- when stays in the audit trail.
CREATE TABLE emergency_list_prints (
    print_id       uuid        PRIMARY KEY DEFAULT uuidv7(),
    site_id        uuid        REFERENCES sites (site_id) ON DELETE CASCADE,
    level_id       uuid        REFERENCES school_levels (level_id) ON DELETE CASCADE,
    class_id       uuid        REFERENCES classes (class_id) ON DELETE CASCADE,
    only_important boolean     NOT NULL,
    content        bytea       NOT NULL CHECK (octet_length(content) = 32),
    printed_by     uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    printed_at     timestamptz NOT NULL,
    UNIQUE NULLS NOT DISTINCT (site_id, level_id, class_id, only_important)
);
COMMENT ON TABLE emergency_list_prints IS 'retention: OPERATIONAL (until the list is printed anew or taken down; no child)';
