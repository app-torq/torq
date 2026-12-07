-- +goose NO TRANSACTION
-- +goose Up
-- Front/rear/both axle tracking on service log items (#117).
--
-- service_log_items drops its table-level UNIQUE (service_log_id, category_id)
-- constraint so a single service entry can carry both a front and rear item for
-- the same category (e.g. tyres or brakes); uniqueness per (service_log_id,
-- category_id, COALESCE(axle, '')) moves to a unique index and the domain layer
-- enforces the front+rear pair rule. Rebuilt with foreign keys off outside the
-- transaction as in 00013 and 00026.
PRAGMA foreign_keys = OFF;

BEGIN;

CREATE TABLE service_log_items_new (
    id                      INTEGER PRIMARY KEY,
    service_log_id          INTEGER NOT NULL REFERENCES service_logs (id) ON DELETE CASCADE,
    category_id             INTEGER NOT NULL REFERENCES service_categories (id) ON DELETE RESTRICT,
    brand                   TEXT    NOT NULL DEFAULT '',
    specification           TEXT    NOT NULL DEFAULT '',
    quantity_ml             INTEGER CHECK (quantity_ml > 0),
    quantity_unit           TEXT    CHECK (quantity_unit IN ('L', 'mL', 'qt', 'gal', 'fl_oz')),
    oem_part_number         TEXT    NOT NULL DEFAULT '',
    aftermarket_part_number TEXT    NOT NULL DEFAULT '',
    cost_cents              INTEGER CHECK (cost_cents >= 0),
    cost_type               TEXT    NOT NULL CHECK (cost_type IN ('parts', 'fluids')),
    sort_order              INTEGER NOT NULL,
    axle                    TEXT    CHECK (axle IS NULL OR axle IN ('both', 'front', 'rear')),
    CHECK ((quantity_ml IS NULL) = (quantity_unit IS NULL))
);

INSERT INTO service_log_items_new (id, service_log_id, category_id, brand, specification, quantity_ml, quantity_unit,
                                   oem_part_number, aftermarket_part_number, cost_cents, cost_type, sort_order)
SELECT id, service_log_id, category_id, brand, specification, quantity_ml, quantity_unit,
       oem_part_number, aftermarket_part_number, cost_cents, cost_type, sort_order
FROM service_log_items;

DROP TABLE service_log_items;

ALTER TABLE service_log_items_new RENAME TO service_log_items;

CREATE INDEX service_log_items_category ON service_log_items (category_id, service_log_id);
CREATE UNIQUE INDEX service_log_items_unique ON service_log_items (service_log_id, category_id, COALESCE(axle, ''));

COMMIT;

PRAGMA foreign_keys = ON;
