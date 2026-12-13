package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/auth/local"
	"github.com/app-torq/torq/internal/auth/mfa"
	"github.com/app-torq/torq/internal/store"
)

// formatsJSON carries the format and unit preferences. In requests an
// omitted (empty) field stays unchanged.
type formatsJSON struct {
	DateFormat       string `json:"date_format"`
	NumberFormat     string `json:"number_format"`
	TimeFormat       string `json:"time_format"`
	CurrencyCode     string `json:"currency_code"`
	PowerUnit        string `json:"power_unit"`
	DistanceUnit     string `json:"distance_unit"`
	VolumeUnit       string `json:"volume_unit"`
	TorqueUnit       string `json:"torque_unit"`
	PressureUnit     string `json:"pressure_unit"`
	DisplacementUnit string `json:"displacement_unit"`
	LengthUnit       string `json:"length_unit"`
	FuelEconomyUnit  string `json:"fuel_economy_unit"`
}

func toFormatsJSON(f auth.Formats) formatsJSON {
	return formatsJSON{
		DateFormat: f.DateFormat, NumberFormat: f.NumberFormat, TimeFormat: f.TimeFormat, CurrencyCode: f.CurrencyCode,
		PowerUnit: f.PowerUnit, DistanceUnit: f.DistanceUnit, VolumeUnit: f.VolumeUnit, TorqueUnit: f.TorqueUnit,
		PressureUnit: f.PressureUnit, DisplacementUnit: f.DisplacementUnit, LengthUnit: f.LengthUnit,
		FuelEconomyUnit: f.FuelEconomyUnit,
	}
}

func (f formatsJSON) formats() auth.Formats {
	return auth.Formats{
		DateFormat: f.DateFormat, NumberFormat: f.NumberFormat, TimeFormat: f.TimeFormat, CurrencyCode: f.CurrencyCode,
		PowerUnit: f.PowerUnit, DistanceUnit: f.DistanceUnit, VolumeUnit: f.VolumeUnit, TorqueUnit: f.TorqueUnit,
		PressureUnit: f.PressureUnit, DisplacementUnit: f.DisplacementUnit, LengthUnit: f.LengthUnit,
		FuelEconomyUnit: f.FuelEconomyUnit,
	}
}

type userJSON struct {
	ID              int64   `json:"id"`
	Username        string  `json:"username"`
	DisplayName     string  `json:"display_name"`
	Role            string  `json:"role"`
	Locale          string  `json:"locale"`
	CurrencySymbol  *string `json:"currency_symbol"`
	PriorityDisplay string  `json:"priority_display"`
	CardTagLimit    int64   `json:"card_tag_limit"`
	Disabled        bool    `json:"disabled"`
	// Role is admin or member for older clients; RoleID is the actual role.
	RoleID         int64   `json:"role_id"`
	RoleName       string  `json:"role_name"`
	RoleBuiltinKey *string `json:"role_builtin_key"`
	// Email is the address for notification mail (#55), empty when unset.
	Email string `json:"email"`
	// EmailConfirmed is set when the address may be used for password reset
	// (#60).
	EmailConfirmed bool `json:"email_confirmed"`
	// VehicleCount is the number of assigned vehicles (admin user list).
	VehicleCount *int64 `json:"vehicle_count,omitempty"`
	// Permissions and AllVehicles describe the signed-in user's own access
	// (me, login, setup).
	Permissions *[]auth.Permission `json:"permissions,omitempty"`
	AllVehicles *bool              `json:"all_vehicles,omitempty"`
	// MFAEnabled is set when the user has a second factor; MFARequired when
	// an administrator requires one for this user (roles can too).
	MFAEnabled  bool `json:"mfa_enabled"`
	MFARequired bool `json:"mfa_required"`
	// MFASetupRequired tells the signed-in user to set up a second factor
	// before anything else (me, login, setup).
	MFASetupRequired *bool `json:"mfa_setup_required,omitempty"`
	// Invitation is set while the user hasn't accepted an invitation yet
	// (#61); Username is empty until then.
	Invitation *invitationJSON `json:"invitation,omitempty"`
	// OIDC is the account's single sign-on link, null without one (#46);
	// HasPassword tells whether it has a local password.
	OIDC        *oidcLinkJSON `json:"oidc"`
	HasPassword bool          `json:"has_password"`
	formatsJSON
}

// toUserJSON renders a user; role names are in locale.
func toUserJSON(u auth.User, role store.Role, locale string) userJSON {
	out := userJSON{
		ID: u.ID, Username: u.Username, DisplayName: u.DisplayName, Role: string(u.Role),
		Locale: u.Prefs.Locale, PriorityDisplay: u.Prefs.PriorityDisplay, CardTagLimit: u.Prefs.CardTagLimit, Disabled: u.Disabled,
		RoleID: u.RoleID, RoleName: auth.RoleName(role, locale), RoleBuiltinKey: strPtr(role.BuiltinKey), MFARequired: u.MFARequired,
		Email: u.Email, EmailConfirmed: u.EmailConfirmed,
		formatsJSON: toFormatsJSON(u.Prefs.Formats),
	}
	if u.Prefs.CurrencySymbol != "" {
		sym := u.Prefs.CurrencySymbol
		out.CurrencySymbol = &sym
	}
	return out
}

// rolesByID returns every role by id.
func (s *Server) rolesByID(ctx context.Context) (map[int64]store.Role, error) {
	roles, err := s.roles.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]store.Role, len(roles))
	for _, r := range roles {
		out[r.ID] = r.Role
	}
	return out, nil
}

// userOut renders one user with role names in the caller's language.
func (s *Server) userOut(r *http.Request, u auth.User) (userJSON, error) {
	roles, err := s.rolesByID(r.Context())
	if err != nil {
		return userJSON{}, err
	}
	out := toUserJSON(u, roles[u.RoleID], currentUser(r).Prefs.Locale)
	out.Invitation = s.invitationOf(u, s.inviterLookup(r.Context()))
	if err := s.fillSignIn(r.Context(), &out, u.ID); err != nil {
		return userJSON{}, err
	}
	n, err := mfa.Factors(r.Context(), store.New(s.DB.Reader), u.ID)
	out.MFAEnabled = n > 0
	return out, err
}

// fillSignIn sets the account's single sign-on link and password flag.
func (s *Server) fillSignIn(ctx context.Context, out *userJSON, userID int64) error {
	linked, err := s.identities.Of(ctx, userID)
	if err != nil {
		return err
	}
	out.OIDC = toOIDCLinkJSON(linked)
	n, err := store.New(s.DB.Reader).CountLocalIdentities(ctx, userID)
	out.HasPassword = n > 0
	return err
}

// meOut renders the signed-in user with their own permissions. Users from a
// fresh sign-in don't carry their access yet, so it's loaded here.
func (s *Server) meOut(ctx context.Context, u auth.User) (userJSON, error) {
	a, err := auth.LoadAccess(ctx, store.New(s.DB.Reader), u)
	if err != nil {
		return userJSON{}, err
	}
	roles, err := s.rolesByID(ctx)
	if err != nil {
		return userJSON{}, err
	}
	out := toUserJSON(u, roles[u.RoleID], u.Prefs.Locale)
	granted, all, setup := a.Granted(), a.Admin || a.AllVehicles, a.MFASetupRequired
	out.Permissions, out.AllVehicles, out.MFASetupRequired = &granted, &all, &setup
	if err := s.fillSignIn(ctx, &out, u.ID); err != nil {
		return userJSON{}, err
	}
	n, err := mfa.Factors(ctx, store.New(s.DB.Reader), u.ID)
	out.MFAEnabled = n > 0
	return out, err
}

// meResponse adds instance facts every signed-in user needs (upload limit,
// version). Token is set only for a sign-in that asked for a bearer token.
type meResponse struct {
	User     userJSON     `json:"user"`
	Instance instanceInfo `json:"instance"`
	Token    string       `json:"token,omitempty"`
}

// signIn holds the optional fields of login and setup for app clients
// (research M1): Token asks for a bearer token instead of the session cookie.
type signIn struct {
	Token      bool   `json:"token"`
	DeviceName string `json:"device_name"`
}

// instanceInfo describes the server to clients, in GET /instance and in every
// sign-in response, so both always agree (FR-017).
type instanceInfo struct {
	APIVersion  int    `json:"api_version"`
	MaxUploadMB int    `json:"max_upload_mb"`
	Version     string `json:"version"`
	DemoMode    bool   `json:"demo_mode"`
	TokenAuth   bool   `json:"token_auth"`
	// SpecAutofill tells the UI whether the web spec lookup is configured
	// (GEMINI_API_KEY and TAVILY_API_KEY).
	SpecAutofill bool         `json:"spec_autofill"`
	Branding     brandingJSON `json:"branding"`
	// PublicLinks tells clients whether vehicles can be shared by link.
	PublicLinks bool `json:"public_links"`
	// Passkeys tells clients whether passkeys work on this server (it needs
	// TORQ_BASE_URL).
	Passkeys bool `json:"passkeys"`
	// Legal holds the legal notice and privacy links to show on every page,
	// or null when the administrator hasn't turned them on (#59).
	Legal *legalInfoJSON `json:"legal"`
	// EmailAvailable tells clients whether users can get notification mail:
	// an administrator set up a mail server and switched email on (#55).
	EmailAvailable bool `json:"email_available"`
	// PasswordReset tells clients whether "Forgot password?" works: email
	// ready, TORQ_BASE_URL set and the administrator's switch on (#60).
	PasswordReset bool `json:"password_reset"`
	// Invitations tells clients whether administrators can invite by email:
	// email ready and TORQ_BASE_URL set (#61).
	Invitations bool `json:"invitations"`
	// EmailConfirmation tells clients whether users can confirm their own
	// address by link: email ready and TORQ_BASE_URL set. Reminder and
	// digest mail goes only to confirmed addresses.
	EmailConfirmation bool `json:"email_confirmation"`
	// OIDC describes the single sign-on provider, null when none is
	// configured (#46).
	OIDC *oidcInfoJSON `json:"oidc"`
	// LocalSignIn is false when only administrators may sign in with a
	// password or passkey.
	LocalSignIn bool `json:"local_sign_in"`
	// Markdown tells clients to render notes and long text fields as basic
	// Markdown (TORQ_MARKDOWN, #147); the API always returns the raw text.
	Markdown bool `json:"markdown"`
	// LibraryMaxUploadMB is the reference library's upload limit
	// (TORQ_LIBRARY_MAX_UPLOAD_MB, #170); 0 in the demo, where uploads are off.
	LibraryMaxUploadMB int `json:"library_max_upload_mb"`
	// OCR tells clients whether pages without text get text recognition.
	OCR bool `json:"ocr"`
	// WebDAV describes the WebDAV import, null when it is off.
	WebDAV *webdavInfoJSON `json:"webdav"`
}

// webdavInfoJSON names the WebDAV import for the web app's button; the
// endpoint is never sent.
type webdavInfoJSON struct {
	Label string `json:"label"`
}

// instanceInfo includes the contact details only for signed-in users.
func (s *Server) instanceInfo(ctx context.Context, signedIn bool) (instanceInfo, error) {
	b, err := s.branding(ctx, signedIn)
	if err != nil {
		return instanceInfo{}, err
	}
	c, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return instanceInfo{}, err
	}
	return instanceInfo{
		APIVersion: APIVersion, MaxUploadMB: s.Config.MaxUploadMB, Version: s.Version,
		DemoMode: s.Config.DemoMode, TokenAuth: true, SpecAutofill: s.specfill != nil, Branding: b,
		PublicLinks: c.PublicLinksEnabled == 1, Passkeys: s.mfa.Passkeys != nil,
		Legal: s.legalInfo(c), EmailAvailable: s.notify.EmailAvailableFrom(c),
		PasswordReset:     s.notify.PasswordResetAvailableFrom(c),
		Invitations:       !s.Config.DemoMode && s.notify.InvitationsAvailableFrom(c),
		EmailConfirmation: s.notify.EmailConfirmAvailableFrom(c),
		OIDC:              s.oidcInfo(), LocalSignIn: !s.Config.LocalSignInAdminsOnly,
		Markdown:           s.Config.Markdown,
		LibraryMaxUploadMB: s.libraryMaxUploadMB(), OCR: s.library.Indexer != nil && s.library.Indexer.OCR != nil,
		WebDAV: s.webdavInfo(),
	}, nil
}

func (s *Server) libraryMaxUploadMB() int {
	if s.Config.DemoMode {
		return 0
	}
	return s.Config.LibraryMaxUploadMB
}

func (s *Server) webdavInfo() *webdavInfoJSON {
	if !s.Config.WebDAVEnabled {
		return nil
	}
	return &webdavInfoJSON{Label: s.Config.WebDAVLabel}
}

// instance lets a client check a server before signing in (research M6).
func (s *Server) instance(w http.ResponseWriter, r *http.Request) error {
	required, err := s.users.SetupRequired(r.Context())
	if err != nil {
		return err
	}
	info, err := s.instanceInfo(r.Context(), false)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, struct {
		instanceInfo
		SetupRequired bool `json:"setup_required"`
	}{info, required})
	return nil
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) error {
	required, err := s.users.SetupRequired(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"setup_required": required})
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
		Locale      string `json:"locale"`
		signIn
		formatsJSON
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	user, err := s.users.Setup(r.Context(), auth.NewUser{
		Username: in.Username, DisplayName: in.DisplayName, Password: in.Password, Locale: in.Locale,
	}, in.formats())
	if err != nil {
		return err
	}
	token, err := s.startSession(w, r, user.ID, in.signIn)
	if err != nil {
		return err
	}
	info, err := s.instanceInfo(r.Context(), true)
	if err != nil {
		return err
	}
	out, err := s.meOut(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, meResponse{User: out, Instance: info, Token: token})
	return nil
}

// startSession creates a session for userID. It sets the session cookie, or,
// when the client asked for a token, returns the token instead.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64, in signIn) (string, error) {
	token, err := s.sessions.Create(r.Context(), userID, r.UserAgent(), auth.ClientIP(r, s.Config.TrustedProxies), in.DeviceName)
	if err != nil {
		return "", err
	}
	if in.Token {
		return token, nil
	}
	s.setSessionCookie(w, r, token)
	return "", nil
}

// loginsPerIP is how many password checks one IP may run at the same time.
const loginsPerIP = 2

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		signIn
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	username := strings.TrimSpace(in.Username)
	ip := "ip:" + auth.ClientIP(r, s.Config.TrustedProxies)
	ipKeys, userKeys := []string{ip}, []string(nil)
	// Over-long credentials can't match an account. They count against the IP
	// only, so they never reach argon2id or create big throttle entries.
	tooLong := len(username) > auth.MaxUsernameLength || len(in.Password) > local.MaxPasswordBytes
	if !tooLong {
		user := "user:" + strings.ToLower(username)
		ipKeys = append(ipKeys, user+"@"+ip)
		userKeys = []string{user}
	}
	if wait := max(s.throttle.RetryAfter(ipKeys...), s.userThrottle.RetryAfter(userKeys...)); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	// Concurrent attempts would all pass the throttle before the first one
	// fails, so each IP gets only a few password checks at a time.
	if !s.loginGate.Enter(ip) {
		return apperr.Throttled(1)
	}
	defer s.loginGate.Leave(ip)
	userID, err := int64(0), local.ErrInvalidCredentials
	if !tooLong {
		userID, err = s.password.AuthenticatePassword(r.Context(), username, in.Password)
	}
	// With local sign-in limited to administrators, a correct password of
	// anyone else fails like a wrong one, so the answer reveals nothing (#46).
	if err == nil && s.Config.LocalSignInAdminsOnly {
		if u, gerr := s.users.Get(r.Context(), userID); gerr != nil {
			return gerr
		} else if !u.IsAdmin() {
			err = local.ErrInvalidCredentials
		}
	}
	// A client that gives up while waiting for a hash slot still counts as a
	// failure, or cancelled bursts would never be throttled.
	if errors.Is(err, local.ErrInvalidCredentials) || r.Context().Err() != nil {
		s.throttle.Fail(ipKeys...)
		s.userThrottle.Fail(userKeys...)
		return &apperr.Error{Status: http.StatusUnauthorized, Code: "auth.invalid_credentials"}
	}
	if err != nil {
		return err
	}
	user, err := s.users.Get(r.Context(), userID)
	if err != nil {
		return err
	}
	// A second factor: no session yet, but a challenge to complete. The
	// failure counters stay until it is completed, or signing in with the
	// password would reset the limit on guessing codes.
	if err := s.startChallenge(r, userID, in.signIn); err != nil {
		return err
	}
	// The IP key stays: logging into one account must not wipe the failures
	// collected against others.
	s.throttle.Succeed(ipKeys[1:]...)
	s.userThrottle.Succeed(userKeys...)
	token, err := s.startSession(w, r, userID, in.signIn)
	if err != nil {
		return err
	}
	info, err := s.instanceInfo(r.Context(), true)
	if err != nil {
		return err
	}
	out, err := s.meOut(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meResponse{User: out, Instance: info, Token: token})
	return nil
}

// requireLocalSignIn refuses password and passkey changes to users who may
// not sign in with them (#46).
func (s *Server) requireLocalSignIn(u auth.User) error {
	if s.Config.LocalSignInAdminsOnly && !u.IsAdmin() {
		return apperr.Conflict("auth.local_signin_disabled", nil)
	}
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if id, ok := auth.SessionIDFrom(r.Context()); ok {
		if err := s.sessions.Revoke(r.Context(), id); err != nil {
			return err
		}
	}
	if !viaBearer(r) {
		s.clearSessionCookie(w, r)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) error {
	info, err := s.instanceInfo(r.Context(), true)
	if err != nil {
		return err
	}
	out, err := s.meOut(r.Context(), currentUser(r))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, meResponse{User: out, Instance: info})
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := s.requireLocalSignIn(currentUser(r)); err != nil {
		return err
	}
	// A wrong current password counts towards the sign-in limits, with the
	// same keys as login, so this endpoint can't be used to guess around them.
	ipKeys, userKeys := s.throttleKeys(r, currentUser(r).Username)
	ip := ipKeys[0]
	if wait := max(s.throttle.RetryAfter(ipKeys...), s.userThrottle.RetryAfter(userKeys...)); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	if !s.loginGate.Enter(ip) {
		return apperr.Throttled(1)
	}
	defer s.loginGate.Leave(ip)
	sessionID, _ := auth.SessionIDFrom(r.Context())
	if err := s.users.ChangeOwnPassword(r.Context(), currentUser(r).ID, sessionID, in.CurrentPassword, in.NewPassword); err != nil {
		// A rejected new password means the current one was right.
		if e, ok := apperr.As(err); ok && e.Fields["current_password"] != "" || r.Context().Err() != nil {
			s.throttle.Fail(ipKeys...)
			s.userThrottle.Fail(userKeys...)
		}
		return err
	}
	s.throttle.Succeed(ipKeys[1:]...)
	s.userThrottle.Succeed(userKeys...)
	s.dropChallenges(currentUser(r).ID)
	s.notifyPasswordChanged(r.Context(), currentUser(r).ID)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) updatePreferences(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DisplayName     *string `json:"display_name"`
		Locale          *string `json:"locale"`
		CurrencySymbol  *string `json:"currency_symbol"`
		PriorityDisplay *string `json:"priority_display"`
		CardTagLimit    *int64  `json:"card_tag_limit"`
		formatsJSON
	}
	if err := decodeJSON(w, r, &in); err != nil {
		return err
	}
	user, err := s.users.UpdatePreferences(r.Context(), currentUser(r).ID, auth.PreferencesPatch{
		DisplayName: in.DisplayName, Locale: in.Locale, CurrencySymbol: in.CurrencySymbol,
		PriorityDisplay: in.PriorityDisplay, CardTagLimit: in.CardTagLimit, Formats: in.formats(),
	})
	if err != nil {
		return err
	}
	out, err := s.meOut(r.Context(), user)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]userJSON{"user": out})
	return nil
}
