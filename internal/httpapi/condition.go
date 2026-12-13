package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/condition"
	"github.com/app-torq/torq/internal/repairs"
	"github.com/app-torq/torq/internal/store"
)

// Condition reports, their findings, and repair projects made from findings
// (#186). The repairs package knows nothing of condition reports: making a
// project from a finding is composed here (Constitution II).

type conditionMeasurementsJSON struct {
	TreadFrontLeftMm  *float64 `json:"tread_front_left_mm"`
	TreadFrontRightMm *float64 `json:"tread_front_right_mm"`
	TreadRearLeftMm   *float64 `json:"tread_rear_left_mm"`
	TreadRearRightMm  *float64 `json:"tread_rear_right_mm"`
	TreadFrontMm      *float64 `json:"tread_front_mm"`
	TreadRearMm       *float64 `json:"tread_rear_mm"`
	PadFrontMm        *float64 `json:"pad_front_mm"`
	PadRearMm         *float64 `json:"pad_rear_mm"`
	DiscFrontMm       *float64 `json:"disc_front_mm"`
	DiscRearMm        *float64 `json:"disc_rear_mm"`
}

func toMeasurementsJSON(r store.ConditionReport) conditionMeasurementsJSON {
	return conditionMeasurementsJSON{
		TreadFrontLeftMm: floatPtr(r.TreadFrontLeftMm), TreadFrontRightMm: floatPtr(r.TreadFrontRightMm),
		TreadRearLeftMm: floatPtr(r.TreadRearLeftMm), TreadRearRightMm: floatPtr(r.TreadRearRightMm),
		TreadFrontMm: floatPtr(r.TreadFrontMm), TreadRearMm: floatPtr(r.TreadRearMm),
		PadFrontMm: floatPtr(r.PadFrontMm), PadRearMm: floatPtr(r.PadRearMm),
		DiscFrontMm: floatPtr(r.DiscFrontMm), DiscRearMm: floatPtr(r.DiscRearMm),
	}
}

func (m conditionMeasurementsJSON) domain() condition.Measurements {
	return condition.Measurements{
		TreadFrontLeftMm: m.TreadFrontLeftMm, TreadFrontRightMm: m.TreadFrontRightMm,
		TreadRearLeftMm: m.TreadRearLeftMm, TreadRearRightMm: m.TreadRearRightMm,
		TreadFrontMm: m.TreadFrontMm, TreadRearMm: m.TreadRearMm,
		PadFrontMm: m.PadFrontMm, PadRearMm: m.PadRearMm,
		DiscFrontMm: m.DiscFrontMm, DiscRearMm: m.DiscRearMm,
	}
}

type conditionRatingsJSON struct {
	Good       int64 `json:"good"`
	Fair       int64 `json:"fair"`
	Poor       int64 `json:"poor"`
	NotChecked int64 `json:"not_checked"`
}

// conditionReportBase holds the fields a report has in the list and in
// detail; they differ in their areas.
type conditionReportBase struct {
	ID           int64                     `json:"id"`
	VehicleID    int64                     `json:"vehicle_id"`
	ReportDate   string                    `json:"report_date"`
	OdometerKm   *int64                    `json:"odometer_km"`
	Title        string                    `json:"title"`
	Notes        string                    `json:"notes"`
	Measurements conditionMeasurementsJSON `json:"measurements"`
	Ratings      conditionRatingsJSON      `json:"ratings"`
	Findings     int64                     `json:"findings"`
	OpenFindings int64                     `json:"open_findings"`
	CreatedAt    string                    `json:"created_at"`
	UpdatedAt    string                    `json:"updated_at"`
}

func toConditionReportBase(v visibility, r store.ConditionReport, c condition.Counts) conditionReportBase {
	out := conditionReportBase{
		ID: r.ID, VehicleID: r.VehicleID, ReportDate: r.ReportDate, OdometerKm: intPtr(r.OdometerKm), Title: r.Title, Notes: r.Notes,
		Measurements: toMeasurementsJSON(r),
		Ratings:      conditionRatingsJSON{Good: c.Good, Fair: c.Fair, Poor: c.Poor, NotChecked: c.NotChecked},
		Findings:     c.Findings, OpenFindings: c.OpenFindings, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if !v.notes {
		out.Notes = ""
	}
	return out
}

type conditionAreaRatingJSON struct {
	Area   string `json:"area"`
	Rating string `json:"rating"`
}

type conditionReportSummaryJSON struct {
	conditionReportBase
	Areas []conditionAreaRatingJSON `json:"areas"`
}

type findingRepairJSON struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

type conditionFindingJSON struct {
	ID          int64  `json:"id"`
	Area        string `json:"area"`
	Description string `json:"description"`
	Fixed       bool   `json:"fixed"`
	RepairID    *int64 `json:"repair_id"`
	// Repair is null without repairs.view.
	Repair      *findingRepairJSON `json:"repair"`
	Attachments []attachmentJSON   `json:"attachments"`
	CreatedAt   string             `json:"created_at"`
	UpdatedAt   string             `json:"updated_at"`
}

type conditionAreaJSON struct {
	ID          int64                  `json:"id"`
	Area        string                 `json:"area"`
	Rating      string                 `json:"rating"`
	Note        string                 `json:"note"`
	Attachments []attachmentJSON       `json:"attachments"`
	Findings    []conditionFindingJSON `json:"findings"`
}

type conditionReportJSON struct {
	conditionReportBase
	Areas []conditionAreaJSON `json:"areas"`
}

// conditionPhotos holds a report's photos by area and by finding.
type conditionPhotos struct {
	byArea, byFinding map[int64][]attachmentJSON
}

func (p conditionPhotos) area(id int64) []attachmentJSON    { return orEmpty(p.byArea[id]) }
func (p conditionPhotos) finding(id int64) []attachmentJSON { return orEmpty(p.byFinding[id]) }

// reportPhotos loads a report's photos; none without attachments.view.
func (s *Server) reportPhotos(ctx context.Context, reportID int64) (conditionPhotos, error) {
	p := conditionPhotos{byArea: map[int64][]attachmentJSON{}, byFinding: map[int64][]attachmentJSON{}}
	if !visibilityOf(ctx).attachments {
		return p, nil
	}
	rows, err := store.New(s.DB.Reader).ListAttachmentsForConditionReport(ctx, reportID)
	if err != nil {
		return p, err
	}
	for _, a := range rows {
		switch {
		case a.ConditionAreaID.Valid:
			p.byArea[a.ConditionAreaID.Int64] = append(p.byArea[a.ConditionAreaID.Int64], toAttachmentJSON(a))
		case a.ConditionFindingID.Valid:
			p.byFinding[a.ConditionFindingID.Int64] = append(p.byFinding[a.ConditionFindingID.Int64], toAttachmentJSON(a))
		}
	}
	return p, nil
}

// findingRepair is the project made from a finding as the finding shows it:
// null without repairs.view or when there is none.
func (s *Server) findingRepair(ctx context.Context, f condition.Finding) (*findingRepairJSON, error) {
	if !f.RepairLogID.Valid || !visibilityOf(ctx).repairs {
		return nil, nil
	}
	rep, err := store.New(s.DB.Reader).GetRepair(ctx, f.RepairLogID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &findingRepairJSON{ID: rep.ID, Title: rep.Title, Status: rep.Status}, nil
}

func (s *Server) toFindingJSON(ctx context.Context, f condition.Finding, photos []attachmentJSON) (conditionFindingJSON, error) {
	rep, err := s.findingRepair(ctx, f)
	return conditionFindingJSON{
		ID: f.ID, Area: f.Area, Description: f.Description, Fixed: f.Fixed == 1, RepairID: intPtr(f.RepairLogID),
		Repair: rep, Attachments: orEmpty(photos), CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	}, err
}

// findingJSON is toFindingJSON with the finding's photos loaded.
func (s *Server) findingJSON(ctx context.Context, f condition.Finding) (conditionFindingJSON, error) {
	var photos []attachmentJSON
	if visibilityOf(ctx).attachments {
		var err error
		if photos, err = toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForConditionFinding(ctx, nid(f.ID))); err != nil {
			return conditionFindingJSON{}, err
		}
	}
	return s.toFindingJSON(ctx, f, photos)
}

func (s *Server) toConditionReportJSON(ctx context.Context, rep condition.Report) (conditionReportJSON, error) {
	photos, err := s.reportPhotos(ctx, rep.ID)
	if err != nil {
		return conditionReportJSON{}, err
	}
	out := conditionReportJSON{
		conditionReportBase: toConditionReportBase(visibilityOf(ctx), rep.ConditionReport, rep.Counts),
		Areas:               make([]conditionAreaJSON, 0, len(rep.Areas)),
	}
	for _, a := range rep.Areas {
		area := conditionAreaJSON{
			ID: a.ID, Area: a.Area, Rating: a.Rating, Note: a.Note, Attachments: photos.area(a.ID),
			Findings: make([]conditionFindingJSON, 0, len(a.Findings)),
		}
		for _, f := range a.Findings {
			j, err := s.toFindingJSON(ctx, f, photos.finding(f.ID))
			if err != nil {
				return conditionReportJSON{}, err
			}
			area.Findings = append(area.Findings, j)
		}
		out.Areas = append(out.Areas, area)
	}
	return out, nil
}

func (s *Server) writeConditionReport(w http.ResponseWriter, r *http.Request, status int, rep condition.Report) error {
	j, err := s.toConditionReportJSON(r.Context(), rep)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"condition_report": j})
	return nil
}

func (s *Server) writeFinding(w http.ResponseWriter, r *http.Request, status int, f condition.Finding) error {
	j, err := s.findingJSON(r.Context(), f)
	if err != nil {
		return err
	}
	writeJSON(w, status, map[string]any{"finding": j})
	return nil
}

type conditionAreaRequest struct {
	Area   string `json:"area"`
	Rating string `json:"rating"`
	Note   string `json:"note"`
}

type conditionReportRequest struct {
	ReportDate   string                    `json:"report_date"`
	OdometerKm   *int64                    `json:"odometer_km"`
	Title        string                    `json:"title"`
	Notes        string                    `json:"notes"`
	Areas        []conditionAreaRequest    `json:"areas"`
	Measurements conditionMeasurementsJSON `json:"measurements"`
}

func (in conditionReportRequest) domain() condition.Input {
	out := condition.Input{
		ReportDate: in.ReportDate, OdometerKm: in.OdometerKm, Title: in.Title, Notes: in.Notes,
		Measurements: in.Measurements.domain(),
	}
	for _, a := range in.Areas {
		out.Areas = append(out.Areas, condition.AreaInput{Area: a.Area, Rating: a.Rating, Note: a.Note})
	}
	return out
}

func (s *Server) listConditionReports(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	list, err := s.condition.List(r.Context(), id)
	if err != nil {
		return err
	}
	v := visibilityOf(r.Context())
	items := make([]conditionReportSummaryJSON, 0, len(list))
	for _, rep := range list {
		j := conditionReportSummaryJSON{
			conditionReportBase: toConditionReportBase(v, rep.ConditionReport, rep.Counts),
			Areas:               make([]conditionAreaRatingJSON, 0, len(rep.Areas)),
		}
		for _, a := range rep.Areas {
			j.Areas = append(j.Areas, conditionAreaRatingJSON{Area: a.Area, Rating: a.Rating})
		}
		items = append(items, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"condition_reports": items})
	return nil
}

func (s *Server) createConditionReport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var in conditionReportRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	if !visibilityOf(r.Context()).notes {
		d.Notes = "" // what the user can't see stays empty (#49)
	}
	rep, err := s.condition.Create(r.Context(), id, d, currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeConditionReport(w, r, http.StatusCreated, rep)
}

func (s *Server) getConditionReport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathConditionReport(r)
	if err != nil {
		return err
	}
	rep, err := s.condition.Get(r.Context(), id)
	if err != nil {
		return err
	}
	return s.writeConditionReport(w, r, http.StatusOK, rep)
}

func (s *Server) replaceConditionReport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathConditionReport(r)
	if err != nil {
		return err
	}
	var in conditionReportRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	d := in.domain()
	if !visibilityOf(r.Context()).notes {
		cur, err := s.condition.Get(r.Context(), id)
		if err != nil {
			return err
		}
		d.Notes = cur.Notes // kept as stored (#49)
	}
	rep, err := s.condition.Replace(r.Context(), id, d)
	if err != nil {
		return err
	}
	return s.writeConditionReport(w, r, http.StatusOK, rep)
}

func (s *Server) deleteConditionReport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathConditionReport(r)
	if err != nil {
		return err
	}
	if err := s.condition.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type findingRequest struct {
	Description string `json:"description"`
	// Fixed defaults to false on create and stays as it is on update.
	Fixed *bool `json:"fixed"`
}

func (s *Server) createConditionFinding(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathConditionReport(r)
	if err != nil {
		return err
	}
	area := r.PathValue("area")
	if !condition.ValidArea(area) {
		return apperr.NotFound()
	}
	var in findingRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	f, err := s.condition.CreateFinding(r.Context(), id, area, condition.FindingInput{
		Description: in.Description, Fixed: in.Fixed != nil && *in.Fixed,
	}, currentUser(r).ID)
	if err != nil {
		return err
	}
	return s.writeFinding(w, r, http.StatusCreated, f)
}

func (s *Server) updateConditionFinding(w http.ResponseWriter, r *http.Request) error {
	cur, err := s.pathConditionFinding(r)
	if err != nil {
		return err
	}
	var in findingRequest
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	fixed := cur.Fixed == 1
	if in.Fixed != nil {
		fixed = *in.Fixed
	}
	f, err := s.condition.UpdateFinding(r.Context(), cur.ID, condition.FindingInput{Description: in.Description, Fixed: fixed})
	if err != nil {
		return err
	}
	return s.writeFinding(w, r, http.StatusOK, f)
}

func (s *Server) deleteConditionFinding(w http.ResponseWriter, r *http.Request) error {
	f, err := s.pathConditionFinding(r)
	if err != nil {
		return err
	}
	if err := s.condition.DeleteFinding(r.Context(), f.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// conditionAreaOwner is the upload owner for POST
// /condition-reports/{id}/areas/{area}/attachments; an unknown area is not
// found.
func (s *Server) conditionAreaOwner(r *http.Request, reportID int64) (attachments.Owner, error) {
	area := r.PathValue("area")
	if !condition.ValidArea(area) {
		return attachments.Owner{}, apperr.NotFound()
	}
	a, err := store.New(s.DB.Reader).GetConditionReportAreaByCode(r.Context(), store.GetConditionReportAreaByCodeParams{ReportID: reportID, Area: area})
	if err != nil {
		return attachments.Owner{}, notFoundIfNoRows(err)
	}
	return attachments.Owner{ConditionAreaID: a.ID}, nil
}

// conditionFindingOwner is the upload owner for POST
// /condition-findings/{id}/attachments: photos are "before" while the finding
// is open and "after" once it is fixed, unless the form's phase field says
// otherwise.
func (s *Server) conditionFindingOwner(r *http.Request, findingID int64) (attachments.Owner, error) {
	f, err := s.condition.GetFinding(r.Context(), findingID)
	if err != nil {
		return attachments.Owner{}, err
	}
	phase := attachments.PhaseBefore
	if f.Fixed == 1 {
		phase = attachments.PhaseAfter
	}
	return attachments.Owner{ConditionFindingID: f.ID, Phase: phase}, nil
}

// createRepairFromFinding makes a planned repair project from a finding: the
// description is its title (shortened) and symptom, the finding's photos are
// copied to it, and the finding links to it. It needs repairs.write on the
// vehicle as well as the route's condition_reports.write.
func (s *Server) createRepairFromFinding(w http.ResponseWriter, r *http.Request) error {
	f, err := s.pathConditionFinding(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := currentUser(r)
	if !user.Access.CanOn(auth.PermRepairsWrite, f.VehicleID) {
		return apperr.Forbidden("auth.forbidden")
	}
	if f.RepairLogID.Valid {
		return apperr.Conflict(condition.CodeFindingHasRepair, nil)
	}
	rep, err := s.repairs.Create(ctx, repairs.Input{
		VehicleID: f.VehicleID, Title: repairTitle(f.Description), Status: repairs.StatusPlanned,
		Symptom: f.Description, DefaultPriority: true,
	}, user.ID)
	if err != nil {
		return err
	}
	// undo removes the project (with any photos copied so far) when the
	// finding can't be linked to it.
	undo := func(err error) error {
		if delErr := s.repairs.Delete(context.WithoutCancel(ctx), rep.ID); delErr != nil {
			s.Log.Error("removing repair project after failed creation from finding", "repair", rep.ID, "err", delErr)
		}
		return err
	}
	photos, err := store.New(s.DB.Reader).ListAttachmentsForConditionFinding(ctx, nid(f.ID))
	if err != nil {
		return undo(err)
	}
	for _, p := range photos {
		if _, err := s.files.Copy(ctx, p.ID, attachments.Owner{RepairLogID: rep.ID}, user.ID); err != nil {
			return undo(err)
		}
	}
	linked, err := s.condition.LinkRepair(ctx, f.ID, rep.ID)
	if err != nil {
		return undo(err)
	}
	if rep, err = s.repairs.Get(ctx, rep.ID); err != nil {
		return err
	}
	repJSON, err := s.toRepairJSON(ctx, rep)
	if err != nil {
		return err
	}
	findJSON, err := s.findingJSON(ctx, linked)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"repair": repJSON, "finding": findJSON})
	return nil
}

// repairTitle is text as a repair project title: on one line and at most
// 120 characters, cut at a word boundary with "…" when longer.
func repairTitle(text string) string {
	const maxLen = 120
	t := strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(t) <= maxLen {
		return t
	}
	runes := []rune(t)
	cut := string(runes[:maxLen-1])
	// Drop the last word unless it ends right at the cut.
	if i := strings.LastIndex(cut, " "); i > 0 && runes[maxLen-1] != ' ' {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.-") + "…"
}

type repairOriginJSON struct {
	// Kind is condition_finding or inspection_defect.
	Kind              string  `json:"kind"`
	ConditionReportID *int64  `json:"condition_report_id,omitempty"`
	ReportDate        *string `json:"report_date,omitempty"`
	Area              *string `json:"area,omitempty"`
	// Inspection defects (#186).
	InspectionID       *int64  `json:"inspection_id,omitempty"`
	InspectionDate     *string `json:"inspection_date,omitempty"`
	InspectionTypeName *string `json:"inspection_type_name,omitempty"`
}

// repairOrigin is the record a repair project was made from, if the caller
// may see it: a condition report finding or an inspection defect (#186).
func (s *Server) repairOrigin(ctx context.Context, repairID int64) (*repairOriginJSON, error) {
	u, ok := auth.UserFrom(ctx)
	if !ok {
		return nil, nil
	}
	if u.Access.Can(auth.PermConditionReportsView) {
		o, found, err := s.condition.RepairOrigin(ctx, repairID)
		if err != nil {
			return nil, err
		}
		if found {
			return &repairOriginJSON{Kind: "condition_finding", ConditionReportID: &o.ReportID, ReportDate: &o.ReportDate, Area: &o.Area}, nil
		}
	}
	if u.Access.Can(auth.PermInspectionsView) {
		o, found, err := s.inspections.DefectOrigin(ctx, repairID)
		if err != nil {
			return nil, err
		}
		if found {
			return &repairOriginJSON{Kind: "inspection_defect", InspectionID: &o.InspectionID, InspectionDate: &o.InspectionDate,
				InspectionTypeName: &o.TypeName}, nil
		}
	}
	return nil, nil
}

// pathConditionReport parses {id} as a condition report and checks its
// vehicle for the route's permission.
func (s *Server) pathConditionReport(r *http.Request) (int64, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return 0, err
	}
	vehicleID, err := s.condition.VehicleOf(r.Context(), id)
	if err != nil {
		return 0, err
	}
	return id, s.guard(r, vehicleID)
}

// pathConditionFinding parses {id} as a finding and checks its vehicle for
// the route's permission.
func (s *Server) pathConditionFinding(r *http.Request) (condition.Finding, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return condition.Finding{}, err
	}
	f, err := s.condition.GetFinding(r.Context(), id)
	if err != nil {
		return condition.Finding{}, err
	}
	return f, s.guard(r, f.VehicleID)
}
