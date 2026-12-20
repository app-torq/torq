package servicelog

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
)

// Parts are the values of an item that are usually the same from one
// service to the next: what was used, how much, and its part numbers.
type Parts struct {
	Brand                 string
	Specification         string
	QuantityMl            *int64
	QuantityUnit          string // one of QuantityUnits when QuantityMl is set, else empty
	OEMPartNumber         string
	AftermarketPartNumber string
}

// Empty reports whether no part value is set.
func (p Parts) Empty() bool {
	return p.Brand == "" && p.Specification == "" && p.QuantityMl == nil &&
		p.OEMPartNumber == "" && p.AftermarketPartNumber == ""
}

// ValidateParts trims the texts and checks them like an entry item's; field
// errors are named prefix + the JSON field name. Without a quantity the unit
// is cleared.
func ValidateParts(v *apperr.Validation, p *Parts, prefix string) {
	if p.QuantityMl != nil {
		v.Check(*p.QuantityMl <= 0, prefix+"quantity_ml", "validation.positive")
		v.Check(!slices.Contains(QuantityUnits, p.QuantityUnit), prefix+"quantity_unit", "validation.invalid_choice")
	} else {
		p.QuantityUnit = ""
	}
	trimLen(v, &p.Brand, prefix+"brand", 120)
	trimLen(v, &p.Specification, prefix+"specification", 120)
	trimLen(v, &p.OEMPartNumber, prefix+"oem_part_number", 64)
	trimLen(v, &p.AftermarketPartNumber, prefix+"aftermarket_part_number", 64)
}

// PlanParts returns the parts stored on a service plan item.
func PlanParts(it store.ServicePlanItem) Parts {
	p := Parts{
		Brand: it.PartsBrand, Specification: it.PartsSpecification,
		OEMPartNumber: it.PartsOemPartNumber, AftermarketPartNumber: it.PartsAftermarketPartNumber,
	}
	if it.PartsQuantityMl.Valid {
		ml := it.PartsQuantityMl.Int64
		p.QuantityMl = &ml
		p.QuantityUnit = it.PartsQuantityUnit.String
	}
	return p
}

// PlanPartsParams returns the plan item columns for p; empty parts are
// stored as none.
func PlanPartsParams(p *Parts, params *store.InsertServicePlanItemParams) {
	if p == nil || p.Empty() {
		return
	}
	params.PartsBrand, params.PartsSpecification = p.Brand, p.Specification
	params.PartsOemPartNumber, params.PartsAftermarketPartNumber = p.OEMPartNumber, p.AftermarketPartNumber
	if p.QuantityMl != nil {
		params.PartsQuantityMl = sql.NullInt64{Int64: *p.QuantityMl, Valid: true}
		params.PartsQuantityUnit = sql.NullString{String: p.QuantityUnit, Valid: true}
	}
}

// LastItem is the most recent entry item of a category.
type LastItem struct {
	ServiceLogID     int64
	ServiceDate      string
	OdometerKm       int64
	OdometerRecorded bool
	Axle             string // one of Axles, or empty
	Name             string // the item's name, or empty
	Parts
}

// AxleLast holds the most recent entry item of a category per axle: Front
// and Rear count items for that axle, both axles or no axle; Both counts
// items for both axles or no axle. Each is nil without such an item.
type AxleLast struct {
	Front, Rear, Both *LastItem
}

// CategoryDefaults are the values a new entry item of a category can be
// filled with.
type CategoryDefaults struct {
	ServiceCategoryID int64
	Plan              *Parts    // the plan item's parts; nil without them
	Last              *LastItem // nil when no other entry has the category
	LastByAxle        AxleLast
	// LastByName holds, per distinct non-empty item name (case-insensitive),
	// the most recent item with that name, newest first.
	LastByName []*LastItem
}

// Defaults returns, per category, the parts of the vehicle's service plan
// item and of its most recent entry item, ignoring the entry excludeLogID
// (0 = none). The latest entry is decided like in the logbook list: date,
// then km, then ID. Costs and notes are never included.
func (s *Service) Defaults(ctx context.Context, vehicleID, excludeLogID int64) ([]CategoryDefaults, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListServiceLogItemsForVehicle(ctx, store.ListServiceLogItemsForVehicleParams{
		VehicleID: vehicleID, ExcludeID: excludeLogID,
	})
	if err != nil {
		return nil, err
	}
	byCategory := map[int64]*CategoryDefaults{}
	type named struct {
		categoryID int64
		name       string
	}
	seenNames := map[named]bool{}
	for _, r := range rows { // rows are newest first
		last := &LastItem{
			ServiceLogID:     r.ServiceLogID,
			ServiceDate:      r.ServiceDate,
			OdometerKm:       r.OdometerKm,
			OdometerRecorded: r.OdometerRecorded != 0,
			Axle:             r.Axle.String,
			Name:             r.Name,
			Parts: Parts{
				Brand:                 r.Brand,
				Specification:         r.Specification,
				OEMPartNumber:         r.OemPartNumber,
				AftermarketPartNumber: r.AftermarketPartNumber,
			},
		}
		if r.QuantityMl.Valid {
			ml := r.QuantityMl.Int64
			last.QuantityMl = &ml
			last.QuantityUnit = r.QuantityUnit.String
		}
		d, ok := byCategory[r.CategoryID]
		if !ok {
			d = &CategoryDefaults{ServiceCategoryID: r.CategoryID, Last: last}
			byCategory[r.CategoryID] = d
		}
		if last.Name != "" {
			key := named{r.CategoryID, strings.ToLower(last.Name)}
			if !seenNames[key] {
				seenNames[key] = true
				d.LastByName = append(d.LastByName, last)
			}
		}
		whole := last.Axle == "" || last.Axle == AxleBoth
		if d.LastByAxle.Front == nil && (whole || last.Axle == AxleFront) {
			d.LastByAxle.Front = last
		}
		if d.LastByAxle.Rear == nil && (whole || last.Axle == AxleRear) {
			d.LastByAxle.Rear = last
		}
		if d.LastByAxle.Both == nil && whole {
			d.LastByAxle.Both = last
		}
	}
	plan, err := q.ListServicePlanItems(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	for _, it := range plan {
		parts := PlanParts(it)
		if parts.Empty() {
			continue
		}
		d, ok := byCategory[it.ServiceCategoryID]
		if !ok {
			d = &CategoryDefaults{ServiceCategoryID: it.ServiceCategoryID}
			byCategory[it.ServiceCategoryID] = d
		}
		d.Plan = &parts
	}
	out := make([]CategoryDefaults, 0, len(byCategory))
	for _, d := range byCategory {
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b CategoryDefaults) int {
		return cmp.Compare(a.ServiceCategoryID, b.ServiceCategoryID)
	})
	return out, nil
}
