package httpapi

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
)

const acceptURL = "https://torq.example.org/accept-invitation"

// inviteEnv is a server with TORQ_BASE_URL and email set up, signed in as the
// administrator, with one vehicle and a role limited to assigned vehicles.
func inviteEnv(t *testing.T) (e *env, box *mailbox, adm *client, vehicleID, roleID int64) {
	t.Helper()
	e = passkeyEnv(t)
	box = withMailbox(e)
	adm = e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	var v struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "VW", "model": "Golf", "current_odometer_km": 1000}, http.StatusCreated, &v)
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "BMW", "model": "320d", "current_odometer_km": 1000}, http.StatusCreated, nil)
	perms := []string{}
	for _, p := range auth.Permissions {
		if p.Scope == auth.ScopeVehicle || p.Scope == auth.ScopeView {
			perms = append(perms, string(p.Key))
		}
	}
	var role struct {
		Role roleJSON `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{"name": "Mechanic", "all_vehicles": false, "permissions": perms}, http.StatusCreated, &role)
	return e, box, adm, v.Vehicle.ID, role.Role.ID
}

func invite(t *testing.T, adm *client, body map[string]any) userJSON {
	t.Helper()
	var out struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, "/users/invitations", body, http.StatusCreated, &out)
	return out.User
}

func TestInviteAndAccept(t *testing.T) {
	e, box, adm, vehicleID, roleID := inviteEnv(t)
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["invitations"] != true {
		t.Fatal("invitations not available")
	}
	u := invite(t, adm, map[string]any{
		"email": "Ben@example.test", "role_id": roleID, "locale": "de",
		"vehicles": []map[string]any{{"vehicle_id": vehicleID, "level": "edit"}},
	})
	if u.Username != "" || u.Invitation == nil || u.Invitation.Expired || u.Invitation.InvitedBy == nil || u.Invitation.InvitedBy.Username != "marek" {
		t.Fatalf("pending user %+v", u)
	}
	if want := e.clock.Now().Add(auth.InviteTTL).UTC().Format(time.RFC3339); u.Invitation.ExpiresAt != want {
		t.Fatalf("expires %s, want %s", u.Invitation.ExpiresAt, want)
	}
	// The placeholder username never leaves the server.
	for _, p := range []string{"/users", fmt.Sprintf("/users/%d/vehicle-access", u.ID)} {
		if body := adm.do(http.MethodGet, p, nil).Body.String(); strings.Contains(body, "~inv-") {
			t.Fatalf("%s leaks the placeholder: %s", p, body)
		}
	}
	// The same address can't be invited twice.
	if code := adm.errorCode(http.MethodPost, "/users/invitations", map[string]any{"email": "ben@EXAMPLE.test"}, http.StatusConflict); code != "user.email_taken" {
		t.Fatalf("duplicate: %s", code)
	}

	deliver(e)
	msgs := box.to("Ben@example.test")
	if len(msgs) != 1 || !strings.Contains(msgs[0].Subject, "Einladung") || !strings.Contains(msgs[0].Text, "Marek") {
		t.Fatalf("mail %+v", msgs)
	}
	token := linkToken(t, box, "Ben@example.test", acceptURL)
	if body := adm.do(http.MethodGet, "/settings/email/deliveries", nil).Body.String(); strings.Contains(body, token) || !strings.Contains(body, `"kind":"invitation"`) {
		t.Fatalf("log: %s", body)
	}

	pub := e.clientFrom("10.0.0.5")
	var peek map[string]string
	pub.call(http.MethodPost, "/auth/invitation", map[string]string{"token": token}, http.StatusOK, &peek)
	if peek["email"] != "Ben@example.test" || peek["display_name"] != "Ben" {
		t.Fatalf("peek %v", peek)
	}
	var avail map[string]bool
	pub.call(http.MethodPost, "/auth/invitation/username", map[string]string{"token": token, "username": "MAREK"}, http.StatusOK, &avail)
	if avail["available"] {
		t.Fatal("taken username reported free")
	}
	if code := pub.errorCode(http.MethodPost, "/auth/invitation/username", map[string]string{"token": "nope", "username": "ben"}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("check without link: %s", code)
	}
	accept := func(username, password string) *httpResult {
		return result(pub.do(http.MethodPost, "/auth/invitation/accept", map[string]string{
			"token": token, "username": username, "display_name": "Ben Miller", "password": password,
		}))
	}
	if r := accept("ben", "short"); r.code != http.StatusUnprocessableEntity {
		t.Fatalf("weak password: %d %s", r.code, r.body)
	}
	if r := accept("marek", testPassword); r.code != http.StatusConflict || !strings.Contains(r.body, "user.username_taken") {
		t.Fatalf("taken: %d %s", r.code, r.body)
	}
	r := accept("ben", testPassword)
	if r.code != http.StatusOK || !strings.Contains(r.body, `"username":"ben"`) || r.cookies != 0 {
		t.Fatalf("accept: %d %s (cookies %d)", r.code, r.body, r.cookies)
	}
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": token}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("used link: %s", code)
	}

	// Ben signs in and sees only the assigned vehicle.
	ben := e.login("ben", testPassword)
	var me struct {
		User userJSON `json:"user"`
	}
	ben.call(http.MethodGet, "/auth/me", nil, http.StatusOK, &me)
	if me.User.Invitation != nil || me.User.DisplayName != "Ben Miller" || !me.User.EmailConfirmed || me.User.Locale != "de" {
		t.Fatalf("me %+v", me.User)
	}
	var vehicles struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	ben.call(http.MethodGet, "/vehicles", nil, http.StatusOK, &vehicles)
	if len(vehicles.Items) != 1 || vehicles.Items[0].ID != vehicleID {
		t.Fatalf("vehicles %+v", vehicles.Items)
	}
	if code := adm.errorCode(http.MethodPost, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusConflict); code != "user.not_invited" {
		t.Fatalf("resend accepted: %s", code)
	}
	if code := adm.errorCode(http.MethodDelete, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusConflict); code != "user.not_invited" {
		t.Fatalf("revoke accepted: %s", code)
	}
}

type httpResult struct {
	code    int
	body    string
	cookies int
}

func result(rec *httptest.ResponseRecorder) *httpResult {
	res := rec.Result()
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return &httpResult{code: res.StatusCode, body: string(b), cookies: len(res.Cookies())}
}

func TestInvitationRequiresSecondFactorAtSignIn(t *testing.T) {
	e, box, adm, _, _ := inviteEnv(t)
	invite(t, adm, map[string]any{"email": "carla@example.test", "mfa_required": true})
	deliver(e)
	token := linkToken(t, box, "carla@example.test", acceptURL)
	e.client().call(http.MethodPost, "/auth/invitation/accept", map[string]string{
		"token": token, "username": "carla", "display_name": "Carla", "password": testPassword,
	}, http.StatusOK, nil)
	carla := e.login("carla", testPassword)
	if code := carla.errorCode(http.MethodGet, "/vehicles", nil, http.StatusForbidden); code != "auth.mfa_setup_required" {
		t.Fatalf("forced setup: %s", code)
	}
}

func TestManageInvitations(t *testing.T) {
	e, box, adm, _, _ := inviteEnv(t)
	u := invite(t, adm, map[string]any{"email": "dora@example.test"})
	deliver(e)
	first := linkToken(t, box, "dora@example.test", acceptURL)
	e.clock.Advance(time.Minute)
	var out struct {
		User userJSON `json:"user"`
	}
	adm.call(http.MethodPost, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusAccepted, &out)
	if out.User.Invitation == nil || out.User.Invitation.SentAt == u.Invitation.SentAt {
		t.Fatalf("resend didn't move sent_at: %+v", out.User.Invitation)
	}
	deliver(e)
	second := linkToken(t, box, "dora@example.test", acceptURL)
	pub := e.clientFrom("10.0.0.6")
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": first}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("replaced link: %s", code)
	}
	pub.call(http.MethodPost, "/auth/invitation", map[string]string{"token": second}, http.StatusOK, nil)
	// The first mail counts: 5 per hour in total.
	for range 3 {
		adm.call(http.MethodPost, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusAccepted, nil)
	}
	if code := adm.errorCode(http.MethodPost, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Fatalf("resend limit: %s", code)
	}

	// A new address moves the invitation: old link void, new mail, no notice.
	e.clock.Advance(time.Hour)
	deliver(e)
	old := linkToken(t, box, "dora@example.test", acceptURL)
	before := len(box.to("dora@example.test"))
	adm.call(http.MethodPatch, fmt.Sprintf("/users/%d", u.ID), map[string]any{"email": "dora.new@example.test"}, http.StatusOK, nil)
	deliver(e)
	if n := len(box.to("dora@example.test")); n != before {
		t.Fatalf("old address got %d more mails", n-before)
	}
	moved := linkToken(t, box, "dora.new@example.test", acceptURL)
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": old}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("link to old address: %s", code)
	}
	if code := adm.errorCode(http.MethodPatch, fmt.Sprintf("/users/%d", u.ID), map[string]any{"email": ""}, http.StatusUnprocessableEntity); code != "validation.failed" {
		t.Fatalf("empty address: %s", code)
	}

	// Expired invitations stay listed until resent or revoked.
	e.clock.Advance(auth.InviteTTL + time.Second)
	var list struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &list)
	var found bool
	for _, it := range list.Items {
		if it.ID == u.ID {
			found = it.Invitation != nil && it.Invitation.Expired
		}
	}
	if !found {
		t.Fatalf("expired invitation missing: %+v", list.Items)
	}
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": moved}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("expired link: %s", code)
	}

	// Revoke deletes the pending user and its link.
	adm.call(http.MethodPost, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusAccepted, nil)
	deliver(e)
	last := linkToken(t, box, "dora.new@example.test", acceptURL)
	adm.call(http.MethodDelete, fmt.Sprintf("/users/%d/invitation", u.ID), nil, http.StatusNoContent, nil)
	adm.call(http.MethodGet, fmt.Sprintf("/users/%d/vehicle-access", u.ID), nil, http.StatusNotFound, nil)
	if code := pub.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": last}, http.StatusBadRequest); code != "auth.link_invalid" {
		t.Fatalf("revoked link: %s", code)
	}
}

func TestPendingAccountsCantBeUsed(t *testing.T) {
	e, box, adm, vehicleID, roleID := inviteEnv(t)
	u := invite(t, adm, map[string]any{
		"email": "eve@example.test", "role_id": roleID,
		"vehicles": []map[string]any{{"vehicle_id": vehicleID, "level": "view"}},
	})
	pending := fmt.Sprintf("/users/%d", u.ID)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, pending + "/password", map[string]string{"new_password": testPassword}},
		{http.MethodDelete, pending + "/mfa", nil},
		{http.MethodPatch, pending, map[string]any{"disabled": true}},
	} {
		if code := adm.errorCode(c.method, c.path, c.body, http.StatusConflict); code != "user.invitation_pending" {
			t.Errorf("%s %s: %s", c.method, c.path, code)
		}
	}
	// Even the stored placeholder signs nobody in, and no reset mail goes out.
	var placeholder string
	if err := e.db.Reader.QueryRow(`SELECT username FROM users WHERE id = ?`, u.ID).Scan(&placeholder); err != nil {
		t.Fatal(err)
	}
	if code := e.client().errorCode(http.MethodPost, "/auth/login", map[string]string{"username": placeholder, "password": testPassword}, http.StatusUnauthorized); code != "auth.invalid_credentials" {
		t.Fatalf("sign-in as pending: %s", code)
	}
	deliver(e)
	before := len(box.to("eve@example.test"))
	requestReset(e, "10.0.0.7", "eve@example.test")
	deliver(e)
	if n := len(box.to("eve@example.test")); n != before {
		t.Fatalf("pending account got a reset mail")
	}
	// The vehicle's Access card doesn't list it.
	if body := adm.do(http.MethodGet, fmt.Sprintf("/vehicles/%d/access", vehicleID), nil).Body.String(); strings.Contains(body, fmt.Sprintf(`"user_id":%d`, u.ID)) {
		t.Fatalf("access card lists pending user: %s", body)
	}
	// A pending administrator doesn't count as one.
	invite(t, adm, map[string]any{"email": "frank@example.test", "role": "admin"})
	if code := adm.errorCode(http.MethodPatch, "/users/1", map[string]any{"role": "member"}, http.StatusConflict); code != "user.last_admin" {
		t.Fatalf("demote last admin: %s", code)
	}
}

func TestInvitationAvailability(t *testing.T) {
	e := newEnv(t) // no TORQ_BASE_URL
	withMailbox(e)
	adm := e.admin()
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	if code := adm.errorCode(http.MethodPost, "/users/invitations", map[string]any{"email": "x@example.test"}, http.StatusConflict); code != "email.invitations_unavailable" {
		t.Fatalf("without base URL: %s", code)
	}
	var list struct {
		Items []userJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/users", nil, http.StatusOK, &list)
	if len(list.Items) != 1 {
		t.Fatalf("failed invitation left a user: %+v", list.Items)
	}
}

func TestInvitationLinkThrottle(t *testing.T) {
	e, _, _, _, _ := inviteEnv(t)
	c := e.clientFrom("10.0.0.9")
	for range 5 {
		c.errorCode(http.MethodPost, "/auth/invitation", map[string]string{"token": "guess"}, http.StatusBadRequest)
	}
	for p, body := range map[string]map[string]string{
		"/auth/invitation":          {"token": "guess"},
		"/auth/invitation/username": {"token": "guess", "username": "ben"},
		"/auth/invitation/accept":   {"token": "guess", "username": "ben", "display_name": "Ben", "password": testPassword},
	} {
		if code := c.errorCode(http.MethodPost, p, body, http.StatusTooManyRequests); code != "auth.throttled" {
			t.Errorf("%s: %s", p, code)
		}
	}
}

func TestInvitationsDemo(t *testing.T) {
	e, _, _, _, _ := inviteEnv(t)
	e.srv.Config.DemoMode = true
	e.srv.notify.Demo = true
	var info map[string]any
	e.client().call(http.MethodGet, "/instance", nil, http.StatusOK, &info)
	if info["invitations"] != false {
		t.Fatal("offered in the demo")
	}
	for _, p := range []string{"/auth/invitation", "/auth/invitation/username", "/auth/invitation/accept"} {
		if code := e.client().errorCode(http.MethodPost, p, map[string]string{"token": "x"}, http.StatusForbidden); code != "demo.accounts_locked" {
			t.Errorf("%s: %s", p, code)
		}
	}
	adm := e.login("marek", testPassword)
	if code := adm.errorCode(http.MethodPost, "/users/invitations", map[string]any{"email": "x@example.test"}, http.StatusForbidden); code != "demo.accounts_locked" {
		t.Errorf("invite: %s", code)
	}
}

func TestAcceptPageHeaders(t *testing.T) {
	e := newEnv(t)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/accept-invitation", nil))
	h := rec.Header()
	if rec.Code != http.StatusOK || h.Get("Cache-Control") != "no-store" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Robots-Tag") == "" {
		t.Fatalf("%d %v", rec.Code, h)
	}
}
