package httpapi

import (
	"math"
	"net/http"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Public read-only links (#38, specs/007-vehicle-share-link). The public
// record is built only from the allow-list types below, so a field added to
// vehicles, services or the history export never becomes public by accident
// (research S7).

type shareJSON struct {
	Token               string `json:"token"`
	Path                string `json:"path"`
	IncludeCosts        bool   `json:"include_costs"`
	IncludeLicensePlate bool   `json:"include_license_plate"`
	IncludeVIN          bool   `json:"include_vin"`
	IncludeAccessories  bool   `json:"include_accessories"`
	IncludeTyres        bool   `json:"include_tyres"`
	// IncludeRepairDiagnosis only has an effect with IncludeRepairs (#152).
	IncludeRepairs         bool    `json:"include_repairs"`
	IncludeRepairDiagnosis bool    `json:"include_repair_diagnosis"`
	IncludePhoto           bool    `json:"include_photo"`
	CreatedAt              string  `json:"created_at"`
	LastOpenedAt           *string `json:"last_opened_at"`
}

func toShareJSON(sh store.VehicleShare) shareJSON {
	return shareJSON{
		Token: sh.Token, Path: "/s/" + sh.Token, IncludeCosts: sh.IncludeCosts == 1,
		IncludeLicensePlate: sh.IncludeLicensePlate == 1, IncludeVIN: sh.IncludeVin == 1,
		IncludeAccessories: sh.IncludeAccessories == 1, IncludeTyres: sh.IncludeTyres == 1,
		IncludeRepairs: sh.IncludeRepairs == 1, IncludeRepairDiagnosis: sh.IncludeRepairDiagnosis == 1, IncludePhoto: sh.IncludePhoto == 1,
		CreatedAt: sh.CreatedAt, LastOpenedAt: strPtr(sh.LastOpenedAt),
	}
}

// seesShare reports whether the role sees everything a link with opts shows:
// the link's token is as good as the data, so only they may get it.
func (v visibility) seesShare(opts vehicles.ShareOptions) bool {
	return v.serviceLogs && v.reminders && (!opts.IncludeCosts || v.costs) &&
		(!opts.IncludeVIN && !opts.IncludeLicensePlate || v.vehicleIDs) &&
		(!opts.IncludeAccessories || v.accessories) && (!opts.IncludeTyres || v.tyres) && (!opts.IncludeRepairs || v.repairs)
}

func shareOptions(sh store.VehicleShare) vehicles.ShareOptions {
	return vehicles.ShareOptions{
		IncludeCosts: sh.IncludeCosts == 1, IncludeLicensePlate: sh.IncludeLicensePlate == 1, IncludeVIN: sh.IncludeVin == 1,
		IncludeAccessories: sh.IncludeAccessories == 1, IncludeTyres: sh.IncludeTyres == 1,
		IncludeRepairs: sh.IncludeRepairs == 1, IncludeRepairDiagnosis: sh.IncludeRepairDiagnosis == 1, IncludePhoto: sh.IncludePhoto == 1,
	}
}

func (s *Server) getShare(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if _, err := s.vehicles.Get(r.Context(), id); err != nil {
		return err
	}
	sh, err := s.vehicles.Share(r.Context(), id)
	if e, ok := apperr.As(err); ok && e.Status == http.StatusNotFound {
		writeJSON(w, http.StatusOK, map[string]any{"share": nil})
		return nil
	}
	if err != nil {
		return err
	}
	if !visibilityOf(r.Context()).seesShare(shareOptions(sh)) {
		return apperr.Forbidden("auth.forbidden")
	}
	writeJSON(w, http.StatusOK, map[string]any{"share": toShareJSON(sh)})
	return nil
}

// putShare turns the link on, or changes its options; the token stays.
func (s *Server) putShare(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		IncludeCosts        *bool `json:"include_costs"`
		IncludeLicensePlate *bool `json:"include_license_plate"`
		IncludeVIN          *bool `json:"include_vin"`
		IncludeAccessories  *bool `json:"include_accessories"`
		IncludeTyres        *bool `json:"include_tyres"`
		// IncludeRepairDiagnosis is stored as given; it only has an effect
		// while IncludeRepairs is on (#152).
		IncludeRepairs         *bool `json:"include_repairs"`
		IncludeRepairDiagnosis *bool `json:"include_repair_diagnosis"`
		IncludePhoto           *bool `json:"include_photo"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	// Only who sees costs, VIN and plate, accessories, tyres, or repairs may
	// publish them (#49, #104, #152).
	v := visibilityOf(r.Context())
	if (in.IncludeCosts != nil && !v.costs) || ((in.IncludeVIN != nil || in.IncludeLicensePlate != nil) && !v.vehicleIDs) ||
		(in.IncludeAccessories != nil && !v.accessories) || (in.IncludeTyres != nil && !v.tyres) ||
		((in.IncludeRepairs != nil || in.IncludeRepairDiagnosis != nil) && !v.repairs) {
		return apperr.Forbidden("auth.forbidden")
	}
	// Omitted options keep their current value (off for a new link).
	var opts vehicles.ShareOptions
	if cur, err := s.vehicles.Share(r.Context(), id); err == nil {
		opts = shareOptions(cur)
	}
	for _, o := range []struct {
		in  *bool
		out *bool
	}{
		{in.IncludeCosts, &opts.IncludeCosts}, {in.IncludeLicensePlate, &opts.IncludeLicensePlate}, {in.IncludeVIN, &opts.IncludeVIN},
		{in.IncludeAccessories, &opts.IncludeAccessories}, {in.IncludeTyres, &opts.IncludeTyres},
		{in.IncludeRepairs, &opts.IncludeRepairs}, {in.IncludeRepairDiagnosis, &opts.IncludeRepairDiagnosis},
		{in.IncludePhoto, &opts.IncludePhoto},
	} {
		if o.in != nil {
			*o.out = *o.in
		}
	}
	// The link always shows services and reminders, and the options kept
	// from before must be visible too.
	if !v.seesShare(opts) {
		return apperr.Forbidden("auth.forbidden")
	}
	sh, created, err := s.vehicles.EnableShare(r.Context(), id, opts, currentUser(r).ID)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]any{"share": toShareJSON(sh)})
	return nil
}

func (s *Server) renewShare(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	// A missing link is RenewShare's to report, after the instance switch.
	if cur, err := s.vehicles.Share(r.Context(), id); err == nil && !visibilityOf(r.Context()).seesShare(shareOptions(cur)) {
		return apperr.Forbidden("auth.forbidden")
	}
	sh, err := s.vehicles.RenewShare(r.Context(), id, currentUser(r).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"share": toShareJSON(sh)})
	return nil
}

func (s *Server) deleteShare(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if err := s.vehicles.DisableShare(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type shareListItemJSON struct {
	VehicleID     int64   `json:"vehicle_id"`
	VehicleName   string  `json:"vehicle_name"`
	Archived      bool    `json:"archived"`
	CreatedAt     string  `json:"created_at"`
	CreatedByName *string `json:"created_by_name"`
	LastOpenedAt  *string `json:"last_opened_at"`
}

// listShares lists every link for administrators, without tokens.
func (s *Server) listShares(w http.ResponseWriter, r *http.Request) error {
	rows, err := store.New(s.DB.Reader).ListVehicleShares(r.Context())
	if err != nil {
		return err
	}
	items := make([]shareListItemJSON, 0, len(rows))
	for _, row := range rows {
		items = append(items, shareListItemJSON{
			VehicleID: row.VehicleID, VehicleName: strings.TrimSpace(row.Make + " " + row.Model), Archived: row.ArchivedAt.Valid,
			CreatedAt: row.CreatedAt, CreatedByName: strPtr(row.CreatedByName), LastOpenedAt: strPtr(row.LastOpenedAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

// --- The public record ---------------------------------------------------

type publicHourMeterJSON struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	CurrentHours float64 `json:"current_hours"`
}

type publicVehicleJSON struct {
	VehicleType       string                `json:"vehicle_type"`
	Make              string                `json:"make"`
	Model             string                `json:"model"`
	ChassisCode       string                `json:"chassis_code"`
	ModelYear         *int64                `json:"model_year"`
	EngineCode        string                `json:"engine_code"`
	HSN               *string               `json:"hsn"`
	TSN               *string               `json:"tsn"`
	DisplacementCC    *int64                `json:"displacement_cc"`
	PowerKW           *int64                `json:"power_kw"`
	PowerW            *int64                `json:"power_w"`
	FuelType          *string               `json:"fuel_type"`
	HasOdometer       bool                  `json:"has_odometer"`
	CurrentOdometerKm int64                 `json:"current_odometer_km"`
	OdometerUnit      string                `json:"odometer_unit"`
	DisplacementUnit  *string               `json:"displacement_unit"`
	PowerUnit         *string               `json:"power_unit"`
	HourMeters        []publicHourMeterJSON `json:"hour_meters"`
	// LicensePlate and VIN are null unless the owner included them.
	LicensePlate *string `json:"license_plate"`
	VIN          *string `json:"vin"`
	// PhotoURL is null unless the owner included the photo and there is
	// one that can be shown (#153).
	PhotoURL *string `json:"photo_url"`
}

type publicReadingJSON struct {
	HourMeterID int64   `json:"hour_meter_id"`
	Hours       float64 `json:"hours"`
}

type publicItemJSON struct {
	Category              string  `json:"category"`
	Name                  string  `json:"name"`
	Brand                 string  `json:"brand"`
	Specification         string  `json:"specification"`
	QuantityMl            *int64  `json:"quantity_ml"`
	QuantityUnit          *string `json:"quantity_unit"`
	OEMPartNumber         string  `json:"oem_part_number"`
	AftermarketPartNumber string  `json:"aftermarket_part_number"`
	CostCents             *int64  `json:"cost_cents"`
	Axle                  *string `json:"axle"`
}

type publicServiceJSON struct {
	ServiceDate      string              `json:"service_date"`
	OdometerKm       int64               `json:"odometer_km"`
	OdometerRecorded bool                `json:"odometer_recorded"`
	MeterReadings    []publicReadingJSON `json:"meter_readings"`
	Items            []publicItemJSON    `json:"items"`
	ExtraCostCents   *int64              `json:"extra_cost_cents"`
	ExtraCostLabel   string              `json:"extra_cost_label"`
	TotalCents       *int64              `json:"total_cents"`
}

type publicReminderJSON struct {
	Name           string   `json:"name"`
	State          string   `json:"state"`
	Trigger        *string  `json:"trigger"`
	NextDueDate    *string  `json:"next_due_date"`
	NextDueKm      *int64   `json:"next_due_km"`
	NextDueHours   *float64 `json:"next_due_hours"`
	RemainingDays  *int64   `json:"remaining_days"`
	RemainingKm    *int64   `json:"remaining_km"`
	RemainingHours *float64 `json:"remaining_hours"`
	HourMeter      *string  `json:"hour_meter"`
}

// publicAccessoryJSON is what a public link shows of an accessory when the
// owner included them: never costs, supplier, notes or files (#56).
type publicAccessoryJSON struct {
	Name                string             `json:"name"`
	Manufacturer        string             `json:"manufacturer"`
	Model               string             `json:"model"`
	PartNumber          string             `json:"part_number"`
	InstalledOn         string             `json:"installed_on"`
	RemovedOn           *string            `json:"removed_on"`
	WarrantyUntil       *string            `json:"warranty_until"`
	InstalledOdometerKm *int64             `json:"installed_odometer_km"`
	InstalledHours      *publicReadingJSON `json:"installed_hours"`
	// The readings at removal, as in the public PDF (#79); never the refund.
	RemovedOdometerKm *int64             `json:"removed_odometer_km"`
	RemovedHours      *publicReadingJSON `json:"removed_hours"`
}

// publicTyreTreadJSON is the latest tread measurement shown on a public link;
// never includes notes (#104).
type publicTyreTreadJSON struct {
	MeasuredOn   string   `json:"measured_on"`
	MinDepthMM   *float64 `json:"min_depth_mm"`
	FrontLeftMM  *float64 `json:"front_left_mm"`
	FrontRightMM *float64 `json:"front_right_mm"`
	RearLeftMM   *float64 `json:"rear_left_mm"`
	RearRightMM  *float64 `json:"rear_right_mm"`
	FrontMM      *float64 `json:"front_mm"`
	RearMM       *float64 `json:"rear_mm"`
}

// publicTyreSetJSON is what a public link shows of a tyre set when the owner
// included tyres: never purchase_cost_cents or notes (#104).
type publicTyreSetJSON struct {
	ID              int64                `json:"id"`
	Name            string               `json:"name"`
	Season          string               `json:"season"`
	Brand           string               `json:"brand"`
	Model           string               `json:"model"`
	SizeFront       string               `json:"size_front"`
	SizeRear        string               `json:"size_rear"`
	DotFront        string               `json:"dot_front"`
	DotRear         string               `json:"dot_rear"`
	WheelDetails    string               `json:"wheel_details"`
	StorageLocation string               `json:"storage_location"`
	PurchaseDate    *string              `json:"purchase_date"`
	Retired         bool                 `json:"retired"`
	Mounted         bool                 `json:"mounted"`
	MountedAxle     *string              `json:"mounted_axle"`
	DistanceKm      *int64               `json:"distance_km"`
	LatestTread     *publicTyreTreadJSON `json:"latest_tread"`
}

// publicTyreSpareWheelJSON is what a public link shows of the vehicle's spare
// wheel when the owner included tyres: never purchase cost or notes (#236).
type publicTyreSpareWheelJSON struct {
	Kind          string   `json:"kind"`
	Brand         string   `json:"brand"`
	Model         string   `json:"model"`
	Size          string   `json:"size"`
	Dot           string   `json:"dot"`
	TreadMM       *float64 `json:"tread_mm"`
	WheelType     *string  `json:"wheel_type"`
	WheelSize     string   `json:"wheel_size"`
	Location      *string  `json:"location"`
	PressureBar   *float64 `json:"pressure_bar"`
	MaxSpeedKmh   *int64   `json:"max_speed_kmh"`
	PurchaseDate  *string  `json:"purchase_date"`
	LastCheckedOn *string  `json:"last_checked_on"`
}

// publicTyreSwapJSON is what a public link shows of a tyre swap: never notes (#104).
type publicTyreSwapJSON struct {
	MountedSetID     *int64             `json:"mounted_set_id"`
	MountedSetName   string             `json:"mounted_set_name"`
	UnmountedSetID   *int64             `json:"unmounted_set_id"`
	UnmountedSetName string             `json:"unmounted_set_name"`
	Axle             string             `json:"axle"`
	SwappedOn        string             `json:"swapped_on"`
	OdometerKm       *int64             `json:"odometer_km"`
	Hours            *publicReadingJSON `json:"hours"`
}

// publicRepairPartJSON is a part of a shared repair project: never supplier, status or notes (#152).
type publicRepairPartJSON struct {
	Name                  string `json:"name"`
	OEMPartNumber         string `json:"oem_part_number"`
	AftermarketBrand      string `json:"aftermarket_brand"`
	AftermarketPartNumber string `json:"aftermarket_part_number"`
	Quantity              int64  `json:"quantity"`
	UnitCostCents         *int64 `json:"unit_cost_cents"` // null unless the link includes costs
}

// publicRepairJSON is a completed repair project on a public link (#152): never
// procedure notes, special tools, torque specs, work log, attachments or fault codes.
type publicRepairJSON struct {
	Title            string                 `json:"title"`
	CompletedOn      string                 `json:"completed_on"`
	OdometerKm       int64                  `json:"odometer_km"`
	OdometerRecorded bool                   `json:"odometer_recorded"`
	MeterReadings    []publicReadingJSON    `json:"meter_readings"`
	Symptom          *string                `json:"symptom"`    // null unless include_repair_diagnosis
	RootCause        *string                `json:"root_cause"` // null unless include_repair_diagnosis
	Parts            []publicRepairPartJSON `json:"parts"`
	PartsTotalCents  *int64                 `json:"parts_total_cents"` // null unless include_costs
}

type publicEntryJSON struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type publicBrandingJSON struct {
	Name    string  `json:"name"`
	LogoURL *string `json:"logo_url"`
}

type publicRecordJSON struct {
	// VehicleID is only sent to signed-in users, for "Open in torq".
	VehicleID   *int64              `json:"vehicle_id,omitempty"`
	Vehicle     publicVehicleJSON   `json:"vehicle"`
	ServiceLogs []publicServiceJSON `json:"service_logs"`
	// Repairs is empty unless the owner included them (#152).
	Repairs   []publicRepairJSON   `json:"repairs"`
	Reminders []publicReminderJSON `json:"reminders"`
	// Accessories is empty unless the owner included them.
	Accessories []publicAccessoryJSON `json:"accessories"`
	// TyreSets and TyreSwaps are empty unless the owner included them.
	TyreSets  []publicTyreSetJSON  `json:"tyre_sets"`
	TyreSwaps []publicTyreSwapJSON `json:"tyre_swaps"`
	// SpareWheel is null unless the owner included tyres and one is recorded.
	SpareWheel  *publicTyreSpareWheelJSON `json:"spare_wheel"`
	Specs       map[string]any            `json:"specs"`
	SpecEntries []publicEntryJSON         `json:"spec_entries"`
	Formats     formatsJSON               `json:"formats"`
	Branding    publicBrandingJSON        `json:"branding"`
}

// shareLang picks the language of category names from Accept-Language.
func shareLang(r *http.Request) string {
	return i18n.FromAcceptLanguage(r.Header.Get("Accept-Language"))
}

// setShareHeaders keeps shared pages out of caches, search engines and
// referrers (FR-010).
func setShareHeaders(h http.Header) {
	h.Set("Cache-Control", "no-store")
	h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	h.Set("Referrer-Policy", "no-referrer")
}

// resolveSharedLink sets the share headers and resolves the link in the
// request path. Every failure is the same 404 (FR-004); an IP that keeps
// failing is slowed down (FR-005).
func (s *Server) resolveSharedLink(w http.ResponseWriter, r *http.Request) (store.VehicleShare, error) {
	setShareHeaders(w.Header())
	key := "share:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.shareThrottle.RetryAfter(key); wait > 0 {
		return store.VehicleShare{}, apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	sh, err := s.vehicles.ResolveShare(r.Context(), r.PathValue("token"))
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Status == http.StatusNotFound {
			s.shareThrottle.Fail(key)
		}
		return store.VehicleShare{}, err
	}
	return sh, nil
}

// getSharedRecord serves the public record of a link.
func (s *Server) getSharedRecord(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.resolveSharedLink(w, r)
	if err != nil {
		return err
	}
	rec, err := s.publicRecord(r, sh)
	if err != nil {
		return err
	}
	if _, err := s.authorize(r, member); err == nil {
		id := sh.VehicleID
		rec.VehicleID = &id
	}
	if err := s.vehicles.TouchShare(r.Context(), sh.VehicleID); err != nil {
		s.Log.WarnContext(r.Context(), "record share view", "err", err)
	}
	writeJSON(w, http.StatusOK, rec)
	return nil
}

// publicHistory keeps only what a public link shows of a vehicle's history:
// the same allow-list for the public page and its PDF. Never notes,
// attachments, accessory costs or suppliers; costs, VIN, plate, accessories,
// tyres (the spare wheel without its cost) and completed repairs only when the owner included them. Of a repair
// only its title, completion, readings and parts; symptom and root cause only
// with the diagnosis option (#152).
func publicHistory(h reports.History, sh store.VehicleShare) reports.History {
	out := reports.History{Schema: h.Schema, Instance: h.Instance, Vehicle: h.Vehicle, Specs: h.Specs,
		Entries: h.Entries, Services: []reports.HistoryService{}, Repairs: []reports.HistoryRepair{},
		Accessories: []reports.HistoryAccessory{}, TyreSets: []reports.HistoryTyreSet{}, TyreSwaps: []reports.HistoryTyreSwap{}}
	if sh.IncludeVin != 1 {
		out.Vehicle.VIN = nil
	}
	if sh.IncludeLicensePlate != 1 {
		out.Vehicle.LicensePlate = nil
	}
	costs := sh.IncludeCosts == 1
	for _, sv := range h.Services {
		p := reports.HistoryService{ID: sv.ID, Date: sv.Date, OdometerKm: sv.OdometerKm, OdometerRecorded: sv.OdometerRecorded,
			MeterReadings: sv.MeterReadings, Items: []reports.HistoryServiceItem{}, Attachments: []reports.HistoryAttachment{}}
		if costs {
			p.ExtraCostCents, p.ExtraCostLabel, p.TotalCents = sv.ExtraCostCents, sv.ExtraCostLabel, sv.TotalCents
		}
		for _, it := range sv.Items {
			pi := reports.HistoryServiceItem{Category: it.Category, Name: it.Name, Brand: it.Brand, Specification: it.Specification,
				QuantityMl: it.QuantityMl, QuantityUnit: it.QuantityUnit, OEMPartNumber: it.OEMPartNumber,
				AftermarketPartNumber: it.AftermarketPartNumber, Axle: it.Axle}
			if costs {
				pi.CostCents, pi.CostType = it.CostCents, it.CostType
			}
			p.Items = append(p.Items, pi)
		}
		out.Services = append(out.Services, p)
	}
	if sh.IncludeAccessories == 1 {
		for _, a := range h.Accessories {
			out.Accessories = append(out.Accessories, reports.HistoryAccessory{ID: a.ID, Name: a.Name,
				Manufacturer: a.Manufacturer, Model: a.Model, PartNumber: a.PartNumber, InstalledOn: a.InstalledOn,
				RemovedOn: a.RemovedOn, WarrantyUntil: a.WarrantyUntil, InstalledOdometerKm: a.InstalledOdometerKm,
				InstalledHours: a.InstalledHours, RemovedOdometerKm: a.RemovedOdometerKm, RemovedHours: a.RemovedHours,
				Attachments: []reports.HistoryAttachment{}})
		}
	}
	if sh.IncludeRepairs == 1 {
		for _, rp := range h.Repairs {
			p := reports.HistoryRepair{ID: rp.ID, Title: rp.Title, CompletedOn: rp.CompletedOn, OdometerKm: rp.OdometerKm,
				OdometerRecorded: rp.OdometerRecorded, MeterReadings: rp.MeterReadings, FaultCodes: []string{},
				TorqueSpecs: []reports.HistoryTorque{}, Parts: []reports.HistoryPart{}, WorkLog: []reports.HistoryWorkLogEntry{},
				Attachments: []reports.HistoryAttachment{}}
			if costs {
				p.PartsTotal = rp.PartsTotal
			}
			if sh.IncludeRepairDiagnosis == 1 {
				p.Symptom, p.RootCause = rp.Symptom, rp.RootCause
			}
			for _, pt := range rp.Parts {
				pp := reports.HistoryPart{Name: pt.Name, OEMPartNumber: pt.OEMPartNumber, AftermarketBrand: pt.AftermarketBrand,
					AftermarketPartNumber: pt.AftermarketPartNumber, Quantity: pt.Quantity}
				if costs {
					pp.UnitCostCents, pp.CostType = pt.UnitCostCents, pt.CostType
				}
				p.Parts = append(p.Parts, pp)
			}
			out.Repairs = append(out.Repairs, p)
		}
	}
	if sh.IncludeTyres == 1 {
		for _, ts := range h.TyreSets {
			out.TyreSets = append(out.TyreSets, reports.HistoryTyreSet{
				ID: ts.ID, Name: ts.Name, Season: ts.Season, Brand: ts.Brand, Model: ts.Model,
				SizeFront: ts.SizeFront, SizeRear: ts.SizeRear, DotFront: ts.DotFront, DotRear: ts.DotRear,
				WheelDetails: ts.WheelDetails, StorageLocation: ts.StorageLocation, PurchaseDate: ts.PurchaseDate,
				Retired: ts.Retired, Mounted: ts.Mounted, MountedAxle: ts.MountedAxle, DistanceKm: ts.DistanceKm, LatestTread: ts.LatestTread,
				Attachments: []reports.HistoryAttachment{},
			})
		}
		for _, sw := range h.TyreSwaps {
			out.TyreSwaps = append(out.TyreSwaps, reports.HistoryTyreSwap{
				ID: sw.ID, MountedSetID: sw.MountedSetID, MountedSetName: sw.MountedSetName,
				UnmountedSetID: sw.UnmountedSetID, UnmountedSetName: sw.UnmountedSetName, Axle: sw.Axle,
				SwappedOn: sw.SwappedOn, OdometerKm: sw.OdometerKm, Hours: sw.Hours,
			})
		}
		if sp := h.SpareWheel; sp != nil {
			out.SpareWheel = &reports.HistorySpareWheel{
				Kind: sp.Kind, Brand: sp.Brand, Model: sp.Model, Size: sp.Size, Dot: sp.Dot, TreadMM: sp.TreadMM,
				WheelType: sp.WheelType, WheelSize: sp.WheelSize, Location: sp.Location, PressureBar: sp.PressureBar,
				MaxSpeedKmh: sp.MaxSpeedKmh, PurchaseDate: sp.PurchaseDate, LastCheckedOn: sp.LastCheckedOn,
			}
		}
	}
	return out
}

func (s *Server) publicRecord(r *http.Request, sh store.VehicleShare) (publicRecordJSON, error) {
	ctx := r.Context()
	q := store.New(s.DB.Reader)
	settings, err := q.GetInstanceSettings(ctx)
	if err != nil {
		return publicRecordJSON{}, err
	}
	defaults := auth.DefaultsFromStore(settings)
	loc := i18n.Locale{Lang: shareLang(r), DateFormat: defaults.DateFormat, NumberFormat: defaults.NumberFormat}
	h, err := s.reports.History(ctx, sh.VehicleID, reports.ExportOptions{
		IncludeCosts: sh.IncludeCosts == 1, IncludeNotes: false, OmitRepairs: sh.IncludeRepairs != 1,
		OmitTyres: sh.IncludeTyres != 1, Locale: loc,
	})
	if err != nil {
		return publicRecordJSON{}, err
	}
	h = publicHistory(h, sh)
	v := h.Vehicle
	rec := publicRecordJSON{
		Vehicle: publicVehicleJSON{
			VehicleType: v.VehicleType, Make: v.Make, Model: v.Model, ChassisCode: v.ChassisCode, ModelYear: v.ModelYear,
			EngineCode: v.EngineCode, HSN: v.HSN, TSN: v.TSN, DisplacementCC: v.DisplacementCC, PowerKW: v.PowerKW,
			PowerW: v.PowerW, FuelType: v.FuelType, HasOdometer: v.HasOdometer, CurrentOdometerKm: v.CurrentOdometerKm,
			OdometerUnit: v.OdometerUnit, DisplacementUnit: v.DisplacementUnit, PowerUnit: v.PowerUnit,
			HourMeters: []publicHourMeterJSON{},
		},
		ServiceLogs: []publicServiceJSON{}, Repairs: []publicRepairJSON{}, Reminders: []publicReminderJSON{}, Accessories: []publicAccessoryJSON{},
		TyreSets: []publicTyreSetJSON{}, TyreSwaps: []publicTyreSwapJSON{},
		Specs: h.Specs, SpecEntries: []publicEntryJSON{},
		Formats: toFormatsJSON(defaults),
	}
	if sh.IncludeLicensePlate == 1 {
		rec.Vehicle.LicensePlate = v.LicensePlate
	}
	if sh.IncludeVin == 1 {
		rec.Vehicle.VIN = v.VIN
	}
	if sh.IncludePhoto == 1 {
		_, ok, err := s.vehiclePhoto(ctx, sh.VehicleID)
		if err != nil {
			return publicRecordJSON{}, err
		}
		if ok {
			u := sharedPhotoURL(sh.Token)
			rec.Vehicle.PhotoURL = &u
		}
	}
	meterNames := map[int64]string{}
	for _, m := range v.HourMeters {
		rec.Vehicle.HourMeters = append(rec.Vehicle.HourMeters, publicHourMeterJSON{ID: m.ID, Name: m.Name, CurrentHours: m.CurrentHours})
		meterNames[m.ID] = m.Name
	}
	for _, sv := range h.Services {
		out := publicServiceJSON{
			ServiceDate: sv.Date, OdometerKm: sv.OdometerKm, OdometerRecorded: sv.OdometerRecorded,
			MeterReadings: []publicReadingJSON{}, Items: []publicItemJSON{},
		}
		for _, m := range sv.MeterReadings {
			out.MeterReadings = append(out.MeterReadings, publicReadingJSON{HourMeterID: m.HourMeterID, Hours: m.Hours})
		}
		for _, it := range sv.Items {
			out.Items = append(out.Items, publicItemJSON{
				Category: it.Category, Name: it.Name, Brand: it.Brand, Specification: it.Specification, QuantityMl: it.QuantityMl,
				QuantityUnit: it.QuantityUnit, OEMPartNumber: it.OEMPartNumber, AftermarketPartNumber: it.AftermarketPartNumber,
				Axle: it.Axle,
			})
		}
		// The history export leaves costs out unless asked; only copy them then.
		if sh.IncludeCosts == 1 {
			for i, it := range sv.Items {
				out.Items[i].CostCents = it.CostCents
			}
			out.ExtraCostCents, out.ExtraCostLabel, out.TotalCents = sv.ExtraCostCents, sv.ExtraCostLabel, sv.TotalCents
		}
		rec.ServiceLogs = append(rec.ServiceLogs, out)
	}
	// h.Repairs is already empty unless the link includes them (publicHistory).
	for _, rp := range h.Repairs {
		out := publicRepairJSON{
			Title: rp.Title, CompletedOn: rp.CompletedOn, OdometerKm: rp.OdometerKm, OdometerRecorded: rp.OdometerRecorded,
			MeterReadings: []publicReadingJSON{}, Parts: []publicRepairPartJSON{},
		}
		for _, m := range rp.MeterReadings {
			out.MeterReadings = append(out.MeterReadings, publicReadingJSON{HourMeterID: m.HourMeterID, Hours: m.Hours})
		}
		if sh.IncludeRepairDiagnosis == 1 {
			symptom, cause := rp.Symptom, rp.RootCause
			out.Symptom, out.RootCause = &symptom, &cause
		}
		for _, pt := range rp.Parts {
			out.Parts = append(out.Parts, publicRepairPartJSON{Name: pt.Name, OEMPartNumber: pt.OEMPartNumber,
				AftermarketBrand: pt.AftermarketBrand, AftermarketPartNumber: pt.AftermarketPartNumber, Quantity: pt.Quantity})
		}
		if sh.IncludeCosts == 1 {
			for i, pt := range rp.Parts {
				out.Parts[i].UnitCostCents = pt.UnitCostCents
			}
			out.PartsTotalCents = rp.PartsTotal
		}
		rec.Repairs = append(rec.Repairs, out)
	}
	if sh.IncludeAccessories == 1 {
		for _, a := range h.Accessories {
			out := publicAccessoryJSON{
				Name: a.Name, Manufacturer: a.Manufacturer, Model: a.Model, PartNumber: a.PartNumber, InstalledOn: a.InstalledOn,
				RemovedOn: a.RemovedOn, WarrantyUntil: a.WarrantyUntil, InstalledOdometerKm: a.InstalledOdometerKm,
			}
			if len(a.InstalledHours) > 0 {
				out.InstalledHours = &publicReadingJSON{HourMeterID: a.InstalledHours[0].HourMeterID, Hours: a.InstalledHours[0].Hours}
			}
			out.RemovedOdometerKm = a.RemovedOdometerKm
			if len(a.RemovedHours) > 0 {
				out.RemovedHours = &publicReadingJSON{HourMeterID: a.RemovedHours[0].HourMeterID, Hours: a.RemovedHours[0].Hours}
			}
			rec.Accessories = append(rec.Accessories, out)
		}
	}
	if sh.IncludeTyres == 1 {
		for _, ts := range h.TyreSets {
			out := publicTyreSetJSON{
				ID: ts.ID, Name: ts.Name, Season: ts.Season, Brand: ts.Brand, Model: ts.Model,
				SizeFront: ts.SizeFront, SizeRear: ts.SizeRear, DotFront: ts.DotFront, DotRear: ts.DotRear,
				WheelDetails: ts.WheelDetails, StorageLocation: ts.StorageLocation, PurchaseDate: ts.PurchaseDate,
				Retired: ts.Retired, Mounted: ts.Mounted, MountedAxle: ts.MountedAxle, DistanceKm: ts.DistanceKm,
			}
			if ts.LatestTread != nil {
				m := ts.LatestTread
				out.LatestTread = &publicTyreTreadJSON{
					MeasuredOn: m.MeasuredOn, MinDepthMM: m.MinDepthMM,
					FrontLeftMM: m.FrontLeftMM, FrontRightMM: m.FrontRightMM,
					RearLeftMM: m.RearLeftMM, RearRightMM: m.RearRightMM,
					FrontMM: m.FrontMM, RearMM: m.RearMM,
				}
			}
			rec.TyreSets = append(rec.TyreSets, out)
		}
		for _, sw := range h.TyreSwaps {
			out := publicTyreSwapJSON{
				MountedSetID: sw.MountedSetID, MountedSetName: sw.MountedSetName,
				UnmountedSetID: sw.UnmountedSetID, UnmountedSetName: sw.UnmountedSetName, Axle: sw.Axle,
				SwappedOn: sw.SwappedOn, OdometerKm: sw.OdometerKm,
			}
			if len(sw.Hours) > 0 {
				out.Hours = &publicReadingJSON{HourMeterID: sw.Hours[0].HourMeterID, Hours: sw.Hours[0].Hours}
			}
			rec.TyreSwaps = append(rec.TyreSwaps, out)
		}
		if sp := h.SpareWheel; sp != nil {
			rec.SpareWheel = &publicTyreSpareWheelJSON{
				Kind: sp.Kind, Brand: sp.Brand, Model: sp.Model, Size: sp.Size, Dot: sp.Dot, TreadMM: sp.TreadMM,
				WheelType: sp.WheelType, WheelSize: sp.WheelSize, Location: sp.Location, PressureBar: sp.PressureBar,
				MaxSpeedKmh: sp.MaxSpeedKmh, PurchaseDate: sp.PurchaseDate, LastCheckedOn: sp.LastCheckedOn,
			}
		}
	}
	for _, e := range h.Entries {
		rec.SpecEntries = append(rec.SpecEntries, publicEntryJSON{Label: e.Label, Value: e.Value})
	}
	if err := s.addPublicReminders(r, &rec, sh.VehicleID, loc, meterNames); err != nil {
		return publicRecordJSON{}, err
	}
	b, err := s.branding(ctx, false)
	if err != nil {
		return publicRecordJSON{}, err
	}
	rec.Branding = publicBrandingJSON{Name: b.Name, LogoURL: b.LogoURL}
	return rec, nil
}

// addPublicReminders adds the vehicle's active reminders, named like in the
// app: the category's (translated) name, or the reminder's own title.
func (s *Server) addPublicReminders(r *http.Request, rec *publicRecordJSON, vehicleID int64, loc i18n.Locale, meterNames map[int64]string) error {
	views, err := s.reminders.List(r.Context(), reminders.Filter{VehicleID: vehicleID})
	if err != nil {
		return err
	}
	cats, err := s.servicelog.ListCategories(r.Context(), true, "")
	if err != nil {
		return err
	}
	names := map[int64]string{}
	for _, c := range cats {
		if c.BuiltinKey.Valid {
			names[c.ID] = loc.T("categories."+c.BuiltinKey.String, nil)
		} else {
			names[c.ID] = c.CustomName.String
		}
	}
	for _, v := range views {
		// Public links don't include inspections (#186).
		if v.InspectionTypeID.Valid {
			continue
		}
		out := publicReminderJSON{
			Name: v.Title, State: v.Status.State, NextDueDate: strPtr(v.NextDueDate), NextDueKm: intPtr(v.NextDueKm),
			NextDueHours: hoursPtr(v.NextDueHoursTenths), RemainingDays: v.Status.RemainingDays, RemainingKm: v.Status.RemainingKm,
			RemainingHours: hoursOf(v.Status.RemainingHoursTenths),
		}
		if v.ServiceCategoryID.Valid {
			if n := names[v.ServiceCategoryID.Int64]; n != "" {
				out.Name = n
			}
		}
		if v.Status.Trigger != "" {
			tr := v.Status.Trigger
			out.Trigger = &tr
		}
		if v.HourMeterID.Valid {
			if n, ok := meterNames[v.HourMeterID.Int64]; ok {
				out.HourMeter = &n
			}
		}
		rec.Reminders = append(rec.Reminders, out)
	}
	return nil
}
