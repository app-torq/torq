package library

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// OCR limits (research R4). Variables so tests can shorten them.
var (
	ocrTimeout   = 2 * time.Minute
	ocrWaitDelay = 5 * time.Second // after a kill, how long to wait for pipes to close
)

// ocrMaxStdout caps the recognised text of one page.
const ocrMaxStdout = 256 << 10

// OCRAvailable reports whether OCR can run: enabled by TORQ_OCR and both
// pdftoppm and tesseract on PATH (the -ocr image). When enabled but a tool
// is missing it logs one warning and returns false.
func OCRAvailable(enabled bool, log *slog.Logger) bool {
	if !enabled {
		return false
	}
	for _, tool := range []string{"pdftoppm", "tesseract"} {
		if _, err := exec.LookPath(tool); err != nil {
			log.Warn("OCR is enabled (TORQ_OCR) but pdftoppm/tesseract are missing; use the -ocr image", "missing", tool)
			return false
		}
	}
	return true
}

// NewOCR returns the Indexer.OCR function: it renders one page with
// pdftoppm into a temporary directory under tmpDir and recognises it with
// tesseract in the given languages (tesseract codes joined by "+").
func NewOCR(tmpDir, languages string) func(ctx context.Context, path string, page int) (string, error) {
	return func(ctx context.Context, path string, page int) (string, error) {
		if err := os.MkdirAll(tmpDir, 0o700); err != nil {
			return "", err
		}
		dir, err := os.MkdirTemp(tmpDir, "ocr-*")
		if err != nil {
			return "", err
		}
		defer func() { _ = os.RemoveAll(dir) }()

		n := strconv.Itoa(page)
		if _, err := runTool(ctx, nil, "pdftoppm", "-f", n, "-l", n, "-r", "300", "-gray", "-png", path, filepath.Join(dir, "p")); err != nil {
			return "", err
		}
		// pdftoppm pads the page number to the digits of the page count.
		pngs, err := filepath.Glob(filepath.Join(dir, "p-*.png"))
		if err != nil {
			return "", err
		}
		if len(pngs) != 1 {
			return "", fmt.Errorf("pdftoppm: expected one image for page %d, got %d", page, len(pngs))
		}
		// One thread keeps tesseract gentle on small servers.
		env := append(os.Environ(), "OMP_THREAD_LIMIT=1")
		out, err := runTool(ctx, env, "tesseract", pngs[0], "stdout", "-l", languages, "--psm", "1")
		if err != nil {
			return "", err
		}
		return Normalize(out), nil
	}
}

// runTool runs name with args (never through a shell) under ocrTimeout and
// returns its stdout, capped at ocrMaxStdout; errors carry the tail of
// stderr. env nil inherits the environment.
func runTool(ctx context.Context, env []string, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, ocrTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // fixed tool names; args are our page number, storage path and validated languages
	cmd.Env = env
	cmd.WaitDelay = ocrWaitDelay
	stdout := &headBuffer{max: ocrMaxStdout}
	stderr := &tailBuffer{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s: %w", name, ctx.Err())
		}
		return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return stdout.buf.String(), nil
}

// headBuffer keeps the first max bytes written and drops the rest.
type headBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *headBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
