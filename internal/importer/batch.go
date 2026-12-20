package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/fuel"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/servicelog"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Batch kind identifiers used in preview errors and duplicate hits.
const (
	BatchKindService   = "service"
	BatchKindRepair    = "repair"
	BatchKindAccessory = "accessory"
	BatchKindFillUp    = "fill_up"
)

// BatchImportOptions controls permissions and attribution for batch imports.
type BatchImportOptions struct {
	UserID              int64
	CanManageCategories bool
	// CanEnableFuelLogging allows switching on the vehicle's fuel logging
	// when fill-ups are imported while it is off.
	CanEnableFuelLogging bool
}

type validatedRowError struct {
	err      RowError
	sliceIdx int
}

type validatedBatch struct {
	counts       BatchCounts
	errors       []validatedRowError
	serviceCatID []int64 // resolved DB category_id per service row (0 if new custom category)
	maxKm        *int64
}

// PreviewBatch validates a strictly-metric batch import against vehicleID,
// checks existing records for likely duplicates, and computes the resulting
// odometer update without writing to the database.
func (s *Service) PreviewBatch(ctx context.Context, vehicleID int64, req BatchImportRequest, opt BatchImportOptions) (BatchImportPreview, error) {
	q := store.New(s.DB.Reader)
	veh, err := vehicles.Get(ctx, q, vehicleID)
	if err != nil {
		return BatchImportPreview{}, err
	}
	if err := validateBatchBounds(req); err != nil {
		return BatchImportPreview{}, err
	}
	enableFuel, err := fuelLoggingSwitch(veh, req, opt)
	if err != nil {
		return BatchImportPreview{}, err
	}

	resolver, err := loadCategoryResolver(ctx, q, opt.CanManageCategories)
	if err != nil {
		return BatchImportPreview{}, err
	}

	catCache := newCategoryIDCache(q)
	val, err := validateBatchRows(ctx, req, resolver, catCache, s.Clock.Today())
	if err != nil {
		return BatchImportPreview{}, err
	}

	dups, err := detectBatchDuplicates(ctx, q, veh, req, val)
	if err != nil {
		return BatchImportPreview{}, err
	}

	rowErrs := make([]RowError, len(val.errors))
	for i, e := range val.errors {
		rowErrs[i] = e.err
	}

	var odoUpdate *int64
	if veh.HasOdometer == 1 && val.maxKm != nil && *val.maxKm > veh.CurrentOdometerKm {
		km := *val.maxKm
		odoUpdate = &km
	}

	return BatchImportPreview{
		ValidCounts:      val.counts,
		Duplicates:       dups,
		Errors:           rowErrs,
		OdometerUpdateKm: odoUpdate,

		FuelLoggingWillEnable: enableFuel,
	}, nil
}

// CommitBatch validates all rows in req and atomically inserts services,
// completed repairs, and accessories onto vehicleID inside a single SQLite
// transaction. If any row fails validation, nothing is written.
func (s *Service) CommitBatch(ctx context.Context, vehicleID int64, req BatchImportRequest, opt BatchImportOptions) (ImportResult, error) {
	reader := store.New(s.DB.Reader)
	preVeh, err := vehicles.Get(ctx, reader, vehicleID)
	if err != nil {
		return ImportResult{}, err
	}
	if err := validateBatchBounds(req); err != nil {
		return ImportResult{}, err
	}
	if _, err := fuelLoggingSwitch(preVeh, req, opt); err != nil {
		return ImportResult{}, err
	}

	preResolver, err := loadCategoryResolver(ctx, reader, opt.CanManageCategories)
	if err != nil {
		return ImportResult{}, err
	}
	preCache := newCategoryIDCache(reader)
	val, err := validateBatchRows(ctx, req, preResolver, preCache, s.Clock.Today())
	if err != nil {
		return ImportResult{}, err
	}
	if len(val.errors) > 0 {
		var v apperr.Validation
		for _, item := range val.errors {
			v.Add(batchErrorField(item.err.Kind, item.sliceIdx, item.err.Field), item.err.Code)
		}
		return ImportResult{}, v.Err()
	}

	var res ImportResult
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		resolver, err := loadCategoryResolver(ctx, q, opt.CanManageCategories)
		if err != nil {
			return err
		}
		catCache := newCategoryIDCache(q)
		now := clock.Timestamp(s.Clock.Now())
		hasOdometer := veh.HasOdometer == 1

		enableFuel, err := fuelLoggingSwitch(veh, req, opt)
		if err != nil {
			return err
		}
		if enableFuel {
			if err := q.SetVehicleFuelLogging(ctx, store.SetVehicleFuelLoggingParams{
				FuelLogging: 1, UpdatedAt: now, ID: vehicleID,
			}); err != nil {
				return err
			}
			res.FuelLoggingEnabled = true
		}

		for _, row := range req.Services {
			if err := insertBatchService(ctx, q, vehicleID, hasOdometer, row, resolver, catCache, opt.UserID, now); err != nil {
				return err
			}
			res.Created.ServiceLogs++
		}
		for _, row := range req.Repairs {
			if err := insertBatchRepair(ctx, q, vehicleID, hasOdometer, row, opt.UserID, now); err != nil {
				return err
			}
			res.Created.Repairs++
		}
		for _, row := range req.Accessories {
			if err := insertBatchAccessory(ctx, q, vehicleID, hasOdometer, row, opt.UserID, now); err != nil {
				return err
			}
			res.Created.Accessories++
		}
		for _, row := range req.FillUps {
			if err := insertBatchFillUp(ctx, q, vehicleID, hasOdometer, row, opt.UserID, now); err != nil {
				return err
			}
			res.Created.FillUps++
		}

		if hasOdometer && val.maxKm != nil && *val.maxKm > veh.CurrentOdometerKm {
			km := *val.maxKm
			if err := q.SetCurrentOdometer(ctx, store.SetCurrentOdometerParams{
				CurrentOdometerKm: km,
				UpdatedAt:         now,
				ID:                vehicleID,
			}); err != nil {
				return err
			}
			res.OdometerUpdatedToKm = &km
		}

		res.VehicleID = vehicleID
		return nil
	})
	if err != nil {
		return ImportResult{}, err
	}
	return res, nil
}

// fuelLoggingSwitch reports whether importing req's fill-ups switches on the
// vehicle's fuel logging; it fails with fuel.logging_off when logging is off
// and the caller may not switch it on.
func fuelLoggingSwitch(veh store.Vehicle, req BatchImportRequest, opt BatchImportOptions) (bool, error) {
	if len(req.FillUps) == 0 || veh.FuelLogging == 1 {
		return false, nil
	}
	if !opt.CanEnableFuelLogging {
		return false, apperr.Conflict(fuel.CodeLoggingOff, nil)
	}
	return true, nil
}

func validateBatchBounds(req BatchImportRequest) error {
	total := len(req.Services) + len(req.Repairs) + len(req.Accessories) + len(req.FillUps)
	if total == 0 {
		return apperr.BadRequest(ErrEmptyBatch)
	}
	if total > MaxBatchRecords {
		return apperr.BadRequest(ErrTooManyRecords)
	}
	return nil
}

func batchErrorField(kind string, sliceIdx int, field string) string {
	section := "services"
	switch kind {
	case BatchKindRepair:
		section = "repairs"
	case BatchKindAccessory:
		section = "accessories"
	case BatchKindFillUp:
		section = "fill_ups"
	}
	return fmt.Sprintf("%s.%d.%s", section, sliceIdx, field)
}

type categoryIDCache struct {
	q     *store.Queries
	items map[int64]store.ServiceCategory
	known map[int64]bool
}

func newCategoryIDCache(q *store.Queries) *categoryIDCache {
	return &categoryIDCache{
		q:     q,
		items: make(map[int64]store.ServiceCategory),
		known: make(map[int64]bool),
	}
}

func (c *categoryIDCache) get(ctx context.Context, id int64) (store.ServiceCategory, bool, error) {
	if found, ok := c.known[id]; ok {
		return c.items[id], found, nil
	}
	cat, err := c.q.GetCategory(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		c.known[id] = false
		return store.ServiceCategory{}, false, nil
	}
	if err != nil {
		return store.ServiceCategory{}, false, err
	}
	c.known[id] = true
	c.items[id] = cat
	return cat, true, nil
}

func validateBatchRows(
	ctx context.Context,
	req BatchImportRequest,
	resolver *categoryResolver,
	catCache *categoryIDCache,
	today string,
) (validatedBatch, error) {
	out := validatedBatch{
		errors:       []validatedRowError{},
		serviceCatID: make([]int64, len(req.Services)),
	}

	trackMaxKm := func(km *int64) {
		if km == nil {
			return
		}
		if out.maxKm == nil || *km > *out.maxKm {
			v := *km
			out.maxKm = &v
		}
	}

	for i, row := range req.Services {
		catID, rowErrs, err := validateServiceRow(ctx, row, resolver, catCache, today)
		if err != nil {
			return validatedBatch{}, err
		}
		out.serviceCatID[i] = catID
		if len(rowErrs) > 0 {
			for _, re := range rowErrs {
				out.errors = append(out.errors, validatedRowError{err: re, sliceIdx: i})
			}
			continue
		}
		out.counts.ServiceLogs++
		trackMaxKm(row.OdometerKm)
	}

	for i, row := range req.Repairs {
		rowErrs := validateRepairRow(row, today)
		if len(rowErrs) > 0 {
			for _, re := range rowErrs {
				out.errors = append(out.errors, validatedRowError{err: re, sliceIdx: i})
			}
			continue
		}
		out.counts.Repairs++
		trackMaxKm(row.OdometerKm)
	}

	for i, row := range req.Accessories {
		rowErrs := validateAccessoryRow(row, today)
		if len(rowErrs) > 0 {
			for _, re := range rowErrs {
				out.errors = append(out.errors, validatedRowError{err: re, sliceIdx: i})
			}
			continue
		}
		out.counts.Accessories++
		trackMaxKm(row.InstalledOdometerKm)
	}

	for i, row := range req.FillUps {
		rowErrs := validateFillUpRow(row, today)
		if len(rowErrs) > 0 {
			for _, re := range rowErrs {
				out.errors = append(out.errors, validatedRowError{err: re, sliceIdx: i})
			}
			continue
		}
		out.counts.FillUps++
		trackMaxKm(row.OdometerKm)
	}

	return out, nil
}

func collectValidationErrors(kind string, rowIndex int, v *apperr.Validation, order []string) []RowError {
	probe, ok := apperr.As(v.Err())
	if !ok || len(probe.Fields) == 0 {
		return nil
	}
	out := make([]RowError, 0, len(probe.Fields))
	seen := make(map[string]bool, len(probe.Fields))
	for _, f := range order {
		if code, exists := probe.Fields[f]; exists {
			seen[f] = true
			out = append(out, RowError{Kind: kind, RowIndex: rowIndex, Field: f, Code: code})
		}
	}
	for f, code := range probe.Fields {
		if !seen[f] {
			out = append(out, RowError{Kind: kind, RowIndex: rowIndex, Field: f, Code: code})
		}
	}
	return out
}

func validateServiceRow(
	ctx context.Context,
	row BatchServiceInput,
	resolver *categoryResolver,
	catCache *categoryIDCache,
	today string,
) (int64, []RowError, error) {
	var v apperr.Validation
	validateDate(&v, "service_date", row.ServiceDate, today, false, true)
	if row.OdometerKm != nil {
		validateOdometer(&v, "odometer_km", *row.OdometerKm)
	}

	var resolvedCatID int64
	matchedByID := false
	if row.CategoryID != nil {
		cat, found, err := catCache.get(ctx, *row.CategoryID)
		if err != nil {
			return 0, nil, err
		}
		if found {
			matchedByID = true
			resolvedCatID = cat.ID
		}
	}
	if !matchedByID {
		key := derefTrim(row.CategoryKey)
		name := derefTrim(row.CategoryName)
		if c, ok := resolver.matchExisting(key, name); ok {
			resolvedCatID = c.ID
		} else {
			resolver.plan(key, name, &v, "category_name")
			if name == "" || !resolver.canManage {
				if resolver.hasOther {
					resolvedCatID = resolver.other.ID
				}
			}
		}
	}

	brand := row.Brand
	spec := row.Specification
	oem := row.OEMPartNumber
	am := row.AftermarketPartNumber
	notes := row.Notes
	trimLen(&v, &brand, "brand", 120)
	trimLen(&v, &spec, "specification", 120)
	trimLen(&v, &oem, "oem_part_number", 64)
	trimLen(&v, &am, "aftermarket_part_number", 64)
	trimLen(&v, &notes, "notes", 10000)

	if row.QuantityMl != nil {
		v.Check(*row.QuantityMl <= 0, "quantity_ml", "validation.positive")
	}
	validateCost(&v, "cost_cents", row.CostCents)
	costType := strings.TrimSpace(row.CostType)
	if costType != "" {
		v.Check(costType != servicelog.CostParts && costType != servicelog.CostFluids, "cost_type", "validation.invalid_choice")
	}

	order := []string{
		"service_date", "odometer_km", "category_name", "brand", "specification",
		"quantity_ml", "oem_part_number", "aftermarket_part_number", "cost_cents", "cost_type", "notes",
	}
	return resolvedCatID, collectValidationErrors(BatchKindService, row.RowIndex, &v, order), nil
}

func validateRepairRow(row BatchRepairInput, today string) []RowError {
	var v apperr.Validation
	title := strings.TrimSpace(row.Title)
	if title == "" {
		v.Add("title", "validation.required")
	} else {
		v.Check(utf8.RuneCountInString(title) > 120, "title", "validation.length")
	}
	validateDate(&v, "completed_on", row.CompletedOn, today, false, true)
	if row.OdometerKm != nil {
		validateOdometer(&v, "odometer_km", *row.OdometerKm)
	}
	symptom := row.Symptom
	rootCause := row.RootCause
	trimLen(&v, &symptom, "symptom", 10000)
	trimLen(&v, &rootCause, "root_cause", 10000)
	v.Check(utf8.RuneCountInString(row.ProcedureNotes) > 50000, "procedure_notes", "validation.length")
	validateCost(&v, "cost_cents", row.CostCents)
	costType := strings.TrimSpace(row.CostType)
	if costType != "" {
		v.Check(costType != servicelog.CostParts && costType != servicelog.CostFluids, "cost_type", "validation.invalid_choice")
	}

	order := []string{
		"title", "completed_on", "odometer_km", "symptom", "root_cause", "procedure_notes", "cost_cents", "cost_type",
	}
	return collectValidationErrors(BatchKindRepair, row.RowIndex, &v, order)
}

func validateAccessoryRow(row BatchAccessoryInput, today string) []RowError {
	var v apperr.Validation
	name := strings.TrimSpace(row.Name)
	if name == "" {
		v.Add("name", "validation.required")
	} else {
		v.Check(utf8.RuneCountInString(name) > 120, "name", "validation.length")
	}
	manufacturer := row.Manufacturer
	model := row.Model
	partNumber := row.PartNumber
	notes := row.Notes
	trimLen(&v, &manufacturer, "manufacturer", 120)
	trimLen(&v, &model, "model", 120)
	trimLen(&v, &partNumber, "part_number", 64)
	trimLen(&v, &notes, "notes", 10000)
	validateDate(&v, "installed_on", row.InstalledOn, today, false, true)
	if row.InstalledOdometerKm != nil {
		validateOdometer(&v, "installed_odometer_km", *row.InstalledOdometerKm)
	}
	validateCost(&v, "part_cost_cents", row.PartCostCents)

	order := []string{
		"name", "manufacturer", "model", "part_number", "installed_on", "installed_odometer_km", "part_cost_cents", "notes",
	}
	return collectValidationErrors(BatchKindAccessory, row.RowIndex, &v, order)
}

// validateFillUpRow checks a fill-up with the limits of the fuel package; the
// price per litre derived from the total must stay within its limit too.
func validateFillUpRow(row BatchFillUpInput, today string) []RowError {
	var v apperr.Validation
	validateDate(&v, "fill_date", row.FillDate, today, false, true)
	if row.OdometerKm != nil {
		validateOdometer(&v, "odometer_km", *row.OdometerKm)
	}
	if row.VolumeMl <= 0 {
		v.Add("volume_ml", "validation.positive")
	} else {
		v.Check(row.VolumeMl > fuel.MaxVolumeMl, "volume_ml", "validation.range")
	}
	if t := row.TotalCostCents; t != nil {
		switch {
		case *t < 0:
			v.Add("total_cost_cents", "validation.non_negative")
		case *t > fuel.MaxTotalCostCents:
			v.Add("total_cost_cents", "validation.range")
		case row.VolumeMl > 0:
			v.Check(fuel.PriceFromTotal(*t, row.VolumeMl) > fuel.MaxPricePerLCents, "total_cost_cents", "validation.range")
		}
	}
	notes := row.Notes
	trimLen(&v, &notes, "notes", fuel.MaxNotesLength)

	order := []string{"fill_date", "odometer_km", "volume_ml", "total_cost_cents", "notes"}
	return collectValidationErrors(BatchKindFillUp, row.RowIndex, &v, order)
}

type serviceDupKey struct {
	date string
	odo  int64
}

type existingServiceEntry struct {
	primaryCatID int64
	normNotes    string
}

type repairDupKey struct {
	date  string
	odo   int64
	title string
}

type fillUpDupKey struct {
	date   string
	odo    int64
	volume int64
}

type accessoryDupKey struct {
	date string
	odo  int64
	name string
}

func detectBatchDuplicates(
	ctx context.Context,
	q *store.Queries,
	veh store.Vehicle,
	req BatchImportRequest,
	val validatedBatch,
) ([]DuplicateHit, error) {
	dups := []DuplicateHit{}
	invalid := make(map[string]map[int]bool, 3)
	for _, item := range val.errors {
		if invalid[item.err.Kind] == nil {
			invalid[item.err.Kind] = make(map[int]bool)
		}
		invalid[item.err.Kind][item.sliceIdx] = true
	}
	hasOdometer := veh.HasOdometer == 1

	if len(req.Services) > 0 {
		logs, err := q.ListServiceLogs(ctx, store.ListServiceLogsParams{
			VehicleID: veh.ID,
			Lim:       1 << 30,
		})
		if err != nil {
			return nil, err
		}
		primaryCat := make(map[int64]int64, len(logs))
		if len(logs) > 0 {
			items, err := q.ListServiceLogItemsForVehicle(ctx, store.ListServiceLogItemsForVehicleParams{
				VehicleID: veh.ID,
				ExcludeID: 0,
			})
			if err != nil {
				return nil, err
			}
			for _, it := range items {
				if _, exists := primaryCat[it.ServiceLogID]; !exists {
					primaryCat[it.ServiceLogID] = it.CategoryID
				}
			}
		}
		byDateOdo := make(map[serviceDupKey][]existingServiceEntry, len(logs))
		for _, sl := range logs {
			odo := int64(-1)
			if sl.OdometerRecorded == 1 {
				odo = sl.OdometerKm
			}
			k := serviceDupKey{date: strings.TrimSpace(sl.ServiceDate), odo: odo}
			byDateOdo[k] = append(byDateOdo[k], existingServiceEntry{
				primaryCatID: primaryCat[sl.ID],
				normNotes:    strings.ToLower(strings.TrimSpace(sl.Notes)),
			})
		}

		for i, row := range req.Services {
			if invalid[BatchKindService][i] {
				continue
			}
			odo := int64(-1)
			if hasOdometer && row.OdometerKm != nil {
				odo = *row.OdometerKm
			}
			k := serviceDupKey{date: strings.TrimSpace(row.ServiceDate), odo: odo}
			entries := byDateOdo[k]
			if len(entries) == 0 {
				continue
			}
			catID := val.serviceCatID[i]
			normNotes := strings.ToLower(strings.TrimSpace(row.Notes))
			for _, ex := range entries {
				if (catID > 0 && ex.primaryCatID == catID) ||
					(normNotes != "" && ex.normNotes != "" && normNotes == ex.normNotes) {
					dups = append(dups, DuplicateHit{
						Kind:     BatchKindService,
						RowIndex: row.RowIndex,
						Reason:   ErrDuplicateEntry,
					})
					break
				}
			}
		}
	}

	if len(req.Repairs) > 0 {
		reps, err := q.ListRepairs(ctx, store.ListRepairsParams{
			VehicleID: veh.ID,
			Statuses:  repairs.StatusCompleted,
			Lim:       1 << 30,
		})
		if err != nil {
			return nil, err
		}
		seen := make(map[repairDupKey]bool, len(reps))
		for _, r := range reps {
			odo := int64(-1)
			if r.CompletionOdometerRecorded == 1 && r.CompletionOdometerKm.Valid {
				odo = r.CompletionOdometerKm.Int64
			}
			seen[repairDupKey{
				date:  strings.TrimSpace(r.CompletedOn.String),
				odo:   odo,
				title: strings.ToLower(strings.TrimSpace(r.Title)),
			}] = true
		}
		for i, row := range req.Repairs {
			if invalid[BatchKindRepair][i] {
				continue
			}
			odo := int64(-1)
			if hasOdometer && row.OdometerKm != nil {
				odo = *row.OdometerKm
			}
			k := repairDupKey{
				date:  strings.TrimSpace(row.CompletedOn),
				odo:   odo,
				title: strings.ToLower(strings.TrimSpace(row.Title)),
			}
			if seen[k] {
				dups = append(dups, DuplicateHit{
					Kind:     BatchKindRepair,
					RowIndex: row.RowIndex,
					Reason:   ErrDuplicateEntry,
				})
			}
		}
	}

	if len(req.Accessories) > 0 {
		accs, err := q.ListAccessoriesForVehicle(ctx, veh.ID)
		if err != nil {
			return nil, err
		}
		seen := make(map[accessoryDupKey]bool, len(accs))
		for _, a := range accs {
			odo := int64(-1)
			if a.InstalledOdometerKm.Valid {
				odo = a.InstalledOdometerKm.Int64
			}
			seen[accessoryDupKey{
				date: strings.TrimSpace(a.InstalledOn),
				odo:  odo,
				name: strings.ToLower(strings.TrimSpace(a.Name)),
			}] = true
		}
		for i, row := range req.Accessories {
			if invalid[BatchKindAccessory][i] {
				continue
			}
			odo := int64(-1)
			if hasOdometer && row.InstalledOdometerKm != nil {
				odo = *row.InstalledOdometerKm
			}
			k := accessoryDupKey{
				date: strings.TrimSpace(row.InstalledOn),
				odo:  odo,
				name: strings.ToLower(strings.TrimSpace(row.Name)),
			}
			if seen[k] {
				dups = append(dups, DuplicateHit{
					Kind:     BatchKindAccessory,
					RowIndex: row.RowIndex,
					Reason:   ErrDuplicateEntry,
				})
			}
		}
	}

	if len(req.FillUps) > 0 {
		fills, err := q.ListFuelFillUpsForVehicle(ctx, veh.ID)
		if err != nil {
			return nil, err
		}
		seen := make(map[fillUpDupKey]bool, len(fills))
		for _, f := range fills {
			odo := int64(-1)
			if hasOdometer && f.OdometerKm.Valid {
				odo = f.OdometerKm.Int64
			}
			seen[fillUpDupKey{date: strings.TrimSpace(f.FillDate), odo: odo, volume: f.VolumeMl}] = true
		}
		for i, row := range req.FillUps {
			if invalid[BatchKindFillUp][i] {
				continue
			}
			odo := int64(-1)
			if hasOdometer && row.OdometerKm != nil {
				odo = *row.OdometerKm
			}
			if seen[fillUpDupKey{date: strings.TrimSpace(row.FillDate), odo: odo, volume: row.VolumeMl}] {
				dups = append(dups, DuplicateHit{
					Kind:     BatchKindFillUp,
					RowIndex: row.RowIndex,
					Reason:   ErrDuplicateEntry,
				})
			}
		}
	}

	return dups, nil
}

func insertBatchService(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	row BatchServiceInput,
	resolver *categoryResolver,
	catCache *categoryIDCache,
	userID int64,
	now string,
) error {
	recorded := hasOdometer && row.OdometerKm != nil
	km := int64(0)
	if recorded {
		km = *row.OdometerKm
	}

	var cat store.ServiceCategory
	foundByID := false
	if row.CategoryID != nil {
		var err error
		cat, foundByID, err = catCache.get(ctx, *row.CategoryID)
		if err != nil {
			return err
		}
	}
	if !foundByID {
		isFluid := strings.TrimSpace(row.CostType) == servicelog.CostFluids || row.QuantityMl != nil
		var err error
		cat, _, err = resolver.resolveOrCreate(ctx, q, derefTrim(row.CategoryKey), derefTrim(row.CategoryName), isFluid)
		if err != nil {
			return err
		}
	}

	costType := strings.TrimSpace(row.CostType)
	if costType == "" {
		if cat.IsFluid == 1 {
			costType = servicelog.CostFluids
		} else {
			costType = servicelog.CostParts
		}
	}

	createdLog, err := q.CreateServiceLog(ctx, store.CreateServiceLogParams{
		VehicleID:        vehicleID,
		ServiceDate:      strings.TrimSpace(row.ServiceDate),
		OdometerKm:       km,
		OdometerRecorded: boolInt(recorded),
		Notes:            strings.TrimSpace(row.Notes),
		ExtraCostCents:   0,
		ExtraCostLabel:   "",
		CreatedBy:        sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:        now,
		UpdatedAt:        now,
	})
	if err != nil {
		return err
	}

	qty, unit := sql.NullInt64{}, sql.NullString{}
	if row.QuantityMl != nil {
		qty = sql.NullInt64{Int64: *row.QuantityMl, Valid: true}
		unit = sql.NullString{String: "mL", Valid: true}
	}
	if err := q.InsertServiceLogItem(ctx, store.InsertServiceLogItemParams{
		ServiceLogID:          createdLog.ID,
		CategoryID:            cat.ID,
		Brand:                 strings.TrimSpace(row.Brand),
		Specification:         strings.TrimSpace(row.Specification),
		QuantityMl:            qty,
		QuantityUnit:          unit,
		OemPartNumber:         strings.TrimSpace(row.OEMPartNumber),
		AftermarketPartNumber: strings.TrimSpace(row.AftermarketPartNumber),
		CostCents:             nullInt(row.CostCents),
		CostType:              costType,
		SortOrder:             1,
	}); err != nil {
		return err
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
	return nil
}

func insertBatchRepair(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	row BatchRepairInput,
	userID int64,
	now string,
) error {
	recorded := hasOdometer && row.OdometerKm != nil
	km := int64(0)
	if recorded {
		km = *row.OdometerKm
	}
	title := strings.TrimSpace(row.Title)
	completedOn := strings.TrimSpace(row.CompletedOn)

	created, err := q.CreateRepair(ctx, store.CreateRepairParams{
		VehicleID:      vehicleID,
		Title:          title,
		Status:         repairs.StatusPlanned,
		Symptom:        strings.TrimSpace(row.Symptom),
		RootCause:      strings.TrimSpace(row.RootCause),
		ProcedureNotes: row.ProcedureNotes,
		SpecialTools:   "",
		StartedOn:      sql.NullString{},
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

	if row.CostCents != nil && *row.CostCents > 0 {
		costType := strings.TrimSpace(row.CostType)
		if costType == "" {
			costType = servicelog.CostParts
		}
		if _, err := q.CreatePart(ctx, store.CreatePartParams{
			RepairLogID:   created.ID,
			Name:          title,
			Quantity:      1,
			UnitCostCents: sql.NullInt64{Int64: *row.CostCents, Valid: true},
			CostType:      costType,
			Status:        "installed",
			ParentID:      created.ID,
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
	return nil
}

func insertBatchAccessory(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	row BatchAccessoryInput,
	userID int64,
	now string,
) error {
	instOdo := row.InstalledOdometerKm
	if !hasOdometer {
		instOdo = nil
	}
	_, err := q.CreateAccessory(ctx, store.CreateAccessoryParams{
		VehicleID:           vehicleID,
		Name:                strings.TrimSpace(row.Name),
		Manufacturer:        strings.TrimSpace(row.Manufacturer),
		Model:               strings.TrimSpace(row.Model),
		PartNumber:          strings.TrimSpace(row.PartNumber),
		InstalledOn:         strings.TrimSpace(row.InstalledOn),
		InstalledOdometerKm: nullInt(instOdo),
		PartCostCents:       nullInt(row.PartCostCents),
		Notes:               strings.TrimSpace(row.Notes),
		CreatedBy:           sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:           now,
		UpdatedAt:           now,
	})
	return err
}

// insertBatchFillUp records a fill-up with its odometer reading, like
// fuel.Service.Create; vehicles without an odometer drop it. The price per
// litre is derived from the total.
func insertBatchFillUp(
	ctx context.Context,
	q *store.Queries,
	vehicleID int64,
	hasOdometer bool,
	row BatchFillUpInput,
	userID int64,
	now string,
) error {
	odo := row.OdometerKm
	if !hasOdometer {
		odo = nil
	}
	var price *float64
	if row.TotalCostCents != nil {
		p := fuel.PriceFromTotal(*row.TotalCostCents, row.VolumeMl)
		price = &p
	}
	return insertFillUp(ctx, q, store.CreateFuelFillUpParams{
		VehicleID:      vehicleID,
		FillDate:       strings.TrimSpace(row.FillDate),
		OdometerKm:     nullInt(odo),
		VolumeMl:       row.VolumeMl,
		PricePerLCents: nullFloat(price),
		TotalCostCents: nullInt(row.TotalCostCents),
		FullTank:       boolInt(row.FullTank),
		MissedPrevious: boolInt(row.MissedPrevious),
		Notes:          strings.TrimSpace(row.Notes),
		CreatedBy:      sql.NullInt64{Int64: userID, Valid: userID > 0},
		CreatedAt:      now,
		UpdatedAt:      now,
	})
}

// insertFillUp creates a fill-up and, when it has an odometer, the odometer
// reading linked to it (source fuel_fill_up).
func insertFillUp(ctx context.Context, q *store.Queries, p store.CreateFuelFillUpParams) error {
	created, err := q.CreateFuelFillUp(ctx, p)
	if err != nil {
		return err
	}
	if !created.OdometerKm.Valid {
		return nil
	}
	rid, err := q.InsertOdometerReading(ctx, store.InsertOdometerReadingParams{
		VehicleID:   created.VehicleID,
		ReadingDate: created.FillDate,
		OdometerKm:  created.OdometerKm.Int64,
		Source:      vehicles.SourceFuelFillUp,
		CreatedAt:   p.CreatedAt,
	})
	if err != nil {
		return err
	}
	return q.LinkReadingToFuelFillUp(ctx, store.LinkReadingToFuelFillUpParams{
		FuelFillUpID: sql.NullInt64{Int64: created.ID, Valid: true},
		ID:           rid,
	})
}

func derefTrim(s *string) string {
	if s == nil {
		return ""
	}
	return strings.TrimSpace(*s)
}
