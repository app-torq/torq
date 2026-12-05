package search

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
	"github.com/app-torq/torq/internal/vehicles"
)

type searchTestEnv struct {
	svc *Service
	veh *vehicles.Service
	sl  *servicelog.Service
	rep *repairs.Service
	acc *accessories.Service
	clk *clock.Fixed
}

func newSearchTestEnv(t *testing.T) *searchTestEnv {
	t.Helper()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	veh := &vehicles.Service{DB: d, Clock: clk}
	return &searchTestEnv{
		svc: New(store.New(d.Reader)),
		veh: veh,
		sl:  &servicelog.Service{DB: d, Clock: clk, Vehicles: veh},
		rep: &repairs.Service{DB: d, Clock: clk, Vehicles: veh},
		acc: &accessories.Service{DB: d, Clock: clk, Vehicles: veh},
		clk: clk,
	}
}

var fullVisibility = Visibility{
	ServiceLogs: true,
	Repairs:     true,
	Accessories: true,
	Notes:       true,
	VehicleIDs:  true,
}

func i64p(v int64) *int64   { return &v }
func strp(v string) *string { return &v }

func findBuiltinCategoryID(t *testing.T, sl *servicelog.Service, key string) int64 {
	t.Helper()
	cats, err := sl.ListCategories(context.Background(), false, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cats {
		if c.BuiltinKey.Valid && c.BuiltinKey.String == key {
			return c.ID
		}
	}
	t.Fatalf("builtin category %q not found", key)
	return 0
}

func TestSearchAllKinds(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	car, err := e.veh.Create(ctx, vehicles.Profile{
		Make:         "Volkswagen",
		Model:        "Golf GTI",
		ChassisCode:  "Mk7.5",
		ModelYear:    i64p(2019),
		EngineCode:   "DKTB",
		VIN:          "WVWZZZAUZKW123456",
		LicensePlate: "HH-GTI-245",
	}, 85000, 0)
	if err != nil {
		t.Fatal(err)
	}

	moto, err := e.veh.Create(ctx, vehicles.Profile{
		Make:        "Yamaha",
		Model:       "Tenere 700",
		ChassisCode: "DM07",
		ModelYear:   i64p(2022),
		EngineCode:  "CP2MOTO",
		VehicleType: vehicles.TypeMotorcycle,
	}, 12000, 0)
	if err != nil {
		t.Fatal(err)
	}

	engineOilCat := findBuiltinCategoryID(t, e.sl, "engine_oil")
	customCat, err := e.sl.CreateCategory(ctx, servicelog.CategoryInput{
		CustomName: strp("Haldex Coupling Service"),
	})
	if err != nil {
		t.Fatal(err)
	}

	sl1, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   car.ID,
		ServiceDate: "2026-10-10",
		OdometerKm:  85000,
		Notes:       "Drained warm with sump plug torque 30 Nm",
		Items: []servicelog.ItemInput{
			{
				CategoryID:            engineOilCat,
				Brand:                 "Liqui Moly",
				Specification:         "5W-40 ACEA A3/B4",
				OEMPartNumber:         "06L-115-562-B",
				AftermarketPartNumber: "HU-6013-Z",
			},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	sl2, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   car.ID,
		ServiceDate: "2026-10-12",
		OdometerKm:  85100,
		Items: []servicelog.ItemInput{
			{
				CategoryID: customCat.ID,
				Brand:      "BorgWarner",
			},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	proj, err := e.rep.Create(ctx, repairs.Input{
		VehicleID:      car.ID,
		Title:          "Thermostat Housing Overhaul",
		Symptom:        "Slow cabin warmup in winter",
		RootCause:      "Stuck open wax thermostat",
		ProcedureNotes: "Remove intake manifold before accessing bolts",
		SpecialTools:   "Triple-square M10 bit",
		FaultCodes:     []string{"P0128"},
		Tags:           []string{"cooling-system"},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.rep.CreatePart(ctx, proj.ID, repairs.PartInput{
		Name:                  "Water pump gasket",
		AftermarketBrand:      "INA-Schaeffler",
		OEMPartNumber:         "06L-121-111-H",
		AftermarketPartNumber: "538-0360-10",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.rep.CreateWorkLogEntry(ctx, proj.ID, 0, repairs.WorkLogInput{
		LoggedOn: "2026-10-14",
		Note:     "Flushed heater core with distilled water",
	}); err != nil {
		t.Fatal(err)
	}

	acc1, err := e.acc.Create(ctx, car.ID, accessories.Input{
		Name:         "Detachable Tow Bar",
		Manufacturer: "Westfalia",
		Model:        "A40V-Kit",
		PartNumber:   "321-850-600-001",
		InstalledOn:  "2026-09-15",
		Notes:        "Coded trailer module via VCDS",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.veh.PutSpecs(ctx, car.ID, vehicles.Specs{
		EngineOilViscosity:    "0W-20",
		EngineOilSpec:         "VW 508 00",
		TransmissionFluidSpec: "ZF Lifeguard 8",
		DifferentialFluidSpec: "Hypoid GL-5 75W-90",
		BrakeFluidSpec:        "DOT 4 LV",
		CoolantSpec:           "G12evo",
		Parts: &vehicles.PartsSpecs{
			OilFilterPartNumber: "04E-115-561-H",
			SparkPlugType:       "NGK-PZFR6R",
			TireSizeFront:       "225/40R18",
			TireSizeRear:        "225/40R18",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.veh.CreateSpecEntry(ctx, car.ID, "AGM Battery Spec", "Varta E39 70Ah"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.veh.PutSpecs(ctx, moto.ID, vehicles.Specs{
		Motorcycle: &vehicles.MotorcycleSpecs{
			FinalDrive:  strp("chain"),
			ChainSize:   "525VX3",
			ForkOilSpec: "Kayaba 01M",
		},
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name         string
		query        string
		wantKind     Kind
		wantID       int64
		wantField    string
		wantContains string
	}{
		// Vehicle
		{"vehicle make", "Volkswagen", KindVehicle, car.ID, "make", "Volkswagen"},
		{"vehicle model", "Golf GTI", KindVehicle, car.ID, "model", "Golf GTI"},
		{"vehicle chassis_code", "Mk7.5", KindVehicle, car.ID, "chassis_code", "Mk7.5"},
		{"vehicle engine_code", "DKTB", KindVehicle, car.ID, "engine_code", "DKTB"},
		{"vehicle vin", "WVWZZZAUZKW123456", KindVehicle, car.ID, "vin", "WVWZZZAUZKW123456"},
		{"vehicle license_plate", "HH-GTI-245", KindVehicle, car.ID, "license_plate", "HH-GTI-245"},
		{"vehicle combined display name", "Golf GTI Mk7.5", KindVehicle, car.ID, "vehicle", "Volkswagen Golf GTI Mk7.5 2019"},

		// Service
		{"service builtin category", "engine oil", KindService, sl1.ID, "category", "Engine oil"},
		{"service custom category", "Haldex Coupling", KindService, sl2.ID, "category", "Haldex Coupling Service"},
		{"service brand", "Liqui Moly", KindService, sl1.ID, "brand", "Liqui Moly"},
		{"service specification", "ACEA A3/B4", KindService, sl1.ID, "specification", "ACEA A3/B4"},
		{"service oem_part_number", "06L-115-562-B", KindService, sl1.ID, "oem_part_number", "06L-115-562-B"},
		{"service aftermarket_part_number", "HU-6013-Z", KindService, sl1.ID, "aftermarket_part_number", "HU-6013-Z"},
		{"service notes", "sump plug torque", KindService, sl1.ID, "notes", "sump plug torque"},

		// Project
		{"project title", "Thermostat Housing", KindProject, proj.ID, "title", "Thermostat Housing"},
		{"project symptom", "Slow cabin warmup", KindProject, proj.ID, "symptom", "Slow cabin warmup"},
		{"project root_cause", "Stuck open wax", KindProject, proj.ID, "root_cause", "Stuck open wax"},
		{"project procedure_notes", "Remove intake manifold", KindProject, proj.ID, "procedure_notes", "Remove intake manifold"},
		{"project special_tools", "Triple-square M10", KindProject, proj.ID, "special_tools", "Triple-square M10"},
		{"project fault_code", "P0128", KindProject, proj.ID, "fault_code", "P0128"},
		{"project tag", "cooling-system", KindProject, proj.ID, "tag", "cooling-system"},
		{"project part name", "Water pump gasket", KindProject, proj.ID, "part_name", "Water pump gasket"},
		{"project part brand", "INA-Schaeffler", KindProject, proj.ID, "part_brand", "INA-Schaeffler"},
		{"project part oem", "06L-121-111-H", KindProject, proj.ID, "oem_part_number", "06L-121-111-H"},
		{"project part aftermarket", "538-0360-10", KindProject, proj.ID, "aftermarket_part_number", "538-0360-10"},
		{"project work log", "distilled water", KindProject, proj.ID, "work_log", "distilled water"},

		// Accessory
		{"accessory name", "Detachable Tow Bar", KindAccessory, acc1.ID, "name", "Detachable Tow Bar"},
		{"accessory manufacturer", "Westfalia", KindAccessory, acc1.ID, "manufacturer", "Westfalia"},
		{"accessory model", "A40V-Kit", KindAccessory, acc1.ID, "model", "A40V-Kit"},
		{"accessory part_number", "321-850-600-001", KindAccessory, acc1.ID, "part_number", "321-850-600-001"},
		{"accessory notes", "trailer module via VCDS", KindAccessory, acc1.ID, "notes", "VCDS"},

		// Spec
		{"spec oil_filter_part_number", "04E-115-561-H", KindSpec, car.ID, "oil_filter_part_number", "04E-115-561-H"},
		{"spec engine_oil_spec", "VW 508 00", KindSpec, car.ID, "engine_oil_spec", "VW 508 00"},
		{"spec coolant_spec", "G12evo", KindSpec, car.ID, "coolant_spec", "G12evo"},
		{"spec brake_fluid_spec", "DOT 4 LV", KindSpec, car.ID, "brake_fluid_spec", "DOT 4 LV"},
		{"spec transmission_fluid_spec", "ZF Lifeguard 8", KindSpec, car.ID, "transmission_fluid_spec", "ZF Lifeguard 8"},
		{"spec differential_fluid_spec", "Hypoid GL-5 75W-90", KindSpec, car.ID, "differential_fluid_spec", "Hypoid GL-5 75W-90"},
		{"spec custom label", "AGM Battery Spec", KindSpec, car.ID, "custom_spec", "AGM Battery Spec"},
		{"spec custom value", "Varta E39 70Ah", KindSpec, car.ID, "custom_spec", "Varta E39 70Ah"},
		{"spec motorcycle fork_oil_spec", "Kayaba 01M", KindSpec, moto.ID, "fork_oil_spec", "Kayaba 01M"},
		{"spec motorcycle chain_size", "525VX3", KindSpec, moto.ID, "chain_size", "525VX3"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := e.svc.Search(ctx, Request{
				Raw:        tc.query,
				Visibility: fullVisibility,
			})
			if err != nil {
				t.Fatalf("Search(%q): %v", tc.query, err)
			}
			var found *Hit
			for i := range res.Items {
				if res.Items[i].Kind == tc.wantKind && res.Items[i].ID == tc.wantID {
					found = &res.Items[i]
					break
				}
			}
			if found == nil {
				t.Fatalf("Search(%q): missing hit (%s, %d) in %+v", tc.query, tc.wantKind, tc.wantID, res.Items)
			}
			if found.MatchedField != tc.wantField {
				t.Errorf("Search(%q): MatchedField = %q, want %q", tc.query, found.MatchedField, tc.wantField)
			}
			if !strings.Contains(found.Excerpt, tc.wantContains) {
				t.Errorf("Search(%q): Excerpt = %q, want substring %q", tc.query, found.Excerpt, tc.wantContains)
			}
		})
	}
}

func TestSearchPartNumberNormalization(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	v, err := e.veh.Create(ctx, vehicles.Profile{Make: "VW", Model: "Golf"}, 50000, 0)
	if err != nil {
		t.Fatal(err)
	}
	catID := findBuiltinCategoryID(t, e.sl, "brake_pads_rotors")

	dashedSL, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-01",
		OdometerKm:  50000,
		Items: []servicelog.ItemInput{
			{CategoryID: catID, OEMPartNumber: "1K0-698-151"},
		},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	compactAcc, err := e.acc.Create(ctx, v.ID, accessories.Input{
		Name:        "Brake Pad Kit",
		PartNumber:  "1K0698151",
		InstalledOn: "2026-10-02",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	queries := []string{
		"1K0 698 151",
		"1K0.698.151",
		"1K0698151",
		`"1K0 698 151"`,
		"1K0-698-151",
	}
	for _, q := range queries {
		res, err := e.svc.Search(ctx, Request{Raw: q, Visibility: fullVisibility})
		if err != nil {
			t.Fatalf("Search(%q): %v", q, err)
		}
		var sawSL, sawAcc bool
		for _, h := range res.Items {
			if h.Kind == KindService && h.ID == dashedSL.ID {
				sawSL = true
			}
			if h.Kind == KindAccessory && h.ID == compactAcc.ID {
				sawAcc = true
			}
		}
		if !sawSL || !sawAcc {
			t.Errorf("Search(%q): sawSL=%v sawAcc=%v, items=%+v", q, sawSL, sawAcc, res.Items)
		}
	}
}

func TestSearchQuerySemantics(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	v, err := e.veh.Create(ctx, vehicles.Profile{
		Make:       "Audi",
		Model:      "A4",
		EngineCode: "CJEB",
	}, 90000, 0)
	if err != nil {
		t.Fatal(err)
	}
	catID := findBuiltinCategoryID(t, e.sl, "coolant")
	oilCatID := findBuiltinCategoryID(t, e.sl, "engine_oil")

	// Matches "bleed coolant" (across fields), NOT `"coolant bleed"`.
	projCrossField, err := e.rep.Create(ctx, repairs.Input{
		VehicleID:      v.ID,
		Title:          "Bleed radiator circuit",
		ProcedureNotes: "Top up coolant reservoir",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Matches `"coolant bleed"` exact phrase AND `bleed coolant`.
	slExactPhrase, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-05",
		OdometerKm:  90000,
		Notes:       "Perform coolant bleed procedure at 90C",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Has "bleed the coolant" -> matches `bleed coolant`, must NOT match `"coolant bleed"`.
	slInterveningWord, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-06",
		OdometerKm:  90100,
		Notes:       "Bleed the coolant system thoroughly",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Has only one of the two words -> must not match `bleed coolant`.
	slOnlyBleed, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-07",
		OdometerKm:  90200,
		Notes:       "Bleed brake calipers",
		Items:       []servicelog.ItemInput{{CategoryID: oilCatID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Wildcard test records.
	slPctMatch, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-08",
		OdometerKm:  90300,
		Notes:       "Used 100% synthetic fluid",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	slPctDecoy, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-09",
		OdometerKm:  90400,
		Notes:       "Used 1000 ml bottle",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	slUnderscoreMatch, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-10",
		OdometerKm:  90500,
		Notes:       "Inspect oil_filter seal",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	slUnderscoreDecoy, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-11",
		OdometerKm:  90600,
		Notes:       "Inspect oilXfilter seal",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	hasID := func(hits []Hit, kind Kind, id int64) bool {
		for _, h := range hits {
			if h.Kind == kind && h.ID == id {
				return true
			}
		}
		return false
	}

	t.Run("multi-word AND across and within fields", func(t *testing.T) {
		res, err := e.svc.Search(ctx, Request{Raw: "bleed coolant", Visibility: fullVisibility})
		if err != nil {
			t.Fatal(err)
		}
		if !hasID(res.Items, KindProject, projCrossField.ID) {
			t.Error("expected cross-field project match")
		}
		if !hasID(res.Items, KindService, slExactPhrase.ID) {
			t.Error("expected exact phrase service log match")
		}
		if !hasID(res.Items, KindService, slInterveningWord.ID) {
			t.Error("expected intervening-word service log match")
		}
		if hasID(res.Items, KindService, slOnlyBleed.ID) {
			t.Error("unexpected match when only one word is present")
		}
	})

	t.Run("quoted phrase requires exact adjacent words", func(t *testing.T) {
		res, err := e.svc.Search(ctx, Request{Raw: `"coolant bleed"`, Visibility: fullVisibility})
		if err != nil {
			t.Fatal(err)
		}
		if !hasID(res.Items, KindService, slExactPhrase.ID) {
			t.Error("expected exact phrase match")
		}
		if hasID(res.Items, KindService, slInterveningWord.ID) {
			t.Error(`"coolant bleed" must not match "bleed the coolant"`)
		}
		if hasID(res.Items, KindProject, projCrossField.ID) {
			t.Error(`"coolant bleed" must not match across separate fields`)
		}
	})

	t.Run("case insensitivity", func(t *testing.T) {
		res, err := e.svc.Search(ctx, Request{Raw: "cjEB", Visibility: fullVisibility})
		if err != nil {
			t.Fatal(err)
		}
		if !hasID(res.Items, KindVehicle, v.ID) {
			t.Error("expected case-insensitive match on engine_code CJEB")
		}
	})

	t.Run("LIKE wildcards escaped", func(t *testing.T) {
		resPct, err := e.svc.Search(ctx, Request{Raw: "100%", Visibility: fullVisibility})
		if err != nil {
			t.Fatal(err)
		}
		if !hasID(resPct.Items, KindService, slPctMatch.ID) || hasID(resPct.Items, KindService, slPctDecoy.ID) {
			t.Errorf("100%% search got %+v", resPct.Items)
		}

		resUnder, err := e.svc.Search(ctx, Request{Raw: "oil_filter", Visibility: fullVisibility})
		if err != nil {
			t.Fatal(err)
		}
		if !hasID(resUnder.Items, KindService, slUnderscoreMatch.ID) || hasID(resUnder.Items, KindService, slUnderscoreDecoy.ID) {
			t.Errorf("oil_filter search got %+v", resUnder.Items)
		}
	})
}

func TestSearchRankingAndRecency(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	v, err := e.veh.Create(ctx, vehicles.Profile{Make: "BMW", Model: "330i"}, 110000, 0)
	if err != nil {
		t.Fatal(err)
	}
	catID := findBuiltinCategoryID(t, e.sl, "engine_oil")

	// Rank tiers for fault code "P0420":
	// Rank 3 (notes) created with newest date, Rank 2 (title) middle date, Rank 1 (exact fault code) oldest date,
	// so rank order overrides date order.
	projNotes, err := e.rep.Create(ctx, repairs.Input{
		VehicleID:      v.ID,
		Title:          "Exhaust inspection",
		ProcedureNotes: "Check freeze frame for P0420 code",
		StartedOn:      "2026-10-20",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	projTitle, err := e.rep.Create(ctx, repairs.Input{
		VehicleID: v.ID,
		Title:     "P0420 catalytic converter check",
		StartedOn: "2026-10-15",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	projExact, err := e.rep.Create(ctx, repairs.Input{
		VehicleID:  v.ID,
		Title:      "Bank 1 efficiency",
		FaultCodes: []string{"P0420"},
		StartedOn:  "2026-10-01",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	resFC, err := e.svc.Search(ctx, Request{Raw: "P0420", Visibility: fullVisibility})
	if err != nil {
		t.Fatal(err)
	}
	if len(resFC.Items) != 3 {
		t.Fatalf("P0420 hits = %d, want 3: %+v", len(resFC.Items), resFC.Items)
	}
	wantOrder := []int64{projExact.ID, projTitle.ID, projNotes.ID}
	for i, wantID := range wantOrder {
		if resFC.Items[i].ID != wantID {
			t.Errorf("P0420 rank[%d] ID = %d, want %d (all: %+v)", i, resFC.Items[i].ID, wantID, resFC.Items)
		}
	}

	// Rank tiers for part number "7H0-919-275":
	slNotes, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-22",
		OdometerKm:  110000,
		Notes:       "Ordered spare 7H0-919-275 sensor",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	accTitle, err := e.acc.Create(ctx, v.ID, accessories.Input{
		Name:        "PDC 7H0-919-275 harness",
		InstalledOn: "2026-10-10",
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	slExact, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-02",
		OdometerKm:  109000,
		Items:       []servicelog.ItemInput{{CategoryID: catID, OEMPartNumber: "7H0-919-275"}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	resPart, err := e.svc.Search(ctx, Request{Raw: "7H0 919 275", Visibility: fullVisibility})
	if err != nil {
		t.Fatal(err)
	}
	if len(resPart.Items) != 3 {
		t.Fatalf("part hits = %d, want 3: %+v", len(resPart.Items), resPart.Items)
	}
	if resPart.Items[0].Kind != KindService || resPart.Items[0].ID != slExact.ID {
		t.Errorf("rank 0 = %+v, want service %d", resPart.Items[0], slExact.ID)
	}
	if resPart.Items[1].Kind != KindAccessory || resPart.Items[1].ID != accTitle.ID {
		t.Errorf("rank 1 = %+v, want accessory %d", resPart.Items[1], accTitle.ID)
	}
	if resPart.Items[2].Kind != KindService || resPart.Items[2].ID != slNotes.ID {
		t.Errorf("rank 2 = %+v, want service %d", resPart.Items[2], slNotes.ID)
	}

	// Within the same rank tier, newer record comes first.
	slOlder, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-08-01",
		OdometerKm:  105000,
		Notes:       "recencytiercheck earlier",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	slNewer, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-25",
		OdometerKm:  111000,
		Notes:       "recencytiercheck later",
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0)
	if err != nil {
		t.Fatal(err)
	}

	resRecency, err := e.svc.Search(ctx, Request{Raw: "recencytiercheck", Visibility: fullVisibility})
	if err != nil {
		t.Fatal(err)
	}
	if len(resRecency.Items) != 2 || resRecency.Items[0].ID != slNewer.ID || resRecency.Items[1].ID != slOlder.ID {
		t.Fatalf("recency order = %+v, want [%d, %d]", resRecency.Items, slNewer.ID, slOlder.ID)
	}
}

func TestSearchExcerptTrimming(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	v, err := e.veh.Create(ctx, vehicles.Profile{Make: "Volvo", Model: "V70"}, 200000, 0)
	if err != nil {
		t.Fatal(err)
	}
	catID := findBuiltinCategoryID(t, e.sl, "engine_oil")

	longNote := strings.Repeat("routine ", 25) + "uniquetargetterm " + strings.Repeat("tail ", 25)
	if utf8.RuneCountInString(longNote) <= 250 {
		t.Fatalf("test note too short: %d", utf8.RuneCountInString(longNote))
	}
	if _, _, err := e.sl.Create(ctx, servicelog.Input{
		VehicleID:   v.ID,
		ServiceDate: "2026-10-10",
		OdometerKm:  200000,
		Notes:       longNote,
		Items:       []servicelog.ItemInput{{CategoryID: catID}},
	}, 0); err != nil {
		t.Fatal(err)
	}

	res, err := e.svc.Search(ctx, Request{Raw: "uniquetargetterm", Visibility: fullVisibility})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 {
		t.Fatalf("hits = %d, want 1", len(res.Items))
	}
	ex := res.Items[0].Excerpt
	if n := utf8.RuneCountInString(ex); n > maxExcerptRunes {
		t.Errorf("excerpt rune count = %d, want <= %d: %q", n, maxExcerptRunes, ex)
	}
	if !strings.Contains(ex, "uniquetargetterm") {
		t.Errorf("excerpt %q missing matched term", ex)
	}
}

func TestSearchLimitAndTruncated(t *testing.T) {
	e := newSearchTestEnv(t)
	ctx := context.Background()

	v, err := e.veh.Create(ctx, vehicles.Profile{Make: "Skoda", Model: "Octavia"}, 60000, 0)
	if err != nil {
		t.Fatal(err)
	}
	catID := findBuiltinCategoryID(t, e.sl, "engine_oil")

	for i := range 4 {
		if _, _, err := e.sl.Create(ctx, servicelog.Input{
			VehicleID:   v.ID,
			ServiceDate: fmt.Sprintf("2026-10-%02d", 10+i),
			OdometerKm:  60000 + int64(i*100),
			Notes:       fmt.Sprintf("limitmarker service %d", i),
			Items:       []servicelog.ItemInput{{CategoryID: catID}},
		}, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := e.rep.Create(ctx, repairs.Input{
			VehicleID: v.ID,
			Title:     fmt.Sprintf("limitmarker repair %d", i),
			StartedOn: fmt.Sprintf("2026-10-%02d", 10+i),
		}, 0); err != nil {
			t.Fatal(err)
		}
	}

	capped, err := e.svc.Search(ctx, Request{
		Raw:        "limitmarker",
		Limit:      2,
		Visibility: fullVisibility,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !capped.Truncated {
		t.Error("expected Truncated=true when hits exceed per-kind limit")
	}
	if len(capped.Items) != 4 {
		t.Errorf("len(Items) = %d, want 4 (2 service + 2 project)", len(capped.Items))
	}

	uncapped, err := e.svc.Search(ctx, Request{
		Raw:        "limitmarker",
		Limit:      4,
		Visibility: fullVisibility,
	})
	if err != nil {
		t.Fatal(err)
	}
	if uncapped.Truncated {
		t.Error("expected Truncated=false when hits fit within per-kind limit")
	}
	if len(uncapped.Items) != 8 {
		t.Errorf("len(Items) = %d, want 8", len(uncapped.Items))
	}
}

func BenchmarkSearchLargeGarage(b *testing.B) {
	d := testutil.NewDB(b)
	ctx := context.Background()
	now := "2026-10-30T12:00:00Z"

	cats, err := store.New(d.Reader).ListCategories(ctx, store.ListCategoriesParams{IncludeArchived: 0})
	if err != nil {
		b.Fatal(err)
	}
	catIDs := []int64{cats[0].ID, cats[1].ID}

	err = d.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		vehicleIDs := make([]int64, 20)
		for i := range 20 {
			v, err := q.CreateVehicle(ctx, store.CreateVehicleParams{
				Make:              fmt.Sprintf("Make%02d", i),
				Model:             fmt.Sprintf("Model%02d", i),
				ChassisCode:       fmt.Sprintf("CH%02d", i),
				ModelYear:         sql.NullInt64{Int64: 2015 + int64(i%10), Valid: true},
				EngineCode:        fmt.Sprintf("ENG%02d", i),
				Vin:               sql.NullString{String: fmt.Sprintf("WVWZZZ1KZAW%06d", i), Valid: true},
				LicensePlate:      sql.NullString{String: fmt.Sprintf("T-%04d", i), Valid: true},
				OdometerUnit:      "km",
				HasOdometer:       1,
				CurrentOdometerKm: 100000,
				VehicleType:       "car",
				CreatedAt:         now,
				UpdatedAt:         now,
			})
			if err != nil {
				return err
			}
			vehicleIDs[i] = v.ID

			if err := q.CreateVehicleSpecs(ctx, store.CreateVehicleSpecsParams{
				VehicleID: v.ID,
				UpdatedAt: now,
			}); err != nil {
				return err
			}
			oilFilter := fmt.Sprintf("OF-%04d", i)
			if i == 3 {
				oilFilter = "1K0-698-151"
			}
			if _, err := q.UpdateVehicleSpecs(ctx, store.UpdateVehicleSpecsParams{
				EngineOilViscosity:    "5W-30",
				EngineOilSpec:         "VW 504 00",
				TransmissionFluidSpec: "ATF Dexron VI",
				BrakeFluidSpec:        "DOT 4",
				CoolantSpec:           "G12evo",
				SpecsMeta:             "{}",
				UpdatedAt:             now,
				VehicleID:             v.ID,
			}); err != nil {
				return err
			}
			if _, err := q.UpdatePartsSpecs(ctx, store.UpdatePartsSpecsParams{
				TireSizeFront:       "225/45R17",
				TireSizeRear:        "225/45R17",
				SparkPlugType:       "NGK BKR6E",
				OilFilterPartNumber: oilFilter,
				VehicleID:           v.ID,
			}); err != nil {
				return err
			}
			for s := range 5 {
				if _, err := q.CreateSpecEntry(ctx, store.CreateSpecEntryParams{
					VehicleID: v.ID,
					Label:     fmt.Sprintf("Torque spec %d", s),
					Value:     fmt.Sprintf("%d Nm", 20+s*10),
					SortOrder: int64(s + 1),
					CreatedAt: now,
					UpdatedAt: now,
				}); err != nil {
					return err
				}
			}
		}

		// 2,800 service logs with 2 items each.
		for i := range 2800 {
			vid := vehicleIDs[i%len(vehicleIDs)]
			notes := fmt.Sprintf("Routine maintenance interval %d inspected belts and hoses", i)
			oem := fmt.Sprintf("OEM-%06d", i)
			if i == 420 || i == 1420 || i == 2420 {
				notes = "Performed full coolant bleed and pressure tested expansion tank"
			}
			if i == 777 || i == 1777 {
				oem = "1K0-698-151"
			}
			sl, err := q.CreateServiceLog(ctx, store.CreateServiceLogParams{
				VehicleID:        vid,
				ServiceDate:      fmt.Sprintf("2025-%02d-%02d", (i%12)+1, (i%28)+1),
				OdometerKm:       10000 + int64(i*10),
				OdometerRecorded: 1,
				Notes:            notes,
				CreatedAt:        now,
				UpdatedAt:        now,
			})
			if err != nil {
				return err
			}
			for k := range 2 {
				partNum := oem
				if k == 1 {
					partNum = fmt.Sprintf("ALT-%06d", i)
				}
				if err := q.InsertServiceLogItem(ctx, store.InsertServiceLogItemParams{
					ServiceLogID:          sl.ID,
					CategoryID:            catIDs[k],
					Brand:                 "Bosch",
					Specification:         "Standard OEM replacement",
					OemPartNumber:         partNum,
					AftermarketPartNumber: fmt.Sprintf("AM-%06d-%d", i, k),
					CostType:              "parts",
					SortOrder:             int64(k),
				}); err != nil {
					return err
				}
			}
		}

		// 1,700 repair projects with parts, fault codes, and work logs.
		for i := range 1700 {
			vid := vehicleIDs[i%len(vehicleIDs)]
			proc := fmt.Sprintf("Disassembled housing %d and torqued fasteners to spec", i)
			faultCode := fmt.Sprintf("P%04d", 1000+(i%8999))
			if i == 250 || i == 1250 {
				faultCode = "P0420"
			}
			if i == 500 || i == 1500 {
				proc = "Need to bleed radiator circuit and top up coolant level"
			}
			rl, err := q.CreateRepair(ctx, store.CreateRepairParams{
				VehicleID:      vid,
				Title:          fmt.Sprintf("Repair project %d", i),
				Status:         "planned",
				Symptom:        "Intermittent rattle under load",
				RootCause:      "Worn bushing",
				ProcedureNotes: proc,
				SpecialTools:   "Torque wrench",
				StartedOn:      sql.NullString{String: fmt.Sprintf("2025-%02d-%02d", (i%12)+1, (i%28)+1), Valid: true},
				CreatedAt:      now,
				UpdatedAt:      now,
			})
			if err != nil {
				return err
			}
			if err := q.InsertFaultCode(ctx, store.InsertFaultCodeParams{
				RepairLogID: rl.ID,
				Code:        faultCode,
			}); err != nil {
				return err
			}
			partNum := fmt.Sprintf("RP-%06d", i)
			if i == 999 {
				partNum = "1K0698151"
			}
			if _, err := q.CreatePart(ctx, store.CreatePartParams{
				RepairLogID:           rl.ID,
				Name:                  fmt.Sprintf("Replacement part %d", i),
				OemPartNumber:         partNum,
				AftermarketBrand:      "Lemforder",
				AftermarketPartNumber: fmt.Sprintf("LMI-%06d", i),
				Quantity:              1,
				CostType:              "parts",
				Status:                "needed",
			}); err != nil {
				return err
			}
			if _, err := q.CreateWorkLogEntry(ctx, store.CreateWorkLogEntryParams{
				RepairLogID: rl.ID,
				LoggedOn:    "2025-06-15",
				Note:        fmt.Sprintf("Session %d: cleaned mating surfaces", i),
				CreatedAt:   now,
				UpdatedAt:   now,
			}); err != nil {
				return err
			}
		}

		// 500 accessories.
		for i := range 500 {
			vid := vehicleIDs[i%len(vehicleIDs)]
			if _, err := q.CreateAccessory(ctx, store.CreateAccessoryParams{
				VehicleID:    vid,
				Name:         fmt.Sprintf("Accessory %d", i),
				Manufacturer: "Thule",
				Model:        fmt.Sprintf("MOD-%04d", i),
				PartNumber:   fmt.Sprintf("TH-%04d", i),
				InstalledOn:  fmt.Sprintf("2025-%02d-%02d", (i%12)+1, (i%28)+1),
				Notes:        fmt.Sprintf("Fitted accessory %d with stainless hardware", i),
				CreatedAt:    now,
				UpdatedAt:    now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}

	svc := New(store.New(d.Reader))
	queries := []struct {
		name string
		raw  string
	}{
		{"part_number", "1K0 698 151"},
		{"fault_code", "P0420"},
		{"multi_word_note", "bleed coolant"},
	}

	b.ResetTimer()
	for _, tc := range queries {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				res, err := svc.Search(ctx, Request{
					Raw:        tc.raw,
					Visibility: fullVisibility,
				})
				if err != nil {
					b.Fatal(err)
				}
				if len(res.Items) == 0 {
					b.Fatalf("query %q returned 0 hits", tc.raw)
				}
			}
		})
	}
}
