package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
)

type apiTokenResp struct {
	APIToken struct {
		ID          int64    `json:"id"`
		Name        string   `json:"name"`
		Prefix      string   `json:"prefix"`
		Scopes      []string `json:"scopes"`
		AllVehicles bool     `json:"all_vehicles"`
		VehicleIDs  []int64  `json:"vehicle_ids"`
		ExpiresAt   *string  `json:"expires_at"`
		CreatedAt   string   `json:"created_at"`
		LastUsedAt  *string  `json:"last_used_at"`
		LastUsedIP  string   `json:"last_used_ip"`
	} `json:"api_token"`
	Token string `json:"token"`
}

type apiTokenListResp struct {
	Items []struct {
		ID          int64    `json:"id"`
		Name        string   `json:"name"`
		Prefix      string   `json:"prefix"`
		Scopes      []string `json:"scopes"`
		AllVehicles bool     `json:"all_vehicles"`
		VehicleIDs  []int64  `json:"vehicle_ids"`
		ExpiresAt   *string  `json:"expires_at"`
		CreatedAt   string   `json:"created_at"`
		LastUsedAt  *string  `json:"last_used_at"`
		LastUsedIP  string   `json:"last_used_ip"`
	} `json:"items"`
	Total int `json:"total"`
}

func createTestAPIToken(t *testing.T, c *client, body map[string]any) apiTokenResp {
	t.Helper()
	var resp apiTokenResp
	c.call(http.MethodPost, "/me/api-tokens", body, http.StatusCreated, &resp)
	return resp
}

func assertValidationField(t *testing.T, c *client, method, path string, body any, field string) {
	t.Helper()
	var out struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	c.call(method, path, body, http.StatusUnprocessableEntity, &out)
	if out.Error.Code != "validation.failed" {
		t.Fatalf("%s %s: code = %q, want validation.failed", method, path, out.Error.Code)
	}
	if _, ok := out.Error.Fields[field]; !ok {
		t.Fatalf("%s %s: expected field %q in %+v", method, path, field, out.Error.Fields)
	}
}

func TestAPITokensCRUD(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()
	adm.call(http.MethodPost, "/users", map[string]string{
		"username": "partner", "display_name": "Partner", "password": testPassword, "role": "member",
	}, http.StatusCreated, nil)
	partner := e.login("partner", testPassword)

	// Empty list initially.
	var empty apiTokenListResp
	adm.call(http.MethodGet, "/me/api-tokens", nil, http.StatusOK, &empty)
	if empty.Total != 0 || len(empty.Items) != 0 {
		t.Fatalf("initial list = %+v", empty)
	}

	// Create first token (defaults all_vehicles=true).
	t1 := createTestAPIToken(t, adm, map[string]any{
		"name":   "Home Assistant",
		"scopes": []string{"readings:write", "vehicles:read"},
	})
	if !strings.HasPrefix(t1.Token, auth.APITokenPrefix) {
		t.Fatalf("token %q missing prefix %q", t1.Token, auth.APITokenPrefix)
	}
	if t1.APIToken.Prefix == "" || !strings.HasPrefix(t1.Token, t1.APIToken.Prefix) {
		t.Fatalf("prefix %q does not match token %q", t1.APIToken.Prefix, t1.Token)
	}
	if !t1.APIToken.AllVehicles || len(t1.APIToken.VehicleIDs) != 0 {
		t.Fatalf("unexpected vehicle scope: %+v", t1.APIToken)
	}
	if t1.APIToken.ExpiresAt != nil || t1.APIToken.LastUsedAt != nil || t1.APIToken.LastUsedIP != "" {
		t.Fatalf("unexpected timestamps/ip: %+v", t1.APIToken)
	}

	e.clock.Advance(time.Minute)
	exp := e.clock.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	t2 := createTestAPIToken(t, adm, map[string]any{
		"name":       "Dashboard",
		"scopes":     []string{"reminders:read"},
		"expires_at": exp,
	})

	// List returns newest first and never exposes the raw secret.
	rec := adm.do(http.MethodGet, "/me/api-tokens", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), t1.Token) || strings.Contains(rec.Body.String(), t2.Token) {
		t.Fatalf("list leaked raw token: %s", rec.Body.String())
	}
	var listed apiTokenListResp
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if listed.Total != 2 || len(listed.Items) != 2 {
		t.Fatalf("listed = %+v", listed)
	}
	if listed.Items[0].ID != t2.APIToken.ID || listed.Items[1].ID != t1.APIToken.ID {
		t.Fatalf("expected newest first, got %+v", listed.Items)
	}
	if listed.Items[0].ExpiresAt == nil || *listed.Items[0].ExpiresAt != exp {
		t.Fatalf("expires_at = %v, want %q", listed.Items[0].ExpiresAt, exp)
	}

	// Partner cannot list or revoke adm's token.
	var partnerList apiTokenListResp
	partner.call(http.MethodGet, "/me/api-tokens", nil, http.StatusOK, &partnerList)
	if partnerList.Total != 0 {
		t.Fatalf("partner saw adm tokens: %+v", partnerList)
	}
	if code := partner.errorCode(http.MethodDelete, "/me/api-tokens/"+itoa(t1.APIToken.ID), nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("cross-user revoke code = %q", code)
	}
	if code := adm.errorCode(http.MethodDelete, "/me/api-tokens/99999", nil, http.StatusNotFound); code != "not_found" {
		t.Fatalf("unknown revoke code = %q", code)
	}

	// Revoke t1.
	adm.call(http.MethodDelete, "/me/api-tokens/"+itoa(t1.APIToken.ID), nil, http.StatusNoContent, nil)
	pat1 := &client{e: e, token: t1.Token}
	if code := pat1.errorCode(http.MethodGet, "/vehicles", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("revoked token code = %q", code)
	}
}

func TestAPITokensValidation(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	var vA, vB struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "BMW", "model": "E46", "current_odometer_km": 1000}, http.StatusCreated, &vA)
	adm.call(http.MethodPost, "/vehicles", map[string]any{"make": "Audi", "model": "A4", "current_odometer_km": 2000}, http.StatusCreated, &vB)

	// Restricted member only sees vehicle A.
	var roleResp struct {
		Role struct {
			ID int64 `json:"id"`
		} `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name": "Scoped", "all_vehicles": false, "permissions": []string{"vehicles.edit"},
	}, http.StatusCreated, &roleResp)
	var userResp struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "sam", "display_name": "Sam", "password": testPassword, "role_id": roleResp.Role.ID,
	}, http.StatusCreated, &userResp)
	adm.call(http.MethodPut, "/users/"+itoa(userResp.User.ID)+"/vehicle-access", map[string]any{
		"items": []map[string]any{{"vehicle_id": vA.Vehicle.ID, "level": "edit"}},
	}, http.StatusOK, nil)
	sam := e.login("sam", testPassword)

	// Empty name.
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "   ", "scopes": []string{"vehicles:read"},
	}, "name")

	// Empty scopes.
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{},
	}, "scopes")

	// Invalid scope.
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{"admin:all"},
	}, "scopes")

	// all_vehicles=false with empty vehicle_ids.
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{"vehicles:read"}, "all_vehicles": false, "vehicle_ids": []int64{},
	}, "vehicle_ids")

	// Non-existent vehicle ID.
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{"vehicles:read"}, "all_vehicles": false, "vehicle_ids": []int64{99999},
	}, "vehicle_ids")

	// Invisible vehicle ID for restricted member.
	assertValidationField(t, sam, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{"vehicles:read"}, "all_vehicles": false, "vehicle_ids": []int64{vB.Vehicle.ID},
	}, "vehicle_ids")

	// Past expires_at.
	past := e.clock.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	assertValidationField(t, adm, http.MethodPost, "/me/api-tokens", map[string]any{
		"name": "Test", "scopes": []string{"vehicles:read"}, "expires_at": past,
	}, "expires_at")
}

func TestAPITokensScopeEnforcementAndLastUsed(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	var veh struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "BMW", "model": "E46", "current_odometer_km": 100000,
	}, http.StatusCreated, &veh)
	var hm struct {
		HourMeter struct {
			ID int64 `json:"id"`
		} `json:"hour_meter"`
	}
	adm.call(http.MethodPost, "/vehicles/"+itoa(veh.Vehicle.ID)+"/hour-meters", map[string]any{
		"name": "Engine", "hours": 10,
	}, http.StatusCreated, &hm)
	var rem struct {
		Reminder struct {
			ID int64 `json:"id"`
		} `json:"reminder"`
	}
	adm.call(http.MethodPost, "/reminders", map[string]any{
		"vehicle_id": veh.Vehicle.ID, "title": "Oil change", "interval_km": 10000, "start_odometer_km": 100000,
	}, http.StatusCreated, &rem)

	writeTok := createTestAPIToken(t, adm, map[string]any{
		"name": "Writer", "scopes": []string{"readings:write"},
	})
	remTok := createTestAPIToken(t, adm, map[string]any{
		"name": "Reminders", "scopes": []string{"reminders:read"},
	})
	vehTok := createTestAPIToken(t, adm, map[string]any{
		"name": "Vehicles", "scopes": []string{"vehicles:read"},
	})

	// readings:write works WITHOUT X-Torq-Request header and updates last_used_at / last_used_ip.
	e.clock.Advance(5 * time.Minute)
	body, _ := json.Marshal(map[string]any{"odometer_km": 100500})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/vehicles/"+itoa(veh.Vehicle.ID)+"/odometer", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+writeTok.Token)
	req.RemoteAddr = "203.0.113.42:5555"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("odometer without CSRF header: %d %s", rec.Code, rec.Body.String())
	}

	var listed apiTokenListResp
	adm.call(http.MethodGet, "/me/api-tokens", nil, http.StatusOK, &listed)
	var foundWrite bool
	for _, item := range listed.Items {
		if item.ID == writeTok.APIToken.ID {
			foundWrite = true
			if item.LastUsedAt == nil || item.LastUsedIP != "203.0.113.42" {
				t.Fatalf("last_used not recorded: %+v", item)
			}
		}
	}
	if !foundWrite {
		t.Fatal("write token missing from list")
	}

	writer := &client{e: e, token: writeTok.Token}
	writer.call(http.MethodPost, "/hour-meters/"+itoa(hm.HourMeter.ID)+"/readings", map[string]any{"hours": 15}, http.StatusOK, nil)
	for _, disallowed := range []string{"/vehicles", "/reminders", "/me/api-tokens"} {
		if code := writer.errorCode(http.MethodGet, disallowed, nil, http.StatusForbidden); code != "auth.forbidden" {
			t.Fatalf("readings:write GET %s: %q", disallowed, code)
		}
	}

	// reminders:read
	remClient := &client{e: e, token: remTok.Token}
	remClient.call(http.MethodGet, "/reminders", nil, http.StatusOK, nil)
	remClient.call(http.MethodGet, "/reminders/"+itoa(rem.Reminder.ID), nil, http.StatusOK, nil)
	if code := remClient.errorCode(http.MethodPost, "/vehicles/"+itoa(veh.Vehicle.ID)+"/odometer", map[string]any{"odometer_km": 100600}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("reminders:read POST odometer: %q", code)
	}
	if code := remClient.errorCode(http.MethodPost, "/reminders", map[string]any{"vehicle_id": veh.Vehicle.ID, "title": "X", "interval_km": 1000}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("reminders:read POST reminders: %q", code)
	}

	// vehicles:read
	vehClient := &client{e: e, token: vehTok.Token}
	vehClient.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)
	vehClient.call(http.MethodGet, "/vehicles/"+itoa(veh.Vehicle.ID), nil, http.StatusOK, nil)
	vehClient.call(http.MethodGet, "/vehicles/"+itoa(veh.Vehicle.ID)+"/odometer-readings", nil, http.StatusOK, nil)
	vehClient.call(http.MethodGet, "/hour-meters/"+itoa(hm.HourMeter.ID)+"/readings", nil, http.StatusOK, nil)
	if code := vehClient.errorCode(http.MethodPost, "/vehicles/"+itoa(veh.Vehicle.ID)+"/odometer", map[string]any{"odometer_km": 100600}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("vehicles:read POST odometer: %q", code)
	}
	if code := vehClient.errorCode(http.MethodPatch, "/vehicles/"+itoa(veh.Vehicle.ID), map[string]any{"make": "VW"}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("vehicles:read PATCH vehicle: %q", code)
	}
}

func TestAPITokensVehicleScoping(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	createVeh := func(make string) (int64, int64, int64) {
		var v struct {
			Vehicle struct {
				ID int64 `json:"id"`
			} `json:"vehicle"`
		}
		adm.call(http.MethodPost, "/vehicles", map[string]any{
			"make": make, "model": "Model", "current_odometer_km": 10000,
		}, http.StatusCreated, &v)
		var hm struct {
			HourMeter struct {
				ID int64 `json:"id"`
			} `json:"hour_meter"`
		}
		adm.call(http.MethodPost, "/vehicles/"+itoa(v.Vehicle.ID)+"/hour-meters", map[string]any{
			"name": "Hours", "hours": 5,
		}, http.StatusCreated, &hm)
		var rem struct {
			Reminder struct {
				ID int64 `json:"id"`
			} `json:"reminder"`
		}
		adm.call(http.MethodPost, "/reminders", map[string]any{
			"vehicle_id": v.Vehicle.ID, "title": make + " service", "interval_km": 5000, "start_odometer_km": 10000,
		}, http.StatusCreated, &rem)
		return v.Vehicle.ID, hm.HourMeter.ID, rem.Reminder.ID
	}

	vehA, hmA, remA := createVeh("BMW")
	vehB, hmB, remB := createVeh("Audi")

	// Also set up a member with access to both A and B.
	adm.call(http.MethodPost, "/users", map[string]string{
		"username": "alice", "display_name": "Alice", "password": testPassword, "role": "member",
	}, http.StatusCreated, nil)
	alice := e.login("alice", testPassword)

	for _, tc := range []struct {
		name string
		user *client
	}{
		{"admin", adm},
		{"member", alice},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tok := createTestAPIToken(t, tc.user, map[string]any{
				"name":         "Only A",
				"scopes":       []string{"readings:write", "reminders:read", "vehicles:read"},
				"all_vehicles": false,
				"vehicle_ids":  []int64{vehA},
			})
			pat := &client{e: e, token: tok.Token}

			// Vehicle A is allowed.
			pat.call(http.MethodGet, "/vehicles/"+itoa(vehA), nil, http.StatusOK, nil)
			pat.call(http.MethodGet, "/reminders/"+itoa(remA), nil, http.StatusOK, nil)
			pat.call(http.MethodPost, "/hour-meters/"+itoa(hmA)+"/readings", map[string]any{"hours": 6}, http.StatusOK, nil)

			// List vehicles only shows A.
			var vList struct {
				Items []struct {
					ID int64 `json:"id"`
				} `json:"items"`
				Total int `json:"total"`
			}
			pat.call(http.MethodGet, "/vehicles", nil, http.StatusOK, &vList)
			if vList.Total != 1 || len(vList.Items) != 1 || vList.Items[0].ID != vehA {
				t.Fatalf("GET /vehicles = %+v, want only %d", vList, vehA)
			}

			// List reminders only shows A's reminders.
			var rList struct {
				Items []struct {
					ID        int64 `json:"id"`
					VehicleID int64 `json:"vehicle_id"`
				} `json:"items"`
				Total int `json:"total"`
			}
			pat.call(http.MethodGet, "/reminders", nil, http.StatusOK, &rList)
			if rList.Total != 1 || len(rList.Items) != 1 || rList.Items[0].VehicleID != vehA {
				t.Fatalf("GET /reminders = %+v, want only vehicle %d", rList, vehA)
			}

			// Vehicle B answers 404 not_found across all endpoints.
			if code := pat.errorCode(http.MethodPost, "/vehicles/"+itoa(vehB)+"/odometer", map[string]any{"odometer_km": 10500}, http.StatusNotFound); code != "not_found" {
				t.Fatalf("POST B odometer = %q", code)
			}
			if code := pat.errorCode(http.MethodGet, "/vehicles/"+itoa(vehB), nil, http.StatusNotFound); code != "not_found" {
				t.Fatalf("GET B = %q", code)
			}
			if code := pat.errorCode(http.MethodGet, "/reminders/"+itoa(remB), nil, http.StatusNotFound); code != "not_found" {
				t.Fatalf("GET B reminder = %q", code)
			}
			if code := pat.errorCode(http.MethodPost, "/hour-meters/"+itoa(hmB)+"/readings", map[string]any{"hours": 7}, http.StatusNotFound); code != "not_found" {
				t.Fatalf("POST B hour meter = %q", code)
			}
		})
	}
}

func TestAPITokensUserPermissionsAndStatus(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	var veh struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "BMW", "model": "E30", "current_odometer_km": 50000,
	}, http.StatusCreated, &veh)
	var rem struct {
		Reminder struct {
			ID int64 `json:"id"`
		} `json:"reminder"`
	}
	adm.call(http.MethodPost, "/reminders", map[string]any{
		"vehicle_id": veh.Vehicle.ID, "title": "Coolant", "interval_km": 10000, "start_odometer_km": 50000,
	}, http.StatusCreated, &rem)

	// Role with no vehicles.edit and no reminders.view.
	var noEditRole struct {
		Role struct {
			ID int64 `json:"id"`
		} `json:"role"`
	}
	adm.call(http.MethodPost, "/roles", map[string]any{
		"name": "Restricted", "all_vehicles": true, "permissions": []string{"service_logs.view"},
	}, http.StatusCreated, &noEditRole)
	var bobResp struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	adm.call(http.MethodPost, "/users", map[string]any{
		"username": "bob", "display_name": "Bob", "password": testPassword, "role_id": noEditRole.Role.ID,
	}, http.StatusCreated, &bobResp)
	bob := e.login("bob", testPassword)

	bobTok := createTestAPIToken(t, bob, map[string]any{
		"name": "Bob PAT", "scopes": []string{"readings:write", "reminders:read", "vehicles:read"},
	})
	bobPat := &client{e: e, token: bobTok.Token}

	// Token holds readings:write and reminders:read, but Bob's role lacks vehicles.edit and reminders.view.
	if code := bobPat.errorCode(http.MethodPost, "/vehicles/"+itoa(veh.Vehicle.ID)+"/odometer", map[string]any{"odometer_km": 50100}, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("missing vehicles.edit: %q", code)
	}
	if code := bobPat.errorCode(http.MethodGet, "/reminders", nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("missing reminders.view on list: %q", code)
	}
	if code := bobPat.errorCode(http.MethodGet, "/reminders/"+itoa(rem.Reminder.ID), nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Fatalf("missing reminders.view on get: %q", code)
	}
	// vehicles:read needs no extra permission.
	bobPat.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)

	// Requiring MFA without a factor blocks the token with auth.mfa_setup_required.
	adm.call(http.MethodPatch, "/roles/"+itoa(noEditRole.Role.ID), map[string]any{"require_mfa": true}, http.StatusOK, nil)
	if code := bobPat.errorCode(http.MethodGet, "/vehicles", nil, http.StatusForbidden); code != "auth.mfa_setup_required" {
		t.Fatalf("mfa setup required on vehicles: %q", code)
	}
	if code := bobPat.errorCode(http.MethodGet, "/auth/me", nil, http.StatusForbidden); code != "auth.mfa_setup_required" {
		t.Fatalf("mfa setup required on /auth/me: %q", code)
	}

	// Disabling Bob invalidates his API token.
	adm.call(http.MethodPatch, "/roles/"+itoa(noEditRole.Role.ID), map[string]any{"require_mfa": false}, http.StatusOK, nil)
	adm.call(http.MethodPatch, "/users/"+itoa(bobResp.User.ID), map[string]any{"disabled": true}, http.StatusOK, nil)
	if code := bobPat.errorCode(http.MethodGet, "/vehicles", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("disabled user: %q", code)
	}
}

func TestAPITokensExpiryAndCookieRejection(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	exp := e.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	tok := createTestAPIToken(t, adm, map[string]any{
		"name": "Short-lived", "scopes": []string{"vehicles:read"}, "expires_at": exp,
	})

	// Sending a torq_pat_ token as a session cookie is rejected.
	cookieClient := &client{e: e, cookie: &http.Cookie{Name: sessionCookie, Value: tok.Token}}
	if code := cookieClient.errorCode(http.MethodGet, "/vehicles", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("cookie with pat: %q", code)
	}

	// Valid before expiry.
	pat := &client{e: e, token: tok.Token}
	pat.call(http.MethodGet, "/vehicles", nil, http.StatusOK, nil)

	// Expired at/after expiry.
	e.clock.Advance(time.Hour)
	if code := pat.errorCode(http.MethodGet, "/vehicles", nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Fatalf("expired token: %q", code)
	}
}

func TestAPITokensLockedInDemo(t *testing.T) {
	cfg := newEnv(t).cfg
	cfg.DemoMode = true
	e := newEnvWithConfig(t, cfg)
	c := e.admin()
	for _, r := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/me/api-tokens", nil},
		{http.MethodPost, "/me/api-tokens", map[string]any{"name": "Demo", "scopes": []string{"vehicles:read"}}},
		{http.MethodDelete, "/me/api-tokens/1", nil},
	} {
		if code := c.errorCode(r.method, r.path, r.body, http.StatusForbidden); code != "demo.accounts_locked" {
			t.Errorf("%s %s: %q", r.method, r.path, code)
		}
	}
}

// TestAPITokenAnswersFollowScopes checks that answers to API tokens leave out
// reminders and vehicle details the token's scopes don't cover.
func TestAPITokenAnswersFollowScopes(t *testing.T) {
	e := newEnv(t)
	adm := e.admin()

	var veh struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	adm.call(http.MethodPost, "/vehicles", map[string]any{
		"make": "BMW", "model": "E46", "current_odometer_km": 100000, "vin": "WBA12345678901234",
		"license_plate": "B-XY 123", "hsn": "0005", "tsn": "ABC", "engine_code": "M54B30", "chassis_code": "E46", "model_year": 2003,
	}, http.StatusCreated, &veh)
	vid := itoa(veh.Vehicle.ID)
	var hm struct {
		HourMeter struct {
			ID int64 `json:"id"`
		} `json:"hour_meter"`
	}
	adm.call(http.MethodPost, "/vehicles/"+vid+"/hour-meters", map[string]any{"name": "Engine", "hours": 10}, http.StatusCreated, &hm)
	adm.call(http.MethodPost, "/reminders", map[string]any{
		"vehicle_id": veh.Vehicle.ID, "title": "Oil change", "interval_km": 10000, "start_odometer_km": 90000,
	}, http.StatusCreated, nil)

	type vehicleOut struct {
		Make              string  `json:"make"`
		Model             string  `json:"model"`
		VIN               *string `json:"vin"`
		LicensePlate      *string `json:"license_plate"`
		HSN               *string `json:"hsn"`
		TSN               *string `json:"tsn"`
		ModelYear         *int64  `json:"model_year"`
		EngineCode        string  `json:"engine_code"`
		ChassisCode       string  `json:"chassis_code"`
		CurrentOdometerKm int64   `json:"current_odometer_km"`
		HourMeters        []struct {
			ID int64 `json:"id"`
		} `json:"hour_meters"`
		ReminderCounts reminderCounts `json:"reminder_counts"`
	}
	type answer struct {
		Vehicle   vehicleOut        `json:"vehicle"`
		Reminders []json.RawMessage `json:"reminders"`
	}
	hidden := func(t *testing.T, v vehicleOut) {
		t.Helper()
		if v.VIN != nil || v.LicensePlate != nil || v.HSN != nil || v.TSN != nil || v.ModelYear != nil || v.EngineCode != "" || v.ChassisCode != "" {
			t.Fatalf("vehicle details not hidden: %+v", v)
		}
		if v.Make != "BMW" || v.Model != "E46" || v.CurrentOdometerKm == 0 || len(v.HourMeters) != 1 {
			t.Fatalf("kept fields missing: %+v", v)
		}
	}
	shown := func(t *testing.T, v vehicleOut) {
		t.Helper()
		if v.VIN == nil || *v.VIN != "WBA12345678901234" || v.LicensePlate == nil || v.HSN == nil || v.EngineCode != "M54B30" {
			t.Fatalf("vehicle details hidden: %+v", v)
		}
	}
	token := func(scopes ...string) *client {
		tok := createTestAPIToken(t, adm, map[string]any{"name": strings.Join(scopes, " "), "scopes": scopes})
		return &client{e: e, token: tok.Token}
	}

	// Only readings:write: no reminders, no vehicle details.
	writer := token("readings:write")
	var out answer
	writer.call(http.MethodPost, "/vehicles/"+vid+"/odometer", map[string]any{"odometer_km": 101000}, http.StatusOK, &out)
	if out.Reminders == nil || len(out.Reminders) != 0 || out.Vehicle.ReminderCounts != (reminderCounts{}) {
		t.Fatalf("readings:write odometer: reminders %d, counts %+v", len(out.Reminders), out.Vehicle.ReminderCounts)
	}
	hidden(t, out.Vehicle)
	out = answer{}
	writer.call(http.MethodPost, "/hour-meters/"+itoa(hm.HourMeter.ID)+"/readings", map[string]any{"hours": 12}, http.StatusOK, &out)
	if out.Reminders == nil || len(out.Reminders) != 0 || out.Vehicle.ReminderCounts != (reminderCounts{}) {
		t.Fatalf("readings:write hours: reminders %d, counts %+v", len(out.Reminders), out.Vehicle.ReminderCounts)
	}
	hidden(t, out.Vehicle)

	// All three scopes: everything as before.
	full := token("readings:write", "reminders:read", "vehicles:read")
	out = answer{}
	full.call(http.MethodPost, "/vehicles/"+vid+"/odometer", map[string]any{"odometer_km": 101500}, http.StatusOK, &out)
	if len(out.Reminders) != 1 || out.Vehicle.ReminderCounts.Overdue != 1 {
		t.Fatalf("full odometer: reminders %d, counts %+v", len(out.Reminders), out.Vehicle.ReminderCounts)
	}
	shown(t, out.Vehicle)
	out = answer{}
	full.call(http.MethodPost, "/hour-meters/"+itoa(hm.HourMeter.ID)+"/readings", map[string]any{"hours": 13}, http.StatusOK, &out)
	if len(out.Reminders) != 1 {
		t.Fatalf("full hours: reminders %d", len(out.Reminders))
	}
	shown(t, out.Vehicle)

	// vehicles:read without reminders:read: details, but no reminder counts.
	var list struct {
		Items []vehicleOut `json:"items"`
	}
	var one struct {
		Vehicle vehicleOut `json:"vehicle"`
	}
	reader := token("vehicles:read")
	reader.call(http.MethodGet, "/vehicles", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].ReminderCounts != (reminderCounts{}) {
		t.Fatalf("vehicles:read list: %+v", list.Items)
	}
	shown(t, list.Items[0])
	reader.call(http.MethodGet, "/vehicles/"+vid, nil, http.StatusOK, &one)
	if one.Vehicle.ReminderCounts != (reminderCounts{}) {
		t.Fatalf("vehicles:read get: counts %+v", one.Vehicle.ReminderCounts)
	}
	shown(t, one.Vehicle)

	// vehicles:read with reminders:read: counts too.
	both := token("vehicles:read", "reminders:read")
	list.Items = nil
	both.call(http.MethodGet, "/vehicles", nil, http.StatusOK, &list)
	if len(list.Items) != 1 || list.Items[0].ReminderCounts.Overdue != 1 {
		t.Fatalf("vehicles+reminders list: %+v", list.Items)
	}
	one.Vehicle = vehicleOut{}
	both.call(http.MethodGet, "/vehicles/"+vid, nil, http.StatusOK, &one)
	if one.Vehicle.ReminderCounts.Overdue != 1 {
		t.Fatalf("vehicles+reminders get: counts %+v", one.Vehicle.ReminderCounts)
	}

	// A session sees everything.
	out = answer{}
	adm.call(http.MethodPost, "/vehicles/"+vid+"/odometer", map[string]any{"odometer_km": 102000}, http.StatusOK, &out)
	if len(out.Reminders) != 1 || out.Vehicle.ReminderCounts.Overdue != 1 {
		t.Fatalf("session odometer: reminders %d, counts %+v", len(out.Reminders), out.Vehicle.ReminderCounts)
	}
	shown(t, out.Vehicle)
}
