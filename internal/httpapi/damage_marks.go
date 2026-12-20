package httpapi

import (
	"context"
	"net/http"

	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/condition"
	"github.com/app-torq/torq/internal/store"
)

// Damage map (#187): marks on a vehicle outline, their photos, and the
// condition findings they can point at.

type conditionFindingRefJSON struct {
	ID          int64  `json:"id"`
	ReportID    int64  `json:"report_id"`
	ReportDate  string `json:"report_date"`
	ReportTitle string `json:"report_title"`
	Area        string `json:"area"`
	Description string `json:"description"`
	Fixed       bool   `json:"fixed"`
	RepairLogID *int64 `json:"repair_log_id"`
}

func toFindingRefJSON(f condition.FindingRef) conditionFindingRefJSON {
	return conditionFindingRefJSON{
		ID: f.ID, ReportID: f.ReportID, ReportDate: f.ReportDate, ReportTitle: f.ReportTitle, Area: f.Area,
		Description: f.Description, Fixed: f.Fixed == 1, RepairLogID: intPtr(f.RepairLogID),
	}
}

type damageMarkJSON struct {
	ID          int64                    `json:"id"`
	VehicleID   int64                    `json:"vehicle_id"`
	View        string                   `json:"view"`
	X           float64                  `json:"x"`
	Y           float64                  `json:"y"`
	Kind        string                   `json:"kind"`
	Note        string                   `json:"note"`
	Fixed       bool                     `json:"fixed"`
	FindingID   *int64                   `json:"finding_id"`
	Finding     *conditionFindingRefJSON `json:"finding"`
	Attachments []attachmentJSON         `json:"attachments"`
	CreatedAt   string                   `json:"created_at"`
	UpdatedAt   string                   `json:"updated_at"`
}

func toDamageMarkJSON(m condition.Mark, photos []attachmentJSON) damageMarkJSON {
	out := damageMarkJSON{
		ID: m.ID, VehicleID: m.VehicleID, View: m.View, X: m.PosX, Y: m.PosY, Kind: m.Kind, Note: m.Note,
		Fixed: m.Fixed == 1, FindingID: intPtr(m.FindingID), Attachments: orEmpty(photos),
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	if m.Finding != nil {
		f := toFindingRefJSON(*m.Finding)
		out.Finding = &f
	}
	return out
}

// damageMarkJSONOf is toDamageMarkJSON with the mark's photos loaded; none
// without attachments.view.
func (s *Server) damageMarkJSONOf(ctx context.Context, m condition.Mark) (damageMarkJSON, error) {
	var photos []attachmentJSON
	if visibilityOf(ctx).attachments {
		var err error
		if photos, err = toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForDamageMark(ctx, nid(m.ID))); err != nil {
			return damageMarkJSON{}, err
		}
	}
	return toDamageMarkJSON(m, photos), nil
}

func (s *Server) writeDamageMark(w http.ResponseWriter, r *http.Request, status int, m condition.Mark) error {
	j, err := s.damageMarkJSONOf(r.Context(), m)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"damage_mark": j})
	return nil
}

type damageMarkRequest struct {
	View      string   `json:"view"`
	X         *float64 `json:"x"`
	Y         *float64 `json:"y"`
	Kind      string   `json:"kind"`
	Note      string   `json:"note"`
	Fixed     bool     `json:"fixed"`
	FindingID *int64   `json:"finding_id"`
}

func (in damageMarkRequest) domain() condition.MarkInput {
	return condition.MarkInput{View: in.View, X: in.X, Y: in.Y, Kind: in.Kind, Note: in.Note, Fixed: in.Fixed, FindingID: in.FindingID}
}

func (s *Server) listDamageMarks(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	marks, err := s.condition.ListMarks(ctx, id)
	if err != nil {
		return err
	}
	photos := map[int64][]attachmentJSON{}
	if visibilityOf(ctx).attachments {
		rows, err := store.New(s.DB.Reader).ListDamageMarkAttachmentsForVehicle(ctx, id)
		if err != nil {
			return err
		}
		for _, a := range rows {
			photos[a.DamageMarkID.Int64] = append(photos[a.DamageMarkID.Int64], toAttachmentJSON(a))
		}
	}
	items := make([]damageMarkJSON, 0, len(marks))
	for _, m := range marks {
		items = append(items, toDamageMarkJSON(m, photos[m.ID]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

func (s *Server) createDamageMark(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in damageMarkRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	m, err := s.condition.CreateMark(r.Context(), id, in.domain(), currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeDamageMark(w, r, http.StatusCreated, m)
}

func (s *Server) getDamageMark(w http.ResponseWriter, r *http.Request) error {
	m, err := s.pathDamageMark(r)
	if err != nil {
		return err
	}
	return s.writeDamageMark(w, r, http.StatusOK, m)
}

func (s *Server) replaceDamageMark(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathDamageMark(r)
	if err != nil {
		return err
	}
	var in damageMarkRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	m, err := s.condition.UpdateMark(r.Context(), cur.ID, in.domain())
	if err != nil {
		return err
	}
	return s.writeDamageMark(w, r, http.StatusOK, m)
}

func (s *Server) deleteDamageMark(w http.ResponseWriter, r *http.Request) error {
	m, err := s.pathDamageMark(r)
	if err != nil {
		return err
	}
	if err := s.condition.DeleteMark(r.Context(), m.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// damageMarkOwner is the upload owner for POST /damage-marks/{id}/attachments.
func (s *Server) damageMarkOwner(r *http.Request, markID int64) (attachments.Owner, error) {
	m, err := s.condition.GetMark(r.Context(), markID)
	if err != nil {
		return attachments.Owner{}, err
	}
	return attachments.Owner{DamageMarkID: m.ID}, nil
}

func (s *Server) listConditionFindingRefs(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	refs, err := s.condition.FindingRefs(r.Context(), id)
	if err != nil {
		return err
	}
	items := make([]conditionFindingRefJSON, 0, len(refs))
	for _, f := range refs {
		items = append(items, toFindingRefJSON(f))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
	return nil
}

// pathDamageMark parses {id} as a damage mark and checks its vehicle for the
// route's permission.
func (s *Server) pathDamageMark(r *http.Request) (condition.Mark, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return condition.Mark{}, err
	}
	m, err := s.condition.GetMark(r.Context(), id)
	if err != nil {
		return condition.Mark{}, err
	}
	return m, s.guard(r, m.VehicleID)
}
