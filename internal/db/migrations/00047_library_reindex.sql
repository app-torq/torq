-- +goose Up
-- Page texts are now rebuilt from the glyph positions and NFKC-normalised
-- (#180), so words placed without space characters stay apart and ligatures
-- become plain letters. Queue every indexed or failed document once; the
-- indexer picks them up when the server starts.
UPDATE library_documents SET status = 'queued', failure = '' WHERE status IN ('ready', 'failed');
