package notify

import (
	"bytes"
	"context"
	"database/sql"
	"embed"
	"errors"
	htmltemplate "html/template"
	"net/url"
	"strconv"
	"strings"
	texttemplate "text/template"
	"time"
	"unicode"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/mail"
	"github.com/app-torq/torq/internal/notify/presets"
	"github.com/app-torq/torq/internal/reminders"
	"github.com/app-torq/torq/internal/reminders/engine"
	"github.com/app-torq/torq/internal/store"
)

// Email through the operator's SMTP server (#55, Constitution 4.0.0): off
// until an administrator configures a server, opt-in per user, and limited to
// what each recipient may see.

// SecretBox seals the SMTP password (mfa.Box).
type SecretBox interface {
	Seal(id int64, plain []byte) []byte
	Open(id int64, sealed []byte) ([]byte, error)
}

// instanceSecretID binds the SMTP password to the instance rather than a user.
const instanceSecretID = 0

// EmailSettings is the mail server setup without the password.
type EmailSettings struct {
	Enabled bool
	// Environment is true when TORQ_SMTP_* sets the server.
	Environment   bool
	Host          string
	Port          int
	Security      string
	Username      string
	PasswordSet   bool
	FromAddress   string
	FromName      string
	LastSuccessAt string
	LastError     string
	LastErrorAt   string
	// Password reset by email (#60): the administrator's switch, whether
	// reset can be used now, and whether TORQ_BASE_URL is set.
	PasswordResetEnabled   bool
	PasswordResetAvailable bool
	BaseURLSet             bool
}

// EmailInput replaces the settings. Password nil keeps the stored one, ""
// clears it.
type EmailInput struct {
	Enabled     bool
	Host        string
	Port        int
	Security    string
	Username    string
	Password    *string
	FromAddress string
	FromName    string
	// PasswordResetEnabled nil keeps the switch.
	PasswordResetEnabled *bool
}

// EmailResult is the outcome of a test mail.
type EmailResult struct {
	OK     bool
	Error  string
	Detail string
}

func (s *Service) sendMail(ctx context.Context, c mail.Config, m mail.Message) error {
	if s.SendMail != nil {
		return s.SendMail(ctx, c, m)
	}
	return mail.Send(ctx, c, m)
}

func (s *Service) settingsOf(row store.InstanceSetting) EmailSettings {
	out := EmailSettings{
		Enabled: row.EmailEnabled == 1, Host: row.SmtpHost, Port: int(row.SmtpPort), Security: row.SmtpSecurity,
		Username: row.SmtpUsername, PasswordSet: len(row.SmtpPassword) > 0, FromAddress: row.EmailFromAddress,
		FromName: row.EmailFromName, LastSuccessAt: row.EmailLastSuccessAt.String, LastError: row.EmailLastError,
		LastErrorAt:          row.EmailLastErrorAt.String,
		PasswordResetEnabled: row.PasswordResetEnabled == 1, PasswordResetAvailable: s.PasswordResetAvailableFrom(row),
		BaseURLSet: s.BaseURL != "",
	}
	if e := s.SMTPEnv; e != nil {
		out.Environment = true
		out.Host, out.Port, out.Security, out.Username = e.Host, e.Port, e.Security, e.Username
		out.PasswordSet, out.FromAddress, out.FromName = e.Password != "", e.FromAddress, e.FromName
	}
	return out
}

// EmailSettings returns the mail server setup.
func (s *Service) EmailSettings(ctx context.Context) (EmailSettings, error) {
	row, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return EmailSettings{}, err
	}
	return s.settingsOf(row), nil
}

// SaveEmailSettings validates and stores the settings. With TORQ_SMTP_* set
// only Enabled can change.
func (s *Service) SaveEmailSettings(ctx context.Context, in EmailInput) (EmailSettings, error) {
	var out EmailSettings
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if in.PasswordResetEnabled != nil {
			if err := q.SetPasswordResetEnabled(ctx, b2i(*in.PasswordResetEnabled)); err != nil {
				return err
			}
		}
		cur, err := q.GetInstanceSettings(ctx)
		if err != nil {
			return err
		}
		if e := s.SMTPEnv; e != nil {
			if in.Host != e.Host || in.Port != e.Port || in.Security != e.Security || in.Username != e.Username ||
				in.FromAddress != e.FromAddress || in.FromName != e.FromName || (in.Password != nil && *in.Password != "") {
				return apperr.Conflict("email.managed_by_environment", nil)
			}
			row, err := q.SetEmailEnabled(ctx, b2i(in.Enabled))
			out = s.settingsOf(row)
			return err
		}
		sealed := cur.SmtpPassword
		plain := "set"
		switch {
		case in.Password == nil:
			if len(sealed) == 0 {
				plain = ""
			}
		case *in.Password == "":
			sealed, plain = nil, ""
		default:
			plain = *in.Password
			sealed = s.Box.Seal(instanceSecretID, []byte(plain))
		}
		c := mail.Config{Host: in.Host, Port: in.Port, Security: in.Security, Username: in.Username, Password: plain,
			FromAddress: in.FromAddress, FromName: in.FromName}
		var v apperr.Validation
		c.Validate(&v)
		if err := v.Err(); err != nil {
			// A disabled, empty setup may be saved to clear everything.
			if in.Enabled || c.Host != "" || c.FromAddress != "" || c.Username != "" {
				return err
			}
			if c.Port < 1 || c.Port > 65535 {
				c.Port = mail.DefaultPort(c.Security)
			}
			if c.Security != mail.SecurityTLS && c.Security != mail.SecurityStartTLS && c.Security != mail.SecurityNone {
				c.Security = mail.SecurityStartTLS
			}
		}
		row, err := q.UpdateEmailSettings(ctx, store.UpdateEmailSettingsParams{
			EmailEnabled: b2i(in.Enabled), SmtpHost: c.Host, SmtpPort: int64(c.Port), SmtpSecurity: c.Security,
			SmtpUsername: c.Username, SmtpPassword: sealed, EmailFromAddress: c.FromAddress, EmailFromName: c.FromName,
		})
		out = s.settingsOf(row)
		return err
	})
	return out, err
}

// mailConfig returns the server to send through and whether one is
// configured, ignoring Enabled.
func (s *Service) mailConfig(row store.InstanceSetting) (mail.Config, bool, error) {
	var c mail.Config
	if e := s.SMTPEnv; e != nil {
		c = *e
	} else {
		c = mail.Config{Host: row.SmtpHost, Port: int(row.SmtpPort), Security: row.SmtpSecurity, Username: row.SmtpUsername,
			FromAddress: row.EmailFromAddress, FromName: row.EmailFromName}
		if len(row.SmtpPassword) > 0 {
			plain, err := s.Box.Open(instanceSecretID, row.SmtpPassword)
			if err != nil {
				return c, false, err
			}
			c.Password = string(plain)
		}
	}
	if c.FromName == "" {
		c.FromName = row.BrandName
		if c.FromName == "" {
			c.FromName = "torq"
		}
	}
	if u, err := url.Parse(s.BaseURL); err == nil && u.Hostname() != "" {
		c.HeloName = u.Hostname()
	}
	return c, c.Host != "" && c.FromAddress != "", nil
}

// emailReady reports whether mail may be queued: not the demo, switched on
// and configured.
func (s *Service) emailReady(row store.InstanceSetting) bool {
	if s.Demo || row.EmailEnabled != 1 {
		return false
	}
	if s.SMTPEnv != nil {
		return true
	}
	return row.SmtpHost != "" && row.EmailFromAddress != ""
}

// EmailAvailableFrom is EmailAvailable for already loaded settings.
func (s *Service) EmailAvailableFrom(row store.InstanceSetting) bool { return s.emailReady(row) }

// EmailAvailable reports whether users can get mail.
func (s *Service) EmailAvailable(ctx context.Context) (bool, error) {
	row, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return false, err
	}
	return s.emailReady(row), nil
}

func (s *Service) recordStatus(ctx context.Context, q *store.Queries, err error) {
	now := clock.Timestamp(s.Clock.Now())
	var e error
	if err == nil {
		e = q.SetEmailSuccess(ctx, sql.NullString{String: now, Valid: true})
	} else {
		e = q.SetEmailError(ctx, store.SetEmailErrorParams{EmailLastError: err.Error(), EmailLastErrorAt: sql.NullString{String: now, Valid: true}})
	}
	if e != nil {
		s.Log.ErrorContext(ctx, "record email status", "err", e)
	}
}

func mailError(err error) *mail.Error {
	var me *mail.Error
	if errors.As(err, &me) {
		return me
	}
	return &mail.Error{Code: mail.CodeFailed, Detail: err.Error()}
}

// SendTestEmail sends a test mail right away and logs it. requireEnabled is
// set for users, who may test only once email is switched on; administrators
// can test before.
func (s *Service) SendTestEmail(ctx context.Context, to string, u store.User, requireEnabled bool) (EmailResult, error) {
	if code := mail.CheckAddress(&to); code != "" {
		var v apperr.Validation
		v.Add("to", code)
		return EmailResult{}, v.Err()
	}
	row, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return EmailResult{}, err
	}
	cfg, configured, err := s.mailConfig(row)
	if err != nil {
		return EmailResult{}, err
	}
	if s.Demo || !configured || (requireEnabled && !s.emailReady(row)) {
		return EmailResult{}, apperr.Conflict(mail.CodeNotConfigured, nil)
	}
	loc := userLocale(u)
	content := emailContent{
		Subject: subject(row.BrandName, loc.T("email.test.subject", nil)), Heading: loc.T("email.test.subject", nil),
		Intro: loc.T("email.test.body", nil), Footer: loc.T("email.footer.test", nil),
	}
	msg, err := s.render(content, row.BrandName, to, loc)
	if err != nil {
		return EmailResult{}, err
	}
	sendErr := s.sendMail(ctx, cfg, msg)
	q := store.New(s.DB.Writer)
	s.recordStatus(ctx, q, sendErr)
	now := clock.Timestamp(s.Clock.Now())
	params := store.InsertEmailDeliveryParams{
		UserID: sql.NullInt64{Int64: u.ID, Valid: u.ID > 0}, Address: to, Kind: EventTest,
		Subject: msg.Subject, TextBody: msg.Text, HtmlBody: msg.HTML, Status: "succeeded", AttemptCount: 1,
		CreatedAt: now, CompletedAt: sql.NullString{String: now, Valid: true},
	}
	res := EmailResult{OK: true}
	if sendErr != nil {
		me := mailError(sendErr)
		params.Status, params.LastError, params.LastDetail = "failed", me.Code, me.Detail
		res = EmailResult{Error: me.Code, Detail: me.Detail}
	}
	if _, err := q.InsertEmailDelivery(ctx, params); err != nil {
		return EmailResult{}, err
	}
	return res, nil
}

// ---- Users' address and preferences ----

// UserEmail is a user's address and opt-ins.
type UserEmail struct {
	Email                             string
	DueSoon, Overdue, Weekly, Monthly bool
	// Confirmed is set when the address was confirmed by link or set by an
	// administrator for another user (#60); read only.
	Confirmed bool
}

func userEmailOf(u store.User) UserEmail {
	return UserEmail{Email: u.Email, DueSoon: u.EmailDueSoon == 1, Overdue: u.EmailOverdue == 1, Weekly: u.EmailWeekly == 1,
		Monthly: u.EmailMonthly == 1, Confirmed: u.Email != "" && u.EmailConfirmedAt.Valid}
}

// AddressChange tells the caller what saving an address changed, so it can
// send the confirmation mail and the notice to the old address.
type AddressChange struct {
	Changed bool
	// OldConfirmed is the previous address when it was confirmed.
	OldConfirmed string
}

// newConfirmation returns the confirmation state of an address being saved:
// kept when the address doesn't change, else set when confirmed is true.
func (s *Service) newConfirmation(ctx context.Context, q *store.Queries, u store.User, email string, confirmed bool) (sql.NullString, AddressChange, error) {
	if strings.EqualFold(u.Email, email) {
		return u.EmailConfirmedAt, AddressChange{}, nil
	}
	ch := AddressChange{Changed: true}
	if u.Email != "" && u.EmailConfirmedAt.Valid {
		ch.OldConfirmed = u.Email
	}
	// Links sent to the old address stop working.
	if err := q.DeleteAllUserAccountTokens(ctx, u.ID); err != nil {
		return sql.NullString{}, ch, err
	}
	if !confirmed || email == "" {
		return sql.NullString{}, ch, nil
	}
	return sql.NullString{String: clock.Timestamp(s.Clock.Now()), Valid: true}, ch, nil
}

// UserEmailOf returns the address and opt-ins of a stored user.
func UserEmailOf(u store.User) UserEmail { return userEmailOf(u) }

// checkUserAddress validates an address for a user and that no other
// account uses it.
func checkUserAddress(ctx context.Context, q *store.Queries, userID int64, email *string) error {
	if code := mail.CheckAddress(email); code != "" && *email != "" {
		var v apperr.Validation
		v.Add("email", code)
		return v.Err()
	}
	if *email == "" {
		return nil
	}
	n, err := q.EmailInUse(ctx, store.EmailInUseParams{Email: *email, ID: userID})
	if err != nil {
		return err
	}
	if n > 0 {
		return apperr.Conflict("user.email_taken", nil)
	}
	return nil
}

// SaveUserEmail replaces a user's address and opt-ins. Turning a summary on
// marks the current slot as sent, so the first one comes at the next slot.
// An address the user enters themselves starts unconfirmed.
func (s *Service) SaveUserEmail(ctx context.Context, userID int64, in UserEmail) (UserEmail, AddressChange, error) {
	var out UserEmail
	var ch AddressChange
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		u, err := q.GetUser(ctx, userID)
		if err != nil {
			return err
		}
		if err := checkUserAddress(ctx, q, userID, &in.Email); err != nil {
			return err
		}
		cfg, err := q.GetInstanceSettings(ctx)
		if err != nil {
			return err
		}
		now := s.Clock.Now()
		weekly, monthly := u.EmailWeeklySentOn, u.EmailMonthlySentOn
		if in.Weekly && u.EmailWeekly != 1 {
			weekly = sql.NullString{String: lastWeeklySlot(now, int(cfg.WeeklyDigestWeekday), int(cfg.WeeklyDigestHour)).Format("2006-01-02"), Valid: true}
		}
		if in.Monthly && u.EmailMonthly != 1 {
			monthly = sql.NullString{String: lastMonthlySlot(now, int(cfg.MonthlyDigestDay), int(cfg.MonthlyDigestHour)).Format("2006-01-02"), Valid: true}
		}
		var confirmedAt sql.NullString
		if confirmedAt, ch, err = s.newConfirmation(ctx, q, u, in.Email, false); err != nil {
			return err
		}
		row, err := q.UpdateUserEmail(ctx, store.UpdateUserEmailParams{
			Email: in.Email, EmailConfirmedAt: confirmedAt, EmailDueSoon: b2i(in.DueSoon), EmailOverdue: b2i(in.Overdue), EmailWeekly: b2i(in.Weekly),
			EmailMonthly: b2i(in.Monthly), EmailWeeklySentOn: weekly, EmailMonthlySentOn: monthly,
			UpdatedAt: clock.Timestamp(now), ID: userID,
		})
		out = userEmailOf(row)
		return err
	})
	return out, ch, err
}

// SetUserAddress changes only a user's address (user management). confirmed
// is set when an administrator sets another user's address; an unchanged
// address keeps its state.
func (s *Service) SetUserAddress(ctx context.Context, userID int64, email string, confirmed bool) (AddressChange, error) {
	var ch AddressChange
	err := s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if err := checkUserAddress(ctx, q, userID, &email); err != nil {
			return err
		}
		u, err := q.GetUser(ctx, userID)
		if errors.Is(err, sql.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		var confirmedAt sql.NullString
		if confirmedAt, ch, err = s.newConfirmation(ctx, q, u, email, confirmed); err != nil {
			return err
		}
		_, err = q.SetUserEmailAddress(ctx, store.SetUserEmailAddressParams{Email: email, EmailConfirmedAt: confirmedAt, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: userID})
		return err
	})
	return ch, err
}

// CheckUserAddress validates an address for a new or existing user (0 for a
// new one) without saving it.
func (s *Service) CheckUserAddress(ctx context.Context, userID int64, email string) error {
	return checkUserAddress(ctx, store.New(s.DB.Reader), userID, &email)
}

// ---- Rendering ----

//go:embed templates/email.txt.tmpl templates/email.html.tmpl
var emailTemplates embed.FS

var (
	textTmpl = texttemplate.Must(texttemplate.ParseFS(emailTemplates, "templates/email.txt.tmpl"))
	htmlTmpl = htmltemplate.Must(htmltemplate.ParseFS(emailTemplates, "templates/email.html.tmpl"))
)

type emailItem struct{ Title, Line, URL string }

type emailGroup struct {
	Title string
	Items []emailItem
}

type emailContent struct {
	Subject, Heading, Intro string
	Fields                  []presets.Field
	Groups                  []emailGroup
	Button, URL             string
	Footer                  string
	// Account mail has no link to the notification settings.
	Account bool
	// set by render
	Instance, Lang, SettingsURL, SettingsLabel string
}

func userLocale(u store.User) i18n.Locale {
	if u.ID == 0 {
		return i18n.Default
	}
	return i18n.Locale{Lang: u.Locale, DateFormat: u.DateFormat, NumberFormat: u.NumberFormat}
}

func subject(brand, title string) string {
	if brand != "" {
		title = "[" + brand + "] " + title
	}
	// Names typed elsewhere (brand, make, model, reminder) may hold line
	// breaks, which a mail header can't carry.
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
}

func (s *Service) render(c emailContent, brand, to string, loc i18n.Locale) (mail.Message, error) {
	c.Instance, c.Lang = brand, loc.Lang
	if c.SettingsURL = s.link("/settings/notifications"); c.Account {
		c.SettingsURL = ""
	} else if c.SettingsURL != "" {
		c.SettingsLabel = loc.T("email.footer.settings", nil)
	}
	if c.URL != "" && c.Button == "" {
		c.Button = loc.T("email.open", nil)
	}
	var text, html bytes.Buffer
	if err := textTmpl.Execute(&text, c); err != nil {
		return mail.Message{}, err
	}
	if err := htmlTmpl.Execute(&html, c); err != nil {
		return mail.Message{}, err
	}
	return mail.Message{To: to, Subject: c.Subject, Text: text.String(), HTML: html.String(), Date: s.Clock.Now()}, nil
}

// vehicleLabel names a vehicle, with its plate only for roles that may see it.
func vehicleLabel(veh presets.Vehicle, a auth.Access) string {
	if veh.LicensePlate != nil && *veh.LicensePlate != "" && a.Can(auth.PermVehicleIDsView) {
		return veh.Name + " (" + *veh.LicensePlate + ")"
	}
	return veh.Name
}

func (s *Service) reminderEmail(ctx context.Context, q *store.Queries, event string, r reminderRow, a auth.Access, loc i18n.Locale, brand string) emailContent {
	rem, veh, line := s.describe(ctx, q, r, loc)
	label := vehicleLabel(veh, a)
	titleKey, footerKey := "notify.due_soon.title", "email.footer.due_soon"
	if event == EventOverdue {
		titleKey, footerKey = "notify.overdue.title", "email.footer.overdue"
	}
	title := loc.T(titleKey, map[string]string{"reminder": rem.Name, "vehicle": label})
	fields := readingFields(r, veh, loc)
	fields[0].Value = label
	return emailContent{
		Subject: subject(brand, title), Heading: title, Intro: line, Fields: fields,
		URL: s.link("/vehicles/" + strconv.FormatInt(veh.ID, 10) + "/reminders"), Footer: loc.T(footerKey, nil),
	}
}

// ---- Recipients and queueing ----

// recipient is a user who may get mail, with their access loaded once.
type recipient struct {
	user   store.User
	access auth.Access
}

func (r recipient) wants(event string) bool {
	switch event {
	case EventDueSoon:
		return r.user.EmailDueSoon == 1
	case EventOverdue:
		return r.user.EmailOverdue == 1
	case EventDigestWeekly:
		return r.user.EmailWeekly == 1
	case EventDigestMonthly:
		return r.user.EmailMonthly == 1
	}
	return false
}

// sees reports whether the recipient may read reminders of the vehicle.
func (r recipient) sees(vehicleID int64) bool {
	return r.access.Can(auth.PermRemindersView) && r.access.Sees(vehicleID)
}

func recipients(ctx context.Context, q *store.Queries) ([]recipient, error) {
	users, err := q.ListEmailRecipients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]recipient, 0, len(users))
	for _, u := range users {
		// Only confirmed addresses get reminder and digest mail, so nobody
		// can sign a stranger up for it.
		if u.EmailDueSoon+u.EmailOverdue+u.EmailWeekly+u.EmailMonthly == 0 || !u.EmailConfirmedAt.Valid {
			continue
		}
		a, err := auth.LoadAccess(ctx, q, auth.FromStore(u))
		if err != nil {
			return nil, err
		}
		out = append(out, recipient{user: u, access: a})
	}
	return out, nil
}

func (s *Service) queueEmail(ctx context.Context, q *store.Queries, u store.User, kind string, reminderID sql.NullInt64, m mail.Message) error {
	now := clock.Timestamp(s.Clock.Now())
	_, err := q.InsertEmailDelivery(ctx, store.InsertEmailDeliveryParams{
		UserID: sql.NullInt64{Int64: u.ID, Valid: true}, Address: u.Email, Kind: kind, ReminderID: reminderID,
		Subject: m.Subject, TextBody: m.Text, HtmlBody: m.HTML, Status: deliveryStatus,
		NextAttemptAt: sql.NullString{String: now, Valid: true}, CreatedAt: now,
	})
	return err
}

// enqueueTransitionEmails queues one mail per transition and opted-in user
// who sees the reminder, inside the evaluating transaction.
func (s *Service) enqueueTransitionEmails(ctx context.Context, q *store.Queries, transitions []reminders.Transition) (bool, error) {
	cfg, err := q.GetInstanceSettings(ctx)
	if err != nil || !s.emailReady(cfg) || len(transitions) == 0 {
		return false, err
	}
	list, err := recipients(ctx, q)
	if err != nil || len(list) == 0 {
		return false, err
	}
	queued := false
	for _, t := range transitions {
		event := EventDueSoon
		if t.To == engine.Overdue {
			event = EventOverdue
		}
		var r *reminderRow
		for _, rc := range list {
			if !rc.wants(event) {
				continue
			}
			if r == nil {
				row, err := loadReminder(ctx, q, t.ReminderID)
				if err != nil {
					return false, err
				}
				r = &row
			}
			if !rc.sees(r.VehicleID) {
				continue
			}
			loc := userLocale(rc.user)
			m, err := s.render(s.reminderEmail(ctx, q, event, *r, rc.access, loc, cfg.BrandName), cfg.BrandName, rc.user.Email, loc)
			if err != nil {
				return false, err
			}
			if err := s.queueEmail(ctx, q, rc.user, event, sql.NullInt64{Int64: r.ID, Valid: true}, m); err != nil {
				return false, err
			}
			queued = true
		}
	}
	return queued, nil
}

// enqueueDigestEmails queues weekly/monthly summaries for opted-in users
// whose last summary predates the slot. Empty summaries are skipped but
// still mark the slot.
func (s *Service) enqueueDigestEmails(ctx context.Context, q *store.Queries, cfg store.InstanceSetting, event string, slot time.Time) (bool, error) {
	if !s.emailReady(cfg) {
		return false, nil
	}
	list, err := recipients(ctx, q)
	if err != nil {
		return false, err
	}
	slotDate := slot.Format("2006-01-02")
	mark := sql.NullString{String: slotDate, Valid: true}
	var rows []store.ListDueRemindersRow
	loaded := false
	queued := false
	for _, rc := range list {
		if !rc.wants(event) {
			continue
		}
		last := rc.user.EmailWeeklySentOn
		if event == EventDigestMonthly {
			last = rc.user.EmailMonthlySentOn
		}
		if last.Valid && last.String >= slotDate {
			continue
		}
		if !loaded {
			if rows, err = q.ListDueReminders(ctx); err != nil {
				return false, err
			}
			loaded = true
		}
		loc := userLocale(rc.user)
		content, n := s.digestEmail(ctx, q, event, rows, rc, loc, cfg.BrandName)
		if n > 0 {
			m, err := s.render(content, cfg.BrandName, rc.user.Email, loc)
			if err != nil {
				return false, err
			}
			if err := s.queueEmail(ctx, q, rc.user, event, sql.NullInt64{}, m); err != nil {
				return false, err
			}
			queued = true
		}
		if event == EventDigestWeekly {
			err = q.SetUserEmailWeeklySent(ctx, store.SetUserEmailWeeklySentParams{EmailWeeklySentOn: mark, ID: rc.user.ID})
		} else {
			err = q.SetUserEmailMonthlySent(ctx, store.SetUserEmailMonthlySentParams{EmailMonthlySentOn: mark, ID: rc.user.ID})
		}
		if err != nil {
			return false, err
		}
	}
	return queued, nil
}

// digestEmail lists the recipient's visible due reminders grouped into
// overdue and due soon; n is the number of reminders listed.
func (s *Service) digestEmail(ctx context.Context, q *store.Queries, event string, rows []store.ListDueRemindersRow, rc recipient, loc i18n.Locale, brand string) (emailContent, int) {
	overdue := emailGroup{Title: loc.T("email.digest.overdue", nil)}
	dueSoon := emailGroup{Title: loc.T("email.digest.due_soon", nil)}
	for _, row := range rows {
		if !rc.sees(row.VehicleID) {
			continue
		}
		rem, veh, line := s.describe(ctx, q, dueRow(row), loc)
		item := emailItem{
			Title: rem.Name + " — " + vehicleLabel(veh, rc.access), Line: line,
			URL: s.link("/vehicles/" + strconv.FormatInt(veh.ID, 10) + "/reminders"),
		}
		if row.State == engine.Overdue {
			overdue.Items = append(overdue.Items, item)
		} else {
			dueSoon.Items = append(dueSoon.Items, item)
		}
	}
	titleKey, footerKey := "notify.digest_weekly.title", "email.footer.weekly"
	if event == EventDigestMonthly {
		titleKey, footerKey = "notify.digest_monthly.title", "email.footer.monthly"
	}
	c := emailContent{
		Subject: subject(brand, loc.T(titleKey, nil)), Heading: loc.T(titleKey, nil),
		Intro: loc.T("notify.digest.summary", map[string]string{"overdue": loc.Number(int64(len(overdue.Items))), "due_soon": loc.Number(int64(len(dueSoon.Items)))}),
		URL:   s.link("/reminders"), Footer: loc.T(footerKey, nil),
	}
	for _, g := range []emailGroup{overdue, dueSoon} {
		if len(g.Items) > 0 {
			c.Groups = append(c.Groups, g)
		}
	}
	return c, len(overdue.Items) + len(dueSoon.Items)
}

// dueRow converts a ListDueReminders row for describe.
func dueRow(row store.ListDueRemindersRow) reminderRow {
	return reminderRow{
		Reminder: store.Reminder{
			ID: row.ID, VehicleID: row.VehicleID, ServiceCategoryID: row.ServiceCategoryID, Title: row.Title,
			NextDueKm: row.NextDueKm, NextDueDate: row.NextDueDate, State: row.State, StateTrigger: row.StateTrigger,
			NextDueHoursTenths: row.NextDueHoursTenths,
		},
		Make: row.Make, Model: row.Model, LicensePlate: row.LicensePlate, CurrentOdometerKm: row.CurrentOdometerKm,
		OdometerUnit: row.OdometerUnit, HasOdometer: row.HasOdometer, HourMeterName: row.HourMeterName, CurrentHoursTenths: row.CurrentHoursTenths,
	}
}

// ---- Worker ----

// processDueEmails sends queued mail whose next attempt is due.
func (s *Service) processDueEmails(ctx context.Context) error {
	for {
		q := store.New(s.DB.Writer)
		now := s.Clock.Now()
		rows, err := q.ClaimDueEmailDeliveries(ctx, sql.NullString{String: clock.Timestamp(now), Valid: true})
		if err != nil || len(rows) == 0 {
			return err
		}
		cfgRow, err := q.GetInstanceSettings(ctx)
		if err != nil {
			return err
		}
		cfg, configured, err := s.mailConfig(cfgRow)
		if err != nil {
			return err
		}
		ready := configured && s.emailReady(cfgRow)
		for _, d := range rows {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var sendErr error
			text, html := d.TextBody, d.HtmlBody
			token, live := "", true
			if hasLink(d.Kind) {
				token, live = s.links.get(d.ID, now)
				text, html = strings.ReplaceAll(text, tokenPlaceholder, token), strings.ReplaceAll(html, tokenPlaceholder, token)
			}
			subj, current := d.Subject, true
			if ready && live {
				var m mail.Message
				if m, current, err = s.current(ctx, q, d, cfgRow); err != nil {
					return err
				} else if current && m.Subject != "" {
					subj, text, html = m.Subject, m.Text, m.HTML
				}
			}
			switch {
			case !live:
				sendErr = &mail.Error{Code: mail.CodeLinkExpired}
			case !current:
				sendErr = &mail.Error{Code: mail.CodeRecipientChanged}
			case ready:
				sendErr = s.sendMail(ctx, cfg, mail.Message{To: d.Address, Subject: subj, Text: text, HTML: html, Date: now})
				s.recordStatus(ctx, q, sendErr)
			default:
				sendErr = &mail.Error{Code: mail.CodeNotConfigured}
			}
			final, err := s.recordEmailAttempt(ctx, q, d, sendErr)
			if err != nil {
				return err
			}
			if final {
				s.links.drop(d.ID)
			}
		}
		if len(rows) < 20 {
			return nil
		}
	}
}

// current checks a queued reminder, digest or history mail against its
// recipient as they are now, since roles, vehicle access and addresses can
// change while it waits or retries. It reports false when the mail must not
// go out: the user is gone, disabled or has another address, the address
// isn't confirmed (reminders and digests), no longer opts in, or no longer
// sees the reminder. Reminder and digest mails are rendered again with the
// current access, so e.g. a plate the role no longer sees is left out; other
// kinds come back with an empty message and are sent as queued.
func (s *Service) current(ctx context.Context, q *store.Queries, d store.EmailDelivery, cfg store.InstanceSetting) (mail.Message, bool, error) {
	switch d.Kind {
	case EventDueSoon, EventOverdue, EventDigestWeekly, EventDigestMonthly, KindHistory:
	default:
		return mail.Message{}, true, nil
	}
	if !d.UserID.Valid {
		return mail.Message{}, false, nil
	}
	u, err := q.GetUser(ctx, d.UserID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		return mail.Message{}, false, nil
	} else if err != nil {
		return mail.Message{}, false, err
	}
	if u.DisabledAt.Valid || u.InvitedAt.Valid || !strings.EqualFold(u.Email, d.Address) {
		return mail.Message{}, false, nil
	}
	if d.Kind == KindHistory {
		return mail.Message{}, true, nil
	}
	// Reminder and digest mail queued before the address was confirmed, or
	// after it lost its confirmation, stays unsent.
	if !u.EmailConfirmedAt.Valid {
		return mail.Message{}, false, nil
	}
	a, err := auth.LoadAccess(ctx, q, auth.FromStore(u))
	if err != nil {
		return mail.Message{}, false, err
	}
	rc := recipient{user: u, access: a}
	if !rc.wants(d.Kind) {
		return mail.Message{}, false, nil
	}
	loc := userLocale(u)
	var content emailContent
	if d.Kind == EventDueSoon || d.Kind == EventOverdue {
		if !d.ReminderID.Valid {
			return mail.Message{}, false, nil
		}
		r, err := loadReminder(ctx, q, d.ReminderID.Int64)
		if errors.Is(err, sql.ErrNoRows) {
			return mail.Message{}, false, nil
		} else if err != nil {
			return mail.Message{}, false, err
		}
		if !rc.sees(r.VehicleID) {
			return mail.Message{}, false, nil
		}
		content = s.reminderEmail(ctx, q, d.Kind, r, a, loc, cfg.BrandName)
	} else {
		rows, err := q.ListDueReminders(ctx)
		if err != nil {
			return mail.Message{}, false, err
		}
		var n int
		if content, n = s.digestEmail(ctx, q, d.Kind, rows, rc, loc, cfg.BrandName); n == 0 {
			return mail.Message{}, false, nil
		}
	}
	m, err := s.render(content, cfg.BrandName, d.Address, loc)
	return m, err == nil, err
}

// recordEmailAttempt stores an attempt's result and reports whether it was
// the last one.
func (s *Service) recordEmailAttempt(ctx context.Context, q *store.Queries, d store.EmailDelivery, sendErr error) (bool, error) {
	now := s.Clock.Now()
	n := d.AttemptCount + 1
	p := store.RecordEmailAttemptParams{Status: "succeeded", AttemptCount: n, ID: d.ID,
		CompletedAt: sql.NullString{String: clock.Timestamp(now), Valid: true}}
	if sendErr != nil {
		me := mailError(sendErr)
		p.Status, p.LastError, p.LastDetail = "failed", me.Code, me.Detail
		if me.Retryable() && n < maxAttempts && int(n-1) < len(s.MailRetryDelays) {
			p.Status, p.CompletedAt = deliveryStatus, sql.NullString{}
			p.NextAttemptAt = sql.NullString{String: clock.Timestamp(now.Add(s.MailRetryDelays[n-1])), Valid: true}
		}
	}
	return p.Status != deliveryStatus, q.RecordEmailAttempt(ctx, p)
}

// EmailDeliveries returns the newest deliveries for the log.
func (s *Service) EmailDeliveries(ctx context.Context, limit, offset int64) ([]store.ListEmailDeliveriesRow, int64, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListEmailDeliveries(ctx, store.ListEmailDeliveriesParams{Limit: limit, Offset: offset})
	if err != nil {
		return nil, 0, err
	}
	n, err := q.CountEmailDeliveries(ctx)
	return rows, n, err
}
