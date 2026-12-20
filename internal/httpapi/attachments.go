package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/inspections"
	"github.com/app-torq/torq/internal/store"
)

type attachmentJSON struct {
	ID             int64  `json:"id"`
	OriginalName   string `json:"original_name"`
	MimeType       string `json:"mime_type"`
	SizeBytes      int64  `json:"size_bytes"`
	Caption        string `json:"caption"`
	WorkLogEntryID *int64 `json:"work_log_entry_id,omitempty"`
	// Phase is before or after on condition report finding photos (#186).
	Phase     *string `json:"phase,omitempty"`
	URL       string  `json:"url"`
	CreatedAt string  `json:"created_at"`
}

func attachmentURL(id int64) string { return "/api/v1/attachments/" + strconv.FormatInt(id, 10) }

func toAttachmentJSON(a store.Attachment) attachmentJSON {
	return attachmentJSON{
		ID: a.ID, OriginalName: a.OriginalName, MimeType: a.MimeType, SizeBytes: a.SizeBytes,
		Caption: a.Caption, WorkLogEntryID: intPtr(a.WorkLogEntryID), Phase: strPtr(a.PhotoPhase),
		URL: attachmentURL(a.ID), CreatedAt: a.CreatedAt,
	}
}

func toAttachmentList(rows []store.Attachment, err error) ([]attachmentJSON, error) {
	if err != nil {
		return nil, err
	}
	out := make([]attachmentJSON, 0, len(rows))
	for _, a := range rows {
		out = append(out, toAttachmentJSON(a))
	}
	return out, nil
}

func nid(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: true} }

func (s *Server) serviceLogAttachments(ctx context.Context, id int64) ([]attachmentJSON, error) {
	if !visibilityOf(ctx).attachments {
		return []attachmentJSON{}, nil
	}
	return toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForServiceLog(ctx, nid(id)))
}

func (s *Server) repairAttachments(ctx context.Context, id int64) ([]attachmentJSON, error) {
	if !visibilityOf(ctx).attachments {
		return []attachmentJSON{}, nil
	}
	return toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForRepair(ctx, nid(id)))
}

func (s *Server) specEntryAttachments(ctx context.Context, id int64) ([]attachmentJSON, error) {
	if !visibilityOf(ctx).attachments {
		return []attachmentJSON{}, nil
	}
	return toAttachmentList(store.New(s.DB.Reader).ListAttachmentsForSpecEntry(ctx, nid(id)))
}

func (s *Server) vehicleAvatars(ctx context.Context) (map[int64]string, error) {
	rows, err := store.New(s.DB.Reader).ListVehicleAvatars(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]string, len(rows))
	for _, r := range rows {
		out[r.VehicleID.Int64] = attachmentURL(r.ID)
	}
	return out, nil
}

func (s *Server) collectSpecEntryFiles(id int64) func(context.Context, *sql.Tx) ([]string, error) {
	return func(ctx context.Context, tx *sql.Tx) ([]string, error) { return s.files.KeysForSpecEntry(ctx, tx, id) }
}

func (s *Server) removeFiles(keys []string) { s.files.RemoveFiles(keys) }

// receiveUpload streams the multipart "file" part (with optional preceding
// "caption", "work_log_entry_id" and, on finding photos, "phase" fields) into
// the attachment store.
func (s *Server) receiveUpload(w http.ResponseWriter, r *http.Request, owner attachments.Owner, purpose string) (store.Attachment, error) {
	r.Body = http.MaxBytesReader(w, r.Body, s.Config.MaxUploadBytes()+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		return store.Attachment{}, apperr.BadRequest("request.malformed")
	}
	caption := ""
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return store.Attachment{}, apperr.Unprocessable("attachment.missing_file", nil)
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				return store.Attachment{}, apperr.TooLarge(s.Config.MaxUploadMB)
			}
			return store.Attachment{}, apperr.BadRequest("request.malformed")
		}
		switch part.FormName() {
		case "caption":
			b, err := io.ReadAll(io.LimitReader(part, 1024))
			if err != nil {
				return store.Attachment{}, apperr.BadRequest("request.malformed")
			}
			caption = string(b)
		case "work_log_entry_id":
			b, err := io.ReadAll(io.LimitReader(part, 64))
			if err != nil {
				return store.Attachment{}, apperr.BadRequest("request.malformed")
			}
			if owner.RepairLogID > 0 {
				raw := strings.TrimSpace(string(b))
				if raw != "" {
					entryID, err := strconv.ParseInt(raw, 10, 64)
					if err != nil || entryID <= 0 {
						var v apperr.Validation
						v.Add("work_log_entry_id", "validation.positive")
						return store.Attachment{}, v.Err()
					}
					entry, err := s.repairs.GetWorkLogEntry(r.Context(), entryID)
					if err != nil {
						if e, ok := apperr.As(err); ok && e.Code == "not_found" {
							var v apperr.Validation
							v.Add("work_log_entry_id", "repair.work_log_wrong_project")
							return store.Attachment{}, v.Err()
						}
						return store.Attachment{}, err
					}
					if entry.RepairLogID != owner.RepairLogID {
						var v apperr.Validation
						v.Add("work_log_entry_id", "repair.work_log_wrong_project")
						return store.Attachment{}, v.Err()
					}
					owner.WorkLogEntryID = entryID
				}
			}
		case "phase":
			b, err := io.ReadAll(io.LimitReader(part, 64))
			if err != nil {
				return store.Attachment{}, apperr.BadRequest("request.malformed")
			}
			// Finding photos only; the store refuses unknown values. An
			// empty field keeps the owner's default.
			if raw := strings.TrimSpace(string(b)); owner.ConditionFindingID > 0 && raw != "" {
				owner.Phase = raw
			}
		case "file":
			return s.files.Save(r.Context(), part, part.FileName(), owner, purpose, caption, currentUser(r).ID)
		}
	}
}

func (s *Server) uploadTo(owner func(id int64) attachments.Owner) handlerFunc {
	return s.uploadToOwner(func(_ *http.Request, id int64) (attachments.Owner, error) { return owner(id), nil })
}

// uploadToOwner is uploadTo for owners that need a lookup, such as finding
// photos whose default phase depends on the finding (#186). owner may return
// not_found for a missing record.
func (s *Server) uploadToOwner(owner func(r *http.Request, id int64) (attachments.Owner, error)) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r, "id")
		if err != nil {
			return err
		}
		o, err := owner(r, id)
		if err != nil {
			return err
		}
		if err := s.guardOwner(r, o); err != nil {
			return err
		}
		if !currentUser(r).Access.Can(auth.PermAttachmentsView) {
			return apperr.Forbidden("auth.forbidden")
		}
		a, err := s.receiveUpload(w, r, o, attachments.PurposeFile)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusCreated, map[string]any{"attachment": toAttachmentJSON(a)})
		return nil
	}
}

func (s *Server) putAvatar(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	if _, err := s.vehicles.Get(r.Context(), id); err != nil {
		return err
	}
	if _, err := s.receiveUpload(w, r, attachments.Owner{VehicleID: id}, attachments.PurposeAvatar); err != nil {
		return err
	}
	v, err := s.vehicles.Get(r.Context(), id)
	if err != nil {
		return err
	}
	out, err := s.vehicleOut(r.Context(), v)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"vehicle": out})
	return nil
}

func (s *Server) deleteAvatar(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	a, err := store.New(s.DB.Reader).GetVehicleAvatar(r.Context(), nid(id))
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.files.Delete(r.Context(), a.ID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// inlineTypes are shown in the browser; everything else (HEIC, ZIP) is always
// a download.
var inlineTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "application/pdf": true}

// getAttachment serves a file to signed-in users with headers that prevent the
// browser from interpreting it as anything but the sniffed type (R18).
func (s *Server) getAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.guardAttachment(r, id, attachmentRead); err != nil {
		return err
	}
	a, f, err := s.files.Open(r.Context(), id)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	disposition := "attachment"
	if r.URL.Query().Get("download") != "1" && inlineTypes[a.MimeType] {
		disposition = "inline"
	}
	h := w.Header()
	h.Set("Content-Type", a.MimeType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	// Revalidated on every use (cheap: Last-Modified), so a shared device
	// keeps no files of a user who signed out.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": a.OriginalName}))
	modified, _ := time.Parse(time.RFC3339, a.CreatedAt)
	http.ServeContent(w, r, "", modified, f)
	return nil
}

func (s *Server) patchAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.guardAttachment(r, id, attachmentWrite); err != nil {
		return err
	}
	var in struct {
		Caption *string `json:"caption"`
		// Phase is for finding photos only (#186).
		Phase *string `json:"phase"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	a, err := s.files.Get(r.Context(), id)
	if err != nil {
		return err
	}
	if in.Phase != nil && (!a.ConditionFindingID.Valid || !attachments.ValidPhase(*in.Phase)) {
		var v apperr.Validation
		v.Add("phase", "validation.invalid")
		return v.Err()
	}
	// A body without phase sets the caption, as before #186: a missing
	// caption clears it.
	if in.Caption != nil || in.Phase == nil {
		caption := ""
		if in.Caption != nil {
			caption = *in.Caption
		}
		if a, err = s.files.UpdateCaption(r.Context(), id, caption); err != nil {
			return err
		}
	}
	if in.Phase != nil {
		if a, err = s.files.UpdatePhase(r.Context(), id, *in.Phase); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"attachment": toAttachmentJSON(a)})
	return nil
}

func (s *Server) deleteAttachment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.guardAttachment(r, id, attachmentDelete); err != nil {
		return err
	}
	if err := s.files.Delete(r.Context(), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// guardOwner checks the vehicle of the record an upload goes to, for the
// route's permission.
func (s *Server) guardOwner(r *http.Request, o attachments.Owner) error {
	ctx := r.Context()
	switch {
	case o.ServiceLogID > 0:
		l, err := s.servicelog.Get(ctx, o.ServiceLogID)
		if err != nil {
			return err
		}
		return s.guard(r, l.VehicleID)
	case o.RepairLogID > 0:
		return s.guardRepair(r, o.RepairLogID)
	case o.AccessoryID > 0:
		a, err := s.accessories.Get(ctx, o.AccessoryID)
		if err != nil {
			return err
		}
		return s.guard(r, a.VehicleID)
	case o.TyreSetID > 0:
		t, err := s.tyres.GetSet(ctx, o.TyreSetID)
		if err != nil {
			return err
		}
		return s.guard(r, t.VehicleID)
	case o.SpecEntryID > 0:
		e, err := s.vehicles.GetSpecEntry(ctx, o.SpecEntryID)
		if err != nil {
			return err
		}
		return s.guard(r, e.VehicleID)
	case o.ConditionAreaID > 0:
		q := store.New(s.DB.Reader)
		a, err := q.GetConditionReportArea(ctx, o.ConditionAreaID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		rep, err := q.GetConditionReport(ctx, a.ReportID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		return s.guard(r, rep.VehicleID)
	case o.ConditionFindingID > 0:
		f, err := store.New(s.DB.Reader).GetConditionFindingOwner(ctx, o.ConditionFindingID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		return s.guard(r, f.VehicleID)
	case o.DamageMarkID > 0:
		m, err := s.condition.GetMark(ctx, o.DamageMarkID)
		if err != nil {
			return err
		}
		return s.guard(r, m.VehicleID)
	case o.InspectionID > 0:
		in, err := store.New(s.DB.Reader).GetInspection(ctx, o.InspectionID)
		if err != nil {
			return notFoundIfNoRows(err)
		}
		if err := s.guard(r, in.VehicleID); err != nil {
			return err
		}
		return s.inspectionTrackingOn(ctx, in.VehicleID)
	}
	return s.guard(r, o.VehicleID)
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.NotFound()
	}
	return err
}

// inspectionTrackingOn refuses changes to a vehicle's inspections while its
// inspection tracking is off (#186).
func (s *Server) inspectionTrackingOn(ctx context.Context, vehicleID int64) error {
	on, err := store.New(s.DB.Reader).GetVehicleInspectionTracking(ctx, vehicleID)
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if on == 0 {
		return apperr.Conflict(inspections.CodeTrackingOff, nil)
	}
	return nil
}

// attachmentChange is what a request does with an attachment.
type attachmentChange int

const (
	attachmentRead attachmentChange = iota
	attachmentWrite
	attachmentDelete
)

// guardAttachment checks the attachment's vehicle. Changes need the
// permission that covers its owner: the vehicle photo is part of the vehicle,
// the others belong to a service entry, a project, a spec entry, an
// accessory, a tyre set, a condition report or an inspection. Deleting a
// condition report's or an inspection's file takes their delete permission;
// for the other owners it is a change of the record.
func (s *Server) guardAttachment(r *http.Request, id int64, change attachmentChange) error {
	row, err := store.New(s.DB.Reader).GetAttachmentVehicle(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.NotFound()
	}
	if err != nil {
		return err
	}
	var p auth.Permission
	if change != attachmentRead {
		del := change == attachmentDelete
		switch {
		case row.ConditionAreaID.Valid || row.ConditionFindingID.Valid || row.DamageMarkID.Valid:
			p = auth.PermConditionReportsWrite
			if del {
				p = auth.PermConditionReportsDelete
			}
		case row.InspectionID.Valid:
			p = auth.PermInspectionsWrite
			if del {
				p = auth.PermInspectionsDelete
			}
		case row.ServiceLogID.Valid:
			p = auth.PermServiceLogsWrite
		case row.RepairLogID.Valid:
			p = auth.PermRepairsWrite
		case row.SpecEntryID.Valid:
			p = auth.PermSpecsEdit
		case row.AccessoryID.Valid:
			p = auth.PermAccessoriesWrite
		case row.TyreSetID.Valid:
			p = auth.PermTyresWrite
		default:
			p = auth.PermVehiclesEdit
		}
	}
	if err := s.vehicleGuard(r, row.OwnerVehicleID, p); err != nil {
		return err
	}
	// The vehicle photo is part of the profile; other attachments can be
	// hidden by the role (#49).
	access := currentUser(r).Access
	if !row.AvatarVehicleID.Valid && !access.Can(auth.PermAttachmentsView) {
		return apperr.Forbidden("auth.forbidden")
	}
	// A file is as hidden as the record it belongs to.
	var area auth.Permission
	switch {
	case row.ServiceLogID.Valid:
		area = auth.PermServiceLogsView
	case row.RepairLogID.Valid:
		area = auth.PermRepairsView
	case row.AccessoryID.Valid:
		area = auth.PermAccessoriesView
	case row.TyreSetID.Valid:
		area = auth.PermTyresView
	case row.ConditionAreaID.Valid || row.ConditionFindingID.Valid || row.DamageMarkID.Valid:
		area = auth.PermConditionReportsView
	case row.InspectionID.Valid:
		area = auth.PermInspectionsView
	}
	if area != "" && !access.Can(area) {
		return apperr.Forbidden("auth.forbidden")
	}
	if row.InspectionID.Valid && change != attachmentRead {
		return s.inspectionTrackingOn(r.Context(), row.OwnerVehicleID)
	}
	return nil
}
