-- +goose NO TRANSACTION
-- +goose Up
-- Accessories fitted to a vehicle after purchase (#56): their own records,
-- separate from the service logbook and projects (Constitution II).
--
-- attachments gets a fifth owner, which changes its one-owner CHECK, so it
-- is rebuilt as in 00012 (foreign keys off, outside the transaction).
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE accessories (
    id                      INTEGER PRIMARY KEY,
    vehicle_id              INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    name                    TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    manufacturer            TEXT    NOT NULL DEFAULT '' CHECK (length(manufacturer) <= 120),
    model                   TEXT    NOT NULL DEFAULT '' CHECK (length(model) <= 120),
    part_number             TEXT    NOT NULL DEFAULT '' CHECK (length(part_number) <= 64),
    supplier                TEXT    NOT NULL DEFAULT '' CHECK (length(supplier) <= 120),
    purchased_on            TEXT,
    installed_on            TEXT    NOT NULL,
    removed_on              TEXT,
    warranty_until          TEXT,
    installed_odometer_km   INTEGER CHECK (installed_odometer_km >= 0),
    -- The hours are shown only while the meter exists.
    installed_hour_meter_id INTEGER REFERENCES hour_meters (id) ON DELETE SET NULL,
    installed_hours_tenths  INTEGER CHECK (installed_hours_tenths BETWEEN 0 AND 9999999),
    part_cost_cents         INTEGER CHECK (part_cost_cents >= 0),
    installation_cost_cents INTEGER CHECK (installation_cost_cents >= 0),
    notes                   TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 10000),
    created_by              INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at              TEXT    NOT NULL,
    updated_at              TEXT    NOT NULL
);

CREATE INDEX accessories_vehicle ON accessories (vehicle_id, installed_on DESC);

CREATE TABLE attachments_new (
    id             INTEGER PRIMARY KEY,
    storage_key    TEXT    NOT NULL UNIQUE,
    original_name  TEXT    NOT NULL CHECK (length(original_name) <= 255),
    mime_type      TEXT    NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/webp', 'image/heic', 'image/heif', 'application/pdf')),
    size_bytes     INTEGER NOT NULL,
    purpose        TEXT    NOT NULL DEFAULT 'file' CHECK (purpose IN ('file', 'avatar')),
    vehicle_id     INTEGER REFERENCES vehicles (id) ON DELETE CASCADE,
    service_log_id INTEGER REFERENCES service_logs (id) ON DELETE CASCADE,
    repair_log_id  INTEGER REFERENCES repair_logs (id) ON DELETE CASCADE,
    spec_entry_id  INTEGER REFERENCES vehicle_spec_entries (id) ON DELETE CASCADE,
    caption        TEXT    NOT NULL DEFAULT '',
    uploaded_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at     TEXT    NOT NULL,
    accessory_id   INTEGER REFERENCES accessories (id) ON DELETE CASCADE,
    CHECK ((vehicle_id IS NOT NULL) + (service_log_id IS NOT NULL) + (repair_log_id IS NOT NULL) + (spec_entry_id IS NOT NULL) + (accessory_id IS NOT NULL) = 1),
    CHECK ((purpose = 'avatar') = (vehicle_id IS NOT NULL))
);

INSERT INTO attachments_new (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
                             repair_log_id, spec_entry_id, caption, uploaded_by, created_at)
SELECT id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
       repair_log_id, spec_entry_id, caption, uploaded_by, created_at
FROM attachments;

DROP TABLE attachments;

ALTER TABLE attachments_new RENAME TO attachments;

CREATE UNIQUE INDEX attachments_one_avatar ON attachments (vehicle_id) WHERE purpose = 'avatar';
CREATE INDEX attachments_service_log ON attachments (service_log_id);
CREATE INDEX attachments_repair_log ON attachments (repair_log_id);
CREATE INDEX attachments_spec_entry ON attachments (spec_entry_id);
CREATE INDEX attachments_accessory ON attachments (accessory_id);

-- Public links show accessories only when the owner turns this on.
ALTER TABLE vehicle_shares ADD COLUMN include_accessories INTEGER NOT NULL DEFAULT 0 CHECK (include_accessories IN (0, 1));

-- Whoever may see, change or delete service entries may do the same with
-- accessories. The Administrator role's permissions aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'service_logs.view' THEN 'accessories.view'
                    WHEN 'service_logs.write' THEN 'accessories.write'
                    ELSE 'accessories.delete'
                END
FROM role_permissions
WHERE permission IN ('service_logs.view', 'service_logs.write', 'service_logs.delete');

COMMIT;

PRAGMA foreign_keys = ON;
