package attachments

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// exifJPEG is a w × h JPEG with an APP1 Exif segment carrying marker.
func exifJPEG(t *testing.T, w, h int, marker string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 90, 0xFF})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	payload := append([]byte("Exif\x00\x00"), marker...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	seg = append(seg, payload...)
	raw := b.Bytes()
	out := append([]byte{}, raw[:2]...)
	out = append(out, seg...)
	return append(out, raw[2:]...)
}

func decodeJPEG(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not a JPEG: %v", err)
	}
	return img
}

func TestCleanPhotoDropsExif(t *testing.T) {
	const marker = "GPS-SECRET-48.1374N"
	in := exifJPEG(t, 64, 48, marker)
	if !bytes.Contains(in, []byte(marker)) {
		t.Fatal("fixture lacks the marker")
	}
	out, err := CleanPhoto(in, 1600)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(marker)) || bytes.Contains(out, []byte("Exif\x00")) {
		t.Error("EXIF survived")
	}
	if b := decodeJPEG(t, out).Bounds(); b.Dx() != 64 || b.Dy() != 48 {
		t.Errorf("size %v, want 64×48", b)
	}
}

func TestCleanPhotoScales(t *testing.T) {
	out, err := CleanPhoto(exifJPEG(t, 300, 120, "x"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if b := decodeJPEG(t, out).Bounds(); b.Dx() != 100 || b.Dy() != 40 {
		t.Errorf("size %v, want 100×40", b)
	}
	out, err = CleanPhoto(exifJPEG(t, 120, 300, "x"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if b := decodeJPEG(t, out).Bounds(); b.Dx() != 40 || b.Dy() != 100 {
		t.Errorf("size %v, want 40×100", b)
	}
}

func TestCleanPhotoFlattensPNG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil { // fully transparent
		t.Fatal(err)
	}
	out, err := CleanPhoto(b.Bytes(), 1600)
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := decodeJPEG(t, out).At(8, 8).RGBA()
	if r>>8 < 250 || g>>8 < 250 || bl>>8 < 250 {
		t.Errorf("transparent pixel became %d,%d,%d, want white", r>>8, g>>8, bl>>8)
	}
}

func TestCleanPhotoWebP(t *testing.T) {
	// A 1×1 lossless WebP.
	in, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	out, err := CleanPhoto(in, 1600)
	if err != nil {
		t.Fatal(err)
	}
	if b := decodeJPEG(t, out).Bounds(); b.Dx() != 1 || b.Dy() != 1 {
		t.Errorf("size %v, want 1×1", b)
	}
}

func TestCleanPhotoRejects(t *testing.T) {
	for name, in := range map[string][]byte{"heic": heicBytes, "svg": svgBytes, "pdf": pdfBytes} {
		if _, err := CleanPhoto(in, 1600); !errors.Is(err, ErrUnsupportedPhoto) {
			t.Errorf("%s: err %v, want ErrUnsupportedPhoto", name, err)
		}
	}
	// A tiny PNG claiming enormous dimensions is refused from its header.
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 100_000)
	binary.BigEndian.PutUint32(ihdr[4:], 100_000)
	ihdr[8], ihdr[9] = 8, 2
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	chunk := append([]byte("IHDR"), ihdr...)
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := CleanPhoto(b.Bytes(), 1600); !errors.Is(err, ErrPhotoTooLarge) {
		t.Errorf("err %v, want ErrPhotoTooLarge", err)
	}
}

// orientedJPEG is a 40×20 JPEG, left half red and right half blue, with an
// APP1 Exif segment whose IFD0 holds Orientation o in the given byte order.
func orientedJPEG(t *testing.T, o uint16, bigEndian bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			c := color.RGBA{0xFF, 0, 0, 0xFF}
			if x >= 20 {
				c = color.RGBA{0, 0, 0xFF, 0xFF}
			}
			img.Set(x, y, c)
		}
	}
	var bo binary.AppendByteOrder = binary.LittleEndian
	tiff := []byte("II")
	if bigEndian {
		bo, tiff = binary.BigEndian, []byte("MM")
	}
	tiff = bo.AppendUint16(tiff, 42)
	tiff = bo.AppendUint32(tiff, 8)
	tiff = bo.AppendUint16(tiff, 1)      // one entry
	tiff = bo.AppendUint16(tiff, 0x0112) // Orientation
	tiff = bo.AppendUint16(tiff, 3)      // SHORT
	tiff = bo.AppendUint32(tiff, 1)
	tiff = bo.AppendUint16(tiff, o)
	tiff = append(tiff, 0, 0)
	tiff = bo.AppendUint32(tiff, 0) // no next IFD
	return withAPP1(t, img, append([]byte("Exif\x00\x00"), tiff...))
}

func withAPP1(t *testing.T, img image.Image, payload []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	raw := b.Bytes()
	out := append([]byte{}, raw[:2]...)
	out = append(out, append(seg, payload...)...)
	return append(out, raw[2:]...)
}

func isRed(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r>>8 > 200 && g>>8 < 60 && b>>8 < 60
}

func isBlue(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return b>>8 > 200 && r>>8 < 60 && g>>8 < 60
}

func TestCleanPhotoAppliesOrientation(t *testing.T) {
	for _, bigEndian := range []bool{false, true} {
		// 6: rotate 90° clockwise, so the left (red) half ends up on top.
		out, err := CleanPhoto(orientedJPEG(t, 6, bigEndian), 1600)
		if err != nil {
			t.Fatal(err)
		}
		img := decodeJPEG(t, out)
		if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
			t.Fatalf("big endian %v: size %v, want 20×40", bigEndian, b)
		}
		if !isRed(img.At(10, 5)) || !isBlue(img.At(10, 35)) {
			t.Errorf("big endian %v: orientation 6 not rotated clockwise", bigEndian)
		}
	}
	// 8: rotate 270° clockwise, red at the bottom.
	out, err := CleanPhoto(orientedJPEG(t, 8, false), 1600)
	if err != nil {
		t.Fatal(err)
	}
	img := decodeJPEG(t, out)
	if !isBlue(img.At(10, 5)) || !isRed(img.At(10, 35)) {
		t.Error("orientation 8 not rotated counter-clockwise")
	}
	// 3: rotate 180°, red on the right.
	out, err = CleanPhoto(orientedJPEG(t, 3, true), 1600)
	if err != nil {
		t.Fatal(err)
	}
	img = decodeJPEG(t, out)
	if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 20 {
		t.Fatalf("size %v, want 40×20", b)
	}
	if !isBlue(img.At(5, 10)) || !isRed(img.At(35, 10)) {
		t.Error("orientation 3 not rotated 180°")
	}
}

func TestCleanPhotoIgnoresBadExif(t *testing.T) {
	plain := image.NewRGBA(image.Rect(0, 0, 40, 20))
	good := orientedJPEG(t, 6, false)
	tiffStart := bytes.Index(good, []byte("Exif\x00\x00")) + 6
	for name, payload := range map[string][]byte{
		"truncated":  append([]byte("Exif\x00\x00"), good[tiffStart:tiffStart+10]...),
		"garbage":    []byte("Exif\x00\x00\xde\xad\xbe\xef garbage"),
		"bad ifd":    []byte("Exif\x00\x00II*\x00\xff\xff\xff\x7f"),
		"huge count": []byte("Exif\x00\x00MM\x00*\x00\x00\x00\x08\xff\xff\x01\x12"),
		"no tiff":    []byte("Exif\x00\x00"),
		"bad value":  append(append([]byte("Exif\x00\x00"), good[tiffStart:tiffStart+18]...), 99, 0, 0, 0, 0, 0, 0, 0),
	} {
		out, err := CleanPhoto(withAPP1(t, plain, payload), 1600)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if b := decodeJPEG(t, out).Bounds(); b.Dx() != 40 || b.Dy() != 20 {
			t.Errorf("%s: size %v, want 40×20", name, b)
		}
	}
}
