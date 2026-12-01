package notify

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/mail"
	"github.com/app-torq/torq/internal/store"
	"github.com/app-torq/torq/internal/testutil"
)

func TestAccountMailKeepsTokenOutOfLog(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-11-29")
	n := New(d, clk, "https://torq.example.test", "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.SMTPEnv = &mail.Config{Host: "smtp.example.test", Port: 25, Security: "none", FromAddress: "torq@example.test"}
	var sent []mail.Message
	n.SendMail = func(_ context.Context, _ mail.Config, m mail.Message) error {
		sent = append(sent, m)
		return nil
	}
	tokens := &auth.AccountTokens{DB: d, Clock: clk}
	users := &auth.Users{DB: d, Clock: clk}
	u, err := users.Setup(ctx, auth.NewUser{Username: "anna", DisplayName: "Anna", Password: "long-enough-pw", Locale: "de"}, auth.Formats{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET email = 'anna@example.test', email_confirmed_at = 'x' WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	// Email is switched off: nothing can be sent.
	if err := n.SendPasswordReset(ctx, tokens, u.ID); err != ErrResetUnavailable {
		t.Fatalf("want unavailable, got %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE instance_settings SET email_enabled = 1`); err != nil {
		t.Fatal(err)
	}

	if err := n.SendPasswordReset(ctx, tokens, u.ID); err != nil {
		t.Fatal(err)
	}
	var text, html string
	if err := d.Reader.QueryRowContext(ctx, `SELECT text_body, html_body FROM email_deliveries WHERE kind = 'password_reset'`).Scan(&text, &html); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "https://torq.example.test/reset-password#"+tokenPlaceholder) || !strings.Contains(html, tokenPlaceholder) {
		t.Fatalf("stored body without placeholder:\n%s", text)
	}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || strings.Contains(sent[0].Text, tokenPlaceholder) || !strings.Contains(sent[0].Subject, "Passwort") {
		t.Fatalf("sent %+v", sent)
	}
	token := sent[0].Text[strings.Index(sent[0].Text, "#")+1:]
	token = strings.Fields(token)[0]
	if _, err := users.ResetWithToken(ctx, tokens, token, "another-long-pw"); err != nil {
		t.Fatalf("link from the mail: %v", err)
	}
	var stored int
	if err := d.Reader.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_deliveries WHERE text_body LIKE ? OR html_body LIKE ?`, "%"+token+"%", "%"+token+"%").Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("token stored in %d deliveries (%v)", stored, err)
	}

	// A restart loses the token: the mail fails as expired, without sending.
	if err := n.SendPasswordReset(ctx, tokens, u.ID); err != nil {
		t.Fatal(err)
	}
	n.links = linkStore{}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	var status, lastErr string
	if err := d.Reader.QueryRowContext(ctx, `SELECT status, last_error FROM email_deliveries WHERE kind = 'password_reset' ORDER BY id DESC LIMIT 1`).Scan(&status, &lastErr); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || lastErr != mail.CodeLinkExpired || len(sent) != 1 {
		t.Fatalf("after restart: %s %s, %d sent", status, lastErr, len(sent))
	}

	// A temporary failure is retried with the token while it is valid.
	if err := n.SendPasswordReset(ctx, tokens, u.ID); err != nil {
		t.Fatal(err)
	}
	fail := true
	n.SendMail = func(_ context.Context, _ mail.Config, m mail.Message) error {
		if fail {
			return &mail.Error{Code: mail.CodeTemporary}
		}
		sent = append(sent, m)
		return nil
	}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	fail = false
	clk.Advance(2 * time.Minute)
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || strings.Contains(sent[1].Text, tokenPlaceholder) {
		t.Fatalf("retry: %d sent", len(sent))
	}

	// Notices go to confirmed addresses without a link.
	if err := n.NotifyPasswordChanged(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 3 || !strings.Contains(sent[2].Subject, "Passwort wurde geändert") || strings.Contains(sent[2].Text, "https://") {
		t.Fatalf("notice %+v", sent[len(sent)-1])
	}
}

func TestInvitationMail(t *testing.T) {
	ctx := context.Background()
	d := testutil.NewDB(t)
	clk := testutil.FixedClock(t, "2026-11-29")
	n := New(d, clk, "https://torq.example.test", "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.SMTPEnv = &mail.Config{Host: "smtp.example.test", Port: 25, Security: "none", FromAddress: "torq@example.test"}
	var sent []mail.Message
	n.SendMail = func(_ context.Context, _ mail.Config, m mail.Message) error {
		sent = append(sent, m)
		return nil
	}
	tokens := &auth.AccountTokens{DB: d, Clock: clk}
	users := &auth.Users{DB: d, Clock: clk}
	admin, err := users.Setup(ctx, auth.NewUser{Username: "anna", DisplayName: "Anna Admin", Password: "long-enough-pw", Locale: "en"}, auth.Formats{})
	if err != nil {
		t.Fatal(err)
	}
	q := store.New(d.Writer)
	invited, err := users.Invite(ctx, q, auth.NewInvitation{Email: "ben@example.test", Locale: "de", InvitedBy: admin.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Email off: no invitation.
	if err := n.SendInvitation(ctx, q, tokens, invited.ID); err != ErrInvitationsUnavailable {
		t.Fatalf("want unavailable, got %v", err)
	}
	if _, err := d.Writer.ExecContext(ctx, `UPDATE instance_settings SET email_enabled = 1, brand_name = 'Werkstatt'`); err != nil {
		t.Fatal(err)
	}
	if err := n.SendInvitation(ctx, q, tokens, invited.ID); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := d.Reader.QueryRowContext(ctx, `SELECT text_body FROM email_deliveries WHERE kind = 'invitation'`).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "https://torq.example.test/accept-invitation#"+tokenPlaceholder) {
		t.Fatalf("stored body without placeholder:\n%s", text)
	}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 1 || !strings.Contains(sent[0].Subject, "Einladung zu Werkstatt") || !strings.Contains(sent[0].Text, "Anna Admin") {
		t.Fatalf("sent %+v", sent)
	}
	token := strings.Fields(sent[0].Text[strings.Index(sent[0].Text, "#")+1:])[0]
	if _, err := users.PeekInvitation(ctx, tokens, token); err != nil {
		t.Fatalf("link from the mail: %v", err)
	}

	// The inviter is gone: the mail names the instance instead.
	if _, err := d.Writer.ExecContext(ctx, `UPDATE users SET invited_by = NULL WHERE id = ?`, invited.ID); err != nil {
		t.Fatal(err)
	}
	if err := n.SendInvitation(ctx, q, tokens, invited.ID); err != nil {
		t.Fatal(err)
	}
	if err := n.ProcessDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || strings.Contains(sent[1].Text, "Anna Admin") || !strings.Contains(sent[1].Text, "Werkstatt hat dich") {
		t.Fatalf("fallback inviter: %s", sent[1].Text)
	}
}

func TestSubjectHasNoLineBreaks(t *testing.T) {
	if got := subject("Garage\r\nBcc: x@evil.test", "Oil\nchange"); strings.ContainsAny(got, "\r\n") || got != "[Garage  Bcc: x@evil.test] Oil change" {
		t.Fatalf("subject %q", got)
	}
}
