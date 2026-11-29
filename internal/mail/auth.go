package mail

import (
	"errors"
	"net/smtp"
	"strings"
)

// chooseAuth prefers PLAIN and falls back to LOGIN, which some providers
// (Microsoft 365) offer alone. Send only authenticates over TLS.
func chooseAuth(cl *smtp.Client, c Config) smtp.Auth {
	_, mechs := cl.Extension("AUTH")
	list := strings.Fields(strings.ToUpper(mechs))
	for _, m := range list {
		if m == "PLAIN" {
			return plainAuth{c.Username, c.Password}
		}
	}
	for _, m := range list {
		if m == "LOGIN" {
			return &loginAuth{user: c.Username, pass: c.Password}
		}
	}
	return plainAuth{c.Username, c.Password}
}

// plainAuth is RFC 4616 PLAIN. Unlike smtp.PlainAuth it doesn't check the
// host: Send has already ensured an encrypted connection.
type plainAuth struct{ user, pass string }

func (a plainAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a plainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server challenge")
	}
	return nil, nil
}

// loginAuth is the non-standard LOGIN mechanism.
type loginAuth struct {
	user, pass string
	step       int
}

func (a *loginAuth) Start(*smtp.ServerInfo) (string, []byte, error) {
	a.step = 0
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.user), nil
	case 2:
		return []byte(a.pass), nil
	}
	return nil, errors.New("unexpected server challenge")
}
