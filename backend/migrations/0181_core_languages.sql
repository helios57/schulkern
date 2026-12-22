-- 0181_core_languages: the languages the school offers and its default language (slice 5A.3; REQ-CUST-GOV-024,
-- REQ-CUST-COMM-010; UJ-17.S21, E9, E22). Every existing installation keeps all four with German as the default. The previous
-- binary neither reads nor writes the columns; an account it creates keeps its language until the languages change again.
ALTER TABLE school_settings
    ADD COLUMN languages        text[] NOT NULL DEFAULT '{de-CH,fr-CH,it-CH,en}',
    ADD COLUMN default_language text   NOT NULL DEFAULT 'de-CH',
    ADD CONSTRAINT school_settings_languages CHECK (
        cardinality(languages) > 0 AND languages <@ '{de-CH,fr-CH,it-CH,en}'::text[] AND default_language = ANY (languages));
