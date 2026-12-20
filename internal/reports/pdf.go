package reports

import (
	"cmp"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/pdf"
)

// PDFInput is everything the history PDF shows (#62). History must already be
// filtered for the reader (ExportOptions); the Show fields say which
// sections and identifiers the reader may see at all, so a hidden section is
// left out rather than shown empty.
type PDFInput struct {
	History History
	// Locale carries language, date and number format, display units and
	// currency of the reader.
	Locale       i18n.Locale
	Brand        string   // garage name; "torq" when empty
	Contact      []string // address lines, phone, email, website
	Logo         *pdf.Image
	Photo        *pdf.Image // vehicle photo, already free of metadata (#153)
	Generated    time.Time
	ShowServices bool
	ShowRepairs  bool
	ShowVIN      bool
	ShowPlate    bool
}

// BlockKind is the kind of a layout block.
type BlockKind int

// Block kinds.
const (
	BlockHeading BlockKind = iota
	BlockGrid
	BlockList
	BlockEntry
	BlockMuted
	// BlockLabeled is a list of (label, value) rows; the label is drawn bold.
	BlockLabeled
)

// Entry is one service entry, repair or accessory.
type Entry struct {
	Title        string
	Amount       string
	Codes        string
	Labeled      [][2]string
	Lines        []string
	Bullets      []string
	Notes        string
	WorkLogLabel string
	WorkLog      []string
	Attachments  string
}

// Block is one piece of the document, in order.
type Block struct {
	Kind  BlockKind
	Text  string
	Rows  [][2]string
	Items []string
	Entry Entry
}

// Document is the laid-out history before it is drawn.
type Document struct {
	Kicker, Title, Generated string
	Contact                  []string
	Footer                   string
	Blocks                   []Block
	// DocTitle is the title PDF viewers show in place of the file name;
	// PhotoAlt and LogoAlt are the text alternatives of the images.
	DocTitle, PhotoAlt, LogoAlt string
}

// Text returns all text of the document, for tests.
func (d Document) Text() string {
	parts := append([]string{d.Kicker, d.Title, d.Generated, d.Footer}, d.Contact...)
	for _, b := range d.Blocks {
		parts = append(parts, b.Text)
		for _, r := range b.Rows {
			if b.Kind == BlockLabeled {
				parts = append(parts, labeledLine(r))
				continue
			}
			parts = append(parts, r[0], r[1])
		}
		parts = append(parts, b.Items...)
		e := b.Entry
		parts = append(parts, e.Title, e.Amount, e.Codes, e.Notes, e.WorkLogLabel, e.Attachments)
		for _, l := range e.Labeled {
			parts = append(parts, l[0], l[1])
		}
		parts = append(parts, e.Lines...)
		parts = append(parts, e.Bullets...)
		parts = append(parts, e.WorkLog...)
	}
	return strings.Join(parts, "\n")
}

// labeledLine is a BlockLabeled row as one line of text.
func labeledLine(r [2]string) string {
	if r[1] == "" {
		return r[0]
	}
	return r[0] + ": " + r[1]
}

// splitLabel splits a "Label: value" line at its first ": ".
func splitLabel(line string) [2]string {
	if label, value, ok := strings.Cut(line, ": "); ok {
		return [2]string{label, value}
	}
	return [2]string{line, ""}
}

func join(parts ...string) string {
	out := parts[:0:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

func specNum(s map[string]any, k string) *float64 {
	switch v := s[k].(type) {
	case *int64:
		if v != nil {
			f := float64(*v)
			return &f
		}
	case *float64:
		return v
	case int64:
		f := float64(v)
		return &f
	case float64:
		return &v
	}
	return nil
}

func specStr(s map[string]any, k string) string {
	switch v := s[k].(type) {
	case string:
		return v
	case *string:
		if v != nil {
			return *v
		}
	}
	return ""
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Layout builds the document the way the print page shows it
// (web/src/features/reports/HistoryPrintPage.tsx).
func Layout(in PDFInput) Document {
	l, h, v := in.Locale, in.History, in.History.Vehicle
	t := func(key string, params ...string) string {
		p := map[string]string{}
		for i := 0; i+1 < len(params); i += 2 {
			p[params[i]] = params[i+1]
		}
		return l.T(key, p)
	}
	none := t("pdf.none")
	or := func(s string) string {
		if s == "" {
			return none
		}
		return s
	}
	money := func(c *int64) string {
		if c == nil {
			return ""
		}
		return l.Money(*c)
	}
	reading := func(km int64, recorded bool, readings []HistoryReading) string {
		var parts []string
		if recorded {
			parts = append(parts, l.DistanceIn(float64(km), v.OdometerUnit))
		}
		for _, r := range readings {
			parts = append(parts, l.HoursValue(r.Hours))
		}
		return join(parts...)
	}
	attachments := func(as []HistoryAttachment) string {
		names := make([]string, 0, len(as))
		for _, a := range as {
			names = append(names, a.OriginalName)
		}
		if len(names) == 0 {
			return ""
		}
		return t("pdf.attachments") + ": " + strings.Join(names, ", ")
	}
	brand := in.Brand
	if brand == "" {
		brand = "torq"
	}
	vehicle := strings.TrimSpace(v.Make + " " + v.Model)
	doc := Document{
		Kicker:    brand + " · " + t("pdf.history.title"),
		Title:     vehicle,
		Generated: t("pdf.history.generated", "date", l.Date(in.Generated.Format("2006-01-02"))),
		Contact:   in.Contact,
		Footer:    vehicle,
		DocTitle:  t("pdf.history.title"),
		LogoAlt:   t("pdf.alt.logo", "brand", brand),
	}
	if vehicle != "" {
		doc.DocTitle = vehicle + " · " + doc.DocTitle
	}
	photoVehicle := vehicle
	if v.ModelYear != nil {
		photoVehicle = strings.TrimSpace(photoVehicle + " (" + strconv.FormatInt(*v.ModelYear, 10) + ")")
	}
	doc.PhotoAlt = t("pdf.alt.photo", "vehicle", photoVehicle)
	add := func(b Block) { doc.Blocks = append(doc.Blocks, b) }
	motorcycle := v.VehicleType == "motorcycle"

	// Vehicle profile.
	add(Block{Kind: BlockHeading, Text: t("pdf.history.profile")})
	rows := [][2]string{{t("pdf.field.vehicleType"), t("pdf.vehicle_type." + map[bool]string{true: "motorcycle", false: "car"}[motorcycle])},
		{t("pdf.field.chassisCode"), or(v.ChassisCode)}, {t("pdf.field.engineCode"), or(v.EngineCode)}}
	disp := none
	if v.DisplacementCC != nil {
		disp = l.Displacement(float64(*v.DisplacementCC), deref(v.DisplacementUnit))
	}
	power := none
	if v.PowerW != nil {
		power = l.Power(float64(*v.PowerW), deref(v.PowerUnit))
	} else if v.PowerKW != nil {
		power = l.Power(float64(*v.PowerKW)*1000, deref(v.PowerUnit))
	}
	fuel := none
	if v.FuelType != nil && *v.FuelType != "" {
		fuel = t("pdf.fuel." + *v.FuelType)
	}
	hsnTsn := none
	if deref(v.HSN) != "" || deref(v.TSN) != "" {
		hsnTsn = or(deref(v.HSN)) + " / " + or(deref(v.TSN))
	}
	year := none
	if v.ModelYear != nil {
		year = strconv.FormatInt(*v.ModelYear, 10)
	}
	rows = append(rows, [2]string{t("pdf.field.displacement"), disp}, [2]string{t("pdf.field.power"), power},
		[2]string{t("pdf.field.fuelType"), fuel}, [2]string{t("pdf.field.hsnTsn"), hsnTsn}, [2]string{t("pdf.field.modelYear"), year})
	if in.ShowVIN {
		rows = append(rows, [2]string{t("pdf.field.vin"), or(deref(v.VIN))})
	}
	if in.ShowPlate {
		rows = append(rows, [2]string{t("pdf.field.licensePlate"), or(deref(v.LicensePlate))})
	}
	if v.HasOdometer {
		rows = append(rows, [2]string{t("pdf.field.odometer"), l.DistanceIn(float64(v.CurrentOdometerKm), v.OdometerUnit)})
	}
	for _, m := range v.HourMeters {
		rows = append(rows, [2]string{m.Name, l.HoursValue(m.CurrentHours)})
	}
	add(Block{Kind: BlockGrid, Rows: rows})

	// Key specifications.
	add(Block{Kind: BlockHeading, Text: t("pdf.history.specs")})
	var specs []string
	s := h.Specs
	if specStr(s, "engine_oil_viscosity") != "" || specStr(s, "engine_oil_spec") != "" {
		capacity := ""
		if c := specNum(s, "engine_oil_capacity_ml"); c != nil {
			capacity = l.Volume(*c)
		}
		specs = append(specs, t("pdf.specs.group.engineOil")+": "+join(specStr(s, "engine_oil_viscosity"), specStr(s, "engine_oil_spec"), capacity))
	}
	if lug := specNum(s, "wheel_lug_torque_nm"); !motorcycle && lug != nil {
		specs = append(specs, t("pdf.specs.lugTorque")+": "+l.Torque(*lug))
	}
	specs = append(specs, partsLines(s, deref(v.FuelType), l, t)...)
	if motorcycle {
		specs = append(specs, motorcycleLines(s, l, t)...)
		specs = append(specs, suspensionLines(s, l, t)...)
	}
	specRows := make([][2]string, 0, len(specs)+len(h.Entries))
	for _, line := range specs {
		specRows = append(specRows, splitLabel(line))
	}
	for _, e := range h.Entries {
		specRows = append(specRows, [2]string{e.Label, e.Value})
	}
	if len(specRows) == 0 {
		add(Block{Kind: BlockMuted, Text: none})
	} else {
		add(Block{Kind: BlockLabeled, Rows: specRows})
	}

	// Service plan (#28), when the reader sees one.
	if len(h.ServicePlan) > 0 {
		add(Block{Kind: BlockHeading, Text: t("pdf.history.servicePlan")})
		plan := make([][2]string, 0, len(h.ServicePlan))
		for _, it := range h.ServicePlan {
			var iv []string
			if it.IntervalKm != nil && v.HasOdometer {
				iv = append(iv, l.DistanceIn(float64(*it.IntervalKm), v.OdometerUnit))
			}
			if it.IntervalMonths != nil {
				key := "pdf.plan.months_other"
				if *it.IntervalMonths == 1 {
					key = "pdf.plan.months_one"
				}
				iv = append(iv, t(key, "count", l.Decimal(float64(*it.IntervalMonths), 0, 0)))
			}
			if it.IntervalHours != nil {
				iv = append(iv, l.HoursValue(float64(*it.IntervalHours)))
			}
			value := ""
			if len(iv) > 0 {
				value = t("pdf.plan.every", "interval", strings.Join(iv, " / "))
			}
			if it.Note != "" {
				if value != "" {
					value += " — "
				}
				value += it.Note
			}
			plan = append(plan, [2]string{it.CategoryName, value})
		}
		add(Block{Kind: BlockLabeled, Rows: plan})
	}

	// Service logbook.
	if in.ShowServices {
		add(Block{Kind: BlockHeading, Text: t("pdf.history.services")})
		if len(h.Services) == 0 {
			add(Block{Kind: BlockMuted, Text: t("pdf.history.noServices")})
		}
		for _, sv := range h.Services {
			e := Entry{Title: join(l.Date(sv.Date), reading(sv.OdometerKm, sv.OdometerRecorded, sv.MeterReadings)),
				Amount: money(sv.TotalCents), Notes: sv.Notes, Attachments: attachments(sv.Attachments)}
			for _, it := range sv.Items {
				qty := ""
				if it.QuantityMl != nil && it.QuantityUnit != nil {
					qty = l.Quantity(float64(*it.QuantityMl), *it.QuantityUnit)
				}
				cat := it.Category
				if it.Name != "" {
					cat += " – " + it.Name
				}
				if it.Axle != nil && *it.Axle != "" {
					cat += " (" + t("pdf.axle."+*it.Axle) + ")"
				}
				line := join(cat, it.Brand, it.Specification, qty, it.OEMPartNumber, it.AftermarketPartNumber)
				if it.CostCents != nil {
					line += " — " + l.Money(*it.CostCents)
				}
				e.Bullets = append(e.Bullets, line)
			}
			// Nil when costs are left out of the export.
			if sv.ExtraCostCents != nil && *sv.ExtraCostCents > 0 {
				label := cmp.Or(strings.TrimSpace(sv.ExtraCostLabel), t("pdf.service.extraCost"))
				e.Bullets = append(e.Bullets, label+" — "+l.Money(*sv.ExtraCostCents))
			}
			add(Block{Kind: BlockEntry, Entry: e})
		}
	}

	// Completed repairs.
	if in.ShowRepairs {
		add(Block{Kind: BlockHeading, Text: t("pdf.history.repairs")})
		if len(h.Repairs) == 0 {
			add(Block{Kind: BlockMuted, Text: t("pdf.history.noRepairs")})
		}
		for _, r := range h.Repairs {
			e := Entry{Title: join(l.Date(r.CompletedOn), reading(r.OdometerKm, r.OdometerRecorded, r.MeterReadings), r.Title),
				Amount: money(r.PartsTotal), Codes: strings.Join(r.FaultCodes, ", "), Notes: r.Procedure,
				Attachments: attachments(r.Attachments)}
			if r.Symptom != "" {
				e.Labeled = append(e.Labeled, [2]string{t("pdf.repairs.symptom"), r.Symptom})
			}
			if r.RootCause != "" {
				e.Labeled = append(e.Labeled, [2]string{t("pdf.repairs.rootCause"), r.RootCause})
			}
			if r.TotalMinutes > 0 {
				e.Labeled = append(e.Labeled, [2]string{t("pdf.repairs.totalTime"), l.Duration(r.TotalMinutes)})
			}
			if len(r.TorqueSpecs) > 0 {
				specs := make([]string, 0, len(r.TorqueSpecs))
				for _, ts := range r.TorqueSpecs {
					s := ts.Label + " " + l.Torque(ts.ValueNm)
					if ts.Note != "" {
						s += " (" + ts.Note + ")"
					}
					specs = append(specs, s)
				}
				e.Lines = append(e.Lines, strings.Join(specs, "; "))
			}
			for _, p := range r.Parts {
				line := l.Decimal(float64(p.Quantity), 0, 0) + " × " + p.Name
				if ids := join(p.OEMPartNumber, p.AftermarketBrand, p.AftermarketPartNumber); ids != "" {
					line += " " + ids
				}
				if p.UnitCostCents != nil {
					line += " — " + l.Money(*p.UnitCostCents*p.Quantity)
				}
				e.Bullets = append(e.Bullets, line)
			}
			if len(r.WorkLog) > 0 {
				e.WorkLogLabel = t("pdf.repairs.workLog")
				for _, wl := range r.WorkLog {
					line := l.Date(wl.LoggedOn)
					if wl.DurationMinutes != nil {
						line += " (" + l.Duration(*wl.DurationMinutes) + ")"
					}
					if wl.Note != "" {
						line += ": " + wl.Note
					}
					e.WorkLog = append(e.WorkLog, line)
				}
			}
			add(Block{Kind: BlockEntry, Entry: e})
		}
	}

	// Accessories, when the reader sees any.
	if len(h.Accessories) > 0 {
		add(Block{Kind: BlockHeading, Text: t("pdf.accessories.title")})
		for _, a := range h.Accessories {
			fitted := t("pdf.accessories.installedOn", "date", l.Date(a.InstalledOn))
			if a.RemovedOn != nil {
				fitted = t("pdf.accessories.installedToRemoved", "from", l.Date(a.InstalledOn), "to", l.Date(*a.RemovedOn))
			}
			warranty := ""
			if a.WarrantyUntil != nil {
				warranty = t("pdf.accessories.warrantyUntil", "date", l.Date(*a.WarrantyUntil))
			}
			var km int64
			if a.InstalledOdometerKm != nil {
				km = *a.InstalledOdometerKm
			}
			e := Entry{Title: join(a.Name, strings.TrimSpace(a.Manufacturer+" "+a.Model), a.PartNumber), Amount: money(a.TotalCents),
				Lines: []string{join(fitted, reading(km, a.InstalledOdometerKm != nil, a.InstalledHours), a.Supplier, warranty)},
				Notes: a.Notes, Attachments: attachments(a.Attachments)}
			// The removal: its reading and what was received back (#79).
			if a.RemovedOn != nil {
				var removedKm int64
				if a.RemovedOdometerKm != nil {
					removedKm = *a.RemovedOdometerKm
				}
				refund := ""
				if a.RefundCents != nil && *a.RefundCents > 0 {
					// "received back" already says which way the money went.
					refund = t("pdf.accessories.refund", "amount", money(a.RefundCents))
				}
				if line := join(reading(removedKm, a.RemovedOdometerKm != nil, a.RemovedHours), refund); line != "" {
					e.Lines = append(e.Lines, t("pdf.accessories.removedLine", "date", l.Date(*a.RemovedOn), "details", line))
				}
			}
			add(Block{Kind: BlockEntry, Entry: e})
		}
	}

	// Tyre and wheel sets and the spare wheel, when the reader sees any (#104, #236).
	if len(h.TyreSets) > 0 || h.SpareWheel != nil {
		add(Block{Kind: BlockHeading, Text: t("pdf.tyres.title")})
	}
	if len(h.TyreSets) > 0 {
		for _, ts := range h.TyreSets {
			statusKey := "pdf.tyres.status.stored"
			if ts.Mounted {
				statusKey = "pdf.tyres.status.mounted"
				// A set on one axle of a mixed setup says which (#214).
				if ts.MountedAxle != nil && *ts.MountedAxle == "front" {
					statusKey = "pdf.tyres.status.mountedFront"
				} else if ts.MountedAxle != nil && *ts.MountedAxle == "rear" {
					statusKey = "pdf.tyres.status.mountedRear"
				}
			} else if ts.Retired {
				statusKey = "pdf.tyres.status.retired"
			}
			seasonLabel := ""
			if ts.Season != "" {
				seasonLabel = t("pdf.tyres.season." + ts.Season)
			}
			title := join(ts.Name, strings.TrimSpace(ts.Brand+" "+ts.Model), seasonLabel, t(statusKey))
			var details []string
			if ts.SizeFront != "" || ts.SizeRear != "" {
				size := ts.SizeFront
				if ts.SizeRear != "" && ts.SizeRear != ts.SizeFront {
					if size != "" {
						size += " / " + ts.SizeRear
					} else {
						size = ts.SizeRear
					}
				}
				details = append(details, t("pdf.tyres.size", "value", size))
			}
			if ts.WheelDetails != "" {
				details = append(details, t("pdf.tyres.wheels", "value", ts.WheelDetails))
			}
			if ts.DotFront != "" || ts.DotRear != "" {
				dot := ts.DotFront
				if ts.DotRear != "" && ts.DotRear != ts.DotFront {
					if dot != "" {
						dot += " / " + ts.DotRear
					} else {
						dot = ts.DotRear
					}
				}
				details = append(details, t("pdf.tyres.dot", "value", dot))
			}
			// A mounted set is on the vehicle, not in storage.
			if !ts.Mounted && ts.StorageLocation != "" {
				details = append(details, t("pdf.tyres.storage", "location", ts.StorageLocation))
			}
			if ts.PurchaseDate != nil && *ts.PurchaseDate != "" {
				details = append(details, t("pdf.tyres.purchased", "date", l.Date(*ts.PurchaseDate)))
			}
			if ts.DistanceKm != nil && v.HasOdometer {
				details = append(details, t("pdf.tyres.distance", "distance", l.DistanceIn(float64(*ts.DistanceKm), v.OdometerUnit)))
			}
			var lines []string
			if len(details) > 0 {
				lines = append(lines, join(details...))
			}
			// The amount is the total; split it when the wheels have a cost of their own (#146).
			if ts.WheelsCostCents != nil {
				var costs []string
				if ts.PurchaseCostCents != nil {
					costs = append(costs, t("pdf.tyres.tyresCost", "amount", money(ts.PurchaseCostCents)))
				}
				lines = append(lines, join(append(costs, t("pdf.tyres.wheelsCost", "amount", money(ts.WheelsCostCents)))...))
			}
			if ts.LatestTread != nil {
				m := ts.LatestTread
				var treads []string
				for _, pos := range []struct {
					key string
					val *float64
				}{
					{"pdf.tyres.treadFL", m.FrontLeftMM},
					{"pdf.tyres.treadFR", m.FrontRightMM},
					{"pdf.tyres.treadRL", m.RearLeftMM},
					{"pdf.tyres.treadRR", m.RearRightMM},
					{"pdf.tyres.treadF", m.FrontMM},
					{"pdf.tyres.treadR", m.RearMM},
				} {
					if pos.val != nil {
						treads = append(treads, t(pos.key, "value", l.LengthRange(*pos.val, nil, "tread")))
					}
				}
				if len(treads) > 0 {
					lines = append(lines, t("pdf.tyres.tread", "date", l.Date(m.MeasuredOn), "values", join(treads...)))
				}
			}
			add(Block{Kind: BlockEntry, Entry: Entry{Title: title, Amount: money(ts.TotalCents), Lines: lines, Notes: ts.Notes,
				Attachments: attachments(ts.Attachments)}})
		}
	}

	if sp := h.SpareWheel; sp != nil {
		add(Block{Kind: BlockEntry, Entry: spareEntry(*sp, l, v.OdometerUnit, t)})
	}

	// Tyre swaps, when the reader sees any (#104).
	if len(h.TyreSwaps) > 0 {
		add(Block{Kind: BlockHeading, Text: t("pdf.tyres.swapsTitle")})
		for _, sw := range h.TyreSwaps {
			var km int64
			if sw.OdometerKm != nil {
				km = *sw.OdometerKm
			}
			title := join(l.Date(sw.SwappedOn), reading(km, sw.OdometerKm != nil, sw.Hours))
			// A swap on one axle says which after each set (#214).
			axle := ""
			if sw.Axle == "front" || sw.Axle == "rear" {
				axle = " " + t("pdf.tyres.axle."+sw.Axle)
			}
			var parts []string
			if sw.MountedSetName != "" {
				parts = append(parts, t("pdf.tyres.swapMounted", "name", sw.MountedSetName)+axle)
			}
			if sw.UnmountedSetName != "" {
				parts = append(parts, t("pdf.tyres.swapUnmounted", "name", sw.UnmountedSetName)+axle)
			}
			var lines []string
			if len(parts) > 0 {
				lines = append(lines, join(parts...))
			}
			add(Block{Kind: BlockEntry, Entry: Entry{Title: title, Lines: lines, Notes: sw.Notes}})
		}
	}
	return doc
}

// spareEntry lays out the vehicle's spare wheel (#236): the kind as the
// title, then the tyre, the wheel and where it is stowed, then the dates.
// The speed limit of a space saver is in the vehicle's odometer unit.
func spareEntry(sp HistorySpareWheel, l i18n.Locale, odometerUnit string, t func(string, ...string) string) Entry {
	title := join(t("pdf.tyres.spare.title"), t("pdf.tyres.spare.kind."+sp.Kind))
	var tyre []string
	if name := strings.TrimSpace(sp.Brand + " " + sp.Model); name != "" {
		tyre = append(tyre, name)
	}
	if sp.Size != "" {
		tyre = append(tyre, t("pdf.tyres.size", "value", sp.Size))
	}
	if sp.Dot != "" {
		tyre = append(tyre, t("pdf.tyres.dot", "value", sp.Dot))
	}
	if sp.TreadMM != nil {
		tyre = append(tyre, t("pdf.tyres.spare.tread", "value", l.LengthRange(*sp.TreadMM, nil, "tread")))
	}
	var wheel []string
	if sp.WheelType != nil || sp.WheelSize != "" {
		wt := ""
		if sp.WheelType != nil {
			wt = t("pdf.tyres.spare.wheelType." + *sp.WheelType)
		}
		wheel = append(wheel, t("pdf.tyres.wheels", "value", join(wt, sp.WheelSize)))
	}
	if sp.Location != nil {
		wheel = append(wheel, t("pdf.tyres.spare.location", "value", t("pdf.tyres.spare.locations."+*sp.Location)))
	}
	if sp.PressureBar != nil {
		wheel = append(wheel, t("pdf.tyres.spare.pressure", "value", l.Pressure(*sp.PressureBar)))
	}
	if sp.MaxSpeedKmh != nil && sp.Kind == "space_saver" {
		wheel = append(wheel, t("pdf.tyres.spare.maxSpeed", "value", l.Speed(float64(*sp.MaxSpeedKmh), odometerUnit)))
	}
	var dates []string
	if sp.PurchaseDate != nil && *sp.PurchaseDate != "" {
		dates = append(dates, t("pdf.tyres.purchased", "date", l.Date(*sp.PurchaseDate)))
	}
	if sp.LastCheckedOn != nil && *sp.LastCheckedOn != "" {
		dates = append(dates, t("pdf.tyres.spare.lastChecked", "date", l.Date(*sp.LastCheckedOn)))
	}
	var lines []string
	for _, parts := range [][]string{tyre, wheel, dates} {
		if len(parts) > 0 {
			lines = append(lines, join(parts...))
		}
	}
	amount := ""
	if sp.PurchaseCostCents != nil {
		amount = l.Money(*sp.PurchaseCostCents)
	}
	return Entry{Title: title, Amount: amount, Lines: lines, Notes: sp.Notes}
}

// fineLength formats a clearance or gap range in mm in the reader's length
// unit, "" without a lower value.
func fineLength(l i18n.Locale, lo, hi *float64) string {
	if lo == nil {
		return ""
	}
	return l.LengthRange(*lo, hi, "fine")
}

// partsLines mirrors partsSpecLines in web/src/features/vehicles/specLines.ts:
// tyre sizes, spark plugs (not for diesel or electric) and the oil filter.
func partsLines(s map[string]any, fuel string, l i18n.Locale, t func(string, ...string) string) []string {
	var out []string
	front, rear := specStr(s, "tire_size_front"), specStr(s, "tire_size_rear")
	if front != "" || rear != "" {
		out = append(out, t("pdf.specs.tyreSizes")+": "+cmp.Or(front, "—")+" / "+cmp.Or(rear, "—"))
	}
	if fuel != "diesel" && fuel != "electric" {
		gap := fineLength(l, specNum(s, "spark_plug_gap_min_mm"), specNum(s, "spark_plug_gap_max_mm"))
		if gap != "" {
			gap = t("pdf.specs.gap", "value", gap)
		}
		count := ""
		if n := specNum(s, "spark_plug_count"); n != nil {
			key := "pdf.specs.plugCount_other"
			if *n == 1 {
				key = "pdf.specs.plugCount_one"
			}
			count = t(key, "count", l.Decimal(*n, 0, 0))
		}
		if line := join(specStr(s, "spark_plug_type"), gap, count); line != "" {
			out = append(out, t("pdf.specs.sparkPlugs")+": "+line)
		}
	}
	if pn := specStr(s, "oil_filter_part_number"); pn != "" {
		out = append(out, t("pdf.specs.oilFilter")+": "+pn)
	}
	return out
}

// suspensionLines mirrors suspensionSpecLines in web/src/features/vehicles/specLines.ts.
func suspensionLines(s map[string]any, l i18n.Locale, t func(string, ...string) string) []string {
	var out []string
	pair := func(front, rear string) string { return cmp.Or(front, "—") + " / " + cmp.Or(rear, "—") }
	num := func(k string) string {
		if n := specNum(s, k); n != nil {
			return l.Decimal(*n, 0, 0)
		}
		return ""
	}
	if f, r := specStr(s, "preload_front"), specStr(s, "preload_rear"); f != "" || r != "" {
		out = append(out, t("pdf.specs.preload")+": "+pair(f, r))
	}
	for _, d := range []struct{ label, front, rear string }{
		{"pdf.specs.compression", "compression_front_clicks", "compression_rear_clicks"},
		{"pdf.specs.rebound", "rebound_front_clicks", "rebound_rear_clicks"},
	} {
		if f, r := num(d.front), num(d.rear); f != "" || r != "" {
			out = append(out, t(d.label)+": "+t("pdf.specs.clicksOut", "front", cmp.Or(f, "—"), "rear", cmp.Or(r, "—")))
		}
	}
	sag := func(k string) string {
		if n := specNum(s, k); n != nil {
			return l.LengthRange(*n, nil, "sag")
		}
		return ""
	}
	if f, r := sag("sag_front_mm"), sag("sag_rear_mm"); f != "" || r != "" {
		out = append(out, t("pdf.specs.sag")+": "+pair(f, r))
	}
	return out
}

// motorcycleLines mirrors motorcycleSpecLines in web/src/features/vehicles/specLines.ts.
func motorcycleLines(s map[string]any, l i18n.Locale, t func(string, ...string) string) []string {
	mm := func(lo, hi *float64) string { return fineLength(l, lo, hi) }
	drive := specStr(s, "final_drive")
	chain := drive == "" || drive == "chain"
	front, rear, links := specNum(s, "sprocket_front_teeth"), specNum(s, "sprocket_rear_teeth"), specNum(s, "chain_links")
	forkOil := specNum(s, "fork_oil_capacity_ml")
	intake := mm(specNum(s, "valve_clearance_intake_min_mm"), specNum(s, "valve_clearance_intake_max_mm"))
	exhaust := mm(specNum(s, "valve_clearance_exhaust_min_mm"), specNum(s, "valve_clearance_exhaust_max_mm"))
	teeth := func(n *float64) string {
		if n == nil {
			return "—"
		}
		return strconv.FormatFloat(*n, 'f', -1, 64)
	}
	var out []string
	if drive != "" {
		out = append(out, t("pdf.specs.finalDrive")+": "+t("pdf.specs.final_drive."+drive))
	}
	if chain && (front != nil || rear != nil) {
		out = append(out, t("pdf.specs.sprockets")+": "+teeth(front)+" / "+teeth(rear))
	}
	if chain && (specStr(s, "chain_size") != "" || links != nil) {
		count := ""
		if links != nil {
			key := "pdf.specs.chainLinksValue_other"
			if *links == 1 {
				key = "pdf.specs.chainLinksValue_one"
			}
			count = t(key, "count", teeth(links))
		}
		out = append(out, t("pdf.specs.chain")+": "+join(specStr(s, "chain_size"), count))
	}
	if specStr(s, "fork_oil_spec") != "" || forkOil != nil {
		perLeg := ""
		if forkOil != nil {
			perLeg = t("pdf.specs.perLeg", "volume", l.Volume(*forkOil))
		}
		out = append(out, t("pdf.specs.group.forkOil")+": "+join(specStr(s, "fork_oil_spec"), perLeg))
	}
	if intake != "" {
		out = append(out, t("pdf.specs.group.valveClearance")+", "+t("pdf.specs.intake")+": "+intake)
	}
	if exhaust != "" {
		out = append(out, t("pdf.specs.group.valveClearance")+", "+t("pdf.specs.exhaust")+": "+exhaust)
	}
	return out
}

// Text styles of the history PDF.
var (
	stKicker  = pdf.Style{Size: 8, Color: pdf.Gray}
	stTitle   = pdf.Style{Size: 18, Bold: true}
	stSmall   = pdf.Style{Size: 8, Color: pdf.Gray}
	stHeading = pdf.Style{Size: 12, Bold: true}
	stBody    = pdf.Style{Size: 9.5}
	stStrong  = pdf.Style{Size: 9.5, Bold: true}
	stMuted   = pdf.Style{Size: 9.5, Color: pdf.Gray}
	stLabel   = pdf.Style{Size: 7.5, Color: pdf.Gray}
)

// RenderPDF lays out and draws the history as an A4 PDF. The PDF is tagged
// (PDF/UA-1): headings, sections, lists and tables are in its structure tree
// in reading order, and footers and rules are artifacts.
func RenderPDF(in PDFInput) ([]byte, error) {
	d := Layout(in)
	lang := cmp.Or(in.Locale.Lang, "en")
	doc := pdf.New(pdf.Info{Title: d.DocTitle, Created: in.Generated, Lang: lang})
	root := doc.Root()
	margin := pdf.MM(15)
	f := pdf.NewFlow(doc, margin, pdf.MM(8))
	drawHeader(f, d, in.Logo, in.Photo)

	for i, b := range d.Blocks {
		switch b.Kind {
		case BlockHeading:
			// A heading opens a section that holds the blocks up to the next one.
			f.SetParent(root.Add("Sect"))
			f.Space(10)
			// Keep a heading with the start of what follows.
			keep := pdf.LineHeight(stBody) * 2
			if i+1 < len(d.Blocks) && d.Blocks[i+1].Kind == BlockGrid {
				keep = pdf.LineHeight(stLabel) + pdf.LineHeight(stBody)
			}
			f.Heading(b.Text, stHeading, keep, "H2")
			f.Space(2)
		case BlockGrid:
			f.Grid(b.Rows, 3, stLabel, stBody)
		case BlockList:
			for _, it := range b.Items {
				f.Paragraph([]pdf.Run{{Text: it, Style: stBody}}, 0)
			}
		case BlockLabeled:
			for _, row := range b.Rows {
				runs := []pdf.Run{{Text: row[0], Style: stStrong}}
				if row[1] != "" {
					runs = []pdf.Run{{Text: row[0] + ": ", Style: stStrong}, {Text: row[1], Style: stBody}}
				}
				f.Paragraph(runs, 0)
			}
		case BlockMuted:
			f.Paragraph([]pdf.Run{{Text: b.Text, Style: stMuted}}, 0)
		case BlockEntry:
			drawEntry(f, b.Entry)
		}
	}
	footerY := pdf.PageHeight - margin
	f.Finish(func(p *pdf.Page, page, total int) {
		p.Artifact("Pagination", func() {
			p.Line(margin, footerY-pdf.MM(5), pdf.PageWidth-margin, footerY-pdf.MM(5), 0.4, pdf.Light)
			p.Text(margin, footerY, stSmall, d.Footer)
			n := in.Locale.T("pdf.page", map[string]string{"page": strconv.Itoa(page), "total": strconv.Itoa(total)})
			p.Text(pdf.PageWidth-margin-pdf.Width(n, stSmall), footerY, stSmall, n)
		})
	})
	return doc.Bytes()
}

// drawHeader draws the vehicle photo, if any, then the kicker, vehicle and
// date on the left and the logo and contact lines on the right, then a rule.
// Positions are worked out first; the drawing then follows the reading
// order: kicker, vehicle (H1), date, photo, logo, contact.
func drawHeader(f *pdf.Flow, d Document, logo, photo *pdf.Image) {
	p, top, parent := f.Page(), f.Y(), f.Parent()
	type placed struct {
		x, y float64
		text string
	}
	right := 0.0
	rightY := top
	var logoX, logoW, logoH float64
	if logo != nil {
		maxW, maxH := pdf.MM(48), pdf.MM(16)
		w, h := maxW, maxW*float64(logo.Height)/float64(logo.Width)
		if h > maxH {
			h, w = maxH, maxH*float64(logo.Width)/float64(logo.Height)
		}
		logoX, logoW, logoH = f.Right()-w, w, h
		right = w
		rightY = top + h + 4
	}
	// Each contact entry is one paragraph of one or more lines.
	contact := make([][]string, len(d.Contact))
	for i, c := range d.Contact {
		for line := range strings.SplitSeq(c, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				contact[i] = append(contact[i], line)
			}
		}
	}
	for _, group := range contact {
		for _, c := range group {
			right = max(right, min(pdf.Width(c, stSmall), f.Width()/2))
		}
	}
	contactLines := make([][]placed, len(contact))
	for i, group := range contact {
		for _, c := range group {
			for _, line := range pdf.Lines([]pdf.Run{{Text: c, Style: stSmall}}, f.Width()/2) {
				text := ""
				for _, r := range line {
					text += r.Text
				}
				rightY += pdf.LineHeight(stSmall)
				contactLines[i] = append(contactLines[i],
					placed{f.Right() - pdf.Width(text, stSmall), rightY - pdf.LineHeight(stSmall)*0.25, text})
			}
		}
	}
	left, photoY := f.Left(), top
	var photoW, photoH float64
	if photo != nil {
		maxW, maxH := pdf.MM(40), pdf.MM(30)
		w, h := maxW, maxW*float64(photo.Height)/float64(photo.Width)
		if h > maxH {
			h, w = maxH, maxH*float64(photo.Width)/float64(photo.Height)
		}
		photoW, photoH = w, h
		left += w + pdf.MM(5)
		photoY = top + h
	}
	// The left column wraps beside the right one.
	leftWidth := f.Right() - left - right - pdf.MM(6)
	y := top
	for _, item := range []struct {
		text, role string
		st         pdf.Style
	}{{strings.ToUpper(d.Kicker), "P", stKicker}, {d.Title, "H1", stTitle}, {d.Generated, "P", stSmall}} {
		e := parent.Add(item.role)
		for _, line := range pdf.Lines([]pdf.Run{{Text: item.text, Style: item.st}}, leftWidth) {
			text := ""
			for _, r := range line {
				text += r.Text
			}
			y += pdf.LineHeight(item.st)
			p.Tag(e, func() { p.Text(left, y-pdf.LineHeight(item.st)*0.25, item.st, text) })
		}
	}
	if photo != nil {
		fig := parent.Add("Figure")
		fig.SetAlt(d.PhotoAlt)
		p.Tag(fig, func() { p.Image(photo, f.Left(), top, photoW, photoH) })
	}
	if logo != nil {
		fig := parent.Add("Figure")
		fig.SetAlt(d.LogoAlt)
		p.Tag(fig, func() { p.Image(logo, logoX, top, logoW, logoH) })
	}
	for _, lines := range contactLines {
		if len(lines) == 0 {
			continue
		}
		e := parent.Add("P")
		for _, l := range lines {
			p.Tag(e, func() { p.Text(l.x, l.y, stSmall, l.text) })
		}
	}
	f.SetY(max(y, rightY, photoY) + 4)
	f.Rule(pdf.Black, 6)
}

// drawEntry draws an entry as a Div in the current section: its title row
// as H3, then paragraphs and lists.
func drawEntry(f *pdf.Flow, e Entry) {
	sect := f.Parent()
	f.SetParent(sect.Add("Div"))
	defer f.SetParent(sect)
	bullets := func(items []string) {
		if len(items) == 0 {
			return
		}
		f.List(func() {
			for _, b := range items {
				f.Bullet([]pdf.Run{{Text: b, Style: stBody}}, pdf.MM(5))
			}
		})
	}
	f.Space(4)
	// Keep the title with the entry's first line.
	f.Need(pdf.LineHeight(stStrong) + pdf.LineHeight(stBody))
	f.Row([]pdf.Run{{Text: e.Title, Style: stStrong}}, pdf.Run{Text: e.Amount, Style: stStrong}, "H3")
	if e.Codes != "" {
		f.Paragraph([]pdf.Run{{Text: e.Codes, Style: stBody}}, 0)
	}
	for _, l := range e.Labeled {
		f.Paragraph([]pdf.Run{{Text: l[0] + ": ", Style: stMuted}, {Text: l[1], Style: stBody}}, 0)
	}
	for _, l := range e.Lines {
		f.Paragraph([]pdf.Run{{Text: l, Style: stBody}}, 0)
	}
	bullets(e.Bullets)
	if e.Notes != "" {
		f.Paragraph([]pdf.Run{{Text: e.Notes, Style: stMuted}}, 0)
	}
	if len(e.WorkLog) > 0 {
		if e.WorkLogLabel != "" {
			f.Paragraph([]pdf.Run{{Text: e.WorkLogLabel + ":", Style: stMuted}}, 0)
		}
		bullets(e.WorkLog)
	}
	if e.Attachments != "" {
		f.Paragraph([]pdf.Run{{Text: e.Attachments, Style: stMuted}}, 0)
	}
	f.Rule(pdf.Light, 6)
}
