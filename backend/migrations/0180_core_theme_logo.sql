-- 0180_core_theme_logo: the school's logo and the version of the school theme (slice 5A.1; REQ-CUST-GOV-022, REQ-TECH-RPC-012,
-- ADR-26; UJ-11.S7). The theme itself stays in school_settings.theme (Protobuf schulkern.core.v1.SchoolTheme, NULL for the
-- default theme). The previous binary neither reads nor writes the new columns and serves the default theme.
ALTER TABLE school_settings
    ADD COLUMN logo          bytea  CHECK (octet_length(logo) BETWEEN 1 AND 204800),
    ADD COLUMN theme_version bigint NOT NULL DEFAULT 0;
