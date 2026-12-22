-- 0173_meals_menu_and_staff: the diet and allergen tags of core, the weekly menu with its declared allergens, and the staff and guest
-- meals (slice 3A.4; REQ-CUST-OPS-005, REQ-CUST-OPS-013, REQ-CUST-OPS-014; UJ-03.S5, S9, E17; ADR-23, ADR-24, DATA-MODEL §2 and §4). The
-- previous binary neither reads nor writes these tables.

-- Core: the consent-gated projection for kitchen, care and trips (DATA-MODEL §2). One row per student and allergen group of the Swiss
-- food information ordinance (LIV, groups 1 to 14 in its order); no diagnosis and no other medical detail. Without a consent that
-- stands (consented_at set, revoked_at not) no feature shows it.
CREATE TABLE student_diet_tags (
    student_id       uuid        NOT NULL REFERENCES students (student_id) ON DELETE CASCADE,
    allergen         smallint    NOT NULL CHECK (allergen BETWEEN 1 AND 14),
    life_threatening boolean     NOT NULL DEFAULT false,
    consented_at     timestamptz,
    revoked_at       timestamptz,
    created_at       timestamptz NOT NULL,
    PRIMARY KEY (student_id, allergen),
    CHECK (revoked_at IS NULL OR consented_at IS NOT NULL)
);
COMMENT ON TABLE student_diet_tags IS 'retention: OPERATIONAL (goes with the student; which allergen group, whether life-threatening, and the consent)';

-- The menu of a week (its Monday): a draft until it is published. row_version guards the form of the week.
CREATE TABLE menus (
    week_start   date        PRIMARY KEY CHECK (extract(isodow FROM week_start) = 1),
    published_at timestamptz,
    published_by uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_by   uuid        REFERENCES users (user_id) ON DELETE SET NULL,
    updated_at   timestamptz NOT NULL,
    row_version  bigint      NOT NULL DEFAULT 1
);
COMMENT ON TABLE menus IS 'retention: OPERATIONAL (who published the menu of a week and when)';

-- A dish per menu line and day. allergens NULL: not declared; empty: none of the 14 groups. The difference is never lost.
CREATE TABLE menu_dishes (
    week_start date       NOT NULL REFERENCES menus (week_start) ON DELETE CASCADE,
    meal_date  date       NOT NULL,
    menu       text       NOT NULL CHECK (menu IN ('STANDARD', 'VEGETARIAN', 'VEGAN')),
    dish       text       NOT NULL CHECK (dish <> '' AND char_length(dish) <= 200),
    allergens  smallint[] CHECK (allergens <@ ARRAY[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14]::smallint[]),
    PRIMARY KEY (meal_date, menu),
    CHECK (meal_date BETWEEN week_start AND week_start + 4)
);
COMMENT ON TABLE menu_dishes IS 'retention: NONE (no personal data)';

-- One meal of a staff member (STAFF) or of a guest she announces (GUEST: guest_name is what the kitchen reads). Its line in
-- billable_lines names it as the record it comes from (source_id). Cancelled after the cutoff the row and its line stay.
CREATE TABLE staff_meals (
    staff_meal_id  uuid        PRIMARY KEY DEFAULT uuidv7(),
    kind           text        NOT NULL CHECK (kind IN ('STAFF', 'GUEST')),
    user_id        uuid        NOT NULL REFERENCES users (user_id),
    guest_name     text        CHECK (guest_name <> '' AND char_length(guest_name) <= 80),
    menu           text        NOT NULL CHECK (menu IN ('STANDARD', 'VEGETARIAN', 'VEGAN')),
    meal_date      date        NOT NULL,
    site_id        uuid        REFERENCES sites (site_id),
    cancelled_at   timestamptz,
    created_at     timestamptz NOT NULL,
    row_version    bigint      NOT NULL DEFAULT 1,
    CHECK ((kind = 'GUEST') = (guest_name IS NOT NULL))
);
CREATE UNIQUE INDEX staff_meals_own ON staff_meals (user_id, meal_date) WHERE kind = 'STAFF' AND cancelled_at IS NULL;
CREATE INDEX staff_meals_date ON staff_meals (meal_date);
CREATE INDEX staff_meals_site ON staff_meals (site_id) WHERE site_id IS NOT NULL;
COMMENT ON TABLE staff_meals IS 'retention: OPERATIONAL (deleted one year after the end of its school year; the billing line stays)';
