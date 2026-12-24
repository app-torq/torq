package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/vehicles"
)

type costsJSON struct {
	TotalCents     int64            `json:"total_cents"`
	BySource       map[string]int64 `json:"by_source"`
	ByCostType     map[string]int64 `json:"by_cost_type"`
	DistanceKm     *int64           `json:"distance_km"`
	CostPerKmCents *float64         `json:"cost_per_km_cents"`
	// Hours and CostPerHourCents are set for vehicles tracked by hours only.
	Hours            *float64 `json:"hours"`
	CostPerHourCents *float64 `json:"cost_per_hour_cents"`
	// AccessoryRefundsCents is what was received back for removed
	// accessories; accessories_cents already has it subtracted (#79).
	AccessoryRefundsCents int64 `json:"accessory_refunds_cents"`
}

func toCostsJSON(c reports.Costs) costsJSON {
	return costsJSON{
		TotalCents: c.TotalCents,
		BySource:   map[string]int64{"routine_service_cents": c.RoutineServiceCents, "self_repair_cents": c.SelfRepairCents, "accessories_cents": c.AccessoriesCents, "tyres_cents": c.TyresCents, "fuel_cents": c.FuelCents},
		ByCostType: map[string]int64{"parts_cents": c.PartsCents, "fluids_cents": c.FluidsCents, "other_cents": c.OtherCents},
		DistanceKm: c.DistanceKm, CostPerKmCents: c.CostPerKmCents(),
		Hours: hoursOf(c.HoursTenths), CostPerHourCents: c.CostPerHourCents(),
		AccessoryRefundsCents: c.AccessoryRefundsCents,
	}
}

func (s *Server) costReport(w http.ResponseWriter, r *http.Request) error {
	vehicleID, err := queryInt(r, "vehicle_id")
	if err != nil {
		return err
	}
	if vehicleID != 0 && !currentUser(r).Access.Sees(vehicleID) {
		return apperr.NotFound()
	}
	// The report is all costs, and only of the areas the role sees.
	vis := visibilityOf(r.Context())
	if !vis.costs {
		return apperr.Forbidden("auth.forbidden")
	}
	filter, err := archivedQuery(r, vehicles.All)
	if err != nil {
		return err
	}
	visible := visibleVehicles(r)
	if vehicleID == 0 && filter != vehicles.All {
		rows, err := s.vehicles.List(r.Context(), filter, visible)
		if err != nil {
			return err
		}
		// Never nil, which would mean all vehicles.
		visible = make([]int64, 0, len(rows))
		for _, v := range rows {
			visible = append(visible, v.ID)
		}
	}
	q := r.URL.Query()
	src := reports.CostSources{Services: vis.serviceLogs, Repairs: vis.repairs, Accessories: vis.accessories, Tyres: vis.tyres, Fuel: vis.fuel}
	rep, err := s.reports.CostReportFrom(r.Context(), vehicleID, q.Get("from"), q.Get("to"), visible, src)
	if err != nil {
		return err
	}
	type vehicleCosts struct {
		VehicleID int64 `json:"vehicle_id"`
		costsJSON
	}
	body := struct {
		From string `json:"from"`
		To   string `json:"to"`
		costsJSON
		ByVehicle []vehicleCosts `json:"by_vehicle,omitzero"`
	}{From: rep.From, To: rep.To, costsJSON: toCostsJSON(rep.Costs)}
	if vehicleID == 0 {
		body.ByVehicle = []vehicleCosts{}
		for _, v := range rep.ByVehicle {
			body.ByVehicle = append(body.ByVehicle, vehicleCosts{VehicleID: v.VehicleID, costsJSON: toCostsJSON(v.Costs)})
		}
	}
	writeJSON(w, http.StatusOK, body)
	return nil
}

type timelineJSON struct {
	Kind        string  `json:"kind"`
	ID          int64   `json:"id"`
	Date        string  `json:"date"`
	OdometerKm  int64   `json:"odometer_km"`
	Title       string  `json:"title,omitempty"`
	Subtitle    string  `json:"subtitle,omitempty"`
	EntityID    *int64  `json:"entity_id,omitempty"`
	Axle        string  `json:"axle,omitempty"`
	CategoryIDs []int64 `json:"category_ids,omitempty"`
	TotalCents  int64   `json:"total_cents"`
	// OdometerRecorded is false for entries of a vehicle without an odometer.
	OdometerRecorded bool               `json:"odometer_recorded"`
	MeterReadings    []meterReadingJSON `json:"meter_readings"`
}

func (s *Server) timeline(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	limit, offset, err := pagination(r)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	v := visibilityOf(r.Context())
	items, total, err := s.reports.Timeline(r.Context(), id, q.Get("from"), q.Get("to"), limit, offset, reports.TimelineKinds{Services: v.serviceLogs, Repairs: v.repairs, Accessories: v.accessories, Tyres: v.tyres})
	if err != nil {
		return err
	}
	out := make([]timelineJSON, 0, len(items))
	for _, it := range items {
		j := timelineJSON{Kind: it.Kind, ID: it.ID, Date: it.Date, OdometerKm: it.OdometerKm, Title: it.Title, Subtitle: it.Subtitle, EntityID: it.EntityID, Axle: it.Axle, CategoryIDs: it.CategoryIDs,
			TotalCents: it.TotalCents, OdometerRecorded: it.OdometerRecorded, MeterReadings: readingsOut(it.MeterReadings)}
		if !v.costs {
			j.TotalCents = 0
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, newList(out, total))
	return nil
}

// userHistory is the vehicle's history as the current user may see it, with
// costs and notes when asked for and allowed (#49).
func (s *Server) userHistory(r *http.Request, id int64, costs, notes bool) (reports.History, error) {
	u := currentUser(r)
	v := visibilityOf(r.Context())
	return s.reports.History(r.Context(), id, reports.ExportOptions{
		IncludeCosts: costs && v.costs, IncludeNotes: notes && v.notes,
		OmitServices: !v.serviceLogs, OmitRepairs: !v.repairs, OmitAttachments: !v.attachments, OmitVehicleIDs: !v.vehicleIDs,
		OmitAccessories: !v.accessories, OmitServicePlan: !v.reminders, OmitTyres: !v.tyres, IncludeFuel: v.fuel,
		Locale: i18n.Locale{Lang: u.Prefs.Locale, DateFormat: u.Prefs.DateFormat, NumberFormat: u.Prefs.NumberFormat},
	})
}

// renderUserHistory draws h as a PDF in the current user's language, formats
// and units, with the sections their role sees (#62) and the vehicle photo
// when asked for (#153).
func (s *Server) renderUserHistory(r *http.Request, vehicleID int64, h reports.History, photo bool) ([]byte, error) {
	v := visibilityOf(r.Context())
	in, err := s.pdfInput(r.Context(), h, userLocale(currentUser(r)), true)
	if err != nil {
		return nil, err
	}
	if photo {
		if in.Photo, err = s.pdfPhoto(r.Context(), vehicleID); err != nil {
			return nil, err
		}
	}
	in.ShowServices, in.ShowRepairs, in.ShowVIN, in.ShowPlate = v.serviceLogs, v.repairs, v.vehicleIDs, v.vehicleIDs
	return reports.RenderPDF(in)
}

func historyFileName(h reports.History, date string) string {
	return "torq-" + slug(h.Vehicle.Make) + "-" + slug(h.Vehicle.Model) + "-" + date
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	s = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e").Replace(strings.ToLower(s))
	return strings.Trim(slugRe.ReplaceAllString(s, "-"), "-")
}

func boolQuery(r *http.Request, key string, def bool) (bool, error) {
	switch r.URL.Query().Get(key) {
	case "":
		return def, nil
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	}
	return false, apperr.BadRequest("request.malformed")
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	costs, err := boolQuery(r, "include_costs", true)
	if err != nil {
		return err
	}
	notes, err := boolQuery(r, "include_notes", true)
	if err != nil {
		return err
	}
	// Only the PDF shows the photo; json and csv ignore the option.
	photo, err := boolQuery(r, "include_photo", false)
	if err != nil {
		return err
	}
	format := r.URL.Query().Get("format")
	if format != "" && format != "json" && format != "csv" && format != "pdf" {
		return apperr.BadRequest("request.malformed")
	}
	h, err := s.userHistory(r, id, costs, notes)
	if err != nil {
		return err
	}
	base := historyFileName(h, s.Clock.Today())
	switch format {
	case "pdf":
		b, err := s.renderUserHistory(r, id, h, photo)
		if err != nil {
			return err
		}
		writePDF(w, r, b, base)
		return nil
	case "", "json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if r.URL.Query().Get("download") != "0" {
			w.Header().Set("Content-Disposition", `attachment; filename="`+base+`.json"`)
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(h)
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+base+`.csv"`)
		return reports.WriteCSV(w, h)
	default:
		return apperr.BadRequest("request.malformed")
	}
}
