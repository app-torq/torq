package reports

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/pdf"
)

func p[T any](v T) *T { return &v }

var generated = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// sampleHistory is a car with every kind of entry; costs and notes included.
func sampleHistory() History {
	return History{
		Vehicle: HistoryVehicle{VehicleType: "car", Make: "BMW", Model: "320d Touring", ChassisCode: "F31", ModelYear: p(int64(2016)),
			EngineCode: "B47D20", VIN: p("WBA8K310X0K123456"), LicensePlate: p("M-TQ 320"), CurrentOdometerKm: 215000,
			HSN: p("0005"), TSN: p("CBK"), DisplacementCC: p(int64(1995)), PowerW: p(int64(140000)), FuelType: p("diesel"),
			OdometerUnit: "km", HasOdometer: true, HourMeters: []HistoryHourMeter{}},
		Specs: map[string]any{"engine_oil_viscosity": "5W-30", "engine_oil_spec": "BMW LL-04", "engine_oil_capacity_ml": p(int64(5200)),
			"wheel_lug_torque_nm": p(140.0)},
		Entries: []HistoryEntry{{Label: "Spark plugs", Value: "none (diesel)"}},
		Services: []HistoryService{{Date: "2026-10-02", OdometerKm: 214500, OdometerRecorded: true, Notes: "Drain plug washer replaced",
			TotalCents: p(int64(18950)), Items: []HistoryServiceItem{{Category: "Engine Oil & Filter", Brand: "Castrol", Specification: "5W-30",
				QuantityMl: p(int64(5200)), QuantityUnit: p("L"), OEMPartNumber: "11428575211", CostCents: p(int64(8950))}},
			Attachments: []HistoryAttachment{{OriginalName: "invoice-2026-10.pdf"}}}},
		Repairs: []HistoryRepair{{Title: "Glow plug 3 replaced", CompletedOn: "2026-06-12", OdometerKm: 208000, OdometerRecorded: true,
			Symptom: "Rough start below 0 °C", RootCause: "Glow plug 3 open circuit", Procedure: "Removed intake manifold cover",
			FaultCodes: []string{"P0673"}, TorqueSpecs: []HistoryTorque{{Label: "Glow plug", ValueNm: 12}},
			Parts:      []HistoryPart{{Name: "Glow plug", OEMPartNumber: "12238591328", Quantity: 1, UnitCostCents: p(int64(2490))}},
			PartsTotal: p(int64(2490)), Attachments: []HistoryAttachment{}}},
		Accessories: []HistoryAccessory{{Name: "Tow bar", Manufacturer: "Westfalia", Model: "305", InstalledOn: "2025-04-01",
			InstalledOdometerKm: p(int64(180000)), TotalCents: p(int64(89000)), WarrantyUntil: p("2027-04-01"), Attachments: []HistoryAttachment{}}},
		TyreSets: []HistoryTyreSet{{Name: "Summer 18", Season: "summer", Brand: "Michelin", Model: "Pilot Sport 5",
			SizeFront: "225/40 R18", DotFront: "1225", WheelDetails: "Style 791M", StorageLocation: "Garage rack",
			PurchaseDate: p("2026-03-10"), PurchaseCostCents: p(int64(120000)), TotalCents: p(int64(120000)), Mounted: true, DistanceKm: p(int64(4500)),
			LatestTread: &HistoryTyreTread{MeasuredOn: "2026-10-01", FrontLeftMM: p(6.5), FrontRightMM: p(6.4)},
			Notes:       "Balanced at shop"}},
		TyreSwaps: []HistoryTyreSwap{{MountedSetName: "Summer 18", UnmountedSetName: "Winter 17", SwappedOn: "2026-04-01",
			OdometerKm: p(int64(210500)), Notes: "Torqued to 140 Nm"}},
	}
}

var en = i18n.Locale{Lang: "en", DateFormat: "YYYY-MM-DD", NumberFormat: "point", CurrencyCode: "EUR"}

func input(h History) PDFInput {
	return PDFInput{History: h, Locale: en, Brand: "Garage Müller", Contact: []string{"Hauptstr. 1\n80331 München", "+49 89 123"},
		Generated: generated, ShowServices: true, ShowRepairs: true, ShowVIN: true, ShowPlate: true}
}

func TestLayoutShowsHistory(t *testing.T) {
	text := Layout(input(sampleHistory())).Text()
	for _, want := range []string{
		"Garage Müller · Vehicle history report", "BMW 320d Touring", "Generated 2026-11-30",
		"1,995 cm³", "140 kW (190 PS)", "Diesel", "0005 / CBK", "WBA8K310X0K123456", "M-TQ 320", "215,000 km",
		"Engine oil: 5W-30 · BMW LL-04 · 5.2 L", "Wheel lug torque: 140 Nm", "Spark plugs: none (diesel)",
		"2026-10-02 · 214,500 km", "€189.50", "Engine Oil & Filter · Castrol · 5W-30 · 5.2 L · 11428575211 — €89.50",
		"Drain plug washer replaced", "Attachments: invoice-2026-10.pdf",
		"2026-06-12 · 208,000 km · Glow plug 3 replaced", "P0673", "Rough start below 0 °C", "Glow plug 12 Nm",
		"1 × Glow plug 12238591328 — €24.90", "Removed intake manifold cover",
		"Tow bar · Westfalia 305", "Fitted 2025-04-01 · 180,000 km · Warranty until 2027-04-01", "€890.00",
		"Tyre and wheel sets", "Summer 18 · Michelin Pilot Sport 5 · Summer · Mounted",
		"Size: 225/40 R18", "DOT 1225", "Distance: 4,500 km",
		"Tread depth (2026-10-01): FL 6.5 mm · FR 6.4 mm", "€1,200.00", "Balanced at shop",
		"Tyre swaps", "2026-04-01 · 210,500 km", "Mounted: Summer 18 · Unmounted: Winter 17", "Torqued to 140 Nm",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
}

// TestLayoutTyreStorage shows the storage location only while a set is in
// storage: a mounted set is on the vehicle (#213).
func TestLayoutTyreStorage(t *testing.T) {
	h := sampleHistory()
	if text := Layout(input(h)).Text(); strings.Contains(text, "Storage:") || strings.Contains(text, "Garage rack") {
		t.Error("mounted set shows its storage location")
	}
	h.TyreSets[0].Mounted = false
	if text := Layout(input(h)).Text(); !strings.Contains(text, "Storage: Garage rack") {
		t.Error("stored set misses its storage location")
	}
}

// TestLayoutTyreAxle names the axle of a set or swap on one axle only (#214).
func TestLayoutTyreAxle(t *testing.T) {
	h := sampleHistory()
	front, rear := "front", "rear"
	h.TyreSets[0].MountedAxle = &front
	h.TyreSwaps[0].Axle = rear
	text := Layout(input(h)).Text()
	for _, want := range []string{"Summer · Mounted (front axle)", "Mounted: Summer 18 (rear axle) · Unmounted: Winter 17 (rear axle)"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	all := "all"
	h.TyreSets[0].MountedAxle = &all
	h.TyreSwaps[0].Axle = all
	text = Layout(input(h)).Text()
	if strings.Contains(text, "axle)") || !strings.Contains(text, "Mounted: Summer 18 · Unmounted: Winter 17") {
		t.Error("a set or swap on both axles names an axle")
	}
}

// TestLayoutRespectsVisibility covers what the reader's role or options leave
// out (SC-004): History arrives filtered, and the Show flags drop sections.
func TestLayoutRespectsVisibility(t *testing.T) {
	h := sampleHistory()
	// What History returns without costs, notes, attachments and accessories.
	h.Services[0].TotalCents, h.Services[0].Items[0].CostCents, h.Services[0].Notes = nil, nil, ""
	h.Services[0].Attachments = []HistoryAttachment{}
	h.Repairs[0].PartsTotal, h.Repairs[0].Parts[0].UnitCostCents, h.Repairs[0].Procedure = nil, nil, ""
	h.Accessories = []HistoryAccessory{}
	h.TyreSets = nil
	h.TyreSwaps = nil
	in := input(h)
	in.ShowVIN, in.ShowPlate, in.ShowRepairs = false, false, false
	text := Layout(in).Text()
	for _, gone := range []string{"€", "Drain plug", "invoice-2026-10.pdf", "WBA8K310X0K123456", "M-TQ 320", "VIN", "License plate",
		"Completed repairs", "Glow plug", "P0673", "Tow bar", "Accessories", "Tyre and wheel sets", "Summer 18", "Tyre swaps"} {
		if strings.Contains(text, gone) {
			t.Errorf("shows %q", gone)
		}
	}
	in.ShowServices = false
	if text := Layout(in).Text(); strings.Contains(text, "Service history") || strings.Contains(text, "Castrol") {
		t.Error("service logbook shown")
	}
}

func TestLayoutGermanUSUnits(t *testing.T) {
	h := sampleHistory()
	h.Vehicle.OdometerUnit = "mi"
	in := input(h)
	in.Locale = i18n.Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma", CurrencyCode: "USD",
		Units: i18n.Units{Volume: "qt", Torque: "lbft", Pressure: "psi", Displacement: "l", Power: "hp"}}
	text := Layout(in).Text()
	for _, want := range []string{"Fahrzeughistorie", "Erstellt am 30.11.2026", "Hubraum", "2 L", "188 hp (140 kW)",
		"133.595 mi", "02.10.2026 · 133.284 mi", "5,49 qt", "103,3 lb-ft", "189,50 $", "Wartungshistorie", "FIN", "Kennzeichen"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "Vehicle") {
		t.Error("English label in German document")
	}
}

func TestLayoutMotorcycleAndHours(t *testing.T) {
	h := sampleHistory()
	h.Vehicle.VehicleType = "motorcycle"
	h.Specs["final_drive"] = p("chain")
	h.Specs["sprocket_front_teeth"] = p(int64(15))
	h.Specs["sprocket_rear_teeth"] = p(int64(45))
	h.Specs["chain_links"] = p(int64(112))
	text := Layout(input(h)).Text()
	if strings.Contains(text, "Wheel lug torque") {
		t.Error("lug torque on a motorcycle")
	}
	for _, want := range []string{"Motorcycle", "Final drive: Chain", "Sprockets (front / rear): 15 / 45", "Chain: 112 links"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}

	// A van is labelled as one and keeps the car's lug torque.
	h = sampleHistory()
	h.Vehicle.VehicleType = "van"
	h.Specs["final_drive"] = p("chain")
	text = Layout(input(h)).Text()
	if !strings.Contains(text, "Vehicle type\nVan\n") || !strings.Contains(text, "Wheel lug torque") || strings.Contains(text, "Final drive") {
		t.Errorf("van profile:\n%s", text)
	}

	h = sampleHistory()
	h.Vehicle.HasOdometer = false
	h.Vehicle.HourMeters = []HistoryHourMeter{{ID: 1, Name: "Engine", CurrentHours: 1250.4}}
	h.Services[0].OdometerRecorded = false
	h.Services[0].MeterReadings = []HistoryReading{{HourMeterID: 1, Hours: 1200}}
	text = Layout(input(h)).Text()
	if strings.Contains(text, "Current odometer") || strings.Contains(text, "214,500") {
		t.Error("distances on an hours-only vehicle")
	}
	if !strings.Contains(text, "1,250.4 h") || !strings.Contains(text, "2026-10-02 · 1,200 h") {
		t.Error("hours missing")
	}
}

// TestLayoutPartsSuspensionAndPlan covers #28: parts lines for every
// vehicle (spark plugs not for diesel), suspension for motorcycles, small
// lengths in the reader's unit and the service plan section.
func TestLayoutPartsSuspensionAndPlan(t *testing.T) {
	h := sampleHistory()
	h.Vehicle.VehicleType = "motorcycle"
	h.Vehicle.FuelType = p("petrol")
	for k, v := range map[string]any{
		"tire_size_front": "120/70 ZR17 58W", "tire_size_rear": "180/55 ZR17 73W", "spark_plug_type": "NGK LMAR8A-9",
		"spark_plug_gap_min_mm": p(0.8), "spark_plug_gap_max_mm": p(0.9), "spark_plug_count": p(int64(2)),
		"oil_filter_part_number": "5GH-13440-61", "preload_front": "5 turns in", "preload_rear": "position 4",
		"compression_front_clicks": p(int64(12)), "rebound_rear_clicks": p(int64(8)), "sag_front_mm": p(35.0), "sag_rear_mm": p(30.0),
		"valve_clearance_intake_min_mm": p(0.10), "valve_clearance_intake_max_mm": p(0.15),
	} {
		h.Specs[k] = v
	}
	h.ServicePlan = []HistoryPlanItem{
		{CategoryName: "Engine Oil & Filter", IntervalKm: p(int64(10000)), IntervalMonths: p(int64(12)), Note: "with filter"},
		{CategoryName: "Brake Fluid", IntervalMonths: p(int64(1))},
	}
	text := Layout(input(h)).Text()
	for _, want := range []string{
		"Tire sizes (front / rear): 120/70 ZR17 58W / 180/55 ZR17 73W",
		"Spark plugs: NGK LMAR8A-9 · gap 0.80–0.90 mm · 2 plugs", "Oil filter: 5GH-13440-61",
		"Spring preload (front / rear): 5 turns in / position 4",
		"Compression damping (front / rear): 12 / — clicks out", "Rebound damping (front / rear): — / 8 clicks out",
		"Sag (front / rear): 35 mm / 30 mm", "Intake: 0.10–0.15 mm",
		"Service plan", "Engine Oil & Filter: every 10,000 km / 12 months — with filter", "Brake Fluid: every 1 month",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}

	// Inches; a diesel car shows no spark plugs and no suspension.
	in := input(h)
	in.Locale.Units.Length = "in"
	text = Layout(in).Text()
	for _, want := range []string{"gap 0.031–0.035 in", "Intake: 0.004–0.006 in", "Sag (front / rear): 1.38 in / 1.18 in"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	h.Vehicle.VehicleType, h.Vehicle.FuelType = "car", p("diesel")
	text = Layout(input(h)).Text()
	if strings.Contains(text, "NGK") || strings.Contains(text, "Sag") || !strings.Contains(text, "Tire sizes") {
		t.Errorf("diesel car:\n%s", text)
	}
}

func TestLayoutEmpty(t *testing.T) {
	h := History{Vehicle: HistoryVehicle{Make: "Fiat", Model: "Panda", OdometerUnit: "km", HasOdometer: true}, Specs: map[string]any{}}
	in := input(h)
	in.Brand = ""
	text := Layout(in).Text()
	for _, want := range []string{"torq · Vehicle history report", "No service entries.", "No completed repairs."} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	b, err := RenderPDF(in)
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.CheckStructure(b, 1); err != nil {
		t.Fatal(err)
	}
}

func logoPNG(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for y := range h {
		for x := range w {
			// Noise compresses badly, so the file is as big as a real photo logo.
			img.Set(x, y, color.NRGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(x), uint8(128 + r.IntN(128))})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// bigHistory has 200 service entries and 50 repairs with long notes.
func bigHistory() History {
	h := sampleHistory()
	base := h.Services[0]
	h.Services = nil
	for i := range 200 {
		s := base
		s.Date = fmt.Sprintf("20%02d-%02d-01", 6+i/12, 1+i%12)
		s.Notes = strings.Repeat("Checked brakes, tyres and lights; topped up coolant. ", 1+i%4)
		h.Services = append(h.Services, s)
	}
	r := h.Repairs[0]
	h.Repairs = nil
	for range 50 {
		h.Repairs = append(h.Repairs, r)
	}
	return h
}

func TestRenderPDF(t *testing.T) {
	in := input(bigHistory())
	logo, err := pdf.NewImage(logoPNG(t, 1800, 600))
	if err != nil {
		t.Fatal(err)
	}
	in.Logo = logo
	start := time.Now()
	b, err := RenderPDF(in)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes in %v", len(b), time.Since(start))
	if len(b) > 1<<20 {
		t.Errorf("PDF is %d bytes, want < 1 MB (SC-003)", len(b))
	}
	n := bytes.Count(b, []byte("/Type /Page "))
	if n < 10 {
		t.Errorf("only %d pages", n)
	}
	if err := pdf.CheckStructure(b, n); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("TORQ_PDF_SAMPLE"); out != "" {
		small := input(sampleHistory())
		small.Logo = logo
		s, _ := RenderPDF(small)
		_ = os.WriteFile(out, s, 0o644)
		_ = os.WriteFile(strings.TrimSuffix(out, ".pdf")+"-big.pdf", b, 0o644)
	}
}

// TestRenderPDFWithPhoto draws the vehicle photo beside the title (#153); the
// photo changes nothing in the text.
func TestRenderPDFWithPhoto(t *testing.T) {
	in := input(sampleHistory())
	logo, err := pdf.NewImage(logoPNG(t, 1800, 600))
	if err != nil {
		t.Fatal(err)
	}
	photo, err := pdf.NewPhoto(logoPNG(t, 1200, 900))
	if err != nil {
		t.Fatal(err)
	}
	if photo.Width != 800 || photo.Height != 600 {
		t.Errorf("photo %d×%d, want 800×600", photo.Width, photo.Height)
	}
	without := Layout(in).Text()
	in.Logo, in.Photo = logo, photo
	if Layout(in).Text() != without {
		t.Error("photo changed the layout text")
	}
	b, err := RenderPDF(in)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(b, []byte("/Subtype /Image")); n < 3 { // logo with mask, photo
		t.Errorf("%d images, want logo, its mask and the photo", n)
	}
	if err := pdf.CheckStructure(b, bytes.Count(b, []byte("/Type /Page "))); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkPDF(b *testing.B) {
	in := input(bigHistory())
	logo, _ := pdf.NewImage(logoPNG(b, 1800, 600))
	in.Logo = logo
	for b.Loop() {
		if _, err := RenderPDF(in); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLayoutAndRenderWorkLog(t *testing.T) {
	h := sampleHistory()
	h.Repairs[0].TotalMinutes = 150
	h.Repairs[0].WorkLog = []HistoryWorkLogEntry{
		{LoggedOn: "2026-06-10", DurationMinutes: p(int64(90)), Note: "Removed intake manifold"},
		{LoggedOn: "2026-06-11", DurationMinutes: nil, Note: "Soaked seized glow plug overnight"},
		{LoggedOn: "2026-06-12", DurationMinutes: p(int64(60)), Note: "Installed new plug and torqued"},
	}

	// English with notes present.
	enIn := input(h)
	enText := Layout(enIn).Text()
	for _, want := range []string{
		"Time logged", "2 h 30 min", "Work log",
		"2026-06-10 (1 h 30 min): Removed intake manifold",
		"2026-06-11: Soaked seized glow plug overnight",
		"2026-06-12 (1 h): Installed new plug and torqued",
	} {
		if !strings.Contains(enText, want) {
			t.Errorf("EN layout missing %q in:\n%s", want, enText)
		}
	}
	enBytes, err := RenderPDF(enIn)
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.CheckStructure(enBytes, bytes.Count(enBytes, []byte("/Type /Page "))); err != nil {
		t.Fatal(err)
	}
	enPDFText, err := pdf.ExtractText(enBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(enPDFText, "Time logged:") || !strings.Contains(enPDFText, "2 h 30 min") || !strings.Contains(enPDFText, "Work log:") || !strings.Contains(enPDFText, "Removed intake manifold") {
		t.Errorf("EN rendered PDF missing work log content:\n%s", enPDFText)
	}

	// German with notes present.
	deIn := input(h)
	deIn.Locale = i18n.Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma", CurrencyCode: "EUR"}
	deText := Layout(deIn).Text()
	for _, want := range []string{
		"Arbeitszeit", "2 h 30 min", "Arbeitsprotokoll",
		"10.06.2026 (1 h 30 min): Removed intake manifold",
		"11.06.2026: Soaked seized glow plug overnight",
		"12.06.2026 (1 h): Installed new plug and torqued",
	} {
		if !strings.Contains(deText, want) {
			t.Errorf("DE layout missing %q in:\n%s", want, deText)
		}
	}
	deBytes, err := RenderPDF(deIn)
	if err != nil {
		t.Fatal(err)
	}
	if err := pdf.CheckStructure(deBytes, bytes.Count(deBytes, []byte("/Type /Page "))); err != nil {
		t.Fatal(err)
	}
	dePDFText, err := pdf.ExtractText(deBytes)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dePDFText, "Arbeitszeit:") || !strings.Contains(dePDFText, "2 h 30 min") || !strings.Contains(dePDFText, "Arbeitsprotokoll:") || !strings.Contains(dePDFText, "10.06.2026 (1 h 30 min): Removed intake manifold") {
		t.Errorf("DE rendered PDF missing work log content:\n%s", dePDFText)
	}

	// Hidden notes: notes stripped, dates and durations kept, no trailing colons.
	for i := range h.Repairs[0].WorkLog {
		h.Repairs[0].WorkLog[i].Note = ""
	}
	h.Repairs[0].Procedure = ""
	hiddenBytes, err := RenderPDF(input(h))
	if err != nil {
		t.Fatal(err)
	}
	hiddenText, err := pdf.ExtractText(hiddenBytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Time logged:", "2 h 30 min", "Work log:", "2026-06-10 (1 h 30 min)", "2026-06-11", "2026-06-12 (1 h)"} {
		if !strings.Contains(hiddenText, want) {
			t.Errorf("hidden-notes PDF missing %q:\n%s", want, hiddenText)
		}
	}
	for _, gone := range []string{"Removed intake", "Soaked seized", "Installed new plug", "2026-06-10 (1 h 30 min):", "2026-06-11:", "2026-06-12 (1 h):"} {
		if strings.Contains(hiddenText, gone) {
			t.Errorf("hidden-notes PDF shows %q:\n%s", gone, hiddenText)
		}
	}
}

func TestLayoutServiceItemAxle(t *testing.T) {
	h := sampleHistory()
	h.Services = []HistoryService{{
		Date: "2026-10-10", OdometerKm: 215500, OdometerRecorded: true,
		Items: []HistoryServiceItem{
			{Category: "Tires", Brand: "Michelin", Specification: "225/40 R18", Axle: p("front")},
			{Category: "Tires", Brand: "Michelin", Specification: "255/35 R18", Axle: p("rear")},
			{Category: "Brake Pads/Rotors", Brand: "ATE", Axle: p("both")},
			{Category: "Engine Oil & Filter", Brand: "Castrol"},
		},
	}}
	enText := Layout(input(h)).Text()
	for _, want := range []string{
		"Tires (Front) · Michelin · 225/40 R18",
		"Tires (Rear) · Michelin · 255/35 R18",
		"Brake Pads/Rotors (Front & rear) · ATE",
		"Engine Oil & Filter · Castrol",
	} {
		if !strings.Contains(enText, want) {
			t.Errorf("EN layout missing %q in:\n%s", want, enText)
		}
	}

	h.Services[0].Items[0].Category = "Reifen"
	h.Services[0].Items[1].Category = "Reifen"
	h.Services[0].Items[2].Category = "Bremsbeläge/-scheiben"
	deIn := input(h)
	deIn.Locale = i18n.Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma", CurrencyCode: "EUR"}
	deText := Layout(deIn).Text()
	for _, want := range []string{
		"Reifen (Vorne) · Michelin · 225/40 R18",
		"Reifen (Hinten) · Michelin · 255/35 R18",
		"Bremsbeläge/-scheiben (Vorne & hinten) · ATE",
	} {
		if !strings.Contains(deText, want) {
			t.Errorf("DE layout missing %q in:\n%s", want, deText)
		}
	}
}

// TestLayoutServiceExtraCost covers #140: a service entry's other costs
// are listed under its items.
func TestLayoutServiceExtraCost(t *testing.T) {
	h := sampleHistory()
	h.Services[0].ExtraCostCents, h.Services[0].ExtraCostLabel = p(int64(8000)), " Tyre fitting "
	if text := Layout(input(h)).Text(); !strings.Contains(text, "Tyre fitting — €80.00") {
		t.Errorf("labelled extra cost missing in\n%s", text)
	}
	h.Services[0].ExtraCostLabel = ""
	if text := Layout(input(h)).Text(); !strings.Contains(text, "Other costs — €80.00") {
		t.Errorf("unlabelled extra cost missing in\n%s", text)
	}
	in := input(h)
	in.Locale.Lang = "de"
	if text := Layout(in).Text(); !strings.Contains(text, "Sonstige Kosten — €80.00") {
		t.Errorf("German extra cost missing in\n%s", text)
	}
	for _, c := range []*int64{nil, p(int64(0))} {
		h.Services[0].ExtraCostCents = c
		if text := Layout(input(h)).Text(); strings.Contains(text, "Other costs") {
			t.Errorf("extra cost %v shown", c)
		}
	}
}

// TestLayoutLabeledBlocks covers #132: spec and plan lines carry their
// label separately so it can be drawn bold.
func TestLayoutLabeledBlocks(t *testing.T) {
	h := sampleHistory()
	h.ServicePlan = []HistoryPlanItem{
		{CategoryName: "Brake Fluid", IntervalMonths: p(int64(24)), Note: "DOT 4"},
		{CategoryName: "Coolant", Note: "check level"},
		{CategoryName: "Wipers"},
	}
	has := func(rows [][2]string, want [2]string) bool {
		for _, r := range rows {
			if r == want {
				return true
			}
		}
		return false
	}
	var labeled [][][2]string
	for _, b := range Layout(input(h)).Blocks {
		if b.Kind == BlockLabeled {
			labeled = append(labeled, b.Rows)
		}
	}
	if len(labeled) != 2 {
		t.Fatalf("got %d labeled blocks, want 2", len(labeled))
	}
	for _, want := range [][2]string{{"Wheel lug torque", "140 Nm"}, {"Spark plugs", "none (diesel)"}} {
		if !has(labeled[0], want) {
			t.Errorf("spec row %q missing in %q", want, labeled[0])
		}
	}
	for _, want := range [][2]string{{"Brake Fluid", "every 24 months — DOT 4"}, {"Coolant", "check level"}, {"Wipers", ""}} {
		if !has(labeled[1], want) {
			t.Errorf("plan row %q missing in %q", want, labeled[1])
		}
	}
	if text := Layout(input(h)).Text(); !strings.Contains(text, "\nWipers\n") {
		t.Errorf("label-only row:\n%s", text)
	}
}

// TestLayoutTyreSetWheelsCost covers #146: the amount is the total of tyres
// and wheels, split into both on a line of its own, and the set's files are listed.
func TestLayoutTyreSetWheelsCost(t *testing.T) {
	h := sampleHistory()
	h.TyreSets[0].WheelsCostCents, h.TyreSets[0].TotalCents = p(int64(50000)), p(int64(170000))
	h.TyreSets[0].Attachments = []HistoryAttachment{{OriginalName: "tyres-invoice.pdf"}}
	text := Layout(input(h)).Text()
	for _, want := range []string{"€1,700.00", "Tyres €1,200.00 · Wheels €500.00", "tyres-invoice.pdf"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	h.TyreSets[0].PurchaseCostCents, h.TyreSets[0].TotalCents = nil, p(int64(50000))
	if text := Layout(input(h)).Text(); !strings.Contains(text, "Wheels €500.00") || strings.Contains(text, "Tyres €") {
		t.Errorf("wheels-only cost line wrong in\n%s", text)
	}
}

// TestRenderPDFTagged checks the structure tree of the history PDF (#171):
// header in reading order with text alternatives for the images, a section
// per heading, the profile as a table, an H3 per entry and lists for
// service items and the work log. With TORQ_PDF_SAMPLE set, it writes the
// German PDF next to that path as "-tagged.pdf" for a veraPDF check.
func TestRenderPDFTagged(t *testing.T) {
	h := sampleHistory()
	h.Repairs[0].WorkLog = []HistoryWorkLogEntry{
		{LoggedOn: "2026-06-10", DurationMinutes: p(int64(90)), Note: "Removed intake manifold"},
		{LoggedOn: "2026-06-11", Note: "Installed new plug"},
	}
	logo, err := pdf.NewImage(logoPNG(t, 1800, 600))
	if err != nil {
		t.Fatal(err)
	}
	photo, err := pdf.NewPhoto(logoPNG(t, 1200, 900))
	if err != nil {
		t.Fatal(err)
	}
	de := i18n.Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma", CurrencyCode: "EUR"}
	for _, tc := range []struct {
		locale                         i18n.Locale
		lang, title, photoAlt, logoAlt string
		sections                       []string
	}{
		{en, "en", "BMW 320d Touring · Vehicle history report", "Photo of the vehicle: BMW 320d Touring (2016)", "Logo: Garage Müller",
			[]string{"Vehicle", "Specifications", "Service history", "Completed repairs", "Accessories"}},
		{de, "de", "BMW 320d Touring · Fahrzeughistorie", "Foto des Fahrzeugs: BMW 320d Touring (2016)", "Logo: Garage Müller",
			[]string{"Fahrzeug", "Technische Daten", "Wartungshistorie", "Abgeschlossene Reparaturen", "Zubehör"}},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			in := input(h)
			in.Locale = tc.locale
			in.Logo, in.Photo = logo, photo
			b, err := RenderPDF(in)
			if err != nil {
				t.Fatal(err)
			}
			if err := pdf.CheckStructure(b, bytes.Count(b, []byte("/Type /Page "))); err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(b, []byte("/Lang ("+tc.lang+")")) {
				t.Errorf("catalog lacks /Lang (%s)", tc.lang)
			}
			text, err := pdf.ExtractText(b)
			if err != nil {
				t.Fatal(err)
			}
			// The title is in the Info dictionary, as UTF-16BE hex, and in the XMP.
			var info strings.Builder
			for _, u := range utf16.Encode([]rune(tc.title)) {
				fmt.Fprintf(&info, "%04X", u)
			}
			if !bytes.Contains(b, []byte("/Title <FEFF"+info.String()+">")) ||
				!bytes.Contains(b, []byte("<rdf:li xml:lang=\"x-default\">"+tc.title+"</rdf:li>")) {
				t.Errorf("document title is not %q", tc.title)
			}
			outline, err := pdf.StructOutline(b)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(outline, "\n")
			// Each want is found after the previous one, at the given depth.
			pos := 0
			expect := func(depth int, prefix string) {
				t.Helper()
				want := strings.Repeat("  ", depth) + prefix
				for ; pos < len(lines); pos++ {
					if strings.HasPrefix(lines[pos], want) {
						pos++
						return
					}
				}
				t.Fatalf("outline lacks %q (in order):\n%s", want, outline)
			}
			expect(0, "Document")
			expect(1, `P "GARAGE MÜLLER`)
			expect(1, `H1 "BMW 320d Touring"`)
			expect(1, "P ")
			expect(1, `Figure alt="`+tc.photoAlt+`"`)
			expect(1, `Figure alt="`+tc.logoAlt+`"`)
			expect(1, `P "Hauptstr. 1 80331 München"`)
			expect(1, `P "+49 89 123"`)
			expect(1, "Sect")
			expect(2, `H2 "`+tc.sections[0]+`"`)
			expect(2, "Table")
			expect(3, "TR")
			expect(4, "TH ")
			expect(4, `TD "F31"`)
			expect(1, "Sect")
			expect(2, `H2 "`+tc.sections[1]+`"`)
			expect(1, "Sect")
			expect(2, `H2 "`+tc.sections[2]+`"`)
			expect(2, "Div")
			expect(3, "H3 ")
			expect(3, "L")
			expect(4, "LI")
			expect(5, `Lbl "•"`)
			expect(5, "LBody")
			expect(6, `P "Engine Oil & Filter`)
			expect(1, "Sect")
			expect(2, `H2 "`+tc.sections[3]+`"`)
			expect(2, "Div")
			expect(3, "H3 ")
			expect(3, "L")
			expect(6, `P "1 × Glow plug`)
			expect(3, "L")
			expect(6, `P "`)
			expect(4, "LI")
			expect(6, `P "`)
			expect(1, "Sect")
			expect(2, `H2 "`+tc.sections[4]+`"`)
			expect(2, "Div")
			expect(3, `H3 "Tow bar`)

			// The page text reads header first, then the sections.
			title, first := strings.Index(text, "BMW 320d Touring"), strings.Index(text, tc.sections[0])
			if title < 0 || first < 0 || title > first || strings.Index(text, "GARAGE MÜLLER") > title {
				t.Errorf("header out of reading order:\n%s", text)
			}
			if out := os.Getenv("TORQ_PDF_SAMPLE"); out != "" && tc.lang == "de" {
				_ = os.WriteFile(strings.TrimSuffix(out, ".pdf")+"-tagged.pdf", b, 0o644)
			}
		})
	}
}

// TestLayoutSpareWheel covers #236: the spare wheel follows the tyre sets,
// under the tyres heading even without sets, with its values in the
// reader's units and the speed limit in the vehicle's odometer unit.
func TestLayoutSpareWheel(t *testing.T) {
	h := sampleHistory()
	h.SpareWheel = &HistorySpareWheel{Kind: "space_saver", Brand: "Continental", Model: "sContact", Size: "T125/70 R17", Dot: "2319",
		TreadMM: p(7.5), WheelType: p("steel"), WheelSize: "4Jx17", Location: p("trunk"), PressureBar: p(4.2), MaxSpeedKmh: p(int64(80)),
		PurchaseDate: p("2026-02-01"), PurchaseCostCents: p(int64(9900)), LastCheckedOn: p("2026-09-01"), Notes: "Check before trips"}
	text := Layout(input(h)).Text()
	for _, want := range []string{"Spare wheel · Space-saver (temporary)", "€99.00",
		"Continental sContact · Size: T125/70 R17 · DOT 2319 · Tread depth: 7.5 mm",
		"Wheels: Steel · 4Jx17 · Stowed: Trunk well · Pressure: 4.2 bar · Max. speed: 80 km/h",
		"Purchased 2026-02-01 · Last checked 2026-09-01", "Check before trips"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}

	// Without sets the tyres heading still shows; without costs no amount.
	h.TyreSets, h.TyreSwaps = nil, nil
	h.SpareWheel.PurchaseCostCents, h.SpareWheel.Notes = nil, ""
	h.Vehicle.OdometerUnit = "mi"
	in := input(h)
	in.Locale = i18n.Locale{Lang: "de", DateFormat: "DD.MM.YYYY", NumberFormat: "comma", CurrencyCode: "EUR",
		Units: i18n.Units{Pressure: "psi", Length: "in"}}
	text = Layout(in).Text()
	for _, want := range []string{"Reifen- und Radsätze", "Reserverad · Notrad", "Profiltiefe: 0,3 in",
		"Felgen: Stahlfelge · 4Jx17 · Verstaut: Kofferraummulde · Luftdruck: 60,9 psi · Höchstgeschwindigkeit: 50 mph",
		"Gekauft 01.02.2026 · Zuletzt geprüft 01.09.2026"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "99,00") {
		t.Error("spare wheel cost shown without costs")
	}

	// No spare: only the kind and the dates.
	h.SpareWheel = &HistorySpareWheel{Kind: "none", LastCheckedOn: p("2026-09-01")}
	text = Layout(input(h)).Text()
	if !strings.Contains(text, "Spare wheel · No spare (repair kit or run-flats)") || !strings.Contains(text, "Last checked 2026-09-01") {
		t.Errorf("no-spare entry wrong in\n%s", text)
	}
}
