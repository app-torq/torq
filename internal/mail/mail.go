// Package mail sends email through an SMTP server the operator provides
// (Constitution 4.0.0). It knows nothing about torq's data: callers pass a
// Config and a rendered Message. Standard library only.
package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
)

// Connection security.
const (
	SecurityTLS      = "tls"      // implicit TLS (SMTPS)
	SecurityStartTLS = "starttls" // plain connection upgraded with STARTTLS
	SecurityNone     = "none"     // unencrypted, for servers on the local network
)

// DefaultPort returns the usual port for a security mode.
func DefaultPort(security string) int {
	switch security {
	case SecurityTLS:
		return 465
	case SecurityNone:
		return 25
	default:
		return 587
	}
}

// Error codes, sent to clients as dotted codes.
const (
	CodeAuthFailed    = "email.auth_failed"
	CodeUnreachable   = "email.unreachable"
	CodeTLSFailed     = "email.tls_failed"
	CodeRejected      = "email.rejected"
	CodeTemporary     = "email.temporary"
	CodeFailed        = "email.failed"
	CodeNotConfigured = "email.not_configured"
	// CodeLinkExpired: a reset or confirmation mail whose link expired or was
	// lost in a restart before it could be sent (#60).
	CodeLinkExpired = "email.link_expired"
	// CodeRecipientChanged: a queued reminder, digest or history mail whose
	// recipient was disabled or deleted, changed their address or lost
	// access before it could be sent.
	CodeRecipientChanged = "email.recipient_changed"
)

// detailLimit caps the server reply kept for the delivery log.
const detailLimit = 300

// Config is a complete SMTP server setup.
type Config struct {
	Host        string
	Port        int
	Security    string
	Username    string
	Password    string
	FromAddress string
	FromName    string
	// HeloName is sent with EHLO; "localhost" when empty.
	HeloName string
	// RootCAs replaces the system roots (tests only).
	RootCAs *x509.CertPool
	// Timeout bounds the whole session; 60 s when zero.
	Timeout time.Duration
}

// Validate checks a configuration for saving or sending.
func (c *Config) Validate(v *apperr.Validation) {
	c.Host = strings.TrimSpace(c.Host)
	c.Username = strings.TrimSpace(c.Username)
	c.FromAddress = strings.TrimSpace(c.FromAddress)
	c.FromName = strings.TrimSpace(c.FromName)
	v.Check(c.Host == "", "host", "validation.required")
	v.Check(len(c.Host) > 253 || strings.ContainsAny(c.Host, " \r\n/:"), "host", "validation.length")
	v.Check(c.Port < 1 || c.Port > 65535, "port", "validation.range")
	switch c.Security {
	case SecurityTLS, SecurityStartTLS, SecurityNone:
	default:
		v.Add("security", "validation.invalid_choice")
	}
	v.Check(len(c.Username) > 255, "username", "validation.length")
	v.Check(len(c.Password) > 255, "password", "validation.length")
	// Credentials never go over an unencrypted connection.
	v.Check(c.Security == SecurityNone && (c.Username != "" || c.Password != ""), "security", "validation.requires_tls")
	if c.FromAddress == "" {
		v.Add("from_address", "validation.required")
	} else if code := CheckAddress(&c.FromAddress); code != "" {
		v.Add("from_address", code)
	}
	v.Check(utf8.RuneCountInString(c.FromName) > 120 || strings.ContainsAny(c.FromName, "\r\n"), "from_name", "validation.length")
}

// CheckAddress trims an address and returns "" when it is a usable bare
// ASCII address, else a validation code.
func CheckAddress(s *string) string {
	*s = strings.TrimSpace(*s)
	a := *s
	if len(a) > 254 {
		return "validation.length"
	}
	for _, r := range a {
		if r < 0x21 || r > 0x7e {
			return "validation.email"
		}
	}
	p, err := mail.ParseAddress(a)
	if err != nil || p.Name != "" || p.Address != a {
		return "validation.email"
	}
	at := strings.LastIndexByte(a, '@')
	if at < 1 || !strings.Contains(a[at+1:], ".") || strings.HasPrefix(a[at+1:], ".") || strings.HasSuffix(a, ".") {
		return "validation.email"
	}
	return ""
}

// Error is a failed send with a stable code and the server's reply.
type Error struct {
	Code   string
	Detail string
	// timeout marks network timeouts, which are worth retrying.
	timeout bool
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return e.Code
	}
	return e.Code + ": " + e.Detail
}

// Retryable reports whether a later attempt may succeed.
func (e *Error) Retryable() bool {
	switch e.Code {
	case CodeUnreachable, CodeTemporary:
		return true
	case CodeTLSFailed:
		return e.timeout
	}
	return false
}

func detail(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > detailLimit {
		s = string([]rune(s)[:detailLimit]) + "…"
	}
	return s
}

// classify turns an error from a session stage into an *Error.
func classify(stage string, err error) *Error {
	var me *Error
	if errors.As(err, &me) {
		return me
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		d := detail(fmt.Sprintf("%d %s", tp.Code, tp.Msg))
		switch {
		case stage == "auth" && tp.Code >= 500:
			return &Error{Code: CodeAuthFailed, Detail: d}
		case tp.Code >= 400 && tp.Code < 500:
			return &Error{Code: CodeTemporary, Detail: d}
		case tp.Code >= 500:
			return &Error{Code: CodeRejected, Detail: d}
		}
		return &Error{Code: CodeFailed, Detail: d}
	}
	var ne net.Error
	timeout := errors.As(err, &ne) && ne.Timeout()
	var cv *tls.CertificateVerificationError
	var rh tls.RecordHeaderError
	var ae tls.AlertError
	if stage == "tls" || errors.As(err, &cv) || errors.As(err, &rh) || errors.As(err, &ae) {
		return &Error{Code: CodeTLSFailed, Detail: detail(err.Error()), timeout: timeout}
	}
	if stage == "auth" {
		return &Error{Code: CodeAuthFailed, Detail: detail(err.Error())}
	}
	if stage == "dial" || timeout {
		return &Error{Code: CodeUnreachable, Detail: detail(err.Error())}
	}
	return &Error{Code: CodeFailed, Detail: detail(err.Error())}
}

// Send delivers one message. Errors are *Error.
func Send(ctx context.Context, c Config, m Message) error {
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := m.check(); err != nil {
		return err
	}
	data, err := m.bytes(c)
	if err != nil {
		return err
	}

	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	tlsCfg := &tls.Config{ServerName: c.Host, RootCAs: c.RootCAs, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if c.Security == SecurityTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
		if err != nil {
			var oe *net.OpError
			if errors.As(err, &oe) && oe.Op == "dial" {
				return classify("dial", err)
			}
			return classify("tls", err)
		}
	} else if conn, err = dialer.DialContext(ctx, "tcp", addr); err != nil {
		return classify("dial", err)
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()

	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		_ = conn.Close()
		return classify("dial", err)
	}
	defer func() { _ = cl.Close() }()
	helo := c.HeloName
	if helo == "" {
		helo = "localhost"
	}
	if err := cl.Hello(helo); err != nil {
		return classify("hello", err)
	}
	if c.Security == SecurityStartTLS {
		if ok, _ := cl.Extension("STARTTLS"); !ok {
			return &Error{Code: CodeTLSFailed, Detail: "server does not offer STARTTLS"}
		}
		if err := cl.StartTLS(tlsCfg); err != nil {
			return classify("tls", err)
		}
	}
	if c.Username != "" {
		if err := cl.Auth(chooseAuth(cl, c)); err != nil {
			return classify("auth", err)
		}
	}
	if err := cl.Mail(c.FromAddress); err != nil {
		return classify("mail", err)
	}
	if err := cl.Rcpt(m.To); err != nil {
		return classify("rcpt", err)
	}
	w, err := cl.Data()
	if err != nil {
		return classify("data", err)
	}
	if _, err := w.Write(data); err != nil {
		return classify("data", err)
	}
	if err := w.Close(); err != nil {
		return classify("data", err)
	}
	_ = cl.Quit()
	return nil
}
