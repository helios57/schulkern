-- 0171_meals_sites_and_single_meals: the meal weekdays per site, the site of a subscription, and single meals (slice 3A.2;
-- REQ-CUST-OPS-003, REQ-CUST-OPS-004; UJ-03.S12, S16, E12; DATA-MODEL §4). The previous binary does not read the new columns; it
-- writes neither a site nor an extra meal, which the new columns allow.
ALTER TABLE meal_settings
    ADD COLUMN staff_price_rappen bigint NOT NULL DEFAULT 475 CHECK (staff_price_rappen BETWEEN 0 AND 100000 AND staff_price_rappen % 5 = 0),
    ADD COLUMN cost_centre        text   NOT NULL DEFAULT 'Verpflegung' CHECK (cost_centre <> '' AND char_length(cost_centre) <= 60);

-- The weekdays on which a site serves lunch (bit 0 Monday … bit 4 Friday, 0 for none). A site without a row serves Monday to Friday; the
-- row without a site stands for a school that has none.
CREATE TABLE meal_weekdays (
    site_id  uuid     REFERENCES sites (site_id) ON DELETE CASCADE,
    weekdays smallint NOT NULL CHECK (weekdays BETWEEN 0 AND 31),
    UNIQUE NULLS NOT DISTINCT (site_id)
);
COMMENT ON TABLE meal_weekdays IS 'retention: NONE (no personal data)';

-- A subscription belongs to a site: the one of the student's class unless staff choose another. NULL in a school without sites.
ALTER TABLE meal_subscriptions ADD COLUMN site_id uuid REFERENCES sites (site_id);
CREATE INDEX meal_subscriptions_site ON meal_subscriptions (site_id);

-- A single meal outside the subscription is an extra day: its menu, its site and its line. Without one the row is a cancelled day.
ALTER TABLE meal_day_overrides
    ADD COLUMN extra   boolean NOT NULL DEFAULT false,
    ADD COLUMN menu    text    CHECK (menu IN ('STANDARD', 'VEGETARIAN', 'VEGAN')),
    ADD COLUMN site_id uuid    REFERENCES sites (site_id),
    ADD COLUMN line_id uuid    REFERENCES billable_lines (line_id),
    ADD CONSTRAINT meal_day_overrides_extra_check CHECK (extra = (menu IS NOT NULL) AND (extra OR (cancelled_at IS NOT NULL AND line_id IS NULL)));
CREATE INDEX meal_day_overrides_site ON meal_day_overrides (site_id) WHERE site_id IS NOT NULL;
