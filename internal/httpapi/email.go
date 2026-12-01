package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/notify"
	"github.com/app-torq/torq/internal/store"
)

// Email through the operator's SMTP server (#55).

type emailStatusJSON struct {
	LastSuccessAt *string `json:"last_success_at"`
	LastError     *string `json:"last_error"`
	LastErrorAt   *string `json:"last_error_at"`
}

type emailSettingsJSON struct {
	Enabled     bool            `json:"enabled"`
	Source      string          `json:"source"`
	Host        string          `json:"host"`
	Port        int             `json:"port"`
	Security    string          `json:"security"`
	Username    string          `json:"username"`
	PasswordSet bool            `json:"password_set"`
	FromAddress string          `json:"from_address"`
	FromName    string          `json:"from_name"`
	Status      emailStatusJSON `json:"status"`
	// Password reset by email (#60).
	PasswordResetEnabled   bool `json:"password_reset_enabled"`
	PasswordResetAvailable bool `json:"password_reset_available"`
	BaseURLSet             bool `json:"base_url_configured"`
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toEmailSettingsJSON(e notify.EmailSettings) emailSettingsJSON {
	source := "database"
	if e.Environment {
		source = "environment"
	}
	return emailSettingsJSON{
		Enabled: e.Enabled, Source: source, Host: e.Host, Port: e.Port, Security: e.Security, Username: e.Username,
		PasswordSet: e.PasswordSet, FromAddress: e.FromAddress, FromName: e.FromName,
		Status:               emailStatusJSON{LastSuccessAt: nonEmpty(e.LastSuccessAt), LastError: nonEmpty(e.LastError), LastErrorAt: nonEmpty(e.LastErrorAt)},
		PasswordResetEnabled: e.PasswordResetEnabled, PasswordResetAvailable: e.PasswordResetAvailable, BaseURLSet: e.BaseURLSet,
	}
}

func (s *Server) getEmailSettings(w http.ResponseWriter, r *http.Request) error {
	e, err := s.notify.EmailSettings(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": toEmailSettingsJSON(e)})
	return nil
}

func (s *Server) putEmailSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled     bool    `json:"enabled"`
		Host        string  `json:"host"`
		Port        int     `json:"port"`
		Security    string  `json:"security"`
		Username    string  `json:"username"`
		Password    *string `json:"password"`
		FromAddress string  `json:"from_address"`
		FromName    string  `json:"from_name"`
		// Optional; omitted keeps the switch (#60).
		PasswordResetEnabled *bool `json:"password_reset_enabled"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	e, err := s.notify.SaveEmailSettings(r.Context(), notify.EmailInput{
		Enabled: in.Enabled, Host: in.Host, Port: in.Port, Security: in.Security, Username: in.Username,
		Password: in.Password, FromAddress: in.FromAddress, FromName: in.FromName, PasswordResetEnabled: in.PasswordResetEnabled,
	})
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": toEmailSettingsJSON(e)})
	return nil
}

type emailResultJSON struct {
	OK     bool    `json:"ok"`
	Error  *string `json:"error"`
	Detail string  `json:"detail"`
}

func writeEmailResult(w http.ResponseWriter, res notify.EmailResult) {
	writeJSON(w, http.StatusOK, map[string]any{"result": emailResultJSON{OK: res.OK, Error: nonEmpty(res.Error), Detail: res.Detail}})
}

func (s *Server) testEmailSettings(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		To string `json:"to"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	u, err := store.New(s.DB.Reader).GetUser(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	res, err := s.notify.SendTestEmail(r.Context(), in.To, u, false)
	if err != nil {
		return err
	}
	writeEmailResult(w, res)
	return nil
}

type emailDeliveryJSON struct {
	ID           int64   `json:"id"`
	Address      string  `json:"address"`
	Kind         string  `json:"kind"`
	Status       string  `json:"status"`
	AttemptCount int64   `json:"attempt_count"`
	LastError    *string `json:"last_error"`
	LastDetail   string  `json:"last_detail"`
	CreatedAt    string  `json:"created_at"`
	CompletedAt  *string `json:"completed_at"`
}

func (s *Server) listEmailDeliveries(w http.ResponseWriter, r *http.Request) error {
	limit, offset, err := pagination(r)
	if err != nil {
		return err
	}
	rows, total, err := s.notify.EmailDeliveries(r.Context(), limit, offset)
	if err != nil {
		return err
	}
	items := make([]emailDeliveryJSON, 0, len(rows))
	for _, d := range rows {
		items = append(items, emailDeliveryJSON{
			ID: d.ID, Address: d.Address, Kind: d.Kind, Status: d.Status, AttemptCount: d.AttemptCount,
			LastError: nonEmpty(d.LastError), LastDetail: d.LastDetail, CreatedAt: d.CreatedAt, CompletedAt: strPtr(d.CompletedAt),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
	return nil
}

type myEmailJSON struct {
	Email   string `json:"email"`
	DueSoon bool   `json:"due_soon"`
	Overdue bool   `json:"overdue"`
	Weekly  bool   `json:"weekly"`
	Monthly bool   `json:"monthly"`
	// Confirmed is read only (#60).
	Confirmed bool `json:"confirmed"`
}

func toMyEmailJSON(e notify.UserEmail) myEmailJSON {
	return myEmailJSON{Email: e.Email, DueSoon: e.DueSoon, Overdue: e.Overdue, Weekly: e.Weekly, Monthly: e.Monthly, Confirmed: e.Confirmed}
}

func (s *Server) getMyEmail(w http.ResponseWriter, r *http.Request) error {
	u, err := store.New(s.DB.Reader).GetUser(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toMyEmailJSON(notify.UserEmailOf(u)))
	return nil
}

func (s *Server) putMyEmail(w http.ResponseWriter, r *http.Request) error {
	var in myEmailJSON
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	userID := currentUser(r).ID
	out, ch, err := s.notify.SaveUserEmail(r.Context(), userID, notify.UserEmail{
		Email: in.Email, DueSoon: in.DueSoon, Overdue: in.Overdue, Weekly: in.Weekly, Monthly: in.Monthly,
	})
	if err != nil {
		return err
	}
	s.afterAddressChange(r.Context(), userID, ch, !out.Confirmed)
	writeJSON(w, http.StatusOK, toMyEmailJSON(out))
	return nil
}

func (s *Server) testMyEmail(w http.ResponseWriter, r *http.Request) error {
	u, err := store.New(s.DB.Reader).GetUser(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	if u.Email == "" {
		var v apperr.Validation
		v.Add("email", "validation.required")
		return v.Err()
	}
	if ok, wait := s.testMails.Allow("test-mail:" + strconv.FormatInt(u.ID, 10)); !ok {
		return throttledFor(wait)
	}
	res, err := s.notify.SendTestEmail(r.Context(), u.Email, u, true)
	if err != nil {
		return err
	}
	writeEmailResult(w, res)
	return nil
}

// testMailsPerHour limits the test mails one user sends themselves.
const testMailsPerHour = 5

// afterAddressChange sends the notice to a previously confirmed address and,
// when confirm is set, the confirmation mail to the new one (#60). Failures
// are logged: the address is saved already.
func (s *Server) afterAddressChange(ctx context.Context, userID int64, ch notify.AddressChange, confirm bool) {
	if ch.OldConfirmed != "" {
		if err := s.notify.NotifyEmailChanged(ctx, userID, ch.OldConfirmed); err != nil {
			s.Log.ErrorContext(ctx, "address changed notice", "err", err)
		}
	}
	if !ch.Changed || !confirm {
		return
	}
	if ok, _ := s.reset.confirms.Allow("user:" + strconv.FormatInt(userID, 10)); !ok {
		return
	}
	if err := s.notify.SendEmailConfirm(ctx, s.tokens, userID); err != nil && err != notify.ErrResetUnavailable {
		s.Log.ErrorContext(ctx, "confirmation mail", "err", err)
	}
}

// resendEmailConfirm sends the confirmation mail for the own address again.
func (s *Server) resendEmailConfirm(w http.ResponseWriter, r *http.Request) error {
	u, err := store.New(s.DB.Reader).GetUser(r.Context(), currentUser(r).ID)
	if err != nil {
		return err
	}
	if u.Email == "" {
		var v apperr.Validation
		v.Add("email", "validation.required")
		return v.Err()
	}
	if u.EmailConfirmedAt.Valid {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	cfg, err := store.New(s.DB.Reader).GetInstanceSettings(r.Context())
	if err != nil {
		return err
	}
	if !s.notify.PasswordResetAvailableFrom(cfg) {
		return notify.ErrResetUnavailable
	}
	if ok, wait := s.reset.confirms.Allow("user:" + strconv.FormatInt(u.ID, 10)); !ok {
		return throttledFor(wait)
	}
	if err := s.notify.SendEmailConfirm(r.Context(), s.tokens, u.ID); err != nil {
		return err
	}
	writeJSON(w, http.StatusAccepted, struct{}{})
	return nil
}
