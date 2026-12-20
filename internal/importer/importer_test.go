package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

type testFX struct {
	ctx context.Context
	imp *Service
	rep *reports.Service
	veh *vehicles.Service
	svc *servicelog.Service
	rpr *repairs.Service
	acc *accessories.Service
	rem *reminders.Service
}

func newTestFX(t *testing.T) *testFX {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-12-06")
	veh := &vehicles.Service{DB: d, Clock: clk}
	svc := &servicelog.Service{DB: d, Clock: clk, Vehicles: veh}
	rpr := &repairs.Service{DB: d, Clock: clk, Vehicles: veh}
	acc := &accessories.Service{DB: d, Clock: clk, Vehicles: veh}
	rem := &reminders.Service{DB: d, Clock: clk, Vehicles: veh}
	rep := &reports.Service{DB: d, Vehicles: veh, ServiceLog: svc, Repairs: rpr, Accessories: acc}
	imp := &Service{DB: d, Clock: clk}
	return &testFX{
		ctx: context.Background(),
		imp: imp,
		rep: rep,
		veh: veh,
		svc: svc,
		rpr: rpr,
		acc: acc,
		rem: rem,
	}
}

func ptr[T any](v T) *T { return &v }

func categoryMap(t *testing.T, svc *servicelog.Service) map[string]int64 {
	t.Helper()
	cats, err := svc.ListCategories(context.Background(), true, "")
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]int64, len(cats))
	for _, c := range cats {
		if c.BuiltinKey.Valid {
			out[c.BuiltinKey.String] = c.ID
		} else if c.CustomName.Valid {
			out[c.CustomName.String] = c.ID
		}
	}
	return out
}

func seedFullVehicle(t *testing.T, f *testFX) int64 {
	t.Helper()
	v, err := f.veh.Create(f.ctx, vehicles.Profile{
		VehicleType:      vehicles.TypeMotorcycle,
		Make:             "BMW",
		Model:            "R 1250 GS",
		ChassisCode:      "K50",
		ModelYear:        ptr[int64](2021),
		EngineCode:       "A74B12M",
		VIN:              "WB10J9100M6Z12345",
		LicensePlate:     "M AB 1250",
		HSN:              ptr("0005"),
		TSN:              ptr("AAA"),
		DisplacementCC:   ptr[int64](1254),
		PowerW:           ptr[int64](100000),
		FuelType:         ptr("petrol"),
		OdometerUnit:     "km",
		DisplacementUnit: ptr("cc"),
		PowerUnit:        ptr("kw"),
		InitialMeter: &vehicles.MeterInput{
			Name:        "Engine hours",
			HoursTenths: 1000,
			ReadingDate: "2025-01-01",
		},
	}, 10000, 0)
	if err != nil {
		t.Fatal(err)
	}
	meters, err := f.veh.Meters(f.ctx, []int64{v.ID})
	if err != nil {
		t.Fatal(err)
	}
	meterID := meters[v.ID][0].ID

	if _, err := f.veh.PutSpecs(f.ctx, v.ID, vehicles.Specs{
		EngineOilViscosity:   "5W-40",
		EngineOilSpec:        "BMW Advantec Ultimate",
		EngineOilCapacityMl:  ptr[int64](4000),
		WheelLugTorqueNm:     ptr(60.0),
		TirePressureFrontBar: ptr(2.5),
		TirePressureRearBar:  ptr(2.9),
		Motorcycle: &vehicles.MotorcycleSpecs{
			FinalDrive:         ptr("shaft"),
			ForkOilSpec:        "SAE 7.5W",
			ForkOilCapacityMl:  ptr[int64](550),
			SprocketFrontTeeth: ptr[int64](15),
		},
		Parts: &vehicles.PartsSpecs{
			TireSizeFront:       "120/70 R19",
			TireSizeRear:        "170/60 R17",
			SparkPlugType:       "NGK LMAR8AI-8",
			SparkPlugGapMinMm:   ptr(0.8),
			SparkPlugGapMaxMm:   ptr(0.9),
			SparkPlugCount:      ptr[int64](2),
			OilFilterPartNumber: "11 42 7 721 779",
		},
		Suspension: &vehicles.SuspensionSpecs{
			PreloadFront:           "ESA Auto",
			CompressionFrontClicks: ptr[int64](12),
			SagRearMm:              ptr(40.0),
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.veh.CreateSpecEntry(f.ctx, v.ID, "Battery", "Yuasa YTX14-BS"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.veh.CreateSpecEntry(f.ctx, v.ID, "Headlight", "LED"); err != nil {
		t.Fatal(err)
	}

	customCat, err := f.svc.CreateCategory(f.ctx, servicelog.CategoryInput{
		CustomName: ptr("Shaft Spline Lube"),
		IsFluid:    ptr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	cats := categoryMap(t, f.svc)

	if _, err := f.rem.PutPlan(f.ctx, v.ID, []reminders.PlanItemInput{
		{ServiceCategoryID: cats["engine_oil"], IntervalKm: ptr[int64](10000), IntervalMonths: ptr[int64](12), Note: "Annual"},
		{ServiceCategoryID: customCat.ID, IntervalKm: ptr[int64](20000), IntervalHours: ptr[int64](500), Note: "Staburags"},
	}); err != nil {
		t.Fatal(err)
	}

	sl, _, err := f.svc.Create(f.ctx, servicelog.Input{
		VehicleID:      v.ID,
		ServiceDate:    "2026-04-10",
		OdometerKm:     15000,
		Notes:          "Spring service",
		ExtraCostCents: 1500,
		ExtraCostLabel: "Disposal fee",
		MeterReadings:  []vehicles.HoursReading{{MeterID: meterID, HoursTenths: 1855}},
		Items: []servicelog.ItemInput{
			{
				CategoryID:            cats["engine_oil"],
				Brand:                 "BMW",
				Specification:         "5W-40",
				QuantityMl:            ptr[int64](4000),
				QuantityUnit:          "L",
				OEMPartNumber:         "83122405887",
				AftermarketPartNumber: "HF164",
				CostCents:             ptr[int64](6500),
				CostType:              servicelog.CostFluids,
			},
			{
				CategoryID:    customCat.ID,
				Brand:         "Kluber",
				Specification: "Staburags NBU 30",
				CostCents:     ptr[int64](2200),
				CostType:      servicelog.CostFluids,
			},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	rep, err := f.rpr.Create(f.ctx, repairs.Input{
		VehicleID:      v.ID,
		Title:          "Replace front brake pads",
		StartedOn:      "2026-06-01",
		Symptom:        "Squealing under braking",
		RootCause:      "Worn pads",
		ProcedureNotes: "Cleaned calipers and installed new Brembo pads",
		SpecialTools:   "Torque wrench",
		FaultCodes:     []string{"ABS-01", "C1023"},
		TorqueSpecs: []repairs.TorqueSpec{
			{Label: "Caliper bolts", ValueNm: 38.0, Note: "Clean threads"},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.rpr.CreatePart(f.ctx, rep.ID, repairs.PartInput{
		Name:                  "Front Brake Pad Set",
		OEMPartNumber:         "34118548028",
		AftermarketBrand:      "Brembo",
		AftermarketPartNumber: "07BB38SA",
		Quantity:              2,
		UnitCostCents:         ptr[int64](4500),
		CostType:              "parts",
		Status:                "installed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rpr.CreateWorkLogEntry(f.ctx, rep.ID, 0, repairs.WorkLogInput{
		LoggedOn:        "2026-06-01",
		Note:            "Removed front wheel and calipers",
		DurationMinutes: ptr[int64](45),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rpr.CreateWorkLogEntry(f.ctx, rep.ID, 0, repairs.WorkLogInput{
		LoggedOn:        "2026-06-02",
		Note:            "Installed pads and bedded in",
		DurationMinutes: ptr[int64](30),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rpr.SetStatusWithReadings(f.ctx, rep.ID, repairs.StatusCompleted, "2026-06-02", ptr[int64](18200),
		[]vehicles.HoursReading{{MeterID: meterID, HoursTenths: 2100}}); err != nil {
		t.Fatal(err)
	}

	if _, err := f.acc.Create(f.ctx, v.ID, accessories.Input{
		Name:                  "Skid Plate",
		Manufacturer:          "SW-Motech",
		Model:                 "Pro",
		PartNumber:            "MSS.07.781.10000",
		Supplier:              "Louis",
		PurchasedOn:           ptr("2025-03-01"),
		InstalledOn:           "2025-03-15",
		RemovedOn:             ptr("2026-07-01"),
		WarrantyUntil:         ptr("2027-03-15"),
		InstalledOdometerKm:   ptr[int64](11000),
		InstalledHours:        &vehicles.HoursReading{MeterID: meterID, HoursTenths: 1150},
		PartCostCents:         ptr[int64](25000),
		InstallationCostCents: ptr[int64](5000),
		RefundCents:           ptr[int64](12000),
		RemovedOdometerKm:     ptr[int64](19000),
		RemovedHours:          &vehicles.HoursReading{MeterID: meterID, HoursTenths: 2250},
		Notes:                 "Sold after upgrading",
	}, 0); err != nil {
		t.Fatal(err)
	}

	// Insert attachment metadata rows to verify attachments_skipped counting.
	q := store.New(f.rep.DB.Writer)
	if _, err := q.CreateAttachment(f.ctx, store.CreateAttachmentParams{
		StorageKey:   "att-svc-1",
		OriginalName: "invoice.pdf",
		MimeType:     "application/pdf",
		SizeBytes:    1024,
		Purpose:      "file",
		ServiceLogID: sql.NullInt64{Int64: sl.ID, Valid: true},
		Caption:      "Oil invoice",
		CreatedAt:    "2026-04-10T12:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateAttachment(f.ctx, store.CreateAttachmentParams{
		StorageKey:   "att-rep-1",
		OriginalName: "pads.jpg",
		MimeType:     "image/jpeg",
		SizeBytes:    2048,
		Purpose:      "file",
		RepairLogID:  sql.NullInt64{Int64: rep.ID, Valid: true},
		Caption:      "Old pads",
		CreatedAt:    "2026-06-02T12:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	return v.ID
}

func TestTorqJSONRoundTrip(t *testing.T) {
	f := newTestFX(t)
	origID := seedFullVehicle(t, f)

	exported, err := f.rep.History(f.ctx, origID, reports.ExportOptions{
		IncludeCosts: true,
		IncludeNotes: true,
		Locale:       i18n.Default,
	})
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(exported)
	if err != nil {
		t.Fatal(err)
	}
	var doc reports.History
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}

	opt := TorqImportOptions{
		IncludeVehicleIDs:   true,
		CanManageCategories: true,
	}
	preview, err := f.imp.PreviewTorqJSON(f.ctx, doc, opt)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Schema != SchemaTorqHistoryV1 {
		t.Fatalf("schema = %q", preview.Schema)
	}
	if preview.Vehicle.Make != "BMW" || preview.Vehicle.Model != "R 1250 GS" || preview.Vehicle.HourMetersCount != 1 {
		t.Fatalf("preview vehicle = %+v", preview.Vehicle)
	}
	if preview.Counts.ServiceLogs != 1 || preview.Counts.Repairs != 1 || preview.Counts.Accessories != 1 ||
		preview.Counts.ServicePlan != 2 || preview.Counts.SpecEntries != 2 || preview.Counts.AttachmentsSkipped != 2 ||
		preview.Counts.SpecsPopulated < 15 {
		t.Fatalf("preview counts = %+v", preview.Counts)
	}
	if !slices.Contains(preview.Warnings, WarnAttachmentsNotRestored) {
		t.Fatalf("expected attachments warning, got %v", preview.Warnings)
	}

	var grantedVehicleID int64
	opt.Grant = func(_ context.Context, _ *sql.Tx, vid int64) error {
		grantedVehicleID = vid
		return nil
	}

	res, err := f.imp.CommitTorqJSON(f.ctx, doc, opt)
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if res.VehicleID == origID || res.VehicleID == 0 || grantedVehicleID != res.VehicleID {
		t.Fatalf("vehicle id = %d, granted = %d, orig = %d", res.VehicleID, grantedVehicleID, origID)
	}
	if res.Created != (CreatedCounts{Vehicle: 1, SpecEntries: 2, ServicePlan: 2, ServiceLogs: 1, Repairs: 1, Accessories: 1}) {
		t.Fatalf("created = %+v", res.Created)
	}

	// Re-export the imported vehicle and compare every entity field-by-field.
	reexported, err := f.rep.History(f.ctx, res.VehicleID, reports.ExportOptions{
		IncludeCosts: true,
		IncludeNotes: true,
		Locale:       i18n.Default,
	})
	if err != nil {
		t.Fatal(err)
	}

	if reexported.Vehicle.Make != exported.Vehicle.Make ||
		reexported.Vehicle.Model != exported.Vehicle.Model ||
		reexported.Vehicle.VehicleType != exported.Vehicle.VehicleType ||
		reexported.Vehicle.ChassisCode != exported.Vehicle.ChassisCode ||
		*reexported.Vehicle.ModelYear != *exported.Vehicle.ModelYear ||
		reexported.Vehicle.EngineCode != exported.Vehicle.EngineCode ||
		*reexported.Vehicle.VIN != *exported.Vehicle.VIN ||
		*reexported.Vehicle.LicensePlate != *exported.Vehicle.LicensePlate ||
		*reexported.Vehicle.HSN != *exported.Vehicle.HSN ||
		*reexported.Vehicle.TSN != *exported.Vehicle.TSN ||
		*reexported.Vehicle.DisplacementCC != *exported.Vehicle.DisplacementCC ||
		*reexported.Vehicle.PowerW != *exported.Vehicle.PowerW ||
		*reexported.Vehicle.FuelType != *exported.Vehicle.FuelType ||
		reexported.Vehicle.CurrentOdometerKm != exported.Vehicle.CurrentOdometerKm {
		t.Fatalf("vehicle mismatch:\ngot:  %+v\nwant: %+v", reexported.Vehicle, exported.Vehicle)
	}
	if len(reexported.Vehicle.HourMeters) != 1 ||
		reexported.Vehicle.HourMeters[0].Name != "Engine hours" ||
		reexported.Vehicle.HourMeters[0].CurrentHours != exported.Vehicle.HourMeters[0].CurrentHours {
		t.Fatalf("hour meters = %+v, want %+v", reexported.Vehicle.HourMeters, exported.Vehicle.HourMeters)
	}

	// Specs & custom entries.
	if reexported.Specs["engine_oil_viscosity"] != "5W-40" ||
		*reexported.Specs["engine_oil_capacity_ml"].(*int64) != 4000 ||
		reexported.Specs["wheel_lug_torque_nm"] != 60.0 ||
		*reexported.Specs["final_drive"].(*string) != "shaft" ||
		reexported.Specs["tire_size_front"] != "120/70 R19" ||
		reexported.Specs["preload_front"] != "ESA Auto" {
		t.Fatalf("specs = %+v", reexported.Specs)
	}
	if len(reexported.Entries) != 2 || reexported.Entries[0].Label != "Battery" || reexported.Entries[1].Value != "LED" {
		t.Fatalf("entries = %+v", reexported.Entries)
	}

	// Service plan.
	if len(reexported.ServicePlan) != 2 || reexported.ServicePlan[0].CategoryKey != "engine_oil" ||
		reexported.ServicePlan[1].CategoryName != "Shaft Spline Lube" || *reexported.ServicePlan[1].IntervalHours != 500 {
		t.Fatalf("service plan = %+v", reexported.ServicePlan)
	}

	// Service logs (check mapped hour meter reading ID).
	newMeterID := reexported.Vehicle.HourMeters[0].ID
	if len(reexported.Services) != 1 {
		t.Fatalf("services len = %d", len(reexported.Services))
	}
	gs := reexported.Services[0]
	ws := exported.Services[0]
	if gs.Date != ws.Date || gs.OdometerKm != ws.OdometerKm || gs.Notes != ws.Notes ||
		*gs.ExtraCostCents != *ws.ExtraCostCents || gs.ExtraCostLabel != ws.ExtraCostLabel ||
		*gs.TotalCents != *ws.TotalCents || len(gs.Items) != 2 ||
		len(gs.MeterReadings) != 1 || gs.MeterReadings[0].HourMeterID != newMeterID || gs.MeterReadings[0].Hours != 185.5 {
		t.Fatalf("service log mismatch:\ngot:  %+v\nwant: %+v", gs, ws)
	}
	if gs.Items[0].CategoryKey != "engine_oil" || *gs.Items[0].QuantityMl != 4000 || *gs.Items[0].CostCents != 6500 ||
		gs.Items[1].Category != "Shaft Spline Lube" || *gs.Items[1].CostCents != 2200 {
		t.Fatalf("service items = %+v", gs.Items)
	}

	// Completed repairs.
	if len(reexported.Repairs) != 1 {
		t.Fatalf("repairs len = %d", len(reexported.Repairs))
	}
	gr := reexported.Repairs[0]
	wr := exported.Repairs[0]
	if gr.Title != wr.Title || *gr.StartedOn != *wr.StartedOn || gr.CompletedOn != wr.CompletedOn ||
		gr.OdometerKm != wr.OdometerKm || gr.Symptom != wr.Symptom || gr.RootCause != wr.RootCause ||
		gr.Procedure != wr.Procedure || gr.SpecialTools != wr.SpecialTools ||
		len(gr.FaultCodes) != 2 || len(gr.TorqueSpecs) != 1 || len(gr.Parts) != 1 ||
		len(gr.WorkLog) != 2 || gr.TotalMinutes != 75 ||
		len(gr.MeterReadings) != 1 || gr.MeterReadings[0].HourMeterID != newMeterID || gr.MeterReadings[0].Hours != 210.0 {
		t.Fatalf("repair mismatch:\ngot:  %+v\nwant: %+v", gr, wr)
	}

	// Accessories (including removal fields).
	if len(reexported.Accessories) != 1 {
		t.Fatalf("accessories len = %d", len(reexported.Accessories))
	}
	ga := reexported.Accessories[0]
	wa := exported.Accessories[0]
	if ga.Name != wa.Name || *ga.PurchasedOn != *wa.PurchasedOn || ga.InstalledOn != wa.InstalledOn ||
		*ga.RemovedOn != *wa.RemovedOn || *ga.WarrantyUntil != *wa.WarrantyUntil ||
		*ga.InstalledOdometerKm != *wa.InstalledOdometerKm || *ga.RemovedOdometerKm != *wa.RemovedOdometerKm ||
		*ga.PartCostCents != *wa.PartCostCents || *ga.InstallationCostCents != *wa.InstallationCostCents ||
		*ga.RefundCents != *wa.RefundCents || ga.Notes != wa.Notes ||
		len(ga.InstalledHours) != 1 || ga.InstalledHours[0].HourMeterID != newMeterID || ga.InstalledHours[0].Hours != 115.0 ||
		len(ga.RemovedHours) != 1 || ga.RemovedHours[0].HourMeterID != newMeterID || ga.RemovedHours[0].Hours != 225.0 {
		t.Fatalf("accessory mismatch:\ngot:  %+v\nwant: %+v", ga, wa)
	}
}

func TestCrossLocaleCategoryMatching(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 100000, 0)
	if err != nil {
		t.Fatal(err)
	}
	cats := categoryMap(t, f.svc)
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-05-01",
		OdometerKm:  105000,
		Items: []servicelog.ItemInput{
			{CategoryID: cats["engine_oil"]},
			{CategoryID: cats["cabin_filter"]},
		},
	}, 0); err != nil {
		t.Fatal(err)
	}

	// Export in German, then strip CategoryKey on one item to verify DE label matching.
	doc, err := f.rep.History(f.ctx, v.ID, reports.ExportOptions{Locale: i18n.Locale{Lang: "de"}})
	if err != nil {
		t.Fatal(err)
	}
	doc.Services[0].Items[1].CategoryKey = "" // "Innenraumfilter" without key

	beforeCats, err := f.svc.ListCategories(f.ctx, true, "")
	if err != nil {
		t.Fatal(err)
	}

	preview, err := f.imp.PreviewTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range preview.Categories {
		if c.Action != CategoryMatched {
			t.Fatalf("expected matched category, got %+v", c)
		}
	}

	res, err := f.imp.CommitTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	afterCats, err := f.svc.ListCategories(f.ctx, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(afterCats) != len(beforeCats) {
		t.Fatalf("unexpected custom categories created: %d -> %d", len(beforeCats), len(afterCats))
	}

	logs, _, err := f.svc.List(f.ctx, servicelog.Filter{VehicleID: res.VehicleID, Limit: 10})
	if err != nil || len(logs) != 1 || len(logs[0].Items) != 2 {
		t.Fatalf("imported logs = %+v, err = %v", logs, err)
	}
	if logs[0].Items[0].CategoryID != cats["engine_oil"] || logs[0].Items[1].CategoryID != cats["cabin_filter"] {
		t.Fatalf("wrong category ids: %+v", logs[0].Items)
	}
}

func TestCustomCategoryCreationVsFallbackOther(t *testing.T) {
	f := newTestFX(t)
	doc := reports.History{
		Schema:  SchemaTorqHistoryV1,
		Vehicle: reports.HistoryVehicle{Make: "Audi", Model: "A4", HasOdometer: true, CurrentOdometerKm: 50000},
		ServicePlan: []reports.HistoryPlanItem{
			{CategoryName: "Halogen Bulb Check", IntervalMonths: ptr[int64](12)},
			{CategoryName: "Wiper Blade Check", IntervalMonths: ptr[int64](12)},
		},
		Services: []reports.HistoryService{
			{
				Date:             "2026-04-01",
				OdometerKm:       50000,
				OdometerRecorded: true,
				Items: []reports.HistoryServiceItem{
					{Category: "Halogen Bulb Check", Brand: "Osram", Specification: "H7", CostCents: ptr[int64](1500), CostType: "parts"},
					{Category: "Wiper Blade Check", Specification: "Bosch Aerotwin", CostCents: ptr[int64](2500), CostType: "parts"},
				},
			},
		},
	}

	// 1. Without categories.manage: falls back to built-in "other", emits warning,
	//    merges colliding service items, and skips duplicate fallback plan item.
	prevNoPerm, err := f.imp.PreviewTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: false})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(prevNoPerm.Warnings, WarnCategoryFallbackOther) {
		t.Fatalf("expected %s warning, got %v", WarnCategoryFallbackOther, prevNoPerm.Warnings)
	}
	if len(prevNoPerm.Categories) != 2 || prevNoPerm.Categories[0].Action != CategoryFallbackOther {
		t.Fatalf("categories = %+v", prevNoPerm.Categories)
	}

	beforeCats, _ := f.svc.ListCategories(f.ctx, true, "")
	resNoPerm, err := f.imp.CommitTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: false})
	if err != nil {
		t.Fatal(err)
	}
	afterCats, _ := f.svc.ListCategories(f.ctx, true, "")
	if len(afterCats) != len(beforeCats) {
		t.Fatalf("must not create categories without permission: %d -> %d", len(beforeCats), len(afterCats))
	}
	if resNoPerm.Created.ServicePlan != 1 || resNoPerm.Created.ServiceLogs != 1 {
		t.Fatalf("created = %+v", resNoPerm.Created)
	}

	cats := categoryMap(t, f.svc)
	logs, _, _ := f.svc.List(f.ctx, servicelog.Filter{VehicleID: resNoPerm.VehicleID, Limit: 10})
	if len(logs) != 1 || len(logs[0].Items) != 1 {
		t.Fatalf("expected merged service item, got %+v", logs)
	}
	item := logs[0].Items[0]
	if item.CategoryID != cats["other"] || item.Specification != "H7; Bosch Aerotwin" || item.Brand != "Osram" || item.CostCents.Int64 != 4000 {
		t.Fatalf("merged item = %+v", item)
	}

	// 2. With categories.manage: plans and creates custom categories without fallback.
	prevWithPerm, err := f.imp.PreviewTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(prevWithPerm.Warnings, WarnCategoryFallbackOther) {
		t.Fatalf("unexpected fallback warning: %v", prevWithPerm.Warnings)
	}
	for _, c := range prevWithPerm.Categories {
		if c.Action != CategoryWillCreate {
			t.Fatalf("expected will_create, got %+v", c)
		}
	}

	resWithPerm, err := f.imp.CommitTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	if resWithPerm.Created.ServicePlan != 2 || resWithPerm.Created.ServiceLogs != 1 {
		t.Fatalf("created = %+v", resWithPerm.Created)
	}
	logsPerm, _, _ := f.svc.List(f.ctx, servicelog.Filter{VehicleID: resWithPerm.VehicleID, Limit: 10})
	if len(logsPerm[0].Items) != 2 {
		t.Fatalf("expected 2 distinct custom category items, got %d", len(logsPerm[0].Items))
	}
}

func TestOmittedCostsNotesAndVehicleIDs(t *testing.T) {
	f := newTestFX(t)
	origID := seedFullVehicle(t, f)

	// Export without costs and without notes.
	doc, err := f.rep.History(f.ctx, origID, reports.ExportOptions{
		IncludeCosts: false,
		IncludeNotes: false,
		Locale:       i18n.Default,
	})
	if err != nil {
		t.Fatal(err)
	}

	opt := TorqImportOptions{IncludeVehicleIDs: false, CanManageCategories: true}
	prev, err := f.imp.PreviewTorqJSON(f.ctx, doc, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(prev.Warnings, WarnVehicleIDsOmitted) {
		t.Fatalf("expected %s warning, got %v", WarnVehicleIDsOmitted, prev.Warnings)
	}

	res, err := f.imp.CommitTorqJSON(f.ctx, doc, opt)
	if err != nil {
		t.Fatal(err)
	}
	newVeh, err := f.veh.Get(f.ctx, res.VehicleID)
	if err != nil {
		t.Fatal(err)
	}
	if newVeh.Vin.Valid || newVeh.LicensePlate.Valid {
		t.Fatalf("VIN/plate should be omitted, got vin=%v plate=%v", newVeh.Vin, newVeh.LicensePlate)
	}
	reps, _, err := f.rpr.List(f.ctx, repairs.Filter{VehicleID: res.VehicleID, Limit: 10})
	if err != nil || len(reps) != 1 || reps[0].TotalMinutes != 75 {
		t.Fatalf("imported repairs = %+v, err = %v", reps, err)
	}
}

func TestTorqJSONErrorsAndRollback(t *testing.T) {
	f := newTestFX(t)

	// Unsupported schema.
	_, err := f.imp.PreviewTorqJSON(f.ctx, reports.History{Schema: "other/v2"}, TorqImportOptions{})
	ae, ok := apperr.As(err)
	if !ok || ae.Code != ErrUnsupportedSchema {
		t.Fatalf("expected %s, got %v", ErrUnsupportedSchema, err)
	}
	_, err = f.imp.CommitTorqJSON(f.ctx, reports.History{Schema: "other/v2"}, TorqImportOptions{})
	ae, ok = apperr.As(err)
	if !ok || ae.Code != ErrUnsupportedSchema {
		t.Fatalf("expected %s on commit, got %v", ErrUnsupportedSchema, err)
	}

	// Validation failure rolls back and creates 0 vehicles / 0 custom categories.
	badDoc := reports.History{
		Schema:  SchemaTorqHistoryV1,
		Vehicle: reports.HistoryVehicle{Make: "Honda", Model: "Civic", HasOdometer: true, CurrentOdometerKm: 1000},
		Services: []reports.HistoryService{
			{
				Date:             "not-a-date",
				OdometerKm:       1000,
				OdometerRecorded: true,
				Items:            []reports.HistoryServiceItem{{Category: "Custom Thing"}},
			},
		},
	}
	beforeVehs, _ := f.veh.List(f.ctx, vehicles.All, nil)
	beforeCats, _ := f.svc.ListCategories(f.ctx, true, "")

	_, err = f.imp.CommitTorqJSON(f.ctx, badDoc, TorqImportOptions{CanManageCategories: true})
	ae, ok = apperr.As(err)
	if !ok || ae.Code != "validation.failed" {
		t.Fatalf("expected validation.failed, got %v", err)
	}

	afterVehs, _ := f.veh.List(f.ctx, vehicles.All, nil)
	afterCats, _ := f.svc.ListCategories(f.ctx, true, "")
	if len(afterVehs) != len(beforeVehs) || len(afterCats) != len(beforeCats) {
		t.Fatalf("rollback failed: vehs %d->%d cats %d->%d", len(beforeVehs), len(afterVehs), len(beforeCats), len(afterCats))
	}
}

func TestBatchImportMixedAndOdometerHighWaterMark(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Porsche", Model: "911"}, 120000, 0)
	if err != nil {
		t.Fatal(err)
	}
	cats := categoryMap(t, f.svc)

	req := BatchImportRequest{
		Services: []BatchServiceInput{
			{
				RowIndex:              1,
				ServiceDate:           "2026-03-01",
				OdometerKm:            ptr[int64](125000),
				CategoryID:            ptr(cats["engine_oil"]),
				Brand:                 "Mobil 1",
				Specification:         "0W-40",
				QuantityMl:            ptr[int64](8500),
				OEMPartNumber:         "99610722553",
				AftermarketPartNumber: "HU719/5x",
				CostCents:             ptr[int64](11500),
				CostType:              servicelog.CostFluids,
				Notes:                 "Annual oil change",
			},
			{
				RowIndex:    2,
				ServiceDate: "2026-04-01",
				OdometerKm:  nil, // no odometer recorded
				CategoryKey: ptr("brake_fluid"),
				Notes:       "Flushed brakes",
				CostCents:   ptr[int64](3000),
				CostType:    "",
			},
			{
				RowIndex:     3,
				ServiceDate:  "2026-04-15",
				OdometerKm:   ptr[int64](126500),
				CategoryName: ptr("Unknown Imported Cat"),
			},
		},
		Repairs: []BatchRepairInput{
			{
				RowIndex:       4,
				Title:          "Alternator replacement",
				CompletedOn:    "2026-05-10",
				OdometerKm:     ptr[int64](131500),
				Symptom:        "Battery warning light",
				RootCause:      "Worn voltage regulator",
				ProcedureNotes: "Replaced alternator from below",
				CostCents:      ptr[int64](42000),
				CostType:       "parts",
			},
			{
				RowIndex:    5,
				Title:       "Door latch adjustment",
				CompletedOn: "2026-05-12",
				OdometerKm:  ptr[int64](131600),
				CostCents:   ptr[int64](0), // 0 cost must not create a repair_parts row
			},
		},
		Accessories: []BatchAccessoryInput{
			{
				RowIndex:            6,
				Name:                "CarPlay Head Unit",
				Manufacturer:        "Porsche",
				Model:               "PCCM Plus",
				PartNumber:          "99664259000",
				InstalledOn:         "2026-06-01",
				InstalledOdometerKm: ptr[int64](133000),
				PartCostCents:       ptr[int64](149900),
				Notes:               "OEM retrofit",
			},
		},
	}

	prev, err := f.imp.PreviewBatch(f.ctx, v.ID, req, BatchImportOptions{CanManageCategories: false})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if prev.ValidCounts != (BatchCounts{ServiceLogs: 3, Repairs: 2, Accessories: 1}) {
		t.Fatalf("valid_counts = %+v", prev.ValidCounts)
	}
	if len(prev.Errors) != 0 || len(prev.Duplicates) != 0 {
		t.Fatalf("unexpected errors=%+v dups=%+v", prev.Errors, prev.Duplicates)
	}
	if prev.OdometerUpdateKm == nil || *prev.OdometerUpdateKm != 133000 {
		t.Fatalf("odometer_update_km = %v, want 133000", prev.OdometerUpdateKm)
	}
	// Verify empty slices marshal as [] rather than null.
	raw, err := json.Marshal(prev)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"duplicates":[]`) || !strings.Contains(string(raw), `"errors":[]`) {
		t.Fatalf("expected non-null empty arrays in preview JSON: %s", raw)
	}

	res, err := f.imp.CommitBatch(f.ctx, v.ID, req, BatchImportOptions{CanManageCategories: false})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if res.VehicleID != v.ID || res.Created != (CreatedCounts{ServiceLogs: 3, Repairs: 2, Accessories: 1}) {
		t.Fatalf("result = %+v", res)
	}
	if res.OdometerUpdatedToKm == nil || *res.OdometerUpdatedToKm != 133000 {
		t.Fatalf("odometer_updated_to_km = %v, want 133000", res.OdometerUpdatedToKm)
	}

	updatedVeh, err := f.veh.Get(f.ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedVeh.CurrentOdometerKm != 133000 {
		t.Fatalf("vehicle odometer = %d, want 133000", updatedVeh.CurrentOdometerKm)
	}

	// Verify Service Logbook rows (Constitution II separation).
	logs, _, err := f.svc.List(f.ctx, servicelog.Filter{VehicleID: v.ID, Limit: 20})
	if err != nil || len(logs) != 3 {
		t.Fatalf("service logs = %d, err = %v", len(logs), err)
	}
	// Newest first: 2026-04-15 (other), 2026-04-01 (brake_fluid, unrecorded), 2026-03-01 (engine_oil).
	if logs[0].Items[0].CategoryID != cats["other"] {
		t.Fatalf("fallback category = %d, want %d", logs[0].Items[0].CategoryID, cats["other"])
	}
	if logs[1].OdometerRecorded != 0 || logs[1].OdometerKm != 0 || logs[1].Items[0].CategoryID != cats["brake_fluid"] {
		t.Fatalf("unrecorded service log = %+v, item = %+v", logs[1].ServiceLog, logs[1].Items[0])
	}
	if logs[2].OdometerRecorded != 1 || logs[2].OdometerKm != 125000 ||
		logs[2].Items[0].QuantityMl.Int64 != 8500 || logs[2].Items[0].QuantityUnit.String != "mL" ||
		logs[2].Items[0].CostCents.Int64 != 11500 {
		t.Fatalf("oil service log = %+v, item = %+v", logs[2].ServiceLog, logs[2].Items[0])
	}

	// Verify Self-Repair Log rows (Constitution II separation).
	reps, _, err := f.rpr.List(f.ctx, repairs.Filter{VehicleID: v.ID, Statuses: []string{repairs.StatusCompleted}, Limit: 20})
	if err != nil || len(reps) != 2 {
		t.Fatalf("repairs = %d, err = %v", len(reps), err)
	}
	r0, err := f.rpr.Get(f.ctx, reps[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if r0.Title != "Door latch adjustment" || len(r0.Parts) != 0 {
		t.Fatalf("zero-cost repair should have 0 parts: %+v", r0)
	}
	r1, err := f.rpr.Get(f.ctx, reps[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Status != repairs.StatusCompleted || r1.CompletionOdometerRecorded != 1 || r1.CompletionOdometerKm.Int64 != 131500 ||
		len(r1.Parts) != 1 || r1.Parts[0].Name != "Alternator replacement" || r1.Parts[0].UnitCostCents.Int64 != 42000 ||
		r1.Parts[0].Status != "installed" || r1.Parts[0].Quantity != 1 {
		t.Fatalf("completed repair with cost = %+v, parts = %+v", r1.RepairLog, r1.Parts)
	}

	// Verify Accessories rows.
	accs, err := f.acc.List(f.ctx, v.ID)
	if err != nil || len(accs) != 1 {
		t.Fatalf("accessories = %d, err = %v", len(accs), err)
	}
	if accs[0].Name != "CarPlay Head Unit" || accs[0].InstalledOdometerKm.Int64 != 133000 || accs[0].PartCostCents.Int64 != 149900 {
		t.Fatalf("accessory = %+v", accs[0])
	}
}

func TestBatchImportOdometerNeverLoweredAndNoOdometerVehicle(t *testing.T) {
	f := newTestFX(t)

	// 1. Vehicle with odometer at 150,000 km receives lower imported readings.
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Volvo", Model: "240"}, 150000, 0)
	if err != nil {
		t.Fatal(err)
	}
	reqLower := BatchImportRequest{
		Services: []BatchServiceInput{
			{RowIndex: 0, ServiceDate: "2024-01-15", OdometerKm: ptr[int64](140000), CategoryKey: ptr("engine_oil")},
		},
	}
	prev, err := f.imp.PreviewBatch(f.ctx, v.ID, reqLower, BatchImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if prev.OdometerUpdateKm != nil {
		t.Fatalf("expected nil odometer_update_km when lower, got %v", *prev.OdometerUpdateKm)
	}
	res, err := f.imp.CommitBatch(f.ctx, v.ID, reqLower, BatchImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.OdometerUpdatedToKm != nil {
		t.Fatalf("expected nil odometer_updated_to_km, got %v", *res.OdometerUpdatedToKm)
	}
	gotVeh, _ := f.veh.Get(f.ctx, v.ID)
	if gotVeh.CurrentOdometerKm != 150000 {
		t.Fatalf("odometer lowered: %d", gotVeh.CurrentOdometerKm)
	}

	// 2. Vehicle with has_odometer = 0 never gets odometer updated even when payload carries odometer_km.
	noOdoVeh, err := f.veh.Create(f.ctx, vehicles.Profile{
		VehicleType: vehicles.TypeMotorcycle,
		Make:        "KTM",
		Model:       "300 EXC",
		NoOdometer:  true,
		InitialMeter: &vehicles.MeterInput{
			Name:        "Hour meter",
			HoursTenths: 500,
			ReadingDate: "2025-01-01",
		},
	}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	reqWithKm := BatchImportRequest{
		Services: []BatchServiceInput{
			{RowIndex: 1, ServiceDate: "2026-02-01", OdometerKm: ptr[int64](5000), CategoryKey: ptr("engine_oil")},
		},
		Repairs: []BatchRepairInput{
			{RowIndex: 2, Title: "Top end rebuild", CompletedOn: "2026-03-01", OdometerKm: ptr[int64](6000)},
		},
		Accessories: []BatchAccessoryInput{
			{RowIndex: 3, Name: "Radiator guards", InstalledOn: "2026-03-10", InstalledOdometerKm: ptr[int64](6100)},
		},
	}
	prevNoOdo, err := f.imp.PreviewBatch(f.ctx, noOdoVeh.ID, reqWithKm, BatchImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if prevNoOdo.OdometerUpdateKm != nil {
		t.Fatalf("has_odometer=0 vehicle must not propose odometer update, got %v", *prevNoOdo.OdometerUpdateKm)
	}
	resNoOdo, err := f.imp.CommitBatch(f.ctx, noOdoVeh.ID, reqWithKm, BatchImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if resNoOdo.OdometerUpdatedToKm != nil {
		t.Fatalf("has_odometer=0 vehicle must not update odometer, got %v", *resNoOdo.OdometerUpdatedToKm)
	}
	gotNoOdo, _ := f.veh.Get(f.ctx, noOdoVeh.ID)
	if gotNoOdo.CurrentOdometerKm != 0 {
		t.Fatalf("has_odometer=0 odometer = %d, want 0", gotNoOdo.CurrentOdometerKm)
	}
	logs, _, _ := f.svc.List(f.ctx, servicelog.Filter{VehicleID: noOdoVeh.ID, Limit: 10})
	if len(logs) != 1 || logs[0].OdometerRecorded != 0 || logs[0].OdometerKm != 0 {
		t.Fatalf("has_odometer=0 service log recorded odometer unexpectedly: %+v", logs[0].ServiceLog)
	}
	reps, _, _ := f.rpr.List(f.ctx, repairs.Filter{VehicleID: noOdoVeh.ID, Statuses: []string{repairs.StatusCompleted}, Limit: 10})
	if len(reps) != 1 || reps[0].CompletionOdometerRecorded != 0 || reps[0].CompletionOdometerKm.Int64 != 0 {
		t.Fatalf("has_odometer=0 repair recorded odometer unexpectedly: %+v", reps[0].RepairLog)
	}
	accs, _ := f.acc.List(f.ctx, noOdoVeh.ID)
	if len(accs) != 1 || accs[0].InstalledOdometerKm.Valid {
		t.Fatalf("has_odometer=0 accessory recorded odometer unexpectedly: %+v", accs[0])
	}
}

func TestBatchImportDuplicateDetection(t *testing.T) {
	f := newTestFX(t)
	vid := seedFullVehicle(t, f)
	cats := categoryMap(t, f.svc)

	// Seeded vehicle has:
	// - service: 2026-04-10, 15000 km, primary category = engine_oil, notes = "Spring service"
	// - repair (completed): 2026-06-02, 18200 km, title = "Replace front brake pads"
	// - accessory: 2025-03-15, 11000 km, name = "Skid Plate"
	req := BatchImportRequest{
		Services: []BatchServiceInput{
			// Exact match on date + odometer + category.
			{RowIndex: 10, ServiceDate: "2026-04-10", OdometerKm: ptr[int64](15000), CategoryID: ptr(cats["engine_oil"])},
			// Match on date + odometer + normalized notes (different/fallback category).
			{RowIndex: 11, ServiceDate: "2026-04-10", OdometerKm: ptr[int64](15000), CategoryKey: ptr("other"), Notes: "  SPRING SERVICE "},
			// Non-duplicate (different date).
			{RowIndex: 12, ServiceDate: "2026-05-01", OdometerKm: ptr[int64](15500), CategoryKey: ptr("engine_oil")},
		},
		Repairs: []BatchRepairInput{
			// Case/whitespace-insensitive title match.
			{RowIndex: 20, Title: "  replace front brake pads ", CompletedOn: "2026-06-02", OdometerKm: ptr[int64](18200)},
			// Non-duplicate (different odometer).
			{RowIndex: 21, Title: "Replace front brake pads", CompletedOn: "2026-06-02", OdometerKm: ptr[int64](18250)},
		},
		Accessories: []BatchAccessoryInput{
			// Case/whitespace-insensitive name match.
			{RowIndex: 30, Name: " skid plate ", InstalledOn: "2025-03-15", InstalledOdometerKm: ptr[int64](11000)},
			// Non-duplicate (different name).
			{RowIndex: 31, Name: "Handguards", InstalledOn: "2025-03-15", InstalledOdometerKm: ptr[int64](11000)},
		},
	}

	prev, err := f.imp.PreviewBatch(f.ctx, vid, req, BatchImportOptions{})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(prev.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", prev.Errors)
	}
	wantDups := []DuplicateHit{
		{Kind: BatchKindService, RowIndex: 10, Reason: ErrDuplicateEntry},
		{Kind: BatchKindService, RowIndex: 11, Reason: ErrDuplicateEntry},
		{Kind: BatchKindRepair, RowIndex: 20, Reason: ErrDuplicateEntry},
		{Kind: BatchKindAccessory, RowIndex: 30, Reason: ErrDuplicateEntry},
	}
	if !slices.Equal(prev.Duplicates, wantDups) {
		t.Fatalf("duplicates = %+v, want %+v", prev.Duplicates, wantDups)
	}
}

func TestBatchImportValidationAndAtomicRollback(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Honda", Model: "Accord"}, 50000, 0)
	if err != nil {
		t.Fatal(err)
	}

	req := BatchImportRequest{
		Services: []BatchServiceInput{
			// Valid row (would create a custom category if committed).
			{RowIndex: 1, ServiceDate: "2026-01-10", OdometerKm: ptr[int64](51000), CategoryName: ptr("Batch Rollback Cat")},
			// Invalid date & negative cost.
			{RowIndex: 2, ServiceDate: "2026-02-30", OdometerKm: ptr[int64](-5), CostCents: ptr[int64](-10), CategoryKey: ptr("engine_oil")},
		},
		Repairs: []BatchRepairInput{
			// Missing title & future date.
			{RowIndex: 3, Title: "   ", CompletedOn: "2099-01-01", OdometerKm: ptr[int64](MaxOdometerKm + 1)},
		},
		Accessories: []BatchAccessoryInput{
			// Missing name & over-length manufacturer.
			{RowIndex: 4, Name: "", Manufacturer: strings.Repeat("x", 121), InstalledOn: "2026-03-01"},
		},
	}

	prev, err := f.imp.PreviewBatch(f.ctx, v.ID, req, BatchImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if prev.ValidCounts != (BatchCounts{ServiceLogs: 1, Repairs: 0, Accessories: 0}) {
		t.Fatalf("valid_counts = %+v", prev.ValidCounts)
	}
	if len(prev.Errors) < 7 {
		t.Fatalf("expected >= 7 row errors, got %+v", prev.Errors)
	}

	beforeCats, _ := f.svc.ListCategories(f.ctx, true, "")
	_, err = f.imp.CommitBatch(f.ctx, v.ID, req, BatchImportOptions{CanManageCategories: true})
	ae, ok := apperr.As(err)
	if !ok || ae.Code != "validation.failed" {
		t.Fatalf("expected validation.failed, got %v", err)
	}

	// Nothing written: 0 service logs, 0 repairs, 0 accessories, 0 categories, odometer unchanged.
	logs, _, _ := f.svc.List(f.ctx, servicelog.Filter{VehicleID: v.ID, Limit: 10})
	reps, _, _ := f.rpr.List(f.ctx, repairs.Filter{VehicleID: v.ID, Statuses: repairs.AllStatuses, Limit: 10})
	accs, _ := f.acc.List(f.ctx, v.ID)
	afterCats, _ := f.svc.ListCategories(f.ctx, true, "")
	gotVeh, _ := f.veh.Get(f.ctx, v.ID)
	if len(logs) != 0 || len(reps) != 0 || len(accs) != 0 || len(afterCats) != len(beforeCats) || gotVeh.CurrentOdometerKm != 50000 {
		t.Fatalf("atomic rollback failed: logs=%d reps=%d accs=%d cats=%d->%d odo=%d",
			len(logs), len(reps), len(accs), len(beforeCats), len(afterCats), gotVeh.CurrentOdometerKm)
	}
}

func TestBatchImportBoundsAndMissingVehicle(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "Mazda", Model: "MX-5"}, 10000, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Missing vehicle -> 404 not_found on both Preview and Commit.
	nonEmpty := BatchImportRequest{
		Services: []BatchServiceInput{{RowIndex: 0, ServiceDate: "2026-01-01"}},
	}
	if _, err := f.imp.PreviewBatch(f.ctx, 999999, nonEmpty, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for missing vehicle on preview")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != "not_found" {
		t.Fatalf("expected not_found, got %v", err)
	}
	if _, err := f.imp.CommitBatch(f.ctx, 999999, nonEmpty, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for missing vehicle on commit")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != "not_found" {
		t.Fatalf("expected not_found, got %v", err)
	}

	// Empty batch -> import.empty_batch on both Preview and Commit.
	if _, err := f.imp.PreviewBatch(f.ctx, v.ID, BatchImportRequest{}, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for empty batch on preview")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != ErrEmptyBatch {
		t.Fatalf("expected %s, got %v", ErrEmptyBatch, err)
	}
	if _, err := f.imp.CommitBatch(f.ctx, v.ID, BatchImportRequest{}, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for empty batch on commit")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != ErrEmptyBatch {
		t.Fatalf("expected %s, got %v", ErrEmptyBatch, err)
	}

	// Oversized batch (> 5000) -> import.too_many_records on both Preview and Commit.
	tooMany := BatchImportRequest{
		Services: make([]BatchServiceInput, MaxBatchRecords+1),
	}
	if _, err := f.imp.PreviewBatch(f.ctx, v.ID, tooMany, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for oversized batch on preview")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != ErrTooManyRecords {
		t.Fatalf("expected %s, got %v", ErrTooManyRecords, err)
	}
	if _, err := f.imp.CommitBatch(f.ctx, v.ID, tooMany, BatchImportOptions{}); err == nil {
		t.Fatal("expected error for oversized batch on commit")
	} else if ae, ok := apperr.As(err); !ok || ae.Code != ErrTooManyRecords {
		t.Fatalf("expected %s, got %v", ErrTooManyRecords, err)
	}
}

// TestTorqJSONLegacyBrakeCategory covers #211: logged items with the archived
// brake pads/rotors category keep it, a plan item on it moves to brake pads.
func TestTorqJSONLegacyBrakeCategory(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 100000, 0)
	if err != nil {
		t.Fatal(err)
	}
	cats := categoryMap(t, f.svc)
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{
		VehicleID: v.ID, ServiceDate: "2026-05-01", OdometerKm: 99000,
		Items: []servicelog.ItemInput{{CategoryID: cats["brake_pads"], Axle: servicelog.AxleFront}},
	}, 0); err != nil {
		t.Fatal(err)
	}
	doc, err := f.rep.History(f.ctx, v.ID, reports.ExportOptions{Locale: i18n.Locale{Lang: "en"}})
	if err != nil {
		t.Fatal(err)
	}
	// As exported before the split.
	doc.Services[0].Items[0].CategoryKey = "brake_pads_rotors"
	doc.Services[0].Items[0].Category = "Brake Pads/Rotors"
	doc.ServicePlan = []reports.HistoryPlanItem{{CategoryKey: "brake_pads_rotors", CategoryName: "Brake Pads/Rotors", IntervalKm: ptr(int64(40000))}}

	res, err := f.imp.CommitTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	logs, _, err := f.svc.List(f.ctx, servicelog.Filter{VehicleID: res.VehicleID, Limit: 10})
	if err != nil || len(logs) != 1 || len(logs[0].Items) != 1 || logs[0].Items[0].CategoryID != cats["brake_pads_rotors"] {
		t.Fatalf("imported logs = %+v, err = %v", logs, err)
	}
	plan, err := f.rem.Plan(f.ctx, res.VehicleID)
	if err != nil || len(plan) != 1 || plan[0].ServiceCategoryID != cats["brake_pads"] {
		t.Fatalf("imported plan = %+v, err = %v", plan, err)
	}
	// The legacy entry counts as the last time the pads were done.
	if plan[0].LastDone == nil || plan[0].LastDone.ServiceLogID != logs[0].ID {
		t.Fatalf("plan last done = %+v", plan[0].LastDone)
	}
}

// TestTorqJSONItemNames covers #227: item names survive an export and
// import, and only items with the same name are merged.
func TestTorqJSONItemNames(t *testing.T) {
	f := newTestFX(t)
	v, err := f.veh.Create(f.ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 100000, 0)
	if err != nil {
		t.Fatal(err)
	}
	cats := categoryMap(t, f.svc)
	oil := cats["engine_oil"]
	if _, _, err := f.svc.Create(f.ctx, servicelog.Input{
		VehicleID: v.ID, ServiceDate: "2026-05-01", OdometerKm: 99000,
		Items: []servicelog.ItemInput{
			{CategoryID: oil, Name: "Oil", Brand: "Castrol"},
			{CategoryID: oil, Name: "Oil filter", OEMPartNumber: "03N115562"},
			{CategoryID: oil, Brand: "Unnamed"},
		},
	}, 0); err != nil {
		t.Fatal(err)
	}
	doc, err := f.rep.History(f.ctx, v.ID, reports.ExportOptions{Locale: i18n.Locale{Lang: "en"}})
	if err != nil {
		t.Fatal(err)
	}
	// A second item named like the first one (case aside) is merged into it,
	// as is a second unnamed one.
	doc.Services[0].Items = append(doc.Services[0].Items,
		reports.HistoryServiceItem{CategoryKey: "engine_oil", Category: "Engine Oil", Name: "OIL", Specification: "5W-30"},
		reports.HistoryServiceItem{CategoryKey: "engine_oil", Category: "Engine Oil", Specification: "extra"},
	)

	res, err := f.imp.CommitTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if err != nil {
		t.Fatal(err)
	}
	logs, _, err := f.svc.List(f.ctx, servicelog.Filter{VehicleID: res.VehicleID, Limit: 10})
	if err != nil || len(logs) != 1 || len(logs[0].Items) != 3 {
		t.Fatalf("imported logs = %+v, err = %v", logs, err)
	}
	items := logs[0].Items
	if items[0].Name != "Oil" || items[0].Brand != "Castrol" || items[0].Specification != "5W-30" ||
		items[1].Name != "Oil filter" || items[1].OemPartNumber != "03N115562" ||
		items[2].Name != "" || items[2].Brand != "Unnamed" || items[2].Specification != "extra" {
		t.Fatalf("imported items = %+v", items)
	}

	// Names are checked like brands.
	doc.Services[0].Items[0].Name = strings.Repeat("x", 121)
	_, err = f.imp.PreviewTorqJSON(f.ctx, doc, TorqImportOptions{CanManageCategories: true})
	if e, ok := apperr.As(err); !ok || e.Code != "validation.failed" || e.Fields["service_logs.0.items.0.name"] != "validation.length" {
		t.Fatalf("long name: %v", err)
	}
}
