package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/testutil"
)

func insertTestVehicle(t *testing.T, ctx context.Context, svc *APITokens, id int64) {
	t.Helper()
	_, err := svc.DB.Writer.ExecContext(ctx,
		`INSERT INTO vehicles (id, make, model, current_odometer_km, created_at, updated_at) VALUES (?, 'BMW', 'E46', 100000, '2026-10-30T12:00:00Z', '2026-10-30T12:00:00Z')`,
		id,
	)
	if err != nil {
		t.Fatalf("insert vehicle %d: %v", id, err)
	}
}

func TestAPITokensLifecycleAndThrottledTouch(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	users := &Users{DB: d, Clock: clk}
	u, err := users.Setup(ctx, NewUser{Username: "marek", DisplayName: "Marek", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	svc := &APITokens{DB: d, Clock: clk}
	insertTestVehicle(t, ctx, svc, 1)
	insertTestVehicle(t, ctx, svc, 2)

	exp := clk.Now().Add(48 * time.Hour)
	tok, raw, err := svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "  Home\nAssistant\t ",
		Scopes:      []TokenScope{ScopeVehiclesRead, ScopeReadingsWrite, ScopeVehiclesRead},
		AllVehicles: false,
		VehicleIDs:  []int64{2, 1, 2},
		ExpiresAt:   exp.Format(time.RFC3339),
	}, func(id int64) bool { return id == 1 || id == 2 })
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(raw, APITokenPrefix) {
		t.Fatalf("raw token missing prefix: %q", raw)
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, APITokenPrefix))
	if err != nil || len(b) != 32 {
		t.Fatalf("token must have 32 random bytes, got %d (%v)", len(b), err)
	}
	if tok.Prefix != raw[:len(APITokenPrefix)+7] {
		t.Fatalf("prefix = %q, want %q", tok.Prefix, raw[:len(APITokenPrefix)+7])
	}
	if tok.Name != "HomeAssistant" {
		t.Fatalf("cleaned name = %q", tok.Name)
	}
	if !slices.Equal(tok.Scopes, []TokenScope{ScopeReadingsWrite, ScopeVehiclesRead}) {
		t.Fatalf("scopes = %v", tok.Scopes)
	}
	if tok.AllVehicles || !slices.Equal(tok.VehicleIDs, []int64{1, 2}) {
		t.Fatalf("vehicles = all:%v ids:%v", tok.AllVehicles, tok.VehicleIDs)
	}
	if !tok.HasScope(ScopeReadingsWrite) || !tok.HasScope(ScopeVehiclesRead) || tok.HasScope(ScopeRemindersRead) {
		t.Fatalf("HasScope mismatch: %v", tok.Scopes)
	}

	// Only SHA-256 of raw is stored.
	var storedHash []byte
	if err := d.Reader.QueryRowContext(ctx, "SELECT token_hash FROM api_tokens WHERE id = ?", tok.ID).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(raw))
	if !bytes.Equal(storedHash, sum[:]) || bytes.Contains(storedHash, []byte(raw)) {
		t.Fatal("stored token_hash must be sha256(raw)")
	}

	// Non-PAT tokens are rejected immediately.
	if _, _, err := svc.Lookup(ctx, "not_a_pat_token", "127.0.0.1"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("expected ErrNoAPIToken for non-prefix token, got %v", err)
	}
	if _, _, err := svc.Lookup(ctx, APITokenPrefix+"unknown", "127.0.0.1"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("expected ErrNoAPIToken for unknown token, got %v", err)
	}

	// First lookup touches last_used_at and last_used_ip.
	gotUser, gotTok, err := svc.Lookup(ctx, raw, "198.51.100.1")
	if err != nil {
		t.Fatal(err)
	}
	if gotUser.ID != u.ID || !gotUser.Access.Admin {
		t.Fatalf("user mismatch: %+v", gotUser)
	}
	if gotTok.LastUsedAt != clock.Timestamp(clk.Now()) || gotTok.LastUsedIP != "198.51.100.1" {
		t.Fatalf("first touch = %q / %q", gotTok.LastUsedAt, gotTok.LastUsedIP)
	}
	if !slices.Equal(gotTok.VehicleIDs, []int64{1, 2}) {
		t.Fatalf("lookup vehicles = %v", gotTok.VehicleIDs)
	}

	// Lookup within 1 hour does not update last_used_at / last_used_ip.
	firstTouchAt := gotTok.LastUsedAt
	clk.Advance(30 * time.Minute)
	_, gotTok2, err := svc.Lookup(ctx, raw, "198.51.100.2")
	if err != nil {
		t.Fatal(err)
	}
	if gotTok2.LastUsedAt != firstTouchAt || gotTok2.LastUsedIP != "198.51.100.1" {
		t.Fatalf("touched within an hour: %q / %q", gotTok2.LastUsedAt, gotTok2.LastUsedIP)
	}

	// Lookup at/after 1 hour updates last_used_at and last_used_ip.
	clk.Advance(30 * time.Minute)
	_, gotTok3, err := svc.Lookup(ctx, raw, "198.51.100.3")
	if err != nil {
		t.Fatal(err)
	}
	if gotTok3.LastUsedAt != clock.Timestamp(clk.Now()) || gotTok3.LastUsedIP != "198.51.100.3" {
		t.Fatalf("did not touch after hour: %q / %q", gotTok3.LastUsedAt, gotTok3.LastUsedIP)
	}

	// Expiry enforced strictly (at or after expires_at -> ErrNoAPIToken).
	clk.At = exp
	if _, _, err := svc.Lookup(ctx, raw, "127.0.0.1"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("expected ErrNoAPIToken at expiry, got %v", err)
	}
}

func TestAPITokensValidation(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	users := &Users{DB: d, Clock: clk}
	u, err := users.Setup(ctx, NewUser{Username: "marek", DisplayName: "Marek", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	svc := &APITokens{DB: d, Clock: clk}

	assertField := func(t *testing.T, err error, field string) {
		t.Helper()
		ae, ok := apperr.As(err)
		if !ok || ae.Code != "validation.failed" {
			t.Fatalf("expected validation.failed, got %v", err)
		}
		if ae.Fields[field] == "" {
			t.Fatalf("expected error on %q, got fields %v", field, ae.Fields)
		}
	}

	// Empty name (control chars only)
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "\x00\t ",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: true,
	}, nil)
	assertField(t, err, "name")

	// Empty scopes
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      nil,
		AllVehicles: true,
	}, nil)
	assertField(t, err, "scopes")

	// Invalid scope
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      []TokenScope{"admin:all"},
		AllVehicles: true,
	}, nil)
	assertField(t, err, "scopes")

	// Empty vehicle_ids when !AllVehicles (including <= 0 filtered out)
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: false,
		VehicleIDs:  []int64{0, -3},
	}, nil)
	assertField(t, err, "vehicle_ids")

	// Invisible vehicle ID
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: false,
		VehicleIDs:  []int64{1, 99},
	}, func(id int64) bool { return id == 1 })
	assertField(t, err, "vehicle_ids")

	// Malformed expires_at
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: true,
		ExpiresAt:   "not-a-date",
	}, nil)
	assertField(t, err, "expires_at")

	// Past or current expires_at
	_, _, err = svc.Create(ctx, u.ID, CreateAPITokenInput{
		Name:        "HA",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: true,
		ExpiresAt:   clk.Now().Format(time.RFC3339),
	}, nil)
	assertField(t, err, "expires_at")
}

func TestAPITokensListRevokeDisableAndVehicleDelete(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-10-30")
	users := &Users{DB: d, Clock: clk}
	admin, err := users.Setup(ctx, NewUser{Username: "marek", DisplayName: "Marek", Password: "long-enough-pw", Locale: "en"}, Formats{})
	if err != nil {
		t.Fatal(err)
	}
	other, err := users.Create(ctx, NewUser{Username: "alex", DisplayName: "Alex", Password: "long-enough-pw", Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}

	svc := &APITokens{DB: d, Clock: clk}
	insertTestVehicle(t, ctx, svc, 10)
	insertTestVehicle(t, ctx, svc, 20)

	t1, raw1, err := svc.Create(ctx, admin.ID, CreateAPITokenInput{
		Name:        "First",
		Scopes:      []TokenScope{ScopeRemindersRead},
		AllVehicles: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	t2, raw2, err := svc.Create(ctx, admin.ID, CreateAPITokenInput{
		Name:        "Second",
		Scopes:      []TokenScope{ScopeReadingsWrite},
		AllVehicles: false,
		VehicleIDs:  []int64{10},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, rawOther, err := svc.Create(ctx, other.ID, CreateAPITokenInput{
		Name:        "Alex Token",
		Scopes:      []TokenScope{ScopeVehiclesRead},
		AllVehicles: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	list, err := svc.List(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != t2.ID || list[1].ID != t1.ID {
		t.Fatalf("unexpected list order: %+v", list)
	}
	if list[0].VehicleIDs == nil || !slices.Equal(list[0].VehicleIDs, []int64{10}) {
		t.Fatalf("t2 vehicle_ids = %v", list[0].VehicleIDs)
	}
	if list[1].VehicleIDs == nil || len(list[1].VehicleIDs) != 0 {
		t.Fatalf("t1 vehicle_ids = %v", list[1].VehicleIDs)
	}

	// RevokeOwn rejects another user's token as not found.
	err = svc.RevokeOwn(ctx, other.ID, t1.ID)
	if ae, ok := apperr.As(err); !ok || ae.Code != "not_found" {
		t.Fatalf("expected not_found revoking another user's token, got %v", err)
	}
	// RevokeOwn deletes own token immediately.
	if err := svc.RevokeOwn(ctx, admin.ID, t1.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Lookup(ctx, raw1, "127.0.0.1"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("expected ErrNoAPIToken after revoke, got %v", err)
	}

	// Disabling user immediately rejects their token.
	yes := true
	if _, err := users.Update(ctx, other.ID, UserPatch{Disabled: &yes}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Lookup(ctx, rawOther, "127.0.0.1"); !errors.Is(err, ErrNoAPIToken) {
		t.Fatalf("expected ErrNoAPIToken for disabled user, got %v", err)
	}

	// Deleting the vehicle assigned to t2 leaves AllVehicles == false and VehicleIDs == [].
	if _, err := d.Writer.ExecContext(ctx, "DELETE FROM vehicles WHERE id = 10"); err != nil {
		t.Fatal(err)
	}
	_, gotT2, err := svc.Lookup(ctx, raw2, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if gotT2.AllVehicles || gotT2.VehicleIDs == nil || len(gotT2.VehicleIDs) != 0 {
		t.Fatalf("deleted vehicle widened or nil slice: all=%v ids=%v", gotT2.AllVehicles, gotT2.VehicleIDs)
	}
	listAfterDel, err := svc.List(ctx, admin.ID)
	if err != nil || len(listAfterDel) != 1 || listAfterDel[0].AllVehicles || len(listAfterDel[0].VehicleIDs) != 0 {
		t.Fatalf("list after vehicle delete: %+v (%v)", listAfterDel, err)
	}
}
