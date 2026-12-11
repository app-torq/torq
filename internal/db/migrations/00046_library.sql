-- +goose Up
-- Technical reference library (#170): PDFs per vehicle or for all vehicles
-- (vehicle_id NULL), their page texts with a full-text index, page bookmarks,
-- and each user's WebDAV credentials for imports. The library is its own
-- record, referenced by neither the service logbook nor the repair log.

CREATE TABLE library_documents (
    id                 INTEGER PRIMARY KEY,
    vehicle_id         INTEGER REFERENCES vehicles (id) ON DELETE CASCADE,
    title              TEXT    NOT NULL CHECK (length(trim(title)) >= 1 AND length(title) <= 200),
    note               TEXT    NOT NULL DEFAULT '' CHECK (length(note) <= 2000),
    file_name          TEXT    NOT NULL CHECK (length(file_name) <= 255),
    storage_key        TEXT    NOT NULL UNIQUE,
    size_bytes         INTEGER NOT NULL CHECK (size_bytes >= 0),
    sha256             TEXT    NOT NULL,
    page_count         INTEGER NOT NULL DEFAULT 0 CHECK (page_count >= 0),
    pages_without_text INTEGER NOT NULL DEFAULT 0 CHECK (pages_without_text >= 0),
    source             TEXT    NOT NULL CHECK (source IN ('upload', 'webdav')),
    source_path        TEXT    NOT NULL DEFAULT '',
    status             TEXT    NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'indexing', 'ocr', 'ready', 'failed')),
    failure            TEXT    NOT NULL DEFAULT '',
    created_by         INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at         TEXT    NOT NULL,
    updated_at         TEXT    NOT NULL,
    indexed_at         TEXT
);

CREATE INDEX idx_library_documents_vehicle_title ON library_documents (vehicle_id, title);
CREATE INDEX idx_library_documents_status ON library_documents (status);

-- One row per page; id is the rowid of the full-text index. Reindexing
-- replaces text and text_source and keeps the caption of the page number.
CREATE TABLE library_pages (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES library_documents (id) ON DELETE CASCADE,
    page        INTEGER NOT NULL CHECK (page >= 1),
    text        TEXT    NOT NULL DEFAULT '',
    text_source TEXT    NOT NULL CHECK (text_source IN ('none', 'pdf', 'ocr')),
    caption     TEXT    NOT NULL DEFAULT '' CHECK (length(caption) <= 500),
    UNIQUE (document_id, page)
);

CREATE VIRTUAL TABLE library_pages_fts USING fts5(
    text, caption,
    content = 'library_pages', content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2'
);

-- +goose StatementBegin
CREATE TRIGGER library_pages_fts_insert AFTER INSERT ON library_pages BEGIN
    INSERT INTO library_pages_fts (rowid, text, caption) VALUES (new.id, new.text, new.caption);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER library_pages_fts_delete AFTER DELETE ON library_pages BEGIN
    INSERT INTO library_pages_fts (library_pages_fts, rowid, text, caption) VALUES ('delete', old.id, old.text, old.caption);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER library_pages_fts_update AFTER UPDATE ON library_pages BEGIN
    INSERT INTO library_pages_fts (library_pages_fts, rowid, text, caption) VALUES ('delete', old.id, old.text, old.caption);
    INSERT INTO library_pages_fts (rowid, text, caption) VALUES (new.id, new.text, new.caption);
END;
-- +goose StatementEnd

CREATE TABLE library_bookmarks (
    id          INTEGER PRIMARY KEY,
    document_id INTEGER NOT NULL REFERENCES library_documents (id) ON DELETE CASCADE,
    page        INTEGER NOT NULL CHECK (page >= 1),
    label       TEXT    NOT NULL DEFAULT '' CHECK (length(label) <= 200),
    created_by  INTEGER REFERENCES users (id) ON DELETE SET NULL,
    created_at  TEXT    NOT NULL,
    updated_at  TEXT    NOT NULL
);

CREATE INDEX idx_library_bookmarks_document_page ON library_bookmarks (document_id, page);

-- A user's credentials for the configured WebDAV server are credentials, kept
-- apart from the domain tables (Constitution IV); the password is sealed with
-- the instance key and never returned.
CREATE TABLE webdav_credentials (
    user_id         INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    username        TEXT    NOT NULL CHECK (length(username) >= 1 AND length(username) <= 200),
    password_sealed BLOB    NOT NULL,
    verified_at     TEXT    NOT NULL,
    created_at      TEXT    NOT NULL,
    updated_at      TEXT    NOT NULL
);

-- Whoever may see attachments may read the library; whoever may change or
-- delete repairs may do the same with a vehicle's documents, and whoever
-- manages repair lists manages the general documents. The Administrator
-- role's permissions aren't stored.
INSERT OR IGNORE INTO role_permissions (role_id, permission)
SELECT role_id, CASE permission
                    WHEN 'attachments.view' THEN 'library.view'
                    WHEN 'repairs.write' THEN 'library.write'
                    WHEN 'repairs.delete' THEN 'library.delete'
                    ELSE 'library.manage'
                END
FROM role_permissions
WHERE permission IN ('attachments.view', 'repairs.write', 'repairs.delete', 'repair_lists.manage');
