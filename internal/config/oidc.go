package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// OIDC is the OpenID Connect provider set by TORQ_OIDC_* (#46).
type OIDC struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// Scopes are requested in addition to openid, profile and email.
	Scopes []string
	// Label names the provider on the sign-in button; empty uses the
	// translated default.
	Label string
	// AutoCreate creates an account on the first sign-in of an unknown
	// identity, with DefaultRole unless RoleMapping matches.
	AutoCreate bool
	// DefaultRole is the role without a matching group; "none" means only
	// members of a mapped group may sign in through the provider at all.
	DefaultRole string
	GroupsClaim string
	RoleMapping []RoleMap
}

// RoleMap gives members of Group the role named Role.
type RoleMap struct {
	Group string
	Role  string
}

// NoDefaultRole is the TORQ_OIDC_DEFAULT_ROLE value that refuses everyone
// outside the mapped groups.
const NoDefaultRole = "none"

// GroupsRequired reports whether only members of a mapped group may sign in.
func (o *OIDC) GroupsRequired() bool { return strings.EqualFold(o.DefaultRole, NoDefaultRole) }

func boolEnv(get func(key, def string) string, key, def string) (bool, error) {
	switch v := strings.ToLower(get(key, def)); v {
	case "true", "false":
		return v == "true", nil
	default:
		return false, fmt.Errorf("%s must be true or false, got %q", key, v)
	}
}

// loadOIDC reads the provider settings and TORQ_LOCAL_SIGNIN into cfg;
// cfg.OIDC stays nil when no provider is configured or in demo mode.
func loadOIDC(cfg *Config, getenv func(string) string, get func(key, def string) string) error {
	local, err := boolEnv(get, "TORQ_LOCAL_SIGNIN", "true")
	if err != nil {
		return err
	}
	cfg.LocalSignInAdminsOnly = !local
	issuer, clientID := get("TORQ_OIDC_ISSUER", ""), get("TORQ_OIDC_CLIENT_ID", "")
	secret, secretFile := strings.TrimSpace(getenv("TORQ_OIDC_CLIENT_SECRET")), get("TORQ_OIDC_CLIENT_SECRET_FILE", "")
	if issuer == "" && clientID == "" {
		if secret != "" || secretFile != "" {
			return fmt.Errorf("TORQ_OIDC_CLIENT_SECRET needs TORQ_OIDC_ISSUER and TORQ_OIDC_CLIENT_ID")
		}
		if !local && !cfg.DemoMode {
			return fmt.Errorf("TORQ_LOCAL_SIGNIN=false needs a provider: set TORQ_OIDC_ISSUER and TORQ_OIDC_CLIENT_ID")
		}
		cfg.LocalSignInAdminsOnly = false
		return nil
	}
	if issuer == "" {
		return fmt.Errorf("TORQ_OIDC_CLIENT_ID is set but TORQ_OIDC_ISSUER is not")
	}
	if clientID == "" {
		return fmt.Errorf("TORQ_OIDC_ISSUER is set but TORQ_OIDC_CLIENT_ID is not")
	}
	u, err := url.Parse(issuer)
	secure := u != nil && (u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname())))
	if err != nil || u.Host == "" || !secure {
		return fmt.Errorf("TORQ_OIDC_ISSUER must be an https URL (http only for localhost), got %q", issuer)
	}
	if secretFile != "" {
		if secret != "" {
			return fmt.Errorf("set TORQ_OIDC_CLIENT_SECRET or TORQ_OIDC_CLIENT_SECRET_FILE, not both")
		}
		b, err := os.ReadFile(secretFile) //nolint:gosec // path chosen by the operator
		if err != nil {
			return fmt.Errorf("TORQ_OIDC_CLIENT_SECRET_FILE: %w", err)
		}
		secret = strings.TrimRight(string(b), "\r\n")
	}
	if cfg.BaseURL == "" {
		return fmt.Errorf("TORQ_OIDC_ISSUER needs TORQ_BASE_URL: the provider sends people back to it")
	}
	o := &OIDC{
		Issuer: issuer, ClientID: clientID, ClientSecret: secret,
		Scopes:      strings.FieldsFunc(get("TORQ_OIDC_SCOPES", ""), func(r rune) bool { return r == ' ' || r == ',' }),
		Label:       get("TORQ_OIDC_LABEL", ""),
		DefaultRole: get("TORQ_OIDC_DEFAULT_ROLE", "member"),
		GroupsClaim: get("TORQ_OIDC_GROUPS_CLAIM", "groups"),
	}
	if len([]rune(o.Label)) > 40 {
		return fmt.Errorf("TORQ_OIDC_LABEL must be at most 40 characters")
	}
	if o.AutoCreate, err = boolEnv(get, "TORQ_OIDC_AUTO_CREATE", "false"); err != nil {
		return err
	}
	for _, entry := range strings.FieldsFunc(getenv("TORQ_OIDC_ROLE_MAPPING"), func(r rune) bool { return r == ';' || r == '\n' }) {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		group, role, ok := strings.Cut(entry, "=")
		group, role = strings.TrimSpace(group), strings.TrimSpace(role)
		if !ok || group == "" || role == "" {
			return fmt.Errorf("TORQ_OIDC_ROLE_MAPPING: entry %q must be group=role", entry)
		}
		o.RoleMapping = append(o.RoleMapping, RoleMap{Group: group, Role: role})
	}
	if o.GroupsRequired() && len(o.RoleMapping) == 0 {
		return fmt.Errorf("TORQ_OIDC_DEFAULT_ROLE=none needs TORQ_OIDC_ROLE_MAPPING: without mapped groups nobody could sign in")
	}
	if cfg.DemoMode {
		// The demo has no single sign-on; the settings are ignored.
		cfg.LocalSignInAdminsOnly = false
		return nil
	}
	cfg.OIDC = o
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
