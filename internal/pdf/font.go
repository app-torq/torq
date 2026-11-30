package pdf

import (
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// The fonts are Noto Sans subsets (Latin, Greek, Cyrillic; see fonts/NOTICE.md).
var (
	//go:embed fonts/NotoSans-Regular.ttf
	regularTTF []byte
	//go:embed fonts/NotoSans-Bold.ttf
	boldTTF []byte
)

// Style is how a text run is drawn.
type Style struct {
	Size  float64
	Bold  bool
	Color Color
}

func styleIndex(bold bool) int {
	if bold {
		return 1
	}
	return 0
}

// fontFace is a parsed font with the tables the writer needs, read once.
type fontFace struct {
	name       string
	data       []byte
	compressed []byte
	unitsPerEm float64
	glyphs     map[rune]uint16
	advances   []float64 // by glyph, in font units
	ascent     float64
	descent    float64
	capHeight  float64
	bbox       [4]float64
}

var (
	faceOnce [2]sync.Once
	faces    [2]*fontFace
)

// face returns the parsed regular or bold font. The embedded files are known
// to be valid, so a parse error is a build mistake and panics.
func face(bold bool) *fontFace {
	i := styleIndex(bold)
	faceOnce[i].Do(func() {
		data, name := regularTTF, "NotoSans-Regular"
		if bold {
			data, name = boldTTF, "NotoSans-Bold"
		}
		f, err := parseFace(name, data)
		if err != nil {
			panic(err)
		}
		faces[i] = f
	})
	return faces[i]
}

func parseFace(name string, data []byte) (*fontFace, error) {
	f, err := sfnt.Parse(data)
	if err != nil {
		return nil, err
	}
	var buf sfnt.Buffer
	upem := f.UnitsPerEm()
	ppem := fixed.Int26_6(upem) << 6 // advances in font units
	fc := &fontFace{name: name, data: data, unitsPerEm: float64(upem), glyphs: map[rune]uint16{}}
	n := f.NumGlyphs()
	fc.advances = make([]float64, n)
	for g := range n {
		adv, err := f.GlyphAdvance(&buf, sfnt.GlyphIndex(g), ppem, font.HintingNone)
		if err != nil {
			return nil, err
		}
		fc.advances[g] = float64(adv) / 64
	}
	// Every code point in the subset's ranges (scripts/subset-fonts.sh).
	for _, rg := range [][2]rune{{0x20, 0x7E}, {0xA0, 0x24F}, {0x370, 0x3FF}, {0x400, 0x4FF}, {0x2000, 0x206F}, {0x20A0, 0x20CF}, {0x2100, 0x214F}, {0x2190, 0x21FF}} {
		for r := rg[0]; r <= rg[1]; r++ {
			g, err := f.GlyphIndex(&buf, r)
			if err == nil && g != 0 {
				fc.glyphs[r] = uint16(g)
			}
		}
	}
	m, err := f.Metrics(&buf, ppem, font.HintingNone)
	if err != nil {
		return nil, err
	}
	fc.ascent, fc.descent, fc.capHeight = float64(m.Ascent)/64, -float64(m.Descent)/64, float64(m.CapHeight)/64
	b, err := f.Bounds(&buf, ppem, font.HintingNone)
	if err != nil {
		return nil, err
	}
	// sfnt's bounds have y pointing down.
	fc.bbox = [4]float64{float64(b.Min.X) / 64, -float64(b.Max.Y) / 64, float64(b.Max.X) / 64, -float64(b.Min.Y) / 64}
	fc.compressed = deflate(data)
	return fc, nil
}

// glyph returns the glyph for r; characters outside the subset get glyph 0
// (.notdef), so the document stays valid.
func (f *fontFace) glyph(r rune) uint16 {
	if r == '\t' {
		r = ' '
	}
	return f.glyphs[r]
}

// thousandths scales font units to PDF glyph space (1/1000 em).
func (f *fontFace) thousandths(v float64) int {
	return int(v * 1000 / f.unitsPerEm)
}

// Width returns the width of s in points at st's size.
func Width(s string, st Style) float64 {
	f := face(st.Bold)
	var w float64
	for _, r := range s {
		w += f.advances[f.glyph(r)]
	}
	return w * st.Size / f.unitsPerEm
}

// Ascent returns the height above the baseline of st's font, in points.
func Ascent(st Style) float64 {
	f := face(st.Bold)
	return f.ascent * st.Size / f.unitsPerEm
}

// writeFont writes the Type0 font for style i with the glyphs the document
// uses and returns its object number.
func (d *Doc) writeFont(w *writer, i int) (int, error) {
	f := face(i == 1)
	used := d.used[i]
	gids := make([]uint16, 0, len(used))
	for g := range used {
		gids = append(gids, g)
	}
	slices.Sort(gids)

	file, desc, cid, toUni, font := w.alloc(), w.alloc(), w.alloc(), w.alloc(), w.alloc()
	w.stream(file, fmt.Sprintf("/Filter /FlateDecode /Length1 %d", len(f.data)), f.compressed)
	// A subset font's name starts with a six-letter tag.
	base := [2]string{"TORQAA+", "TORQBA+"}[i] + f.name
	w.obj(desc, fmt.Sprintf("<< /Type /FontDescriptor /FontName /%s /Flags 32 /FontBBox [%d %d %d %d] /ItalicAngle 0 /Ascent %d /Descent %d /CapHeight %d /StemV %d /FontFile2 %d 0 R >>",
		base, f.thousandths(f.bbox[0]), f.thousandths(f.bbox[1]), f.thousandths(f.bbox[2]), f.thousandths(f.bbox[3]),
		f.thousandths(f.ascent), f.thousandths(f.descent), f.thousandths(f.capHeight), 80+60*i, file))

	var widths strings.Builder
	for _, g := range gids {
		fmt.Fprintf(&widths, "%d [%d] ", g, f.thousandths(f.advances[g]))
	}
	w.obj(cid, fmt.Sprintf("<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %d 0 R /DW 1000 /W [%s] /CIDToGIDMap /Identity >>",
		base, desc, strings.TrimSpace(widths.String())))
	w.stream(toUni, "/Filter /FlateDecode", deflate(toUnicode(gids, used)))
	w.obj(font, fmt.Sprintf("<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%d 0 R] /ToUnicode %d 0 R >>",
		base, cid, toUni))
	return font, nil
}

// toUnicode builds the CMap that maps glyphs back to text, so the PDF can be
// searched and copied.
func toUnicode(gids []uint16, used map[uint16]rune) []byte {
	var b strings.Builder
	b.WriteString("/CIDInit /ProcSet findresource begin\n12 dict begin\nbegincmap\n" +
		"/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def\n" +
		"/CMapName /Adobe-Identity-UCS def\n/CMapType 2 def\n" +
		"1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n")
	for start := 0; start < len(gids); start += 100 {
		chunk := gids[start:min(start+100, len(gids))]
		fmt.Fprintf(&b, "%d beginbfchar\n", len(chunk))
		for _, g := range chunk {
			var u strings.Builder
			for _, c := range utf16.Encode([]rune{used[g]}) {
				fmt.Fprintf(&u, "%04X", c)
			}
			fmt.Fprintf(&b, "<%04X> <%s>\n", g, u.String())
		}
		b.WriteString("endbfchar\n")
	}
	b.WriteString("endcmap\nCMapName currentdict /CMap defineresource pop\nend\nend\n")
	return []byte(b.String())
}
