package httpapi

import (
	"context"
	"net/http"

	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/tyres"
)

// Tyre and wheel sets, swap history, and tread depth measurements (#104).

type tyreSetJSON struct {
	ID                int64   `json:"id"`
	VehicleID         int64   `json:"vehicle_id"`
	Name              string  `json:"name"`
	Season            string  `json:"season"`
	Brand             string  `json:"brand"`
	Model             string  `json:"model"`
	SizeFront         string  `json:"size_front"`
	SizeRear          string  `json:"size_rear"`
	DotFront          string  `json:"dot_front"`
	DotRear           string  `json:"dot_rear"`
	WheelDetails      string  `json:"wheel_details"`
	StorageLocation   string  `json:"storage_location"`
	PurchaseDate      *string `json:"purchase_date"`
	PurchaseCostCents *int64  `json:"purchase_cost_cents"`
	// Wheels cost and the sum with the tyres cost (#146).
	WheelsCostCents *int64 `json:"wheels_cost_cents"`
	TotalCents      int64  `json:"total_cents"`
	Retired         bool   `json:"retired"`
	Notes           string `json:"notes"`
	Mounted         bool   `json:"mounted"`
	// MountedAxle is all, front or rear, null when not mounted (#214).
	MountedAxle *string        `json:"mounted_axle"`
	DistanceKm  *int64         `json:"distance_km"`
	LatestTread *tyreTreadJSON `json:"latest_tread"`
	TreadCount  int            `json:"tread_count"`
	// Attachments come only with single-set responses (#146).
	Attachments []attachmentJSON `json:"attachments,omitempty"`
	CreatedAt   string           `json:"created_at"`
	UpdatedAt   string           `json:"updated_at"`
}

func toTyreSetJSON(s tyres.Set) tyreSetJSON {
	j := tyreSetJSON{
		ID:                s.ID,
		VehicleID:         s.VehicleID,
		Name:              s.Name,
		Season:            s.Season,
		Brand:             s.Brand,
		Model:             s.Model,
		SizeFront:         s.SizeFront,
		SizeRear:          s.SizeRear,
		DotFront:          s.DotFront,
		DotRear:           s.DotRear,
		WheelDetails:      s.WheelDetails,
		StorageLocation:   s.StorageLocation,
		PurchaseDate:      strPtr(s.PurchaseDate),
		PurchaseCostCents: intPtr(s.PurchaseCostCents),
		WheelsCostCents:   intPtr(s.WheelsCostCents),
		TotalCents:        s.TotalCents(),
		Retired:           s.Retired == 1,
		Notes:             s.Notes,
		Mounted:           s.Mounted,
		MountedAxle:       s.MountedAxle,
		DistanceKm:        s.DistanceKm,
		TreadCount:        s.TreadCount,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
	}
	if s.LatestTread != nil {
		m := toTyreTreadJSON(*s.LatestTread)
		j.LatestTread = &m
	}
	return j
}

type tyreSwapJSON struct {
	ID               int64    `json:"id"`
	VehicleID        int64    `json:"vehicle_id"`
	MountedSetID     *int64   `json:"mounted_set_id"`
	MountedSetName   string   `json:"mounted_set_name"`
	UnmountedSetID   *int64   `json:"unmounted_set_id"`
	UnmountedSetName string   `json:"unmounted_set_name"`
	Axle             string   `json:"axle"`
	SwappedOn        string   `json:"swapped_on"`
	OdometerKm       *int64   `json:"odometer_km"`
	HourMeterID      *int64   `json:"hour_meter_id"`
	Hours            *float64 `json:"hours"`
	ServiceLogID     *int64   `json:"service_log_id"`
	Notes            string   `json:"notes"`
	CreatedAt        string   `json:"created_at"`
	UpdatedAt        string   `json:"updated_at"`
}

func toTyreSwapJSON(sw tyres.Swap) tyreSwapJSON {
	j := tyreSwapJSON{
		ID:               sw.ID,
		VehicleID:        sw.VehicleID,
		MountedSetID:     intPtr(sw.MountedSetID),
		MountedSetName:   sw.MountedSetName,
		UnmountedSetID:   intPtr(sw.UnmountedSetID),
		UnmountedSetName: sw.UnmountedSetName,
		Axle:             sw.Axle,
		SwappedOn:        sw.SwappedOn,
		OdometerKm:       intPtr(sw.OdometerKm),
		ServiceLogID:     intPtr(sw.ServiceLogID),
		Notes:            sw.Notes,
		CreatedAt:        sw.CreatedAt,
		UpdatedAt:        sw.UpdatedAt,
	}
	if h := sw.Hours(); h != nil {
		j.HourMeterID = intPtr(sw.HourMeterID)
		j.Hours = h
	}
	return j
}

type tyreTreadJSON struct {
	ID           int64    `json:"id"`
	TyreSetID    int64    `json:"tyre_set_id"`
	MeasuredOn   string   `json:"measured_on"`
	OdometerKm   *int64   `json:"odometer_km"`
	HourMeterID  *int64   `json:"hour_meter_id"`
	Hours        *float64 `json:"hours"`
	FrontLeftMM  *float64 `json:"front_left_mm"`
	FrontRightMM *float64 `json:"front_right_mm"`
	RearLeftMM   *float64 `json:"rear_left_mm"`
	RearRightMM  *float64 `json:"rear_right_mm"`
	FrontMM      *float64 `json:"front_mm"`
	RearMM       *float64 `json:"rear_mm"`
	MinDepthMM   *float64 `json:"min_depth_mm"`
	Notes        string   `json:"notes"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
}

func toTyreTreadJSON(m tyres.TreadMeasurement) tyreTreadJSON {
	j := tyreTreadJSON{
		ID:           m.ID,
		TyreSetID:    m.TyreSetID,
		MeasuredOn:   m.MeasuredOn,
		OdometerKm:   intPtr(m.OdometerKm),
		FrontLeftMM:  floatPtr(m.FrontLeftMm),
		FrontRightMM: floatPtr(m.FrontRightMm),
		RearLeftMM:   floatPtr(m.RearLeftMm),
		RearRightMM:  floatPtr(m.RearRightMm),
		FrontMM:      floatPtr(m.FrontMm),
		RearMM:       floatPtr(m.RearMm),
		MinDepthMM:   m.MinDepthMM(),
		Notes:        m.Notes,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
	}
	if h := m.Hours(); h != nil {
		j.HourMeterID = intPtr(m.HourMeterID)
		j.Hours = h
	}
	return j
}

type tyreSetRequest struct {
	Name              string  `json:"name"`
	Season            string  `json:"season"`
	Brand             string  `json:"brand"`
	Model             string  `json:"model"`
	SizeFront         string  `json:"size_front"`
	SizeRear          string  `json:"size_rear"`
	DotFront          string  `json:"dot_front"`
	DotRear           string  `json:"dot_rear"`
	WheelDetails      string  `json:"wheel_details"`
	StorageLocation   string  `json:"storage_location"`
	PurchaseDate      *string `json:"purchase_date"`
	PurchaseCostCents *int64  `json:"purchase_cost_cents"`
	WheelsCostCents   *int64  `json:"wheels_cost_cents"`
	Retired           bool    `json:"retired"`
	Notes             string  `json:"notes"`
}

func (in tyreSetRequest) domain() tyres.SetInput {
	return tyres.SetInput{
		Name:              in.Name,
		Season:            in.Season,
		Brand:             in.Brand,
		Model:             in.Model,
		SizeFront:         in.SizeFront,
		SizeRear:          in.SizeRear,
		DotFront:          in.DotFront,
		DotRear:           in.DotRear,
		WheelDetails:      in.WheelDetails,
		StorageLocation:   in.StorageLocation,
		PurchaseDate:      in.PurchaseDate,
		PurchaseCostCents: in.PurchaseCostCents,
		WheelsCostCents:   in.WheelsCostCents,
		Retired:           in.Retired,
		Notes:             in.Notes,
	}
}

type tyreSwapRequest struct {
	MountedSetID   *int64 `json:"mounted_set_id"`
	UnmountedSetID *int64 `json:"unmounted_set_id"`
	// Axle is optional (#214): omitted means all on create and the stored
	// axle on PUT, so clients that don't know axles keep it.
	Axle         *string  `json:"axle"`
	SwappedOn    string   `json:"swapped_on"`
	OdometerKm   *int64   `json:"odometer_km"`
	HourMeterID  *int64   `json:"hour_meter_id"`
	Hours        *float64 `json:"hours"`
	ServiceLogID *int64   `json:"service_log_id"`
	Notes        string   `json:"notes"`
}

func (in tyreSwapRequest) domain() tyres.SwapInput {
	return tyres.SwapInput{
		MountedSetID:   in.MountedSetID,
		UnmountedSetID: in.UnmountedSetID,
		Axle:           deref(in.Axle),
		SwappedOn:      in.SwappedOn,
		OdometerKm:     in.OdometerKm,
		HourMeterID:    in.HourMeterID,
		Hours:          in.Hours,
		ServiceLogID:   in.ServiceLogID,
		Notes:          in.Notes,
	}
}

type tyreTreadRequest struct {
	MeasuredOn   string   `json:"measured_on"`
	OdometerKm   *int64   `json:"odometer_km"`
	HourMeterID  *int64   `json:"hour_meter_id"`
	Hours        *float64 `json:"hours"`
	FrontLeftMM  *float64 `json:"front_left_mm"`
	FrontRightMM *float64 `json:"front_right_mm"`
	RearLeftMM   *float64 `json:"rear_left_mm"`
	RearRightMM  *float64 `json:"rear_right_mm"`
	FrontMM      *float64 `json:"front_mm"`
	RearMM       *float64 `json:"rear_mm"`
	Notes        string   `json:"notes"`
}

func (in tyreTreadRequest) domain() tyres.TreadInput {
	return tyres.TreadInput{
		MeasuredOn:   in.MeasuredOn,
		OdometerKm:   in.OdometerKm,
		HourMeterID:  in.HourMeterID,
		Hours:        in.Hours,
		FrontLeftMM:  in.FrontLeftMM,
		FrontRightMM: in.FrontRightMM,
		RearLeftMM:   in.RearLeftMM,
		RearRightMM:  in.RearRightMM,
		FrontMM:      in.FrontMM,
		RearMM:       in.RearMM,
		Notes:        in.Notes,
	}
}

func keepHiddenTyreSetFields(v visibility, d *tyres.SetInput, cur *tyres.Set) {
	if !v.costs {
		d.PurchaseCostCents, d.WheelsCostCents = nil, nil
		if cur != nil {
			d.PurchaseCostCents, d.WheelsCostCents = intPtr(cur.PurchaseCostCents), intPtr(cur.WheelsCostCents)
		}
	}
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func keepHiddenTyreSwapFields(v visibility, d *tyres.SwapInput, cur *tyres.Swap) {
	// The service entry link is as hidden as the service log (#146).
	if !v.serviceLogs {
		d.ServiceLogID = nil
		if cur != nil {
			d.ServiceLogID = intPtr(cur.ServiceLogID)
		}
	}
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func keepHiddenTyreTreadFields(v visibility, d *tyres.TreadInput, cur *tyres.TreadMeasurement) {
	if !v.notes {
		d.Notes = ""
		if cur != nil {
			d.Notes = cur.Notes
		}
	}
}

func (s *Server) tyreSetAttachments(ctx context.Context, id int64) ([]attachmentJSON, error) {
	if !visibilityOf(ctx).attachments {
		return []attachmentJSON{}, nil
	}
	return toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForTyreSet(ctx, nid(id)))
}

// writeTyreSet answers with one tyre set and its attachments.
func (s *Server) writeTyreSet(w http.ResponseWriter, r *http.Request, status int, set tyres.Set) error {
	j := toTyreSetJSON(set)
	var err error
	if j.Attachments, err = s.tyreSetAttachments(r.Context(), set.ID); err != nil {
		return err
	}
	visibilityOf(r.Context()).tyreSet(&j)
	writeJSON(w, status, map[string]any{"tyre_set": j})
	return nil
}

func writeTyreSwap(w http.ResponseWriter, r *http.Request, status int, sw tyres.Swap) error {
	j := toTyreSwapJSON(sw)
	visibilityOf(r.Context()).tyreSwap(&j)
	writeJSON(w, status, map[string]any{"tyre_swap": j})
	return nil
}

func writeTyreTread(w http.ResponseWriter, r *http.Request, status int, m tyres.TreadMeasurement) error {
	j := toTyreTreadJSON(m)
	visibilityOf(r.Context()).tyreTread(&j)
	writeJSON(w, status, map[string]any{"measurement": j})
	return nil
}

func (s *Server) listTyreSets(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if _, err := s.vehicles.Get(r.Context(), id); err != nil {
		return err
	}
	list, err := s.tyres.ListSets(r.Context(), id)
	if err != nil {
		return err
	}
	v := visibilityOf(r.Context())
	items := make([]tyreSetJSON, 0, len(list))
	for _, set := range list {
		j := toTyreSetJSON(set)
		v.tyreSet(&j)
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) createTyreSet(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in tyreSetRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenTyreSetFields(visibilityOf(r.Context()), &d, nil)
	set, err := s.tyres.CreateSet(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeTyreSet(w, r, http.StatusCreated, set)
}

func (s *Server) getTyreSet(w http.ResponseWriter, r *http.Request) error {
	set, err := s.pathTyreSet(r)
	if err != nil {
		return err
	}
	return s.writeTyreSet(w, r, http.StatusOK, set)
}

func (s *Server) replaceTyreSet(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathTyreSet(r)
	if err != nil {
		return err
	}
	var in tyreSetRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenTyreSetFields(visibilityOf(r.Context()), &d, &cur)
	set, err := s.tyres.ReplaceSet(r.Context(), cur.ID, d)
	if err != nil {
		return err
	}
	return s.writeTyreSet(w, r, http.StatusOK, set)
}

func (s *Server) deleteTyreSet(w http.ResponseWriter, r *http.Request) error {
	set, err := s.pathTyreSet(r)
	if err != nil {
		return err
	}
	if err := s.tyres.DeleteSet(r.Context(), set.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listTyreSwaps(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if _, err := s.vehicles.Get(r.Context(), id); err != nil {
		return err
	}
	list, err := s.tyres.ListSwaps(r.Context(), id)
	if err != nil {
		return err
	}
	v := visibilityOf(r.Context())
	items := make([]tyreSwapJSON, 0, len(list))
	for _, sw := range list {
		j := toTyreSwapJSON(sw)
		v.tyreSwap(&j)
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) createTyreSwap(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in tyreSwapRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenTyreSwapFields(visibilityOf(r.Context()), &d, nil)
	sw, err := s.tyres.CreateSwap(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return writeTyreSwap(w, r, http.StatusCreated, sw)
}

func (s *Server) replaceTyreSwap(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathTyreSwap(r)
	if err != nil {
		return err
	}
	var in tyreSwapRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	if in.Axle == nil {
		d.Axle = cur.Axle
	}
	keepHiddenTyreSwapFields(visibilityOf(r.Context()), &d, &cur)
	sw, err := s.tyres.ReplaceSwap(r.Context(), cur.ID, d)
	if err != nil {
		return err
	}
	return writeTyreSwap(w, r, http.StatusOK, sw)
}

func (s *Server) deleteTyreSwap(w http.ResponseWriter, r *http.Request) error {
	sw, err := s.pathTyreSwap(r)
	if err != nil {
		return err
	}
	if err := s.tyres.DeleteSwap(r.Context(), sw.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listTyreTread(w http.ResponseWriter, r *http.Request) error {
	set, err := s.pathTyreSet(r)
	if err != nil {
		return err
	}
	list, err := s.tyres.ListTread(r.Context(), set.ID)
	if err != nil {
		return err
	}
	v := visibilityOf(r.Context())
	items := make([]tyreTreadJSON, 0, len(list))
	for _, m := range list {
		j := toTyreTreadJSON(m)
		v.tyreTread(&j)
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) createTyreTread(w http.ResponseWriter, r *http.Request) error {
	set, err := s.pathTyreSet(r)
	if err != nil {
		return err
	}
	var in tyreTreadRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenTyreTreadFields(visibilityOf(r.Context()), &d, nil)
	m, err := s.tyres.CreateTread(r.Context(), set.ID, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return writeTyreTread(w, r, http.StatusCreated, m)
}

func (s *Server) replaceTyreTread(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathTyreTread(r)
	if err != nil {
		return err
	}
	var in tyreTreadRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	keepHiddenTyreTreadFields(visibilityOf(r.Context()), &d, &cur)
	m, err := s.tyres.ReplaceTread(r.Context(), cur.ID, d)
	if err != nil {
		return err
	}
	return writeTyreTread(w, r, http.StatusOK, m)
}

func (s *Server) deleteTyreTread(w http.ResponseWriter, r *http.Request) error {
	m, err := s.pathTyreTread(r)
	if err != nil {
		return err
	}
	if err := s.tyres.DeleteTread(r.Context(), m.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// pathTyreSet parses {id} as a tyre set and checks its vehicle for the route's permission.
func (s *Server) pathTyreSet(r *http.Request) (tyres.Set, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return tyres.Set{}, err
	}
	set, err := s.tyres.GetSet(r.Context(), id)
	if err != nil {
		return tyres.Set{}, err
	}
	return set, s.guard(r, set.VehicleID)
}

// pathTyreSwap parses {id} as a tyre swap and checks its vehicle for the route's permission.
func (s *Server) pathTyreSwap(r *http.Request) (tyres.Swap, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return tyres.Swap{}, err
	}
	sw, err := s.tyres.GetSwap(r.Context(), id)
	if err != nil {
		return tyres.Swap{}, err
	}
	return sw, s.guard(r, sw.VehicleID)
}

// pathTyreTread parses {id} as a tread measurement and checks its vehicle for the route's permission.
func (s *Server) pathTyreTread(r *http.Request) (tyres.TreadMeasurement, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return tyres.TreadMeasurement{}, err
	}
	m, err := s.tyres.GetTread(r.Context(), id)
	if err != nil {
		return tyres.TreadMeasurement{}, err
	}
	return m, s.guard(r, m.VehicleID)
}
