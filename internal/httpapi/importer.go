package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/importer"
	"github.com/app-torq/torq/internal/reports"
)

const maxImportBody = 10 << 20

// decodeImportJSON decodes an import payload up to maxImportBody (10 MiB).
// torq JSON exports set disallowUnknown to false for forward compatibility.
func decodeImportJSON(w http.ResponseWriter, r *http.Request, dst any, disallowUnknown bool) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxImportBody)
	dec := json.NewDecoder(r.Body)
	if disallowUnknown {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return &apperr.Error{Status: http.StatusRequestEntityTooLarge, Code: "request.too_large"}
		}
		return apperr.BadRequest("request.malformed")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.BadRequest("request.malformed")
	}
	return nil
}

func (s *Server) previewTorqImport(w http.ResponseWriter, r *http.Request) error {
	var doc reports.History
	if err := decodeImportJSON(w, r, &doc, false); err != nil {
		return err
	}
	if err := checkTorqImportPermissions(currentUser(r).Access, doc); err != nil {
		return err
	}
	out, err := s.importer.PreviewTorqJSON(r.Context(), doc, s.torqImportOptions(r, false))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) commitTorqImport(w http.ResponseWriter, r *http.Request) error {
	var doc reports.History
	if err := decodeImportJSON(w, r, &doc, false); err != nil {
		return err
	}
	if err := checkTorqImportPermissions(currentUser(r).Access, doc); err != nil {
		return err
	}
	out, err := s.importer.CommitTorqJSON(r.Context(), doc, s.torqImportOptions(r, true))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, out)
	return nil
}

func (s *Server) previewVehicleImport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var req importer.BatchImportRequest
	if err := decodeImportJSON(w, r, &req, true); err != nil {
		return err
	}
	if err := s.checkBatchImportPermissions(r, id, req); err != nil {
		return err
	}
	out, err := s.importer.PreviewBatch(r.Context(), id, req, batchImportOptions(r, id))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) commitVehicleImport(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	var req importer.BatchImportRequest
	if err := decodeImportJSON(w, r, &req, true); err != nil {
		return err
	}
	if err := s.checkBatchImportPermissions(r, id, req); err != nil {
		return err
	}
	out, err := s.importer.CommitBatch(r.Context(), id, req, batchImportOptions(r, id))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, out)
	return nil
}

// batchImportOptions passes the caller's category and fuel logging rights on
// the vehicle to the importer.
func batchImportOptions(r *http.Request, vehicleID int64) importer.BatchImportOptions {
	me := currentUser(r)
	return importer.BatchImportOptions{
		UserID:               me.ID,
		CanManageCategories:  me.Access.Can(auth.PermCategoriesManage),
		CanEnableFuelLogging: me.Access.Sees(vehicleID) && me.Access.CanOn(auth.PermFuelLoggingManage, vehicleID),
	}
}

func (s *Server) torqImportOptions(r *http.Request, forCommit bool) importer.TorqImportOptions {
	me := currentUser(r)
	opt := importer.TorqImportOptions{
		UserID:              me.ID,
		IncludeVehicleIDs:   visibilityOf(r.Context()).vehicleIDs,
		CanManageCategories: me.Access.Can(auth.PermCategoriesManage),
		DefaultOdometerUnit: me.Prefs.DistanceUnit,
		// The imported vehicle is new, so the role-wide permission decides.
		CanManageFuelLogging: me.Access.Can(auth.PermFuelLoggingManage),
	}
	if forCommit {
		if _, all := me.Access.Scope(); !all {
			opt.Grant = func(ctx context.Context, tx *sql.Tx, vehicleID int64) error {
				return auth.GrantVehicle(ctx, tx, clock.Timestamp(s.Clock.Now()), me.ID, vehicleID)
			}
		}
	}
	return opt
}

func checkTorqImportPermissions(access auth.Access, doc reports.History) error {
	if (hasNonEmptySpecs(doc.Specs) || len(doc.Entries) > 0) && !access.Can(auth.PermSpecsEdit) {
		return apperr.Forbidden("auth.forbidden")
	}
	if len(doc.ServicePlan) > 0 && (!access.Can(auth.PermRemindersWrite) || !access.Can(auth.PermRemindersView)) {
		return apperr.Forbidden("auth.forbidden")
	}
	if len(doc.Services) > 0 && (!access.Can(auth.PermServiceLogsWrite) || !access.Can(auth.PermServiceLogsView)) {
		return apperr.Forbidden("auth.forbidden")
	}
	if len(doc.Repairs) > 0 && (!access.Can(auth.PermRepairsWrite) || !access.Can(auth.PermRepairsView)) {
		return apperr.Forbidden("auth.forbidden")
	}
	if len(doc.Accessories) > 0 && (!access.Can(auth.PermAccessoriesWrite) || !access.Can(auth.PermAccessoriesView)) {
		return apperr.Forbidden("auth.forbidden")
	}
	if len(doc.FillUps) > 0 && (!access.Can(auth.PermFuelWrite) || !access.Can(auth.PermFuelView)) {
		return apperr.Forbidden("auth.forbidden")
	}
	return nil
}

// hasNonEmptySpecs reports whether a specs map contains any populated value;
// torq exports always include empty strings and nulls for unset spec fields.
func hasNonEmptySpecs(specs map[string]any) bool {
	for _, v := range specs {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			continue
		}
		return true
	}
	return false
}

func (s *Server) checkBatchImportPermissions(r *http.Request, vehicleID int64, req importer.BatchImportRequest) error {
	me := currentUser(r)
	if len(req.Services) > 0 {
		if err := s.vehicleGuard(r, vehicleID, auth.PermServiceLogsWrite); err != nil {
			return err
		}
		if !me.Access.Can(auth.PermServiceLogsView) {
			return apperr.Forbidden("auth.forbidden")
		}
	}
	if len(req.Repairs) > 0 {
		if err := s.vehicleGuard(r, vehicleID, auth.PermRepairsWrite); err != nil {
			return err
		}
		if !me.Access.Can(auth.PermRepairsView) {
			return apperr.Forbidden("auth.forbidden")
		}
	}
	if len(req.Accessories) > 0 {
		if err := s.vehicleGuard(r, vehicleID, auth.PermAccessoriesWrite); err != nil {
			return err
		}
		if !me.Access.Can(auth.PermAccessoriesView) {
			return apperr.Forbidden("auth.forbidden")
		}
	}
	if len(req.FillUps) > 0 {
		if err := s.vehicleGuard(r, vehicleID, auth.PermFuelWrite); err != nil {
			return err
		}
		if !me.Access.Can(auth.PermFuelView) {
			return apperr.Forbidden("auth.forbidden")
		}
	}
	return nil
}
