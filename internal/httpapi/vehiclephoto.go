package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sync"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/attachments"
	"github.com/app-torq/torq/internal/pdf"
	"github.com/app-torq/torq/internal/store"
)

// Vehicle photos on share links and in history PDFs (#153). The avatar is
// never handed out as uploaded: it is decoded and re-encoded, so EXIF data
// such as the GPS position can't leak.

// maxPhotoSide is the longest side of a cleaned vehicle photo, in pixels.
const maxPhotoSide = 1600

// maxCachedPhotos bounds photoCache; it is emptied when full.
const maxCachedPhotos = 32

// photoCache holds cleaned avatars by storage key, which is random for every
// upload, so an entry never goes stale. (Not by ID: a replaced avatar's new
// row can get the old row's ID back.) nil data means it can't be shown.
type photoCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

// vehiclePhoto returns the vehicle's avatar as a metadata-free JPEG, or false
// without an avatar or for one that can't be decoded (HEIC).
func (s *Server) vehiclePhoto(ctx context.Context, vehicleID int64) ([]byte, bool, error) {
	a, err := store.New(s.DB.Reader).GetVehicleAvatar(ctx, nid(vehicleID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	c := &s.photos
	c.mu.Lock()
	data, ok := c.m[a.StorageKey]
	c.mu.Unlock()
	if ok {
		return data, data != nil, nil
	}
	data, err = s.cleanAvatar(ctx, a.ID)
	if err != nil {
		return nil, false, err
	}
	c.mu.Lock()
	if c.m == nil || len(c.m) >= maxCachedPhotos {
		c.m = map[string][]byte{}
	}
	c.m[a.StorageKey] = data
	c.mu.Unlock()
	return data, data != nil, nil
}

// cleanAvatar reads and re-encodes one avatar; nil without error when it
// can't be shown.
func (s *Server) cleanAvatar(ctx context.Context, id int64) ([]byte, error) {
	_, f, err := s.files.Open(ctx, id)
	if e, ok := apperr.As(err); ok && e.Status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	limit := s.files.MaxBytes
	if limit <= 0 {
		limit = 64 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		s.Log.WarnContext(ctx, "vehicle photo too large", "attachment", id)
		return nil, nil
	}
	data, err := attachments.CleanPhoto(raw, maxPhotoSide)
	if err != nil {
		if !errors.Is(err, attachments.ErrUnsupportedPhoto) {
			s.Log.WarnContext(ctx, "vehicle photo unusable", "attachment", id, "err", err)
		}
		return nil, nil
	}
	return data, nil
}

// pdfPhoto is the vehicle photo prepared for a history PDF, or nil.
func (s *Server) pdfPhoto(ctx context.Context, vehicleID int64) (*pdf.Image, error) {
	data, ok, err := s.vehiclePhoto(ctx, vehicleID)
	if err != nil || !ok {
		return nil, err
	}
	img, err := pdf.NewPhoto(data)
	if err != nil {
		s.Log.WarnContext(ctx, "vehicle photo unusable in PDF", "err", err)
		return nil, nil
	}
	return img, nil
}

// sharedPhotoURL is where the public page loads the photo of a link.
func sharedPhotoURL(token string) string {
	return "/api/v1/shared/" + url.PathEscape(token) + "/photo"
}

// getSharedPhoto serves the vehicle photo of a link that includes it. A valid
// link without a photo is a plain 404 that doesn't count as a failed attempt.
func (s *Server) getSharedPhoto(w http.ResponseWriter, r *http.Request) error {
	sh, err := s.resolveSharedLink(w, r)
	if err != nil {
		return err
	}
	if sh.IncludePhoto != 1 {
		return apperr.NotFound()
	}
	data, ok, err := s.vehiclePhoto(r.Context(), sh.VehicleID)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound()
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
	return nil
}
