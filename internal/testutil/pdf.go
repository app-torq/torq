package testutil

import (
	"bytes"
	"fmt"
	"strings"
)

// MakePDF builds a minimal PDF 1.4 with one page per entry of pages; an
// empty entry gives a page with an empty content stream. encrypt adds an
// /Encrypt dictionary with a filter no reader supports.
func MakePDF(pages []string, encrypt bool) []byte {
	streams := make([]string, len(pages))
	for i, text := range pages {
		if text != "" {
			streams[i] = fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
		}
	}
	return makePDF(streams, encrypt)
}

// MakePDFContent builds a minimal PDF 1.4 with one page per content stream,
// for tests that position text themselves (font /F1 is Helvetica).
func MakePDFContent(streams []string) []byte {
	return makePDF(streams, false)
}

func makePDF(pages []string, encrypt bool) []byte {
	var objs []string
	// 1: catalog, 2: pages, 3: font, then per page a page and a content object.
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	for i, content := range pages {
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content)+1, content),
		)
	}
	trailerExtra := ""
	if encrypt {
		objs = append(objs, "<< /Filter /Unknown >>")
		trailerExtra = fmt.Sprintf(" /Encrypt %d 0 R /ID [<00> <00>]", len(objs))
	}

	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, trailerExtra, xref)
	return b.Bytes()
}
