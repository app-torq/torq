-- +goose Up
-- Tyre and wheel sets, seasonal swap history, and tread depth measurements (#104):
-- their own records per vehicle, separate from service logs and repair logs (Constitution II).

CREATE TABLE tyre_sets (
    id                  INTEGER PRIMARY KEY,
    vehicle_id          INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    name                TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 120),
    season              TEXT    NOT NULL CHECK (season IN ('summer', 'winter', 'all_season', 'other')),
    brand               TEXT    NOT NULL DEFAULT '',
    model               TEXT    NOT NULL DEFAULT '',
    size_front          TEXT    NOT NULL DEFAULT '',
    size_rear           TEXT    NOT NULL DEFAULT '',
    dot_front           TEXT    NOT NULL DEFAULT '',
    dot_rear            TEXT    NOT NULL DEFAULT '',
    wheel_details       TEXT    NOT NULL DEFAULT '',
    storage_location    TEXT    NOT NULL DEFAULT '',
    purchase_date       TEXT,
    purchase_cost_cents INTEGER CHECK (purchase_cost_cents IS NULL OR purchase_cost_cents >= 0),
    retired             INTEGER NOT NULL DEFAULT 0 CHECK (retired IN (0, 1)),
    notes               TEXT    NOT NULL DEFAULT '',
    created_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at          TEXT    NOT NULL,
    updated_at          TEXT    NOT NULL
);

CREATE INDEX idx_tyre_sets_vehicle ON tyre_sets (vehicle_id);

-- Swap constraint (at least one of mounted_set_id / unmounted_set_id non-null) is
-- enforced in the domain layer so ON DELETE SET NULL on tyre_sets can clear one
-- side before orphaned swaps are deleted in the same transaction.
CREATE TABLE tyre_swaps (
    id               INTEGER PRIMARY KEY,
    vehicle_id       INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    mounted_set_id   INTEGER REFERENCES tyre_sets (id) ON DELETE SET NULL,
    unmounted_set_id INTEGER REFERENCES tyre_sets (id) ON DELETE SET NULL,
    swapped_on       TEXT    NOT NULL,
    odometer_km      INTEGER CHECK (odometer_km IS NULL OR odometer_km >= 0),
    hour_meter_id    INTEGER REFERENCES hour_meters (id) ON DELETE SET NULL,
    hours_tenths     INTEGER CHECK (hours_tenths IS NULL OR hours_tenths >= 0),
    notes            TEXT    NOT NULL DEFAULT '',
    created_by       INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at       TEXT    NOT NULL,
    updated_at       TEXT    NOT NULL
);

CREATE INDEX idx_tyre_swaps_vehicle_date ON tyre_swaps (vehicle_id, swapped_on DESC, id DESC);

CREATE TABLE tyre_tread_measurements (
    id             INTEGER PRIMARY KEY,
    tyre_set_id    INTEGER NOT NULL REFERENCES tyre_sets (id) ON DELETE CASCADE,
    measured_on    TEXT    NOT NULL,
    odometer_km    INTEGER CHECK (odometer_km IS NULL OR odometer_km >= 0),
    hour_meter_id  INTEGER REFERENCES hour_meters (id) ON DELETE SET NULL,
    hours_tenths   INTEGER CHECK (hours_tenths IS NULL OR hours_tenths >= 0),
    front_left_mm  REAL CHECK (front_left_mm IS NULL OR (front_left_mm >= 0 AND front_left_mm <= 50)),
    front_right_mm REAL CHECK (front_right_mm IS NULL OR (front_right_mm >= 0 AND front_right_mm <= 50)),
    rear_left_mm   REAL CHECK (rear_left_mm IS NULL OR (rear_left_mm >= 0 AND rear_left_mm <= 50)),
    rear_right_mm  REAL CHECK (rear_right_mm IS NULL OR (rear_right_mm >= 0 AND rear_right_mm <= 50)),
    front_mm       REAL CHECK (front_mm IS NULL OR (front_mm >= 0 AND front_mm <= 50)),
    rear_mm        REAL CHECK (rear_mm IS NULL OR (rear_mm >= 0 AND rear_mm <= 50)),
    notes          TEXT    NOT NULL DEFAULT '',
    created_by     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL
);

CREATE INDEX idx_tyre_tread_set_date ON tyre_tread_measurements (tyre_set_id, measured_on DESC, id DESC);

-- Public links show tyre sets and swaps only when the owner turns this on.
ALTER TABLE vehicle_shares ADD COLUMN include_tyres INTEGER NOT NULL DEFAULT 0 CHECK (include_tyres IN (0, 1));

-- Whoever may see, change or delete accessories may do the same with tyres.
-- The Administrator role's permissions aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'accessories.view' THEN 'tyres.view'
                    WHEN 'accessories.write' THEN 'tyres.write'
                    ELSE 'tyres.delete'
                END
FROM role_permissions
WHERE permission IN ('accessories.view', 'accessories.write', 'accessories.delete');
