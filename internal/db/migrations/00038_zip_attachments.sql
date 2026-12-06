-- +goose NO TRANSACTION
-- +goose Up
-- Spec entries take ZIP archives (#112), stored as is and never extracted.
-- SQLite can't alter a CHECK, so attachments is rebuilt as in 00026 (foreign
-- keys off, outside the transaction) with every column and index it has now.
-- Which owners may hold a ZIP is enforced by the application.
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
    CHECK ((vehicle_id IS NOT NULL) + (service_log_id IS NOT NULL) + (repair_log_id IS NOT NULL) + (spec_entry_id IS NOT NULL) + (accessory_id IS NOT NULL) = 1),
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

COMMIT;

PRAGMA foreign_keys = ON;
