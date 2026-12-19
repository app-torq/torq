package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/notify"
	"github.com/app-torq/torq/internal/notify/presets"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// featureDeps are the services seedFeatures writes through.
type featureDeps struct {
	db    *db.DB
	clk   *clock.Fixed
	veh   *vehicles.Service
	svc   *servicelog.Service
	rep   *repairs.Service
	rem   *reminders.Service
	acc   *accessories.Service
	files *attachments.Store
	users *auth.Users
	roles *auth.Roles
	hooks *notify.Service
}

// seedFeatures adds what the public demo can't create because it is locked
// there (uploads, accounts, share links, webhooks) and what the showcase
// doesn't show yet: accessories, custom spec entries, a vehicle with both an
// odometer and an hour meter, an archived vehicle and a corrected reading.
// Costs are dated 2025 or earlier, so the V7 totals for 2026 stay as
// documented.
func seedFeatures(ctx context.Context, d featureDeps, sc showcase) error {
	admin, err := demoAdmin(ctx, d.users)
	if err != nil {
		return err
	}
	unimog, err := seedUnimog(ctx, d)
	if err != nil {
		return err
	}
	golf, err := seedArchived(ctx, d)
	if err != nil {
		return err
	}
	if err := seedAccessories(ctx, d, sc); err != nil {
		return err
	}
	if err := seedSpecEntries(ctx, d, sc); err != nil {
		return err
	}
	if err := seedFiles(ctx, d, sc, admin); err != nil {
		return err
	}
	if err := seedPhotos(ctx, d, sc, unimog, golf, admin); err != nil {
		return err
	}
	if err := seedCorrection(ctx, d, sc); err != nil {
		return err
	}
	if err := seedAccounts(ctx, d, sc, unimog, admin); err != nil {
		return err
	}
	if _, _, err := d.veh.EnableShare(ctx, sc.supra, vehicles.ShareOptions{IncludeAccessories: true}, admin); err != nil {
		return err
	}
	// Off, so the demo never sends anything; it shows the form and the presets.
	if _, err := d.hooks.Create(ctx, notify.WebhookInput{
		Name: "Phone (ntfy)", URL: "https://ntfy.example.com/garage", Preset: presets.Ntfy,
		DueSoon: true, Overdue: true, WeeklyDigest: true,
	}, admin); err != nil {
		return err
	}
	fmt.Println("seeded features: accessories, attachments, spec entries, a share link, a webhook, an archived vehicle")
	fmt.Printf("seeded users jonas (Mechanic), lena (Family) and sam (Viewer) with password %q\n", demoPassword)
	return nil
}

// demoAdmin returns the id of the first administrator.
func demoAdmin(ctx context.Context, users *auth.Users) (int64, error) {
	all, err := users.List(ctx)
	if err != nil {
		return 0, err
	}
	for _, u := range all {
		if u.Role == auth.RoleAdmin {
			return u.ID, nil
		}
	}
	return 0, errors.New("no administrator to own the demo data")
}

// at runs fn with the seed clock set to the given date, for records whose
// creation date shows (a vehicle's first reading).
func at(clk *clock.Fixed, date string, fn func() error) error {
	end := clk.At
	t, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return err
	}
	clk.At = t.Add(12 * time.Hour)
	defer func() { clk.At = end }()
	return fn()
}

// seedUnimog adds a vehicle tracked by both odometer and engine hours (#41)
// and returns its id.
func seedUnimog(ctx context.Context, d featureDeps) (int64, error) {
	v := vehicles.Profile{
		Make: "Mercedes-Benz", Model: "Unimog U 1300 L", ChassisCode: "435", ModelYear: i64(1985), EngineCode: "OM 352 A",
		LicensePlate: "M-UG 435", DisplacementCC: i64(5675), PowerW: i64(96000), FuelType: str("diesel"),
		InitialMeter: &vehicles.MeterInput{Name: "Engine hours", HoursTenths: 31205, ReadingDate: "2025-03-01"},
	}
	var id int64
	err := at(d.clk, "2025-03-01", func() error {
		created, err := d.veh.Create(ctx, v, 48700, 0)
		id = created.ID
		return err
	})
	if err != nil {
		return 0, err
	}
	meters, err := d.veh.Meters(ctx, []int64{id})
	if err != nil {
		return 0, err
	}
	meter := meters[id][0].ID
	hours := func(tenths int64) []vehicles.HoursReading {
		return []vehicles.HoursReading{{MeterID: meter, HoursTenths: tenths}}
	}
	for _, in := range []servicelog.Input{
		{VehicleID: id, ServiceDate: "2025-05-24", OdometerKm: 49100, MeterReadings: hours(31340), Notes: "Oil and fuel filters after the winter service runs.",
			Items: []servicelog.ItemInput{
				{CategoryID: 1, Brand: "Liqui Moly", Specification: "15W-40", QuantityMl: i64(13000), QuantityUnit: "L", CostCents: i64(8900)},
				{CategoryID: 8, OEMPartNumber: "A0000901551", CostCents: i64(3200)},
			}},
		{VehicleID: id, ServiceDate: "2025-10-18", OdometerKm: 50300, MeterReadings: hours(32010),
			Items: []servicelog.ItemInput{
				{CategoryID: 4, Brand: "Mercedes-Benz", Specification: "MB 325.0", QuantityMl: i64(18000), QuantityUnit: "L", CostCents: i64(6400)},
				{CategoryID: 5, Specification: "SAE 90 GL-5, portal axles", QuantityMl: i64(4800), QuantityUnit: "L", CostCents: i64(5800)},
			}},
	} {
		if _, _, err := d.svc.Create(ctx, in, 0); err != nil {
			return 0, err
		}
	}
	oil := int64(1)
	// Whichever comes first: 10,000 km, 250 h or 12 months.
	if _, err := d.rem.Create(ctx, reminders.Input{VehicleID: id, ServiceCategoryID: &oil, IntervalKm: i64(10000), HourMeterID: &meter, IntervalHours: i64(250), IntervalMonths: i64(12)}, 0); err != nil {
		return 0, err
	}
	if _, err := d.veh.QuickUpdateHours(ctx, meter, vehicles.HoursUpdate{HoursTenths: 33480, ReadingDate: "2026-11-14"}); err != nil {
		return 0, err
	}
	if _, err := d.veh.QuickUpdate(ctx, id, vehicles.QuickUpdateInput{OdometerKm: 51200, ReadingDate: "2026-11-14"}); err != nil {
		return 0, err
	}
	_, err = d.acc.Create(ctx, id, accessories.Input{
		Name: "Front winch", Manufacturer: "Werner", Model: "H 40", Supplier: "Unimog Club Gaggenau", InstalledOn: "2025-06-21",
		InstalledOdometerKm: i64(49300), InstalledHours: &vehicles.HoursReading{MeterID: meter, HoursTenths: 31415},
		PartCostCents: i64(285000), InstallationCostCents: i64(45000), Notes: "Driven by the front PTO. 40 m of 16 mm rope.",
	}, 0)
	return id, err
}

// seedArchived adds a sold car with older history, archives it and returns
// its id.
func seedArchived(ctx context.Context, d featureDeps) (int64, error) {
	var id int64
	err := at(d.clk, "2019-05-01", func() error {
		v, err := d.veh.Create(ctx, vehicles.Profile{
			Make: "Volkswagen", Model: "Golf 1.9 TDI", ChassisCode: "1J", ModelYear: i64(2001), EngineCode: "ALH",
			LicensePlate: "B-GL 1901", DisplacementCC: i64(1896), PowerW: i64(66000), FuelType: str("diesel"),
		}, 182000, 0)
		id = v.ID
		return err
	})
	if err != nil {
		return 0, err
	}
	pads, err := store.New(d.db.Reader).GetCategoryByBuiltinKey(ctx, sql.NullString{String: "brake_pads", Valid: true})
	if err != nil {
		return 0, err
	}
	for _, in := range []servicelog.Input{
		{VehicleID: id, ServiceDate: "2020-04-18", OdometerKm: 196500,
			Items: []servicelog.ItemInput{{CategoryID: 1, Brand: "Castrol", Specification: "VW 505.01", QuantityMl: i64(4300), QuantityUnit: "L", CostCents: i64(5200)}}},
		{VehicleID: id, ServiceDate: "2021-07-14", OdometerKm: 214200, Notes: "Front brake pads replaced.",
			Items: []servicelog.ItemInput{{CategoryID: pads.ID, Axle: servicelog.AxleFront, Brand: "ATE", OEMPartNumber: "1K0-698-151", AftermarketPartNumber: "13.0460-7117.2", CostCents: i64(6800)}}},
		{VehicleID: id, ServiceDate: "2022-09-10", OdometerKm: 231800, Notes: "Timing belt with water pump.",
			Items: []servicelog.ItemInput{{CategoryID: 11, Brand: "Contitech", AftermarketPartNumber: "CT1028WP2", CostCents: i64(18900)}}},
	} {
		if _, _, err := d.svc.Create(ctx, in, 0); err != nil {
			return 0, err
		}
	}
	_, err = d.veh.SetArchived(ctx, id, true)
	return id, err
}

func seedAccessories(ctx context.Context, d featureDeps, sc showcase) error {
	items := []struct {
		vehicle int64
		in      accessories.Input
	}{
		{sc.supra, accessories.Input{Name: "Bucket seat, driver side", Manufacturer: "Bride", Model: "Zeta III", Supplier: "JDM Parts Hamburg",
			PurchasedOn: str("2025-04-20"), InstalledOn: "2025-04-26", InstalledOdometerKm: i64(143500), PartCostCents: i64(89000), InstallationCostCents: i64(12000),
			RemovedOn: str("2025-10-04"), RemovedOdometerKm: i64(149000), RefundCents: i64(52000), Notes: "Too stiff for daily driving; sold on and the stock seat refitted."}},
		{sc.mustang, accessories.Input{Name: "Cold air intake", Manufacturer: "Roush", PartNumber: "421234", Supplier: "AmeriParts",
			InstalledOn: "2025-07-12", InstalledOdometerKm: i64(100600), PartCostCents: i64(38900), WarrantyUntil: str("2027-07-12")}},
		{sc.c220, accessories.Input{Name: "Tow bar, detachable", Manufacturer: "Westfalia", PartNumber: "313 352 600 001", Supplier: "Autoteile Berlin",
			PurchasedOn: str("2025-11-15"), InstalledOn: "2025-11-22", InstalledOdometerKm: i64(204400), PartCostCents: i64(54900), InstallationCostCents: i64(38000),
			WarrantyUntil: str("2027-11-22"), Notes: "Coding for the trailer module done by the workshop."}},
		{sc.tractor, accessories.Input{Name: "Front loader", Manufacturer: "Stoll", Model: "Robust F 10", Supplier: "Landtechnik Meyer",
			InstalledOn: "2025-05-10", InstalledHours: &vehicles.HoursReading{MeterID: sc.tractorMeter, HoursTenths: 12750},
			PartCostCents: i64(420000), InstallationCostCents: i64(60000), Notes: "Used, with the 1.6 m bucket and a pallet fork."}},
		{sc.bike, accessories.Input{Name: "Top case", Manufacturer: "Givi", Model: "V47NN Monokey", InstalledOn: "2025-04-12", InstalledOdometerKm: i64(22100),
			PartCostCents: i64(21900), WarrantyUntil: str("2027-04-12")}},
		{sc.bike, accessories.Input{Name: "Heated grips", Manufacturer: "Oxford", Model: "HotGrips Premium Touring", InstalledOn: "2023-10-28", InstalledOdometerKm: i64(15200),
			PartCostCents: i64(8900), WarrantyUntil: str("2025-10-28")}},
	}
	for _, it := range items {
		if _, err := d.acc.Create(ctx, it.vehicle, it.in, 0); err != nil {
			return fmt.Errorf("%s: %w", it.in.Name, err)
		}
	}
	return nil
}

func seedSpecEntries(ctx context.Context, d featureDeps, sc showcase) error {
	torque, front, rear := 110.0, 2.2, 2.4
	if _, err := d.veh.PutSpecs(ctx, sc.c220, vehicles.Specs{
		EngineOilViscosity: "5W-30", EngineOilSpec: "MB 229.51", EngineOilCapacityMl: i64(6500),
		TransmissionFluidSpec: "MB 236.14", BrakeFluidSpec: "DOT 4 Plus", CoolantSpec: "MB 325.0", CoolantCapacityMl: i64(8500),
		WheelLugTorqueNm: &torque, TirePressureFrontBar: &front, TirePressureRearBar: &rear,
	}); err != nil {
		return err
	}
	for _, e := range []struct {
		vehicle      int64
		label, value string
	}{
		{sc.c220, "Paint code", "197 Obsidian Black"},
		{sc.c220, "Key battery", "CR 2025"},
		{sc.c220, "Fuse box, engine bay", "Layout in the attached PDF"},
		{sc.supra, "Paint code", "202 Black"},
		{sc.supra, "Boost, stock", "0.8 bar"},
	} {
		if _, err := d.veh.CreateSpecEntry(ctx, e.vehicle, e.label, e.value); err != nil {
			return err
		}
	}
	return nil
}

// seedFiles attaches generated receipts and documents.
func seedFiles(ctx context.Context, d featureDeps, sc showcase, admin int64) error {
	type file struct {
		owner   attachments.Owner
		name    string
		caption string
		data    []byte
	}
	var fuseEntry int64
	_, entries, err := d.veh.GetSpecs(ctx, sc.c220)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Label == "Fuse box, engine bay" {
			fuseEntry = e.ID
		}
	}
	a, err := d.acc.Create(ctx, sc.supra, accessories.Input{Name: "Exhaust, cat-back", Manufacturer: "HKS", Model: "Hi-Power Silencer", PartNumber: "31006-AT005",
		Supplier: "JDM Parts Hamburg", PurchasedOn: str("2025-05-02"), InstalledOn: "2025-05-17", InstalledOdometerKm: i64(144100),
		PartCostCents: i64(129000), WarrantyUntil: str("2027-05-17"), Notes: "TÜV certificate is in the glovebox."}, 0)
	if err != nil {
		return err
	}
	exhaust := a.ID

	docs := []struct {
		owner   attachments.Owner
		name    string
		caption string
		doc     document
	}{
		{attachments.Owner{ServiceLogID: sc.logs[fmt.Sprintf("%d 2025-09-20", sc.supra)]}, "receipt-2025-09-20.pdf", "Receipt", document{
			title: "Receipt", shop: "Autoteile Nord, Hamburg", date: "2025-09-20",
			lines: [][2]string{{"Castrol Edge 5W-40, 5.5 L", "€89.00"}, {"NGK BKR7EIX spark plug × 6", "€78.00"}}, total: "€167.00"}},
		{attachments.Owner{ServiceLogID: sc.logs[fmt.Sprintf("%d 2025-12-06", sc.mustang)]}, "invoice-motorcraft.pdf", "", document{
			title: "Invoice", shop: "AmeriParts, Munich", date: "2025-12-06",
			lines: [][2]string{{"Motorcraft 5W-20, 6 qt", "€74.00"}, {"Motorcraft air filter FA-1883", "€29.00"}}, total: "€103.00"}},
		{attachments.Owner{RepairLogID: sc.projects["Clutch replacement"]}, "exedy-invoice.pdf", "Clutch kit invoice", document{
			title: "Invoice", shop: "JDM Parts Hamburg", date: "2025-06-07",
			lines: [][2]string{{"Exedy clutch kit TYK1501", "€549.00"}}, total: "€549.00"}},
		{attachments.Owner{RepairLogID: sc.projects["Brake refresh before track day"]}, "order-confirmation.pdf", "Pad order, delivery expected next week", document{
			title: "Order confirmation", shop: "Brembo parts dealer", date: "2026-11-02",
			lines: [][2]string{{"Brembo P 83 027 front pads", "€89.00"}, {"Brembo 09.5802.21 front disc × 2", "€149.00"}}, total: "€238.00"}},
		{attachments.Owner{AccessoryID: exhaust}, "hks-invoice.pdf", "Invoice and warranty", document{
			title: "Invoice", shop: "JDM Parts Hamburg", date: "2025-05-02",
			lines: [][2]string{{"HKS Hi-Power Silencer 31006-AT005", "€1,290.00"}}, total: "€1,290.00",
			note: "Two-year warranty from the installation date."}},
		{attachments.Owner{SpecEntryID: fuseEntry}, "fuse-box-engine-bay.pdf", "", document{
			title: "Fuse box, engine bay", shop: "W203 / S203",
			lines: [][2]string{{"F1  Engine control unit", "15 A"}, {"F2  Glow plug relay", "40 A"}, {"F3  Fuel pump", "20 A"},
				{"F4  Horn", "15 A"}, {"F5  Wipers", "30 A"}, {"F6  Auxiliary fan", "60 A"}}}},
	}
	var files []file
	for _, doc := range docs {
		b, err := doc.doc.pdf()
		if err != nil {
			return err
		}
		files = append(files, file{doc.owner, doc.name, doc.caption, b})
	}
	for _, f := range files {
		if _, err := d.files.Save(ctx, bytes.NewReader(f.data), f.name, f.owner, attachments.PurposeFile, f.caption, admin); err != nil {
			return fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return nil
}

// seedPhotos gives every vehicle its picture from demo/ and credits the
// photo on the vehicle's spec sheet (see demo/NOTICE.md).
func seedPhotos(ctx context.Context, d featureDeps, sc showcase, unimog, golf, admin int64) error {
	const (
		commons = "https://commons.wikimedia.org/wiki/File:"
		cc0     = "https://creativecommons.org/publicdomain/zero/1.0/"
	)
	for _, p := range []struct {
		vehicle int64
		credit  photoCredit
	}{
		{sc.supra, photoCredit{"supra.jpg", "Tokumeigakarinoaoshima", "CC0 1.0", cc0, commons + "Toyota_Supra_(A80)_front.JPG"}},
		{sc.c220, photoCredit{"c220.jpg", "M 93", "CC BY-SA 3.0", "https://creativecommons.org/licenses/by-sa/3.0/", commons + "Mercedes_C-Klasse_T-Modell_(S203)_Classic_220CDI.jpg"}},
		{sc.mustang, photoCredit{"mustang.jpg", "GPS 56 from New Zealand", "CC BY 2.0", "https://creativecommons.org/licenses/by/2.0/", commons + "2007_Ford_Mustang_GT_(27660474875).jpg"}},
		{sc.tractor, photoCredit{"deutz.jpg", "Späth Chr. (ChiemseeMan)", "public domain", "", commons + "Deutz_D_6206_seitlich.jpg"}},
		{sc.bike, photoCredit{"mt07.jpg", "Trougnouf", "CC BY 4.0", "https://creativecommons.org/licenses/by/4.0/", commons + "Yellow_Yamaha_MT-07_(side-view).jpg"}},
		{unimog, photoCredit{"unimog.jpg", "Joost J. Bakker from IJmuiden", "CC BY 2.0", "https://creativecommons.org/licenses/by/2.0/", commons + "Unimog_U_1300_L.jpg"}},
		{golf, photoCredit{"golf.jpg", "Charles from Port Chester, New York", "CC0 1.0", cc0, commons + "Volkswagen_Golf_IV_1.9_TDI_(2003)_(54720523187).jpg"}},
	} {
		f, err := demoPhotos.Open("demo/" + p.credit.file)
		if err != nil {
			return err
		}
		_, err = d.files.Save(ctx, f, p.credit.file, attachments.Owner{VehicleID: p.vehicle}, attachments.PurposeAvatar, "", admin)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", p.credit.file, err)
		}
		if _, err := d.veh.CreateSpecEntry(ctx, p.vehicle, "Photo credit", p.credit.String()); err != nil {
			return err
		}
	}
	return nil
}

// seedCorrection enters a typo on the Supra's odometer and corrects it, so
// the readings list shows the original value and a note (#80).
func seedCorrection(ctx context.Context, d featureDeps, sc showcase) error {
	if _, err := d.veh.QuickUpdate(ctx, sc.supra, vehicles.QuickUpdateInput{OdometerKm: 194800, ReadingDate: "2026-10-20"}); err != nil {
		return err
	}
	readings, err := d.veh.Readings(ctx, sc.supra, "", "", false)
	if err != nil {
		return err
	}
	value, note := int64(149800), "Typo: 194,800 entered instead of 149,800."
	if err := at(d.clk, "2026-10-21", func() error {
		_, err := d.veh.CorrectReading(ctx, sc.supra, readings[0].ID, vehicles.ReadingCorrection{Value: &value, Note: &note, ConfirmDecrease: true})
		return err
	}); err != nil {
		return err
	}
	// Mark corrections in the history, so the demo shows the trail.
	return d.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := store.New(tx).SetMarkReadingCorrections(ctx, 1)
		return err
	})
}

// seedAccounts adds users with a custom role, vehicle access and a share
// (#47, #50). They sign in with the demo password.
func seedAccounts(ctx context.Context, d featureDeps, sc showcase, unimog, admin int64) error {
	mechanic, err := d.roles.Create(ctx, auth.RoleInput{
		Name: str("Mechanic"), Description: str("Works on assigned vehicles; doesn't see costs or VINs."), AllVehicles: new(false),
		Permissions: &[]string{"vehicles.edit", "specs.edit", "service_logs.write", "repairs.write", "reminders.write", "accessories.write",
			"service_logs.view", "repairs.view", "accessories.view", "reminders.view", "attachments.view", "notes.view"},
	})
	if err != nil {
		return err
	}
	family, err := d.roles.Create(ctx, auth.RoleInput{
		Name: str("Family"), Description: str("Sees the vehicles shared with them, read only."), AllVehicles: new(false),
		Permissions: &[]string{"costs.view", "vehicle_ids.view", "service_logs.view", "repairs.view", "accessories.view", "reminders.view",
			"reports.view", "attachments.view", "notes.view"},
	})
	if err != nil {
		return err
	}
	roles, err := d.roles.List(ctx)
	if err != nil {
		return err
	}
	var viewer int64
	for _, r := range roles {
		if r.BuiltinKey.String == "viewer" {
			viewer = r.ID
		}
	}
	created := map[string]int64{}
	for _, u := range []auth.NewUser{
		{Username: "jonas", DisplayName: "Jonas Weber", RoleID: mechanic.ID, Locale: "de"},
		{Username: "lena", DisplayName: "Lena Fischer", RoleID: family.ID, Locale: "en"},
		{Username: "sam", DisplayName: "Sam Becker", RoleID: viewer, Locale: "en"},
	} {
		u.Password = demoPassword
		nu, err := d.users.Create(ctx, u)
		if err != nil {
			return fmt.Errorf("%s: %w", u.Username, err)
		}
		created[u.Username] = nu.ID
	}
	if _, err := d.roles.SetVehicleAccess(ctx, created["jonas"], []auth.Assignment{
		{VehicleID: sc.supra, Level: auth.LevelEdit}, {VehicleID: unimog, Level: auth.LevelEdit}, {VehicleID: sc.tractor, Level: auth.LevelView},
	}); err != nil {
		return err
	}
	if _, err := d.roles.SetVehicleAccess(ctx, created["lena"], []auth.Assignment{{VehicleID: sc.c220, Level: auth.LevelView}}); err != nil {
		return err
	}
	_, err = d.roles.Share(ctx, admin, sc.mustang, "lena", auth.LevelView)
	return err
}
