package library

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

// Failure codes stored on failed documents.
const (
	FailureUnreadable  = "library.unreadable"
	FailureEncrypted   = "library.encrypted"
	FailureTimeout     = "library.timeout"
	FailureFileMissing = "library.file_missing"
)

// ExtractCommand is the hidden subcommand of the torq binary that extracts
// page texts (research R1).
const ExtractCommand = "library-extract"

// ExtractTimeout is how long the child process may take for one document.
const ExtractTimeout = 10 * time.Minute

// maxPageText caps the stored text of one page.
const maxPageText = 64 << 10

// FailureError is an extraction failure with the code the document fails with.
type FailureError struct{ Code string }

func (e *FailureError) Error() string { return e.Code }

// Lines of the child's output: one per page, then the page count, or an error.
type pageLine struct {
	Page int    `json:"page"`
	Text string `json:"text"`
}

type countLine struct {
	Pages int `json:"pages"`
}

type errorLine struct {
	Error string `json:"error"`
}

// Normalize removes control characters, collapses whitespace runs to single
// spaces, trims, and caps the text at 64 KiB on a rune boundary.
func Normalize(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxPageText {
		cut := maxPageText
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = strings.TrimSpace(s[:cut])
	}
	return s
}

// HasText reports whether s has at least three letters or digits, the
// threshold for a page "with text".
func HasText(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if n++; n >= 3 {
				return true
			}
		}
	}
	return false
}

// RunExtract is the body of `torq library-extract <file>`: it writes one JSON
// line per page to w, then {"pages":N}. A file it can't open gets one error
// line and a non-nil error, so the process exits non-zero.
func RunExtract(path string, w io.Writer) (err error) {
	enc := json.NewEncoder(w)
	fail := func(code string) error {
		_ = enc.Encode(errorLine{Error: code})
		return &FailureError{Code: code}
	}
	defer func() {
		if x := recover(); x != nil {
			err = fail(FailureUnreadable)
		}
	}()
	f, err := os.Open(path) //nolint:gosec // a storage key under the data dir, passed by the indexer
	if err != nil {
		return fail(FailureUnreadable)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return fail(FailureUnreadable)
	}
	r, err := pdf.NewReader(newHeaderFix(f), info.Size())
	if err != nil {
		if errors.Is(err, pdf.ErrInvalidPassword) || strings.Contains(err.Error(), "encrypt") {
			return fail(FailureEncrypted)
		}
		return fail(FailureUnreadable)
	}
	n := r.NumPage()
	for i := 1; i <= n; i++ {
		if err := enc.Encode(pageLine{Page: i, Text: pageText(r, i)}); err != nil {
			return err
		}
	}
	return enc.Encode(countLine{Pages: n})
}

// pdfHeader is the header the PDF library accepts: version 1.0 to 1.7
// followed by a line break.
const pdfHeader = "%PDF-1.7\n"

// headerFix reads a PDF with its first bytes replaced by pdfHeader, so the
// library also opens PDF 2.0 files and headers without a line break after the
// version. Both headers are nine bytes, so every offset stays the same.
type headerFix struct {
	r   io.ReaderAt
	fix bool
}

func newHeaderFix(r io.ReaderAt) *headerFix {
	head := make([]byte, len(pdfHeader))
	n, _ := r.ReadAt(head, 0)
	return &headerFix{r: r, fix: n == len(head) && bytes.HasPrefix(head, []byte("%PDF-"))}
}

func (h *headerFix) ReadAt(p []byte, off int64) (int, error) {
	n, err := h.r.ReadAt(p, off)
	if h.fix && off < int64(len(pdfHeader)) {
		// Bytes read at positions off..off+n-1 that fall inside the header.
		copy(p[:n], pdfHeader[off:])
	}
	return n, err
}

// pageText extracts one page; a page the library panics on has no text.
func pageText(r *pdf.Reader, i int) (text string) {
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	p := r.Page(i)
	if p.V.IsNull() {
		return ""
	}
	t, err := p.GetPlainText(nil)
	if err != nil {
		return ""
	}
	return Normalize(t)
}

// ExtractPages runs the extraction in a child process of the torq binary,
// which a malformed PDF can crash or hang without affecting the server, and
// returns the page texts. Failures the document should fail with are
// *FailureError.
func ExtractPages(ctx context.Context, path string) ([]string, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, ExtractTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, exe, ExtractCommand, path) //nolint:gosec // our own binary; path is a storage key under the data dir
	var stderr tailBuffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pages, perr := parseExtract(out)
	if perr != nil {
		_, _ = io.Copy(io.Discard, out)
	}
	werr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		return nil, &FailureError{Code: FailureTimeout}
	}
	var fe *FailureError
	if errors.As(perr, &fe) {
		return nil, fe
	}
	if werr != nil {
		return nil, fmt.Errorf("extract: %w: %s", werr, strings.TrimSpace(stderr.String()))
	}
	return pages, perr
}

// parseExtract reads the child's output.
func parseExtract(r io.Reader) ([]string, error) {
	sc := bufio.NewScanner(r)
	// A page has at most 64 KiB of text, which JSON escaping can grow to six
	// times its size.
	sc.Buffer(make([]byte, 0, 64<<10), 8*maxPageText)
	var pages []string
	for sc.Scan() {
		var l struct {
			Page  int    `json:"page"`
			Text  string `json:"text"`
			Pages *int   `json:"pages"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			return nil, fmt.Errorf("extract output: %w", err)
		}
		switch {
		case l.Error != "":
			switch l.Error {
			case FailureEncrypted, FailureUnreadable:
				return nil, &FailureError{Code: l.Error}
			}
			return nil, &FailureError{Code: FailureUnreadable}
		case l.Pages != nil:
			if *l.Pages != len(pages) {
				return nil, fmt.Errorf("extract output: %d pages announced, %d received", *l.Pages, len(pages))
			}
			return pages, nil
		case l.Page != len(pages)+1:
			return nil, fmt.Errorf("extract output: page %d out of order", l.Page)
		default:
			pages = append(pages, Normalize(l.Text))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("extract output: %w", err)
	}
	return nil, errors.New("extract output: incomplete")
}

// tailBuffer keeps the last 2 KiB written to it, for the log.
type tailBuffer struct{ b []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > 2048 {
		t.b = t.b[len(t.b)-2048:]
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return string(bytes.ToValidUTF8(t.b, nil)) }
