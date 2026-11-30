package notify

import (
	"context"
	"database/sql"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/mail"
	"github.com/app-torq/torq/internal/store"
)

// KindHistory is a vehicle history PDF a user mailed themselves (#62).
const KindHistory = "history"

// ErrAddressUnconfirmed is returned when a user without a confirmed address
// asks for mail only that address may receive.
var ErrAddressUnconfirmed = apperr.Conflict("email.address_unconfirmed", nil)

// HistoryMail is a history PDF to send to its reader.
type HistoryMail struct {
	Vehicle  string // make and model
	FileName string // with .pdf
	PDF      []byte
}

// CheckHistoryMail reports why u can't mail themselves a history, if they
// can't: email off or not set up, or no confirmed address.
func (s *Service) CheckHistoryMail(ctx context.Context, u store.User) error {
	row, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	if s.Demo || !s.emailReady(row) {
		return apperr.Conflict(mail.CodeNotConfigured, nil)
	}
	if !userEmailOf(u).Confirmed {
		return ErrAddressUnconfirmed
	}
	return nil
}

// SendHistory mails the PDF to u's own confirmed address right away, like
// the test email: one attempt, the result goes back to the user, and the
// email log keeps the text of the mail but never the PDF (research D9).
func (s *Service) SendHistory(ctx context.Context, u store.User, h HistoryMail) (EmailResult, error) {
	if err := s.CheckHistoryMail(ctx, u); err != nil {
		return EmailResult{}, err
	}
	row, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return EmailResult{}, err
	}
	cfg, _, err := s.mailConfig(row)
	if err != nil {
		return EmailResult{}, err
	}
	loc := userLocale(u)
	title := loc.T("email.history.subject", map[string]string{"vehicle": h.Vehicle})
	content := emailContent{
		Subject: subject(row.BrandName, title), Heading: title,
		Intro:  loc.T("email.history.intro", map[string]string{"vehicle": h.Vehicle}),
		Footer: loc.T("email.history.footer", nil), Account: true,
	}
	msg, err := s.render(content, row.BrandName, u.Email, loc)
	if err != nil {
		return EmailResult{}, err
	}
	logged := msg // the log gets the mail without its attachment
	msg.Attachments = []mail.Attachment{{Name: h.FileName, ContentType: "application/pdf", Data: h.PDF}}
	sendErr := s.sendMail(ctx, cfg, msg)
	q := store.New(s.DB.Writer)
	s.recordStatus(ctx, q, sendErr)
	now := clock.Timestamp(s.Clock.Now())
	params := store.InsertEmailDeliveryParams{
		UserID: sql.NullInt64{Int64: u.ID, Valid: true}, Address: u.Email, Kind: KindHistory,
		Subject: logged.Subject, TextBody: logged.Text, HtmlBody: logged.HTML, Status: "succeeded", AttemptCount: 1,
		CreatedAt: now, CompletedAt: sql.NullString{String: now, Valid: true},
	}
	res := EmailResult{OK: true}
	if sendErr != nil {
		me := mailError(sendErr)
		params.Status, params.LastError, params.LastDetail = "failed", me.Code, me.Detail
		res = EmailResult{Error: me.Code, Detail: me.Detail}
	}
	if _, err := q.InsertEmailDelivery(ctx, params); err != nil {
		return EmailResult{}, err
	}
	return res, nil
}
