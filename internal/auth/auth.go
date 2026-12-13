// Package auth is the authentication boundary (Constitution IV). Domain code
// depends only on User and UserFrom; concrete providers live in subpackages.
package auth

import (
	"context"

	"github.com/app-torq/torq/internal/store"
)

// Role is a household member's permission level.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// Preferences control display language, formatting and units (FR-052).
// Units are display only: values are always stored and sent in metric units.
type Preferences struct {
	Locale         string
	CurrencySymbol string // empty when not overridden
	// PriorityDisplay is how project priorities are shown: both, color or name.
	PriorityDisplay string
	// CardTagLimit is how many tags a project card shows before "+ n more";
	// 0 shows all.
	CardTagLimit int64
	Formats
}

// Formats are the format and unit preferences that also have instance-wide
// defaults for new users.
type Formats struct {
	DateFormat       string
	NumberFormat     string
	TimeFormat       string
	CurrencyCode     string
	PowerUnit        string
	DistanceUnit     string
	VolumeUnit       string
	TorqueUnit       string
	PressureUnit     string
	DisplacementUnit string
	// LengthUnit shows small lengths (valve clearance, plug gap, sag).
	LengthUnit string
	// FuelEconomyUnit shows fuel consumption (#184): l_per_100km, km_per_l,
	// mpg_us or mpg_uk.
	FuelEconomyUnit string
}

// User is the authenticated, provider-agnostic user.
type User struct {
	ID          int64
	Username    string
	DisplayName string
	// Role is admin for the Administrator role and member for every other,
	// as older clients know it; RoleID is the actual role.
	Role     Role
	RoleID   int64
	Disabled bool
	// MFARequired is set when an administrator requires a second factor for
	// this user (roles can require it too, see Access).
	MFARequired bool
	// Email is the address for notification mail, empty when unset (#55).
	Email string
	// EmailConfirmed is set when Email was confirmed (#60).
	EmailConfirmed bool
	// Pending is set while an invitation hasn't been accepted (#61); such a
	// user has no credentials, and Username is empty since the stored one is
	// only a placeholder.
	Pending   bool
	InvitedAt string
	InvitedBy int64
	Prefs     Preferences
	// ViaProvider is set when the current session was started through the
	// OpenID Connect provider, which handles the second factor (#46).
	ViaProvider bool
	// Access is loaded with the session; it is empty for users read
	// elsewhere.
	Access Access
}

// IsAdmin reports whether the user has the Administrator role.
func (u User) IsAdmin() bool { return u.Role == RoleAdmin }

// Provider is implemented by every authentication mechanism.
type Provider interface {
	Kind() string
}

// PasswordAuthenticator is a provider that verifies username/password credentials.
type PasswordAuthenticator interface {
	Provider
	AuthenticatePassword(ctx context.Context, username, password string) (userID int64, err error)
}

type ctxKey struct{}

type ctxValue struct {
	user      User
	sessionID int64
}

// WithUser returns a context carrying the authenticated user and session.
func WithUser(ctx context.Context, u User, sessionID int64) context.Context {
	return context.WithValue(ctx, ctxKey{}, ctxValue{user: u, sessionID: sessionID})
}

// UserFrom returns the authenticated user, if any.
func UserFrom(ctx context.Context) (User, bool) {
	v, ok := ctx.Value(ctxKey{}).(ctxValue)
	return v.user, ok
}

// SessionIDFrom returns the current session ID, if any.
func SessionIDFrom(ctx context.Context) (int64, bool) {
	v, ok := ctx.Value(ctxKey{}).(ctxValue)
	return v.sessionID, ok
}

// FromStore converts a database row into a User.
func FromStore(u store.User) User {
	username := u.Username
	if u.InvitedAt.Valid {
		username = ""
	}
	return User{
		ID:             u.ID,
		Username:       username,
		DisplayName:    u.DisplayName,
		Role:           Role(u.Role),
		RoleID:         u.RoleID.Int64,
		Disabled:       u.DisabledAt.Valid,
		MFARequired:    u.MfaRequired == 1,
		Email:          u.Email,
		EmailConfirmed: u.Email != "" && u.EmailConfirmedAt.Valid,
		Pending:        u.InvitedAt.Valid,
		InvitedAt:      u.InvitedAt.String,
		InvitedBy:      u.InvitedBy.Int64,
		Prefs: Preferences{
			Locale:          u.Locale,
			CurrencySymbol:  u.CurrencySymbol.String,
			PriorityDisplay: u.PriorityDisplay,
			CardTagLimit:    u.CardTagLimit,
			Formats: Formats{
				DateFormat: u.DateFormat, NumberFormat: u.NumberFormat, TimeFormat: u.TimeFormat,
				CurrencyCode: u.CurrencyCode, PowerUnit: u.PowerUnit, DistanceUnit: u.DistanceUnit,
				VolumeUnit: u.VolumeUnit, TorqueUnit: u.TorqueUnit, PressureUnit: u.PressureUnit,
				DisplacementUnit: u.DisplacementUnit, LengthUnit: u.LengthUnit,
				FuelEconomyUnit: u.FuelEconomyUnit,
			},
		},
	}
}
