-- +goose NO TRANSACTION
-- +goose Up
-- Damage map (#187): marks for damage, rust and leaks on a vehicle outline,
-- placed by view and a position relative to the drawing. A mark may point at
-- the condition finding it was recorded in; deleting the finding or its
-- report keeps the mark without the link. attachments is rebuilt as in 00050
-- (foreign keys off, outside the transaction) with every column and index it
-- has now, plus mark photos as a new owner.
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE damage_marks (
    id         INTEGER PRIMARY KEY,
    vehicle_id INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    view       TEXT    NOT NULL CHECK (view IN ('top', 'left', 'right', 'front', 'rear')),
    pos_x      REAL    NOT NULL CHECK (pos_x BETWEEN 0 AND 1),
    pos_y      REAL    NOT NULL CHECK (pos_y BETWEEN 0 AND 1),
    kind       TEXT    NOT NULL CHECK (kind IN ('damage', 'rust', 'leak')),
    note       TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    fixed      INTEGER NOT NULL DEFAULT 0 CHECK (fixed IN (0, 1)),
    finding_id INTEGER REFERENCES condition_findings (id) ON DELETE SET NULL,
    created_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

CREATE INDEX idx_damage_marks_vehicle ON damage_marks (vehicle_id, created_at DESC, id DESC);
CREATE INDEX idx_damage_marks_finding ON damage_marks (finding_id) WHERE finding_id IS NOT NULL;

CREATE TABLE attachments_new (
    id                   INTEGER PRIMARY KEY,
    storage_key          TEXT    NOT NULL UNIQUE,
    original_name        TEXT    NOT NULL CHECK (length(original_name) <= 255),
    mime_type            TEXT    NOT NULL CHECK (mime_type IN ('image/jpeg', 'image/png', 'image/webp', 'image/heic', 'image/heif', 'application/pdf', 'application/zip')),
    size_bytes           INTEGER NOT NULL,
    purpose              TEXT    NOT NULL DEFAULT 'file' CHECK (purpose IN ('file', 'avatar')),
    vehicle_id           INTEGER REFERENCES vehicles (id) ON DELETE CASCADE,
    service_log_id       INTEGER REFERENCES service_logs (id) ON DELETE CASCADE,
    repair_log_id        INTEGER REFERENCES repair_logs (id) ON DELETE CASCADE,
    spec_entry_id        INTEGER REFERENCES vehicle_spec_entries (id) ON DELETE CASCADE,
    caption              TEXT    NOT NULL DEFAULT '',
    uploaded_by          INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at           TEXT    NOT NULL,
    accessory_id         INTEGER REFERENCES accessories (id) ON DELETE CASCADE,
    work_log_entry_id    INTEGER REFERENCES repair_work_log (id) ON DELETE SET NULL,
    tyre_set_id          INTEGER REFERENCES tyre_sets (id) ON DELETE CASCADE,
    condition_area_id    INTEGER REFERENCES condition_report_areas (id) ON DELETE CASCADE,
    condition_finding_id INTEGER REFERENCES condition_findings (id) ON DELETE CASCADE,
    inspection_id        INTEGER REFERENCES inspections (id) ON DELETE CASCADE,
    photo_phase          TEXT    CHECK (photo_phase IS NULL OR photo_phase IN ('before', 'after')),
    damage_mark_id       INTEGER REFERENCES damage_marks (id) ON DELETE CASCADE,
    CHECK ((vehicle_id IS NOT NULL) + (service_log_id IS NOT NULL) + (repair_log_id IS NOT NULL) + (spec_entry_id IS NOT NULL) + (accessory_id IS NOT NULL) + (tyre_set_id IS NOT NULL)
           + (condition_area_id IS NOT NULL) + (condition_finding_id IS NOT NULL) + (inspection_id IS NOT NULL) + (damage_mark_id IS NOT NULL) = 1),
    CHECK ((purpose = 'avatar') = (vehicle_id IS NOT NULL)),
    CHECK ((photo_phase IS NOT NULL) = (condition_finding_id IS NOT NULL))
);

INSERT INTO attachments_new (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
                             repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id,
                             tyre_set_id, condition_area_id, condition_finding_id, inspection_id, photo_phase)
SELECT id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
       repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id,
       tyre_set_id, condition_area_id, condition_finding_id, inspection_id, photo_phase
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
CREATE INDEX idx_attachments_condition_area ON attachments (condition_area_id) WHERE condition_area_id IS NOT NULL;
CREATE INDEX idx_attachments_condition_finding ON attachments (condition_finding_id) WHERE condition_finding_id IS NOT NULL;
CREATE INDEX idx_attachments_inspection ON attachments (inspection_id) WHERE inspection_id IS NOT NULL;
CREATE INDEX idx_attachments_damage_mark ON attachments (damage_mark_id) WHERE damage_mark_id IS NOT NULL;

COMMIT;

PRAGMA foreign_keys = ON;
