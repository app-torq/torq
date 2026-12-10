package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/specfill"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

type specsJSON struct {
	EngineOilViscosity          string   `json:"engine_oil_viscosity"`
	EngineOilSpec               string   `json:"engine_oil_spec"`
	EngineOilCapacityMl         *int64   `json:"engine_oil_capacity_ml"`
	TransmissionFluidSpec       string   `json:"transmission_fluid_spec"`
	TransmissionFluidCapacityMl *int64   `json:"transmission_fluid_capacity_ml"`
	DifferentialFluidSpec       string   `json:"differential_fluid_spec"`
	DifferentialFluidCapacityMl *int64   `json:"differential_fluid_capacity_ml"`
	BrakeFluidSpec              string   `json:"brake_fluid_spec"`
	BrakeFluidCapacityMl        *int64   `json:"brake_fluid_capacity_ml"`
	CoolantSpec                 string   `json:"coolant_spec"`
	CoolantCapacityMl           *int64   `json:"coolant_capacity_ml"`
	WheelLugTorqueNm            *float64 `json:"wheel_lug_torque_nm"`
	TirePressureFrontBar        *float64 `json:"tire_pressure_front_bar"`
	TirePressureRearBar         *float64 `json:"tire_pressure_rear_bar"`
	TirePressureFrontMaxBar     *float64 `json:"tire_pressure_front_max_bar"`
	TirePressureRearMaxBar      *float64 `json:"tire_pressure_rear_max_bar"`
	// Meta is the per-field provenance (auto-filled from a web source or
	// adjusted by hand); fields without an entry were entered manually.
	Meta map[string]vehicles.SpecMeta `json:"meta"`
	// Motorcycle is always sent; on PUT, omitting it keeps the stored values.
	Motorcycle *motorcycleSpecsJSON `json:"motorcycle"`
	// Parts and Suspension follow the same rule as Motorcycle.
	Parts      *partsSpecsJSON      `json:"parts"`
	Suspension *suspensionSpecsJSON `json:"suspension"`
}

type partsSpecsJSON struct {
	TireSizeFront       string   `json:"tire_size_front"`
	TireSizeRear        string   `json:"tire_size_rear"`
	SparkPlugType       string   `json:"spark_plug_type"`
	SparkPlugGapMinMm   *float64 `json:"spark_plug_gap_min_mm"`
	SparkPlugGapMaxMm   *float64 `json:"spark_plug_gap_max_mm"`
	SparkPlugCount      *int64   `json:"spark_plug_count"`
	OilFilterPartNumber string   `json:"oil_filter_part_number"`
}

func (p *partsSpecsJSON) domain() *vehicles.PartsSpecs {
	if p == nil {
		return nil
	}
	return &vehicles.PartsSpecs{
		TireSizeFront: p.TireSizeFront, TireSizeRear: p.TireSizeRear, SparkPlugType: p.SparkPlugType,
		SparkPlugGapMinMm: p.SparkPlugGapMinMm, SparkPlugGapMaxMm: p.SparkPlugGapMaxMm, SparkPlugCount: p.SparkPlugCount,
		OilFilterPartNumber: p.OilFilterPartNumber,
	}
}

type suspensionSpecsJSON struct {
	PreloadFront           string   `json:"preload_front"`
	PreloadRear            string   `json:"preload_rear"`
	CompressionFrontClicks *int64   `json:"compression_front_clicks"`
	CompressionRearClicks  *int64   `json:"compression_rear_clicks"`
	ReboundFrontClicks     *int64   `json:"rebound_front_clicks"`
	ReboundRearClicks      *int64   `json:"rebound_rear_clicks"`
	SagFrontMm             *float64 `json:"sag_front_mm"`
	SagRearMm              *float64 `json:"sag_rear_mm"`
}

func (m *suspensionSpecsJSON) domain() *vehicles.SuspensionSpecs {
	if m == nil {
		return nil
	}
	return &vehicles.SuspensionSpecs{
		PreloadFront: m.PreloadFront, PreloadRear: m.PreloadRear,
		CompressionFrontClicks: m.CompressionFrontClicks, CompressionRearClicks: m.CompressionRearClicks,
		ReboundFrontClicks: m.ReboundFrontClicks, ReboundRearClicks: m.ReboundRearClicks,
		SagFrontMm: m.SagFrontMm, SagRearMm: m.SagRearMm,
	}
}

type motorcycleSpecsJSON struct {
	FinalDrive                 *string  `json:"final_drive"`
	SprocketFrontTeeth         *int64   `json:"sprocket_front_teeth"`
	SprocketRearTeeth          *int64   `json:"sprocket_rear_teeth"`
	ChainSize                  string   `json:"chain_size"`
	ChainLinks                 *int64   `json:"chain_links"`
	ForkOilSpec                string   `json:"fork_oil_spec"`
	ForkOilCapacityMl          *int64   `json:"fork_oil_capacity_ml"`
	ValveClearanceIntakeMinMm  *float64 `json:"valve_clearance_intake_min_mm"`
	ValveClearanceIntakeMaxMm  *float64 `json:"valve_clearance_intake_max_mm"`
	ValveClearanceExhaustMinMm *float64 `json:"valve_clearance_exhaust_min_mm"`
	ValveClearanceExhaustMaxMm *float64 `json:"valve_clearance_exhaust_max_mm"`
}

func (m *motorcycleSpecsJSON) domain() *vehicles.MotorcycleSpecs {
	if m == nil {
		return nil
	}
	return &vehicles.MotorcycleSpecs{
		FinalDrive: m.FinalDrive, SprocketFrontTeeth: m.SprocketFrontTeeth, SprocketRearTeeth: m.SprocketRearTeeth,
		ChainSize: m.ChainSize, ChainLinks: m.ChainLinks, ForkOilSpec: m.ForkOilSpec, ForkOilCapacityMl: m.ForkOilCapacityMl,
		ValveClearanceIntakeMinMm: m.ValveClearanceIntakeMinMm, ValveClearanceIntakeMaxMm: m.ValveClearanceIntakeMaxMm,
		ValveClearanceExhaustMinMm: m.ValveClearanceExhaustMinMm, ValveClearanceExhaustMaxMm: m.ValveClearanceExhaustMaxMm,
	}
}

func toSpecsJSON(s store.VehicleSpec) specsJSON {
	return specsJSON{
		EngineOilViscosity: s.EngineOilViscosity, EngineOilSpec: s.EngineOilSpec, EngineOilCapacityMl: intPtr(s.EngineOilCapacityMl),
		TransmissionFluidSpec: s.TransmissionFluidSpec, TransmissionFluidCapacityMl: intPtr(s.TransmissionFluidCapacityMl),
		DifferentialFluidSpec: s.DifferentialFluidSpec, DifferentialFluidCapacityMl: intPtr(s.DifferentialFluidCapacityMl),
		BrakeFluidSpec: s.BrakeFluidSpec, BrakeFluidCapacityMl: intPtr(s.BrakeFluidCapacityMl),
		CoolantSpec: s.CoolantSpec, CoolantCapacityMl: intPtr(s.CoolantCapacityMl),
		WheelLugTorqueNm: floatPtr(s.WheelLugTorqueNm), TirePressureFrontBar: floatPtr(s.TirePressureFrontBar),
		TirePressureRearBar: floatPtr(s.TirePressureRearBar), TirePressureFrontMaxBar: floatPtr(s.TirePressureFrontMaxBar),
		TirePressureRearMaxBar: floatPtr(s.TirePressureRearMaxBar), Meta: vehicles.ParseSpecsMeta(s.SpecsMeta),
		Motorcycle: &motorcycleSpecsJSON{
			FinalDrive: strPtr(s.FinalDrive), SprocketFrontTeeth: intPtr(s.SprocketFrontTeeth), SprocketRearTeeth: intPtr(s.SprocketRearTeeth),
			ChainSize: s.ChainSize, ChainLinks: intPtr(s.ChainLinks), ForkOilSpec: s.ForkOilSpec, ForkOilCapacityMl: intPtr(s.ForkOilCapacityMl),
			ValveClearanceIntakeMinMm: floatPtr(s.ValveClearanceIntakeMinMm), ValveClearanceIntakeMaxMm: floatPtr(s.ValveClearanceIntakeMaxMm),
			ValveClearanceExhaustMinMm: floatPtr(s.ValveClearanceExhaustMinMm), ValveClearanceExhaustMaxMm: floatPtr(s.ValveClearanceExhaustMaxMm),
		},
		Parts: &partsSpecsJSON{
			TireSizeFront: s.TireSizeFront, TireSizeRear: s.TireSizeRear, SparkPlugType: s.SparkPlugType,
			SparkPlugGapMinMm: floatPtr(s.SparkPlugGapMinMm), SparkPlugGapMaxMm: floatPtr(s.SparkPlugGapMaxMm),
			SparkPlugCount: intPtr(s.SparkPlugCount), OilFilterPartNumber: s.OilFilterPartNumber,
		},
		Suspension: &suspensionSpecsJSON{
			PreloadFront: s.PreloadFront, PreloadRear: s.PreloadRear,
			CompressionFrontClicks: intPtr(s.CompressionFrontClicks), CompressionRearClicks: intPtr(s.CompressionRearClicks),
			ReboundFrontClicks: intPtr(s.ReboundFrontClicks), ReboundRearClicks: intPtr(s.ReboundRearClicks),
			SagFrontMm: floatPtr(s.SagFrontMm), SagRearMm: floatPtr(s.SagRearMm),
		},
	}
}

type specEntryJSON struct {
	ID          int64            `json:"id"`
	Label       string           `json:"label"`
	Value       string           `json:"value"`
	SortOrder   int64            `json:"sort_order"`
	Attachments []attachmentJSON `json:"attachments"`
}

func (s *Server) toSpecEntriesJSON(ctx context.Context, entries []store.VehicleSpecEntry) ([]specEntryJSON, error) {
	out := make([]specEntryJSON, 0, len(entries))
	for _, e := range entries {
		atts, err := s.specEntryAttachments(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, specEntryJSON{ID: e.ID, Label: e.Label, Value: e.Value, SortOrder: e.SortOrder, Attachments: atts})
	}
	return out, nil
}

func (s *Server) getSpecs(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	spec, entries, err := s.vehicles.GetSpecs(r.Context(), id)
	if err != nil {
		return err
	}
	ej, err := s.toSpecEntriesJSON(r.Context(), entries)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": toSpecsJSON(spec), "entries": ej})
	return nil
}

func (s *Server) putSpecs(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in specsJSON
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	spec, err := s.vehicles.PutSpecs(r.Context(), id, vehicles.Specs{
		EngineOilViscosity: in.EngineOilViscosity, EngineOilSpec: in.EngineOilSpec, EngineOilCapacityMl: in.EngineOilCapacityMl,
		TransmissionFluidSpec: in.TransmissionFluidSpec, TransmissionFluidCapacityMl: in.TransmissionFluidCapacityMl,
		DifferentialFluidSpec: in.DifferentialFluidSpec, DifferentialFluidCapacityMl: in.DifferentialFluidCapacityMl,
		BrakeFluidSpec: in.BrakeFluidSpec, BrakeFluidCapacityMl: in.BrakeFluidCapacityMl,
		CoolantSpec: in.CoolantSpec, CoolantCapacityMl: in.CoolantCapacityMl,
		WheelLugTorqueNm: in.WheelLugTorqueNm, TirePressureFrontBar: in.TirePressureFrontBar, TirePressureRearBar: in.TirePressureRearBar,
		TirePressureFrontMaxBar: in.TirePressureFrontMaxBar, TirePressureRearMaxBar: in.TirePressureRearMaxBar,
		Meta: in.Meta, Motorcycle: in.Motorcycle.domain(), Parts: in.Parts.domain(), Suspension: in.Suspension.domain(),
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"specs": toSpecsJSON(spec)})
	return nil
}

func (s *Server) createSpecEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		Label string `json:"label"`
		Value string `json:"value"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.vehicles.CreateSpecEntry(r.Context(), id, in.Label, in.Value)
	if err != nil {
		return err
	}
	ej, err := s.toSpecEntriesJSON(r.Context(), []store.VehicleSpecEntry{e})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": ej[0]})
	return nil
}

func (s *Server) updateSpecEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathSpecEntry(r)
	if err != nil {
		return err
	}
	var in struct {
		Label *string `json:"label"`
		Value *string `json:"value"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.vehicles.UpdateSpecEntry(r.Context(), id, in.Label, in.Value)
	if err != nil {
		return err
	}
	ej, err := s.toSpecEntriesJSON(r.Context(), []store.VehicleSpecEntry{e})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": ej[0]})
	return nil
}

func (s *Server) deleteSpecEntry(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathSpecEntry(r)
	if err != nil {
		return err
	}
	files, err := s.vehicles.DeleteSpecEntry(r.Context(), id, s.collectSpecEntryFiles(id))
	if err != nil {
		return err
	}
	s.removeFiles(files)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) reorderSpecEntries(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	entries, err := s.vehicles.ReorderSpecEntries(r.Context(), id, in.IDs)
	if err != nil {
		return err
	}
	ej, err := s.toSpecEntriesJSON(r.Context(), entries)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": ej})
	return nil
}

// autofillSpecs looks up the vehicle's fluid, wheel and parts specifications
// (and a motorcycle's chain, fork oil and valve clearances) on the web
// (optional feature, TAVILY_API_KEY and GEMINI_API_KEY). It saves nothing:
// the edit dialog shows the values with their sources, and the user saves
// them.
func (s *Server) autofillSpecs(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if s.specfill == nil {
		return apperr.Forbidden("specs.autofill_disabled")
	}
	v, err := s.vehicles.Get(r.Context(), id)
	if err != nil {
		return err
	}
	leave, err := s.enterAutofill(r, "specs")
	if err != nil {
		return err
	}
	defer leave()
	fields, err := s.specfill.Lookup(r.Context(), specfill.Vehicle{
		Make: v.Make, Model: v.Model, ChassisCode: v.ChassisCode, EngineCode: v.EngineCode,
		FuelType: v.FuelType.String, HSN: v.Hsn.String, TSN: v.Tsn.String,
		ModelYear: v.ModelYear.Int64, DisplacementCC: v.DisplacementCc.Int64, PowerKW: v.PowerKw.Int64,
		VehicleType: v.VehicleType,
	})
	switch {
	case errors.Is(err, specfill.ErrNoSources):
		fields = map[string]specfill.Value{}
		for _, k := range specfill.Keys(v.VehicleType) {
			fields[k] = specfill.Value{}
		}
	case err != nil:
		s.Log.ErrorContext(r.Context(), "spec auto-fill failed", "vehicle", id, "err", err)
		return autofillError(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"fields": fields})
	return nil
}

const (
	// autofillsPerHour is how many lookups one user may start per hour on
	// each auto-fill endpoint; every lookup makes several paid API calls.
	autofillsPerHour = 10
	// autofillsAtOnce is how many lookups may run on the instance at once.
	autofillsAtOnce = 2
	// autofillGateKey is the one key of autofillGate: the limit is per instance.
	autofillGateKey = "autofill"
)

// enterAutofill admits an auto-fill lookup on endpoint for the current user:
// the instance-wide gate first, so a refused request doesn't use up the
// user's hourly quota. The caller must call leave when the lookup is done.
func (s *Server) enterAutofill(r *http.Request, endpoint string) (leave func(), err error) {
	if !s.autofillGate.Enter(autofillGateKey) {
		return nil, apperr.Throttled(5)
	}
	if ok, wait := s.autofills.Allow(endpoint + ":" + strconv.FormatInt(currentUser(r).ID, 10)); !ok {
		s.autofillGate.Leave(autofillGateKey)
		return nil, throttledFor(wait)
	}
	return func() { s.autofillGate.Leave(autofillGateKey) }, nil
}

// autofillError tells the admin what to fix: a retired model (GEMINI_MODEL),
// a used-up quota, or a rejected key, for Tavily or Gemini.
func autofillError(err error) error {
	if errors.Is(err, specfill.ErrTimeout) {
		return apperr.BadGateway("specs.autofill_timeout")
	}
	var search *specfill.SearchError
	if errors.As(err, &search) {
		switch search.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return apperr.BadGateway("specs.autofill_search_key_invalid")
		case http.StatusTooManyRequests, 432, 433: // 432/433: Tavily plan or pay-as-you-go limit
			return apperr.BadGateway("specs.autofill_search_quota")
		}
		return apperr.BadGateway("specs.autofill_failed")
	}
	var api *specfill.APIError
	if !errors.As(err, &api) {
		return apperr.BadGateway("specs.autofill_failed")
	}
	code := "specs.autofill_failed"
	switch {
	case api.Status == http.StatusNotFound:
		code = "specs.autofill_model_unavailable"
	case api.Status == http.StatusTooManyRequests:
		code = "specs.autofill_quota"
	case api.Status == http.StatusServiceUnavailable:
		code = "specs.autofill_busy"
	case api.Status == http.StatusUnauthorized || api.Status == http.StatusForbidden ||
		(api.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(api.Message), "api key")):
		code = "specs.autofill_key_invalid"
	}
	return apperr.BadGateway(code)
}

// pathSpecEntry parses the {id} wildcard as a spec entry and checks its
// vehicle for the route's permission.
func (s *Server) pathSpecEntry(r *http.Request) (int64, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return 0, err
	}
	e, err := s.vehicles.GetSpecEntry(r.Context(), id)
	if err != nil {
		return 0, err
	}
	return id, s.guard(r, e.VehicleID)
}
