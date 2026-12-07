package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// APITokenPrefix distinguishes scoped API tokens from opaque session tokens so
// bearer auth never falls back between them.
const APITokenPrefix = "torq_pat_"

// TokenScope names a capability granted to a scoped API token.
type TokenScope string

const (
	ScopeReadingsWrite TokenScope = "readings:write"
	ScopeRemindersRead TokenScope = "reminders:read"
	ScopeVehiclesRead  TokenScope = "vehicles:read"
)

// ValidTokenScopes lists every supported API token scope in canonical order.
var ValidTokenScopes = []TokenScope{ScopeReadingsWrite, ScopeRemindersRead, ScopeVehiclesRead}

// ErrNoAPIToken is returned when an API token is unknown, expired, or its user
// is disabled or pending.
var ErrNoAPIToken = errors.New("no valid api token")

// APIToken describes a user's scoped automation token without its secret.
type APIToken struct {
	ID          int64
	UserID      int64
	Name        string
	Prefix      string
	Scopes      []TokenScope
	AllVehicles bool
	VehicleIDs  []int64
	ExpiresAt   string
	CreatedAt   string
	LastUsedAt  string
	LastUsedIP  string
}

// HasScope reports whether the token grants s.
func (t APIToken) HasScope(s TokenScope) bool {
	return slices.Contains(t.Scopes, s)
}

// CreateAPITokenInput carries the fields needed to issue a new API token.
type CreateAPITokenInput struct {
	Name        string
	Scopes      []TokenScope
	AllVehicles bool
	VehicleIDs  []int64
	ExpiresAt   string
}

// APITokens issues, lists, revokes, and authenticates scoped API tokens. Only
// SHA-256 digests of raw tokens are stored.
type APITokens struct {
	DB    *db.DB
	Clock clock.Clock
}

// Create validates in, creates an API token for userID, and returns the stored
// token metadata along with the one-time raw secret.
func (s *APITokens) Create(ctx context.Context, userID int64, in CreateAPITokenInput, seesVehicle func(int64) bool) (APIToken, string, error) {
	var v apperr.Validation

	name := CleanDeviceName(in.Name)
	v.Check(name == "", "name", "validation.required")

	scopes := normalizeScopes(in.Scopes, &v)

	var vehicleIDs []int64
	if !in.AllVehicles {
		vehicleIDs = normalizeVehicleIDs(in.VehicleIDs)
		if len(vehicleIDs) == 0 {
			v.Add("vehicle_ids", "validation.required")
		} else if seesVehicle != nil {
			for _, id := range vehicleIDs {
				if !seesVehicle(id) {
					v.Add("vehicle_ids", "validation.invalid_choice")
					break
				}
			}
		}
	} else {
		vehicleIDs = []int64{}
	}

	now := s.Clock.Now()
	var expiresAt sql.NullString
	if in.ExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339, in.ExpiresAt)
		if err != nil {
			v.Add("expires_at", "validation.date")
		} else if !exp.After(now) {
			v.Add("expires_at", "validation.range")
		} else {
			expiresAt = sql.NullString{String: clock.Timestamp(exp.UTC()), Valid: true}
		}
	}

	if err := v.Err(); err != nil {
		return APIToken{}, "", err
	}

	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return APIToken{}, "", err
	}
	raw := APITokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	prefix := raw[:len(APITokenPrefix)+7]

	scopesJSON, err := json.Marshal(scopes)
	if err != nil {
		return APIToken{}, "", err
	}

	var allVehicles int64
	if in.AllVehicles {
		allVehicles = 1
	}

	var row store.ApiToken
	err = s.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		var err error
		row, err = q.CreateAPIToken(ctx, store.CreateAPITokenParams{
			UserID:      userID,
			Name:        name,
			TokenPrefix: prefix,
			TokenHash:   hashToken(raw),
			Scopes:      string(scopesJSON),
			AllVehicles: allVehicles,
			ExpiresAt:   expiresAt,
			CreatedAt:   clock.Timestamp(now),
		})
		if err != nil {
			return err
		}
		if !in.AllVehicles {
			for _, vid := range vehicleIDs {
				if err := q.AddAPITokenVehicle(ctx, store.AddAPITokenVehicleParams{
					TokenID:   row.ID,
					VehicleID: vid,
				}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return APIToken{}, "", err
	}

	tok, err := apiTokenFromStore(row, vehicleIDs)
	if err != nil {
		return APIToken{}, "", err
	}
	return tok, raw, nil
}

// List returns all API tokens belonging to userID, newest first.
func (s *APITokens) List(ctx context.Context, userID int64) ([]APIToken, error) {
	q := store.New(s.DB.Reader)
	rows, err := q.ListAPITokensByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	vehRows, err := q.ListAPITokenVehiclesByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	byToken := make(map[int64][]int64)
	for _, vr := range vehRows {
		byToken[vr.TokenID] = append(byToken[vr.TokenID], vr.VehicleID)
	}
	out := make([]APIToken, len(rows))
	for i, r := range rows {
		var vids []int64
		if r.AllVehicles == 0 {
			vids = byToken[r.ID]
		}
		tok, err := apiTokenFromStore(r, vids)
		if err != nil {
			return nil, err
		}
		out[i] = tok
	}
	return out, nil
}

// RevokeOwn deletes one of userID's API tokens. Another user's token or an
// unknown ID is reported as not found.
func (s *APITokens) RevokeOwn(ctx context.Context, userID, id int64) error {
	n, err := store.New(s.DB.Writer).DeleteOwnAPIToken(ctx, store.DeleteOwnAPITokenParams{
		ID:     id,
		UserID: userID,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return apperr.NotFound()
	}
	return nil
}

// Lookup validates raw, updates last_used_at/last_used_ip at most once per hour,
// and returns the active user (with Access populated) and token metadata.
func (s *APITokens) Lookup(ctx context.Context, raw, ip string) (User, APIToken, error) {
	if !strings.HasPrefix(raw, APITokenPrefix) {
		return User{}, APIToken{}, ErrNoAPIToken
	}
	row, err := store.New(s.DB.Reader).GetAPITokenByHash(ctx, hashToken(raw))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, APIToken{}, ErrNoAPIToken
	}
	if err != nil {
		return User{}, APIToken{}, err
	}

	now := s.Clock.Now()
	if row.ApiToken.ExpiresAt.Valid {
		exp, err := time.Parse(time.RFC3339, row.ApiToken.ExpiresAt.String)
		if err != nil || !now.Before(exp) {
			return User{}, APIToken{}, ErrNoAPIToken
		}
	}

	shouldTouch := !row.ApiToken.LastUsedAt.Valid
	if !shouldTouch {
		last, err := time.Parse(time.RFC3339, row.ApiToken.LastUsedAt.String)
		shouldTouch = err != nil || now.Sub(last) >= touchInterval
	}
	if shouldTouch {
		ts := clock.Timestamp(now)
		if err := store.New(s.DB.Writer).TouchAPIToken(ctx, store.TouchAPITokenParams{
			LastUsedAt: sql.NullString{String: ts, Valid: true},
			LastUsedIp: ip,
			ID:         row.ApiToken.ID,
		}); err != nil {
			return User{}, APIToken{}, err
		}
		row.ApiToken.LastUsedAt = sql.NullString{String: ts, Valid: true}
		row.ApiToken.LastUsedIp = ip
	}

	u := FromStore(row.User)
	if u.Access, err = LoadAccess(ctx, store.New(s.DB.Reader), u); err != nil {
		return User{}, APIToken{}, err
	}

	var vids []int64
	if row.ApiToken.AllVehicles == 0 {
		vids, err = store.New(s.DB.Reader).ListAPITokenVehicles(ctx, row.ApiToken.ID)
		if err != nil {
			return User{}, APIToken{}, err
		}
	}
	tok, err := apiTokenFromStore(row.ApiToken, vids)
	if err != nil {
		return User{}, APIToken{}, err
	}
	return u, tok, nil
}

func normalizeScopes(in []TokenScope, v *apperr.Validation) []TokenScope {
	if len(in) == 0 {
		v.Add("scopes", "validation.required")
		return nil
	}
	seen := make(map[TokenScope]bool, len(in))
	for _, s := range in {
		if !slices.Contains(ValidTokenScopes, s) {
			v.Add("scopes", "validation.invalid_choice")
			return nil
		}
		seen[s] = true
	}
	out := make([]TokenScope, 0, len(seen))
	for _, s := range ValidTokenScopes {
		if seen[s] {
			out = append(out, s)
		}
	}
	return out
}

func normalizeVehicleIDs(in []int64) []int64 {
	seen := make(map[int64]bool, len(in))
	out := make([]int64, 0, len(in))
	for _, id := range in {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

func apiTokenFromStore(r store.ApiToken, vids []int64) (APIToken, error) {
	var scopes []TokenScope
	if err := json.Unmarshal([]byte(r.Scopes), &scopes); err != nil {
		return APIToken{}, err
	}
	if scopes == nil {
		scopes = []TokenScope{}
	}
	if vids == nil {
		vids = []int64{}
	}
	return APIToken{
		ID:          r.ID,
		UserID:      r.UserID,
		Name:        r.Name,
		Prefix:      r.TokenPrefix,
		Scopes:      scopes,
		AllVehicles: r.AllVehicles == 1,
		VehicleIDs:  vids,
		ExpiresAt:   r.ExpiresAt.String,
		CreatedAt:   r.CreatedAt,
		LastUsedAt:  r.LastUsedAt.String,
		LastUsedIP:  r.LastUsedIp,
	}, nil
}
