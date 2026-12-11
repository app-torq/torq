package httpapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Vehicle photo on share links and in history PDFs (#153).

const photoMarker = "GPS-48.137N-11.575E-SECRET"

// exifPhoto is a JPEG with an APP1 Exif segment carrying photoMarker.
func exifPhoto(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			img.Set(x, y, color.RGBA{uint8(2 * x), uint8(3 * y), 120, 0xFF})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	payload := append([]byte("Exif\x00\x00"), photoMarker...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	raw := b.Bytes()
	out := append(append(append([]byte{}, raw[:2]...), append(seg, payload...)...), raw[2:]...)
	return out
}

// uploadAvatar sets the vehicle's photo.
func uploadAvatar(t *testing.T, e *env, c *client, vehicleID int64, name string, data []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	r := httptest.NewRequest(http.MethodPut, "/api/v1/vehicles/"+itoa(vehicleID)+"/avatar", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("X-Torq-Request", "1")
	r.AddCookie(c.cookie)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Fatalf("avatar %d %s", rec.Code, rec.Body)
	}
}

// publicPhoto opens the photo of a share link like a visitor.
func publicPhoto(e *env, ip, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shared/"+token+"/photo", nil)
	r.RemoteAddr = ip + ":1234"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, r)
	if err := contract(e.t).checkResponse(http.MethodGet, r.URL.Path, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Bytes()); err != nil {
		e.t.Errorf("shared photo does not match openapi.yaml: %v", err)
	}
	return rec
}

func sharedPhotoURLOf(t *testing.T, e *env, token string) *string {
	t.Helper()
	rec := publicGet(e, "198.51.100.7", token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("record %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Vehicle struct {
			PhotoURL *string `json:"photo_url"`
		} `json:"vehicle"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got.Vehicle.PhotoURL
}

func TestSharedPhoto(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	id := sharedVehicle(t, e, c)
	path := "/vehicles/" + itoa(id) + "/share"
	var got shareResp
	c.call(http.MethodPut, path, map[string]any{}, http.StatusCreated, &got)
	token := got.Share.Token
	const ip = "198.51.100.20"

	// Off, and on without a photo: no URL, 404.
	if u := sharedPhotoURLOf(t, e, token); u != nil {
		t.Errorf("photo_url %q while off", *u)
	}
	if rec := publicPhoto(e, ip, token); rec.Code != http.StatusNotFound {
		t.Errorf("off: %d", rec.Code)
	}
	c.call(http.MethodPut, path, map[string]any{"include_photo": true}, http.StatusOK, &got)
	if u := sharedPhotoURLOf(t, e, token); u != nil {
		t.Errorf("photo_url %q without a photo", *u)
	}
	if rec := publicPhoto(e, ip, token); rec.Code != http.StatusNotFound {
		t.Errorf("no photo: %d", rec.Code)
	}

	// With a photo: served re-encoded, without its EXIF data.
	uploadAvatar(t, e, c, id, "car.jpg", exifPhoto(t))
	u := sharedPhotoURLOf(t, e, token)
	if u == nil || *u != "/api/v1/shared/"+token+"/photo" {
		t.Fatalf("photo_url %v", u)
	}
	rec := publicPhoto(e, ip, token)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("photo %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	h := rec.Header()
	if h.Get("Cache-Control") != "no-store" || h.Get("X-Robots-Tag") == "" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(photoMarker)) || bytes.Contains(rec.Body.Bytes(), []byte("Exif\x00")) {
		t.Error("photo keeps its EXIF data")
	}
	if img, err := jpeg.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil || img.Bounds().Dx() != 120 {
		t.Errorf("not the photo: %v", err)
	}
	// The link's PDF shows it, without the EXIF data either.
	pdfRec := publicPDF(e, ip, token, "", "")
	pdfText(t, pdfRec)
	if !bytes.Contains(pdfRec.Body.Bytes(), []byte("/Subtype /Image")) || bytes.Contains(pdfRec.Body.Bytes(), []byte(photoMarker)) {
		t.Error("public PDF without the clean photo")
	}

	// A photo that can't be decoded (HEIC) counts as none.
	uploadAvatar(t, e, c, id, "car.heic", append([]byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'}, make([]byte, 64)...))
	if u := sharedPhotoURLOf(t, e, token); u != nil {
		t.Errorf("photo_url %q for HEIC", *u)
	}
	if rec := publicPhoto(e, ip, token); rec.Code != http.StatusNotFound {
		t.Errorf("HEIC: %d", rec.Code)
	}

	// Off again: gone. None of these misses counted against the address.
	uploadAvatar(t, e, c, id, "car.jpg", exifPhoto(t))
	c.call(http.MethodPut, path, map[string]any{"include_photo": false}, http.StatusOK, &got)
	for range 12 {
		if rec := publicPhoto(e, ip, token); rec.Code != http.StatusNotFound {
			t.Fatalf("off again: %d", rec.Code)
		}
	}
	if rec := publicGet(e, ip, token, ""); rec.Code != http.StatusOK {
		t.Errorf("valid link throttled: %d", rec.Code)
	}

	// An unknown token is a counted miss like the record's.
	// Change the first character to one the token doesn't start with, so the
	// guess is never the real token.
	unknown := "x" + token[1:]
	if token[0] == 'x' {
		unknown = "y" + token[1:]
	}
	var last *httptest.ResponseRecorder
	for range 12 {
		last = publicPhoto(e, "198.51.100.21", unknown)
	}
	if last.Code != http.StatusTooManyRequests || !strings.Contains(last.Body.String(), "auth.throttled") {
		t.Errorf("guessing not throttled: %d", last.Code)
	}
}

func TestHistoryPDFPhoto(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	v := createVehicle(t, c, 1)
	path := "/vehicles/" + itoa(v.ID) + "/history?format=pdf"
	uploadAvatar(t, e, c, v.ID, "car.jpg", exifPhoto(t))

	without := c.do(http.MethodGet, path, nil)
	pdfText(t, without)
	if bytes.Contains(without.Body.Bytes(), []byte("/Subtype /Image")) {
		t.Error("photo without include_photo")
	}
	with := c.do(http.MethodGet, path+"&include_photo=1", nil)
	pdfText(t, with)
	if !bytes.Contains(with.Body.Bytes(), []byte("/Subtype /Image")) || bytes.Contains(with.Body.Bytes(), []byte(photoMarker)) {
		t.Error("PDF without the clean photo")
	}
	if code := c.errorCode(http.MethodGet, path+"&include_photo=maybe", nil, http.StatusBadRequest); code != "request.malformed" {
		t.Errorf("bad include_photo: %s", code)
	}
	// JSON ignores the option.
	c.call(http.MethodGet, "/vehicles/"+itoa(v.ID)+"/history?include_photo=true", nil, http.StatusOK, nil)
}

func TestEmailHistoryPhoto(t *testing.T) {
	_, _, hanna, box, vehicle := historyMailUser(t)
	hanna.call(http.MethodPost, "/vehicles/"+itoa(vehicle)+"/history/email", map[string]any{"include_photo": true}, http.StatusOK, nil)
	if sent := box.to("hanna@example.test"); len(sent) != 1 || len(sent[0].Attachments) != 1 {
		t.Fatalf("sent %d mails", len(sent))
	}
}
