-- 0402_safety_broadcast_templates: the school's own texts for an urgent message to everybody (feature safety, slice 6C.0;
-- REQ-CUST-SAFE-007; UJ-09.S70, E70; DATA-MODEL §3). Sending them is slice 7A.6. The one template of a new school is a start the school
-- admin changes or removes. The previous binary neither reads nor writes these tables.

CREATE TABLE broadcast_templates (
    template_id uuid        PRIMARY KEY DEFAULT uuidv7(),
    name        text        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 80),
    removed_at  timestamptz,
    row_version bigint      NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX broadcast_templates_name ON broadcast_templates (lower(name)) WHERE removed_at IS NULL;
COMMENT ON TABLE broadcast_templates IS 'retention: NONE (no personal data)';

CREATE TABLE broadcast_template_texts (
    template_id uuid NOT NULL REFERENCES broadcast_templates (template_id) ON DELETE CASCADE,
    locale      text NOT NULL CHECK (locale IN ('de-CH', 'fr-CH', 'it-CH', 'en')),
    title       text NOT NULL CHECK (btrim(title) <> '' AND char_length(title) <= 120),
    body        text NOT NULL CHECK (btrim(body) <> '' AND char_length(body) <= 2000),
    PRIMARY KEY (template_id, locale)
);
COMMENT ON TABLE broadcast_template_texts IS 'retention: NONE (no personal data)';

-- What a new school starts with, and what the nightly reset of the demo puts back.
CREATE FUNCTION broadcast_first_template() RETURNS void LANGUAGE sql AS $$
WITH t AS (INSERT INTO broadcast_templates (name) VALUES ('Schule geschlossen') RETURNING template_id)
INSERT INTO broadcast_template_texts (template_id, locale, title, body)
SELECT template_id, locale, title, body FROM t, (VALUES
    ('de-CH', 'Schule heute geschlossen', 'Die Schule bleibt heute geschlossen. Behalten Sie Ihr Kind bitte zu Hause.'),
    ('fr-CH', 'École fermée aujourd''hui', 'L''école reste fermée aujourd''hui. Veuillez garder votre enfant à la maison.'),
    ('it-CH', 'Scuola chiusa oggi', 'La scuola resta chiusa oggi. Vi preghiamo di tenere vostro figlio a casa.'),
    ('en', 'School closed today', 'The school stays closed today. Please keep your child at home.')) v (locale, title, body);
$$;
SELECT broadcast_first_template();
