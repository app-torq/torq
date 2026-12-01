package oidc

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/config"
)

// Claims are what torq reads about a provider identity. Issuer and Subject
// identify it; nothing else is ever used to find an account.
type Claims struct {
	Issuer            string
	Subject           string
	Email             string
	EmailVerified     bool
	PreferredUsername string
	Name              string
	GivenName         string
	FamilyName        string
	Groups            []string
}

// fill takes the profile claims from raw where c doesn't have them yet; the
// ID token's values come first, UserInfo completes them.
func (c *Claims) fill(raw map[string]any, groupsClaim string) {
	str := func(key string) string {
		s, _ := raw[key].(string)
		return strings.TrimSpace(s)
	}
	if c.Email == "" {
		c.Email = str("email")
		switch v := raw["email_verified"].(type) {
		case bool:
			c.EmailVerified = v
		case string:
			c.EmailVerified = strings.EqualFold(v, "true")
		}
	}
	for _, f := range []struct {
		dst *string
		key string
	}{{&c.PreferredUsername, "preferred_username"}, {&c.Name, "name"}, {&c.GivenName, "given_name"}, {&c.FamilyName, "family_name"}} {
		if *f.dst == "" {
			*f.dst = str(f.key)
		}
	}
	if c.Groups == nil {
		c.Groups = groups(raw[groupsClaim])
	}
}

// complete reports whether the claims torq uses are all there, so UserInfo
// isn't needed.
func (c *Claims) complete() bool {
	return c.Email != "" && c.PreferredUsername != "" && c.Name != "" && c.Groups != nil
}

// groups reads a groups claim: a string or a list of strings. Anything else
// counts as no groups.
func groups(v any) []string {
	switch g := v.(type) {
	case string:
		return []string{g}
	case []any:
		out := make([]string, 0, len(g))
		for _, x := range g {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// Label is how the identity is shown to the user and administrators.
func (c Claims) Label() string {
	label := c.Email
	if label == "" {
		label = c.PreferredUsername
	}
	if label == "" {
		label = c.Subject
	}
	return truncate(label, 254)
}

// Username length limits, as auth's usernameRe.
const (
	minUsername = 3
	maxUsername = 32
)

// UsernameCandidate is the username for an account created from the
// identity: preferred_username, else the address's local part, else "user",
// reduced to the characters usernames allow.
func (c Claims) UsernameCandidate() string {
	base := c.PreferredUsername
	if base == "" {
		base, _, _ = strings.Cut(c.Email, "@")
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-.")
	if name == "" {
		name = "user"
	}
	if len(name) < minUsername {
		name += "-user"
	}
	if len(name) > maxUsername {
		name = strings.TrimRight(name[:maxUsername], "-.")
		if len(name) < minUsername {
			name += "-user"
		}
	}
	return name
}

// WithSuffix returns base with "-n" appended, shortened to fit.
func WithSuffix(base string, n int) string {
	suffix := "-" + strconv.Itoa(n)
	if len(base)+len(suffix) > maxUsername {
		base = strings.TrimRight(base[:maxUsername-len(suffix)], "-.")
	}
	return base + suffix
}

// DisplayName is the name for an account created from the identity.
func (c Claims) DisplayName(fallback string) string {
	name := c.Name
	if name == "" {
		name = strings.TrimSpace(c.GivenName + " " + c.FamilyName)
	}
	if name == "" {
		name = fallback
	}
	return truncate(name, 64)
}

func truncate(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes])
}

// MatchRole returns the role of the first mapping entry whose group the
// identity is in.
func MatchRole(mapping []config.RoleMap, groups []string) (string, bool) {
	for _, m := range mapping {
		for _, g := range groups {
			if g == m.Group {
				return m.Role, true
			}
		}
	}
	return "", false
}
