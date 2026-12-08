package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/app-torq/torq/internal/accessories"
	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Accessories fitted to a vehicle (#56).

type accessoryJSON struct {
	ID                    int64             `json:"id"`
	VehicleID             int64             `json:"vehicle_id"`
	Name                  string            `json:"name"`
	Manufacturer          string            `json:"manufacturer"`
	Model                 string            `json:"model"`
	PartNumber            string            `json:"part_number"`
	Supplier              string            `json:"supplier"`
	PurchasedOn           *string           `json:"purchased_on"`
	InstalledOn           string            `json:"installed_on"`
	RemovedOn             *string           `json:"removed_on"`
	WarrantyUntil         *string           `json:"warranty_until"`
	WarrantyExpired       bool              `json:"warranty_expired"`
	InstalledOdometerKm   *int64            `json:"installed_odometer_km"`
	InstalledHours        *meterReadingJSON `json:"installed_hours"`
	PartCostCents         *int64            `json:"part_cost_cents"`
	InstallationCostCents *int64            `json:"installation_cost_cents"`
	TotalCents            int64             `json:"total_cents"`
	// What was received back and the readings at removal (#79).
	RefundCents       *int64            `json:"refund_cents"`
	RemovedOdometerKm *int64            `json:"removed_odometer_km"`
	RemovedHours      *meterReadingJSON `json:"removed_hours"`
	Notes             string            `json:"notes"`
	Attachments       []attachmentJSON  `json:"attachments,omitempty"`
	CreatedAt         string            `json:"created_at"`
	UpdatedAt         string            `json:"updated_at"`
}

func (s *Server) toAccessoryJSON(a accessories.Accessory) accessoryJSON {
	j := accessoryJSON{
		ID: a.ID, VehicleID: a.VehicleID, Name: a.Name, Manufacturer: a.Manufacturer, Model: a.Model, PartNumber: a.PartNumber,
		Supplier: a.Supplier, PurchasedOn: strPtr(a.PurchasedOn), InstalledOn: a.InstalledOn, RemovedOn: strPtr(a.RemovedOn),
		WarrantyUntil: strPtr(a.WarrantyUntil), WarrantyExpired: a.WarrantyExpired(s.Clock.Today()),
		InstalledOdometerKm: intPtr(a.InstalledOdometerKm), PartCostCents: intPtr(a.PartCostCents),
		InstallationCostCents: intPtr(a.InstallationCostCents), TotalCents: a.TotalCents(), Notes: a.Notes,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
	if h := a.Hours(); h != nil {
		j.InstalledHours = &meterReadingJSON{HourMeterID: h.MeterID, Hours: vehicles.TenthsToHours(h.HoursTenths)}
	}
	j.RefundCents, j.RemovedOdometerKm = intPtr(a.RefundCents), intPtr(a.RemovedOdometerKm)
	if h := a.RemovedHours(); h != nil {
		j.RemovedHours = &meterReadingJSON{HourMeterID: h.MeterID, Hours: vehicles.TenthsToHours(h.HoursTenths)}
	}
	return j
}

// optional is a JSON value that tells "absent" from null: Set is false when
// the field was omitted, Value is nil for null. Fields added to a request that
// replaces a record use it, so older clients don't clear them.
type optional[T any] struct {
	Set   bool
	Value *T
}

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(b, []byte("null")) {
		o.Value = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

type accessoryInput struct {
	Name                  string            `json:"name"`
	Manufacturer          string            `json:"manufacturer"`
	Model                 string            `json:"model"`
	PartNumber            string            `json:"part_number"`
	Supplier              string            `json:"supplier"`
	PurchasedOn           *string           `json:"purchased_on"`
	InstalledOn           string            `json:"installed_on"`
	RemovedOn             *string           `json:"removed_on"`
	WarrantyUntil         *string           `json:"warranty_until"`
	InstalledOdometerKm   *int64            `json:"installed_odometer_km"`
	InstalledHours        *meterReadingJSON `json:"installed_hours"`
	PartCostCents         *int64            `json:"part_cost_cents"`
	InstallationCostCents *int64            `json:"installation_cost_cents"`
	Notes                 string            `json:"notes"`
	// Added in API level 21 (#79): omitted keeps the stored value.
	RefundCents       optional[int64]            `json:"refund_cents"`
	RemovedOdometerKm optional[int64]            `json:"removed_odometer_km"`
	RemovedHours      optional[meterReadingJSON] `json:"removed_hours"`
}

// domain converts the input; cur is the stored accessory for a replace (nil
// on create), whose values fill in the fields an older client leaves out.
func (in accessoryInput) domain(cur *accessories.Accessory) (accessories.Input, error) {
	out := accessories.Input{
		Name: in.Name, Manufacturer: in.Manufacturer, Model: in.Model, PartNumber: in.PartNumber, Supplier: in.Supplier,
		Notes: in.Notes, InstalledOn: in.InstalledOn, PurchasedOn: in.PurchasedOn, RemovedOn: in.RemovedOn,
		WarrantyUntil: in.WarrantyUntil, InstalledOdometerKm: in.InstalledOdometerKm,
		PartCostCents: in.PartCostCents, InstallationCostCents: in.InstallationCostCents,
	}
	var v apperr.Validation
	if in.InstalledHours != nil {
		out.InstalledHours = &vehicles.HoursReading{MeterID: in.InstalledHours.HourMeterID, HoursTenths: hoursField(in.InstalledHours.Hours, "installed_hours", &v)}
	}
	out.RefundCents, out.RemovedOdometerKm = in.RefundCents.Value, in.RemovedOdometerKm.Value
	if h := in.RemovedHours.Value; h != nil {
		out.RemovedHours = &vehicles.HoursReading{MeterID: h.HourMeterID, HoursTenths: hoursField(h.Hours, "removed_hours", &v)}
	}
	if cur != nil {
		if !in.RefundCents.Set {
			out.RefundCents = intPtr(cur.RefundCents)
		}
		if !in.RemovedOdometerKm.Set {
			out.RemovedOdometerKm = intPtr(cur.RemovedOdometerKm)
		}
		if !in.RemovedHours.Set {
			out.RemovedHours = cur.RemovedHours()
		}
	}
	return out, v.Err()
}

// keepHiddenAccessoryFields stops a user from changing what they can't see:
// costs and notes come from the stored accessory (cur, nil for a new one).
func keepHiddenAccessoryFields(v visibility, d *accessories.Input, cur *accessories.Accessory) {
	if !v.costs {
		d.PartCostCents, d.InstallationCostCents, d.RefundCents = nil, nil, nil
		if cur != nil {
			d.PartCostCents, d.InstallationCostCents, d.RefundCents = intPtr(cur.PartCostCents), intPtr(cur.InstallationCostCents), intPtr(cur.RefundCents)
		}
	}
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func (s *Server) accessoryAttachments(ctx context.Context, id int64) ([]attachmentJSON, error) {
	if !visibilityOf(ctx).attachments {
		return []attachmentJSON{}, nil
	}
	return toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForAccessory(ctx, nid(id)))
}

// writeAccessory answers with one accessory and its attachments.
func (s *Server) writeAccessory(w http.ResponseWriter, r *http.Request, status int, a accessories.Accessory) error {
	j := s.toAccessoryJSON(a)
	var err error
	if j.Attachments, err = s.accessoryAttachments(r.Context(), a.ID); err != nil {
		return err
	}
	visibilityOf(r.Context()).accessory(&j)
	writeJSON(w, status, map[string]any{"accessory": j})
	return nil
}

func (s *Server) listAccessories(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if _, err := s.vehicles.Get(r.Context(), id); err != nil {
		return err
	}
	list, err := s.accessories.List(r.Context(), id)
	if err != nil {
		return err
	}
	s.writeAccessoryList(w, r, list)
	return nil
}

// listAllAccessories lists the accessories of every vehicle the caller can
// see (#120), optionally narrowed to one vehicle.
func (s *Server) listAllAccessories(w http.ResponseWriter, r *http.Request) error {
	vehicleID, err := queryInt(r, "vehicle_id")
	if err != nil {
		return err
	}
	list, err := s.accessories.ListAll(r.Context(), accessories.Filter{VehicleID: vehicleID, VehicleIDs: visibleVehicles(r)})
	if err != nil {
		return err
	}
	s.writeAccessoryList(w, r, list)
	return nil
}

// writeAccessoryList answers with accessories and their total cost, both
// trimmed to what the caller may see.
func (s *Server) writeAccessoryList(w http.ResponseWriter, r *http.Request, list []accessories.Accessory) {
	v := visibilityOf(r.Context())
	items := make([]accessoryJSON, 0, len(list))
	var total int64
	for _, a := range list {
		total += a.TotalCents()
		j := s.toAccessoryJSON(a)
		v.accessory(&j)
		items = append(items, j)
	}
	if !v.costs {
		total = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total_cents": total})
}

func (s *Server) createAccessory(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in accessoryInput
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := in.domain(nil)
	if err != nil {
		return err
	}
	keepHiddenAccessoryFields(visibilityOf(r.Context()), &d, nil)
	a, err := s.accessories.Create(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeAccessory(w, r, http.StatusCreated, a)
}

func (s *Server) getAccessory(w http.ResponseWriter, r *http.Request) error {
	a, err := s.pathAccessory(r)
	if err != nil {
		return err
	}
	return s.writeAccessory(w, r, http.StatusOK, a)
}

func (s *Server) replaceAccessory(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathAccessory(r)
	if err != nil {
		return err
	}
	var in accessoryInput
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d, err := in.domain(&cur)
	if err != nil {
		return err
	}
	keepHiddenAccessoryFields(visibilityOf(r.Context()), &d, &cur)
	a, err := s.accessories.Replace(r.Context(), cur.ID, d)
	if err != nil {
		return err
	}
	return s.writeAccessory(w, r, http.StatusOK, a)
}

func (s *Server) deleteAccessory(w http.ResponseWriter, r *http.Request) error {
	a, err := s.pathAccessory(r)
	if err != nil {
		return err
	}
	if err := s.accessories.Delete(r.Context(), a.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// pathAccessory parses the {id} wildcard as an accessory and checks its
// vehicle for the route's permission.
func (s *Server) pathAccessory(r *http.Request) (accessories.Accessory, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return accessories.Accessory{}, err
	}
	a, err := s.accessories.Get(r.Context(), id)
	if err != nil {
		return accessories.Accessory{}, err
	}
	return a, s.guard(r, a.VehicleID)
}
