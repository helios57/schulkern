-- 0401_care_offers: the groups of the after-school care with places, times and price (feature care, slice 6C.0; REQ-CUST-OPS-010, -017;
-- UJ-03.S72, E72; DATA-MODEL §3). The bookings come with slice 6C.5. The previous binary neither reads nor writes this table.

-- weekdays: bit 0 Monday … bit 4 Friday. A TERM group runs on school days, a HOLIDAY block on the weekdays from first_day to last_day,
-- also when the school is closed. price_rappen is the price of one booked day.
CREATE TABLE care_offers (
    offer_id     uuid        PRIMARY KEY DEFAULT uuidv7(),
    name         text        NOT NULL CHECK (btrim(name) <> '' AND char_length(name) <= 60),
    kind         text        NOT NULL CHECK (kind IN ('TERM', 'HOLIDAY')),
    site_id      uuid        REFERENCES sites (site_id) ON DELETE SET NULL,
    weekdays     smallint    NOT NULL CHECK (weekdays BETWEEN 1 AND 31),
    starts_at    time        NOT NULL,
    ends_at      time        NOT NULL,
    places       smallint    NOT NULL CHECK (places BETWEEN 1 AND 500),
    price_rappen bigint      NOT NULL CHECK (price_rappen BETWEEN 0 AND 100000 AND price_rappen % 5 = 0),
    first_day    date,
    last_day     date,
    archived_at  timestamptz,
    row_version  bigint      NOT NULL DEFAULT 1,
    CHECK (starts_at < ends_at),
    CHECK (first_day <= last_day),
    CHECK (kind = 'TERM' OR num_nonnulls(first_day, last_day) = 2)
);
CREATE UNIQUE INDEX care_offers_name ON care_offers (lower(name), coalesce(site_id, '00000000-0000-0000-0000-000000000000')) WHERE archived_at IS NULL;
COMMENT ON TABLE care_offers IS 'retention: NONE (no personal data)';
