-- +goose Up
-- Tool inventory (#185): storage locations, the units in them (toolboxes,
-- cabinets, shelving) with a grid of compartments, and the tools filed there.
-- The inventory is its own record (Constitution II); repair projects link to
-- tools through repair_log_tools only. A tool sits in at most one place, a
-- unit or a compartment; deleting a level leaves the tools below it unstored.

CREATE TABLE tool_locations (
    id         INTEGER PRIMARY KEY,
    name       TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 200),
    notes      TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    position   INTEGER NOT NULL,
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

CREATE TABLE tool_units (
    id          INTEGER PRIMARY KEY,
    location_id INTEGER NOT NULL REFERENCES tool_locations (id) ON DELETE CASCADE,
    kind        TEXT    NOT NULL CHECK (kind IN ('toolbox', 'cabinet', 'shelving', 'wall', 'other')),
    name        TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 200),
    notes       TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    columns     INTEGER NOT NULL CHECK (columns BETWEEN 1 AND 50),
    rows        INTEGER NOT NULL CHECK (rows BETWEEN 1 AND 50),
    position    INTEGER NOT NULL,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

CREATE INDEX idx_tool_units_location_position ON tool_units (location_id, position);

-- Bounds within the unit's grid and overlaps are checked in internal/tools.
CREATE TABLE tool_compartments (
    id         INTEGER PRIMARY KEY,
    unit_id    INTEGER NOT NULL REFERENCES tool_units (id) ON DELETE CASCADE,
    kind       TEXT    NOT NULL CHECK (kind IN ('drawer', 'shelf', 'bin', 'other')),
    name       TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 200),
    notes      TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    col        INTEGER NOT NULL CHECK (col >= 0),
    row        INTEGER NOT NULL CHECK (row >= 0),
    col_span   INTEGER NOT NULL DEFAULT 1 CHECK (col_span >= 1),
    row_span   INTEGER NOT NULL DEFAULT 1 CHECK (row_span >= 1),
    created_at TEXT    NOT NULL,
    updated_at TEXT    NOT NULL
);

CREATE INDEX idx_tool_compartments_unit ON tool_compartments (unit_id);

CREATE TABLE tools (
    id             INTEGER PRIMARY KEY,
    name           TEXT    NOT NULL CHECK (length(trim(name)) >= 1 AND length(name) <= 200),
    category       TEXT    NOT NULL DEFAULT '' CHECK (length(category) <= 100),
    power_source   TEXT    NOT NULL DEFAULT '' CHECK (power_source IN ('', 'manual', 'battery', 'corded', 'air', 'hydraulic')),
    size_mm        REAL    CHECK (size_mm IS NULL OR (size_mm > 0 AND size_mm <= 100000)),
    standard       TEXT    NOT NULL DEFAULT '' CHECK (standard IN ('', 'metric', 'sae')),
    brand          TEXT    NOT NULL DEFAULT '' CHECK (length(brand) <= 200),
    model_number   TEXT    NOT NULL DEFAULT '' CHECK (length(model_number) <= 200),
    material       TEXT    NOT NULL DEFAULT '' CHECK (length(material) <= 200),
    voltage_v      REAL    CHECK (voltage_v IS NULL OR (voltage_v > 0 AND voltage_v <= 1000)),
    notes          TEXT    NOT NULL DEFAULT '' CHECK (length(notes) <= 2000),
    unit_id        INTEGER REFERENCES tool_units (id) ON DELETE SET NULL,
    compartment_id INTEGER REFERENCES tool_compartments (id) ON DELETE SET NULL,
    status         TEXT    NOT NULL DEFAULT 'available' CHECK (status IN ('available', 'lent', 'borrowed', 'missing')),
    status_person  TEXT    NOT NULL DEFAULT '' CHECK (length(status_person) <= 200),
    status_date    TEXT,
    created_by     INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at     TEXT    NOT NULL,
    updated_at     TEXT    NOT NULL,
    CHECK (unit_id IS NULL OR compartment_id IS NULL),
    CHECK ((status IN ('lent', 'borrowed') AND length(trim(status_person)) >= 1)
        OR (status IN ('available', 'missing') AND status_person = '' AND status_date IS NULL))
);

CREATE INDEX idx_tools_compartment ON tools (compartment_id);
CREATE INDEX idx_tools_unit ON tools (unit_id);
CREATE INDEX idx_tools_status ON tools (status);
CREATE INDEX idx_tools_name ON tools (name COLLATE NOCASE);

-- Tools a repair project needs from the inventory, in the project's order.
CREATE TABLE repair_log_tools (
    repair_log_id INTEGER NOT NULL REFERENCES repair_logs (id) ON DELETE CASCADE,
    tool_id       INTEGER NOT NULL REFERENCES tools (id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    PRIMARY KEY (repair_log_id, tool_id)
);

CREATE INDEX idx_repair_log_tools_tool ON repair_log_tools (tool_id);

-- Whoever may change repair projects may see and change the inventory;
-- whoever may delete projects may delete tools and storage. The built-in
-- Viewer keeps seeing every area. The Administrator role's permissions
-- aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, 'tools.view' FROM role_permissions WHERE permission = 'repairs.write'
UNION SELECT role_id, 'tools.write' FROM role_permissions WHERE permission = 'repairs.write'
UNION SELECT role_id, 'tools.delete' FROM role_permissions WHERE permission = 'repairs.delete'
UNION SELECT id, 'tools.view' FROM roles WHERE builtin_key = 'viewer';
