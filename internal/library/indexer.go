package library

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/app-torq/torq/internal/clock"
	"github.com/app-torq/torq/internal/db"
	"github.com/app-torq/torq/internal/store"
)

// Document statuses.
const (
	StatusQueued   = "queued"
	StatusIndexing = "indexing"
	StatusOCR      = "ocr"
	StatusReady    = "ready"
	StatusFailed   = "failed"
)

// Text sources of a page.
const (
	TextNone = "none"
	TextPDF  = "pdf"
	TextOCR  = "ocr"
)

// Indexer extracts the page texts of queued documents, one at a time
// (research R3).
type Indexer struct {
	DB    *db.DB
	Clock clock.Clock
	Dir   string // <data>/library
	// Extract returns the normalised text of every page; production uses
	// ExtractPages.
	Extract func(ctx context.Context, path string) ([]string, error)
	// OCR recognises the text of one page (1-based); nil = OCR unavailable.
	OCR func(ctx context.Context, path string, page int) (string, error)
	Log *slog.Logger

	wake chan struct{}
}

// NewIndexer returns an indexer without OCR.
func NewIndexer(d *db.DB, c clock.Clock, dir string, extract func(ctx context.Context, path string) ([]string, error), log *slog.Logger) *Indexer {
	return &Indexer{DB: d, Clock: c, Dir: dir, Extract: extract, Log: log, wake: make(chan struct{}, 1)}
}

// Wake asks Run to look for queued documents now. It never blocks.
func (ix *Indexer) Wake() {
	select {
	case ix.wake <- struct{}{}:
	default:
	}
}

// Run indexes queued documents until ctx ends. Documents an earlier run was
// working on go back into the queue first.
func (ix *Indexer) Run(ctx context.Context) {
	if err := store.New(ix.DB.Writer).RequeueInterruptedLibraryDocuments(ctx); err != nil {
		ix.Log.Error("library: requeue interrupted documents", "err", err)
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		ix.drain(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ix.wake:
		case <-ticker.C:
		}
	}
}

// drain indexes queued documents until none is left.
func (ix *Indexer) drain(ctx context.Context) {
	for ctx.Err() == nil {
		doc, err := store.New(ix.DB.Reader).NextQueuedLibraryDocument(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return
		}
		if err != nil {
			ix.Log.Error("library: next queued document", "err", err)
			return
		}
		if err := ix.index(ctx, doc); err != nil {
			if ctx.Err() == nil {
				// The status could not be written; stop rather than pick
				// the same document again.
				ix.Log.Error("library: index document", "id", doc.ID, "err", err)
			}
			return
		}
	}
}

// index processes one document. An error means its status could not be
// written; extraction failures end in status failed.
func (ix *Indexer) index(ctx context.Context, doc store.LibraryDocument) error {
	path := filepath.Join(ix.Dir, filepath.FromSlash(doc.StorageKey))
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return ix.fail(ctx, doc, FailureFileMissing)
	}
	if err := ix.setStatus(ctx, store.New(ix.DB.Writer), doc, StatusIndexing, doc.PageCount, doc.PagesWithoutText); err != nil {
		return err
	}

	texts, err := ix.Extract(ctx, path)
	if ctx.Err() != nil {
		return ctx.Err() // a restart requeues the document
	}
	if err != nil {
		var fe *FailureError
		if errors.As(err, &fe) {
			return ix.fail(ctx, doc, fe.Code)
		}
		ix.Log.Warn("library: extract", "id", doc.ID, "err", err)
		return ix.fail(ctx, doc, FailureUnreadable)
	}

	pages := int64(len(texts))
	var without int64
	ocr := false
	deleted := false
	err = ix.DB.WithTx(ctx, func(tx *sql.Tx) error {
		q := store.New(tx)
		if _, err := q.GetLibraryDocument(ctx, doc.ID); errors.Is(err, sql.ErrNoRows) {
			deleted = true
			return nil
		} else if err != nil {
			return err
		}
		for i, t := range texts {
			src := TextPDF
			if !HasText(t) {
				src, t = TextNone, ""
				without++
			}
			if err := q.UpsertLibraryPageText(ctx, store.UpsertLibraryPageTextParams{
				DocumentID: doc.ID, Page: int64(i + 1), Text: t, TextSource: src,
			}); err != nil {
				return err
			}
		}
		if err := q.DeleteLibraryPagesAfter(ctx, store.DeleteLibraryPagesAfterParams{DocumentID: doc.ID, Page: pages}); err != nil {
			return err
		}
		ocr = ix.OCR != nil && without > 0
		status := StatusReady
		if ocr {
			status = StatusOCR
		}
		return ix.setStatus(ctx, q, doc, status, pages, without)
	})
	if err != nil || deleted || !ocr {
		return err
	}
	return ix.recognise(ctx, doc, path, pages, without)
}

// recognise runs OCR on the pages without text, saving each page on its own,
// and marks the document ready.
func (ix *Indexer) recognise(ctx context.Context, doc store.LibraryDocument, path string, pages, without int64) error {
	list, err := store.New(ix.DB.Reader).ListLibraryPagesWithoutText(ctx, doc.ID)
	if err != nil {
		return err
	}
	for _, page := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text, err := ix.OCR(ctx, path, int(page))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			ix.Log.Warn("library: OCR", "id", doc.ID, "page", page, "err", err)
			continue
		}
		text = Normalize(text)
		if !HasText(text) {
			continue
		}
		deleted := false
		err = ix.DB.WithTx(ctx, func(tx *sql.Tx) error {
			q := store.New(tx)
			if _, err := q.GetLibraryDocument(ctx, doc.ID); errors.Is(err, sql.ErrNoRows) {
				deleted = true
				return nil
			} else if err != nil {
				return err
			}
			return q.UpsertLibraryPageText(ctx, store.UpsertLibraryPageTextParams{
				DocumentID: doc.ID, Page: page, Text: text, TextSource: TextOCR,
			})
		})
		if err != nil {
			return err
		}
		if deleted {
			return nil
		}
		without--
	}
	return ix.setStatus(ctx, store.New(ix.DB.Writer), doc, StatusReady, pages, without)
}

func (ix *Indexer) fail(ctx context.Context, doc store.LibraryDocument, code string) error {
	return store.New(ix.DB.Writer).SetLibraryDocumentStatus(ctx, store.SetLibraryDocumentStatusParams{
		Status: StatusFailed, Failure: code, PageCount: doc.PageCount, PagesWithoutText: doc.PagesWithoutText,
		IndexedAt: doc.IndexedAt, UpdatedAt: clock.Timestamp(ix.Clock.Now()), ID: doc.ID,
	})
}

// setStatus writes progress; indexed_at changes only when the document
// becomes ready. A deleted document updates no row, which is fine.
func (ix *Indexer) setStatus(ctx context.Context, q *store.Queries, doc store.LibraryDocument, status string, pages, without int64) error {
	now := clock.Timestamp(ix.Clock.Now())
	indexed := doc.IndexedAt
	if status == StatusReady {
		indexed = sql.NullString{String: now, Valid: true}
	}
	return q.SetLibraryDocumentStatus(ctx, store.SetLibraryDocumentStatusParams{
		Status: status, PageCount: pages, PagesWithoutText: without,
		IndexedAt: indexed, UpdatedAt: now, ID: doc.ID,
	})
}
