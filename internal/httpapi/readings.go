package httpapi

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Corrected and deleted odometer and hour meter readings (#80).

// readingLinks names the service entry or project that owns a reading; such
// readings are changed through their record.
type readingLinks struct {
	ServiceLogID *int64 `json:"service_log_id,omitempty"`
	RepairLogID  *int64 `json:"repair_log_id,omitempty"`
	// FuelFillUpID is set on odometer readings only (API level 35).
	FuelFillUpID *int64 `json:"fuel_fill_up_id,omitempty"`
	// ConditionReportID and InspectionID are set on odometer readings only (API level 37).
	ConditionReportID *int64 `json:"condition_report_id,omitempty"`
	InspectionID      *int64 `json:"inspection_id,omitempty"`
}

// readingTrail is shown only while mark_reading_corrections is on.
type readingTrail struct {
	OriginalReadingDate *string `json:"original_reading_date,omitempty"`
	CorrectedAt         *string `json:"corrected_at,omitempty"`
	DeletedAt           *string `json:"deleted_at,omitempty"`
}

// readingNote is the note sent with a correction or quick update; roles
// without notes.view can't change it (#80).
func readingNote(r *http.Request, note *string) *string {
	if !visibilityOf(r.Context()).notes {
		return nil
	}
	return note
}

// shownNote is a reading's note for the response: empty or hidden notes are left out.
func shownNote(r *http.Request, note string) string {
	if !visibilityOf(r.Context()).notes {
		return ""
	}
	return note
}

func linksOf(serviceLogID, repairLogID sql.NullInt64) readingLinks {
	return readingLinks{ServiceLogID: intPtr(serviceLogID), RepairLogID: intPtr(repairLogID)}
}

func trailOf(originalDate, correctedAt, deletedAt sql.NullString) readingTrail {
	return readingTrail{OriginalReadingDate: strPtr(originalDate), CorrectedAt: strPtr(correctedAt), DeletedAt: strPtr(deletedAt)}
}

// markReadingCorrections reports the instance switch that shows corrections
// and deleted readings in the history.
func (s *Server) markReadingCorrections(ctx context.Context) (bool, error) {
	c, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	return c.MarkReadingCorrections == 1, err
}

// confirmDecreaseBody reads the optional {confirm_decrease} body of a delete.
func confirmDecreaseBody(w http.ResponseWriter, r *http.Request) (bool, error) {
	var in struct {
		ConfirmDecrease bool `json:"confirm_decrease"`
	}
	if r.ContentLength == 0 {
		return false, nil
	}
	err := decodeJSON(w, r, &in)
	return in.ConfirmDecrease, err
}

func (s *Server) patchOdometerReading(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	readingID, err := pathID(r, "reading_id")
	if err != nil {
		return err
	}
	var in struct {
		OdometerKm       *int64  `json:"odometer_km"`
		ReadingDate      *string `json:"reading_date"`
		Note             *string `json:"note"`
		ConfirmDecrease  bool    `json:"confirm_decrease"`
		ConfirmLargeJump bool    `json:"confirm_large_jump"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	v, err := s.vehicles.CorrectReading(r.Context(), id, readingID, vehicles.ReadingCorrection{
		Value: in.OdometerKm, ReadingDate: in.ReadingDate, Note: readingNote(r, in.Note), ConfirmDecrease: in.ConfirmDecrease, ConfirmLargeJump: in.ConfirmLargeJump,
	})
	if err != nil {
		return err
	}
	return s.writeVehicleWithReminders(w, r, http.StatusOK, v)
}

func (s *Server) deleteOdometerReading(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	readingID, err := pathID(r, "reading_id")
	if err != nil {
		return err
	}
	confirm, err := confirmDecreaseBody(w, r)
	if err != nil {
		return err
	}
	v, err := s.vehicles.DeleteReading(r.Context(), id, readingID, confirm)
	if err != nil {
		return err
	}
	return s.writeVehicleWithReminders(w, r, http.StatusOK, v)
}

func (s *Server) patchHoursReading(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathMeter(r)
	if err != nil {
		return err
	}
	readingID, err := pathID(r, "reading_id")
	if err != nil {
		return err
	}
	var in struct {
		Hours            *float64 `json:"hours"`
		ReadingDate      *string  `json:"reading_date"`
		Note             *string  `json:"note"`
		ConfirmDecrease  bool     `json:"confirm_decrease"`
		ConfirmLargeJump bool     `json:"confirm_large_jump"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	var tenths *int64
	if in.Hours != nil {
		var v apperr.Validation
		t := hoursField(*in.Hours, "hours", &v)
		if err := v.Err(); err != nil {
			return err
		}
		tenths = &t
	}
	v, err := s.vehicles.CorrectHoursReading(r.Context(), id, readingID, vehicles.ReadingCorrection{
		Value: tenths, ReadingDate: in.ReadingDate, Note: readingNote(r, in.Note), ConfirmDecrease: in.ConfirmDecrease, ConfirmLargeJump: in.ConfirmLargeJump,
	})
	if err != nil {
		return err
	}
	return s.writeVehicleWithReminders(w, r, http.StatusOK, v)
}

func (s *Server) deleteHoursReading(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathMeter(r)
	if err != nil {
		return err
	}
	readingID, err := pathID(r, "reading_id")
	if err != nil {
		return err
	}
	confirm, err := confirmDecreaseBody(w, r)
	if err != nil {
		return err
	}
	v, err := s.vehicles.DeleteHoursReading(r.Context(), id, readingID, confirm)
	if err != nil {
		return err
	}
	return s.writeVehicleWithReminders(w, r, http.StatusOK, v)
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// deref is the string or "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
