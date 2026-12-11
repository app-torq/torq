package library

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/app-torq/torq/internal/apperr"
	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/store"
)

// Field limits of page captions and bookmarks (data-model.md).
const (
	maxCaption = 500
	maxLabel   = 200
)

// SetCaption sets the caption of a page of doc; an empty caption clears it.
// The full-text index follows through the table's triggers, so the caption
// is searchable at once. Before the document has been indexed there are no
// pages to caption (409 library.not_indexed); pages beyond its page count
// are not found.
func (s *Service) SetCaption(ctx context.Context, doc store.LibraryDocument, page int64, caption string) (store.LibraryPage, error) {
	caption = strings.TrimSpace(caption)
	var v apperr.Validation
	v.Check(utf8.RuneCountInString(caption) > maxCaption, "caption", "validation.length")
	if err := v.Err(); err != nil {
		return store.LibraryPage{}, err
	}
	if doc.PageCount == 0 {
		return store.LibraryPage{}, apperr.Conflict("library.not_indexed", nil)
	}
	if page < 1 || page > doc.PageCount {
		return store.LibraryPage{}, apperr.NotFound()
	}
	p, err := store.New(s.DB.Writer).SetLibraryPageCaption(ctx, store.SetLibraryPageCaptionParams{
		Caption: caption, DocumentID: doc.ID, Page: page,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.LibraryPage{}, apperr.NotFound()
	}
	return p, err
}

// Bookmarks returns the bookmarks of a document by page.
func (s *Service) Bookmarks(ctx context.Context, documentID int64) ([]store.LibraryBookmark, error) {
	return store.New(s.DB.Reader).ListLibraryBookmarks(ctx, documentID)
}

// Bookmark returns a bookmark.
func (s *Service) Bookmark(ctx context.Context, id int64) (store.LibraryBookmark, error) {
	b, err := store.New(s.DB.Reader).GetLibraryBookmark(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.LibraryBookmark{}, apperr.NotFound()
	}
	return b, err
}

// validateBookmark checks a bookmark's page against doc (only once the
// document has been indexed and its page count is known) and its label.
func validateBookmark(doc store.LibraryDocument, page int64, label string) error {
	var v apperr.Validation
	v.Check(page < 1 || (doc.PageCount > 0 && page > doc.PageCount), "page", "validation.range")
	v.Check(utf8.RuneCountInString(label) > maxLabel, "label", "validation.length")
	return v.Err()
}

// CreateBookmark adds a bookmark to a page of doc.
func (s *Service) CreateBookmark(ctx context.Context, doc store.LibraryDocument, page int64, label string, createdBy int64) (store.LibraryBookmark, error) {
	label = strings.TrimSpace(label)
	if err := validateBookmark(doc, page, label); err != nil {
		return store.LibraryBookmark{}, err
	}
	now := clock.Timestamp(s.Clock.Now())
	return store.New(s.DB.Writer).CreateLibraryBookmark(ctx, store.CreateLibraryBookmarkParams{
		DocumentID: doc.ID, Page: page, Label: label, CreatedBy: nullID(&createdBy), CreatedAt: now, UpdatedAt: now,
	})
}

// UpdateBookmark changes the page or label of bookmark b of doc; nil fields
// stay as they are.
func (s *Service) UpdateBookmark(ctx context.Context, doc store.LibraryDocument, b store.LibraryBookmark, page *int64, label *string) (store.LibraryBookmark, error) {
	if page != nil {
		b.Page = *page
	}
	if label != nil {
		b.Label = strings.TrimSpace(*label)
	}
	if err := validateBookmark(doc, b.Page, b.Label); err != nil {
		return store.LibraryBookmark{}, err
	}
	out, err := store.New(s.DB.Writer).UpdateLibraryBookmark(ctx, store.UpdateLibraryBookmarkParams{
		Page: b.Page, Label: b.Label, UpdatedAt: clock.Timestamp(s.Clock.Now()), ID: b.ID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.LibraryBookmark{}, apperr.NotFound()
	}
	return out, err
}

// DeleteBookmark removes a bookmark.
func (s *Service) DeleteBookmark(ctx context.Context, id int64) error {
	return store.New(s.DB.Writer).DeleteLibraryBookmark(ctx, id)
}
