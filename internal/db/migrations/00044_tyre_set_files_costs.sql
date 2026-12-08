-- +goose NO TRANSACTION
-- +goose Up
-- Tyre sets take attachments, record the wheels (rims) cost next to the tyres
-- cost, and a swap may point at the service log entry it was done in (#146).
-- purchase_cost_cents keeps its name and now means the cost of the tyres.
-- attachments is rebuilt as in 00038 (foreign keys off, outside the
-- transaction) with every column and index it has now, plus the tyre set owner.
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE attachments_new (
    id                INTEGER PRIMARY KEY,
    storage_key       TEXT    NOT NULL UNIQUE,
    original_name     TEXT    NOT NULL CHECK (length(original_name) <= 255),
    mime_type         TEXT    NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/webp', 'image/heic', 'image/heif', 'application/pdf', 'application/zip')),
    size_bytes        INTEGER NOT NULL,
    purpose           TEXT    NOT NULL DEFAULT 'file' CHECK (purpose IN ('file', 'avatar')),
    vehicle_id        INTEGER REFERENCES vehicles (id) ON DELETE CASCADE,
    service_log_id    INTEGER REFERENCES service_logs (id) ON DELETE CASCADE,
    repair_log_id     INTEGER REFERENCES repair_logs (id) ON DELETE CASCADE,
    spec_entry_id     INTEGER REFERENCES vehicle_spec_entries (id) ON DELETE CASCADE,
    caption           TEXT    NOT NULL DEFAULT '',
    uploaded_by       INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at        TEXT    NOT NULL,
    accessory_id      INTEGER REFERENCES accessories (id) ON DELETE CASCADE,
    work_log_entry_id INTEGER REFERENCES repair_work_log (id) ON DELETE SET NULL,
    tyre_set_id       INTEGER REFERENCES tyre_sets (id) ON DELETE CASCADE,
    CHECK ((vehicle_id IS NOT NULL) + (service_log_id IS NOT NULL) + (repair_log_id IS NOT NULL) + (spec_entry_id IS NOT NULL) + (accessory_id IS NOT NULL) + (tyre_set_id IS NOT NULL) = 1),
    CHECK ((purpose = 'avatar') = (vehicle_id IS NOT NULL))
);

INSERT INTO attachments_new (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
                             repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id)
SELECT id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
       repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id
FROM attachments;

DROP TABLE attachments;

ALTER TABLE attachments_new RENAME TO attachments;

CREATE UNIQUE INDEX attachments_one_avatar ON attachments (vehicle_id) WHERE purpose = 'avatar';
CREATE INDEX attachments_service_log ON attachments (service_log_id);
CREATE INDEX attachments_repair_log ON attachments (repair_log_id);
CREATE INDEX attachments_spec_entry ON attachments (spec_entry_id);
CREATE INDEX attachments_accessory ON attachments (accessory_id);
CREATE INDEX idx_attachments_work_log_entry ON attachments (work_log_entry_id) WHERE work_log_entry_id IS NOT NULL;
CREATE INDEX attachments_tyre_set ON attachments (tyre_set_id);

ALTER TABLE tyre_sets ADD COLUMN wheels_cost_cents INTEGER CHECK (wheels_cost_cents IS NULL OR wheels_cost_cents >= 0);

-- A swap may reference the service log entry it was done in; the two stay
-- separate records (Constitution II).
ALTER TABLE tyre_swaps ADD COLUMN service_log_id INTEGER REFERENCES service_logs (id) ON DELETE SET NULL;
CREATE INDEX idx_tyre_swaps_service_log ON tyre_swaps (service_log_id) WHERE service_log_id IS NOT NULL;

COMMIT;

PRAGMA foreign_keys = ON;
