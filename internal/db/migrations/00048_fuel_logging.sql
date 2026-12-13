-- +goose NO TRANSACTION
-- +goose Up
-- Fuel logging per vehicle (#184): a per-vehicle switch, fill-ups in their
-- own table (Constitution II), an economy unit preference, and readings that
-- a fill-up owns. odometer_readings is rebuilt as in 00044 (foreign keys off,
-- outside the transaction) with every column and index it has now, plus the
-- new source and the fill-up owner.
PRAGMA foreign_keys = OFF;

BEGIN;

ALTER TABLE vehicles ADD COLUMN fuel_logging INTEGER NOT NULL DEFAULT 0 CHECK (fuel_logging IN (0, 1));

CREATE TABLE fuel_fill_ups (
    id                INTEGER PRIMARY KEY,
    vehicle_id        INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    fill_date         TEXT    NOT NULL,
    odometer_km       INTEGER CHECK (odometer_km IS NULL OR odometer_km >= 0),
    volume_ml         INTEGER NOT NULL CHECK (volume_ml BETWEEN 1 AND 2000000),
    price_per_l_cents REAL    CHECK (price_per_l_cents IS NULL OR (price_per_l_cents >= 0 AND price_per_l_cents <= 100000)),
    total_cost_cents  INTEGER CHECK (total_cost_cents IS NULL OR total_cost_cents BETWEEN 0 AND 100000000),
    full_tank         INTEGER NOT NULL DEFAULT 1 CHECK (full_tank IN (0, 1)),
    missed_previous   INTEGER NOT NULL DEFAULT 0 CHECK (missed_previous IN (0, 1)),
    notes             TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    created_by        INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at        TEXT    NOT NULL,
    updated_at        TEXT    NOT NULL
);

CREATE INDEX idx_fuel_fill_ups_vehicle_date ON fuel_fill_ups (vehicle_id, fill_date DESC, id DESC);

CREATE TABLE odometer_readings_new (
    id                    INTEGER PRIMARY KEY,
    vehicle_id            INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    reading_date          TEXT    NOT NULL,
    odometer_km           INTEGER NOT NULL CHECK (odometer_km >= 0),
    source                TEXT    NOT NULL CHECK (source IN ('initial', 'quick_update', 'service_log', 'repair_completion', 'reminder_done', 'fuel_fill_up')),
    created_at            TEXT    NOT NULL,
    service_log_id        INTEGER REFERENCES service_logs (id) ON DELETE CASCADE,
    repair_log_id         INTEGER REFERENCES repair_logs (id) ON DELETE CASCADE,
    original_odometer_km  INTEGER CHECK (original_odometer_km >= 0),
    original_reading_date TEXT,
    corrected_at          TEXT,
    deleted_at            TEXT,
    note                  TEXT    NOT NULL DEFAULT '',
    fuel_fill_up_id       INTEGER REFERENCES fuel_fill_ups (id) ON DELETE CASCADE
);

INSERT INTO odometer_readings_new (id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id,
                                   repair_log_id, original_odometer_km, original_reading_date, corrected_at,
                                   deleted_at, note)
SELECT id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id,
       repair_log_id, original_odometer_km, original_reading_date, corrected_at,
       deleted_at, note
FROM odometer_readings;

DROP TABLE odometer_readings;

ALTER TABLE odometer_readings_new RENAME TO odometer_readings;

CREATE INDEX odometer_readings_vehicle ON odometer_readings (vehicle_id, reading_date, odometer_km);
CREATE INDEX idx_odometer_readings_fuel_fill_up ON odometer_readings (fuel_fill_up_id) WHERE fuel_fill_up_id IS NOT NULL;

ALTER TABLE users ADD COLUMN fuel_economy_unit TEXT NOT NULL DEFAULT 'l_per_100km'
    CHECK (fuel_economy_unit IN ('l_per_100km', 'km_per_l', 'mpg_us', 'mpg_uk'));
ALTER TABLE instance_settings ADD COLUMN default_fuel_economy_unit TEXT NOT NULL DEFAULT 'l_per_100km'
    CHECK (default_fuel_economy_unit IN ('l_per_100km', 'km_per_l', 'mpg_us', 'mpg_uk'));

-- Whoever may see, change or delete service log entries may do the same with
-- fill-ups; whoever may edit a vehicle may switch its fuel logging. The
-- Administrator role's permissions aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'service_logs.view' THEN 'fuel.view'
                    WHEN 'service_logs.write' THEN 'fuel.write'
                    ELSE 'fuel.delete'
                END
FROM role_permissions
WHERE permission IN ('service_logs.view', 'service_logs.write', 'service_logs.delete');

INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, 'fuel_logging.manage' FROM role_permissions WHERE permission = 'vehicles.edit';

COMMIT;

PRAGMA foreign_keys = ON;
