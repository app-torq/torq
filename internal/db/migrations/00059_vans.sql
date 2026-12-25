-- +goose NO TRANSACTION
-- +goose Up
-- Vans (#259). vehicle_type no longer lists the types in a CHECK: SQLite
-- can't change a CHECK in place, so every new type would need a rebuild of
-- vehicles. The application validates the type (vehicles.Types); the database
-- only keeps it from being empty. The table is rebuilt once, as in 00051
-- (foreign keys off, outside the transaction).
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE vehicles_new (
    id                  INTEGER PRIMARY KEY,
    make                TEXT    NOT NULL CHECK (length(make) BETWEEN 1 AND 64),
    model               TEXT    NOT NULL CHECK (length(model) BETWEEN 1 AND 64),
    chassis_code        TEXT    NOT NULL DEFAULT '',
    model_year          INTEGER,
    engine_code         TEXT    NOT NULL DEFAULT '',
    vin                 TEXT    CHECK (vin IS NULL OR length(vin) BETWEEN 1 AND 32),
    license_plate       TEXT    CHECK (license_plate IS NULL OR length(license_plate) <= 16),
    current_odometer_km INTEGER NOT NULL CHECK (current_odometer_km >= 0),
    archived_at         TEXT,
    created_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at          TEXT    NOT NULL,
    updated_at          TEXT    NOT NULL,
    hsn                 TEXT    CHECK (hsn IS NULL OR (length(hsn) = 4 AND hsn NOT GLOB '*[^0-9]*')),
    tsn                 TEXT    CHECK (tsn IS NULL OR (length(tsn) = 3 AND tsn NOT GLOB '*[^0-9A-Z]*')),
    displacement_cc     INTEGER CHECK (displacement_cc IS NULL OR displacement_cc BETWEEN 1 AND 20000),
    power_kw            INTEGER CHECK (power_kw IS NULL OR power_kw BETWEEN 1 AND 2000),
    fuel_type           TEXT    CHECK (fuel_type IS NULL OR fuel_type IN ('diesel', 'petrol', 'hybrid', 'electric', 'lpg', 'cng', 'other')),
    odometer_unit       TEXT    NOT NULL DEFAULT 'km' CHECK (odometer_unit IN ('km', 'mi')),
    power_w             INTEGER CHECK (power_w IS NULL OR power_w BETWEEN 1 AND 2000000),
    displacement_unit   TEXT    CHECK (displacement_unit IN ('cc', 'l', 'ci')),
    power_unit          TEXT    CHECK (power_unit IN ('kw', 'ps', 'hp')),
    has_odometer        INTEGER NOT NULL DEFAULT 1 CHECK (has_odometer IN (0, 1)),
    vehicle_type        TEXT    NOT NULL DEFAULT 'car' CHECK (length(vehicle_type) > 0),
    fuel_logging        INTEGER NOT NULL DEFAULT 0 CHECK (fuel_logging IN (0, 1)),
    inspection_tracking INTEGER NOT NULL DEFAULT 0 CHECK (inspection_tracking IN (0, 1)),
    sold_on             TEXT,
    sold_odometer_km    INTEGER CHECK (sold_odometer_km IS NULL OR sold_odometer_km >= 0),
    sale_price_cents    INTEGER CHECK (sale_price_cents IS NULL OR sale_price_cents >= 0)
);

INSERT INTO vehicles_new (id, make, model, chassis_code, model_year, engine_code, vin, license_plate,
                          current_odometer_km, archived_at, created_by, created_at, updated_at, hsn, tsn,
                          displacement_cc, power_kw, fuel_type, odometer_unit, power_w, displacement_unit,
                          power_unit, has_odometer, vehicle_type, fuel_logging, inspection_tracking, sold_on,
                          sold_odometer_km, sale_price_cents)
SELECT id, make, model, chassis_code, model_year, engine_code, vin, license_plate,
       current_odometer_km, archived_at, created_by, created_at, updated_at, hsn, tsn,
       displacement_cc, power_kw, fuel_type, odometer_unit, power_w, displacement_unit,
       power_unit, has_odometer, vehicle_type, fuel_logging, inspection_tracking, sold_on,
       sold_odometer_km, sale_price_cents
FROM vehicles;

DROP TABLE vehicles;

ALTER TABLE vehicles_new RENAME TO vehicles;

-- The catalog is imported from the bundled seed, so its table starts empty.
DROP TABLE catalog_vehicles;

CREATE TABLE catalog_vehicles (
    id                INTEGER PRIMARY KEY,
    make              TEXT    NOT NULL,
    make_key          TEXT    NOT NULL,
    model             TEXT    NOT NULL,
    model_key         TEXT    NOT NULL,
    generation        TEXT    NOT NULL,
    generation_key    TEXT    NOT NULL,
    year_from         INTEGER,
    year_to           INTEGER,
    body              TEXT    NOT NULL DEFAULT '',
    engine            TEXT    NOT NULL,
    engine_key        TEXT    NOT NULL,
    engine_code       TEXT    NOT NULL DEFAULT '',
    displacement_cc   INTEGER,
    power_kw          INTEGER,
    fuel_type         TEXT    CHECK (fuel_type IS NULL OR fuel_type IN ('diesel', 'petrol', 'hybrid', 'electric', 'lpg', 'cng', 'other')),
    model_de          TEXT    NOT NULL DEFAULT '',
    model_de_key      TEXT    NOT NULL DEFAULT '',
    generation_de     TEXT    NOT NULL DEFAULT '',
    generation_de_key TEXT    NOT NULL DEFAULT '',
    vehicle_type      TEXT    NOT NULL DEFAULT 'car' CHECK (length(vehicle_type) > 0)
);

CREATE INDEX catalog_vehicles_make ON catalog_vehicles (make_key, make);
CREATE INDEX catalog_vehicles_model ON catalog_vehicles (make_key, model_key, model);
CREATE INDEX catalog_vehicles_generation ON catalog_vehicles (make_key, model_key, generation_key, generation, year_from, year_to);
CREATE INDEX catalog_vehicles_engine ON catalog_vehicles (make_key, model_key, generation_key, engine_key);
CREATE INDEX catalog_vehicles_type ON catalog_vehicles (vehicle_type, make_key, model_key);

-- Import the bundled seed again so vans arrive.
UPDATE catalog_meta SET seed_sha256 = '', bundled_sha256 = '' WHERE id = 1;

PRAGMA foreign_key_check;

COMMIT;

PRAGMA foreign_keys = ON;
