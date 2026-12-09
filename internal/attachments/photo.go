package attachments

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// ErrUnsupportedPhoto is returned by CleanPhoto for anything but JPEG, PNG
// and WebP (HEIC/HEIF photos can't be decoded without a dependency).
var ErrUnsupportedPhoto = errors.New("attachments: unsupported photo format")

// ErrPhotoTooLarge is returned for photos claiming more than maxPhotoPixels.
var ErrPhotoTooLarge = errors.New("attachments: photo too large")

// maxPhotoPixels bounds what is decoded at all: a small file can claim huge
// dimensions and make decoding allocate gigabytes.
const maxPhotoPixels = 40_000_000

// CleanPhoto decodes a JPEG, PNG or WebP photo and re-encodes it as a JPEG
// whose longer side is at most maxSide pixels, with transparency flattened
// onto white. Only pixels survive, so EXIF data such as the GPS position
// never leaves the server with a public photo (#153). A JPEG's EXIF
// orientation is applied to the pixels, so portrait phone photos stay
// upright once the tag is gone.
func CleanPhoto(data []byte, maxSide int) ([]byte, error) {
	var decodeConfig func([]byte) (image.Config, error)
	var decode func([]byte) (image.Image, error)
	switch {
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		decodeConfig = func(b []byte) (image.Config, error) { return jpeg.DecodeConfig(bytes.NewReader(b)) }
		decode = func(b []byte) (image.Image, error) { return jpeg.Decode(bytes.NewReader(b)) }
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		decodeConfig = func(b []byte) (image.Config, error) { return png.DecodeConfig(bytes.NewReader(b)) }
		decode = func(b []byte) (image.Image, error) { return png.Decode(bytes.NewReader(b)) }
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		decodeConfig = func(b []byte) (image.Config, error) { return webp.DecodeConfig(bytes.NewReader(b)) }
		decode = func(b []byte) (image.Image, error) { return webp.Decode(bytes.NewReader(b)) }
	default:
		return nil, ErrUnsupportedPhoto
	}
	cfg, err := decodeConfig(data)
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxPhotoPixels {
		return nil, ErrPhotoTooLarge
	}
	src, err := decode(data)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if longer := max(w, h); longer > maxSide {
		scale := float64(maxSide) / float64(longer)
		w, h = max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	}
	// Drawing over white flattens transparency; JPEG has no alpha.
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if w == b.Dx() && h == b.Dy() {
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
	} else {
		draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Over, nil)
	}
	// Turned after scaling, on the small image: maxSide bounds either side.
	var img image.Image = dst
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		img = applyOrientation(dst, jpegOrientation(data))
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
