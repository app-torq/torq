// Package notify delivers reminder notifications through outbound webhooks
// and, when an administrator sets up a mail server, email (#55). Deliveries are written to an outbox table in the same
// transaction as the reminder transition and sent by a single worker
// (research R10).
package notify

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/mail"
	"github.com/app-torq/torq/internal/notify/presets"
	"github.com/app-torq/torq/internal/reminders/engine"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/vehicles"
)

// Events (data-model §7).
const (
	EventDueSoon       = "reminder_due_soon"
	EventOverdue       = "reminder_overdue"
	EventDigestWeekly  = "digest_weekly"
	EventDigestMonthly = "digest_monthly"
	EventTest          = "test"
)

// Service owns webhook endpoints and deliveries.
type Service struct {
	DB      *db.DB
	Clock   clock.Clock
	BaseURL string
	Version string
	Log     *slog.Logger
	Client  *http.Client
	wake    chan struct{}
	// RetryDelays are the waits before retries 1..3.
	RetryDelays []time.Duration

	// Box seals the SMTP password.
	Box SecretBox
	// SMTPEnv is the mail server set by TORQ_SMTP_*, nil otherwise.
	SMTPEnv *mail.Config
	// Demo stops all mail.
	Demo bool
	// SendMail sends one mail; mail.Send when nil (tests replace it).
	SendMail func(context.Context, mail.Config, mail.Message) error
	// MailRetryDelays are the waits before mail retries 1..3; mail servers
	// often defer first deliveries (greylisting).
	MailRetryDelays []time.Duration
	// links holds the tokens of queued reset and confirmation mail.
	links linkStore
}

// New creates the service with the delivery HTTP client (10 s timeout, no redirects).
func New(d *db.DB, clk clock.Clock, baseURL, version string, log *slog.Logger) *Service {
	return &Service{
		DB: d, Clock: clk, BaseURL: baseURL, Version: version, Log: log,
		Client: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		wake:            make(chan struct{}, 1),
		RetryDelays:     []time.Duration{30 * time.Second, 2 * time.Minute, 10 * time.Minute},
		MailRetryDelays: []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute},
	}
}

// Wake asks the worker to look for due deliveries now (non-blocking).
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// ownerLocale returns the formatting preferences of the endpoint's owner.
func ownerLocale(ctx context.Context, q *store.Queries, wh store.Webhook) i18n.Locale {
	if !wh.OwnerUserID.Valid {
		return i18n.Default
	}
	u, err := q.GetUser(ctx, wh.OwnerUserID.Int64)
	if err != nil {
		return i18n.Default
	}
	return i18n.Locale{Lang: u.Locale, DateFormat: u.DateFormat, NumberFormat: u.NumberFormat}
}

// reminderRow is the reminder + vehicle data needed to describe a reminder.
type reminderRow struct {
	store.Reminder
	Make, Model       string
	LicensePlate      sql.NullString
	CurrentOdometerKm int64
	OdometerUnit      string
	HasOdometer       int64
	// HourMeterName and CurrentHoursTenths describe the reminder's hour meter, if any.
	HourMeterName      sql.NullString
	CurrentHoursTenths sql.NullInt64
}

func ptrInt(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func ptrStr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	v := n.String
	return &v
}

func reminderName(ctx context.Context, q *store.Queries, r store.Reminder, loc i18n.Locale) string {
	if r.Title != "" || !r.ServiceCategoryID.Valid {
		return r.Title
	}
	c, err := q.GetCategory(ctx, r.ServiceCategoryID.Int64)
	if err != nil {
		return ""
	}
	if c.BuiltinKey.Valid {
		return loc.T("categories."+c.BuiltinKey.String, nil)
	}
	return c.CustomName.String
}

// describe builds the reminder/vehicle payload parts and a localized one-line summary.
func (s *Service) describe(ctx context.Context, q *store.Queries, r reminderRow, loc i18n.Locale) (presets.Reminder, presets.Vehicle, string) {
	rem := presets.Reminder{
		ID: r.ID, Name: reminderName(ctx, q, r.Reminder, loc), State: r.State, Trigger: ptrStr(r.StateTrigger),
		NextDueKm: ptrInt(r.NextDueKm), NextDueDate: ptrStr(r.NextDueDate),
	}
	if rem.NextDueKm != nil {
		v := *rem.NextDueKm - r.CurrentOdometerKm
		rem.RemainingKm = &v
	}
	if rem.NextDueDate != nil {
		if due, err := engine.ParseDate(*rem.NextDueDate); err == nil {
			if today, err := engine.ParseDate(s.Clock.Today()); err == nil {
				v := int64(today.DaysUntil(due))
				rem.RemainingDays = &v
			}
		}
	}
	if r.NextDueHoursTenths.Valid && r.CurrentHoursTenths.Valid {
		next := vehicles.TenthsToHours(r.NextDueHoursTenths.Int64)
		remaining := vehicles.TenthsToHours(r.NextDueHoursTenths.Int64 - r.CurrentHoursTenths.Int64)
		rem.HourMeter, rem.NextDueHours, rem.RemainingHours = ptrStr(r.HourMeterName), &next, &remaining
	}
	veh := presets.Vehicle{ID: r.VehicleID, Name: r.Make + " " + r.Model, LicensePlate: ptrStr(r.LicensePlate),
		CurrentOdometerKm: r.CurrentOdometerKm, OdometerUnit: r.OdometerUnit}

	var parts []string
	if rem.RemainingKm != nil {
		if *rem.RemainingKm >= 0 {
			parts = append(parts, loc.T("notify.remaining_km", map[string]string{"value": loc.Distance(*rem.RemainingKm, r.OdometerUnit)}))
		} else {
			parts = append(parts, loc.T("notify.over_km", map[string]string{"value": loc.Distance(-*rem.RemainingKm, r.OdometerUnit)}))
		}
	}
	if rem.RemainingHours != nil {
		if left := r.NextDueHoursTenths.Int64 - r.CurrentHoursTenths.Int64; left >= 0 {
			parts = append(parts, loc.T("notify.remaining_hours", map[string]string{"value": loc.Hours(left)}))
		} else {
			parts = append(parts, loc.T("notify.over_hours", map[string]string{"value": loc.Hours(-left)}))
		}
	}
	if rem.RemainingDays != nil {
		switch d := *rem.RemainingDays; {
		case d == 0:
			parts = append(parts, loc.T("notify.due_today", nil))
		case d > 0:
			parts = append(parts, loc.T("notify.remaining_days", map[string]string{"value": loc.Number(d)}))
		default:
			parts = append(parts, loc.T("notify.over_days", map[string]string{"value": loc.Number(-d)}))
		}
	}
	var due []string
	if rem.NextDueKm != nil {
		due = append(due, loc.T("notify.due_at_km", map[string]string{"value": loc.Distance(*rem.NextDueKm, r.OdometerUnit)}))
	}
	if rem.NextDueHours != nil {
		due = append(due, loc.T("notify.due_at_hours", map[string]string{"value": loc.Hours(r.NextDueHoursTenths.Int64)}))
	}
	if rem.NextDueDate != nil {
		due = append(due, loc.T("notify.due_on", map[string]string{"value": loc.Date(*rem.NextDueDate)}))
	}
	line := join(parts, " · ")
	if len(due) > 0 {
		line += " (" + join(due, ", ") + ")"
	}
	return rem, veh, line
}

func join(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}

func (s *Service) link(path string) string {
	if s.BaseURL == "" {
		return ""
	}
	return s.BaseURL + path
}

// reminderMessage builds the localized message for a reminder transition.
func (s *Service) reminderMessage(ctx context.Context, q *store.Queries, event string, r reminderRow, loc i18n.Locale) presets.Message {
	rem, veh, line := s.describe(ctx, q, r, loc)
	severity, titleKey := presets.SeverityWarning, "notify.due_soon.title"
	if event == EventOverdue {
		severity, titleKey = presets.SeverityCritical, "notify.overdue.title"
	}
	return presets.Message{
		Event: event, Severity: severity,
		Title: loc.T(titleKey, map[string]string{"reminder": rem.Name, "vehicle": veh.Name}),
		Body:  line, URL: s.link("/vehicles/" + strconv.FormatInt(veh.ID, 10) + "/reminders"),
		Reminder: &rem, Vehicle: &veh,
		Fields: readingFields(r, veh, loc),
		SentAt: s.Clock.Now(),
	}
}

// readingFields are the vehicle and its current readings for text presets:
// the odometer when it has one, and the reminder's hour meter.
func readingFields(r reminderRow, veh presets.Vehicle, loc i18n.Locale) []presets.Field {
	fields := []presets.Field{{Name: loc.T("notify.field.vehicle", nil), Value: veh.Name}}
	if r.HasOdometer == 1 {
		fields = append(fields, presets.Field{Name: loc.T("notify.field.odometer", nil), Value: loc.Distance(veh.CurrentOdometerKm, veh.OdometerUnit)})
	}
	if r.HourMeterName.Valid && r.CurrentHoursTenths.Valid {
		fields = append(fields, presets.Field{Name: r.HourMeterName.String, Value: loc.Hours(r.CurrentHoursTenths.Int64)})
	}
	return fields
}

func loadReminder(ctx context.Context, q *store.Queries, id int64) (reminderRow, error) {
	row, err := q.GetReminderWithVehicle(ctx, id)
	if err != nil {
		return reminderRow{}, err
	}
	return reminderRow{
		Reminder: store.Reminder{
			ID: row.ID, VehicleID: row.VehicleID, ServiceCategoryID: row.ServiceCategoryID, Title: row.Title,
			NextDueKm: row.NextDueKm, NextDueDate: row.NextDueDate, State: row.State, StateTrigger: row.StateTrigger,
			NextDueHoursTenths: row.NextDueHoursTenths,
		},
		Make: row.Make, Model: row.Model, LicensePlate: row.LicensePlate, CurrentOdometerKm: row.CurrentOdometerKm,
		OdometerUnit: row.OdometerUnit, HasOdometer: row.HasOdometer, HourMeterName: row.HourMeterName, CurrentHoursTenths: row.CurrentHoursTenths,
	}, nil
}
