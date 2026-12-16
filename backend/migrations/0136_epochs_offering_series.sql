-- 0136_epochs_offering_series: the series (*Reihe*) of the offerings of one module in several epochs of one school year
-- (slice 2D.22; REQ-CUST-ACAD-046; UJ-14.S28, E26, UJ-15.S41; ADR-24, ADR-27). An offering stays one row per epoch; the
-- series links them. whole_year is the switch *Nur für alle Epochen* (slice 2D.23): false in every row until then. At most
-- one offering of an epoch belongs to a series, and an offering of another module than the series' own cannot. The
-- previous binary neither reads nor writes the table or the column.

CREATE TABLE offering_series (
    series_id        uuid        PRIMARY KEY DEFAULT uuidv7(),
    module_id        uuid        NOT NULL REFERENCES modules (module_id),
    academic_year_id uuid        NOT NULL REFERENCES academic_years (academic_year_id),
    whole_year       boolean     NOT NULL DEFAULT false,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    UNIQUE (series_id, module_id)
);
COMMENT ON TABLE offering_series IS 'retention: ACADEMIC (the series of the offerings of one module in several epochs)';

ALTER TABLE module_offerings ADD COLUMN series_id uuid;
ALTER TABLE module_offerings
    ADD CONSTRAINT module_offerings_series_fkey FOREIGN KEY (series_id, module_id) REFERENCES offering_series (series_id, module_id);
CREATE UNIQUE INDEX module_offerings_series_epoch_idx ON module_offerings (series_id, epoch_id) WHERE series_id IS NOT NULL;
