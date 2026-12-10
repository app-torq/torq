package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/mail"
)

// mailbox replaces SMTP in tests.
type mailbox struct {
	mu   sync.Mutex
	sent []mail.Message
	cfgs []mail.Config
	fail error
}

func (m *mailbox) send(_ context.Context, c mail.Config, msg mail.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return m.fail
	}
	m.sent, m.cfgs = append(m.sent, msg), append(m.cfgs, c)
	return nil
}

func (m *mailbox) to(addr string) []mail.Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []mail.Message
	for _, s := range m.sent {
		if s.To == addr {
			out = append(out, s)
		}
	}
	return out
}

func withMailbox(e *env) *mailbox {
	m := &mailbox{}
	e.srv.notify.SendMail = m.send
	return m
}

var smtpSettings = map[string]any{
	"enabled": true, "host": "smtp.example.test", "port": 587, "security": "starttls",
	"username": "torq", "password": "s3cret-pass", "from_address": "torq@example.test", "from_name": "",
}

func TestEmailSettings(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()

	var got struct {
		Settings emailSettingsJSON `json:"settings"`
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	if got.Settings.Enabled || got.Settings.Host != "" || got.Settings.Source != "database" || got.Settings.PasswordSet {
		t.Fatalf("defaults %+v", got.Settings)
	}
	var me meResponse
	adm.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.Instance.EmailAvailable {
		t.Fatal("email available before setup")
	}

	rec := adm.do(http.MethodPut, "/settings/email", smtpSettings)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "s3cret") {
		t.Fatalf("put %d %s", rec.Code, rec.Body)
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	if !got.Settings.Enabled || !got.Settings.PasswordSet || got.Settings.Port != 587 {
		t.Fatalf("saved %+v", got.Settings)
	}
	if strings.Contains(adm.do(http.MethodGet, "/settings/email", nil).Body.String(), "s3cret") {
		t.Fatal("password leaked")
	}
	adm.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if !me.Instance.EmailAvailable {
		t.Fatal("email not available after setup")
	}

	// Omitting the password keeps it; the test mail uses it and the shop name.
	keep := map[string]any{}
	for k, v := range smtpSettings {
		keep[k] = v
	}
	delete(keep, "password")
	adm.call(http.MethodPut, "/settings/email", keep, http.StatusOK, &got)
	adm.call(http.MethodPatch, "/settings/instance", map[string]any{"branding": map[string]string{"name": "Werkstatt Ost"}}, http.StatusOK, nil)
	var res struct {
		Result emailResultJSON `json:"result"`
	}
	adm.call(http.MethodPost, "/settings/email/test", map[string]string{"to": "boss@example.test"}, http.StatusOK, &res)
	if !res.Result.OK || len(box.sent) != 1 {
		t.Fatalf("test %+v", res.Result)
	}
	if c := box.cfgs[0]; c.Password != "s3cret-pass" || c.FromName != "Werkstatt Ost" || c.Username != "torq" {
		t.Fatalf("config %+v", c)
	}
	if !strings.HasPrefix(box.sent[0].Subject, "[Werkstatt Ost] ") {
		t.Fatalf("subject %q", box.sent[0].Subject)
	}

	box.fail = &mail.Error{Code: mail.CodeAuthFailed, Detail: "535 nope"}
	adm.call(http.MethodPost, "/settings/email/test", map[string]string{"to": "boss@example.test"}, http.StatusOK, &res)
	if res.Result.OK || res.Result.Error == nil || *res.Result.Error != "email.auth_failed" || res.Result.Detail != "535 nope" {
		t.Fatalf("failed test %+v", res.Result)
	}
	box.fail = nil
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	if got.Settings.Status.LastError == nil || got.Settings.Status.LastSuccessAt == nil {
		t.Fatalf("status %+v", got.Settings.Status)
	}
	var log struct {
		Items []emailDeliveryJSON `json:"items"`
		Total int64               `json:"total"`
	}
	adm.call(http.MethodGet, "/settings/email/deliveries", nil, http.StatusOK, &log)
	if log.Total != 2 || log.Items[0].Status != "failed" || log.Items[0].Kind != "test" || log.Items[1].Status != "succeeded" {
		t.Fatalf("log %+v", log)
	}

	// An empty password removes it; credentials without encryption are refused.
	clear := map[string]any{}
	for k, v := range smtpSettings {
		clear[k] = v
	}
	clear["password"], clear["username"] = "", ""
	adm.call(http.MethodPut, "/settings/email", clear, http.StatusOK, &got)
	if got.Settings.PasswordSet {
		t.Fatal("password not cleared")
	}
	bad := map[string]any{"enabled": true, "host": "", "port": 0, "security": "none", "username": "u", "from_address": "Torq <t@x.de>", "from_name": ""}
	var verr struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	adm.call(http.MethodPut, "/settings/email", bad, http.StatusUnprocessableEntity, &verr)
	f := verr.Error.Fields
	if f["host"] != "validation.required" || f["port"] != "validation.range" || f["security"] != "validation.requires_tls" || f["from_address"] != "validation.email" {
		t.Fatalf("fields %v", f)
	}
	// Switched off and empty: saving clears the setup.
	adm.call(http.MethodPut, "/settings/email", map[string]any{"enabled": false, "host": "", "port": 0, "security": "", "username": "", "from_address": "", "from_name": ""}, http.StatusOK, &got)
	if got.Settings.Host != "" || got.Settings.Port != 587 || got.Settings.Security != "starttls" {
		t.Fatalf("cleared %+v", got.Settings)
	}
	if code := adm.errorCode(http.MethodPost, "/settings/email/test", map[string]string{"to": "boss@example.test"}, http.StatusConflict); code != "email.not_configured" {
		t.Fatalf("code %q", code)
	}

	adm.call(http.MethodPost, "/users", map[string]string{"username": "lena", "display_name": "Lena", "password": testPassword, "role": "member"}, http.StatusCreated, nil)
	member := e.login("lena", testPassword)
	for _, path := range []string{"/settings/email", "/settings/email/deliveries"} {
		if code := member.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Fatalf("%s: %q", path, code)
		}
	}
}

func TestEmailSettingsFromEnvironment(t *testing.T) {
	e := newEnv(t)
	env := &mail.Config{Host: "mail.example.test", Port: 465, Security: "tls", Username: "u", Password: "env-secret", FromAddress: "torq@example.test"}
	e.srv.notify.SMTPEnv = env
	box := withMailbox(e)
	adm := e.admin()
	var got struct {
		Settings emailSettingsJSON `json:"settings"`
	}
	rec := adm.do(http.MethodGet, "/settings/email", nil)
	if strings.Contains(rec.Body.String(), "env-secret") {
		t.Fatal("password leaked")
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, &got)
	s := got.Settings
	if s.Source != "environment" || s.Host != "mail.example.test" || s.Port != 465 || !s.PasswordSet || s.Enabled {
		t.Fatalf("env settings %+v", s)
	}
	in := map[string]any{"enabled": true, "host": s.Host, "port": s.Port, "security": s.Security, "username": s.Username, "from_address": s.FromAddress, "from_name": s.FromName}
	adm.call(http.MethodPut, "/settings/email", in, http.StatusOK, &got)
	if !got.Settings.Enabled {
		t.Fatal("enabled not saved")
	}
	in["host"] = "other.example.test"
	if code := adm.errorCode(http.MethodPut, "/settings/email", in, http.StatusConflict); code != "email.managed_by_environment" {
		t.Fatalf("code %q", code)
	}
	adm.call(http.MethodPost, "/settings/email/test", map[string]string{"to": "a@example.test"}, http.StatusOK, nil)
	if len(box.cfgs) != 1 || box.cfgs[0].Password != "env-secret" || box.cfgs[0].FromName != "torq" {
		t.Fatalf("cfgs %+v", box.cfgs)
	}
}

func TestMyEmail(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]any{"username": "lena", "display_name": "Lena", "password": testPassword, "role": "member", "email": "Lena@Example.test"}, http.StatusCreated, nil)
	member := e.login("lena", testPassword)

	var mine myEmailJSON
	member.call(http.MethodGet, "/me/email", nil, http.StatusOK, &mine)
	if mine.Email != "Lena@Example.test" || mine.DueSoon || mine.Weekly {
		t.Fatalf("mine %+v", mine)
	}
	if code := member.errorCode(http.MethodPost, "/me/email/test", nil, http.StatusConflict); code != "email.not_configured" {
		t.Fatalf("code %q", code)
	}

	member.call(http.MethodPut, "/me/email", map[string]any{"email": "lena@example.test", "due_soon": true, "overdue": true, "weekly": true, "monthly": false}, http.StatusOK, &mine)
	if !mine.Overdue || !mine.Weekly || mine.Monthly {
		t.Fatalf("saved %+v", mine)
	}
	var me meResponse
	member.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.User.Email != "lena@example.test" {
		t.Fatalf("me %q", me.User.Email)
	}

	// Addresses are unique regardless of case and must be bare ASCII.
	var verr struct {
		Error struct {
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	for _, addr := range []string{"Lena <lena@example.test>", "lena@exämple.de", "a@b", "x@example.test\r\nBcc: y@example.test"} {
		member.call(http.MethodPut, "/me/email", map[string]any{"email": addr, "due_soon": false, "overdue": false, "weekly": false, "monthly": false}, http.StatusUnprocessableEntity, &verr)
		if verr.Error.Fields["email"] != "validation.email" {
			t.Errorf("%q: %v", addr, verr.Error.Fields)
		}
	}
	if code := adm.errorCode(http.MethodPut, "/me/email", map[string]any{"email": "LENA@example.test", "due_soon": false, "overdue": false, "weekly": false, "monthly": false}, http.StatusConflict); code != "user.email_taken" {
		t.Fatalf("taken %q", code)
	}
	var users struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &users)
	var lenaID int64
	for _, u := range users.Items {
		if u.Username == "lena" {
			lenaID = u.ID
			if u.Email != "lena@example.test" {
				t.Fatalf("admin list email %q", u.Email)
			}
		}
	}
	if code := adm.errorCode(http.MethodPost, "/users", map[string]any{"username": "max", "display_name": "Max", "password": testPassword, "role": "member", "email": "lena@EXAMPLE.test"}, http.StatusConflict); code != "user.email_taken" {
		t.Fatalf("create taken %q", code)
	}
	var upd struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPatch, "/users/"+itoa(lenaID), map[string]any{"email": "lena.b@example.test"}, http.StatusOK, &upd)
	if upd.User.Email != "lena.b@example.test" {
		t.Fatalf("patched %q", upd.User.Email)
	}

	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	var res struct {
		Result emailResultJSON `json:"result"`
	}
	member.call(http.MethodPost, "/me/email/test", nil, http.StatusOK, &res)
	if !res.Result.OK || len(box.to("lena.b@example.test")) != 1 {
		t.Fatalf("test %+v", res.Result)
	}
	// A few per hour: the address may not be confirmed.
	for i := 0; member.do(http.MethodPost, "/me/email/test", nil).Code != http.StatusTooManyRequests; i++ {
		if i > testMailsPerHour {
			t.Fatal("test mails not limited")
		}
	}
	e.clock.Advance(time.Hour)
	member.call(http.MethodPut, "/me/email", map[string]any{"email": "", "due_soon": true, "overdue": false, "weekly": false, "monthly": false}, http.StatusOK, nil)
	if code := member.errorCode(http.MethodPost, "/me/email/test", nil, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("no address %q", code)
	}
}

func TestEmailDemoLocked(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	e.srv.Config.DemoMode = true
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPut, "/settings/email", smtpSettings},
		{http.MethodPost, "/settings/email/test", map[string]string{"to": "a@example.test"}},
		{http.MethodPut, "/me/email", map[string]any{"email": "a@example.test", "due_soon": true, "overdue": true, "weekly": true, "monthly": true}},
		{http.MethodPost, "/me/email/test", nil},
	} {
		if code := adm.errorCode(c.method, c.path, c.body, http.StatusForbidden); code != emailLocked {
			t.Errorf("%s %s: %q", c.method, c.path, code)
		}
	}
	adm.call(http.MethodGet, "/settings/email", nil, http.StatusOK, nil)
	adm.call(http.MethodGet, "/me/email", nil, http.StatusOK, nil)
}

func TestReminderEmails(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)

	var veh struct {
		Vehicle vehicleJSON `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "VW", "model": "Golf", "current_odometer_km": 1000, "license_plate": "B-AB 123"}, http.StatusCreated, &veh)
	alpha := veh.Vehicle.ID
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "BMW", "model": "320d", "current_odometer_km": 1000}, http.StatusCreated, &veh)
	bravo := veh.Vehicle.ID

	perms := func(without ...auth.Permission) []string {
		out := []string{}
	next:
		for _, p := range auth.Permissions {
			if p.Scope != auth.ScopeVehicle && p.Scope != auth.ScopeView {
				continue
			}
			for _, w := range without {
				if p.Key == w {
					continue next
				}
			}
			out = append(out, string(p.Key))
		}
		return out
	}
	role := func(name string, p []string) int64 {
		var r struct {
			Role roleJSON `json:"role"`
		}
		adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "all_vehicles": false, "permissions": p}, http.StatusCreated, &r)
		return r.Role.ID
	}
	customer, noReminders, noIDs := role("Customer", perms()), role("No reminders", perms(auth.PermRemindersView)), role("No IDs", perms(auth.PermVehicleIDsView))
	user := func(name string, roleID, vehicleID int64, prefs map[string]any) int64 {
		var u struct {
			User userJSON `json:"user"`
		}
		// An address the administrator enters is confirmed; gina types her own.
		create := map[string]any{"username": name, "display_name": name, "password": testPassword, "role_id": roleID}
		if name != "gina" {
			create["email"] = name + "@example.test"
		}
		adm.call(http.MethodPost, "/users", create, http.StatusCreated, &u)
		adm.call(http.MethodPut, "/users/"+itoa(u.User.ID)+"/vehicle-access", map[string]any{"items": []map[string]any{{"vehicle_id": vehicleID, "level": "view"}}}, http.StatusOK, nil)
		body := map[string]any{"email": name + "@example.test", "due_soon": false, "overdue": false, "weekly": false, "monthly": false}
		for k, v := range prefs {
			body[k] = v
		}
		c := e.login(name, testPassword)
		if name == "dora" {
			c.call(http.MethodPatch, "/me/preferences", map[string]any{"locale": "de"}, http.StatusOK, nil)
		}
		c.call(http.MethodPut, "/me/email", body, http.StatusOK, nil)
		return u.User.ID
	}
	all := map[string]any{"due_soon": true, "overdue": true, "weekly": true, "monthly": true}
	user("anna", customer, alpha, all)
	user("ben", customer, bravo, all)
	user("carl", noReminders, alpha, all)
	user("dora", noIDs, alpha, all)
	user("emil", customer, alpha, map[string]any{"due_soon": true})
	frank := user("frank", customer, alpha, all)
	adm.call(http.MethodPatch, "/users/"+itoa(frank), map[string]any{"disabled": true}, http.StatusOK, nil)
	gina := user("gina", customer, alpha, all)

	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": alpha, "title": "Oil change", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	if err := e.srv.notify.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	anna := box.to("anna@example.test")
	if len(anna) != 1 || !strings.Contains(anna[0].Subject, "Oil change") || !strings.Contains(anna[0].Subject, "B-AB 123") {
		t.Fatalf("anna: %+v", anna)
	}
	if !strings.Contains(anna[0].Text, "Reminder overdue") || !strings.Contains(anna[0].HTML, "Oil change") {
		t.Fatalf("anna body: %s", anna[0].Text)
	}
	dora := box.to("dora@example.test")
	if len(dora) != 1 || strings.Contains(dora[0].Subject+dora[0].Text+dora[0].HTML, "B-AB 123") || !strings.HasPrefix(dora[0].Subject, "Überfällig: Oil change") {
		t.Fatalf("dora: %+v", dora)
	}
	for _, name := range []string{"ben", "carl", "emil", "frank", "gina"} {
		if n := len(box.to(name + "@example.test")); n != 0 {
			t.Errorf("%s got %d mails", name, n)
		}
	}

	// Weekly summary: opting in waits for the next slot; then once per slot,
	// only with something due.
	if err := e.srv.notify.EnqueueDigests(context.Background()); err != nil {
		t.Fatal(err)
	}
	_ = e.srv.notify.ProcessDue(context.Background())
	if n := len(box.to("anna@example.test")); n != 1 {
		t.Fatalf("summary before the next slot: %d", n)
	}
	// Once confirmed, gina gets the summaries too.
	confirmAddress(t, e, gina)
	e.clock.Advance(4 * 24 * time.Hour) // past the 1 Nov monthly and the Monday 08:00 weekly slot
	for range 2 {
		if err := e.srv.notify.EnqueueDigests(context.Background()); err != nil {
			t.Fatal(err)
		}
		_ = e.srv.notify.ProcessDue(context.Background())
	}
	anna = box.to("anna@example.test")
	subjects := ""
	for _, m := range anna {
		subjects += m.Subject + "|"
	}
	if len(anna) != 3 || !strings.Contains(subjects, "Weekly") || !strings.Contains(subjects, "Monthly") || !strings.Contains(anna[2].Text, "Oil change") {
		t.Fatalf("anna summaries: %s", subjects)
	}
	if n := len(box.to("ben@example.test")); n != 0 {
		t.Fatalf("ben got an empty summary")
	}
	if n := len(box.to("carl@example.test")); n != 0 {
		t.Fatalf("carl got a summary")
	}
	if n := len(box.to("gina@example.test")); n != 2 {
		t.Fatalf("gina got %d summaries after confirming", n)
	}

	// Switched off: nothing new is queued.
	off := map[string]any{}
	for k, v := range smtpSettings {
		off[k] = v
	}
	off["enabled"] = false
	adm.call(http.MethodPut, "/settings/email", off, http.StatusOK, nil)
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": alpha, "title": "Brakes", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	_ = e.srv.notify.ProcessDue(context.Background())
	if n := len(box.to("anna@example.test")); n != 3 {
		t.Fatalf("mail while off: %d", n)
	}
}

// confirmAddress marks a user's current address as confirmed, as opening the
// confirmation link would.
func confirmAddress(t *testing.T, e *env, userID int64) {
	t.Helper()
	if _, err := e.srv.DB.Writer.Exec(`UPDATE users SET email_confirmed_at = '2026-01-01T00:00:00Z' WHERE id = ?`, userID); err != nil {
		t.Fatal(err)
	}
}

// TestReminderEmailsNeedConfirmedAddress: reminder mail goes only to
// confirmed addresses, and confirmation links work with the password-reset
// switch off.
func TestReminderEmailsNeedConfirmedAddress(t *testing.T) {
	e, box, adm := resetEnv(t)
	off := map[string]any{"password_reset_enabled": false}
	for k, v := range smtpSettings {
		off[k] = v
	}
	adm.call(http.MethodPut, "/settings/email", off, http.StatusOK, nil)
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["email_confirmation"] != true || info["password_reset"] != false {
		t.Fatalf("instance %v", info)
	}
	var veh struct {
		Vehicle vehicleJSON `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "VW", "model": "Golf", "current_odometer_km": 1000}, http.StatusCreated, &veh)
	var u struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{"username": "ben", "display_name": "Ben", "password": testPassword, "role": "member"}, http.StatusCreated, &u)
	ben := e.login("ben", testPassword)
	prefs := map[string]any{"email": "ben@example.test", "due_soon": true, "overdue": true, "weekly": true, "monthly": true}
	ben.call(http.MethodPut, "/me/email", prefs, http.StatusOK, nil)

	// Unconfirmed: the confirmation mail goes out, the reminder mail doesn't.
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "Oil", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	deliver(e)
	if got := box.to("ben@example.test"); len(got) != 1 || !strings.Contains(got[0].Text, "/confirm-email") {
		t.Fatalf("unconfirmed: %+v", got)
	}
	// Sending the link again works with the reset switch off.
	ben.call(http.MethodPost, "/me/email/confirmation", nil, http.StatusAccepted, nil)
	deliver(e)
	token := linkToken(t, box, "ben@example.test", "https://torq.example.org/confirm-email")
	e.client().call(http.MethodPost, "/auth/email/confirm", map[string]string{"token": token}, http.StatusNoContent, nil)

	// Confirmed: reminder mail arrives.
	before := len(box.to("ben@example.test"))
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "Brakes", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	deliver(e)
	got := box.to("ben@example.test")
	if len(got) != before+1 || !strings.Contains(got[len(got)-1].Subject, "Brakes") {
		t.Fatalf("confirmed: %+v", got)
	}

	// Mail queued while confirmed is dropped when the address is no longer
	// confirmed at send time (as for mail queued before this rule).
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "Coolant", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	if _, err := e.srv.DB.Writer.Exec(`UPDATE users SET email_confirmed_at = NULL WHERE id = ?`, u.User.ID); err != nil {
		t.Fatal(err)
	}
	deliver(e)
	if got := box.to("ben@example.test"); len(got) != before+1 {
		t.Fatalf("sent to an unconfirmed address: %+v", got[len(got)-1])
	}
}

// TestEmailConfirmationNeedsBaseURL: without TORQ_BASE_URL no link can be
// built.
func TestEmailConfirmationNeedsBaseURL(t *testing.T) {
	e := newEnv(t)
	withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	adm.call(http.MethodPut, "/me/email", map[string]any{"email": "marek@example.test"}, http.StatusOK, nil)
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["email_confirmation"] != false {
		t.Fatalf("email_confirmation without base URL: %v", info["email_confirmation"])
	}
	if code := adm.errorCode(http.MethodPost, "/me/email/confirmation", nil, http.StatusConflict); code != "email.reset_unavailable" {
		t.Fatalf("resend without base URL: %s", code)
	}
}

func TestEmailRetries(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	adm.call(http.MethodPut, "/me/email", map[string]any{"email": "marek@example.test", "due_soon": true, "overdue": true, "weekly": false, "monthly": false}, http.StatusOK, nil)
	confirmAddress(t, e, 1)
	var veh struct {
		Vehicle vehicleJSON `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "VW", "model": "Golf", "current_odometer_km": 1000}, http.StatusCreated, &veh)

	box.fail = &mail.Error{Code: mail.CodeTemporary, Detail: "451 later"}
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "Oil", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	_ = e.srv.notify.ProcessDue(context.Background())
	var log struct {
		Items []emailDeliveryJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/settings/email/deliveries", nil, http.StatusOK, &log)
	if len(log.Items) != 1 || log.Items[0].Status != "pending" || log.Items[0].AttemptCount != 1 || log.Items[0].LastDetail != "451 later" {
		t.Fatalf("after temporary failure %+v", log.Items)
	}
	box.fail = nil
	e.clock.Advance(2 * time.Minute)
	_ = e.srv.notify.ProcessDue(context.Background())
	adm.call(http.MethodGet, "/settings/email/deliveries", nil, http.StatusOK, &log)
	if log.Items[0].Status != "succeeded" || log.Items[0].AttemptCount != 2 || len(box.sent) != 1 {
		t.Fatalf("after retry %+v", log.Items)
	}

	box.fail = &mail.Error{Code: mail.CodeRejected, Detail: "550 unknown"}
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "Brakes", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	_ = e.srv.notify.ProcessDue(context.Background())
	adm.call(http.MethodGet, "/settings/email/deliveries", nil, http.StatusOK, &log)
	if log.Items[0].Status != "failed" || log.Items[0].LastError == nil || *log.Items[0].LastError != "email.rejected" {
		t.Fatalf("permanent failure %+v", log.Items[0])
	}
}

// TestQueuedEmailsFollowTheRecipient: a queued reminder mail is checked
// against its recipient when it is sent, not only when it was queued.
func TestQueuedEmailsFollowTheRecipient(t *testing.T) {
	e := newEnv(t)
	box := withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	var veh struct {
		Vehicle vehicleJSON `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "Volvo", "model": "V70", "current_odometer_km": 1000, "license_plate": "V70-SECRET-99"}, http.StatusCreated, &veh)
	car := veh.Vehicle.ID
	role := func(name string, without auth.Permission) int64 {
		p := []string{}
		for _, x := range auth.Permissions {
			if (x.Scope == auth.ScopeVehicle || x.Scope == auth.ScopeView) && x.Key != without {
				p = append(p, string(x.Key))
			}
		}
		var r struct {
			Role roleJSON `json:"role"`
		}
		adm.call(http.MethodPost, "/roles", map[string]any{"name": name, "all_vehicles": false, "permissions": p}, http.StatusCreated, &r)
		return r.Role.ID
	}
	customer, noIDs := role("Customer", ""), role("No IDs", auth.PermVehicleIDsView)
	ids := map[string]int64{}
	for _, name := range []string{"anna", "ben", "carl", "dora", "emil"} {
		var u struct {
			User userJSON `json:"user"`
		}
		adm.call(http.MethodPost, "/users", map[string]any{"username": name, "display_name": name, "password": testPassword, "role_id": customer, "email": name + "@example.test"}, http.StatusCreated, &u)
		adm.call(http.MethodPut, "/users/"+itoa(u.User.ID)+"/vehicle-access", map[string]any{"items": []map[string]any{{"vehicle_id": car, "level": "view"}}}, http.StatusOK, nil)
		e.login(name, testPassword).call(http.MethodPut, "/me/email", map[string]any{"email": name + "@example.test", "due_soon": true, "overdue": true, "weekly": false, "monthly": false}, http.StatusOK, nil)
		ids[name] = u.User.ID
	}
	// Queued for everyone; then things change before the worker runs.
	adm.call(http.MethodPost, "/reminders", map[string]any{"vehicle_id": car, "title": "Timing belt", "interval_km": 500, "start_odometer_km": 0}, http.StatusCreated, nil)
	adm.call(http.MethodPut, "/users/"+itoa(ids["anna"])+"/vehicle-access", map[string]any{"items": []map[string]any{}}, http.StatusOK, nil)
	adm.call(http.MethodDelete, "/users/"+itoa(ids["ben"]), nil, http.StatusNoContent, nil)
	adm.call(http.MethodPatch, "/users/"+itoa(ids["carl"]), map[string]any{"email": "carl-new@example.test"}, http.StatusOK, nil)
	adm.call(http.MethodPatch, "/users/"+itoa(ids["dora"]), map[string]any{"role_id": noIDs}, http.StatusOK, nil)
	if err := e.srv.notify.ProcessDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	// carl's old (confirmed) address gets only the notice that it changed.
	for _, addr := range []string{"anna@example.test", "ben@example.test", "carl@example.test", "carl-new@example.test"} {
		for _, m := range box.to(addr) {
			if strings.Contains(m.Subject, "Timing belt") {
				t.Errorf("%s got the reminder", addr)
			}
		}
	}
	dora := box.to("dora@example.test")
	if len(dora) != 1 || !strings.Contains(dora[0].Subject, "Timing belt") || strings.Contains(dora[0].Subject+dora[0].Text+dora[0].HTML, "V70-SECRET-99") {
		t.Errorf("dora: %+v", dora)
	}
	emil := box.to("emil@example.test")
	if len(emil) != 1 || !strings.Contains(emil[0].Subject, "V70-SECRET-99") {
		t.Errorf("emil: %+v", emil)
	}
	if body := adm.do(http.MethodGet, "/settings/email/deliveries", nil).Body.String(); strings.Count(body, `"email.recipient_changed"`) != 3 {
		t.Errorf("log: %s", body)
	}
}
