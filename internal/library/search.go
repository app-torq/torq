package library

import (
	"context"
	"database/sql"
	"strings"
	"unicode"

	"github.com/app-torq/torq/internal/db"
)

// Which column of a page a search hit matched.
const (
	MatchText    = "text"
	MatchCaption = "caption"
)

// Search limits.
const (
	DefaultSearchLimit = 20
	MaxSearchLimit     = 100
	// snippetTokens is the length of an excerpt in tokens, about the 160
	// characters of the garage search's excerpts.
	snippetTokens = 24
)

// Query selects the pages Search returns.
type Query struct {
	// Terms are the search terms as the garage search parses them
	// (search.ParseQuery): lower-cased, quotes removed; a quoted phrase is
	// one term. The caller parses, so this package doesn't depend on the
	// garage search.
	Terms []string
	// VehicleID 0 searches every visible vehicle; otherwise that vehicle's
	// documents. General documents are always included.
	VehicleID int64
	// Visible are the visible vehicle IDs; nil = every vehicle.
	Visible []int64
	// DocumentIDs limits the search to these documents; nil or empty = every
	// document. IDs of documents the caller can't see match nothing.
	DocumentIDs []int64
	// GeneralOnly leaves out vehicle documents.
	GeneralOnly bool
	Limit       int // 0 = DefaultSearchLimit
}

// Hit is one matching page.
type Hit struct {
	DocumentID    int64
	DocumentTitle string
	VehicleID     *int64 // nil = general document
	Page          int64
	// Excerpt is plain text around the match, like the garage search's
	// excerpts (no highlight markers); "…" marks cut text.
	Excerpt string
	Match   string // MatchText or MatchCaption
}

// Markers snippet() puts around matches in the caption, to tell whether the
// caption matched; they are removed from the excerpt.
const (
	markOpen  = "\x01"
	markClose = "\x02"
)

// searchSQL is written by hand because sqlc 1.31 can't parse MATCH on an FTS5
// table (research R2). Captions weigh double in the ranking.
const searchSQL = `
SELECT d.id, d.title, d.vehicle_id, p.page,
       snippet(library_pages_fts, 0, '', '', '…', ?) AS text_excerpt,
       snippet(library_pages_fts, 1, ?, ?, '…', ?) AS caption_excerpt
FROM library_pages_fts
JOIN library_pages p ON p.id = library_pages_fts.rowid
JOIN library_documents d ON d.id = p.document_id
WHERE library_pages_fts MATCH ?
  AND (d.vehicle_id IS NULL
       OR ((? = 0 OR d.vehicle_id = ?)
           AND (? IS NULL OR d.vehicle_id IN (SELECT value FROM json_each(?)))))
  AND (? IS NULL OR d.id IN (SELECT value FROM json_each(?)))
  AND (? = 0 OR d.vehicle_id IS NULL)
ORDER BY bm25(library_pages_fts, 1.0, 2.0), d.id, p.page
LIMIT ?`

// MatchExpression builds the FTS5 query for terms: each term becomes a quoted
// string (a phrase for terms with several words) matched as a prefix, and all
// must match. Users never write FTS syntax, so no input can make the query
// fail. Terms without letters or digits have no tokens and are left out; ""
// means nothing can match.
func MatchExpression(terms []string) string {
	parts := make([]string, 0, len(terms))
	for _, t := range terms {
		if !strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(t, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " AND ")
}

// Search returns the best matching pages of the documents q may see, and
// whether there were more than the limit.
func (s *Service) Search(ctx context.Context, q Query) ([]Hit, bool, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultSearchLimit
	}
	expr := MatchExpression(q.Terms)
	if expr == "" {
		return []Hit{}, false, nil
	}
	scope := db.Scope(q.Visible)
	// Unlike Visible, an empty document list means no filter.
	var documents sql.NullString
	if len(q.DocumentIDs) > 0 {
		documents = db.Scope(q.DocumentIDs)
	}
	rows, err := s.DB.Reader.QueryContext(ctx, searchSQL,
		snippetTokens, markOpen, markClose, snippetTokens,
		expr, q.VehicleID, q.VehicleID, scope, scope,
		documents, documents, q.GeneralOnly, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	hits := []Hit{}
	for rows.Next() {
		var (
			h               Hit
			vehicle         sql.NullInt64
			text, captioned string
		)
		if err := rows.Scan(&h.DocumentID, &h.DocumentTitle, &vehicle, &h.Page, &text, &captioned); err != nil {
			return nil, false, err
		}
		if vehicle.Valid {
			h.VehicleID = &vehicle.Int64
		}
		h.Excerpt, h.Match = text, MatchText
		if strings.Contains(captioned, markOpen) {
			h.Excerpt, h.Match = strings.NewReplacer(markOpen, "", markClose, "").Replace(captioned), MatchCaption
		}
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if len(hits) > limit {
		return hits[:limit], true, nil
	}
	return hits, false, nil
}
