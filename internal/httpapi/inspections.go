package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/inspections"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/store"
)

// Periodic technical inspections (#186): the per-vehicle switch, inspection
// types, inspections with their defects and files, and repair projects made
// from defects. The repairs package knows nothing of inspections: making a
// project from a defect is composed here (Constitution II).

type inspectionTypeJSON struct {
	ID             int64  `json:"id"`
	VehicleID      int64  `json:"vehicle_id"`
	Name           string `json:"name"`
	IntervalMonths int64  `json:"interval_months"`
	LeadDays       int64  `json:"lead_days"`
	// LatestInspectionID and NextDueDate are of the type's latest
	// inspection; null without one.
	LatestInspectionID *int64  `json:"latest_inspection_id"`
	NextDueDate        *string `json:"next_due_date"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
}

func toInspectionTypeJSON(t inspections.Type) inspectionTypeJSON {
	return inspectionTypeJSON{
		ID: t.ID, VehicleID: t.VehicleID, Name: t.Name, IntervalMonths: t.IntervalMonths, LeadDays: t.LeadDays,
		LatestInspectionID: intPtr(t.LatestInspectionID), NextDueDate: strPtr(t.NextDueDate),
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}
}

type inspectionDefectJSON struct {
	ID          int64  `json:"id"`
	Description string `json:"description"`
	RepairID    *int64 `json:"repair_id"`
	// Repair is null without repairs.view.
	Repair *findingRepairJSON `json:"repair"`
}

type inspectionJSON struct {
	ID                 int64                  `json:"id"`
	VehicleID          int64                  `json:"vehicle_id"`
	InspectionTypeID   int64                  `json:"inspection_type_id"`
	InspectionTypeName string                 `json:"inspection_type_name"`
	InspectionDate     string                 `json:"inspection_date"`
	OdometerKm         *int64                 `json:"odometer_km"`
	Result             string                 `json:"result"`
	NextDueDate        *string                `json:"next_due_date"`
	Notes              string                 `json:"notes"`
	Defects            []inspectionDefectJSON `json:"defects"`
	Attachments        []attachmentJSON       `json:"attachments"`
	CreatedAt          string                 `json:"created_at"`
	UpdatedAt          string                 `json:"updated_at"`
}

// defectRepair is the project made from a defect as the defect shows it:
// null without repairs.view or when there is none.
func (s *Server) defectRepair(ctx context.Context, d store.InspectionDefect) (*findingRepairJSON, error) {
	if !d.RepairLogID.Valid || !visibilityOf(ctx).repairs {
		return nil, nil
	}
	rep, err := store.New(s.DB.Reader).GetRepair(ctx, d.RepairLogID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &findingRepairJSON{ID: rep.ID, Title: rep.Title, Status: rep.Status}, nil
}

func (s *Server) toInspectionJSON(ctx context.Context, in inspections.Inspection, files []attachmentJSON) (inspectionJSON, error) {
	out := inspectionJSON{
		ID: in.ID, VehicleID: in.VehicleID, InspectionTypeID: in.InspectionTypeID, InspectionTypeName: in.TypeName,
		InspectionDate: in.InspectionDate, OdometerKm: intPtr(in.OdometerKm), Result: in.Result, NextDueDate: strPtr(in.NextDueDate),
		Notes: in.Notes, Defects: make([]inspectionDefectJSON, 0, len(in.Defects)), Attachments: orEmpty(files),
		CreatedAt: in.CreatedAt, UpdatedAt: in.UpdatedAt,
	}
	if !visibilityOf(ctx).notes {
		out.Notes = ""
	}
	for _, d := range in.Defects {
		rep, err := s.defectRepair(ctx, d)
		if err != nil {
			return out, err
		}
		out.Defects = append(out.Defects, inspectionDefectJSON{ID: d.ID, Description: d.Description, RepairID: intPtr(d.RepairLogID), Repair: rep})
	}
	return out, nil
}

// inspectionJSONOf is toInspectionJSON with the inspection's files loaded;
// none without attachments.view.
func (s *Server) inspectionJSONOf(ctx context.Context, in inspections.Inspection) (inspectionJSON, error) {
	var files []attachmentJSON
	if visibilityOf(ctx).attachments {
		var err error
		if files, err = toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForInspection(ctx, nid(in.ID))); err != nil {
			return inspectionJSON{}, err
		}
	}
	return s.toInspectionJSON(ctx, in, files)
}

func (s *Server) writeInspection(w http.ResponseWriter, r *http.Request, status int, in inspections.Inspection) error {
	j, err := s.inspectionJSONOf(r.Context(), in)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"inspection": j})
	return nil
}

// setInspectionTracking switches inspections for a vehicle; types and
// inspections are kept when it is switched off.
func (s *Server) setInspectionTracking(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		var v apperr.Validation
		v.Add("enabled", "validation.required")
		return v.Err()
	}
	if err := s.inspections.SetTracking(r.Context(), id, *in.Enabled); err != nil {
		return err
	}
	v, err := s.vehicles.Get(r.Context(), id)
	if err != nil {
		return err
	}
	vj, err := s.vehicleOut(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"vehicle": vj})
	return nil
}

type inspectionTypeRequest struct {
	Name           string `json:"name"`
	IntervalMonths *int64 `json:"interval_months"`
	LeadDays       *int64 `json:"lead_days"`
}

func (in inspectionTypeRequest) domain() inspections.TypeInput {
	return inspections.TypeInput{Name: in.Name, IntervalMonths: in.IntervalMonths, LeadDays: in.LeadDays}
}

func (s *Server) listInspectionTypes(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	list, err := s.inspections.ListTypes(r.Context(), id)
	if err != nil {
		return err
	}
	items := make([]inspectionTypeJSON, 0, len(list))
	for _, t := range list {
		items = append(items, toInspectionTypeJSON(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"inspection_types": items})
	return nil
}

func (s *Server) createInspectionType(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in inspectionTypeRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.inspections.CreateType(r.Context(), id, in.domain())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"inspection_type": toInspectionTypeJSON(t)})
	return nil
}

func (s *Server) updateInspectionType(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathInspectionType(r)
	if err != nil {
		return err
	}
	var in inspectionTypeRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	t, err := s.inspections.UpdateType(r.Context(), id, in.domain())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"inspection_type": toInspectionTypeJSON(t)})
	return nil
}

func (s *Server) deleteInspectionType(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathInspectionType(r)
	if err != nil {
		return err
	}
	if err := s.inspections.DeleteType(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type inspectionDefectRequest struct {
	ID          int64  `json:"id"`
	Description string `json:"description"`
}

type inspectionRequest struct {
	InspectionTypeID int64                     `json:"inspection_type_id"`
	InspectionDate   string                    `json:"inspection_date"`
	OdometerKm       *int64                    `json:"odometer_km"`
	Result           string                    `json:"result"`
	Notes            string                    `json:"notes"`
	NextDueDate      *string                   `json:"next_due_date"`
	Defects          []inspectionDefectRequest `json:"defects"`
}

func (in inspectionRequest) domain() inspections.Input {
	out := inspections.Input{
		InspectionTypeID: in.InspectionTypeID, InspectionDate: in.InspectionDate, OdometerKm: in.OdometerKm,
		Result: in.Result, Notes: in.Notes, NextDueDate: in.NextDueDate,
	}
	for _, d := range in.Defects {
		out.Defects = append(out.Defects, inspections.DefectInput{ID: d.ID, Description: d.Description})
	}
	return out
}

func (s *Server) listInspections(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	list, err := s.inspections.List(ctx, id)
	if err != nil {
		return err
	}
	files := map[int64][]attachmentJSON{}
	if visibilityOf(ctx).attachments {
		rows, err := store.New(s.DB.Reader).ListInspectionAttachmentsForVehicle(ctx, id)
		if err != nil {
			return err
		}
		for _, a := range rows {
			files[a.InspectionID.Int64] = append(files[a.InspectionID.Int64], toAttachmentJSON(a))
		}
	}
	items := make([]inspectionJSON, 0, len(list))
	for _, in := range list {
		j, err := s.toInspectionJSON(ctx, in, files[in.ID])
		if err != nil {
			return err
		}
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"inspections": items})
	return nil
}

func (s *Server) createInspection(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in inspectionRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	if !visibilityOf(r.Context()).notes {
		d.Notes = "" // what the user can't see stays empty (#49)
	}
	rec, err := s.inspections.Create(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeInspection(w, r, http.StatusCreated, rec)
}

func (s *Server) getInspection(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathInspection(r)
	if err != nil {
		return err
	}
	rec, err := s.inspections.Get(r.Context(), id)
	if err != nil {
		return err
	}
	return s.writeInspection(w, r, http.StatusOK, rec)
}

func (s *Server) replaceInspection(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathInspection(r)
	if err != nil {
		return err
	}
	var in inspectionRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	if !visibilityOf(r.Context()).notes {
		cur, err := s.inspections.Get(r.Context(), id)
		if err != nil {
			return err
		}
		d.Notes = cur.Notes // kept as stored (#49)
	}
	rec, err := s.inspections.Replace(r.Context(), id, d)
	if err != nil {
		return err
	}
	return s.writeInspection(w, r, http.StatusOK, rec)
}

func (s *Server) deleteInspection(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathInspection(r)
	if err != nil {
		return err
	}
	if err := s.inspections.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// inspectionOwner is the upload owner for POST /inspections/{id}/attachments.
func (s *Server) inspectionOwner(r *http.Request, id int64) (attachments.Owner, error) {
	if _, err := s.inspections.VehicleOf(r.Context(), id); err != nil {
		return attachments.Owner{}, err
	}
	return attachments.Owner{InspectionID: id}, nil
}

// createRepairFromDefect makes a planned repair project from a defect: the
// description is its title (shortened) and symptom, and the defect links to
// it. It needs repairs.write on the vehicle as well as the route's
// inspections.write.
func (s *Server) createRepairFromDefect(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	d, err := s.inspections.GetDefect(ctx, id)
	if err != nil {
		return err
	}
	if err := s.guard(r, d.VehicleID); err != nil {
		return err
	}
	user := currentUser(r)
	if !user.Access.CanOn(auth.PermRepairsWrite, d.VehicleID) {
		return apperr.Forbidden("auth.forbidden")
	}
	if err := s.inspections.CheckTracking(ctx, d.VehicleID); err != nil {
		return err
	}
	if d.RepairLogID.Valid {
		return apperr.Conflict(inspections.CodeDefectHasRepair, nil)
	}
	rep, err := s.repairs.Create(ctx, repairs.Input{
		VehicleID: d.VehicleID, Title: repairTitle(d.Description), Status: repairs.StatusPlanned,
		Symptom: d.Description, DefaultPriority: true,
	}, user.ID)
	if err != nil {
		return err
	}
	if _, err := s.inspections.LinkDefectRepair(ctx, d.ID, rep.ID); err != nil {
		if delErr := s.repairs.Delete(context.WithoutCancel(ctx), rep.ID); delErr != nil {
			s.Log.Error("removing repair project after failed creation from defect", "repair", rep.ID, "err", delErr)
		}
		return err
	}
	if rep, err = s.repairs.Get(ctx, rep.ID); err != nil {
		return err
	}
	repJSON, err := s.toRepairJSON(ctx, rep)
	if err != nil {
		return err
	}
	rec, err := s.inspections.Get(ctx, d.InspectionID)
	if err != nil {
		return err
	}
	inJSON, err := s.inspectionJSONOf(ctx, rec)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"repair": repJSON, "inspection": inJSON})
	return nil
}

// pathInspectionType parses {id} as an inspection type and checks its
// vehicle for the route's permission.
func (s *Server) pathInspectionType(r *http.Request) (int64, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return 0, err
	}
	vehicleID, err := s.inspections.TypeVehicle(r.Context(), id)
	if err != nil {
		return 0, err
	}
	return id, s.guard(r, vehicleID)
}

// pathInspection parses {id} as an inspection and checks its vehicle for
// the route's permission.
func (s *Server) pathInspection(r *http.Request) (int64, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return 0, err
	}
	vehicleID, err := s.inspections.VehicleOf(r.Context(), id)
	if err != nil {
		return 0, err
	}
	return id, s.guard(r, vehicleID)
}
