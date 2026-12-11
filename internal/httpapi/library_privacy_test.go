package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

// TestLibraryStaysPrivate (#170): a vehicle's reference library documents
// never leave the signed-in area: neither the public share link (JSON and
// PDF, with everything included) nor the vehicle history export (JSON, CSV
// and PDF) mention their title, note, file name, page text, captions or
// bookmarks.
func TestLibraryStaysPrivate(t *testing.T) {
	const marker = "Qxlibmarker7731"
	e := newEnv(t)
	adm := e.admin()
	id := sharedVehicle(t, e, adm)

	doc := adm.createLibraryDocument(marker+".pdf", map[string]string{
		"vehicle_id": itoa(id), "title": marker + " workshop manual", "note": marker + " note",
	})
	e.indexLibrary("Cylinder head bolts " + marker + " 90 Nm")
	base := "/library/documents/" + itoa(doc.ID)
	adm.call(http.MethodPut, base+"/pages/1/caption", map[string]any{"caption": marker + " caption"}, http.StatusOK, nil)
	adm.call(http.MethodPost, base+"/bookmarks", map[string]any{"page": 1, "label": marker + " bookmark"}, http.StatusCreated, nil)
	// The document is there and found for the signed-in owner.
	var found struct {
		Items []librarySearchHitJSON `json:"items"`
	}
	adm.call(http.MethodGet, "/library/search?q="+marker, nil, http.StatusOK, &found)
	if len(found.Items) == 0 {
		t.Fatal("marker not indexed")
	}

	check := func(where, body string) {
		t.Helper()
		// The vehicle itself is there, so the body was read as text; raw PDF
		// bytes are only searched in case they hold uncompressed text.
		if !strings.Contains(where, "bytes") && !strings.Contains(body, "C 220 CDI") {
			t.Errorf("%s doesn't show the vehicle; text extraction failed?", where)
		}
		if strings.Contains(strings.ToLower(body), strings.ToLower(marker)) {
			t.Errorf("%s contains the library marker", where)
		}
	}

	var sh shareResp
	adm.call(http.MethodPut, "/vehicles/"+itoa(id)+"/share", map[string]any{
		"include_costs": true, "include_vin": true, "include_license_plate": true, "include_accessories": true,
		"include_tyres": true, "include_repairs": true, "include_repair_diagnosis": true, "include_photo": true,
	}, http.StatusCreated, &sh)
	rec := publicGet(e, "198.51.100.20", sh.Share.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("shared record: %d %s", rec.Code, rec.Body)
	}
	check("shared record", rec.Body.String())
	for _, lang := range []string{"", "?lang=de"} {
		pdf := publicPDF(e, "198.51.100.20", sh.Share.Token, lang, "")
		check("shared PDF"+lang, pdfText(t, pdf))
		check("shared PDF bytes"+lang, pdf.Body.String())
	}

	history := "/vehicles/" + itoa(id) + "/history?include_costs=true&include_notes=true&include_photo=true&download=0"
	for _, format := range []string{"json", "csv"} {
		rec := adm.do(http.MethodGet, history+"&format="+format, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("history %s: %d %s", format, rec.Code, rec.Body)
		}
		check("history "+format, rec.Body.String())
	}
	pdf := adm.do(http.MethodGet, history+"&format=pdf", nil)
	check("history PDF", pdfText(t, pdf))
	check("history PDF bytes", pdf.Body.String())
}
