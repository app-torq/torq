-- Technical reference library (#170): documents, page texts, bookmarks and
-- WebDAV credentials. Full-text queries on library_pages_fts are written by
-- hand in internal/library because sqlc can't parse MATCH.

-- name: CreateLibraryDocument :one
INSERT INTO library_documents (vehicle_id, title, note, file_name, storage_key, size_bytes, sha256, source,
                               source_path, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: GetLibraryDocument :one
SELECT * FROM library_documents WHERE id = ?;

-- name: ListLibraryDocuments :many
-- Documents with their bookmark count, by title. general_only = 1 returns
-- only general documents (vehicle_id NULL); otherwise vehicle_id 0 = every
-- vehicle, else that vehicle's documents, plus the general ones either way.
-- scope NULL = every vehicle, otherwise a JSON array of the visible vehicle
-- IDs; general documents are never filtered by it.
SELECT d.*,
       CAST((SELECT COUNT(*) FROM library_bookmarks b WHERE b.document_id = d.id) AS INTEGER) AS bookmark_count
FROM library_documents d
WHERE (d.vehicle_id IS NULL
       OR (CAST(sqlc.arg(general_only) AS INTEGER) = 0
           AND (CAST(sqlc.arg(vehicle_id) AS INTEGER) = 0 OR d.vehicle_id = sqlc.arg(vehicle_id))
           AND (CAST(sqlc.narg(scope) AS TEXT) IS NULL OR d.vehicle_id IN (SELECT value FROM json_each(CAST(sqlc.narg(scope) AS TEXT))))))
ORDER BY d.title COLLATE NOCASE, d.id;

-- name: UpdateLibraryDocument :one
UPDATE library_documents
SET title = ?, note = ?, vehicle_id = ?, updated_at = ?
WHERE id = ?
RETURNING *;

-- name: SetLibraryDocumentStatus :exec
-- The indexer's progress: status, failure code, page counts and, when the
-- document becomes ready, indexed_at.
UPDATE library_documents
SET status = ?, failure = ?, page_count = ?, pages_without_text = ?, indexed_at = ?, updated_at = ?
WHERE id = ?;

-- name: QueueLibraryDocument :one
-- Reindex: back into the queue.
UPDATE library_documents
SET status = 'queued', failure = '', updated_at = ?
WHERE id = ?
RETURNING *;

-- name: RequeueInterruptedLibraryDocuments :exec
-- At start, documents an earlier run was indexing go back into the queue.
UPDATE library_documents SET status = 'queued' WHERE status IN ('indexing', 'ocr');

-- name: NextQueuedLibraryDocument :one
SELECT * FROM library_documents WHERE status = 'queued' ORDER BY id LIMIT 1;

-- name: DeleteLibraryDocument :exec
DELETE FROM library_documents WHERE id = ?;

-- name: LibraryStorageKeysForVehicle :many
SELECT storage_key FROM library_documents WHERE vehicle_id = ?;

-- name: UpsertLibraryPageText :exec
-- Reindexing replaces a page's text and keeps its caption.
INSERT INTO library_pages (document_id, page, text, text_source)
VALUES (?, ?, ?, ?)
ON CONFLICT (document_id, page) DO UPDATE SET text = excluded.text, text_source = excluded.text_source;

-- name: DeleteLibraryPagesAfter :exec
-- Drops pages beyond the document's new page count.
DELETE FROM library_pages WHERE document_id = ? AND page > ?;

-- name: ListLibraryPages :many
SELECT page, text_source, caption, CAST(text <> '' AS INTEGER) AS has_text
FROM library_pages
WHERE document_id = ?
ORDER BY page;

-- name: GetLibraryPage :one
SELECT * FROM library_pages WHERE document_id = ? AND page = ?;

-- name: SetLibraryPageCaption :one
UPDATE library_pages SET caption = ? WHERE document_id = ? AND page = ?
RETURNING *;

-- name: ListLibraryPagesWithoutText :many
-- Pages OCR may recognise.
SELECT page FROM library_pages WHERE document_id = ? AND text_source = 'none' ORDER BY page;

-- name: CreateLibraryBookmark :one
INSERT INTO library_bookmarks (document_id, page, label, created_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING *;

-- name: ListLibraryBookmarks :many
SELECT * FROM library_bookmarks WHERE document_id = ? ORDER BY page, id;

-- name: GetLibraryBookmark :one
SELECT * FROM library_bookmarks WHERE id = ?;

-- name: UpdateLibraryBookmark :one
UPDATE library_bookmarks SET page = ?, label = ?, updated_at = ? WHERE id = ?
RETURNING *;

-- name: DeleteLibraryBookmark :exec
DELETE FROM library_bookmarks WHERE id = ?;

-- name: CountLibraryBookmarks :one
SELECT COUNT(*) FROM library_bookmarks WHERE document_id = ?;

-- name: GetWebDAVCredentials :one
SELECT * FROM webdav_credentials WHERE user_id = ?;

-- name: UpsertWebDAVCredentials :exec
INSERT INTO webdav_credentials (user_id, username, password_sealed, verified_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET username = excluded.username, password_sealed = excluded.password_sealed,
                                    verified_at = excluded.verified_at, updated_at = excluded.updated_at;

-- name: DeleteWebDAVCredentials :exec
DELETE FROM webdav_credentials WHERE user_id = ?;
