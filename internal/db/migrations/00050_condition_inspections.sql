-- +goose NO TRANSACTION
-- +goose Up
-- Condition reports and inspections (#186): condition reports with fixed
-- areas, findings and wear measurements; optional periodic technical
-- inspections per vehicle with user-defined types, results and defects. Both
-- are their own records (Constitution II); a finding or defect points at the
-- repair project made from it. attachments is rebuilt as in 00044 and
-- odometer_readings as in 00048 (foreign keys off, outside the transaction)
-- with every column and index they have now, plus the new owners.
PRAGMA foreign_keys = OFF;

BEGIN;

ALTER TABLE vehicles ADD COLUMN inspection_tracking INTEGER NOT NULL DEFAULT 0 CHECK (inspection_tracking IN (0, 1));

CREATE TABLE condition_reports (
    id                   INTEGER PRIMARY KEY,
    vehicle_id           INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    report_date          TEXT    NOT NULL,
    odometer_km          INTEGER CHECK (odometer_km IS NULL OR odometer_km >= 0),
    title                TEXT    NOT NULL DEFAULT '' CHECK (length(title) <= 120),
    notes                TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 5000),
    tread_front_left_mm  REAL    CHECK (tread_front_left_mm IS NULL OR tread_front_left_mm BETWEEN 0 AND 50),
    tread_front_right_mm REAL    CHECK (tread_front_right_mm IS NULL OR tread_front_right_mm BETWEEN 0 AND 50),
    tread_rear_left_mm   REAL    CHECK (tread_rear_left_mm IS NULL OR tread_rear_left_mm BETWEEN 0 AND 50),
    tread_rear_right_mm  REAL    CHECK (tread_rear_right_mm IS NULL OR tread_rear_right_mm BETWEEN 0 AND 50),
    tread_front_mm       REAL    CHECK (tread_front_mm IS NULL OR tread_front_mm BETWEEN 0 AND 50),
    tread_rear_mm        REAL    CHECK (tread_rear_mm IS NULL OR tread_rear_mm BETWEEN 0 AND 50),
    pad_front_mm         REAL    CHECK (pad_front_mm IS NULL OR pad_front_mm BETWEEN 0 AND 50),
    pad_rear_mm          REAL    CHECK (pad_rear_mm IS NULL OR pad_rear_mm BETWEEN 0 AND 50),
    disc_front_mm        REAL    CHECK (disc_front_mm IS NULL OR disc_front_mm BETWEEN 0 AND 100),
    disc_rear_mm         REAL    CHECK (disc_rear_mm IS NULL OR disc_rear_mm BETWEEN 0 AND 100),
    created_by           INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at           TEXT    NOT NULL,
    updated_at           TEXT    NOT NULL
);

CREATE INDEX idx_condition_reports_vehicle_date ON condition_reports (vehicle_id, report_date DESC, id DESC);

CREATE TABLE condition_report_areas (
    id        INTEGER PRIMARY KEY,
    report_id INTEGER NOT NULL REFERENCES condition_reports (id) ON DELETE CASCADE,
    area      TEXT    NOT NULL CHECK (area IN ('body_paint', 'interior', 'underbody_rust', 'leaks', 'tyres', 'brakes')),
    rating    TEXT    NOT NULL DEFAULT 'not_checked' CHECK (rating IN ('good', 'fair', 'poor', 'not_checked')),
    note      TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    UNIQUE (report_id, area)
);

CREATE TABLE condition_findings (
    id            INTEGER PRIMARY KEY,
    area_id       INTEGER NOT NULL REFERENCES condition_report_areas (id) ON DELETE CASCADE,
    description   TEXT    NOT NULL CHECK (length(trim(description)) >= 1 AND length(description) <= 500),
    fixed         INTEGER NOT NULL DEFAULT 0 CHECK (fixed IN (0, 1)),
    repair_log_id INTEGER REFERENCES repair_logs (id) ON DELETE SET NULL,
    sort_order    INTEGER NOT NULL,
    created_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at    TEXT    NOT NULL,
    updated_at    TEXT    NOT NULL
);

CREATE INDEX idx_condition_findings_area ON condition_findings (area_id, sort_order);
CREATE INDEX idx_condition_findings_repair_log ON condition_findings (repair_log_id) WHERE repair_log_id IS NOT NULL;

-- Inspection types, intervals and results are the user's own; torq knows no
-- national rules (Hard Non-Goal "No compliance tracking").
CREATE TABLE inspection_types (
    id              INTEGER PRIMARY KEY,
    vehicle_id      INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    name            TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 60),
    interval_months INTEGER NOT NULL CHECK (interval_months BETWEEN 1 AND 120),
    lead_days       INTEGER NOT NULL DEFAULT 30 CHECK (lead_days BETWEEN 0 AND 365),
    created_at      TEXT    NOT NULL,
    updated_at      TEXT    NOT NULL
);

CREATE UNIQUE INDEX idx_inspection_types_vehicle_name ON inspection_types (vehicle_id, name COLLATE NOCASE);

CREATE TABLE inspections (
    id                 INTEGER PRIMARY KEY,
    inspection_type_id INTEGER NOT NULL REFERENCES inspection_types (id) ON DELETE CASCADE,
    vehicle_id         INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    inspection_date    TEXT    NOT NULL,
    odometer_km        INTEGER CHECK (odometer_km IS NULL OR odometer_km >= 0),
    result             TEXT    NOT NULL CHECK (result IN ('passed', 'passed_with_defects', 'failed')),
    next_due_date      TEXT    CHECK (next_due_date IS NULL OR next_due_date >= inspection_date),
    notes              TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 5000),
    created_by         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at         TEXT    NOT NULL,
    updated_at         TEXT    NOT NULL
);

CREATE INDEX idx_inspections_vehicle_date ON inspections (vehicle_id, inspection_date DESC, id DESC);
CREATE INDEX idx_inspections_type_date ON inspections (inspection_type_id, inspection_date DESC, id DESC);

CREATE TABLE inspection_defects (
    id            INTEGER PRIMARY KEY,
    inspection_id INTEGER NOT NULL REFERENCES inspections (id) ON DELETE CASCADE,
    description   TEXT    NOT NULL CHECK (length(trim(description)) >= 1 AND length(description) <= 300),
    repair_log_id INTEGER REFERENCES repair_logs (id) ON DELETE SET NULL,
    sort_order    INTEGER NOT NULL
);

CREATE INDEX idx_inspection_defects_inspection ON inspection_defects (inspection_id, sort_order);
CREATE INDEX idx_inspection_defects_repair_log ON inspection_defects (repair_log_id) WHERE repair_log_id IS NOT NULL;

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
    CHECK ((vehicle_id IS NOT NULL) + (service_log_id IS NOT NULL) + (repair_log_id IS NOT NULL) + (spec_entry_id IS NOT NULL) + (accessory_id IS NOT NULL) + (tyre_set_id IS NOT NULL)
           + (condition_area_id IS NOT NULL) + (condition_finding_id IS NOT NULL) + (inspection_id IS NOT NULL) = 1),
    CHECK ((purpose = 'avatar') = (vehicle_id IS NOT NULL)),
    CHECK ((photo_phase IS NOT NULL) = (condition_finding_id IS NOT NULL))
);

INSERT INTO attachments_new (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
                             repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id,
                             tyre_set_id)
SELECT id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, service_log_id,
       repair_log_id, spec_entry_id, caption, uploaded_by, created_at, accessory_id, work_log_entry_id,
       tyre_set_id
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

CREATE TABLE odometer_readings_new (
    id                    INTEGER PRIMARY KEY,
    vehicle_id            INTEGER NOT NULL REFERENCES vehicles (id) ON DELETE CASCADE,
    reading_date          TEXT    NOT NULL,
    odometer_km           INTEGER NOT NULL CHECK (odometer_km >= 0),
    source                TEXT    NOT NULL CHECK (source IN ('initial', 'quick_update', 'service_log', 'repair_completion', 'reminder_done', 'fuel_fill_up', 'condition_report', 'inspection')),
    created_at            TEXT    NOT NULL,
    service_log_id        INTEGER REFERENCES service_logs (id) ON DELETE CASCADE,
    repair_log_id         INTEGER REFERENCES repair_logs (id) ON DELETE CASCADE,
    original_odometer_km  INTEGER CHECK (original_odometer_km >= 0),
    original_reading_date TEXT,
    corrected_at          TEXT,
    deleted_at            TEXT,
    note                  TEXT    NOT NULL DEFAULT '',
    fuel_fill_up_id       INTEGER REFERENCES fuel_fill_ups (id) ON DELETE CASCADE,
    condition_report_id   INTEGER REFERENCES condition_reports (id) ON DELETE CASCADE,
    inspection_id         INTEGER REFERENCES inspections (id) ON DELETE CASCADE
);

INSERT INTO odometer_readings_new (id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id,
                                   repair_log_id, original_odometer_km, original_reading_date, corrected_at,
                                   deleted_at, note, fuel_fill_up_id)
SELECT id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id,
       repair_log_id, original_odometer_km, original_reading_date, corrected_at,
       deleted_at, note, fuel_fill_up_id
FROM odometer_readings;

DROP TABLE odometer_readings;

ALTER TABLE odometer_readings_new RENAME TO odometer_readings;

CREATE INDEX odometer_readings_vehicle ON odometer_readings (vehicle_id, reading_date, odometer_km);
CREATE INDEX idx_odometer_readings_fuel_fill_up ON odometer_readings (fuel_fill_up_id) WHERE fuel_fill_up_id IS NOT NULL;
CREATE INDEX idx_odometer_readings_condition_report ON odometer_readings (condition_report_id) WHERE condition_report_id IS NOT NULL;
CREATE INDEX idx_odometer_readings_inspection ON odometer_readings (inspection_id) WHERE inspection_id IS NOT NULL;

-- An inspection type has at most one reminder, kept in step with its latest
-- inspection by the inspections service.
ALTER TABLE reminders ADD COLUMN inspection_type_id INTEGER REFERENCES inspection_types (id) ON DELETE CASCADE;
CREATE UNIQUE INDEX idx_reminders_inspection_type ON reminders (inspection_type_id) WHERE inspection_type_id IS NOT NULL;

-- Whoever may see, change or delete repair projects may do the same with
-- condition reports; whoever may see, change or delete service log entries
-- may do the same with inspections; whoever may edit a vehicle may switch its
-- inspection tracking. The Administrator role's permissions aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'repairs.view' THEN 'condition_reports.view'
                    WHEN 'repairs.write' THEN 'condition_reports.write'
                    ELSE 'condition_reports.delete'
                END
FROM role_permissions
WHERE permission IN ('repairs.view', 'repairs.write', 'repairs.delete');

INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'service_logs.view' THEN 'inspections.view'
                    WHEN 'service_logs.write' THEN 'inspections.write'
                    ELSE 'inspections.delete'
                END
FROM role_permissions
WHERE permission IN ('service_logs.view', 'service_logs.write', 'service_logs.delete');

INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, 'inspection_tracking.manage' FROM role_permissions WHERE permission = 'vehicles.edit';

COMMIT;

PRAGMA foreign_keys = ON;
