package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/i18n"
	"github.com/app-torq/torq/internal/notify"
	"github.com/app-torq/torq/internal/pdf"
	"github.com/app-torq/torq/internal/reports"
	"github.com/app-torq/torq/internal/store"
)

// pdfLogo caches the logo prepared for PDFs (decoded and scaled down), keyed
// by the logo's update time, so it is converted once per upload (#62).
type pdfLogo struct {
	mu      sync.Mutex
	updated string
	img     *pdf.Image
}

// historyLogo returns the logo for history PDFs, or nil without a logo or
// for one the PDF can't show (SVG).
func (s *Server) historyLogo(ctx context.Context) (*pdf.Image, error) {
	q := store.New(s.DB.Reader)
	updated, err := q.GetInstanceLogoUpdatedAt(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := &s.pdfLogo
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.updated == updated {
		return c.img, nil
	}
	logo, err := q.GetInstanceLogo(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	img, err := pdf.NewImage(logo.Data)
	if err != nil {
		if !errors.Is(err, pdf.ErrUnsupportedImage) {
			s.Log.WarnContext(ctx, "logo unusable in PDF", "err", err)
		}
		img = nil
	}
	c.updated, c.img = updated, img
	return img, nil
}

// userLocale is the reader's language, formats, units and currency.
func userLocale(u auth.User) i18n.Locale {
	p := u.Prefs
	return i18n.Locale{Lang: p.Locale, DateFormat: p.DateFormat, NumberFormat: p.NumberFormat,
		CurrencyCode: p.CurrencyCode, CurrencySymbol: p.CurrencySymbol, Units: unitsOf(p.Formats)}
}

func unitsOf(f auth.Formats) i18n.Units {
	return i18n.Units{Volume: f.VolumeUnit, Torque: f.TorqueUnit, Pressure: f.PressureUnit,
		Displacement: f.DisplacementUnit, Power: f.PowerUnit, Length: f.LengthUnit}
}

// pdfInput adds branding to a history ready for the PDF.
func (s *Server) pdfInput(ctx context.Context, h reports.History, loc i18n.Locale, withContact bool) (reports.PDFInput, error) {
	settings, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return reports.PDFInput{}, err
	}
	logo, err := s.historyLogo(ctx)
	if err != nil {
		return reports.PDFInput{}, err
	}
	in := reports.PDFInput{History: h, Locale: loc, Brand: settings.BrandName, Logo: logo, Generated: s.Clock.Now()}
	if withContact {
		c := contactOf(settings)
		in.Contact = []string{c.Address, c.Phone, c.Email, c.Website}
	}
	return in, nil
}

// writePDF sends a rendered history as a download.
func writePDF(w http.ResponseWriter, r *http.Request, b []byte, name string) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.pdf"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// historyMailsPerHour limits the history PDFs one user mails themselves (#62).
const (
	historyMailsPerHour = 5
	historyMailWindow   = time.Hour
)

// emailHistory mails the current user the history PDF at their own confirmed
// address (#62, research D9).
func (s *Server) emailHistory(w http.ResponseWriter, r *http.Request) error {
	id, err := s.pathVehicle(r)
	if err != nil {
		return err
	}
	in := struct {
		IncludeCosts *bool `json:"include_costs"`
		IncludeNotes *bool `json:"include_notes"`
	}{}
	if r.ContentLength != 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	ctx := r.Context()
	u, err := store.New(s.DB.Reader).GetUser(ctx, currentUser(r).ID)
	if err != nil {
		return err
	}
	if err := s.notify.CheckHistoryMail(ctx, u); err != nil {
		return err
	}
	if ok, wait := s.historyMails.Allow("history-mail:" + strconv.FormatInt(u.ID, 10)); !ok {
		return throttledFor(wait)
	}
	h, err := s.userHistory(r, id, in.IncludeCosts == nil || *in.IncludeCosts, in.IncludeNotes == nil || *in.IncludeNotes)
	if err != nil {
		return err
	}
	b, err := s.renderUserHistory(r, h)
	if err != nil {
		return err
	}
	res, err := s.notify.SendHistory(ctx, u, notify.HistoryMail{
		Vehicle: strings.TrimSpace(h.Vehicle.Make + " " + h.Vehicle.Model), FileName: historyFileName(h, s.Clock.Today()) + ".pdf", PDF: b,
	})
	if err != nil {
		return err
	}
	writeEmailResult(w, res)
	return nil
}

// getSharedRecordPDF is the public record of a share link as a history PDF:
// what the link allows and never notes, repairs or attachments, in the
// garage's default formats (#62, research D11).
func (s *Server) getSharedRecordPDF(w http.ResponseWriter, r *http.Request) error {
	setShareHeaders(w.Header())
	key := "share:" + auth.ClientIP(r, s.Config.TrustedProxies)
	if wait := s.shareThrottle.RetryAfter(key); wait > 0 {
		return apperr.Throttled(int(math.Ceil(wait.Seconds())))
	}
	ctx := r.Context()
	sh, err := s.vehicles.ResolveShare(ctx, r.PathValue("token"))
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Status == http.StatusNotFound {
			s.shareThrottle.Fail(key)
		}
		return err
	}
	settings, err := store.New(s.DB.Reader).GetInstanceSettings(ctx)
	if err != nil {
		return err
	}
	defaults := auth.DefaultsFromStore(settings)
	lang := r.URL.Query().Get("lang")
	if lang != "en" && lang != "de" {
		lang = shareLang(r)
	}
	loc := i18n.Locale{Lang: lang, DateFormat: defaults.DateFormat, NumberFormat: defaults.NumberFormat,
		CurrencyCode: defaults.CurrencyCode, Units: unitsOf(defaults)}
	h, err := s.reports.History(ctx, sh.VehicleID, reports.ExportOptions{
		IncludeCosts: sh.IncludeCosts == 1, OmitRepairs: true, OmitAttachments: true, OmitAccessories: sh.IncludeAccessories != 1,
		OmitTyres: sh.IncludeTyres != 1, OmitServicePlan: true, Locale: loc,
	})
	if err != nil {
		return err
	}
	h = publicHistory(h, sh)
	// Contact details are for signed-in users, like on the public page.
	in, err := s.pdfInput(ctx, h, loc, false)
	if err != nil {
		return err
	}
	in.ShowServices, in.ShowVIN, in.ShowPlate = true, sh.IncludeVin == 1, sh.IncludeLicensePlate == 1
	b, err := reports.RenderPDF(in)
	if err != nil {
		return err
	}
	if err := s.vehicles.TouchShare(ctx, sh.VehicleID); err != nil {
		s.Log.WarnContext(ctx, "record share view", "err", err)
	}
	writePDF(w, r, b, historyFileName(h, s.Clock.Today()))
	return nil
}
