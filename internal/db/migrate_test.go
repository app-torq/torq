package db

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// TestVehicleCatalogMigrationKeepsVehicles covers migration 00007: existing
// vehicles keep every value and get NULL for the new profile fields (FR-026).
func TestVehicleCatalogMigrationKeepsVehicles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO vehicles
		(id, make, model, chassis_code, model_year, engine_code, vin, license_plate, current_odometer_km, created_at, updated_at)
		VALUES (1, 'Mercedes-Benz', 'C 220 CDI', 'S203', 2005, 'OM646', 'WDB2032081F123456', 'B-TQ 646', 215000,
		        '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var make, model, chassis, engine, vin, plate string
	var year, km int64
	var hsn, tsn, fuel sql.NullString
	var cc, kw sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT make, model, chassis_code, model_year, engine_code, vin, license_plate,
		current_odometer_km, hsn, tsn, displacement_cc, power_kw, fuel_type FROM vehicles WHERE id = 1`).
		Scan(&make, &model, &chassis, &year, &engine, &vin, &plate, &km, &hsn, &tsn, &cc, &kw, &fuel); err != nil {
		t.Fatal(err)
	}
	if make != "Mercedes-Benz" || model != "C 220 CDI" || chassis != "S203" || year != 2005 || engine != "OM646" ||
		vin != "WDB2032081F123456" || plate != "B-TQ 646" || km != 215000 {
		t.Fatalf("existing values changed: %s %s %s %d %s %s %s %d", make, model, chassis, year, engine, vin, plate, km)
	}
	if hsn.Valid || tsn.Valid || cc.Valid || kw.Valid || fuel.Valid {
		t.Fatalf("new fields must be NULL: %v %v %v %v %v", hsn, tsn, cc, kw, fuel)
	}

	var metaRows int
	if err := d.Reader.QueryRowContext(ctx, "SELECT count(*) FROM catalog_meta").Scan(&metaRows); err != nil {
		t.Fatal(err)
	}
	if metaRows != 1 {
		t.Fatalf("catalog_meta rows = %d", metaRows)
	}

	for _, set := range []string{
		"hsn = '07A0'", "hsn = '071'", "tsn = 'ab1'", "tsn = 'ABCD'", "power_kw = 0", "power_kw = 2001",
		"displacement_cc = 0", "displacement_cc = 20001", "fuel_type = 'kerosene'",
	} {
		if _, err := d.Writer.ExecContext(ctx, "UPDATE vehicles SET "+set+" WHERE id = 1"); err == nil {
			t.Errorf("CHECK accepted %s", set)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE vehicles SET hsn = '0710', tsn = 'AB1', power_kw = 110,
		displacement_cc = 2148, fuel_type = 'diesel' WHERE id = 1`); err != nil {
		t.Fatalf("valid values rejected: %v", err)
	}
}

// TestVehicleRebuildMigrationKeepsData covers migration 00012, which rebuilds
// vehicles: rows and references survive, power_w is filled, foreign keys are
// enforced again afterwards and the looser VIN check applies.
func TestVehicleRebuildMigrationKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 11); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, vin, current_odometer_km, power_kw, created_at, updated_at)
		 VALUES (1, 'Mercedes-Benz', 'C 220 CDI', 'WDB2032081F123456', 215000, 110, 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (2, 'BMW', '330d', 1, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at)
		 VALUES (1, 1, '2026-10-01', 214000, 'x', 'x')`,
		`INSERT INTO reminders (vehicle_id, title, interval_km, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
		 VALUES (1, 'Oil', 15000, '2026-10-01', 214000, 'x', 'x', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var vin, unit string
	var kw, w sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, "SELECT vin, odometer_unit, power_kw, power_w FROM vehicles WHERE id = 1").
		Scan(&vin, &unit, &kw, &w); err != nil {
		t.Fatal(err)
	}
	if vin != "WDB2032081F123456" || unit != "km" || kw.Int64 != 110 || w.Int64 != 110000 {
		t.Fatalf("vehicle 1: %s %s %v %v", vin, unit, kw, w)
	}
	if err := d.Reader.QueryRowContext(ctx, "SELECT power_w FROM vehicles WHERE id = 2").Scan(&w); err != nil || w.Valid {
		t.Fatalf("vehicle 2 power_w = %v (%v)", w, err)
	}
	var unknown int64
	if err := d.Reader.QueryRowContext(ctx, "SELECT last_done_unknown FROM reminders").Scan(&unknown); err != nil || unknown != 0 {
		t.Fatalf("last_done_unknown = %d (%v)", unknown, err)
	}

	var fk int
	if err := d.Writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d (%v)", fk, err)
	}
	rows, err := d.Writer.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violations after migration")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := d.Writer.ExecContext(ctx, "UPDATE vehicles SET vin = 'JZA80-0012345' WHERE id = 2"); err != nil {
		t.Fatalf("short VIN rejected: %v", err)
	}
	for _, set := range []string{"vin = ''", "vin = '" + strings.Repeat("A", 33) + "'", "odometer_unit = 'nm'", "power_w = 0", "displacement_unit = 'm3'", "power_unit = 'bhp'"} {
		if _, err := d.Writer.ExecContext(ctx, "UPDATE vehicles SET "+set+" WHERE id = 2"); err == nil {
			t.Errorf("CHECK accepted %s", set)
		}
	}
	// References into the rebuilt table still cascade.
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM vehicles WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM service_logs) + (SELECT count(*) FROM reminders)").Scan(&left); err != nil || left != 0 {
		t.Fatalf("cascade left %d rows (%v)", left, err)
	}
}

// TestUnitPreferencesMigrationKeepsData covers migration 00013, which
// rebuilds users and service_log_items: preferences, references and items
// survive, new preferences start metric and the new choices are accepted.
func TestUnitPreferencesMigrationKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 12); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, locale, date_format, number_format, currency_code, currency_symbol, power_unit, created_at, updated_at)
		 VALUES (1, 'marek', 'Marek', 'admin', 'de', 'DD.MM.YYYY', 'comma', 'CHF', 'Fr.', 'ps', 'x', 'x')`,
		`INSERT INTO sessions (user_id, token_hash, created_at, last_seen_at, expires_at) VALUES (1, x'01', 'x', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_by, created_at, updated_at) VALUES (1, 'BMW', '330d', 1, 1, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_by, created_at, updated_at) VALUES (1, 1, '2026-10-01', 1, 1, 'x', 'x')`,
		`INSERT INTO service_log_items (service_log_id, category_id, quantity_ml, quantity_unit, cost_type, sort_order) VALUES (1, 1, 6500, 'L', 'fluids', 1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var locale, dateFmt, numFmt, currency, power, timeFmt, dist, vol, torque, pressure, disp string
	var symbol sql.NullString
	if err := d.Reader.QueryRowContext(ctx, `SELECT locale, date_format, number_format, currency_code, currency_symbol, power_unit,
		time_format, distance_unit, volume_unit, torque_unit, pressure_unit, displacement_unit FROM users WHERE id = 1`).
		Scan(&locale, &dateFmt, &numFmt, &currency, &symbol, &power, &timeFmt, &dist, &vol, &torque, &pressure, &disp); err != nil {
		t.Fatal(err)
	}
	if locale != "de" || dateFmt != "DD.MM.YYYY" || numFmt != "comma" || currency != "CHF" || symbol.String != "Fr." || power != "ps" {
		t.Fatalf("preferences changed: %s %s %s %s %v %s", locale, dateFmt, numFmt, currency, symbol, power)
	}
	if timeFmt != "24h" || dist != "km" || vol != "l" || torque != "nm" || pressure != "bar" || disp != "cc" {
		t.Fatalf("new preferences not metric: %s %s %s %s %s %s", timeFmt, dist, vol, torque, pressure, disp)
	}
	var ml int64
	var unit string
	if err := d.Reader.QueryRowContext(ctx, "SELECT quantity_ml, quantity_unit FROM service_log_items").Scan(&ml, &unit); err != nil || ml != 6500 || unit != "L" {
		t.Fatalf("item %d %s (%v)", ml, unit, err)
	}
	var defaults string
	if err := d.Reader.QueryRowContext(ctx, "SELECT default_distance_unit || default_date_format || default_currency_code FROM instance_settings").Scan(&defaults); err != nil || defaults != "kmYYYY-MM-DDEUR" {
		t.Fatalf("defaults %q (%v)", defaults, err)
	}

	var fk int
	if err := d.Writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d (%v)", fk, err)
	}
	for _, stmt := range []string{
		"UPDATE users SET date_format = 'MM/DD/YYYY', power_unit = 'hp', time_format = '12h', distance_unit = 'mi', volume_unit = 'qt', torque_unit = 'lbft', pressure_unit = 'kpa', displacement_unit = 'ci'",
		"UPDATE service_log_items SET quantity_ml = 4732, quantity_unit = 'qt'",
		"UPDATE instance_settings SET default_distance_unit = 'mi', default_volume_unit = 'qt'",
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, stmt := range []string{
		"UPDATE users SET distance_unit = 'nmi'", "UPDATE users SET date_format = 'DD/MM/YYYY'",
		"UPDATE service_log_items SET quantity_unit = 'pt'", "UPDATE instance_settings SET default_pressure_unit = 'atm'",
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err == nil {
			t.Errorf("CHECK accepted %s", stmt)
		}
	}
	// References into the rebuilt users table still apply.
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM users WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var sessions int
	var createdBy sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM sessions), (SELECT created_by FROM vehicles WHERE id = 1)").Scan(&sessions, &createdBy); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || createdBy.Valid {
		t.Fatalf("after user delete: %d sessions, created_by %v", sessions, createdBy)
	}
}

// TestRepairPrioritiesMigration covers migration 00014: the built-in
// priorities exist, existing projects and users keep working without a
// priority, and deleting a priority unsets it on its projects.
func TestRepairPrioritiesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 13); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (1, 'marek', 'Marek', 'admin', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 1, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (1, 1, 'Rust', 'x', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var keys string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(builtin_key || ':' || color || ':' || is_default, ',')
		FROM (SELECT * FROM repair_priorities ORDER BY sort_order)`).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	if keys != "urgent:red:0,high:amber:0,normal:sky:1,low:zinc:0" {
		t.Fatalf("built-ins %q", keys)
	}
	var prio sql.NullInt64
	var display string
	if err := d.Reader.QueryRowContext(ctx, "SELECT (SELECT priority_id FROM repair_logs WHERE id = 1), (SELECT priority_display FROM users WHERE id = 1)").Scan(&prio, &display); err != nil {
		t.Fatal(err)
	}
	if prio.Valid || display != "both" {
		t.Fatalf("existing rows: priority %v, display %q", prio, display)
	}
	for _, stmt := range []string{
		"UPDATE repair_priorities SET is_default = 1 WHERE builtin_key = 'low'",
		"INSERT INTO repair_priorities (custom_name, color, sort_order, created_at, updated_at) VALUES ('URGENT', 'red', 9, 'x', 'x'), ('urgent', 'red', 10, 'x', 'x')",
		"UPDATE users SET priority_display = 'icon'",
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err == nil {
			t.Errorf("accepted %s", stmt)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, "UPDATE repair_logs SET priority_id = (SELECT id FROM repair_priorities WHERE builtin_key = 'high')"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM repair_priorities WHERE builtin_key = 'high'"); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, "SELECT priority_id FROM repair_logs WHERE id = 1").Scan(&prio); err != nil || prio.Valid {
		t.Fatalf("priority after delete %v (%v)", prio, err)
	}
}

// TestHourMetersMigration covers migration 00017: existing rows keep their
// values and get the odometer flags set, reminders survive their rebuild with
// their indexes and webhook references, and the new CHECKs apply.
func TestHourMetersMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'Deutz', 'D 6206', 4000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (1, 1, '2026-10-01', 3900, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, status, completed_on, completion_odometer_km, created_at, updated_at)
		 VALUES (1, 1, 'Clutch', 'completed', '2026-10-02', 3950, 'x', 'x')`,
		`INSERT INTO reminders (id, vehicle_id, service_category_id, interval_km, interval_months, lead_km, start_date, start_odometer_km,
		                       next_due_km, next_due_date, state, state_trigger, state_changed_at, last_done_unknown, created_at, updated_at)
		 VALUES (1, 1, 1, 15000, 12, 1000, '2026-10-01', 3900, 18900, '2027-10-01', 'due_soon', 'km', 'x', 1, 'x', 'x')`,
		`INSERT INTO webhooks (id, name, url, preset, created_at, updated_at) VALUES (1, 'n', 'https://example.org', 'generic_json', 'x', 'x')`,
		`INSERT INTO webhook_deliveries (id, webhook_id, event, reminder_id, request_body, request_headers_json, status, created_at)
		 VALUES (1, 1, 'reminder_due_soon', 1, x'7b7d', '{}', 'succeeded', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var hasOdo, logRec, repRec, unknown int64
	var intervalKm, leadKm, nextKm int64
	var state, trigger string
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT has_odometer FROM vehicles WHERE id = 1),
		(SELECT odometer_recorded FROM service_logs WHERE id = 1), (SELECT completion_odometer_recorded FROM repair_logs WHERE id = 1),
		interval_km, lead_km, next_due_km, state, state_trigger, last_done_unknown FROM reminders WHERE id = 1`).
		Scan(&hasOdo, &logRec, &repRec, &intervalKm, &leadKm, &nextKm, &state, &trigger, &unknown); err != nil {
		t.Fatal(err)
	}
	if hasOdo != 1 || logRec != 1 || repRec != 1 || intervalKm != 15000 || leadKm != 1000 || nextKm != 18900 || state != "due_soon" || trigger != "km" || unknown != 1 {
		t.Fatalf("after migration: %d %d %d %d %d %d %s %s %d", hasOdo, logRec, repRec, intervalKm, leadKm, nextKm, state, trigger, unknown)
	}
	var indexes string
	if err := d.Reader.QueryRowContext(ctx, "SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'reminders' ORDER BY name)").Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	// Migrate runs to the latest version: 00050 adds idx_reminders_inspection_type.
	if indexes != "idx_reminders_inspection_type,reminders_category,reminders_hour_meter,reminders_vehicle_state" {
		t.Fatalf("indexes %q", indexes)
	}

	var fk int
	if err := d.Writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d (%v)", fk, err)
	}
	rows, err := d.Writer.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violations after migration")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	for _, stmt := range []string{
		`INSERT INTO hour_meters (vehicle_id, name, current_hours_tenths, created_at, updated_at) VALUES (1, 'Engine hours', 12504, 'x', 'x')`,
		`INSERT INTO hour_meter_readings (hour_meter_id, reading_date, hours_tenths, source, created_at) VALUES (1, '2026-10-03', 12504, 'initial', 'x')`,
		`UPDATE reminders SET hour_meter_id = 1, interval_hours = 250, lead_hours = 25, state_trigger = 'hours' WHERE id = 1`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, stmt := range []string{
		"UPDATE vehicles SET has_odometer = 2",
		"INSERT INTO hour_meters (vehicle_id, name, current_hours_tenths, created_at, updated_at) VALUES (1, 'Second', 1, 'x', 'x')",
		"INSERT INTO hour_meters (vehicle_id, name, current_hours_tenths, created_at, updated_at) VALUES (1, '', 1, 'x', 'x')",
		"INSERT INTO hour_meter_readings (hour_meter_id, reading_date, hours_tenths, source, created_at) VALUES (1, '2026-10-03', -1, 'initial', 'x')",
		"UPDATE reminders SET interval_km = NULL, interval_months = NULL, interval_hours = NULL, lead_hours = NULL",
		"UPDATE reminders SET state_trigger = 'meters'",
		"UPDATE reminders SET hour_meter_id = NULL",
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err == nil {
			t.Errorf("CHECK accepted %s", stmt)
		}
	}
	// The webhook delivery still points at the rebuilt reminders table.
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM reminders WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var reminderID sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, "SELECT reminder_id FROM webhook_deliveries WHERE id = 1").Scan(&reminderID); err != nil || reminderID.Valid {
		t.Fatalf("delivery reminder_id after delete %v (%v)", reminderID, err)
	}
}

// TestMotorcyclesMigration covers migration 00019: existing vehicles and
// catalog rows become cars, spec rows get empty motorcycle fields, the
// built-in categories gain their vehicle types and the CHECKs apply.
func TestMotorcyclesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 17); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 4000, 'x', 'x')`,
		`INSERT INTO vehicle_specs (vehicle_id, engine_oil_spec, updated_at) VALUES (1, 'LL-04', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var vehicleType, chainSize, oilSpec string
	var finalDrive sql.NullString
	var links sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT vehicle_type, final_drive, chain_size, chain_links, engine_oil_spec
		FROM vehicles JOIN vehicle_specs ON vehicle_specs.vehicle_id = vehicles.id WHERE vehicles.id = 1`).
		Scan(&vehicleType, &finalDrive, &chainSize, &links, &oilSpec); err != nil {
		t.Fatal(err)
	}
	if vehicleType != "car" || finalDrive.Valid || chainSize != "" || links.Valid || oilSpec != "LL-04" {
		t.Fatalf("after migration: %s %v %q %v %s", vehicleType, finalDrive, chainSize, links, oilSpec)
	}

	types := map[string]string{}
	rows, err := d.Reader.QueryContext(ctx, `SELECT builtin_key, COALESCE(vehicle_type, '') || '|' || COALESCE(default_interval_km, '') || '|' ||
		COALESCE(default_interval_months, '') || '|' || is_fluid FROM service_categories WHERE builtin_key IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		types[k] = v
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"cabin_filter": "car|15000|12|0", "differential_fluid": "car|60000||1", "engine_oil": "|15000|12|1", "timing_belt_chain": "|120000|72|0",
		"chain_maintenance": "motorcycle|1000||0", "chain_sprockets": "motorcycle|||0", "valve_clearance": "motorcycle|24000||0",
		"fork_oil": "motorcycle||24|1", "final_drive_oil": "motorcycle||24|1", "drive_belt": "motorcycle|||0",
		"other": "|||0",
	}
	for k, v := range want {
		if types[k] != v {
			t.Errorf("%s = %q, want %q", k, types[k], v)
		}
	}
	// 17 after this migration, 3 more from 00035, 1 more from 00039, 2 more
	// from 00052, 1 more from 00058.
	if len(types) != 24 {
		t.Errorf("%d built-ins, want 24", len(types))
	}

	for _, stmt := range []string{
		"UPDATE service_categories SET vehicle_type = 'truck'",
		"UPDATE vehicle_specs SET final_drive = 'cardan'",
		"UPDATE vehicle_specs SET chain_links = 10",
		"UPDATE vehicle_specs SET valve_clearance_intake_min_mm = 0",
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err == nil {
			t.Errorf("CHECK accepted %s", stmt)
		}
	}
	// Since 00059 vehicles and catalog_vehicles leave their types to the
	// application (TestVansMigration).
}

// TestVehicleSharesMigration covers migration 00020: no vehicle is shared
// after the upgrade, links follow their vehicle and the constraints hold.
func TestVehicleSharesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 19); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 4000, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var shares, enabled int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM vehicle_shares), public_links_enabled FROM instance_settings`).Scan(&shares, &enabled); err != nil {
		t.Fatal(err)
	}
	if shares != 0 || enabled != 1 {
		t.Fatalf("after migration: %d shares, enabled %d", shares, enabled)
	}

	insert := `INSERT INTO vehicle_shares (vehicle_id, token, token_sha256, created_at) VALUES (?, ?, ?, 'x')`
	if _, err := d.Writer.ExecContext(ctx, insert, 1, "a", []byte{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (2, 'VW', 'Golf', 1, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stmt string
		args []any
	}{
		{insert, []any{1, "b", []byte{2}}}, // second link for one vehicle
		{insert, []any{2, "c", []byte{1}}}, // duplicate hash
		{"UPDATE vehicle_shares SET include_vin = 2", nil},
		{"UPDATE instance_settings SET public_links_enabled = 2", nil},
	} {
		if _, err := d.Writer.ExecContext(ctx, c.stmt, c.args...); err == nil {
			t.Errorf("accepted %s %v", c.stmt, c.args)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM vehicles WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, "SELECT count(*) FROM vehicle_shares").Scan(&shares); err != nil || shares != 0 {
		t.Fatalf("link survived its vehicle: %d %v", shares, err)
	}
}

// TestRolesMigration covers migration 00021: administrators and members keep
// what they could do, and the new tables enforce their constraints.
func TestRolesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (1, 'admin', 'Admin', 'admin', 'x', 'x')`,
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (2, 'anna', 'Anna', 'member', 'x', 'x')`,
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (3, 'ben', 'Ben', 'member', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 4000, 'x', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	roleOf := func(user int) string {
		var key string
		if err := d.Reader.QueryRowContext(ctx, `SELECT roles.builtin_key FROM users JOIN roles ON roles.id = users.role_id WHERE users.id = ?`, user).Scan(&key); err != nil {
			t.Fatal(err)
		}
		return key
	}
	if roleOf(1) != "admin" || roleOf(2) != "member" || roleOf(3) != "member" {
		t.Fatalf("roles after migration: %s %s %s", roleOf(1), roleOf(2), roleOf(3))
	}
	var member, viewer, admin, access int
	if err := d.Reader.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM role_permissions JOIN roles ON roles.id = role_id WHERE builtin_key = 'member' AND permission NOT LIKE '%.view'),
		(SELECT count(*) FROM role_permissions JOIN roles ON roles.id = role_id WHERE builtin_key = 'viewer' AND permission NOT LIKE '%.view'),
		(SELECT count(*) FROM role_permissions JOIN roles ON roles.id = role_id WHERE builtin_key = 'admin'),
		(SELECT count(*) FROM vehicle_access)`).Scan(&member, &viewer, &admin, &access); err != nil {
		t.Fatal(err)
	}
	// 13 from this migration plus accessories.write/.delete (00026), tyres.write/.delete (00040)
	// library.write/.delete/.manage (00046), fuel.write/.delete, fuel_logging.manage (00048)
	// tools.write/.delete (00049), condition_reports.write/.delete, inspections.write/.delete
	// and inspection_tracking.manage (00050).
	if member != 30 || viewer != 0 || admin != 0 || access != 0 {
		t.Fatalf("permissions: member %d, viewer %d, admin %d; access rows %d", member, viewer, admin, access)
	}

	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO roles (custom_name, created_at, updated_at) VALUES ('Customer', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	insertAccess := `INSERT INTO vehicle_access (user_id, vehicle_id, level, created_at) VALUES (?, ?, ?, 'x')`
	if _, err := d.Writer.ExecContext(ctx, insertAccess, 2, 1, "edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, insertAccess, 3, 1, "view"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		stmt string
		args []any
	}{
		{`INSERT INTO roles (custom_name, created_at, updated_at) VALUES ('customer', 'x', 'x')`, nil}, // duplicate name
		{`INSERT INTO roles (created_at, updated_at) VALUES ('x', 'x')`, nil},                          // no name
		{`INSERT INTO roles (builtin_key, created_at, updated_at) VALUES ('owner', 'x', 'x')`, nil},    // unknown built-in
		{`UPDATE roles SET all_vehicles = 2`, nil},
		{insertAccess, []any{2, 1, "edit"}}, // duplicate
		{"UPDATE vehicle_access SET level = 'manage'", nil},
	} {
		if _, err := d.Writer.ExecContext(ctx, c.stmt, c.args...); err == nil {
			t.Errorf("accepted %s %v", c.stmt, c.args)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM users WHERE id = 3"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM vehicles WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, "SELECT count(*) FROM vehicle_access").Scan(&access); err != nil || access != 0 {
		t.Fatalf("access rows survived their user or vehicle: %d %v", access, err)
	}
}

// TestTwoFactorMigration covers migration 00022: nobody needs a second factor
// after the update, and the credentials go with their user.
func TestTwoFactorMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO users (id, username, display_name, role, role_id, created_at, updated_at)
		VALUES (1, 'anna', 'Anna', 'member', (SELECT id FROM roles WHERE builtin_key = 'member'), 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var required, roles int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT sum(mfa_required) FROM users), (SELECT sum(require_mfa) FROM roles)`).Scan(&required, &roles); err != nil {
		t.Fatal(err)
	}
	if required != 0 || roles != 0 {
		t.Fatalf("requirements after migration: users %d, roles %d", required, roles)
	}

	for _, stmt := range []string{
		`INSERT INTO user_totp (user_id, secret_enc, created_at) VALUES (1, x'00', 'x')`,
		`INSERT INTO user_recovery_codes (user_id, code_hash, created_at) VALUES (1, x'01', 'x')`,
		`INSERT INTO user_webauthn (user_id, handle) VALUES (1, x'02')`,
		`INSERT INTO user_passkeys (user_id, credential_id, credential, name, created_at) VALUES (1, x'03', '{}', 'Phone', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []string{
		`INSERT INTO user_recovery_codes (user_id, code_hash, created_at) VALUES (1, x'01', 'x')`,
		`INSERT INTO user_passkeys (user_id, credential_id, credential, name, created_at) VALUES (1, x'03', '{}', 'Laptop', 'x')`,
		`INSERT INTO user_passkeys (user_id, credential_id, credential, name, created_at) VALUES (1, x'04', '{}', '', 'x')`,
		`UPDATE users SET mfa_required = 2`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err == nil {
			t.Errorf("accepted %s", stmt)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM users WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM user_totp) + (SELECT count(*) FROM user_recovery_codes)
		+ (SELECT count(*) FROM user_webauthn) + (SELECT count(*) FROM user_passkeys)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("credentials survived their user: %d %v", left, err)
	}
}

// TestViewPermissionsMigration covers migration 00023: every existing role
// keeps seeing everything.
func TestViewPermissionsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO roles (custom_name, all_vehicles, created_at, updated_at) VALUES ('Customer', 0, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Reader.QueryContext(ctx, `SELECT COALESCE(r.builtin_key, r.custom_name), count(rp.permission)
		FROM roles r LEFT JOIN role_permissions rp ON rp.role_id = r.id AND rp.permission LIKE '%.view'
		GROUP BY r.id ORDER BY r.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	// Eight from this migration plus accessories.view (00026), tyres.view (00040), library.view (00046)
	// and fuel.view (00048); members (from repairs.write) and the Viewer got tools.view (00049);
	// condition_reports.view and inspections.view come from repairs.view and service_logs.view (00050).
	want := map[string]int{"admin": 0, "member": 15, "viewer": 15, "Customer": 14}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			t.Fatal(err)
		}
		if n != want[name] {
			t.Errorf("%s has %d view permissions, want %d", name, n, want[name])
		}
	}
}

// TestAccessoriesMigration covers migration 00026: roles get the accessory
// permissions matching their service logbook permissions, and attachments
// survive the table rebuild.
func TestAccessoriesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 25); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'Looker', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'service_logs.view')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'Nothing', 0, 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 4000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (1, 1, '2026-01-01', 4000, 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, service_log_id, caption, created_at)
			VALUES (7, 'k1', 'invoice.pdf', 'application/pdf', 10, 1, 'Invoice', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}
	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ? AND permission LIKE 'accessories.%' ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"member": "accessories.delete,accessories.view,accessories.write", "viewer": "accessories.view",
		"Looker": "accessories.view", "Nothing": "", "admin": "",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}
	var caption string
	if err := d.Reader.QueryRowContext(ctx, `SELECT caption FROM attachments WHERE id = 7 AND service_log_id = 1 AND accessory_id IS NULL`).Scan(&caption); err != nil || caption != "Invoice" {
		t.Fatalf("attachment after rebuild: %q %v", caption, err)
	}
	for _, stmt := range []string{
		`INSERT INTO accessories (id, vehicle_id, name, installed_on, created_at, updated_at) VALUES (1, 1, 'Tow bar', '2026-02-01', 'x', 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, accessory_id, created_at) VALUES ('k2', 'a.pdf', 'application/pdf', 1, 1, 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, accessory_id, service_log_id, created_at)
		VALUES ('k3', 'b.pdf', 'application/pdf', 1, 1, 1, 'x')`); err == nil {
		t.Error("attachment with two owners accepted")
	}
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM vehicles WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM accessories) + (SELECT count(*) FROM attachments)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows survived their vehicle: %d %v", left, err)
	}
}

func TestEmailMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 26); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x'), (6, 'ben', 'Ben', 'member', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	// Existing installs send nothing: email off, no addresses, no opt-ins.
	var enabled, port int
	var security string
	if err := d.Writer.QueryRowContext(ctx, `SELECT email_enabled, smtp_port, smtp_security FROM instance_settings WHERE id = 1`).Scan(&enabled, &port, &security); err != nil {
		t.Fatal(err)
	}
	if enabled != 0 || port != 587 || security != "starttls" {
		t.Fatalf("instance %d %d %s", enabled, port, security)
	}
	var withMail int
	if err := d.Writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE email <> '' OR email_due_soon + email_overdue + email_weekly + email_monthly > 0`).Scan(&withMail); err != nil {
		t.Fatal(err)
	}
	if withMail != 0 {
		t.Fatalf("%d users with mail", withMail)
	}
	// Addresses are unique regardless of case; empty ones don't collide.
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'Anna@example.test' WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'anna@EXAMPLE.test' WHERE id = 6`); err == nil {
		t.Fatal("duplicate address accepted")
	}
}

func TestPasswordResetMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 27); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO users (id, username, display_name, role, created_at, updated_at, email) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x', 'anna@example.test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'test', 's', 't', 'h', 'succeeded', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	// Existing addresses start unconfirmed; reset is on by default.
	var confirmed sql.NullString
	if err := d.Writer.QueryRowContext(ctx, `SELECT email_confirmed_at FROM users WHERE id = 5`).Scan(&confirmed); err != nil {
		t.Fatal(err)
	}
	var enabled int
	if err := d.Writer.QueryRowContext(ctx, `SELECT password_reset_enabled FROM instance_settings WHERE id = 1`).Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if confirmed.Valid || enabled != 1 {
		t.Fatalf("confirmed %v, reset enabled %d", confirmed, enabled)
	}
	// The delivery log survives the rebuild and takes the new kinds.
	var n int
	if err := d.Writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_deliveries WHERE kind = 'test'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d deliveries", n)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'password_reset', 's', 't', 'h', 'pending', 'x')`); err != nil {
		t.Fatal(err)
	}
}

func TestInvitationsMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 28); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at, email) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x', 'anna@example.test')`,
		`INSERT INTO account_tokens (user_id, purpose, token_hash, address, created_at, expires_at) VALUES (5, 'password_reset', x'01', 'anna@example.test', 'x', 'y')`,
		`INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'password_reset', 's', 't', 'h', 'succeeded', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	// Existing users aren't pending; tokens and the delivery log survive.
	var invited sql.NullString
	if err := d.Writer.QueryRowContext(ctx, `SELECT invited_at FROM users WHERE id = 5`).Scan(&invited); err != nil {
		t.Fatal(err)
	}
	if invited.Valid {
		t.Fatal("existing user pending")
	}
	var tokens, deliveries int
	if err := d.Writer.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM account_tokens), (SELECT COUNT(*) FROM email_deliveries)`).Scan(&tokens, &deliveries); err != nil {
		t.Fatal(err)
	}
	if tokens != 1 || deliveries != 1 {
		t.Fatalf("%d tokens, %d deliveries", tokens, deliveries)
	}
	for _, stmt := range []string{
		`INSERT INTO account_tokens (user_id, purpose, token_hash, address, created_at, expires_at) VALUES (5, 'invitation', x'02', 'anna@example.test', 'x', 'y')`,
		`INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'invitation', 's', 't', 'h', 'pending', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHistoryEmailMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 29); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at, email) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x', 'anna@example.test')`,
		`INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'invitation', 's', 't', 'h', 'succeeded', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.Writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_deliveries WHERE kind = 'invitation'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d deliveries", n)
	}
	if _, err := d.Writer.ExecContext(ctx, `INSERT INTO email_deliveries (user_id, address, kind, subject, text_body, html_body, status, created_at) VALUES (5, 'anna@example.test', 'history', 's', 't', 'h', 'succeeded', 'x')`); err != nil {
		t.Fatal(err)
	}
}

// TestOIDCMigration covers migration 00031: local identities and sessions
// survive the rebuild, provider identities are unique per issuer, and
// removing one ends the sessions started with it.
func TestOIDCMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 30); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x'), (6, 'ben', 'Ben', 'member', 'x', 'x')`,
		`INSERT INTO user_identities (id, user_id, provider, subject, password_hash, created_at, last_login_at) VALUES (1, 5, 'local', 'anna', 'hash', 'x', 'y')`,
		`INSERT INTO sessions (id, user_id, token_hash, created_at, last_seen_at, expires_at) VALUES (1, 5, x'01', 'x', 'x', 'z')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var subject, hash, label, last string
	if err := d.Writer.QueryRowContext(ctx, `SELECT subject, password_hash, label, last_login_at FROM user_identities WHERE id = 1`).Scan(&subject, &hash, &label, &last); err != nil {
		t.Fatal(err)
	}
	if subject != "anna" || hash != "hash" || label != "" || last != "y" {
		t.Fatalf("identity %q %q %q %q", subject, hash, label, last)
	}
	var identity sql.NullInt64
	if err := d.Writer.QueryRowContext(ctx, `SELECT identity_id FROM sessions WHERE id = 1`).Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if identity.Valid {
		t.Fatal("existing session has an identity")
	}

	exec := func(stmt string) error { _, err := d.Writer.ExecContext(ctx, stmt); return err }
	if err := exec(`INSERT INTO user_identities (id, user_id, provider, subject, issuer, label, created_at) VALUES (2, 5, 'oidc', 'sub-1', 'https://a.test', 'anna@a.test', 'x')`); err != nil {
		t.Fatal(err)
	}
	// The same subject at another issuer is another identity; at the same
	// issuer, or a second link for one user, it is refused.
	if err := exec(`INSERT INTO user_identities (user_id, provider, subject, issuer, created_at) VALUES (6, 'oidc', 'sub-1', 'https://b.test', 'x')`); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO user_identities (user_id, provider, subject, issuer, created_at) VALUES (6, 'oidc', 'sub-1', 'https://a.test', 'x')`,
		`INSERT INTO user_identities (user_id, provider, subject, issuer, created_at) VALUES (5, 'oidc', 'sub-2', 'https://b.test', 'x')`,
		`INSERT INTO user_identities (user_id, provider, subject, created_at) VALUES (6, 'oidc', 'sub-3', 'x')`,
		`INSERT INTO user_identities (user_id, provider, subject, issuer, created_at) VALUES (6, 'saml', 'sub-4', 'x', 'x')`,
	} {
		if exec(stmt) == nil {
			t.Fatalf("accepted %s", stmt)
		}
	}
	if err := exec(`INSERT INTO sessions (id, user_id, token_hash, created_at, last_seen_at, expires_at, identity_id) VALUES (2, 5, x'02', 'x', 'x', 'z', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM user_identities WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.Writer.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%d sessions after unlinking, want 1", n)
	}
}

// TestServicePlanMigration covers migration 00035: existing spec sheets and
// users read back unchanged with empty new fields, the three built-ins
// arrive once, and the plan table's constraints hold.
func TestServicePlanMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 34); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string) error { _, err := d.Writer.ExecContext(ctx, stmt); return err }
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'anna', 'Anna', 'member', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at, vehicle_type) VALUES (1, 'Yamaha', 'MT-07', 4000, 'x', 'x', 'motorcycle')`,
		`INSERT INTO vehicle_specs (vehicle_id, engine_oil_spec, chain_links, updated_at) VALUES (1, 'JASO MA2', 108, 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}

	var oilSpec, tyre, plug, filter, preload, lengthUnit, defaultLength string
	var links sql.NullInt64
	var gap, sag sql.NullFloat64
	var clicks sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT engine_oil_spec, chain_links, tire_size_front, spark_plug_type, spark_plug_gap_min_mm,
		oil_filter_part_number, preload_front, compression_front_clicks, sag_rear_mm FROM vehicle_specs WHERE vehicle_id = 1`).
		Scan(&oilSpec, &links, &tyre, &plug, &gap, &filter, &preload, &clicks, &sag); err != nil {
		t.Fatal(err)
	}
	if oilSpec != "JASO MA2" || links.Int64 != 108 || tyre != "" || plug != "" || gap.Valid || filter != "" || preload != "" || clicks.Valid || sag.Valid {
		t.Fatalf("spec sheet after migration: %q %v %q %q %v %q %q %v %v", oilSpec, links, tyre, plug, gap, filter, preload, clicks, sag)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT length_unit FROM users WHERE id = 5`).Scan(&lengthUnit); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT default_length_unit FROM instance_settings WHERE id = 1`).Scan(&defaultLength); err != nil {
		t.Fatal(err)
	}
	if lengthUnit != "mm" || defaultLength != "mm" {
		t.Fatalf("length units %q %q", lengthUnit, defaultLength)
	}

	cats := map[string]string{}
	rows, err := d.Reader.QueryContext(ctx, `SELECT builtin_key, COALESCE(vehicle_type, '') || '|' || COALESCE(default_interval_km, '') || '|' ||
		COALESCE(default_interval_months, '') || '|' || is_fluid FROM service_categories WHERE builtin_key IN ('fork_service', 'rear_shock_service', 'tyres')`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		cats[k] = v
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"fork_service": "motorcycle|30000||0", "rear_shock_service": "motorcycle|30000||0", "tyres": "||72|0"}
	if len(cats) != len(want) {
		t.Fatalf("new built-ins %v", cats)
	}
	for k, v := range want {
		if cats[k] != v {
			t.Errorf("%s = %q, want %q", k, cats[k], v)
		}
	}

	var catID int64
	if err := d.Writer.QueryRowContext(ctx, `INSERT INTO service_categories (custom_name, is_fluid, sort_order) VALUES ('Air box', 0, 99) RETURNING id`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	insert := func(km string) string {
		return `INSERT INTO service_plan_items (vehicle_id, service_category_id, interval_km, note, sort_order, created_at, updated_at)
			VALUES (1, ` + sqlInt(catID) + `, ` + km + `, '', 0, 'x', 'x')`
	}
	if err := exec(insert("12000")); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		insert("6000"), // the category twice in one plan
		`INSERT INTO service_plan_items (vehicle_id, service_category_id, note, sort_order, created_at, updated_at)
			SELECT 1, id, '', 1, 'x', 'x' FROM service_categories WHERE builtin_key = 'tyres'`, // no interval
		`UPDATE service_plan_items SET interval_months = 241`,
		`DELETE FROM service_categories WHERE id = ` + sqlInt(catID),
		`UPDATE users SET length_unit = 'cm'`,
		`UPDATE instance_settings SET default_length_unit = 'cm'`,
		`UPDATE vehicle_specs SET spark_plug_count = 25`,
		`UPDATE vehicle_specs SET spark_plug_gap_min_mm = 3.5`,
		`UPDATE vehicle_specs SET rebound_rear_clicks = 61`,
		`UPDATE vehicle_specs SET sag_front_mm = 0`,
	} {
		if exec(stmt) == nil {
			t.Errorf("accepted %s", stmt)
		}
	}
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM service_plan_items`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d plan items after deleting the vehicle", n)
	}
}

func TestRepairWorkLogMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	if err := exec(`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at)
		VALUES (1, 'BMW', 'E46', 100000, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at)
		VALUES (10, 1, 'Clutch replacement', 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, repair_log_id, created_at)
		VALUES (20, '2026/10/abc', 'clutch.jpg', 'image/jpeg', 123, 'file', 10, 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var wlID sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT work_log_entry_id FROM attachments WHERE id = 20`).Scan(&wlID); err != nil {
		t.Fatal(err)
	}
	if wlID.Valid {
		t.Fatalf("existing attachment work_log_entry_id = %v, want NULL", wlID)
	}

	// CHECK constraints on repair_work_log.
	for _, bad := range []string{
		`INSERT INTO repair_work_log (repair_log_id, logged_on, note, created_at, updated_at) VALUES (10, '2026-10-01', '   ', 'x', 'x')`,
		`INSERT INTO repair_work_log (repair_log_id, logged_on, note, created_at, updated_at) VALUES (10, '2026-10-01', '` + strings.Repeat("a", 10001) + `', 'x', 'x')`,
		`INSERT INTO repair_work_log (repair_log_id, logged_on, note, duration_minutes, created_at, updated_at) VALUES (10, '2026-10-01', 'ok', 0, 'x', 'x')`,
		`INSERT INTO repair_work_log (repair_log_id, logged_on, note, duration_minutes, created_at, updated_at) VALUES (10, '2026-10-01', 'ok', 1441, 'x', 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid row: %s", bad)
		}
	}

	if err := exec(`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, duration_minutes, created_by, created_at, updated_at)
		VALUES (1, 10, '2026-10-01', 'Dropped gearbox', 120, 5, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, duration_minutes, created_by, created_at, updated_at)
		VALUES (2, 10, '2026-10-02', 'Measured flywheel', NULL, 5, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, repair_log_id, work_log_entry_id, created_at)
		VALUES (21, '2026/10/def', 'flywheel.jpg', 'image/jpeg', 456, 'file', 10, 1, 'x')`); err != nil {
		t.Fatal(err)
	}

	// Deleting a user clears created_by to NULL.
	if err := exec(`DELETE FROM users WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	var createdBy sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT created_by FROM repair_work_log WHERE id = 1`).Scan(&createdBy); err != nil {
		t.Fatal(err)
	}
	if createdBy.Valid {
		t.Fatalf("created_by after user delete = %v, want NULL", createdBy)
	}

	// Deleting a work log entry clears attachments.work_log_entry_id but keeps the attachment on the repair project.
	if err := exec(`DELETE FROM repair_work_log WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var repairID int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT repair_log_id, work_log_entry_id FROM attachments WHERE id = 21`).Scan(&repairID, &wlID); err != nil {
		t.Fatal(err)
	}
	if repairID != 10 || wlID.Valid {
		t.Fatalf("attachment after work log delete: repair=%d work_log_entry_id=%v", repairID, wlID)
	}

	// Deleting the repair project cascades remaining work log entries.
	if err := exec(`DELETE FROM repair_logs WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM repair_work_log`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d work log entries after deleting repair project", n)
	}
}

// TestZIPAttachmentsMigration covers migration 00038: the attachments rebuild
// keeps every row, column and index and lets ZIP archives in (#112).
func TestZIPAttachmentsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', 'E46', 100000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (10, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, created_at, updated_at) VALUES (3, 10, '2026-10-01', 'Gearbox out', 'x', 'x')`,
		`INSERT INTO vehicle_spec_entries (id, vehicle_id, label, value, sort_order, created_at, updated_at) VALUES (4, 1, 'Wiring', '', 1, 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, repair_log_id, work_log_entry_id, caption, uploaded_by, created_at)
			VALUES (20, 'k1', 'clutch.jpg', 'image/jpeg', 123, 'file', 10, 3, 'Clutch', 5, 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at)
			VALUES (21, 'k2', 'car.png', 'image/png', 9, 'avatar', 1, 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := exec(`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, spec_entry_id, created_at)
		VALUES ('k3', 'a.zip', 'application/zip', 1, 4, 'x')`); err == nil {
		t.Fatal("zip accepted before the migration")
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var caption string
	var wl, by sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT caption, work_log_entry_id, uploaded_by FROM attachments WHERE id = 20 AND repair_log_id = 10`).Scan(&caption, &wl, &by); err != nil {
		t.Fatal(err)
	}
	if caption != "Clutch" || wl.Int64 != 3 || by.Int64 != 5 {
		t.Fatalf("attachment after rebuild: %q %v %v", caption, wl, by)
	}
	var indexes string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
		SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'attachments' AND name NOT LIKE 'sqlite_%' ORDER BY name)`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	// Migrate runs to the latest version: 00044 adds attachments_tyre_set, 00050 the condition and inspection owners.
	if want := "attachments_accessory,attachments_one_avatar,attachments_repair_log,attachments_service_log,attachments_spec_entry,attachments_tyre_set," +
		"idx_attachments_condition_area,idx_attachments_condition_finding,idx_attachments_damage_mark,idx_attachments_inspection,idx_attachments_work_log_entry"; indexes != want {
		t.Fatalf("indexes %q, want %q", indexes, want)
	}

	if err := exec(`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, spec_entry_id, created_at)
		VALUES ('k3', 'a.zip', 'application/zip', 1, 4, 'x')`); err != nil {
		t.Fatalf("zip after the migration: %v", err)
	}
	for _, bad := range []string{
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, spec_entry_id, created_at) VALUES ('k4', 'a.html', 'text/html', 1, 4, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, spec_entry_id, repair_log_id, created_at) VALUES ('k5', 'a.pdf', 'application/pdf', 1, 4, 10, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at) VALUES ('k6', 'b.png', 'image/png', 1, 'avatar', 1, 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid row: %s", bad)
		}
	}

	// Foreign keys still act: the work log link is cleared, the vehicle takes its files along.
	if err := exec(`DELETE FROM repair_work_log WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT work_log_entry_id FROM attachments WHERE id = 20`).Scan(&wl); err != nil || wl.Valid {
		t.Fatalf("work log link after delete: %v %v", wl, err)
	}
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM attachments`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("attachments survived their vehicle: %d %v", left, err)
	}
}

// TestTyreSetsMigration covers migration 00040: tyre_sets, tyre_swaps and
// tyre_tread_measurements tables, vehicle_shares.include_tyres, and role_permissions backfill.
func TestTyreSetsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 39); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'AccLooker', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'accessories.view')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'AccEditor', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (11, 'accessories.view'), (11, 'accessories.write')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (12, 'Nothing', 0, 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 100000, 'x', 'x')`,
		`INSERT INTO vehicle_shares (vehicle_id, token, token_sha256, created_at) VALUES (1, 'tok', x'01', 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	// role_permissions backfill from accessories.* to tyres.*
	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ? AND permission LIKE 'tyres.%' ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"member":    "tyres.delete,tyres.view,tyres.write",
		"viewer":    "tyres.view",
		"AccLooker": "tyres.view",
		"AccEditor": "tyres.view,tyres.write",
		"Nothing":   "",
		"admin":     "",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}

	// vehicle_shares.include_tyres defaults to 0 and enforces 0/1
	var incTyres int
	if err := d.Reader.QueryRowContext(ctx, `SELECT include_tyres FROM vehicle_shares WHERE vehicle_id = 1`).Scan(&incTyres); err != nil || incTyres != 0 {
		t.Fatalf("include_tyres = %d (%v)", incTyres, err)
	}
	if err := exec(`UPDATE vehicle_shares SET include_tyres = 2 WHERE vehicle_id = 1`); err == nil {
		t.Error("accepted include_tyres = 2")
	}

	// Valid inserts into tyre_sets, tyre_swaps, tyre_tread_measurements
	for _, stmt := range []string{
		`INSERT INTO tyre_sets (id, vehicle_id, name, season, created_at, updated_at) VALUES (1, 1, 'Summer', 'summer', 'x', 'x')`,
		`INSERT INTO tyre_sets (id, vehicle_id, name, season, purchase_cost_cents, retired, created_at, updated_at) VALUES (2, 1, 'Winter', 'winter', 50000, 0, 'x', 'x')`,
		`INSERT INTO tyre_swaps (id, vehicle_id, mounted_set_id, unmounted_set_id, swapped_on, odometer_km, created_at, updated_at) VALUES (1, 1, 1, NULL, '2026-04-01', 100000, 'x', 'x')`,
		`INSERT INTO tyre_tread_measurements (id, tyre_set_id, measured_on, front_left_mm, front_right_mm, rear_left_mm, rear_right_mm, created_at, updated_at) VALUES (1, 1, '2026-05-01', 6.5, 6.4, 7.0, 7.1, 'x', 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	// CHECK constraints
	for _, bad := range []string{
		`INSERT INTO tyre_sets (vehicle_id, name, season, created_at, updated_at) VALUES (1, '   ', 'summer', 'x', 'x')`,
		`INSERT INTO tyre_sets (vehicle_id, name, season, created_at, updated_at) VALUES (1, '` + strings.Repeat("a", 121) + `', 'summer', 'x', 'x')`,
		`INSERT INTO tyre_sets (vehicle_id, name, season, created_at, updated_at) VALUES (1, 'Track', 'slick', 'x', 'x')`,
		`INSERT INTO tyre_sets (vehicle_id, name, season, purchase_cost_cents, created_at, updated_at) VALUES (1, 'BadCost', 'other', -1, 'x', 'x')`,
		`INSERT INTO tyre_sets (vehicle_id, name, season, retired, created_at, updated_at) VALUES (1, 'BadRetired', 'other', 2, 'x', 'x')`,
		`INSERT INTO tyre_swaps (vehicle_id, mounted_set_id, swapped_on, odometer_km, created_at, updated_at) VALUES (1, 1, '2026-04-02', -1, 'x', 'x')`,
		`INSERT INTO tyre_tread_measurements (tyre_set_id, measured_on, front_left_mm, created_at, updated_at) VALUES (1, '2026-05-02', -0.1, 'x', 'x')`,
		`INSERT INTO tyre_tread_measurements (tyre_set_id, measured_on, rear_mm, created_at, updated_at) VALUES (1, '2026-05-02', 50.1, 'x', 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid row: %s", bad)
		}
	}

	// Deleting tyre set 1 clears mounted_set_id on swap 1 and cascades tread measurement 1.
	if err := exec(`DELETE FROM tyre_sets WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var mounted sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT mounted_set_id FROM tyre_swaps WHERE id = 1`).Scan(&mounted); err != nil || mounted.Valid {
		t.Fatalf("mounted_set_id after set delete = %v (%v)", mounted, err)
	}
	var treadLeft int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM tyre_tread_measurements`).Scan(&treadLeft); err != nil || treadLeft != 0 {
		t.Fatalf("tread measurements left = %d (%v)", treadLeft, err)
	}

	// Deleting the vehicle cascades remaining tyre_sets and tyre_swaps.
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM tyre_sets) + (SELECT count(*) FROM tyre_swaps)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows survived their vehicle: %d %v", left, err)
	}
}

// TestServiceItemAxleMigration covers migration 00041: service_log_items
// adds axle with its CHECK constraint, keeps existing columns and CHECKs
// (including quantity_unit), and replaces the unique constraint so front+rear
// pairs succeed while duplicate same-axle rows fail (#117).
func TestServiceItemAxleMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 40); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', '330d', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (1, 1, '2026-10-01', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (2, 1, '2026-10-02', 100500, 'x', 'x')`,
		`INSERT INTO service_log_items (id, service_log_id, category_id, brand, quantity_ml, quantity_unit, cost_type, sort_order) VALUES (1, 1, 1, 'Castrol', 6500, 'L', 'fluids', 1)`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	// Before migration, duplicate (service_log_id, category_id) fails.
	if exec(`INSERT INTO service_log_items (service_log_id, category_id, cost_type, sort_order) VALUES (1, 1, 'fluids', 2)`) == nil {
		t.Fatal("duplicate category accepted before migration")
	}
	// Up to 00041 only: 00056 drops the unique index again (#227).
	if _, err := p.UpTo(ctx, 41); err != nil {
		t.Fatal(err)
	}

	var fk int
	if err := d.Writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d (%v)", fk, err)
	}
	rows, err := d.Writer.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violations after migration")
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}

	var brand, unit string
	var ml int64
	var axle sql.NullString
	if err := d.Reader.QueryRowContext(ctx, `SELECT brand, quantity_ml, quantity_unit, axle FROM service_log_items WHERE id = 1`).
		Scan(&brand, &ml, &unit, &axle); err != nil {
		t.Fatal(err)
	}
	if brand != "Castrol" || ml != 6500 || unit != "L" || axle.Valid {
		t.Fatalf("existing row changed: %q %d %q %v", brand, ml, unit, axle)
	}

	var indexes string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
		SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'service_log_items' AND name NOT LIKE 'sqlite_%' ORDER BY name)`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if want := "service_log_items_category,service_log_items_unique"; indexes != want {
		t.Fatalf("indexes %q, want %q", indexes, want)
	}

	// Valid front + rear pair on the same service_log_id + category_id succeeds, and 'both' on another log succeeds.
	for _, stmt := range []string{
		`INSERT INTO service_log_items (service_log_id, category_id, brand, cost_type, sort_order, axle) VALUES (1, 10, 'ATE', 'parts', 2, 'front')`,
		`INSERT INTO service_log_items (service_log_id, category_id, brand, cost_type, sort_order, axle) VALUES (1, 10, 'Brembo', 'parts', 3, 'rear')`,
		`INSERT INTO service_log_items (service_log_id, category_id, brand, cost_type, sort_order, axle) VALUES (2, 10, 'Textar', 'parts', 1, 'both')`,
		`UPDATE service_log_items SET quantity_ml = 4732, quantity_unit = 'qt' WHERE id = 1`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	// Duplicate same-axle (including NULL+NULL), invalid axle, and preserved CHECK constraints fail.
	for _, bad := range []string{
		`INSERT INTO service_log_items (service_log_id, category_id, cost_type, sort_order) VALUES (1, 1, 'fluids', 4)`,
		`INSERT INTO service_log_items (service_log_id, category_id, cost_type, sort_order, axle) VALUES (1, 10, 'parts', 4, 'front')`,
		`INSERT INTO service_log_items (service_log_id, category_id, cost_type, sort_order, axle) VALUES (2, 10, 'parts', 2, 'both')`,
		`INSERT INTO service_log_items (service_log_id, category_id, cost_type, sort_order, axle) VALUES (2, 11, 'parts', 2, 'left')`,
		`UPDATE service_log_items SET quantity_unit = 'pt' WHERE id = 1`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid row: %s", bad)
		}
	}

	// Cascade delete from service_logs still works.
	if err := exec(`DELETE FROM service_logs WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM service_log_items WHERE service_log_id = 1`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("items left after log delete = %d (%v)", left, err)
	}
}

func sqlInt(n int64) string { return strconv.FormatInt(n, 10) }

// TestTyreSetFilesCostsMigration covers migration 00044 (#146): attachments
// keeps every row and index and gains the tyre set owner, tyre sets get a
// wheels cost, and a swap may point at a service log entry.
func TestTyreSetFilesCostsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 43); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', 'E46', 100000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (10, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, created_at, updated_at) VALUES (3, 10, '2026-10-01', 'Gearbox out', 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (7, 1, '2026-10-01', 100000, 'x', 'x')`,
		`INSERT INTO tyre_sets (id, vehicle_id, name, season, purchase_cost_cents, created_at, updated_at) VALUES (1, 1, 'Winter', 'winter', 50000, 'x', 'x')`,
		`INSERT INTO tyre_swaps (id, vehicle_id, mounted_set_id, swapped_on, created_at, updated_at) VALUES (1, 1, 1, '2026-10-01', 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, repair_log_id, work_log_entry_id, caption, uploaded_by, created_at)
			VALUES (20, 'k1', 'clutch.jpg', 'image/jpeg', 123, 'file', 10, 3, 'Clutch', 5, 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at)
			VALUES (21, 'k2', 'car.png', 'image/png', 9, 'avatar', 1, 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var caption string
	var wl, by sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT caption, work_log_entry_id, uploaded_by FROM attachments WHERE id = 20 AND repair_log_id = 10`).Scan(&caption, &wl, &by); err != nil {
		t.Fatal(err)
	}
	if caption != "Clutch" || wl.Int64 != 3 || by.Int64 != 5 {
		t.Fatalf("attachment after rebuild: %q %v %v", caption, wl, by)
	}
	var indexes string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
		SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'attachments' AND name NOT LIKE 'sqlite_%' ORDER BY name)`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	// 00050 adds the condition and inspection owners.
	if want := "attachments_accessory,attachments_one_avatar,attachments_repair_log,attachments_service_log,attachments_spec_entry,attachments_tyre_set," +
		"idx_attachments_condition_area,idx_attachments_condition_finding,idx_attachments_damage_mark,idx_attachments_inspection,idx_attachments_work_log_entry"; indexes != want {
		t.Fatalf("indexes %q, want %q", indexes, want)
	}

	// Tyre set attachments; still exactly one owner.
	if err := exec(`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, tyre_set_id, created_at)
		VALUES (22, 'k3', 'invoice.pdf', 'application/pdf', 1, 1, 'x')`); err != nil {
		t.Fatalf("tyre set attachment: %v", err)
	}
	for _, bad := range []string{
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, tyre_set_id, repair_log_id, created_at) VALUES ('k4', 'a.pdf', 'application/pdf', 1, 1, 10, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, tyre_set_id, created_at) VALUES ('k5', 'a.pdf', 'application/pdf', 1, 99, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, created_at) VALUES ('k6', 'a.pdf', 'application/pdf', 1, 'x')`,
		`UPDATE tyre_sets SET wheels_cost_cents = -1 WHERE id = 1`,
		`UPDATE tyre_swaps SET service_log_id = 99 WHERE id = 1`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid change: %s", bad)
		}
	}

	// Existing sets keep their tyres cost and get no wheels cost.
	var tyresCost, wheelsCost sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT purchase_cost_cents, wheels_cost_cents FROM tyre_sets WHERE id = 1`).Scan(&tyresCost, &wheelsCost); err != nil {
		t.Fatal(err)
	}
	if tyresCost.Int64 != 50000 || wheelsCost.Valid {
		t.Fatalf("tyre set costs after migration: %v %v", tyresCost, wheelsCost)
	}
	if err := exec(`UPDATE tyre_sets SET wheels_cost_cents = 30000 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}

	// Deleting the service log entry clears the swap's link but keeps the swap.
	if err := exec(`UPDATE tyre_swaps SET service_log_id = 7 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM service_logs WHERE id = 7`); err != nil {
		t.Fatal(err)
	}
	var link sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT service_log_id FROM tyre_swaps WHERE id = 1`).Scan(&link); err != nil || link.Valid {
		t.Fatalf("service_log_id after entry delete: %v %v", link, err)
	}

	// Deleting the set takes its attachments along; the vehicle takes the rest.
	if err := exec(`DELETE FROM tyre_sets WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM attachments WHERE id = 22`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("tyre set attachment survived its set: %d %v", left, err)
	}
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM attachments`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("attachments survived their vehicle: %d %v", left, err)
	}
}

// TestShareRepairsPhotoMigration covers migration 00045 (#152, #153): an
// existing link keeps its options and gets the new ones off, which accept
// only 0 and 1.
func TestShareRepairsPhotoMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 44); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', 'E46', 100000, 'x', 'x')`,
		`INSERT INTO vehicle_shares (vehicle_id, token, token_sha256, include_tyres, created_at) VALUES (1, 'tok', x'01', 1, 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var tyres, repairs, diagnosis, photo int
	if err := d.Reader.QueryRowContext(ctx, `SELECT include_tyres, include_repairs, include_repair_diagnosis, include_photo
		FROM vehicle_shares WHERE vehicle_id = 1`).Scan(&tyres, &repairs, &diagnosis, &photo); err != nil {
		t.Fatal(err)
	}
	if tyres != 1 || repairs != 0 || diagnosis != 0 || photo != 0 {
		t.Fatalf("options = %d %d %d %d", tyres, repairs, diagnosis, photo)
	}
	for _, col := range []string{"include_repairs", "include_repair_diagnosis", "include_photo"} {
		if err := exec(`UPDATE vehicle_shares SET ` + col + ` = 1 WHERE vehicle_id = 1`); err != nil {
			t.Errorf("%s = 1: %v", col, err)
		}
		if err := exec(`UPDATE vehicle_shares SET ` + col + ` = 2 WHERE vehicle_id = 1`); err == nil {
			t.Errorf("accepted %s = 2", col)
		}
	}
}

// TestLibraryMigration covers migration 00046 (#170): the permission grants,
// the full-text index kept in sync by triggers, and the cascades.
func TestLibraryMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 45); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) error {
		_, err := d.Writer.ExecContext(ctx, q, args...)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'Looker', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'attachments.view')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'Fixer', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (11, 'repairs.view'), (11, 'repairs.write')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'BMW', 'E46', 100000, 'x', 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ? AND permission LIKE 'library.%' ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"admin":  "",
		"member": "library.delete,library.manage,library.view,library.write",
		"viewer": "library.view",
		"Looker": "library.view",
		"Fixer":  "library.write",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}

	for _, stmt := range []string{
		`INSERT INTO library_documents (id, vehicle_id, title, file_name, storage_key, size_bytes, sha256, source, created_at, updated_at)
			VALUES (1, 1, 'Workshop manual', 'e46.pdf', '2026/12/a.pdf', 1, 'x', 'upload', 'x', 'x')`,
		`INSERT INTO library_documents (id, vehicle_id, title, file_name, storage_key, size_bytes, sha256, source, created_at, updated_at)
			VALUES (2, NULL, 'Torque tables', 't.pdf', '2026/12/b.pdf', 1, 'x', 'webdav', 'x', 'x')`,
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (1, 1, 'Zylinderkopf Anzugsmoment', 'pdf')`,
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (1, 2, '', 'none')`,
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (2, 1, 'Wheel bolts', 'pdf')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	match := func(q string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(p.document_id || ':' || p.page, ','), '') FROM (
			SELECT p.document_id, p.page FROM library_pages_fts f JOIN library_pages p ON p.id = f.rowid
			WHERE library_pages_fts MATCH ? ORDER BY p.document_id, p.page) p`, q).Scan(&out); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return out
	}
	if got := match("anzugsmoment"); got != "1:1" {
		t.Errorf("text: %q", got)
	}
	if err := exec(`UPDATE library_pages SET caption = 'Wiring diagram – Lüfter' WHERE document_id = 1 AND page = 2`); err != nil {
		t.Fatal(err)
	}
	if got := match("caption:lufter"); got != "1:2" {
		t.Errorf("caption without diacritics: %q", got)
	}
	// Reindexing keeps the caption; the upsert updates the indexed text.
	if err := exec(`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (1, 2, 'Relais K5', 'ocr')
		ON CONFLICT (document_id, page) DO UPDATE SET text = excluded.text, text_source = excluded.text_source`); err != nil {
		t.Fatal(err)
	}
	if got := match("relais AND wiring"); got != "1:2" {
		t.Errorf("text and kept caption: %q", got)
	}
	if got := match("zylinderkopf OR wheel"); got != "1:1,2:1" {
		t.Errorf("both documents: %q", got)
	}
	// Deleting the vehicle removes its documents, their pages and index rows.
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if got := match("anzugsmoment OR relais OR wiring"); got != "" {
		t.Errorf("index rows survived the document: %q", got)
	}
	if got := match("wheel"); got != "2:1" {
		t.Errorf("general document: %q", got)
	}
	if err := exec(`INSERT INTO library_pages_fts (library_pages_fts, rank) VALUES ('integrity-check', 1)`); err != nil {
		t.Errorf("index out of sync with library_pages: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (2, 0, '', 'none')`,
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (2, 1, '', 'none')`,
		`INSERT INTO library_pages (document_id, page, text, text_source) VALUES (2, 3, '', 'scan')`,
		`UPDATE library_documents SET status = 'done' WHERE id = 2`,
		`UPDATE library_documents SET source = 'ftp' WHERE id = 2`,
		`UPDATE library_documents SET title = ' ' WHERE id = 2`,
	} {
		if err := exec(stmt); err == nil {
			t.Errorf("accepted: %s", stmt)
		}
	}
}

// TestLibraryReindexMigration covers migration 00047 (#180): indexed and
// failed documents go back into the queue once; others keep their status.
func TestLibraryReindexMigration(t *testing.T) {
	ctx := context.Background()
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 46); err != nil {
		t.Fatal(err)
	}
	for id, st := range []struct{ status, failure string }{
		{"ready", ""}, {"failed", "library.unreadable"}, {"queued", ""}, {"indexing", ""}, {"ocr", ""},
	} {
		if _, err := d.Writer.ExecContext(ctx, `INSERT INTO library_documents (id, title, file_name, storage_key, size_bytes, sha256, source, status, failure, created_at, updated_at)
			VALUES (?, 'Manual', 'm.pdf', ?, 1, 'x', 'upload', ?, ?, 'x', 'x')`, id+1, "k"+strconv.Itoa(id), st.status, st.failure); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(status || ':' || failure, ',') FROM (SELECT status, failure FROM library_documents ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "queued:,queued:,queued:,indexing:,ocr:"; got != want {
		t.Fatalf("documents = %q, want %q", got, want)
	}
}

// TestFuelLoggingMigration covers migration 00048 (#184): odometer_readings is
// rebuilt with every column and index, accepts fill-up readings and loses
// them with their fill-up; roles get the fuel permissions from their service
// log and vehicle permissions; the new switches and units have their
// defaults and checks.
func TestFuelLoggingMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 47); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'Logger', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'service_logs.view'), (10, 'service_logs.write')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'Editor', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (11, 'vehicles.edit')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (7, 1, '2026-10-01', 99000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (8, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, note) VALUES (1, 1, '2026-09-01', 98000, 'initial', 'c1', '')`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id) VALUES (2, 1, '2026-10-01', 99000, 'service_log', 'c2', 7)`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, repair_log_id) VALUES (3, 1, '2026-10-05', 99500, 'repair_completion', 'c3', 8)`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, original_odometer_km, original_reading_date, corrected_at, deleted_at, note)
			VALUES (4, 1, '2026-10-10', 100000, 'quick_update', 'c4', 10000, '2026-10-09', 'k', 'del', 'typo')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var got string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(r, '|') FROM (SELECT
		id || ',' || vehicle_id || ',' || reading_date || ',' || odometer_km || ',' || source || ',' || created_at || ',' ||
		COALESCE(service_log_id, '') || ',' || COALESCE(repair_log_id, '') || ',' || COALESCE(original_odometer_km, '') || ',' ||
		COALESCE(original_reading_date, '') || ',' || COALESCE(corrected_at, '') || ',' || COALESCE(deleted_at, '') || ',' ||
		note || ',' || COALESCE(fuel_fill_up_id, '') AS r FROM odometer_readings ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "1,1,2026-09-01,98000,initial,c1,,,,,,,,|2,1,2026-10-01,99000,service_log,c2,7,,,,,,,|" +
		"3,1,2026-10-05,99500,repair_completion,c3,,8,,,,,,|4,1,2026-10-10,100000,quick_update,c4,,,10000,2026-10-09,k,del,typo,"
	if got != want {
		t.Fatalf("readings after rebuild:\n%s\nwant\n%s", got, want)
	}
	var indexes string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
		SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'odometer_readings' AND name NOT LIKE 'sqlite_%' ORDER BY name)`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	// 00050 adds the condition report and inspection owners.
	if want := "idx_odometer_readings_condition_report,idx_odometer_readings_fuel_fill_up,idx_odometer_readings_inspection,odometer_readings_vehicle"; indexes != want {
		t.Fatalf("indexes %q, want %q", indexes, want)
	}

	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ? AND permission LIKE 'fuel%' ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"admin":  "",
		"member": "fuel.delete,fuel.view,fuel.write,fuel_logging.manage",
		"viewer": "fuel.view",
		"Logger": "fuel.view,fuel.write",
		"Editor": "fuel_logging.manage",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}

	// Defaults of the new columns.
	var logging int64
	var userUnit, defaultUnit string
	if err := d.Reader.QueryRowContext(ctx, `SELECT v.fuel_logging, u.fuel_economy_unit FROM vehicles v, users u WHERE v.id = 1 AND u.id = 5`).Scan(&logging, &userUnit); err != nil {
		t.Fatal(err)
	}
	if err := exec(`INSERT OR IGNORE INTO instance_settings (id) VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT default_fuel_economy_unit FROM instance_settings WHERE id = 1`).Scan(&defaultUnit); err != nil {
		t.Fatal(err)
	}
	if logging != 0 || userUnit != "l_per_100km" || defaultUnit != "l_per_100km" {
		t.Fatalf("defaults: %d %q %q", logging, userUnit, defaultUnit)
	}

	for _, stmt := range []string{
		`UPDATE vehicles SET fuel_logging = 1 WHERE id = 1`,
		`UPDATE users SET fuel_economy_unit = 'mpg_uk' WHERE id = 5`,
		`UPDATE instance_settings SET default_fuel_economy_unit = 'km_per_l' WHERE id = 1`,
		`INSERT INTO fuel_fill_ups (id, vehicle_id, fill_date, odometer_km, volume_ml, price_per_l_cents, total_cost_cents, created_by, created_at, updated_at)
			VALUES (1, 1, '2026-10-20', 100500, 42150, 179.9, 7583, 5, 'x', 'x')`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, fuel_fill_up_id) VALUES (5, 1, '2026-10-20', 100500, 'fuel_fill_up', 'x', 1)`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, bad := range []string{
		`UPDATE vehicles SET fuel_logging = 2 WHERE id = 1`,
		`UPDATE users SET fuel_economy_unit = 'mpg' WHERE id = 5`,
		`UPDATE instance_settings SET default_fuel_economy_unit = 'l' WHERE id = 1`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at) VALUES (1, '2026-10-20', 1, 'fuel', 'x')`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at, fuel_fill_up_id) VALUES (1, '2026-10-20', 1, 'fuel_fill_up', 'x', 99)`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at, service_log_id) VALUES (1, '2026-10-20', 1, 'service_log', 'x', 99)`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, created_at, updated_at) VALUES (1, '2026-10-20', 0, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, created_at, updated_at) VALUES (1, '2026-10-20', 2000001, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, odometer_km, created_at, updated_at) VALUES (1, '2026-10-20', 1, -1, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, price_per_l_cents, created_at, updated_at) VALUES (1, '2026-10-20', 1, -0.5, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, total_cost_cents, created_at, updated_at) VALUES (1, '2026-10-20', 1, 100000001, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, full_tank, created_at, updated_at) VALUES (1, '2026-10-20', 1, 2, 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, created_at, updated_at) VALUES (99, '2026-10-20', 1, 'x', 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid change: %s", bad)
		}
	}

	// Deleting the service entry and the fill-up takes their readings along;
	// deleting the user keeps the fill-up.
	for _, stmt := range []string{`DELETE FROM service_logs WHERE id = 7`, `DELETE FROM users WHERE id = 5`} {
		if err := exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	var by sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT created_by FROM fuel_fill_ups WHERE id = 1`).Scan(&by); err != nil || by.Valid {
		t.Fatalf("created_by after user delete: %v %v", by, err)
	}
	if err := exec(`DELETE FROM fuel_fill_ups WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(id, ',') FROM (SELECT id FROM odometer_readings ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1,3,4" {
		t.Fatalf("readings after deletes: %q", got)
	}

	// Deleting the vehicle takes its fill-ups along.
	if err := exec(`INSERT INTO fuel_fill_ups (id, vehicle_id, fill_date, volume_ml, created_at, updated_at) VALUES (2, 1, '2026-10-21', 1000, 'x', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM fuel_fill_ups`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("fill-ups survived their vehicle: %d %v", left, err)
	}
}

// TestToolInventoryMigration covers migration 00049 (#185): roles get the
// tool permissions from their repair permissions; the inventory tables check
// their values, keep tools when their place is deleted and drop repair links
// with either side.
func TestToolInventoryMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 48); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'Writer', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'repairs.view'), (10, 'repairs.write')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'Cleaner', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (11, 'repairs.delete')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ? AND permission LIKE 'tools.%' ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"admin":   "",
		"member":  "tools.delete,tools.view,tools.write",
		"viewer":  "tools.view",
		"Writer":  "tools.view,tools.write",
		"Cleaner": "tools.delete",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}

	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 1000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (8, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO tool_locations (id, name, position, created_at, updated_at) VALUES (1, 'Garage', 1, 'x', 'x')`,
		`INSERT INTO tool_units (id, location_id, kind, name, columns, rows, position, created_at, updated_at) VALUES (2, 1, 'toolbox', 'Box', 4, 3, 1, 'x', 'x')`,
		`INSERT INTO tool_compartments (id, unit_id, kind, name, col, row, created_at, updated_at) VALUES (3, 2, 'drawer', 'Top', 0, 0, 'x', 'x')`,
		`INSERT INTO tools (id, name, compartment_id, created_at, updated_at) VALUES (4, 'Socket', 3, 'x', 'x')`,
		`INSERT INTO tools (id, name, unit_id, size_mm, voltage_v, created_at, updated_at) VALUES (5, 'Drill', 2, 10, 18, 'x', 'x')`,
		`INSERT INTO tools (id, name, status, status_person, status_date, created_at, updated_at) VALUES (6, 'Puller', 'lent', 'Anna', '2026-12-01', 'x', 'x')`,
		`INSERT INTO repair_log_tools (repair_log_id, tool_id, position) VALUES (8, 4, 1), (8, 6, 2)`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO tool_locations (name, position, created_at, updated_at) VALUES (' ', 1, 'x', 'x')`,
		`INSERT INTO tool_units (location_id, kind, name, columns, rows, position, created_at, updated_at) VALUES (1, 'crate', 'B', 1, 1, 1, 'x', 'x')`,
		`INSERT INTO tool_units (location_id, kind, name, columns, rows, position, created_at, updated_at) VALUES (1, 'wall', 'B', 0, 1, 1, 'x', 'x')`,
		`INSERT INTO tool_units (location_id, kind, name, columns, rows, position, created_at, updated_at) VALUES (1, 'wall', 'B', 1, 51, 1, 'x', 'x')`,
		`INSERT INTO tool_units (location_id, kind, name, columns, rows, position, created_at, updated_at) VALUES (99, 'wall', 'B', 1, 1, 1, 'x', 'x')`,
		`INSERT INTO tool_compartments (unit_id, kind, name, col, row, created_at, updated_at) VALUES (2, 'tray', 'C', 0, 1, 'x', 'x')`,
		`INSERT INTO tool_compartments (unit_id, kind, name, col, row, created_at, updated_at) VALUES (2, 'bin', 'C', -1, 1, 'x', 'x')`,
		`INSERT INTO tool_compartments (unit_id, kind, name, col, row, col_span, created_at, updated_at) VALUES (2, 'bin', 'C', 0, 1, 0, 'x', 'x')`,
		`INSERT INTO tools (name, unit_id, compartment_id, created_at, updated_at) VALUES ('T', 2, 3, 'x', 'x')`,
		`INSERT INTO tools (name, size_mm, created_at, updated_at) VALUES ('T', 0, 'x', 'x')`,
		`INSERT INTO tools (name, size_mm, created_at, updated_at) VALUES ('T', 100001, 'x', 'x')`,
		`INSERT INTO tools (name, voltage_v, created_at, updated_at) VALUES ('T', 1001, 'x', 'x')`,
		`INSERT INTO tools (name, power_source, created_at, updated_at) VALUES ('T', 'steam', 'x', 'x')`,
		`INSERT INTO tools (name, standard, created_at, updated_at) VALUES ('T', 'imperial', 'x', 'x')`,
		`INSERT INTO tools (name, status, created_at, updated_at) VALUES ('T', 'lent', 'x', 'x')`,
		`INSERT INTO tools (name, status_person, created_at, updated_at) VALUES ('T', 'Anna', 'x', 'x')`,
		`INSERT INTO tools (name, status_date, created_at, updated_at) VALUES ('T', '2026-12-01', 'x', 'x')`,
		`INSERT INTO tools (name, compartment_id, created_at, updated_at) VALUES ('T', 99, 'x', 'x')`,
		`INSERT INTO repair_log_tools (repair_log_id, tool_id, position) VALUES (8, 4, 3)`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid change: %s", bad)
		}
	}

	// Deleting the location takes units and compartments along and leaves
	// the tools without a place.
	if err := exec(`DELETE FROM tool_locations WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(r, '|') FROM (SELECT id || ',' || COALESCE(unit_id, '') || ',' || COALESCE(compartment_id, '') AS r FROM tools ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "4,,|5,,|6,," {
		t.Fatalf("tools after location delete: %q", got)
	}
	var units, comps int
	if err := d.Reader.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM tool_units), (SELECT count(*) FROM tool_compartments)`).Scan(&units, &comps); err != nil || units != 0 || comps != 0 {
		t.Fatalf("units %d, compartments %d survived their location: %v", units, comps, err)
	}

	// Links go with their tool or their project.
	if err := exec(`DELETE FROM tools WHERE id = 4`); err != nil {
		t.Fatal(err)
	}
	var links int
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM repair_log_tools`).Scan(&links); err != nil || links != 1 {
		t.Fatalf("links after tool delete: %d %v", links, err)
	}
	if err := exec(`DELETE FROM repair_logs WHERE id = 8`); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT count(*) FROM repair_log_tools`).Scan(&links); err != nil || links != 0 {
		t.Fatalf("links after project delete: %d %v", links, err)
	}
}

// TestConditionInspectionsMigration covers migration 00050 (#186):
// attachments and odometer_readings are rebuilt with every column and index
// and accept the new owners; roles get the condition report and inspection
// permissions from their repair, service log and vehicle permissions; the new
// tables check their values and go with their owners.
func TestConditionInspectionsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 49); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (10, 'Fixer', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (10, 'repairs.view'), (10, 'repairs.write')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (11, 'Logger', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (11, 'service_logs.view'), (11, 'service_logs.delete')`,
		`INSERT INTO roles (id, custom_name, all_vehicles, created_at, updated_at) VALUES (12, 'Editor', 0, 'x', 'x')`,
		`INSERT INTO role_permissions (role_id, permission) VALUES (12, 'vehicles.edit')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (7, 1, '2026-10-01', 99000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (8, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, created_at, updated_at) VALUES (3, 8, '2026-10-01', 'Gearbox out', 'x', 'x')`,
		`INSERT INTO tyre_sets (id, vehicle_id, name, season, created_at, updated_at) VALUES (2, 1, 'Summer', 'summer', 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (id, vehicle_id, fill_date, odometer_km, volume_ml, created_at, updated_at) VALUES (4, 1, '2026-10-20', 100500, 42000, 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at)
			VALUES (20, 'k1', 'car.png', 'image/png', 9, 'avatar', 1, 'c1')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, repair_log_id, work_log_entry_id, caption, uploaded_by, created_at)
			VALUES (21, 'k2', 'clutch.jpg', 'image/jpeg', 123, 8, 3, 'Clutch', 5, 'c2')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, tyre_set_id, created_at)
			VALUES (22, 'k3', 'bill.pdf', 'application/pdf', 7, 2, 'c3')`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, service_log_id) VALUES (1, 1, '2026-10-01', 99000, 'service_log', 'c1', 7)`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, fuel_fill_up_id) VALUES (2, 1, '2026-10-20', 100500, 'fuel_fill_up', 'c2', 4)`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, original_odometer_km, original_reading_date, corrected_at, deleted_at, note)
			VALUES (3, 1, '2026-10-10', 100000, 'quick_update', 'c3', 10000, '2026-10-09', 'k', 'del', 'typo')`,
		`INSERT INTO reminders (id, vehicle_id, title, interval_months, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (30, 1, 'Wash', 1, '2026-10-01', 0, 'x', 'x', 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var got string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(r, '|') FROM (SELECT
		id || ',' || storage_key || ',' || original_name || ',' || mime_type || ',' || size_bytes || ',' || purpose || ',' ||
		COALESCE(vehicle_id, '') || ',' || COALESCE(repair_log_id, '') || ',' || COALESCE(work_log_entry_id, '') || ',' ||
		COALESCE(tyre_set_id, '') || ',' || caption || ',' || COALESCE(uploaded_by, '') || ',' || created_at || ',' ||
		COALESCE(condition_area_id, '') || ',' || COALESCE(condition_finding_id, '') || ',' || COALESCE(inspection_id, '') || ',' ||
		COALESCE(photo_phase, '') AS r FROM attachments ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "20,k1,car.png,image/png,9,avatar,1,,,,,,c1,,,,|21,k2,clutch.jpg,image/jpeg,123,file,,8,3,,Clutch,5,c2,,,,|" +
		"22,k3,bill.pdf,application/pdf,7,file,,,,2,,,c3,,,,"
	if got != want {
		t.Fatalf("attachments after rebuild:\n%s\nwant\n%s", got, want)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(r, '|') FROM (SELECT
		id || ',' || vehicle_id || ',' || reading_date || ',' || odometer_km || ',' || source || ',' || created_at || ',' ||
		COALESCE(service_log_id, '') || ',' || COALESCE(repair_log_id, '') || ',' || COALESCE(original_odometer_km, '') || ',' ||
		COALESCE(original_reading_date, '') || ',' || COALESCE(corrected_at, '') || ',' || COALESCE(deleted_at, '') || ',' ||
		note || ',' || COALESCE(fuel_fill_up_id, '') || ',' || COALESCE(condition_report_id, '') || ',' ||
		COALESCE(inspection_id, '') AS r FROM odometer_readings ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want = "1,1,2026-10-01,99000,service_log,c1,7,,,,,,,,,|2,1,2026-10-20,100500,fuel_fill_up,c2,,,,,,,,4,,|" +
		"3,1,2026-10-10,100000,quick_update,c3,,,10000,2026-10-09,k,del,typo,,,"
	if got != want {
		t.Fatalf("readings after rebuild:\n%s\nwant\n%s", got, want)
	}
	for table, want := range map[string]string{
		"attachments": "attachments_accessory,attachments_one_avatar,attachments_repair_log,attachments_service_log,attachments_spec_entry," +
			"attachments_tyre_set,idx_attachments_condition_area,idx_attachments_condition_finding,idx_attachments_damage_mark,idx_attachments_inspection,idx_attachments_work_log_entry",
		"odometer_readings": "idx_odometer_readings_condition_report,idx_odometer_readings_fuel_fill_up,idx_odometer_readings_inspection,odometer_readings_vehicle",
		"reminders":         "idx_reminders_inspection_type,reminders_category,reminders_hour_meter,reminders_vehicle_state",
	} {
		var indexes string
		if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
			SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name NOT LIKE 'sqlite_%' ORDER BY name)`, table).Scan(&indexes); err != nil {
			t.Fatal(err)
		}
		if indexes != want {
			t.Errorf("%s indexes %q, want %q", table, indexes, want)
		}
	}

	perms := func(role string) string {
		var out string
		if err := d.Reader.QueryRowContext(ctx, `SELECT COALESCE(group_concat(permission, ','), '') FROM (
			SELECT permission FROM role_permissions rp JOIN roles r ON r.id = rp.role_id
			WHERE COALESCE(r.builtin_key, r.custom_name) = ?
			  AND (permission LIKE 'condition_reports.%' OR permission LIKE 'inspections.%' OR permission LIKE 'inspection_tracking.%')
			ORDER BY permission)`, role).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for role, want := range map[string]string{
		"admin": "",
		"member": "condition_reports.delete,condition_reports.view,condition_reports.write,inspection_tracking.manage," +
			"inspections.delete,inspections.view,inspections.write",
		"viewer": "condition_reports.view,inspections.view",
		"Fixer":  "condition_reports.view,condition_reports.write",
		"Logger": "inspections.delete,inspections.view",
		"Editor": "inspection_tracking.manage",
	} {
		if got := perms(role); got != want {
			t.Errorf("%s: %q, want %q", role, got, want)
		}
	}

	var tracking int64
	var reminderType sql.NullInt64
	if err := d.Reader.QueryRowContext(ctx, `SELECT v.inspection_tracking, r.inspection_type_id FROM vehicles v, reminders r WHERE v.id = 1 AND r.id = 30`).Scan(&tracking, &reminderType); err != nil {
		t.Fatal(err)
	}
	if tracking != 0 || reminderType.Valid {
		t.Fatalf("defaults: tracking %d, reminder type %v", tracking, reminderType)
	}

	for _, stmt := range []string{
		`UPDATE vehicles SET inspection_tracking = 1 WHERE id = 1`,
		`INSERT INTO condition_reports (id, vehicle_id, report_date, odometer_km, title, tread_front_left_mm, pad_front_mm, disc_front_mm, created_by, created_at, updated_at)
			VALUES (1, 1, '2026-11-01', 101000, 'Autumn', 6.5, 50, 100, 5, 'x', 'x')`,
		`INSERT INTO condition_report_areas (id, report_id, area) VALUES (1, 1, 'body_paint'), (2, 1, 'brakes')`,
		`INSERT INTO condition_findings (id, area_id, description, repair_log_id, sort_order, created_by, created_at, updated_at) VALUES (1, 1, 'Scratch', 8, 1, 5, 'x', 'x')`,
		`INSERT INTO inspection_types (id, vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 1, 'TÜV', 24, 'x', 'x')`,
		`INSERT INTO inspection_types (id, vehicle_id, name, interval_months, lead_days, created_at, updated_at) VALUES (2, 1, 'Emissions', 12, 0, 'x', 'x')`,
		`INSERT INTO inspections (id, inspection_type_id, vehicle_id, inspection_date, odometer_km, result, next_due_date, created_by, created_at, updated_at)
			VALUES (1, 1, 1, '2026-11-02', 101100, 'passed_with_defects', '2028-11-30', 5, 'x', 'x')`,
		`INSERT INTO inspection_defects (id, inspection_id, description, repair_log_id, sort_order) VALUES (1, 1, 'Wiper blades', 8, 1)`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, condition_area_id, created_at) VALUES (23, 'k4', 'a.jpg', 'image/jpeg', 1, 1, 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, condition_finding_id, photo_phase, created_at) VALUES (24, 'k5', 'b.jpg', 'image/jpeg', 1, 1, 'before', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, inspection_id, created_at) VALUES (25, 'k6', 'r.pdf', 'application/pdf', 1, 1, 'x')`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, condition_report_id) VALUES (4, 1, '2026-11-01', 101000, 'condition_report', 'x', 1)`,
		`INSERT INTO odometer_readings (id, vehicle_id, reading_date, odometer_km, source, created_at, inspection_id) VALUES (5, 1, '2026-11-02', 101100, 'inspection', 'x', 1)`,
		`INSERT INTO reminders (id, vehicle_id, inspection_type_id, title, interval_months, lead_days, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (31, 1, 1, 'TÜV', 24, 30, '2026-11-02', 0, 'x', 'x', 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, bad := range []string{
		`UPDATE vehicles SET inspection_tracking = 2 WHERE id = 1`,
		`INSERT INTO condition_reports (vehicle_id, report_date, odometer_km, created_at, updated_at) VALUES (1, '2026-11-01', -1, 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, title, created_at, updated_at) VALUES (1, '2026-11-01', '` + strings.Repeat("t", 121) + `', 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, notes, created_at, updated_at) VALUES (1, '2026-11-01', '` + strings.Repeat("n", 5001) + `', 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, tread_rear_mm, created_at, updated_at) VALUES (1, '2026-11-01', 50.1, 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, pad_rear_mm, created_at, updated_at) VALUES (1, '2026-11-01', -0.1, 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, disc_rear_mm, created_at, updated_at) VALUES (1, '2026-11-01', 100.5, 'x', 'x')`,
		`INSERT INTO condition_reports (vehicle_id, report_date, created_at, updated_at) VALUES (99, '2026-11-01', 'x', 'x')`,
		`INSERT INTO condition_report_areas (report_id, area) VALUES (1, 'body_paint')`,
		`INSERT INTO condition_report_areas (report_id, area) VALUES (1, 'engine')`,
		`INSERT INTO condition_report_areas (report_id, area, rating) VALUES (1, 'interior', 'bad')`,
		`INSERT INTO condition_report_areas (report_id, area, note) VALUES (1, 'interior', '` + strings.Repeat("n", 2001) + `')`,
		`INSERT INTO condition_findings (area_id, description, sort_order, created_at, updated_at) VALUES (1, ' ', 1, 'x', 'x')`,
		`INSERT INTO condition_findings (area_id, description, sort_order, created_at, updated_at) VALUES (1, '` + strings.Repeat("d", 501) + `', 1, 'x', 'x')`,
		`INSERT INTO condition_findings (area_id, description, fixed, sort_order, created_at, updated_at) VALUES (1, 'Dent', 2, 1, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 'tÜv', 24, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 'emissions', 24, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, '', 24, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, '` + strings.Repeat("n", 61) + `', 24, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 'MOT', 0, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 'MOT', 121, 'x', 'x')`,
		`INSERT INTO inspection_types (vehicle_id, name, interval_months, lead_days, created_at, updated_at) VALUES (1, 'MOT', 12, 366, 'x', 'x')`,
		`INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, result, created_at, updated_at) VALUES (1, 1, '2026-11-02', 'ok', 'x', 'x')`,
		`INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, result, next_due_date, created_at, updated_at) VALUES (1, 1, '2026-11-02', 'passed', '2026-11-01', 'x', 'x')`,
		`INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, odometer_km, result, created_at, updated_at) VALUES (1, 1, '2026-11-02', -1, 'passed', 'x', 'x')`,
		`INSERT INTO inspections (inspection_type_id, vehicle_id, inspection_date, result, created_at, updated_at) VALUES (99, 1, '2026-11-02', 'passed', 'x', 'x')`,
		`INSERT INTO inspection_defects (inspection_id, description, sort_order) VALUES (1, '` + strings.Repeat("d", 301) + `', 1)`,
		`INSERT INTO inspection_defects (inspection_id, description, sort_order) VALUES (1, '', 1)`,
		// Exactly one owner; a phase exactly on finding photos.
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, condition_area_id, inspection_id, created_at) VALUES ('b1', 'a.jpg', 'image/jpeg', 1, 1, 1, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, condition_finding_id, created_at) VALUES ('b2', 'a.jpg', 'image/jpeg', 1, 1, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, condition_area_id, photo_phase, created_at) VALUES ('b3', 'a.jpg', 'image/jpeg', 1, 1, 'after', 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, condition_finding_id, photo_phase, created_at) VALUES ('b4', 'a.jpg', 'image/jpeg', 1, 1, 'during', 'x')`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at) VALUES (1, '2026-11-02', 1, 'condition', 'x')`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at, inspection_id) VALUES (1, '2026-11-02', 1, 'inspection', 'x', 99)`,
		`INSERT INTO reminders (vehicle_id, inspection_type_id, title, interval_months, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (1, 1, 'Again', 24, '2026-11-02', 0, 'x', 'x', 'x')`,
		`INSERT INTO reminders (vehicle_id, inspection_type_id, title, interval_months, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (1, 99, 'Gone', 24, '2026-11-02', 0, 'x', 'x', 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid change: %s", bad)
		}
	}

	count := func(q string) int {
		var n int
		if err := d.Reader.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Deleting the repair project keeps finding and defect, without the link.
	if err := exec(`DELETE FROM repair_logs WHERE id = 8`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM condition_findings WHERE id = 1 AND repair_log_id IS NULL`) +
		count(`SELECT count(*) FROM inspection_defects WHERE id = 1 AND repair_log_id IS NULL`); n != 2 {
		t.Fatalf("finding and defect after repair delete: %d", n)
	}
	// Deleting the user keeps reports and inspections.
	if err := exec(`DELETE FROM users WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM condition_reports WHERE created_by IS NULL`) + count(`SELECT count(*) FROM inspections WHERE created_by IS NULL`); n != 2 {
		t.Fatalf("records after user delete: %d", n)
	}
	// Deleting the report takes areas, findings, their photos and its reading along.
	if err := exec(`DELETE FROM condition_reports WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM condition_report_areas`) + count(`SELECT count(*) FROM condition_findings`) +
		count(`SELECT count(*) FROM attachments WHERE id IN (23, 24)`) + count(`SELECT count(*) FROM odometer_readings WHERE id = 4`); n != 0 {
		t.Fatalf("%d rows survived their report", n)
	}
	// Deleting the type takes inspections, defects, files, the reading and the reminder along.
	if err := exec(`DELETE FROM inspection_types WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM inspections`) + count(`SELECT count(*) FROM inspection_defects`) +
		count(`SELECT count(*) FROM attachments WHERE id = 25`) + count(`SELECT count(*) FROM odometer_readings WHERE id = 5`) +
		count(`SELECT count(*) FROM reminders WHERE id = 31`); n != 0 {
		t.Fatalf("%d rows survived their inspection type", n)
	}
	// Deleting the vehicle takes the remaining types along.
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM inspection_types`); n != 0 {
		t.Fatalf("%d inspection types survived their vehicle", n)
	}
}

// TestBrakePadsRotorsMigration covers migration 00052: brake pads and brake
// rotors sort where the combined category sat, which is archived; its
// reminders and plan items move to brake pads, logged items keep it.
func TestBrakePadsRotorsMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 51); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		// A reordered list: the combined category moved to the top.
		`UPDATE service_categories SET sort_order = sort_order + 1 WHERE sort_order < 10`,
		`UPDATE service_categories SET sort_order = 1 WHERE builtin_key = 'brake_pads_rotors'`,
		`INSERT INTO service_categories (id, custom_name, is_fluid, sort_order) VALUES (100, 'Wipers', 0, 50)`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (7, 1, '2026-10-01', 99000, 'x', 'x')`,
		`INSERT INTO service_log_items (id, service_log_id, category_id, cost_type, sort_order, axle) VALUES (3, 7, 10, 'parts', 0, 'front')`,
		`INSERT INTO reminders (id, vehicle_id, service_category_id, interval_km, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (4, 1, 10, 40000, '2026-01-01', 90000, 'x', 'x', 'x')`,
		`INSERT INTO service_plan_items (id, vehicle_id, service_category_id, interval_km, sort_order, created_at, updated_at) VALUES (5, 1, 10, 40000, 0, 'x', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var keys []string
	rows, err := d.Reader.QueryContext(ctx, `SELECT COALESCE(builtin_key, custom_name) FROM service_categories ORDER BY sort_order, id LIMIT 4`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(keys, ",") != "brake_pads_rotors,brake_pads,brake_rotors,engine_oil" {
		t.Fatalf("order %v", keys)
	}
	var wipers int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT sort_order FROM service_categories WHERE id = 100`).Scan(&wipers); err != nil {
		t.Fatal(err)
	}
	// Two places from 00052, one more from 00058.
	if wipers != 53 {
		t.Fatalf("custom category sort_order %d", wipers)
	}

	var legacyArchived, padsArchived, rotorsArchived sql.NullString
	var padsID, padsFluid int64
	var padsKm, padsMonths, padsType sql.NullString
	if err := d.Reader.QueryRowContext(ctx, `SELECT archived_at FROM service_categories WHERE builtin_key = 'brake_pads_rotors'`).Scan(&legacyArchived); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT id, archived_at, is_fluid, default_interval_km, default_interval_months, vehicle_type
		FROM service_categories WHERE builtin_key = 'brake_pads'`).Scan(&padsID, &padsArchived, &padsFluid, &padsKm, &padsMonths, &padsType); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT archived_at FROM service_categories WHERE builtin_key = 'brake_rotors'`).Scan(&rotorsArchived); err != nil {
		t.Fatal(err)
	}
	if !legacyArchived.Valid || padsArchived.Valid || rotorsArchived.Valid || padsFluid != 0 || padsKm.Valid || padsMonths.Valid || padsType.Valid {
		t.Fatalf("archived %v %v %v, pads %d %v %v %v", legacyArchived, padsArchived, rotorsArchived, padsFluid, padsKm, padsMonths, padsType)
	}

	var itemCat, reminderCat, planCat int64
	if err := d.Reader.QueryRowContext(ctx, `SELECT category_id FROM service_log_items WHERE id = 3`).Scan(&itemCat); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT service_category_id FROM reminders WHERE id = 4`).Scan(&reminderCat); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT service_category_id FROM service_plan_items WHERE id = 5`).Scan(&planCat); err != nil {
		t.Fatal(err)
	}
	if itemCat != 10 || reminderCat != padsID || planCat != padsID {
		t.Fatalf("item %d, reminder %d, plan item %d, brake pads %d", itemCat, reminderCat, planCat, padsID)
	}
}

// TestVBeltMigration covers migration 00058: the V-belt sorts right behind the
// timing belt, also in a reordered list, and a custom category stays as it is.
func TestVBeltMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 57); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		// A reordered list: the timing belt moved to the top.
		`UPDATE service_categories SET sort_order = sort_order + 1
			WHERE sort_order < (SELECT sort_order FROM service_categories WHERE builtin_key = 'timing_belt_chain')`,
		`UPDATE service_categories SET sort_order = 1 WHERE builtin_key = 'timing_belt_chain'`,
		`INSERT INTO service_categories (id, custom_name, is_fluid, default_interval_km, sort_order) VALUES (100, 'V-belt', 0, 50000, 50)`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO reminders (id, vehicle_id, service_category_id, interval_km, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (4, 1, 100, 50000, '2026-01-01', 90000, 'x', 'x', 'x')`,
	} {
		if _, err := d.Writer.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var keys string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(k, ',') FROM
		(SELECT COALESCE(builtin_key, custom_name) AS k FROM service_categories ORDER BY sort_order, id LIMIT 3)`).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	if keys != "timing_belt_chain,v_belt,engine_oil" {
		t.Fatalf("order %s", keys)
	}

	var fluid, km, months int64
	var vehicleType, archived sql.NullString
	if err := d.Reader.QueryRowContext(ctx, `SELECT is_fluid, default_interval_km, default_interval_months, vehicle_type, archived_at
		FROM service_categories WHERE builtin_key = 'v_belt'`).Scan(&fluid, &km, &months, &vehicleType, &archived); err != nil {
		t.Fatal(err)
	}
	if fluid != 0 || km != 90000 || months != 72 || vehicleType.Valid || archived.Valid {
		t.Fatalf("v_belt: fluid %d, %d km, %d months, type %v, archived %v", fluid, km, months, vehicleType, archived)
	}

	var name string
	var customKm, sortOrder, reminderCat int64
	var customArchived sql.NullString
	if err := d.Reader.QueryRowContext(ctx, `SELECT custom_name, default_interval_km, sort_order, archived_at FROM service_categories WHERE id = 100`).
		Scan(&name, &customKm, &sortOrder, &customArchived); err != nil {
		t.Fatal(err)
	}
	if err := d.Reader.QueryRowContext(ctx, `SELECT service_category_id FROM reminders WHERE id = 4`).Scan(&reminderCat); err != nil {
		t.Fatal(err)
	}
	if name != "V-belt" || customKm != 50000 || sortOrder != 51 || customArchived.Valid || reminderCat != 100 {
		t.Fatalf("custom category %q, %d km, sort_order %d, archived %v, reminder on %d", name, customKm, sortOrder, customArchived, reminderCat)
	}
}

// TestDamageMarksMigration covers migration 00055: attachments keeps every
// row, column and index and gains damage marks as an owner; marks keep to
// their checks, lose their finding link when the finding goes and go with
// their vehicle.
func TestDamageMarksMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 54); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (5, 'mech', 'Mech', 'member', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (8, 1, 'Clutch', 'x', 'x')`,
		`INSERT INTO repair_work_log (id, repair_log_id, logged_on, note, created_at, updated_at) VALUES (3, 8, '2026-10-01', 'Gearbox out', 'x', 'x')`,
		`INSERT INTO condition_reports (id, vehicle_id, report_date, created_at, updated_at) VALUES (1, 1, '2026-11-01', 'x', 'x')`,
		`INSERT INTO condition_report_areas (id, report_id, area) VALUES (1, 1, 'body_paint')`,
		`INSERT INTO condition_findings (id, area_id, description, sort_order, created_at, updated_at) VALUES (1, 1, 'Scratch', 1, 'x', 'x')`,
		`INSERT INTO inspection_types (id, vehicle_id, name, interval_months, created_at, updated_at) VALUES (1, 1, 'TÜV', 24, 'x', 'x')`,
		`INSERT INTO inspections (id, inspection_type_id, vehicle_id, inspection_date, result, created_at, updated_at) VALUES (1, 1, 1, '2026-11-02', 'passed', 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at)
			VALUES (20, 'k1', 'car.png', 'image/png', 9, 'avatar', 1, 'c1')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, repair_log_id, work_log_entry_id, caption, uploaded_by, created_at)
			VALUES (21, 'k2', 'clutch.jpg', 'image/jpeg', 123, 8, 3, 'Clutch', 5, 'c2')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, condition_area_id, created_at) VALUES (22, 'k3', 'a.jpg', 'image/jpeg', 1, 1, 'c3')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, condition_finding_id, photo_phase, created_at) VALUES (23, 'k4', 'b.jpg', 'image/jpeg', 1, 1, 'after', 'c4')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, inspection_id, created_at) VALUES (24, 'k5', 'r.pdf', 'application/pdf', 1, 1, 'c5')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var got string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(r, '|') FROM (SELECT
		id || ',' || storage_key || ',' || original_name || ',' || mime_type || ',' || size_bytes || ',' || purpose || ',' ||
		COALESCE(vehicle_id, '') || ',' || COALESCE(repair_log_id, '') || ',' || COALESCE(work_log_entry_id, '') || ',' ||
		caption || ',' || COALESCE(uploaded_by, '') || ',' || created_at || ',' ||
		COALESCE(condition_area_id, '') || ',' || COALESCE(condition_finding_id, '') || ',' || COALESCE(inspection_id, '') || ',' ||
		COALESCE(photo_phase, '') || ',' || COALESCE(damage_mark_id, '') AS r FROM attachments ORDER BY id)`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "20,k1,car.png,image/png,9,avatar,1,,,,,c1,,,,,|21,k2,clutch.jpg,image/jpeg,123,file,,8,3,Clutch,5,c2,,,,,|" +
		"22,k3,a.jpg,image/jpeg,1,file,,,,,,c3,1,,,,|23,k4,b.jpg,image/jpeg,1,file,,,,,,c4,,1,,after,|" +
		"24,k5,r.pdf,application/pdf,1,file,,,,,,c5,,,1,,"
	if got != want {
		t.Fatalf("attachments after rebuild:\n%s\nwant\n%s", got, want)
	}
	for table, want := range map[string]string{
		"attachments": "attachments_accessory,attachments_one_avatar,attachments_repair_log,attachments_service_log,attachments_spec_entry," +
			"attachments_tyre_set,idx_attachments_condition_area,idx_attachments_condition_finding,idx_attachments_damage_mark," +
			"idx_attachments_inspection,idx_attachments_work_log_entry",
		"damage_marks": "idx_damage_marks_finding,idx_damage_marks_vehicle",
	} {
		var indexes string
		if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
			SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND name NOT LIKE 'sqlite_%' ORDER BY name)`, table).Scan(&indexes); err != nil {
			t.Fatal(err)
		}
		if indexes != want {
			t.Errorf("%s indexes %q, want %q", table, indexes, want)
		}
	}

	for _, stmt := range []string{
		`INSERT INTO damage_marks (id, vehicle_id, view, pos_x, pos_y, kind, note, fixed, finding_id, created_by, created_at, updated_at)
			VALUES (1, 1, 'left', 0, 1, 'rust', '` + strings.Repeat("n", 2000) + `', 1, 1, 5, 'x', 'x')`,
		`INSERT INTO damage_marks (id, vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (2, 1, 'top', 0.5, 0.5, 'leak', 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, damage_mark_id, created_at) VALUES (25, 'k6', 'm.jpg', 'image/jpeg', 1, 2, 'x')`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (1, 'roof', 0.5, 0.5, 'rust', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (1, 'top', -0.1, 0.5, 'rust', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (1, 'top', 0.5, 1.1, 'rust', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (1, 'top', 0.5, 0.5, 'dent', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, note, created_at, updated_at) VALUES (1, 'top', 0.5, 0.5, 'rust', '` + strings.Repeat("n", 2001) + `', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, fixed, created_at, updated_at) VALUES (1, 'top', 0.5, 0.5, 'rust', 2, 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, created_at, updated_at) VALUES (99, 'top', 0.5, 0.5, 'rust', 'x', 'x')`,
		`INSERT INTO damage_marks (vehicle_id, view, pos_x, pos_y, kind, finding_id, created_at, updated_at) VALUES (1, 'top', 0.5, 0.5, 'rust', 99, 'x', 'x')`,
		// Exactly one owner; no phase on mark photos; marks must exist.
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, damage_mark_id, condition_area_id, created_at) VALUES ('b1', 'a.jpg', 'image/jpeg', 1, 2, 1, 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, damage_mark_id, photo_phase, created_at) VALUES ('b2', 'a.jpg', 'image/jpeg', 1, 2, 'before', 'x')`,
		`INSERT INTO attachments (storage_key, original_name, mime_type, size_bytes, damage_mark_id, created_at) VALUES ('b3', 'a.jpg', 'image/jpeg', 1, 99, 'x')`,
	} {
		if exec(bad) == nil {
			t.Errorf("accepted invalid change: %s", bad)
		}
	}

	count := func(q string) int {
		var n int
		if err := d.Reader.QueryRowContext(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Deleting the user and the report keeps the marks, without the links.
	if err := exec(`DELETE FROM users WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM condition_reports WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM damage_marks WHERE id = 1 AND finding_id IS NULL AND created_by IS NULL`); n != 1 {
		t.Fatalf("mark after finding and user delete: %d", n)
	}
	// Deleting a mark takes its photos along; deleting the vehicle its marks.
	if err := exec(`DELETE FROM damage_marks WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM attachments WHERE id = 25`); n != 0 {
		t.Fatalf("%d photos survived their mark", n)
	}
	if err := exec(`DELETE FROM vehicles WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM damage_marks`); n != 0 {
		t.Fatalf("%d marks survived their vehicle", n)
	}
}

// TestServiceItemNamesMigration covers migration 00056 (#227): items get an
// empty name, and the unique index on category and axle goes, so an entry
// can hold several items of one category.
func TestServiceItemNamesMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 55); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (1, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (1, 1, '2026-10-01', 100000, 'x', 'x')`,
		`INSERT INTO service_log_items (id, service_log_id, category_id, brand, cost_type, sort_order) VALUES (1, 1, 1, 'Castrol', 'fluids', 1)`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}

	var brand, name string
	if err := d.Reader.QueryRowContext(ctx, `SELECT brand, name FROM service_log_items WHERE id = 1`).Scan(&brand, &name); err != nil {
		t.Fatal(err)
	}
	if brand != "Castrol" || name != "" {
		t.Fatalf("existing row: %q %q", brand, name)
	}
	var indexes string
	if err := d.Reader.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM (
		SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'service_log_items' AND name NOT LIKE 'sqlite_%' ORDER BY name)`).Scan(&indexes); err != nil {
		t.Fatal(err)
	}
	if indexes != "service_log_items_category" {
		t.Fatalf("indexes %q", indexes)
	}
	if err := exec(`INSERT INTO service_log_items (service_log_id, category_id, name, cost_type, sort_order) VALUES (1, 1, 'Oil filter', 'parts', 2)`); err != nil {
		t.Fatal(err)
	}
}

// TestVansMigration covers migration 00059: vehicles is rebuilt without
// losing a row, column or child row, the type is no longer listed in a CHECK,
// and the catalog starts empty so the bundled seed is imported again.
func TestVansMigration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, d.Writer, sub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 58); err != nil {
		t.Fatal(err)
	}
	exec := func(q string) error {
		_, err := d.Writer.ExecContext(ctx, q)
		return err
	}
	for _, stmt := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (1, 'max', 'Max', 'admin', 'x', 'x')`,
		`INSERT INTO vehicles (id, make, model, chassis_code, model_year, engine_code, vin, license_plate, current_odometer_km, archived_at, created_by,
			created_at, updated_at, hsn, tsn, displacement_cc, power_kw, fuel_type, odometer_unit, power_w, displacement_unit, power_unit, has_odometer,
			vehicle_type, fuel_logging, inspection_tracking, sold_on, sold_odometer_km, sale_price_cents)
			VALUES (7, 'Yamaha', 'MT-07', 'RM04', 2017, 'M402E', 'JYARM041000000001', 'MZ-12', 12000, 'a', 1, 'c', 'u', '7102', 'ABC', 689, 55, 'petrol',
			'mi', 55200, 'cc', 'ps', 0, 'motorcycle', 1, 1, '2026-05-01', 11900, 450000)`,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (9, 'VW', 'Golf', 100000, 'x', 'x')`,
		`INSERT INTO vehicle_specs (vehicle_id, engine_oil_spec, updated_at) VALUES (7, '10W-40', 'x')`,
		`INSERT INTO vehicle_access (user_id, vehicle_id, level, created_at) VALUES (1, 7, 'edit', 'x')`,
		`INSERT INTO vehicle_shares (vehicle_id, token, token_sha256, created_at) VALUES (9, 't', x'01', 'x')`,
		`INSERT INTO hour_meters (id, vehicle_id, name, current_hours_tenths, created_at, updated_at) VALUES (1, 7, 'Engine', 100, 'x', 'x')`,
		`INSERT INTO service_logs (id, vehicle_id, service_date, odometer_km, created_at, updated_at) VALUES (1, 9, '2026-10-01', 100000, 'x', 'x')`,
		`INSERT INTO service_log_items (id, service_log_id, category_id, cost_type, sort_order) VALUES (1, 1, 1, 'fluids', 1)`,
		`INSERT INTO service_plan_items (vehicle_id, service_category_id, interval_km, sort_order, created_at, updated_at) VALUES (9, 1, 15000, 1, 'x', 'x')`,
		`INSERT INTO reminders (id, vehicle_id, service_category_id, interval_km, start_date, start_odometer_km, state_changed_at, created_at, updated_at)
			VALUES (4, 9, 1, 15000, '2026-01-01', 90000, 'x', 'x', 'x')`,
		`INSERT INTO odometer_readings (vehicle_id, reading_date, odometer_km, source, created_at, service_log_id) VALUES (9, '2026-10-01', 100000, 'service_log', 'x', 1)`,
		`INSERT INTO repair_logs (id, vehicle_id, title, created_at, updated_at) VALUES (1, 7, 'Clutch', 'x', 'x')`,
		`INSERT INTO tyre_sets (id, vehicle_id, name, season, created_at, updated_at) VALUES (1, 9, 'Winter', 'winter', 'x', 'x')`,
		`INSERT INTO fuel_fill_ups (vehicle_id, fill_date, volume_ml, created_at, updated_at) VALUES (9, '2026-10-01', 40000, 'x', 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, purpose, vehicle_id, created_at) VALUES (1, 'k1', 'a.png', 'image/png', 1, 'avatar', 7, 'x')`,
		`INSERT INTO attachments (id, storage_key, original_name, mime_type, size_bytes, service_log_id, created_at) VALUES (2, 'k2', 'b.pdf', 'application/pdf', 1, 1, 'x')`,
		`INSERT INTO catalog_vehicles (make, make_key, model, model_key, generation, generation_key, engine, engine_key) VALUES ('a', 'a', 'b', 'b', '', '', 'c', 'c')`,
		`UPDATE catalog_meta SET seed_sha256 = 's', bundled_sha256 = 'b' WHERE id = 1`,
	} {
		if err := exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	// dump returns every row of a query as text.
	dump := func(query string) string {
		t.Helper()
		rows, err := d.Reader.QueryContext(ctx, query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		defer func() { _ = rows.Close() }()
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		out := strings.Join(cols, ",")
		for rows.Next() {
			vals := make([]any, len(cols))
			for i := range vals {
				vals[i] = new(any)
			}
			if err := rows.Scan(vals...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				out += fmt.Sprintf("|%v", *v.(*any))
			}
			out += "\n"
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	tables := strings.Split(dump(`SELECT group_concat(name, '|') AS names FROM sqlite_master WHERE type = 'table'
		AND name NOT LIKE 'catalog%' AND name NOT LIKE 'goose%' AND name NOT LIKE 'sqlite%' AND sql NOT LIKE '%VIRTUAL%'`), "|")[1:]
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, name := range tables {
			name = strings.TrimSpace(name)
			out[name] = dump(`SELECT * FROM "` + name + `" ORDER BY 1, 2`)
		}
		for _, name := range []string{"vehicles", "catalog_vehicles"} {
			out["columns of "+name] = dump(`SELECT cid, name, type, "notnull", dflt_value, pk FROM pragma_table_info('` + name + `')`)
			out["indexes of "+name] = dump(`SELECT name, sql FROM sqlite_master WHERE type = 'index' AND tbl_name = '` + name + `' ORDER BY name`)
			out["foreign keys of "+name] = dump(`SELECT * FROM pragma_foreign_key_list('` + name + `')`)
		}
		return out
	}
	before := snapshot()
	if !strings.Contains(before["vehicles"], "MT-07") || !strings.Contains(before["indexes of catalog_vehicles"], "catalog_vehicles_type") {
		t.Fatalf("snapshot misses rows: %v", before)
	}

	if err := Migrate(ctx, d, dir); err != nil {
		t.Fatal(err)
	}
	after := snapshot()
	for name, want := range before {
		if after[name] != want {
			t.Errorf("%s changed:\n%s\nwas\n%s", name, after[name], want)
		}
	}
	if got := dump("SELECT * FROM pragma_foreign_key_check"); strings.Contains(got, "|") {
		t.Errorf("foreign key violations: %s", got)
	}
	if got := dump("SELECT count(*) FROM catalog_vehicles"); got != "count(*)|0\n" {
		t.Errorf("catalog rows %q", got)
	}
	if got := dump("SELECT seed_sha256, bundled_sha256 FROM catalog_meta"); got != "seed_sha256,bundled_sha256||\n" {
		t.Errorf("catalog meta %q", got)
	}

	// The application validates the type; the other CHECKs still apply.
	for _, stmt := range []string{
		"UPDATE vehicles SET vehicle_type = 'van' WHERE id = 9",
		"INSERT INTO catalog_vehicles (make, make_key, model, model_key, generation, generation_key, engine, engine_key, vehicle_type) VALUES ('a', 'a', 'b', 'b', '', '', 'c', 'c', 'van')",
	} {
		if err := exec(stmt); err != nil {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	for _, stmt := range []string{
		"UPDATE vehicles SET vehicle_type = ''",
		"UPDATE vehicles SET make = ''",
		"UPDATE vehicles SET vin = ''",
		"UPDATE vehicles SET license_plate = '12345678901234567'",
		"UPDATE vehicles SET current_odometer_km = -1",
		"UPDATE vehicles SET hsn = '12a4'",
		"UPDATE vehicles SET tsn = 'ab'",
		"UPDATE vehicles SET displacement_cc = 0",
		"UPDATE vehicles SET power_kw = 0",
		"UPDATE vehicles SET fuel_type = 'coal'",
		"UPDATE vehicles SET odometer_unit = 'm'",
		"UPDATE vehicles SET power_w = 0",
		"UPDATE vehicles SET displacement_unit = 'x'",
		"UPDATE vehicles SET power_unit = 'x'",
		"UPDATE vehicles SET has_odometer = 2",
		"UPDATE vehicles SET fuel_logging = 2",
		"UPDATE vehicles SET inspection_tracking = 2",
		"UPDATE vehicles SET sold_odometer_km = -1",
		"UPDATE vehicles SET sale_price_cents = -1",
		"UPDATE catalog_vehicles SET vehicle_type = ''",
		"UPDATE catalog_vehicles SET fuel_type = 'coal'",
	} {
		if err := exec(stmt); err == nil {
			t.Errorf("CHECK accepted %s", stmt)
		}
	}

	// Children still follow the rebuilt table.
	if err := exec("DELETE FROM vehicles WHERE id = 9"); err != nil {
		t.Fatal(err)
	}
	if got := dump("SELECT (SELECT count(*) FROM service_logs) + (SELECT count(*) FROM reminders) + (SELECT count(*) FROM vehicle_shares) AS n"); got != "n|0\n" {
		t.Errorf("children of a deleted vehicle: %q", got)
	}
	if err := exec("DELETE FROM users WHERE id = 1"); err != nil {
		t.Fatal(err)
	}
	if got := dump("SELECT created_by FROM vehicles WHERE id = 7"); got != "created_by|<nil>\n" {
		t.Errorf("created_by after deleting the user: %q", got)
	}
}
