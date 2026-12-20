package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/fuel"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

var (
	vinRe = regexp.MustCompile(`^[A-Z0-9-]{1,32}$`)
	hsnRe = regexp.MustCompile(`^[0-9]{4}$`)
	tsnRe = regexp.MustCompile(`^[0-9A-Z]{3}$`)
)

var partStatuses = map[string]bool{
	"needed": true, "ordered": true, "in_stock": true, "installed": true,
}

type parsedTorqDoc struct {
	vehicle          normalizedVehicle
	specs            parsedSpecs
	specsPopulated   int
	entries          []reports.HistoryEntry
	servicePlan      []reports.HistoryPlanItem
	services         []reports.HistoryService
	repairs          []reports.HistoryRepair
	accessories      []reports.HistoryAccessory
	fillUps          []reports.HistoryFillUp // normalized: price and total derived
	meterIDs         map[int64]bool
	meterTenths      []int64
	attachmentsCount int
	vehicleIDsOmit   bool
}

type normalizedVehicle struct {
	VehicleType      string
	Make             string
	Model            string
	ChassisCode      string
	ModelYear        *int64
	EngineCode       string
	VIN              string
	LicensePlate     string
	HSN              *string
	TSN              *string
	DisplacementCC   *int64
	PowerKW          *int64
	PowerW           *int64
	FuelType         *string
	OdometerUnit     string
	DisplacementUnit *string
	PowerUnit        *string
	HasOdometer      bool
	OdometerKm       int64
	HourMeters       []reports.HistoryHourMeter
	FuelLogging      bool
}

type parsedSpecs struct {
	top        vehicles.Specs
	moto       vehicles.MotorcycleSpecs
	parts      vehicles.PartsSpecs
	suspension vehicles.SuspensionSpecs
}

// PreviewTorqJSON validates a torq.vehicle-history/v1 export and computes
// counts, category resolutions, and warnings without modifying the database.
func (s *Service) PreviewTorqJSON(ctx context.Context, doc reports.History, opt TorqImportOptions) (TorqImportPreview, error) {
	if doc.Schema != SchemaTorqHistoryV1 {
		return TorqImportPreview{}, apperr.BadRequest(ErrUnsupportedSchema)
	}

	resolver, err := loadCategoryResolver(ctx, store.New(s.DB.Reader), opt.CanManageCategories)
	if err != nil {
		return TorqImportPreview{}, err
	}

	parsed, err := s.validateTorqDoc(doc, opt, resolver)
	if err != nil {
		return TorqImportPreview{}, err
	}

	warnings := []string{}
	if parsed.attachmentsCount > 0 {
		warnings = append(warnings, WarnAttachmentsNotRestored)
	}
	if resolver.fallback {
		warnings = append(warnings, WarnCategoryFallbackOther)
	}
	if parsed.vehicleIDsOmit {
		warnings = append(warnings, WarnVehicleIDsOmitted)
	}
	if parsed.vehicle.FuelLogging && !opt.CanManageFuelLogging {
		warnings = append(warnings, WarnFuelLoggingNotRestored)
	}

	return TorqImportPreview{
		Schema: doc.Schema,
		Vehicle: TorqPreviewVehicle{
			VehicleType:       parsed.vehicle.VehicleType,
			Make:              parsed.vehicle.Make,
			Model:             parsed.vehicle.Model,
			ChassisCode:       parsed.vehicle.ChassisCode,
			ModelYear:         parsed.vehicle.ModelYear,
			EngineCode:        parsed.vehicle.EngineCode,
			CurrentOdometerKm: parsed.vehicle.OdometerKm,
			OdometerUnit:      parsed.vehicle.OdometerUnit,
			HasOdometer:       parsed.vehicle.HasOdometer,
			HourMetersCount:   len(parsed.vehicle.HourMeters),
		},
		Counts: TorqPreviewCounts{
			SpecsPopulated:     parsed.specsPopulated,
			SpecEntries:        len(parsed.entries),
			ServicePlan:        len(parsed.servicePlan),
			ServiceLogs:        len(parsed.services),
			Repairs:            len(parsed.repairs),
			Accessories:        len(parsed.accessories),
			FillUps:            len(parsed.fillUps),
			AttachmentsSkipped: parsed.attachmentsCount,
		},
		Categories: resolver.resolutions,
		Warnings:   warnings,
	}, nil
}

// CommitTorqJSON validates and atomically imports a torq.vehicle-history/v1
// export as a brand-new vehicle inside a single SQLite transaction.
func (s *Service) CommitTorqJSON(ctx context.Context, doc reports.History, opt TorqImportOptions) (ImportResult, error) {
	if doc.Schema != SchemaTorqHistoryV1 {
		return ImportResult{}, apperr.BadRequest(ErrUnsupportedSchema)
	}

	// Pre-validate using a read-only resolver before starting a write transaction.
	preResolver, err := loadCategoryResolver(ctx, store.New(s.DB.Reader), opt.CanManageCategories)
	if err != nil {
		return ImportResult{}, err
	}
	parsed, err := s.validateTorqDoc(doc, opt, preResolver)
	if err != nil {
		return ImportResult{}, err
	}

	var result ImportResult
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		now := clock.Timestamp(s.Clock.Now())
		today := s.Clock.Today()

		resolver, err := loadCategoryResolver(ctx, q, opt.CanManageCategories)
		if err != nil {
			return err
		}

		v := parsed.vehicle
		veh, err := q.CreateVehicle(ctx, store.CreateVehicleParams{
			Make:              v.Make,
			Model:             v.Model,
			ChassisCode:       v.ChassisCode,
			ModelYear:         nullInt(v.ModelYear),
			EngineCode:        v.EngineCode,
			Vin:               nullStr(v.VIN),
			LicensePlate:      nullStr(v.LicensePlate),
			Hsn:               nullStrPtr(v.HSN),
			Tsn:               nullStrPtr(v.TSN),
			DisplacementCc:    nullInt(v.DisplacementCC),
			PowerKw:           nullInt(v.PowerKW),
			PowerW:            nullInt(v.PowerW),
			FuelType:          nullStrPtr(v.FuelType),
			OdometerUnit:      v.OdometerUnit,
			DisplacementUnit:  nullStrPtr(v.DisplacementUnit),
			PowerUnit:         nullStrPtr(v.PowerUnit),
			HasOdometer:       boolInt(v.HasOdometer),
			CurrentOdometerKm: v.OdometerKm,
			VehicleType:       v.VehicleType,
			CreatedBy:         sql.NullInt64{Int64: opt.UserID, Valid: opt.UserID > 0},
			CreatedAt:         now,
			UpdatedAt:         now,
		})
		if err != nil {
			return err
		}
		result.VehicleID = veh.ID
		result.Created.Vehicle = 1

		if opt.Grant != nil {
			if err := opt.Grant(ctx, tx, veh.ID); err != nil {
				return err
			}
		}

		if v.HasOdometer && v.OdometerKm > 0 {
			if _, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
				VehicleID:   veh.ID,
				ReadingDate: today,
				OdometerKm:  v.OdometerKm,
				Source:      vehicles.SourceInitial,
				CreatedAt:   now,
			}); err != nil {
				return err
			}
		}

		meterMap := make(map[int64]int64, len(v.HourMeters))
		for i, hm := range v.HourMeters {
			tenths := parsed.meterTenths[i]
			createdMeter, err := q.CreateHourMeter(ctx, store.CreateHourMeterParams{
				VehicleID:          veh.ID,
				Name:               strings.TrimSpace(hm.Name),
				CurrentHoursTenths: tenths,
				CreatedAt:          now,
				UpdatedAt:          now,
			})
			if err != nil {
				return err
			}
			if _, err := q.InsertHourMeterReading(ctx, store.InsertHourMeterReadingParams{
				HourMeterID: createdMeter.ID,
				ReadingDate: today,
				HoursTenths: tenths,
				Source:      vehicles.SourceInitial,
				CreatedAt:   now,
			}); err != nil {
				return err
			}
			meterMap[hm.ID] = createdMeter.ID
		}

		if err := q.CreateVehicleSpecs(ctx, store.CreateVehicleSpecsParams{VehicleID: veh.ID, UpdatedAt: now}); err != nil {
			return err
		}
		if err := writeVehicleSpecs(ctx, q, veh.ID, parsed.specs, now); err != nil {
			return err
		}

		for i, e := range parsed.entries {
			if _, err := q.CreateSpecEntry(ctx, store.CreateSpecEntryParams{
				VehicleID: veh.ID,
				Label:     strings.TrimSpace(e.Label),
				Value:     strings.TrimSpace(e.Value),
				SortOrder: int64(i + 1),
				CreatedAt: now,
				UpdatedAt: now,
			}); err != nil {
				return err
			}
			result.Created.SpecEntries++
		}

		seenPlanCat := make(map[int64]bool, len(parsed.servicePlan))
		planOrder := int64(0)
		for _, p := range parsed.servicePlan {
			cat, _, err := resolver.resolveOrCreate(ctx, q, p.CategoryKey, p.CategoryName, false)
			if err != nil {
				return err
			}
			// The plan moved from the archived combined brake category to
			// brake pads (#211); logged items keep it.
			if pads, ok := resolver.byKey["brake_pads"]; ok && cat.BuiltinKey.String == "brake_pads_rotors" {
				cat = pads
			}
			if seenPlanCat[cat.ID] {
				continue
			}
			seenPlanCat[cat.ID] = true
			if _, err := q.InsertServicePlanItem(ctx, store.InsertServicePlanItemParams{
				VehicleID:         veh.ID,
				ServiceCategoryID: cat.ID,
				IntervalKm:        nullInt(p.IntervalKm),
				IntervalMonths:    nullInt(p.IntervalMonths),
				IntervalHours:     nullInt(p.IntervalHours),
				Note:              strings.TrimSpace(p.Note),
				SortOrder:         planOrder,
				CreatedAt:         now,
				UpdatedAt:         now,
			}); err != nil {
				return err
			}
			planOrder++
			result.Created.ServicePlan++
		}

		for _, sl := range parsed.services {
			if err := s.insertTorqServiceLog(ctx, q, veh.ID, v.HasOdometer, sl, meterMap, resolver, opt.UserID, now); err != nil {
				return err
			}
			result.Created.ServiceLogs++
		}

		for _, rep := range parsed.repairs {
			if err := s.insertTorqRepair(ctx, q, veh.ID, v.HasOdometer, rep, meterMap, opt.UserID, now); err != nil {
				return err
			}
			result.Created.Repairs++
		}

		for _, acc := range parsed.accessories {
			if err := insertTorqAccessory(ctx, q, veh.ID, v.HasOdometer, acc, meterMap, opt.UserID, now); err != nil {
				return err
			}
			result.Created.Accessories++
		}

		if v.FuelLogging && opt.CanManageFuelLogging {
			if err := q.SetVehicleFuelLogging(ctx, store.SetVehicleFuelLoggingParams{FuelLogging: 1, UpdatedAt: now, ID: veh.ID}); err != nil {
				return err
			}
		}
		for _, f := range parsed.fillUps {
			if err := insertFillUp(ctx, q, store.CreateFuelFillUpParams{
				VehicleID:      veh.ID,
				FillDate:       f.Date,
				OdometerKm:     nullInt(f.OdometerKm),
				VolumeMl:       f.VolumeMl,
				PricePerLCents: nullFloat(f.PricePerLCents),
				TotalCostCents: nullInt(f.TotalCostCents),
				FullTank:       boolInt(f.FullTank),
				MissedPrevious: boolInt(f.MissedPrevious),
				Notes:          f.Notes,
				CreatedBy:      sql.NullInt64{Int64: opt.UserID, Valid: opt.UserID > 0},
				CreatedAt:      now,
				UpdatedAt:      now,
			}); err != nil {
				return err
			}
			result.Created.FillUps++
		}

		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

type resolvedServiceItem struct {
	categoryID            int64
	axle                  string
	name                  string
	brand                 string
	specification         string
	quantityMl            *int64
	quantityUnit          string
	oemPartNumber         string
	aftermarketPartNumber string
	costCents             *int64
	costType              string
}

func (s *Service) insertTorqServiceLog(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	sl reports.HistoryService,
	meterMap map[int64]int64,
	resolver *categoryResolver,
	userID int64,
	now string,
) error {
	recorded := hasOdometer && sl.OdometerRecorded
	km := sl.OdometerKm
	if !recorded {
		km = 0
	}
	extraCost := int64(0)
	if sl.ExtraCostCents != nil {
		extraCost = *sl.ExtraCostCents
	}

	createdLog, err := q.CreateServiceLog(ctx, store.CreateServiceLogParams{
		VehicleID:        vehicleID,
		ServiceDate:      strings.TrimSpace(sl.Date),
		OdometerKm:       km,
		OdometerRecorded: boolInt(recorded),
		Notes:            strings.TrimSpace(sl.Notes),
		ExtraCostCents:   extraCost,
		ExtraCostLabel:   strings.TrimSpace(sl.ExtraCostLabel),
		CreatedBy:        sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	if err != nil {
		return err
	}

	// Items of one category, axle and name (case-insensitive) are merged;
	// differently named items stay apart (#227).
	type catAxleKey struct {
		catID int64
		axle  string
		name  string
	}
	var merged []resolvedServiceItem
	indexByCat := make(map[catAxleKey]int, len(sl.Items))
	for _, it := range sl.Items {
		isFluid := it.CostType == servicelog.CostFluids || it.QuantityMl != nil
		cat, _, err := resolver.resolveOrCreate(ctx, q, it.CategoryKey, it.Category, isFluid)
		if err != nil {
			return err
		}
		axle := ""
		if it.Axle != nil {
			a := strings.TrimSpace(*it.Axle)
			if a == servicelog.AxleBoth || a == servicelog.AxleFront || a == servicelog.AxleRear {
				axle = a
			}
		}
		costType := strings.TrimSpace(it.CostType)
		if costType == "" {
			if cat.IsFluid == 1 {
				costType = servicelog.CostFluids
			} else {
				costType = servicelog.CostParts
			}
		}
		qUnit := ""
		if it.QuantityMl != nil {
			if it.QuantityUnit != nil && *it.QuantityUnit != "" {
				qUnit = *it.QuantityUnit
			} else {
				qUnit = "mL"
			}
		}
		spec := strings.TrimSpace(it.Specification)
		name := strings.TrimSpace(it.Name)
		brand := strings.TrimSpace(it.Brand)
		oem := strings.TrimSpace(it.OEMPartNumber)
		am := strings.TrimSpace(it.AftermarketPartNumber)

		key := catAxleKey{catID: cat.ID, axle: axle, name: strings.ToLower(name)}
		if idx, exists := indexByCat[key]; exists {
			existing := &merged[idx]
			if spec != "" {
				if existing.specification == "" {
					existing.specification = spec
				} else {
					existing.specification += "; " + spec
				}
			}
			if existing.brand == "" {
				existing.brand = brand
			}
			if existing.oemPartNumber == "" {
				existing.oemPartNumber = oem
			}
			if existing.aftermarketPartNumber == "" {
				existing.aftermarketPartNumber = am
			}
			if it.CostCents != nil {
				if existing.costCents == nil {
					v := *it.CostCents
					existing.costCents = &v
				} else {
					v := *existing.costCents + *it.CostCents
					existing.costCents = &v
				}
			}
			continue
		}

		var costCopy *int64
		if it.CostCents != nil {
			v := *it.CostCents
			costCopy = &v
		}
		indexByCat[key] = len(merged)
		merged = append(merged, resolvedServiceItem{
			categoryID:            cat.ID,
			axle:                  axle,
			name:                  name,
			brand:                 brand,
			specification:         spec,
			quantityMl:            it.QuantityMl,
			quantityUnit:          qUnit,
			oemPartNumber:         oem,
			aftermarketPartNumber: am,
			costCents:             costCopy,
			costType:              costType,
		})
	}

	for i, it := range merged {
		qty, unit := sql.NullInt64{}, sql.NullString{}
		if it.quantityMl != nil {
			qty = sql.NullInt64{Int64: *it.quantityMl, Valid: true}
			unit = sql.NullString{String: it.quantityUnit, Valid: true}
		}
		if err := q.InsertServiceLogItem(ctx, store.InsertServiceLogItemParams{
			ServiceLogID:          createdLog.ID,
			CategoryID:            it.categoryID,
			Brand:                 it.brand,
			Specification:         it.specification,
			QuantityMl:            qty,
			QuantityUnit:          unit,
			OemPartNumber:         it.oemPartNumber,
			AftermarketPartNumber: it.aftermarketPartNumber,
			CostCents:             nullInt(it.costCents),
			CostType:              it.costType,
			SortOrder:             int64(i + 1),
			Axle:                  sql.NullString{String: it.axle, Valid: it.axle != ""},
			Name:                  it.name,
		}); err != nil {
			return err
		}
	}

	if recorded {
		rid, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
			VehicleID:   vehicleID,
			ReadingDate: createdLog.ServiceDate,
			OdometerKm:  km,
			Source:      vehicles.SourceServiceLog,
			CreatedAt:   now,
		})
		if err != nil {
			return err
		}
		if err := q.LinkReadingToServiceLog(ctx, store.LinkReadingToServiceLogParams{
			ServiceLogID: sql.NullInt64{Int64: createdLog.ID, Valid: true},
			ID:           rid,
		}); err != nil {
			return err
		}
	}

	for _, mr := range sl.MeterReadings {
		tenths, _ := vehicles.HoursToTenths(mr.Hours)
		if _, err := q.InsertHourMeterReading(ctx, store.InsertHourMeterReadingParams{
			HourMeterID:  meterMap[mr.HourMeterID],
			ReadingDate:  createdLog.ServiceDate,
			HoursTenths:  tenths,
			Source:       vehicles.SourceServiceLog,
			ServiceLogID: sql.NullInt64{Int64: createdLog.ID, Valid: true},
			CreatedAt:    now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) insertTorqRepair(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	rep reports.HistoryRepair,
	meterMap map[int64]int64,
	userID int64,
	now string,
) error {
	recorded := hasOdometer && rep.OdometerRecorded
	km := rep.OdometerKm
	if !recorded {
		km = 0
	}
	completedOn := strings.TrimSpace(rep.CompletedOn)

	created, err := q.CreateRepair(ctx, store.CreateRepairParams{
		VehicleID:      vehicleID,
		Title:          strings.TrimSpace(rep.Title),
		Status:         repairs.StatusPlanned,
		Symptom:        strings.TrimSpace(rep.Symptom),
		RootCause:      strings.TrimSpace(rep.RootCause),
		ProcedureNotes: rep.Procedure,
		SpecialTools:   strings.TrimSpace(rep.SpecialTools),
		StartedOn:      nullStrPtr(trimOrNil(rep.StartedOn, false)),
		CreatedBy:      sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		return err
	}
	if _, err := q.SetRepairStatus(ctx, store.SetRepairStatusParams{
		Status:                     repairs.StatusCompleted,
		StartedOn:                  created.StartedOn,
		CompletedOn:                sql.NullString{String: completedOn, Valid: true},
		CompletionOdometerKm:       sql.NullInt64{Int64: km, Valid: true},
		CompletionOdometerRecorded: boolInt(recorded),
		UpdatedAt:                  now,
		ID:                         created.ID,
	}); err != nil {
		return err
	}

	seenCode := map[string]bool{}
	for _, code := range rep.FaultCodes {
		c := strings.ToUpper(strings.TrimSpace(code))
		if c == "" || seenCode[c] {
			continue
		}
		seenCode[c] = true
		if err := q.InsertFaultCode(ctx, store.InsertFaultCodeParams{RepairLogID: created.ID, Code: c}); err != nil {
			return err
		}
	}

	for i, ts := range rep.TorqueSpecs {
		if err := q.InsertTorqueSpec(ctx, store.InsertTorqueSpecParams{
			RepairLogID: created.ID,
			Label:       strings.TrimSpace(ts.Label),
			ValueNm:     ts.ValueNm,
			Note:        strings.TrimSpace(ts.Note),
			SortOrder:   int64(i + 1),
		}); err != nil {
			return err
		}
	}

	for _, p := range rep.Parts {
		qty := p.Quantity
		if qty == 0 {
			qty = 1
		}
		costType := strings.TrimSpace(p.CostType)
		if costType == "" {
			costType = "parts"
		}
		status := strings.TrimSpace(p.Status)
		if status == "" {
			status = "installed"
		}
		if _, err := q.CreatePart(ctx, store.CreatePartParams{
			RepairLogID:           created.ID,
			Name:                  strings.TrimSpace(p.Name),
			OemPartNumber:         strings.TrimSpace(p.OEMPartNumber),
			AftermarketBrand:      strings.TrimSpace(p.AftermarketBrand),
			AftermarketPartNumber: strings.TrimSpace(p.AftermarketPartNumber),
			Quantity:              qty,
			UnitCostCents:         nullInt(p.UnitCostCents),
			CostType:              costType,
			Status:                status,
			ParentID:              created.ID,
		}); err != nil {
			return err
		}
	}

	for _, wl := range rep.WorkLog {
		note := strings.TrimSpace(wl.Note)
		if note == "" {
			// Exports created with IncludeNotes: false omit work log notes while
			// preserving logged_on and duration_minutes; repair_work_log.note has
			// CHECK (length(trim(note)) >= 1).
			note = "-"
		}
		if _, err := q.CreateWorkLogEntry(ctx, store.CreateWorkLogEntryParams{
			RepairLogID:     created.ID,
			LoggedOn:        strings.TrimSpace(wl.LoggedOn),
			Note:            note,
			DurationMinutes: nullInt(wl.DurationMinutes),
			CreatedBy:       sql.NullInt64{Int64: userID, Valid: userID > 0},
			CreatedAt:       now,
			UpdatedAt:       now,
		}); err != nil {
			return err
		}
	}

	if recorded {
		rid, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
			VehicleID:   vehicleID,
			ReadingDate: completedOn,
			OdometerKm:  km,
			Source:      vehicles.SourceRepairCompletion,
			CreatedAt:   now,
		})
		if err != nil {
			return err
		}
		if err := q.LinkReadingToRepair(ctx, store.LinkReadingToRepairParams{
			RepairLogID: sql.NullInt64{Int64: created.ID, Valid: true},
			ID:          rid,
		}); err != nil {
			return err
		}
	}

	for _, mr := range rep.MeterReadings {
		tenths, _ := vehicles.HoursToTenths(mr.Hours)
		if _, err := q.InsertHourMeterReading(ctx, store.InsertHourMeterReadingParams{
			HourMeterID: meterMap[mr.HourMeterID],
			ReadingDate: completedOn,
			HoursTenths: tenths,
			Source:      vehicles.SourceRepairCompletion,
			RepairLogID: sql.NullInt64{Int64: created.ID, Valid: true},
			CreatedAt:   now,
		}); err != nil {
			return err
		}
	}
	return nil
}

func insertTorqAccessory(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	acc reports.HistoryAccessory,
	meterMap map[int64]int64,
	userID int64,
	now string,
) error {
	instOdo := acc.InstalledOdometerKm
	remOdo := acc.RemovedOdometerKm
	if !hasOdometer {
		instOdo, remOdo = nil, nil
	}
	instMeter, instTenths := sql.NullInt64{}, sql.NullInt64{}
	if len(acc.InstalledHours) > 0 {
		t, _ := vehicles.HoursToTenths(acc.InstalledHours[0].Hours)
		instMeter = sql.NullInt64{Int64: meterMap[acc.InstalledHours[0].HourMeterID], Valid: true}
		instTenths = sql.NullInt64{Int64: t, Valid: true}
	}
	remMeter, remTenths := sql.NullInt64{}, sql.NullInt64{}
	if len(acc.RemovedHours) > 0 {
		t, _ := vehicles.HoursToTenths(acc.RemovedHours[0].Hours)
		remMeter = sql.NullInt64{Int64: meterMap[acc.RemovedHours[0].HourMeterID], Valid: true}
		remTenths = sql.NullInt64{Int64: t, Valid: true}
	}

	_, err := q.CreateAccessory(ctx, store.CreateAccessoryParams{
		VehicleID:             vehicleID,
		Name:                  strings.TrimSpace(acc.Name),
		Manufacturer:          strings.TrimSpace(acc.Manufacturer),
		Model:                 strings.TrimSpace(acc.Model),
		PartNumber:            strings.TrimSpace(acc.PartNumber),
		Supplier:              strings.TrimSpace(acc.Supplier),
		PurchasedOn:           nullStrPtr(trimOrNil(acc.PurchasedOn, false)),
		InstalledOn:           strings.TrimSpace(acc.InstalledOn),
		RemovedOn:             nullStrPtr(trimOrNil(acc.RemovedOn, false)),
		WarrantyUntil:         nullStrPtr(trimOrNil(acc.WarrantyUntil, false)),
		InstalledOdometerKm:   nullInt(instOdo),
		InstalledHourMeterID:  instMeter,
		InstalledHoursTenths:  instTenths,
		PartCostCents:         nullInt(acc.PartCostCents),
		InstallationCostCents: nullInt(acc.InstallationCostCents),
		Notes:                 strings.TrimSpace(acc.Notes),
		CreatedBy:             sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:             now,
		UpdatedAt:             now,
		RefundCents:           nullInt(acc.RefundCents),
		RemovedOdometerKm:     nullInt(remOdo),
		RemovedHourMeterID:    remMeter,
		RemovedHoursTenths:    remTenths,
	})
	return err
}

func (s *Service) validateTorqDoc(doc reports.History, opt TorqImportOptions, resolver *categoryResolver) (parsedTorqDoc, error) {
	var v apperr.Validation
	today := s.Clock.Today()

	nv, idOmitted := normalizeTorqVehicle(doc.Vehicle, opt)
	validateTorqVehicle(&nv, s.Clock.Now().Year()+1, &v)

	meterIDs := make(map[int64]bool, len(nv.HourMeters))
	meterTenths := make([]int64, len(nv.HourMeters))
	if len(nv.HourMeters) > 1 {
		v.Add("hour_meters", "hour_meter.limit_reached")
	}
	for i, hm := range nv.HourMeters {
		p := "hour_meters." + strconv.Itoa(i) + "."
		name := strings.TrimSpace(hm.Name)
		n := utf8.RuneCountInString(name)
		v.Check(n < 1 || n > 40, p+"name", "validation.length")
		tenths, ok := vehicles.HoursToTenths(hm.CurrentHours)
		v.Check(!ok, p+"current_hours", "validation.range")
		meterTenths[i] = tenths
		meterIDs[hm.ID] = true
	}

	ps, specsPopulated := parseAndValidateSpecs(doc.Specs, &v)

	for i, e := range doc.Entries {
		p := "spec_entries." + strconv.Itoa(i) + "."
		label := strings.TrimSpace(e.Label)
		value := strings.TrimSpace(e.Value)
		n := utf8.RuneCountInString(label)
		v.Check(n < 1 || n > 80, p+"label", "validation.length")
		v.Check(utf8.RuneCountInString(value) > 2000, p+"value", "validation.length")
	}

	for i, sp := range doc.ServicePlan {
		p := "service_plan." + strconv.Itoa(i) + "."
		note := strings.TrimSpace(sp.Note)
		v.Check(utf8.RuneCountInString(note) > 200, p+"note", "validation.length")
		if sp.IntervalKm == nil && sp.IntervalMonths == nil && sp.IntervalHours == nil {
			v.Add(p+"interval_km", "validation.required")
		}
		v.Check(sp.IntervalKm != nil && (*sp.IntervalKm < 1 || *sp.IntervalKm > 1_000_000), p+"interval_km", "validation.range")
		v.Check(sp.IntervalMonths != nil && (*sp.IntervalMonths < 1 || *sp.IntervalMonths > 240), p+"interval_months", "validation.range")
		v.Check(sp.IntervalHours != nil && (*sp.IntervalHours < 1 || *sp.IntervalHours > 100_000), p+"interval_hours", "validation.range")
		resolver.plan(sp.CategoryKey, sp.CategoryName, &v, p+"category_name")
	}

	attachmentsCount := 0
	for i, sl := range doc.Services {
		p := "service_logs." + strconv.Itoa(i) + "."
		validateDate(&v, p+"service_date", sl.Date, today, false, true)
		if nv.HasOdometer && sl.OdometerRecorded {
			validateOdometer(&v, p+"odometer_km", sl.OdometerKm)
		}
		notes := strings.TrimSpace(sl.Notes)
		v.Check(utf8.RuneCountInString(notes) > 10000, p+"notes", "validation.length")
		validateCost(&v, p+"extra_cost_cents", sl.ExtraCostCents)
		extraLabel := strings.TrimSpace(sl.ExtraCostLabel)
		v.Check(utf8.RuneCountInString(extraLabel) > 120, p+"extra_cost_label", "validation.length")
		validateMeterReadings(&v, p+"meter_readings", sl.MeterReadings, meterIDs, !nv.HasOdometer)
		if len(sl.Items) == 0 {
			v.Add(p+"items", "validation.required")
		}
		for j, it := range sl.Items {
			ip := p + "items." + strconv.Itoa(j) + "."
			resolver.plan(it.CategoryKey, it.Category, &v, ip+"category")
			if it.CostType != "" {
				v.Check(it.CostType != servicelog.CostParts && it.CostType != servicelog.CostFluids, ip+"cost_type", "validation.invalid_choice")
			}
			if it.QuantityMl != nil {
				v.Check(*it.QuantityMl <= 0, ip+"quantity_ml", "validation.positive")
				if it.QuantityUnit != nil && *it.QuantityUnit != "" {
					v.Check(!slices.Contains(servicelog.QuantityUnits, *it.QuantityUnit), ip+"quantity_unit", "validation.invalid_choice")
				}
			}
			validateCost(&v, ip+"cost_cents", it.CostCents)
			v.Check(utf8.RuneCountInString(strings.TrimSpace(it.Name)) > 120, ip+"name", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(it.Brand)) > 120, ip+"brand", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(it.Specification)) > 120, ip+"specification", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(it.OEMPartNumber)) > 64, ip+"oem_part_number", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(it.AftermarketPartNumber)) > 64, ip+"aftermarket_part_number", "validation.length")
		}
		attachmentsCount += len(sl.Attachments)
	}

	for i, rep := range doc.Repairs {
		p := "repairs." + strconv.Itoa(i) + "."
		title := strings.TrimSpace(rep.Title)
		n := utf8.RuneCountInString(title)
		v.Check(n < 1 || n > 120, p+"title", "validation.length")
		started := ""
		if rep.StartedOn != nil {
			started = strings.TrimSpace(*rep.StartedOn)
		}
		validateDate(&v, p+"started_on", started, today, false, false)
		completed := strings.TrimSpace(rep.CompletedOn)
		validateDate(&v, p+"completed_on", completed, today, false, true)
		if started != "" && completed != "" {
			if _, ok1 := vehicles.ParseDate(started); ok1 {
				if _, ok2 := vehicles.ParseDate(completed); ok2 && completed < started {
					v.Add(p+"completed_on", "repair.completed_before_started")
				}
			}
		}
		if nv.HasOdometer && rep.OdometerRecorded {
			validateOdometer(&v, p+"completion_odometer_km", rep.OdometerKm)
		}
		validateMeterReadings(&v, p+"completion_meter_readings", rep.MeterReadings, meterIDs, !nv.HasOdometer)
		v.Check(utf8.RuneCountInString(strings.TrimSpace(rep.Symptom)) > 10000, p+"symptom", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(rep.RootCause)) > 10000, p+"root_cause", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(rep.SpecialTools)) > 10000, p+"special_tools", "validation.length")
		v.Check(utf8.RuneCountInString(rep.Procedure) > 50000, p+"procedure_notes", "validation.length")
		for _, code := range rep.FaultCodes {
			c := strings.ToUpper(strings.TrimSpace(code))
			v.Check(len(c) > 16, p+"fault_codes", "validation.length")
		}
		for _, ts := range rep.TorqueSpecs {
			label := strings.TrimSpace(ts.Label)
			note := strings.TrimSpace(ts.Note)
			ln := utf8.RuneCountInString(label)
			if ln < 1 || ln > 120 || ts.ValueNm <= 0 || utf8.RuneCountInString(note) > 200 {
				v.Add(p+"torque_specs", "repair.torque_spec_invalid")
			}
		}
		for j, pt := range rep.Parts {
			pp := p + "parts." + strconv.Itoa(j) + "."
			pn := utf8.RuneCountInString(strings.TrimSpace(pt.Name))
			v.Check(pn < 1 || pn > 120, pp+"name", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(pt.OEMPartNumber)) > 64, pp+"oem_part_number", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(pt.AftermarketBrand)) > 64, pp+"aftermarket_brand", "validation.length")
			v.Check(utf8.RuneCountInString(strings.TrimSpace(pt.AftermarketPartNumber)) > 64, pp+"aftermarket_part_number", "validation.length")
			qty := pt.Quantity
			if qty == 0 {
				qty = 1
			}
			v.Check(qty < 1 || qty > 1_000_000, pp+"quantity", "validation.range")
			validateCost(&v, pp+"unit_cost_cents", pt.UnitCostCents)
			if pt.CostType != "" {
				v.Check(pt.CostType != "parts" && pt.CostType != "fluids", pp+"cost_type", "validation.invalid_choice")
			}
			if pt.Status != "" {
				v.Check(!partStatuses[pt.Status], pp+"status", "validation.invalid_choice")
			}
		}
		for j, wl := range rep.WorkLog {
			wp := p + "work_log." + strconv.Itoa(j) + "."
			validateDate(&v, wp+"logged_on", wl.LoggedOn, today, false, true)
			v.Check(utf8.RuneCountInString(strings.TrimSpace(wl.Note)) > 10000, wp+"note", "validation.length")
			v.Check(wl.DurationMinutes != nil && (*wl.DurationMinutes < 1 || *wl.DurationMinutes > 1440), wp+"duration_minutes", "validation.range")
		}
		attachmentsCount += len(rep.Attachments)
	}

	for i, acc := range doc.Accessories {
		p := "accessories." + strconv.Itoa(i) + "."
		name := strings.TrimSpace(acc.Name)
		n := utf8.RuneCountInString(name)
		v.Check(n < 1 || n > 120, p+"name", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(acc.Manufacturer)) > 120, p+"manufacturer", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(acc.Model)) > 120, p+"model", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(acc.PartNumber)) > 64, p+"part_number", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(acc.Supplier)) > 120, p+"supplier", "validation.length")
		v.Check(utf8.RuneCountInString(strings.TrimSpace(acc.Notes)) > 10000, p+"notes", "validation.length")

		installed := strings.TrimSpace(acc.InstalledOn)
		validateDate(&v, p+"installed_on", installed, today, false, true)
		purchased := trimOrNil(acc.PurchasedOn, false)
		removed := trimOrNil(acc.RemovedOn, false)
		warranty := trimOrNil(acc.WarrantyUntil, false)
		if purchased != nil {
			validateDate(&v, p+"purchased_on", *purchased, today, false, false)
		}
		if removed != nil {
			validateDate(&v, p+"removed_on", *removed, today, false, false)
		}
		if warranty != nil {
			validateDate(&v, p+"warranty_until", *warranty, today, true, false)
		}
		if _, ok := vehicles.ParseDate(installed); ok {
			if purchased != nil {
				if _, ok2 := vehicles.ParseDate(*purchased); ok2 && *purchased > installed {
					v.Add(p+"purchased_on", "validation.range")
				}
			}
			if removed != nil {
				if _, ok2 := vehicles.ParseDate(*removed); ok2 && *removed < installed {
					v.Add(p+"removed_on", "validation.range")
				}
			}
		}
		if nv.HasOdometer {
			if acc.InstalledOdometerKm != nil {
				validateOdometer(&v, p+"installed_odometer_km", *acc.InstalledOdometerKm)
			}
			if acc.RemovedOdometerKm != nil {
				validateOdometer(&v, p+"removed_odometer_km", *acc.RemovedOdometerKm)
			}
		}
		validateCost(&v, p+"part_cost_cents", acc.PartCostCents)
		validateCost(&v, p+"installation_cost_cents", acc.InstallationCostCents)
		validateCost(&v, p+"refund_cents", acc.RefundCents)
		if len(acc.InstalledHours) > 1 {
			v.Add(p+"installed_meter_readings", "validation.invalid_choice")
		} else {
			validateMeterReadings(&v, p+"installed_meter_readings", acc.InstalledHours, meterIDs, false)
		}
		if len(acc.RemovedHours) > 1 {
			v.Add(p+"removed_meter_readings", "validation.invalid_choice")
		} else {
			validateMeterReadings(&v, p+"removed_meter_readings", acc.RemovedHours, meterIDs, false)
		}
		if removed == nil && (acc.RefundCents != nil || (nv.HasOdometer && acc.RemovedOdometerKm != nil) || len(acc.RemovedHours) > 0) {
			v.Add(p+"removed_on", "validation.required")
		}
		attachmentsCount += len(acc.Attachments)
	}

	fillUps := make([]reports.HistoryFillUp, 0, len(doc.FillUps))
	for i, f := range doc.FillUps {
		fillUps = append(fillUps, validateTorqFillUp(&v, "fill_ups."+strconv.Itoa(i)+".", f, nv.HasOdometer, today))
	}

	if err := v.Err(); err != nil {
		return parsedTorqDoc{}, err
	}

	return parsedTorqDoc{
		vehicle:          nv,
		specs:            ps,
		specsPopulated:   specsPopulated,
		entries:          doc.Entries,
		servicePlan:      doc.ServicePlan,
		services:         doc.Services,
		repairs:          doc.Repairs,
		accessories:      doc.Accessories,
		fillUps:          fillUps,
		meterIDs:         meterIDs,
		meterTenths:      meterTenths,
		attachmentsCount: attachmentsCount,
		vehicleIDsOmit:   idOmitted,
	}, nil
}

// validateTorqFillUp checks a fill-up with the limits of fuel.Service and
// returns it normalized: notes trimmed, the odometer dropped for vehicles
// without one, and the missing one of price and total derived.
func validateTorqFillUp(v *apperr.Validation, p string, f reports.HistoryFillUp, hasOdometer bool, today string) reports.HistoryFillUp {
	f.Date = strings.TrimSpace(f.Date)
	validateDate(v, p+"date", f.Date, today, false, true)
	if !hasOdometer {
		f.OdometerKm = nil
	}
	if f.OdometerKm != nil {
		validateOdometer(v, p+"odometer_km", *f.OdometerKm)
	}
	if f.VolumeMl <= 0 {
		v.Add(p+"volume_ml", "validation.positive")
	} else {
		v.Check(f.VolumeMl > fuel.MaxVolumeMl, p+"volume_ml", "validation.range")
	}
	priceOK, totalOK := true, true
	if pr := f.PricePerLCents; pr != nil {
		switch {
		case math.IsNaN(*pr) || math.IsInf(*pr, 0) || *pr > fuel.MaxPricePerLCents:
			v.Add(p+"price_per_l_cents", "validation.range")
			priceOK = false
		case *pr < 0:
			v.Add(p+"price_per_l_cents", "validation.non_negative")
			priceOK = false
		}
	}
	if t := f.TotalCostCents; t != nil {
		switch {
		case *t < 0:
			v.Add(p+"total_cost_cents", "validation.non_negative")
			totalOK = false
		case *t > fuel.MaxTotalCostCents:
			v.Add(p+"total_cost_cents", "validation.range")
			totalOK = false
		}
	}
	f.Notes = strings.TrimSpace(f.Notes)
	v.Check(utf8.RuneCountInString(f.Notes) > fuel.MaxNotesLength, p+"notes", "validation.length")

	if f.VolumeMl > 0 && f.VolumeMl <= fuel.MaxVolumeMl && priceOK && totalOK {
		switch {
		case f.PricePerLCents != nil && f.TotalCostCents == nil:
			total := fuel.TotalFromPrice(*f.PricePerLCents, f.VolumeMl)
			v.Check(total > fuel.MaxTotalCostCents, p+"price_per_l_cents", "validation.range")
			f.TotalCostCents = &total
		case f.PricePerLCents == nil && f.TotalCostCents != nil:
			price := fuel.PriceFromTotal(*f.TotalCostCents, f.VolumeMl)
			v.Check(price > fuel.MaxPricePerLCents, p+"total_cost_cents", "validation.range")
			f.PricePerLCents = &price
		}
	}
	return f
}

func validateMeterReadings(v *apperr.Validation, field string, readings []reports.HistoryReading, meterIDs map[int64]bool, required bool) {
	seen := make(map[int64]bool, len(readings))
	for _, r := range readings {
		if !meterIDs[r.HourMeterID] || seen[r.HourMeterID] {
			v.Add(field, "validation.invalid_choice")
		}
		if _, ok := vehicles.HoursToTenths(r.Hours); !ok {
			v.Add(field, "validation.range")
		}
		seen[r.HourMeterID] = true
	}
	v.Check(required && len(readings) == 0, field, "validation.required")
}

func normalizeTorqVehicle(hv reports.HistoryVehicle, opt TorqImportOptions) (normalizedVehicle, bool) {
	nv := normalizedVehicle{
		VehicleType:      strings.TrimSpace(hv.VehicleType),
		Make:             strings.TrimSpace(hv.Make),
		Model:            strings.TrimSpace(hv.Model),
		ChassisCode:      strings.TrimSpace(hv.ChassisCode),
		ModelYear:        hv.ModelYear,
		EngineCode:       strings.TrimSpace(hv.EngineCode),
		HSN:              trimOrNil(hv.HSN, false),
		TSN:              trimOrNil(hv.TSN, true),
		DisplacementCC:   hv.DisplacementCC,
		PowerKW:          hv.PowerKW,
		PowerW:           hv.PowerW,
		FuelType:         trimOrNil(hv.FuelType, false),
		OdometerUnit:     strings.TrimSpace(hv.OdometerUnit),
		DisplacementUnit: trimOrNil(hv.DisplacementUnit, false),
		PowerUnit:        trimOrNil(hv.PowerUnit, false),
		HasOdometer:      hv.HasOdometer,
		OdometerKm:       hv.CurrentOdometerKm,
		HourMeters:       hv.HourMeters,
		FuelLogging:      hv.FuelLogging,
	}
	if nv.VehicleType == "" {
		nv.VehicleType = vehicles.TypeCar
	}
	if nv.OdometerUnit == "" {
		if opt.DefaultOdometerUnit != "" {
			nv.OdometerUnit = opt.DefaultOdometerUnit
		} else {
			nv.OdometerUnit = "km"
		}
	}
	if !nv.HasOdometer {
		nv.OdometerKm = 0
	}
	switch {
	case nv.PowerW != nil:
		kw := max(1, (*nv.PowerW+500)/1000)
		nv.PowerKW = &kw
	case nv.PowerKW != nil:
		w := *nv.PowerKW * 1000
		nv.PowerW = &w
	}

	rawVIN := ""
	if hv.VIN != nil {
		rawVIN = strings.ToUpper(strings.TrimSpace(*hv.VIN))
	}
	rawPlate := ""
	if hv.LicensePlate != nil {
		rawPlate = strings.TrimSpace(*hv.LicensePlate)
	}
	var omitted bool
	if !opt.IncludeVehicleIDs {
		omitted = rawVIN != "" || rawPlate != ""
	} else {
		nv.VIN = rawVIN
		nv.LicensePlate = rawPlate
	}
	return nv, omitted
}

func validateTorqVehicle(nv *normalizedVehicle, maxYear int, v *apperr.Validation) {
	n := utf8.RuneCountInString(nv.Make)
	v.Check(n < 1 || n > 64, "make", "validation.length")
	n = utf8.RuneCountInString(nv.Model)
	v.Check(n < 1 || n > 64, "model", "validation.length")
	v.Check(utf8.RuneCountInString(nv.ChassisCode) > 32, "chassis_code", "validation.length")
	v.Check(utf8.RuneCountInString(nv.EngineCode) > 32, "engine_code", "validation.length")
	if nv.ModelYear != nil {
		v.Check(*nv.ModelYear < 1886 || *nv.ModelYear > int64(maxYear), "model_year", "validation.range")
	}
	v.Check(nv.VIN != "" && !vinRe.MatchString(nv.VIN), "vin", "validation.vin")
	v.Check(utf8.RuneCountInString(nv.LicensePlate) > 16, "license_plate", "validation.length")
	v.Check(nv.HSN != nil && !hsnRe.MatchString(*nv.HSN), "hsn", "vehicle.hsn_invalid")
	v.Check(nv.TSN != nil && !tsnRe.MatchString(*nv.TSN), "tsn", "vehicle.tsn_invalid")
	v.Check(nv.DisplacementCC != nil && (*nv.DisplacementCC < 1 || *nv.DisplacementCC > 20000), "displacement_cc", "vehicle.displacement_out_of_range")
	v.Check(nv.PowerKW != nil && (*nv.PowerKW < 1 || *nv.PowerKW > 2000), "power_kw", "vehicle.power_out_of_range")
	v.Check(nv.PowerW != nil && (*nv.PowerW < 1 || *nv.PowerW > 2_000_000), "power_w", "vehicle.power_out_of_range")
	v.Check(!slices.Contains(vehicles.OdometerUnits, nv.OdometerUnit), "odometer_unit", "validation.invalid_choice")
	v.Check(!slices.Contains(vehicles.Types, nv.VehicleType), "vehicle_type", "validation.invalid_choice")
	v.Check(nv.DisplacementUnit != nil && !slices.Contains(vehicles.DisplacementUnits, *nv.DisplacementUnit), "displacement_unit", "validation.invalid_choice")
	v.Check(nv.PowerUnit != nil && !slices.Contains(vehicles.PowerUnits, *nv.PowerUnit), "power_unit", "validation.invalid_choice")
	v.Check(nv.FuelType != nil && !slices.Contains(vehicles.FuelTypes, *nv.FuelType), "fuel_type", "vehicle.fuel_type_invalid")
	validateOdometer(v, "current_odometer_km", nv.OdometerKm)
	v.Check(!nv.HasOdometer && len(nv.HourMeters) == 0, "hour_meters", "vehicle.tracking_required")
}

func parseAndValidateSpecs(raw map[string]any, v *apperr.Validation) (parsedSpecs, int) {
	var ps parsedSpecs
	populated := 0
	if len(raw) == 0 {
		return ps, 0
	}

	readStr := func(key string) string {
		val, ok := raw[key]
		if !ok || val == nil {
			return ""
		}
		var s string
		switch x := val.(type) {
		case string:
			s = x
		case *string:
			if x != nil {
				s = *x
			}
		default:
			v.Add("specs."+key, "validation.invalid_choice")
			return ""
		}
		s = strings.TrimSpace(s)
		if s != "" {
			populated++
		}
		return s
	}
	readStrPtr := func(key string) *string {
		s := readStr(key)
		if s == "" {
			return nil
		}
		return &s
	}
	readIntPtr := func(key string) *int64 {
		val, ok := raw[key]
		if !ok || val == nil {
			return nil
		}
		var n int64
		switch x := val.(type) {
		case int64:
			n = x
		case *int64:
			if x == nil {
				return nil
			}
			n = *x
		case int:
			n = int64(x)
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) || math.Trunc(x) != x {
				v.Add("specs."+key, "validation.range")
				return nil
			}
			n = int64(x)
		case json.Number:
			i, err := x.Int64()
			if err != nil {
				v.Add("specs."+key, "validation.range")
				return nil
			}
			n = i
		default:
			v.Add("specs."+key, "validation.range")
			return nil
		}
		populated++
		return &n
	}
	readFloatPtr := func(key string) *float64 {
		val, ok := raw[key]
		if !ok || val == nil {
			return nil
		}
		var f float64
		switch x := val.(type) {
		case float64:
			f = x
		case *float64:
			if x == nil {
				return nil
			}
			f = *x
		case int64:
			f = float64(x)
		case int:
			f = float64(x)
		case json.Number:
			parsed, err := x.Float64()
			if err != nil {
				v.Add("specs."+key, "validation.range")
				return nil
			}
			f = parsed
		default:
			v.Add("specs."+key, "validation.range")
			return nil
		}
		if math.IsNaN(f) || math.IsInf(f, 0) {
			v.Add("specs."+key, "validation.range")
			return nil
		}
		populated++
		return &f
	}

	ps.top = vehicles.Specs{
		EngineOilViscosity:          readStr("engine_oil_viscosity"),
		EngineOilSpec:               readStr("engine_oil_spec"),
		EngineOilCapacityMl:         readIntPtr("engine_oil_capacity_ml"),
		TransmissionFluidSpec:       readStr("transmission_fluid_spec"),
		TransmissionFluidCapacityMl: readIntPtr("transmission_fluid_capacity_ml"),
		DifferentialFluidSpec:       readStr("differential_fluid_spec"),
		DifferentialFluidCapacityMl: readIntPtr("differential_fluid_capacity_ml"),
		BrakeFluidSpec:              readStr("brake_fluid_spec"),
		BrakeFluidCapacityMl:        readIntPtr("brake_fluid_capacity_ml"),
		CoolantSpec:                 readStr("coolant_spec"),
		CoolantCapacityMl:           readIntPtr("coolant_capacity_ml"),
		WheelLugTorqueNm:            readFloatPtr("wheel_lug_torque_nm"),
		TirePressureFrontBar:        readFloatPtr("tire_pressure_front_bar"),
		TirePressureRearBar:         readFloatPtr("tire_pressure_rear_bar"),
		TirePressureFrontMaxBar:     readFloatPtr("tire_pressure_front_max_bar"),
		TirePressureRearMaxBar:      readFloatPtr("tire_pressure_rear_max_bar"),
	}
	ps.moto = vehicles.MotorcycleSpecs{
		FinalDrive:                 readStrPtr("final_drive"),
		SprocketFrontTeeth:         readIntPtr("sprocket_front_teeth"),
		SprocketRearTeeth:          readIntPtr("sprocket_rear_teeth"),
		ChainSize:                  readStr("chain_size"),
		ChainLinks:                 readIntPtr("chain_links"),
		ForkOilSpec:                readStr("fork_oil_spec"),
		ForkOilCapacityMl:          readIntPtr("fork_oil_capacity_ml"),
		ValveClearanceIntakeMinMm:  readFloatPtr("valve_clearance_intake_min_mm"),
		ValveClearanceIntakeMaxMm:  readFloatPtr("valve_clearance_intake_max_mm"),
		ValveClearanceExhaustMinMm: readFloatPtr("valve_clearance_exhaust_min_mm"),
		ValveClearanceExhaustMaxMm: readFloatPtr("valve_clearance_exhaust_max_mm"),
	}
	ps.parts = vehicles.PartsSpecs{
		TireSizeFront:       readStr("tire_size_front"),
		TireSizeRear:        readStr("tire_size_rear"),
		SparkPlugType:       readStr("spark_plug_type"),
		SparkPlugGapMinMm:   readFloatPtr("spark_plug_gap_min_mm"),
		SparkPlugGapMaxMm:   readFloatPtr("spark_plug_gap_max_mm"),
		SparkPlugCount:      readIntPtr("spark_plug_count"),
		OilFilterPartNumber: readStr("oil_filter_part_number"),
	}
	ps.suspension = vehicles.SuspensionSpecs{
		PreloadFront:           readStr("preload_front"),
		PreloadRear:            readStr("preload_rear"),
		CompressionFrontClicks: readIntPtr("compression_front_clicks"),
		CompressionRearClicks:  readIntPtr("compression_rear_clicks"),
		ReboundFrontClicks:     readIntPtr("rebound_front_clicks"),
		ReboundRearClicks:      readIntPtr("rebound_rear_clicks"),
		SagFrontMm:             readFloatPtr("sag_front_mm"),
		SagRearMm:              readFloatPtr("sag_rear_mm"),
	}

	// Validate using the same rules as internal/vehicles/specs.go.
	for field, ml := range map[string]*int64{
		"engine_oil_capacity_ml":         ps.top.EngineOilCapacityMl,
		"transmission_fluid_capacity_ml": ps.top.TransmissionFluidCapacityMl,
		"differential_fluid_capacity_ml": ps.top.DifferentialFluidCapacityMl,
		"brake_fluid_capacity_ml":        ps.top.BrakeFluidCapacityMl,
		"coolant_capacity_ml":            ps.top.CoolantCapacityMl,
	} {
		v.Check(ml != nil && *ml <= 0, "specs."+field, "validation.positive")
	}
	v.Check(ps.top.WheelLugTorqueNm != nil && *ps.top.WheelLugTorqueNm <= 0, "specs.wheel_lug_torque_nm", "validation.positive")
	for field, bar := range map[string]*float64{
		"tire_pressure_front_bar":     ps.top.TirePressureFrontBar,
		"tire_pressure_rear_bar":      ps.top.TirePressureRearBar,
		"tire_pressure_front_max_bar": ps.top.TirePressureFrontMaxBar,
		"tire_pressure_rear_max_bar":  ps.top.TirePressureRearMaxBar,
	} {
		v.Check(bar != nil && (*bar <= 0 || *bar > 10), "specs."+field, "validation.range")
	}
	for field, r := range map[string][2]*float64{
		"tire_pressure_front_max_bar": {ps.top.TirePressureFrontBar, ps.top.TirePressureFrontMaxBar},
		"tire_pressure_rear_max_bar":  {ps.top.TirePressureRearBar, ps.top.TirePressureRearMaxBar},
	} {
		v.Check(r[1] != nil && (r[0] == nil || *r[1] < *r[0]), "specs."+field, "validation.range")
	}
	for field, str := range map[string]string{
		"engine_oil_viscosity":    ps.top.EngineOilViscosity,
		"engine_oil_spec":         ps.top.EngineOilSpec,
		"transmission_fluid_spec": ps.top.TransmissionFluidSpec,
		"differential_fluid_spec": ps.top.DifferentialFluidSpec,
		"brake_fluid_spec":        ps.top.BrakeFluidSpec,
		"coolant_spec":            ps.top.CoolantSpec,
		"fork_oil_spec":           ps.moto.ForkOilSpec,
	} {
		v.Check(utf8.RuneCountInString(str) > 120, "specs."+field, "validation.length")
	}
	v.Check(ps.moto.FinalDrive != nil && !slices.Contains(vehicles.FinalDrives, *ps.moto.FinalDrive), "specs.final_drive", "validation.invalid_choice")
	for field, r := range map[string]struct {
		n        *int64
		min, max int64
	}{
		"sprocket_front_teeth": {ps.moto.SprocketFrontTeeth, 5, 99},
		"sprocket_rear_teeth":  {ps.moto.SprocketRearTeeth, 10, 150},
		"chain_links":          {ps.moto.ChainLinks, 20, 300},
		"fork_oil_capacity_ml": {ps.moto.ForkOilCapacityMl, 1, 5000},
		"spark_plug_count":     {ps.parts.SparkPlugCount, 1, 24},
	} {
		v.Check(r.n != nil && (*r.n < r.min || *r.n > r.max), "specs."+field, "validation.range")
	}
	for field, r := range map[string][2]*float64{
		"valve_clearance_intake":  {ps.moto.ValveClearanceIntakeMinMm, ps.moto.ValveClearanceIntakeMaxMm},
		"valve_clearance_exhaust": {ps.moto.ValveClearanceExhaustMinMm, ps.moto.ValveClearanceExhaustMaxMm},
	} {
		v.Check(r[0] != nil && (*r[0] <= 0 || *r[0] > 2), "specs."+field+"_min_mm", "validation.range")
		v.Check(r[1] != nil && (*r[1] <= 0 || *r[1] > 2 || r[0] == nil || *r[1] < *r[0]), "specs."+field+"_max_mm", "validation.range")
	}
	v.Check(utf8.RuneCountInString(ps.moto.ChainSize) > 40, "specs.chain_size", "validation.length")
	v.Check(utf8.RuneCountInString(ps.parts.TireSizeFront) > 40, "specs.tire_size_front", "validation.length")
	v.Check(utf8.RuneCountInString(ps.parts.TireSizeRear) > 40, "specs.tire_size_rear", "validation.length")
	v.Check(utf8.RuneCountInString(ps.parts.SparkPlugType) > 60, "specs.spark_plug_type", "validation.length")
	v.Check(utf8.RuneCountInString(ps.parts.OilFilterPartNumber) > 60, "specs.oil_filter_part_number", "validation.length")
	v.Check(ps.parts.SparkPlugGapMinMm != nil && (*ps.parts.SparkPlugGapMinMm <= 0 || *ps.parts.SparkPlugGapMinMm > 3), "specs.spark_plug_gap_min_mm", "validation.range")
	v.Check(ps.parts.SparkPlugGapMaxMm != nil && (*ps.parts.SparkPlugGapMaxMm <= 0 || *ps.parts.SparkPlugGapMaxMm > 3 ||
		ps.parts.SparkPlugGapMinMm == nil || *ps.parts.SparkPlugGapMaxMm < *ps.parts.SparkPlugGapMinMm), "specs.spark_plug_gap_max_mm", "validation.range")
	v.Check(utf8.RuneCountInString(ps.suspension.PreloadFront) > 40, "specs.preload_front", "validation.length")
	v.Check(utf8.RuneCountInString(ps.suspension.PreloadRear) > 40, "specs.preload_rear", "validation.length")
	for field, n := range map[string]*int64{
		"compression_front_clicks": ps.suspension.CompressionFrontClicks,
		"compression_rear_clicks":  ps.suspension.CompressionRearClicks,
		"rebound_front_clicks":     ps.suspension.ReboundFrontClicks,
		"rebound_rear_clicks":      ps.suspension.ReboundRearClicks,
	} {
		v.Check(n != nil && (*n < 0 || *n > 60), "specs."+field, "validation.range")
	}
	for field, mm := range map[string]*float64{
		"sag_front_mm": ps.suspension.SagFrontMm,
		"sag_rear_mm":  ps.suspension.SagRearMm,
	} {
		v.Check(mm != nil && (*mm <= 0 || *mm > 200), "specs."+field, "validation.range")
	}
	return ps, populated
}

func writeVehicleSpecs(ctx context.Context, q *store.Queries, vehicleID int64, ps parsedSpecs, now string) error {
	if _, err := q.UpdateVehicleSpecs(ctx, store.UpdateVehicleSpecsParams{
		EngineOilViscosity:          ps.top.EngineOilViscosity,
		EngineOilSpec:               ps.top.EngineOilSpec,
		EngineOilCapacityMl:         nullInt(ps.top.EngineOilCapacityMl),
		TransmissionFluidSpec:       ps.top.TransmissionFluidSpec,
		TransmissionFluidCapacityMl: nullInt(ps.top.TransmissionFluidCapacityMl),
		DifferentialFluidSpec:       ps.top.DifferentialFluidSpec,
		DifferentialFluidCapacityMl: nullInt(ps.top.DifferentialFluidCapacityMl),
		BrakeFluidSpec:              ps.top.BrakeFluidSpec,
		BrakeFluidCapacityMl:        nullInt(ps.top.BrakeFluidCapacityMl),
		CoolantSpec:                 ps.top.CoolantSpec,
		CoolantCapacityMl:           nullInt(ps.top.CoolantCapacityMl),
		WheelLugTorqueNm:            nullFloat(ps.top.WheelLugTorqueNm),
		TirePressureFrontBar:        nullFloat(ps.top.TirePressureFrontBar),
		TirePressureRearBar:         nullFloat(ps.top.TirePressureRearBar),
		TirePressureFrontMaxBar:     nullFloat(ps.top.TirePressureFrontMaxBar),
		TirePressureRearMaxBar:      nullFloat(ps.top.TirePressureRearMaxBar),
		SpecsMeta:                   "{}",
		UpdatedAt:                   now,
		VehicleID:                   vehicleID,
	}); err != nil {
		return err
	}
	if _, err := q.UpdateMotorcycleSpecs(ctx, store.UpdateMotorcycleSpecsParams{
		FinalDrive:                 nullStrPtr(ps.moto.FinalDrive),
		SprocketFrontTeeth:         nullInt(ps.moto.SprocketFrontTeeth),
		SprocketRearTeeth:          nullInt(ps.moto.SprocketRearTeeth),
		ChainSize:                  ps.moto.ChainSize,
		ChainLinks:                 nullInt(ps.moto.ChainLinks),
		ForkOilSpec:                ps.moto.ForkOilSpec,
		ForkOilCapacityMl:          nullInt(ps.moto.ForkOilCapacityMl),
		ValveClearanceIntakeMinMm:  nullFloat(ps.moto.ValveClearanceIntakeMinMm),
		ValveClearanceIntakeMaxMm:  nullFloat(ps.moto.ValveClearanceIntakeMaxMm),
		ValveClearanceExhaustMinMm: nullFloat(ps.moto.ValveClearanceExhaustMinMm),
		ValveClearanceExhaustMaxMm: nullFloat(ps.moto.ValveClearanceExhaustMaxMm),
		VehicleID:                  vehicleID,
	}); err != nil {
		return err
	}
	if _, err := q.UpdatePartsSpecs(ctx, store.UpdatePartsSpecsParams{
		TireSizeFront:       ps.parts.TireSizeFront,
		TireSizeRear:        ps.parts.TireSizeRear,
		SparkPlugType:       ps.parts.SparkPlugType,
		SparkPlugGapMinMm:   nullFloat(ps.parts.SparkPlugGapMinMm),
		SparkPlugGapMaxMm:   nullFloat(ps.parts.SparkPlugGapMaxMm),
		SparkPlugCount:      nullInt(ps.parts.SparkPlugCount),
		OilFilterPartNumber: ps.parts.OilFilterPartNumber,
		VehicleID:           vehicleID,
	}); err != nil {
		return err
	}
	if _, err := q.UpdateSuspensionSpecs(ctx, store.UpdateSuspensionSpecsParams{
		PreloadFront:           ps.suspension.PreloadFront,
		PreloadRear:            ps.suspension.PreloadRear,
		CompressionFrontClicks: nullInt(ps.suspension.CompressionFrontClicks),
		CompressionRearClicks:  nullInt(ps.suspension.CompressionRearClicks),
		ReboundFrontClicks:     nullInt(ps.suspension.ReboundFrontClicks),
		ReboundRearClicks:      nullInt(ps.suspension.ReboundRearClicks),
		SagFrontMm:             nullFloat(ps.suspension.SagFrontMm),
		SagRearMm:              nullFloat(ps.suspension.SagRearMm),
		VehicleID:              vehicleID,
	}); err != nil {
		return err
	}
	return nil
}
