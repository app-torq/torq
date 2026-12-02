package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/app-torq/torq/internal/auth"
	"github.com/app-torq/torq/internal/mail"
	"github.com/app-torq/torq/internal/pdf"
)

// pdfText returns the text of a PDF response, failing unless it is one.
func pdfText(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("PDF: %d %s %.200s", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
	text, err := pdf.ExtractText(rec.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestHistoryPDF(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	path := "/vehicles/" + itoa(a.vehicle) + "/history?format=pdf"
	rec := adm.do(http.MethodGet, path, nil)
	text := pdfText(t, rec)
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="torq-alpha-alpha-model-`+e.srv.Clock.Today()+`.pdf"` {
		t.Errorf("Content-Disposition %q", cd)
	}
	for _, want := range []string{"Alpha Alpha model", "Alpha-PLATE", "AVWZZZ1KZAW123456", "Alpha notes", "Alpha brand", "€432.19", "Page 1 of 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF lacks %q:\n%s", want, text)
		}
	}
	// Options leave costs and notes out.
	text = pdfText(t, adm.do(http.MethodGet, path+"&include_costs=false&include_notes=0", nil))
	if strings.Contains(text, "432.19") || strings.Contains(text, "Alpha notes") {
		t.Error("costs or notes despite the options")
	}
	if code := adm.errorCode(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=docx", nil, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("unknown format: %s", code)
	}

	// A bearer-token client (the app) gets the same document.
	tok := e.tokenLogin("marek", testPassword, "iPhone")
	if !strings.Contains(pdfText(t, tok.do(http.MethodGet, path, nil)), "AVWZZZ1KZAW123456") {
		t.Error("token client")
	}

	// Without the export permission: forbidden; a vehicle out of reach: not found.
	noExport := roleUser(t, e, adm, "NoExport", without(auth.PermHistoryExport))
	if code := noExport.errorCode(http.MethodGet, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("no export permission: %s", code)
	}
	if code := e.client().errorCode(http.MethodGet, path, nil, http.StatusUnauthorized); code != "auth.unauthenticated" {
		t.Errorf("anonymous: %s", code)
	}
}

// TestHistoryPDFHidesWhatTheRoleHides is SC-004: even when asked for costs
// and notes, the PDF holds nothing the reader's role doesn't see.
func TestHistoryPDFHidesWhatTheRoleHides(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	c := roleUser(t, e, adm, "Helper", without(auth.PermCostsView, auth.PermNotesView, auth.PermAttachmentsView, auth.PermVehicleIDsView,
		auth.PermRepairsView))
	text := pdfText(t, c.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=pdf&include_costs=true&include_notes=true", nil))
	for _, m := range []string{"43219", "432.19", "777.13", "Alpha notes", "Alpha procedure", "Alpha.pdf", "Alpha-PLATE", "AVWZZZ1KZAW123456",
		"VIN", "License plate", "Completed repairs", "Alpha project"} {
		if strings.Contains(text, m) {
			t.Errorf("PDF shows %q", m)
		}
	}
	if !strings.Contains(text, "Alpha brand") {
		t.Error("service entries missing")
	}
}

func TestHistoryPDFInReaderUnits(t *testing.T) {
	e, adm, _, _, _, a, _ := accessUsers(t)
	_ = e
	adm.call(http.MethodPatch, "/me/preferences", map[string]any{"locale": "de", "number_format": "comma", "date_format": "DD.MM.YYYY",
		"currency_code": "USD"}, http.StatusOK, nil)
	text := pdfText(t, adm.do(http.MethodGet, "/vehicles/"+itoa(a.vehicle)+"/history?format=pdf", nil))
	for _, want := range []string{"FAHRZEUGHISTORIE", "Erstellt am", "01.10.2026", "1.000 km", "432,19\u00a0$", "Seite 1 von 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF lacks %q:\n%s", want, text)
		}
	}
}

// historyMailUser is a member with a confirmed address (set by the admin)
// and email set up.
func historyMailUser(t *testing.T) (*env, *client, *client, *mailbox, int64) {
	t.Helper()
	e, adm, _, _, _, a, _ := accessUsers(t)
	box := withMailbox(e)
	adm.call(http.MethodPut, "/settings/email", smtpSettings, http.StatusOK, nil)
	adm.call(http.MethodPost, "/users", map[string]any{"username": "hanna", "display_name": "Hanna", "password": testPassword,
		"role": "member", "email": "hanna@example.test"}, http.StatusCreated, nil)
	return e, adm, e.login("hanna", testPassword), box, a.vehicle
}

func TestEmailHistory(t *testing.T) {
	e, _, hanna, box, vehicle := historyMailUser(t)
	path := "/vehicles/" + itoa(vehicle) + "/history/email"
	var got struct {
		Result emailResultJSON `json:"result"`
	}
	hanna.call(http.MethodPost, path, map[string]any{"include_costs": false}, http.StatusOK, &got)
	if !got.Result.OK {
		t.Fatalf("result %+v", got.Result)
	}
	sent := box.to("hanna@example.test")
	if len(sent) != 1 || len(sent[0].Attachments) != 1 {
		t.Fatalf("sent %d mails", len(sent))
	}
	att := sent[0].Attachments[0]
	if att.ContentType != "application/pdf" || !strings.HasPrefix(att.Name, "torq-alpha-alpha-model-") || !strings.Contains(sent[0].Subject, "Alpha Alpha model") {
		t.Errorf("mail %q %q %q", sent[0].Subject, att.Name, att.ContentType)
	}
	text, err := pdf.ExtractText(att.Data)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "432.19") || !strings.Contains(text, "Alpha notes") {
		t.Error("options not applied to the mailed PDF")
	}
	// The log keeps the mail, never the PDF.
	var kind, body string
	if err := e.srv.DB.Reader.QueryRow(`SELECT kind, text_body || html_body FROM email_deliveries WHERE address = 'hanna@example.test'`).Scan(&kind, &body); err != nil {
		t.Fatal(err)
	}
	if kind != "history" || strings.Contains(body, "%PDF") || len(body) > 20000 {
		t.Errorf("delivery %q, %d bytes", kind, len(body))
	}

	// Five per hour; the sixth is refused.
	for range 4 {
		hanna.call(http.MethodPost, path, nil, http.StatusOK, nil)
	}
	if code := hanna.errorCode(http.MethodPost, path, nil, http.StatusTooManyRequests); code != "auth.throttled" {
		t.Errorf("sixth mail: %s", code)
	}

	// A failing mail server is reported, and logged as failed.
	e.srv.historyMails = auth.NewRateLimit(e.srv.Clock.Now, historyMailsPerHour, time.Hour)
	box.fail = &mail.Error{Code: mail.CodeUnreachable, Detail: "connection refused"}
	hanna.call(http.MethodPost, path, nil, http.StatusOK, &got)
	if got.Result.OK || got.Result.Error == nil || *got.Result.Error != mail.CodeUnreachable {
		t.Errorf("failed send %+v", got.Result)
	}
}

func TestEmailHistoryNeedsConfirmedAddressAndEmail(t *testing.T) {
	e, adm, hanna, _, vehicle := historyMailUser(t)
	path := "/vehicles/" + itoa(vehicle) + "/history/email"
	// An address the user typed themselves isn't confirmed yet.
	hanna.call(http.MethodPut, "/me/email", map[string]any{"email": "hanna@new.test"}, http.StatusOK, nil)
	if code := hanna.errorCode(http.MethodPost, path, nil, http.StatusConflict); code != "email.address_unconfirmed" {
		t.Errorf("unconfirmed: %s", code)
	}
	// The admin has no address at all.
	if code := adm.errorCode(http.MethodPost, path, nil, http.StatusConflict); code != "email.address_unconfirmed" {
		t.Errorf("no address: %s", code)
	}
	off := map[string]any{}
	for k, v := range smtpSettings {
		off[k] = v
	}
	off["enabled"], off["password"] = false, ""
	adm.call(http.MethodPut, "/settings/email", off, http.StatusOK, nil)
	if code := hanna.errorCode(http.MethodPost, path, nil, http.StatusConflict); code != "email.not_configured" {
		t.Errorf("email off: %s", code)
	}
	noExport := roleUser(t, e, adm, "NoExport", without(auth.PermHistoryExport))
	if code := noExport.errorCode(http.MethodPost, path, nil, http.StatusForbidden); code != "auth.forbidden" {
		t.Errorf("no export permission: %s", code)
	}
}

func TestEmailHistoryDemoLocked(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	var v struct {
		Vehicle struct {
			ID int64 `json:"id"`
		} `json:"vehicle"`
	}
	c.call(http.MethodPost, "/vehicles", map[string]any{"make": "Fiat", "model": "Panda", "current_odometer_km": 1000}, http.StatusCreated, &v)
	e.srv.Config.DemoMode = true
	if code := c.errorCode(http.MethodPost, "/vehicles/"+itoa(v.Vehicle.ID)+"/history/email", nil, http.StatusForbidden); code != "demo.email_locked" {
		t.Errorf("demo: %s", code)
	}
	pdfText(t, c.do(http.MethodGet, "/vehicles/"+itoa(v.Vehicle.ID)+"/history?format=pdf", nil))
}

func publicPDF(e *env, ip, token, query, lang string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shared/"+token+"/pdf"+query, nil)
	r.RemoteAddr = ip + ":1234"
	if lang != "" {
		r.Header.Set("Accept-Language", lang)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if err := contract(e.t).checkResponse(http.MethodGet, r.URL.Path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		e.t.Errorf("shared PDF does not match openapi.yaml: %v", err)
	}
	return rec
}

func TestSharedRecordPDF(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	path := "/vehicles/" + itoa(id) + "/share"
	var got shareResp
	c.call(http.MethodPut, path, map[string]any{}, http.StatusCreated, &got)
	token := got.Share.Token

	rec := publicPDF(e, "198.51.100.1", token, "", "")
	text := pdfText(t, rec)
	if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Robots-Tag") == "" {
		t.Errorf("headers %v", rec.Header())
	}
	if !strings.Contains(text, "Mercedes-Benz C 220 CDI") || !strings.Contains(text, "Mobil 1") || !strings.Contains(text, "VEHICLE HISTORY REPORT") {
		t.Errorf("record missing:\n%s", text)
	}
	for _, hidden := range []string{"HH-SC 4711", "WDB2030161A987654", "Klaus", "0170", "87.65", "invoice", "Secret repair", "Completed repairs", "VIN", "License plate"} {
		if strings.Contains(text, hidden) {
			t.Errorf("public PDF shows %q", hidden)
		}
	}
	// The link's options and the page's language.
	c.call(http.MethodPut, path, map[string]any{"include_costs": true, "include_vin": true}, http.StatusOK, &got)
	text = pdfText(t, publicPDF(e, "198.51.100.1", token, "?lang=de", "en-US"))
	for _, want := range []string{"FAHRZEUGHISTORIE", "WDB2030161A987654", "€87.65"} {
		if !strings.Contains(text, want) {
			t.Errorf("lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "HH-SC 4711") || strings.Contains(text, "Klaus") {
		t.Error("plate or notes with costs and VIN on")
	}
	// Revoked: 404, counted against the address like the record itself.
	c.call(http.MethodDelete, path, nil, http.StatusNoContent, nil)
	if rec := publicPDF(e, "198.51.100.1", token, "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("revoked %d", rec.Code)
	}
	var last *httptest.ResponseRecorder
	for range 12 {
		last = publicPDF(e, "198.51.100.9", "x"+token[1:], "", "")
	}
	if last.Code != http.StatusTooManyRequests {
		t.Errorf("guessing not throttled: %d", last.Code)
	}
}

// TestSharedRecordPDFHidesWhatThePageHides: the public PDF shows no more than
// the public page: no accessory supplier, purchase date, costs or notes, and
// no instance contact details, whatever the link's options.
func TestSharedRecordPDFHidesWhatThePageHides(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	c.call(http.MethodPatch, "/settings/instance", map[string]any{"branding": map[string]string{
		"name": "Garage Nord", "address": "Secret Alley 42", "phone": "+49 000 111222",
		"email": "private-contact@garage.test", "website": "internal.garage.test",
	}}, http.StatusOK, nil)
	c.call(http.MethodPost, "/vehicles/"+itoa(id)+"/accessories", map[string]any{
		"name": "Tow bar", "manufacturer": "Westfalia", "supplier": "SecretSupplierAutohaus", "purchased_on": "2026-03-01",
		"installed_on": "2026-03-15", "installed_odometer_km": 84000, "part_cost_cents": 45000,
		"installation_cost_cents": 20000, "notes": "SecretAccessoryNote",
		"removed_on": "2026-09-01", "removed_odometer_km": 91000, "refund_cents": 33300,
	}, http.StatusCreated, nil)
	path := "/vehicles/" + itoa(id) + "/share"
	var got shareResp
	c.call(http.MethodPut, path, map[string]any{"include_accessories": true}, http.StatusCreated, &got)
	hidden := []string{"SecretSupplierAutohaus", "SecretAccessoryNote", "450.00", "200.00", "650.00", "333.00",
		"Secret Alley", "111222", "private-contact", "internal.garage.test"}
	for _, costs := range []bool{false, true} {
		c.call(http.MethodPut, path, map[string]any{"include_accessories": true, "include_costs": costs}, http.StatusOK, &got)
		text := pdfText(t, publicPDF(e, "198.51.100.1", got.Share.Token, "", ""))
		if !strings.Contains(text, "Tow bar") || !strings.Contains(text, "Removed") || !strings.Contains(text, "91,000") {
			t.Fatalf("accessory or its removal missing (costs %v):\n%s", costs, text)
		}
		for _, h := range hidden {
			if strings.Contains(text, h) {
				t.Errorf("public PDF (costs %v) shows %q", costs, h)
			}
		}
	}
	// Signed in, the history PDF keeps the contact details.
	rec := c.do(http.MethodGet, "/vehicles/"+itoa(id)+"/history?format=pdf", nil)
	if text := pdfText(t, rec); !strings.Contains(text, "Secret Alley 42") {
		t.Errorf("signed-in PDF lacks the contact details:\n%s", text)
	}
}
