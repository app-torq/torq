// Package tools owns the garage's tool inventory (#185): storage locations,
// the units in them with a grid of compartments, and the tools filed there.
// The inventory is its own record (Constitution II); repair projects link to
// tools through repair_log_tools, which this package maintains. Sizes are
// stored in mm and voltages in V. Callers decide permissions and pass plain
// IDs (Constitution IV).
package tools

import (
	"database/sql"
	"errors"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
)

// Limits of the inventory's values.
const (
	MaxNameLength     = 200
	MaxNotesLength    = 2000
	MaxCategoryLength = 100
	MaxTextLength     = 200
	MaxGridSize       = 50
	MaxSizeMm         = 100000
	MaxVoltageV       = 1000
	// SearchLimit caps the tools one search returns.
	SearchLimit = 500
	// SizeTolerance is how close a tool's size must be to a searched size, in mm.
	SizeTolerance = 0.05
)

// Error codes of the inventory.
const (
	CodeCellsTaken     = "tools.cells_taken"
	CodeLayoutTooSmall = "tools.layout_too_small"
	CodeOutOfBounds    = "validation.out_of_bounds"
)

// Unit kinds.
var UnitKinds = []string{"toolbox", "cabinet", "shelving", "wall", "other"}

// Compartment kinds.
var CompartmentKinds = []string{"drawer", "shelf", "bin", "other"}

// Power sources; "" means not set.
var PowerSources = []string{"", "manual", "battery", "corded", "air", "hydraulic"}

// Standards of a tool's size; "" means not set.
var Standards = []string{"", "metric", "sae"}

// Tool statuses.
const (
	StatusAvailable = "available"
	StatusLent      = "lent"
	StatusBorrowed  = "borrowed"
	StatusMissing   = "missing"
)

// Statuses lists every tool status.
var Statuses = []string{StatusAvailable, StatusLent, StatusBorrowed, StatusMissing}

// Service owns the inventory.
type Service struct {
	DB    *db.DB
	Clock clock.Clock
}

func (s *Service) now() string { return clock.Timestamp(s.Clock.Now()) }

// checkName trims *name and records required/length errors for field.
func checkName(v *apperr.Validation, field string, name *string) {
	*name = strings.TrimSpace(*name)
	if *name == "" {
		v.Add(field, "validation.required")
	} else {
		v.Check(utf8.RuneCountInString(*name) > MaxNameLength, field, "validation.length")
	}
}

// checkText trims *text and records a length error when it exceeds max runes.
func checkText(v *apperr.Validation, field string, text *string, max int) {
	*text = strings.TrimSpace(*text)
	v.Check(utf8.RuneCountInString(*text) > max, field, "validation.length")
}

func checkChoice(v *apperr.Validation, field, value string, choices []string) {
	for _, c := range choices {
		if value == c {
			return
		}
	}
	v.Add(field, "validation.invalid_choice")
}

// checkPositive records errors for a value that must be > 0 and ≤ max.
func checkPositive(v *apperr.Validation, field string, p *float64, max float64) {
	if p == nil {
		return
	}
	switch {
	case math.IsNaN(*p) || math.IsInf(*p, 0):
		v.Add(field, "validation.number")
	case *p <= 0:
		v.Add(field, "validation.positive")
	case *p > max:
		v.Add(field, "validation.range")
	}
}

// notFound maps sql.ErrNoRows to apperr.NotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return apperr.NotFound()
	}
	return err
}

// sameIDs reports whether ids lists every id of want exactly once.
func sameIDs(ids, want []int64) bool {
	if len(ids) != len(want) {
		return false
	}
	known := make(map[int64]bool, len(want))
	for _, id := range want {
		known[id] = true
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if !known[id] || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func orderMismatch() error {
	var v apperr.Validation
	v.Add("ids", "validation.invalid_choice")
	return v.Err()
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

func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}
