-- 0143_epochs_catalog_scopes: the level and the site a teacher or the school admin narrows *Alle Module der Schule* and the
-- offerings of an epoch to (slice 2E.8, feature epochs; REQ-CUST-ACAD-049; UJ-16.S43, S44, E35, E36). One row per person is her
-- saved choice, also all levels and all sites (both NULL); without a row the choice follows from her class. The choice stands
-- for the time grids of that level and site, so it needs no column on a module or an offering. A removed level or site turns to
-- all (ON DELETE SET NULL). The previous binary neither reads nor writes the table.

CREATE TABLE catalog_scopes (
    user_id    uuid        PRIMARY KEY REFERENCES users (user_id) ON DELETE CASCADE,
    level_id   uuid        REFERENCES school_levels (level_id) ON DELETE SET NULL,
    site_id    uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL
);

COMMENT ON TABLE catalog_scopes IS 'retention: OPERATIONAL (a person''s own view setting; no personal data beyond the person)';
