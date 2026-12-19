-- +goose Up
-- A vehicle's spare wheel (#236): one record per vehicle, separate from tyre
-- sets since it is never swapped, has no axles and no tread history. Kind
-- none records that the vehicle carries no spare (repair kit, run-flats).

CREATE TABLE tyre_spare_wheels (
    id                  INTEGER PRIMARY KEY,
    vehicle_id          INTEGER NOT NULL UNIQUE REFERENCES vehicles (id) ON DELETE CASCADE,
    kind                TEXT    NOT NULL CHECK (kind IN ('full_size', 'space_saver', 'none')),
    brand               TEXT    NOT NULL DEFAULT '',
    model               TEXT    NOT NULL DEFAULT '',
    size                TEXT    NOT NULL DEFAULT '',
    dot                 TEXT    NOT NULL DEFAULT '',
    tread_mm            REAL CHECK (tread_mm IS NULL OR (tread_mm >= 0 AND tread_mm <= 50)),
    wheel_type          TEXT CHECK (wheel_type IS NULL OR wheel_type IN ('steel', 'alloy', 'other')),
    wheel_size          TEXT    NOT NULL DEFAULT '',
    location            TEXT CHECK (location IS NULL OR location IN ('trunk', 'underneath', 'tailgate', 'roof', 'other')),
    pressure_bar        REAL CHECK (pressure_bar IS NULL OR (pressure_bar > 0 AND pressure_bar <= 10)),
    max_speed_kmh       INTEGER CHECK (max_speed_kmh IS NULL OR (max_speed_kmh >= 1 AND max_speed_kmh <= 400)),
    purchase_date       TEXT,
    purchase_cost_cents INTEGER CHECK (purchase_cost_cents IS NULL OR purchase_cost_cents >= 0),
    last_checked_on     TEXT,
    notes               TEXT    NOT NULL DEFAULT '',
    created_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at          TEXT    NOT NULL,
    updated_at          TEXT    NOT NULL
);
