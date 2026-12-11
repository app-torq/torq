package library

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"golang.org/x/text/unicode/norm"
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

// Normalize attaches spacing accents to the letter before them, applies
// Unicode NFKC (so ligatures such as "ﬁ" become plain letters), removes control characters, collapses whitespace runs to single
// spaces, trims, and caps the text at 64 KiB on a rune boundary.
func Normalize(s string) string {
	s = norm.NFKC.String(combineAccents(strings.ToValidUTF8(s, "")))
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

// combiningAccents maps spacing accents to their combining marks.
var combiningAccents = map[rune]rune{
	'\u00A8': '\u0308', // diaeresis
	'\u00B4': '\u0301', // acute
	'\u0060': '\u0300', // grave
	'\u02C6': '\u0302', // circumflex
	'\u02DC': '\u0303', // tilde
	'\u02C7': '\u030C', // caron
	'\u00B8': '\u0327', // cedilla
	'\u02DA': '\u030A', // ring
	'\u02D8': '\u0306', // breve
	'\u02D9': '\u0307', // dot above
	'\u02DD': '\u030B', // double acute
	'\u00AF': '\u0304', // macron
}

// combineAccents replaces a letter followed by a spacing accent (with only
// spaces between them; a backtick only directly between two letters) by the letter and the combining mark, the way LaTeX
// PDFs draw accented letters as two glyphs ("O¨zgu¨r"). NFKC then composes
// them ("Özgür"). An accent after anything but a letter stays as it is.
func combineAccents(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { _, ok := combiningAccents[r]; return ok }) {
		return s
	}
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for j, r := range rs {
		if mark, ok := combiningAccents[r]; ok {
			i := len(out)
			for i > 0 && out[i-1] == ' ' && r != '`' {
				i--
			}
			// A backtick is also a quote mark, so it only counts as an
			// accent directly between two letters.
			between := r != '`' || (j+1 < len(rs) && unicode.IsLetter(rs[j+1]))
			if i > 0 && unicode.IsLetter(out[i-1]) && between {
				out = append(out[:i], mark)
				continue
			}
		}
		out = append(out, r)
	}
	return string(out)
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
// The text is rebuilt from the glyph positions, since many PDFs place each
// word on its own without space characters; if that yields nothing, the
// library's plain text is used.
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
	if t := Normalize(layoutText(p)); HasText(t) {
		return t
	}
	t, err := p.GetPlainText(nil)
	if err != nil {
		return ""
	}
	return Normalize(t)
}

// layoutText returns the page's glyphs as text with spaces and line breaks
// derived from their positions; a page the library panics on gives "".
func layoutText(p pdf.Page) (text string) {
	defer func() {
		if recover() != nil {
			text = ""
		}
	}()
	return joinGlyphs(p.Content().Text)
}

// Layout thresholds, relative to the font size: a horizontal gap wider than
// wordGap separates words, a vertical move larger than lineGap starts a new
// line, and a move back left by more than backGap separates text on the same
// baseline (another column, a table cell). Rotated glyphs carry no size or
// width in the library's output; consecutive ones further apart than
// rotatedGap points are separated.
const (
	wordGap         = 0.15
	lineGap         = 0.5
	backGap         = 1.0
	defaultFontSize = 10.0
	rotatedGap      = 20.0
)

// joinGlyphs joins glyphs in content-stream order, which keeps the columns of
// multi-column layouts apart, inserting a space where the gap to the previous
// glyph is wider than a letter gap and a line break where the baseline moves.
func joinGlyphs(glyphs []pdf.Text) string {
	var b strings.Builder
	var prevX, prevY, prevEnd, prevSize float64
	started, prevRotated, prevEstimated := false, false, false
	for _, g := range glyphs {
		// The library adds a "\n" pseudo-glyph after each TJ array; the
		// positions decide where words and lines end.
		if g.S == "" || g.S == "\n" {
			continue
		}
		size := math.Abs(g.FontSize)
		rotated := size < 0.01
		if rotated {
			size = defaultFontSize
		}
		w := g.W
		estimated := w <= 0
		if estimated {
			w = 0.5 * size * float64(utf8.RuneCountInString(g.S))
		}
		end := g.X + w
		if started {
			ref := max(size, prevSize)
			switch {
			case rotated && prevRotated:
				if math.Hypot(g.X-prevX, g.Y-prevY) > rotatedGap {
					b.WriteByte(' ')
				}
			case math.Abs(g.Y-prevY) > lineGap*ref:
				b.WriteByte('\n')
			case prevEstimated && g.X < prevEnd && g.X > prevX-backGap*ref:
				// Glyphs without widths don't advance the position, so a
				// string, or the parts of a TJ array, start where the previous
				// one did: continue the run.
				end = prevEnd + w
			default:
				if gap := g.X - prevEnd; gap > wordGap*ref || gap < -backGap*ref {
					b.WriteByte(' ')
				}
			}
		}
		b.WriteString(g.S)
		if _, accent := combiningAccents[[]rune(g.S)[0]]; accent && started && !prevRotated && g.X < prevEnd {
			// A spacing accent drawn over the previous letter: the next
			// letter's gap counts from that letter.
			continue
		}
		prevX, prevY, prevEnd, prevSize = g.X, g.Y, end, size
		started, prevRotated, prevEstimated = true, rotated, estimated
	}
	return b.String()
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
