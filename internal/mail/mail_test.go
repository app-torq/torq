package mail

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/apperr"
)

// fakeServer is a minimal SMTP server for tests.
type fakeServer struct {
	t        *testing.T
	ln       net.Listener
	tlsCfg   *tls.Config
	implicit bool   // implicit TLS
	starttls bool   // offer STARTTLS
	auth     string // advertised mechanisms, "" for none
	user     string // expected credentials
	pass     string
	rcptCode string // reply to RCPT, "" = 250
	mu       sync.Mutex
	got      []string // DATA payloads
	authed   string   // mechanism used
}

func testCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

func (f *fakeServer) start() Config {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		f.t.Fatal(err)
	}
	f.ln = ln
	f.t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	return Config{Host: "127.0.0.1", Port: port, Security: SecurityNone, FromAddress: "torq@example.test", FromName: "Werkstatt Müller", Timeout: 5 * time.Second}
}

func (f *fakeServer) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	if f.implicit {
		c = tls.Server(c, f.tlsCfg)
	}
	r := bufio.NewReader(c)
	w := func(s string) { _, _ = io.WriteString(c, s+"\r\n") }
	w("220 fake ESMTP")
	secure := f.implicit
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch cmd {
		case "EHLO":
			w("250-fake")
			if f.starttls && !secure {
				w("250-STARTTLS")
			}
			if f.auth != "" {
				w("250-AUTH " + f.auth)
			}
			w("250 8BITMIME")
		case "STARTTLS":
			w("220 go ahead")
			tc := tls.Server(c, f.tlsCfg)
			if err := tc.Handshake(); err != nil {
				return
			}
			c, r, secure = tc, bufio.NewReader(tc), true
		case "AUTH":
			parts := strings.Fields(line)
			ok := false
			switch strings.ToUpper(parts[1]) {
			case "PLAIN":
				var raw string
				if len(parts) > 2 {
					raw = parts[2]
				} else {
					w("334 ")
					raw, _ = r.ReadString('\n')
				}
				b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
				ok = string(b) == "\x00"+f.user+"\x00"+f.pass
				f.mu.Lock()
				f.authed = "PLAIN"
				f.mu.Unlock()
			case "LOGIN":
				w("334 VXNlcm5hbWU6")
				u, _ := r.ReadString('\n')
				w("334 UGFzc3dvcmQ6")
				p, _ := r.ReadString('\n')
				ub, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(u))
				pb, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(p))
				ok = string(ub) == f.user && string(pb) == f.pass
				f.mu.Lock()
				f.authed = "LOGIN"
				f.mu.Unlock()
			}
			if ok {
				w("235 ok")
			} else {
				w("535 5.7.8 authentication failed")
			}
		case "MAIL":
			w("250 ok")
		case "RCPT":
			if f.rcptCode != "" {
				w(f.rcptCode)
			} else {
				w("250 ok")
			}
		case "DATA":
			w("354 go")
			var sb strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				sb.WriteString(l)
			}
			f.mu.Lock()
			f.got = append(f.got, sb.String())
			f.mu.Unlock()
			w("250 queued")
		case "QUIT":
			w("221 bye")
			return
		default:
			w("250 ok")
		}
	}
}

func msg() Message {
	return Message{To: "anna@example.test", Subject: "Überfällig: Ölwechsel", Text: "Hallo\nZeile 2", HTML: "<p>Hallo</p>"}
}

func code(err error) string {
	var me *Error
	if errors.As(err, &me) {
		return me.Code
	}
	return ""
}

func TestSendPlainNoAuth(t *testing.T) {
	f := &fakeServer{t: t}
	cfg := f.start()
	if err := Send(context.Background(), cfg, msg()); err != nil {
		t.Fatal(err)
	}
	if len(f.got) != 1 {
		t.Fatalf("got %d mails", len(f.got))
	}
	m, err := mail.ReadMessage(strings.NewReader(f.got[0]))
	if err != nil {
		t.Fatal(err)
	}
	dec := new(mime.WordDecoder)
	subj, _ := dec.DecodeHeader(m.Header.Get("Subject"))
	from, _ := dec.DecodeHeader(m.Header.Get("From"))
	if subj != "Überfällig: Ölwechsel" || from != "Werkstatt Müller <torq@example.test>" {
		t.Fatalf("headers: %q %q", subj, from)
	}
	if m.Header.Get("Auto-Submitted") != "auto-generated" || m.Header.Get("Message-Id") == "" {
		t.Fatalf("missing headers: %v", m.Header)
	}
	_, params, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	mr := multipart.NewReader(m.Body, params["boundary"])
	var types []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p) // multipart decodes quoted-printable
		types = append(types, p.Header.Get("Content-Type")+"="+string(b))
	}
	if len(types) != 2 || types[0] != "text/plain; charset=utf-8=Hallo\r\nZeile 2" || types[1] != "text/html; charset=utf-8=<p>Hallo</p>" {
		t.Fatalf("parts: %q", types)
	}
}

func TestSendSTARTTLSAuth(t *testing.T) {
	cert, pool := testCert(t)
	for _, mech := range []string{"PLAIN LOGIN", "LOGIN"} {
		f := &fakeServer{t: t, starttls: true, tlsCfg: &tls.Config{Certificates: []tls.Certificate{cert}}, auth: mech, user: "u", pass: "p"}
		cfg := f.start()
		cfg.Security, cfg.Username, cfg.Password, cfg.RootCAs = SecurityStartTLS, "u", "p", pool
		if err := Send(context.Background(), cfg, msg()); err != nil {
			t.Fatalf("%s: %v", mech, err)
		}
		if want := strings.Fields(mech)[0]; f.authed != want || len(f.got) != 1 {
			t.Fatalf("%s: authed %q, %d mails", mech, f.authed, len(f.got))
		}
		cfg.Password = "wrong"
		if err := Send(context.Background(), cfg, msg()); code(err) != CodeAuthFailed {
			t.Fatalf("wrong password: %v", err)
		}
	}
}

func TestSendImplicitTLS(t *testing.T) {
	cert, pool := testCert(t)
	f := &fakeServer{t: t, implicit: true, tlsCfg: &tls.Config{Certificates: []tls.Certificate{cert}}}
	cfg := f.start()
	cfg.Security, cfg.RootCAs = SecurityTLS, pool
	if err := Send(context.Background(), cfg, msg()); err != nil {
		t.Fatal(err)
	}
	// Without the test CA the certificate is refused.
	cfg.RootCAs = x509.NewCertPool()
	if err := Send(context.Background(), cfg, msg()); code(err) != CodeTLSFailed {
		t.Fatalf("untrusted cert: %v", err)
	}
}

func TestSendErrors(t *testing.T) {
	f := &fakeServer{t: t}
	cfg := f.start()
	cfg.Security = SecurityStartTLS
	err := Send(context.Background(), cfg, msg())
	if code(err) != CodeTLSFailed {
		t.Fatalf("no STARTTLS: %v", err)
	}

	cfg.Security = SecurityNone
	f.rcptCode = "550 5.1.1 no such user"
	err = Send(context.Background(), cfg, msg())
	var me *Error
	if !errors.As(err, &me) || me.Code != CodeRejected || me.Retryable() || !strings.Contains(me.Detail, "no such user") {
		t.Fatalf("rejected: %#v", err)
	}
	f.rcptCode = "451 4.7.1 greylisted"
	if err := Send(context.Background(), cfg, msg()); code(err) != CodeTemporary || !err.(*Error).Retryable() {
		t.Fatalf("temporary: %v", err)
	}

	_ = f.ln.Close()
	cfg.Port = f.ln.Addr().(*net.TCPAddr).Port
	err = Send(context.Background(), cfg, msg())
	if code(err) != CodeUnreachable || !err.(*Error).Retryable() {
		t.Fatalf("unreachable: %v", err)
	}

	bad := msg()
	bad.To = "anna@example.test\r\nBcc: x@example.test"
	if err := Send(context.Background(), cfg, bad); code(err) != CodeRejected {
		t.Fatalf("injection: %v", err)
	}
}

func TestCheckAddress(t *testing.T) {
	for in, want := range map[string]string{
		"anna@example.test":                "",
		"  anna@example.test ":             "",
		"a.b+c@xn--mller-kva.de":           "",
		"Anna <anna@example.test>":         "validation.email",
		"anna@müller.de":                   "validation.email",
		"anna":                             "validation.email",
		"anna@localhost":                   "validation.email",
		"anna@example.test\r\nX:":          "validation.email",
		strings.Repeat("a", 250) + "@x.de": "validation.length",
	} {
		s := in
		if got := CheckAddress(&s); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestValidate(t *testing.T) {
	c := Config{Host: "smtp.example.test", Port: 587, Security: SecurityNone, Username: "u", FromAddress: "x@example.test"}
	var v apperr.Validation
	c.Validate(&v)
	if got := fieldsOf(v.Err()); got["security"] != "validation.requires_tls" {
		t.Fatalf("want requires_tls, got %v", got)
	}
	c = Config{Port: 0, Security: "ssl"}
	v = apperr.Validation{}
	c.Validate(&v)
	got := fieldsOf(v.Err())
	for _, f := range []string{"host", "port", "security", "from_address"} {
		if got[f] == "" {
			t.Errorf("missing %s in %s", f, got)
		}
	}
}

func fieldsOf(err error) map[string]string {
	if e, ok := apperr.As(err); ok {
		return e.Fields
	}
	return nil
}

func TestSendAttachment(t *testing.T) {
	f := &fakeServer{t: t}
	cfg := f.start()
	m := msg()
	data := bytes.Repeat([]byte("%PDF-1.7 \x00\xff binary "), 40)
	m.Attachments = []Attachment{{Name: "torq-bmw-3er-2026-11-30.pdf", ContentType: "application/pdf", Data: data}}
	if err := Send(context.Background(), cfg, m); err != nil {
		t.Fatal(err)
	}
	got, err := mail.ReadMessage(strings.NewReader(f.got[0]))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, _ := mime.ParseMediaType(got.Header.Get("Content-Type"))
	if mt != "multipart/mixed" {
		t.Fatalf("content type %q", mt)
	}
	mr := multipart.NewReader(got.Body, params["boundary"])
	alt, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if at, _, _ := mime.ParseMediaType(alt.Header.Get("Content-Type")); at != "multipart/alternative" {
		t.Fatalf("first part %q", at)
	}
	att, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if att.FileName() != "torq-bmw-3er-2026-11-30.pdf" || att.Header.Get("Content-Type") != `application/pdf; name=torq-bmw-3er-2026-11-30.pdf` {
		t.Fatalf("attachment headers %v", att.Header)
	}
	raw, _ := io.ReadAll(att)
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\r\n") {
		if len(line) > 76 {
			t.Fatalf("base64 line of %d chars", len(line))
		}
	}
	dec, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(raw), "\r\n", ""))
	if err != nil || !bytes.Equal(dec, data) {
		t.Fatalf("attachment differs: %v", err)
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("extra part: %v", err)
	}
}
