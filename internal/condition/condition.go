package condition

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Areas of a report, in display order.
const (
	AreaBodyPaint     = "body_paint"
	AreaInterior      = "interior"
	AreaUnderbodyRust = "underbody_rust"
	AreaLeaks         = "leaks"
	AreaTyres         = "tyres"
	AreaBrakes        = "brakes"
)

// Areas lists every area in display order; each report has all of them.
var Areas = []string{AreaBodyPaint, AreaInterior, AreaUnderbodyRust, AreaLeaks, AreaTyres, AreaBrakes}

// Ratings of an area.
const (
	RatingGood       = "good"
	RatingFair       = "fair"
	RatingPoor       = "poor"
	RatingNotChecked = "not_checked"
)

// Ratings lists every rating.
var Ratings = []string{RatingGood, RatingFair, RatingPoor, RatingNotChecked}

// ValidArea reports whether a is an area code.
func ValidArea(a string) bool { return slices.Contains(Areas, a) }

// Limits of a report's values.
const (
	MaxTitleLength    = 120
	MaxNotesLength    = 5000
	MaxAreaNoteLength = 2000
	// Plausible maxima of the measurements in mm.
	MaxTreadMm = 50
	MaxPadMm   = 50
	MaxDiscMm  = 100
)

// Service owns condition reports, their findings and the damage map.
type Service struct {
	DB       *db.DB
	Clock    clock.Clock
	Vehicles *vehicles.Service
	// CollectReportFiles, CollectFindingFiles and CollectMarkFiles return the
	// storage keys of a report's, finding's or damage mark's photos inside the
	// deleting transaction; RemoveFiles deletes them after it commits.
	CollectReportFiles  func(ctx context.Context, tx *sql.Tx, reportID int64) ([]string, error)
	CollectFindingFiles func(ctx context.Context, tx *sql.Tx, findingID int64) ([]string, error)
	CollectMarkFiles    func(ctx context.Context, tx *sql.Tx, markID int64) ([]string, error)
	RemoveFiles         func(keys []string)
}

// Measurements are a report's tread depths per wheel and brake pad and disc
// thickness per axle, in mm; nil is not measured.
type Measurements struct {
	TreadFrontLeftMm  *float64
	TreadFrontRightMm *float64
	TreadRearLeftMm   *float64
	TreadRearRightMm  *float64
	TreadFrontMm      *float64
	TreadRearMm       *float64
	PadFrontMm        *float64
	PadRearMm         *float64
	DiscFrontMm       *float64
	DiscRearMm        *float64
}

// AreaInput is an area's rating and note. An empty rating is not_checked.
type AreaInput struct {
	Area   string
	Rating string
	Note   string
}

// Input is a complete report header for create and replace. Areas not
// listed start as not_checked on create and stay unchanged on replace.
type Input struct {
	ReportDate   string
	OdometerKm   *int64
	Title        string
	Notes        string
	Areas        []AreaInput
	Measurements Measurements
}

// Counts summarizes a report's ratings and findings.
type Counts struct {
	Good, Fair, Poor, NotChecked int64
	Findings, OpenFindings       int64
}

func (c *Counts) addRating(rating string) {
	switch rating {
	case RatingGood:
		c.Good++
	case RatingFair:
		c.Fair++
	case RatingPoor:
		c.Poor++
	default:
		c.NotChecked++
	}
}

// Area is one of a report's areas with its findings in append order.
type Area struct {
	store.ConditionReportArea
	Findings []Finding
}

// Report is a stored report with its six areas in display order.
type Report struct {
	store.ConditionReport
	Areas  []Area
	Counts Counts
}

// Summary is a report in the list: its areas' ratings and counts.
type Summary struct {
	store.ConditionReport
	Areas  []store.ConditionReportArea
	Counts Counts
}

// fields names each measurement with its field and maximum.
func (m *Measurements) fields() []struct {
	name string
	p    **float64
	max  float64
} {
	return []struct {
		name string
		p    **float64
		max  float64
	}{
		{"tread_front_left_mm", &m.TreadFrontLeftMm, MaxTreadMm},
		{"tread_front_right_mm", &m.TreadFrontRightMm, MaxTreadMm},
		{"tread_rear_left_mm", &m.TreadRearLeftMm, MaxTreadMm},
		{"tread_rear_right_mm", &m.TreadRearRightMm, MaxTreadMm},
		{"tread_front_mm", &m.TreadFrontMm, MaxTreadMm},
		{"tread_rear_mm", &m.TreadRearMm, MaxTreadMm},
		{"pad_front_mm", &m.PadFrontMm, MaxPadMm},
		{"pad_rear_mm", &m.PadRearMm, MaxPadMm},
		{"disc_front_mm", &m.DiscFrontMm, MaxDiscMm},
		{"disc_rear_mm", &m.DiscRearMm, MaxDiscMm},
	}
}

// validate checks and normalizes in. Field codes: report_date, odometer_km,
// title, notes, measurements.<name>, areas (unknown or repeated area),
// areas.<area>.rating and areas.<area>.note.
func (s *Service) validate(in *Input) error {
	var v apperr.Validation
	in.ReportDate = strings.TrimSpace(in.ReportDate)
	if in.ReportDate == "" {
		v.Add("report_date", "validation.required")
	} else if _, ok := vehicles.ParseDate(in.ReportDate); !ok {
		v.Add("report_date", "validation.date")
	} else {
		v.Check(in.ReportDate > s.Clock.Today(), "report_date", "validation.future_date")
	}
	v.Check(in.OdometerKm != nil && *in.OdometerKm < 0, "odometer_km", "validation.non_negative")
	in.Title = strings.TrimSpace(in.Title)
	v.Check(utf8.RuneCountInString(in.Title) > MaxTitleLength, "title", "validation.length")
	in.Notes = strings.TrimSpace(in.Notes)
	v.Check(utf8.RuneCountInString(in.Notes) > MaxNotesLength, "notes", "validation.length")
	for _, f := range in.Measurements.fields() {
		if x := *f.p; x != nil && (math.IsNaN(*x) || *x < 0 || *x > f.max) {
			v.Add("measurements."+f.name, "validation.range")
		}
	}
	seen := map[string]bool{}
	for i := range in.Areas {
		a := &in.Areas[i]
		if !ValidArea(a.Area) || seen[a.Area] {
			v.Add("areas", "validation.invalid_choice")
			continue
		}
		seen[a.Area] = true
		if a.Rating == "" {
			a.Rating = RatingNotChecked
		}
		v.Check(!slices.Contains(Ratings, a.Rating), "areas."+a.Area+".rating", "validation.invalid_choice")
		a.Note = strings.TrimSpace(a.Note)
		v.Check(utf8.RuneCountInString(a.Note) > MaxAreaNoteLength, "areas."+a.Area+".note", "validation.length")
	}
	return v.Err()
}

// Create records a report with all six areas, raises the vehicle's odometer
// when the report's is higher and re-evaluates its reminders in one
// transaction.
func (s *Service) Create(ctx context.Context, vehicleID int64, in Input, createdBy int64) (Report, error) {
	var out Report
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		veh, err := vehicles.Get(ctx, q, vehicleID)
		if err != nil {
			return err
		}
		if err := s.validate(&in); err != nil {
			return err
		}
		ignoreOdometer(veh, &in)
		now := clock.Timestamp(s.Clock.Now())
		m := in.Measurements
		row, err := q.CreateConditionReport(ctx, store.CreateConditionReportParams{
			VehicleID: veh.ID, ReportDate: in.ReportDate, OdometerKm: nullInt(in.OdometerKm), Title: in.Title, Notes: in.Notes,
			TreadFrontLeftMm: nullFloat(m.TreadFrontLeftMm), TreadFrontRightMm: nullFloat(m.TreadFrontRightMm),
			TreadRearLeftMm: nullFloat(m.TreadRearLeftMm), TreadRearRightMm: nullFloat(m.TreadRearRightMm),
			TreadFrontMm: nullFloat(m.TreadFrontMm), TreadRearMm: nullFloat(m.TreadRearMm),
			PadFrontMm: nullFloat(m.PadFrontMm), PadRearMm: nullFloat(m.PadRearMm),
			DiscFrontMm: nullFloat(m.DiscFrontMm), DiscRearMm: nullFloat(m.DiscRearMm),
			CreatedBy: sql.NullInt64{Int64: createdBy, Valid: createdBy > 0}, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return err
		}
		given := map[string]AreaInput{}
		for _, a := range in.Areas {
			given[a.Area] = a
		}
		for _, code := range Areas {
			a, ok := given[code]
			if !ok {
				a = AreaInput{Area: code, Rating: RatingNotChecked}
			}
			if _, err := q.CreateConditionReportArea(ctx, store.CreateConditionReportAreaParams{
				ReportID: row.ID, Area: code, Rating: a.Rating, Note: a.Note,
			}); err != nil {
				return err
			}
		}
		if err := s.recordReading(ctx, tx, row); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, veh.ID); err != nil {
			return err
		}
		out, err = load(ctx, q, row.ID)
		return err
	})
	return out, err
}

// Replace overwrites a report's header, measurements and the listed areas'
// ratings and notes (PUT). Findings and photos stay.
func (s *Service) Replace(ctx context.Context, id int64, in Input) (Report, error) {
	var out Report
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		veh, err := vehicles.Get(ctx, q, cur.VehicleID)
		if err != nil {
			return err
		}
		if err := s.validate(&in); err != nil {
			return err
		}
		ignoreOdometer(veh, &in)
		m := in.Measurements
		row, err := q.UpdateConditionReport(ctx, store.UpdateConditionReportParams{
			ReportDate: in.ReportDate, OdometerKm: nullInt(in.OdometerKm), Title: in.Title, Notes: in.Notes,
			TreadFrontLeftMm: nullFloat(m.TreadFrontLeftMm), TreadFrontRightMm: nullFloat(m.TreadFrontRightMm),
			TreadRearLeftMm: nullFloat(m.TreadRearLeftMm), TreadRearRightMm: nullFloat(m.TreadRearRightMm),
			TreadFrontMm: nullFloat(m.TreadFrontMm), TreadRearMm: nullFloat(m.TreadRearMm),
			PadFrontMm: nullFloat(m.PadFrontMm), PadRearMm: nullFloat(m.PadRearMm),
			DiscFrontMm: nullFloat(m.DiscFrontMm), DiscRearMm: nullFloat(m.DiscRearMm),
			UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: id,
		})
		if err != nil {
			return err
		}
		for _, a := range in.Areas {
			area, err := q.GetConditionReportAreaByCode(ctx, store.GetConditionReportAreaByCodeParams{ReportID: id, Area: a.Area})
			if err != nil {
				return err
			}
			if err := q.UpdateConditionReportArea(ctx, store.UpdateConditionReportAreaParams{Rating: a.Rating, Note: a.Note, ID: area.ID}); err != nil {
				return err
			}
		}
		if err := s.recordReading(ctx, tx, row); err != nil {
			return err
		}
		if err := s.Vehicles.AfterHistoryChange(ctx, tx, veh.ID); err != nil {
			return err
		}
		out, err = load(ctx, q, id)
		return err
	})
	return out, err
}

// Delete removes a report with its areas, findings, photos and odometer
// reading. Repair projects made from its findings stay. The current odometer
// is not lowered.
func (s *Service) Delete(ctx context.Context, id int64) error {
	var files []string
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		cur, err := get(ctx, q, id)
		if err != nil {
			return err
		}
		if s.CollectReportFiles != nil {
			if files, err = s.CollectReportFiles(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := q.DeleteConditionReport(ctx, id); err != nil {
			return err
		}
		return s.Vehicles.AfterHistoryChange(ctx, tx, cur.VehicleID)
	})
	if err == nil && s.RemoveFiles != nil && len(files) > 0 {
		s.RemoveFiles(files)
	}
	return err
}

// VehicleOf returns the vehicle a report belongs to.
func (s *Service) VehicleOf(ctx context.Context, id int64) (int64, error) {
	r, err := get(ctx, store.New(s.DB.Reader), id)
	return r.VehicleID, err
}

// Get returns a report with its areas and findings.
func (s *Service) Get(ctx context.Context, id int64) (Report, error) {
	return load(ctx, store.New(s.DB.Reader), id)
}

// List returns a vehicle's reports, newest first, with their areas' ratings
// and finding counts.
func (s *Service) List(ctx context.Context, vehicleID int64) ([]Summary, error) {
	q := store.New(s.DB.Reader)
	if _, err := vehicles.Get(ctx, q, vehicleID); err != nil {
		return nil, err
	}
	rows, err := q.ListConditionReportsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	areaRows, err := q.ListConditionReportAreasForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	countRows, err := q.ConditionFindingCountsForVehicle(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	areas := map[int64][]store.ConditionReportArea{}
	for _, a := range areaRows {
		areas[a.ReportID] = append(areas[a.ReportID], a)
	}
	counts := map[int64]store.ConditionFindingCountsForVehicleRow{}
	for _, c := range countRows {
		counts[c.ReportID] = c
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		sum := Summary{ConditionReport: r, Areas: sortAreas(areas[r.ID])}
		for _, a := range sum.Areas {
			sum.Counts.addRating(a.Rating)
		}
		sum.Counts.Findings, sum.Counts.OpenFindings = counts[r.ID].Findings, counts[r.ID].OpenFindings
		out = append(out, sum)
	}
	return out, nil
}

// recordReading replaces the report's odometer reading; reports without an
// odometer get none.
func (s *Service) recordReading(ctx context.Context, tx *sql.Tx, r store.ConditionReport) error {
	q := store.New(tx)
	link := sql.NullInt64{Int64: r.ID, Valid: true}
	if err := q.DeleteConditionReportReading(ctx, link); err != nil {
		return err
	}
	if !r.OdometerKm.Valid {
		return nil
	}
	readingID, err := s.Vehicles.RecordReading(ctx, tx, r.VehicleID, r.ReportDate, r.OdometerKm.Int64, vehicles.SourceConditionReport)
	if err != nil {
		return err
	}
	return q.LinkReadingToConditionReport(ctx, store.LinkReadingToConditionReportParams{ConditionReportID: link, ID: readingID})
}

// ignoreOdometer drops the odometer of reports for vehicles that measure
// hours instead.
func ignoreOdometer(veh store.Vehicle, in *Input) {
	if veh.HasOdometer != 1 {
		in.OdometerKm = nil
	}
}

func get(ctx context.Context, q *store.Queries, id int64) (store.ConditionReport, error) {
	r, err := q.GetConditionReport(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ConditionReport{}, apperr.NotFound()
	}
	return r, err
}

// load returns a report with its areas in display order and their findings.
func load(ctx context.Context, q *store.Queries, id int64) (Report, error) {
	r, err := get(ctx, q, id)
	if err != nil {
		return Report{}, err
	}
	areaRows, err := q.ListConditionReportAreas(ctx, id)
	if err != nil {
		return Report{}, err
	}
	findingRows, err := q.ListConditionFindingsForReport(ctx, id)
	if err != nil {
		return Report{}, err
	}
	byArea := map[int64][]Finding{}
	for _, f := range findingRows {
		byArea[f.AreaID] = append(byArea[f.AreaID], Finding{
			ConditionFinding: store.ConditionFinding{
				ID: f.ID, AreaID: f.AreaID, Description: f.Description, Fixed: f.Fixed, RepairLogID: f.RepairLogID,
				SortOrder: f.SortOrder, CreatedBy: f.CreatedBy, CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
			},
			Area: f.Area, ReportID: r.ID, VehicleID: r.VehicleID, ReportDate: r.ReportDate,
		})
	}
	out := Report{ConditionReport: r}
	for _, a := range sortAreas(areaRows) {
		fs := byArea[a.ID]
		if fs == nil {
			fs = []Finding{}
		}
		out.Areas = append(out.Areas, Area{ConditionReportArea: a, Findings: fs})
		out.Counts.addRating(a.Rating)
		for _, f := range fs {
			out.Counts.Findings++
			if f.Fixed == 0 {
				out.Counts.OpenFindings++
			}
		}
	}
	return out, nil
}

// sortAreas puts areas in display order.
func sortAreas(rows []store.ConditionReportArea) []store.ConditionReportArea {
	slices.SortStableFunc(rows, func(a, b store.ConditionReportArea) int {
		return slices.Index(Areas, a.Area) - slices.Index(Areas, b.Area)
	})
	return rows
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func nullInt(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullFloat(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}
