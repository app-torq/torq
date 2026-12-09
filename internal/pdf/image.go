package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
)

// ErrUnsupportedImage is returned for images other than PNG and JPEG.
var ErrUnsupportedImage = errors.New("pdf: unsupported image format")

// Largest image kept as is; bigger ones are scaled down. A logo printed at
// most 48 × 16 mm needs no more at 300 dpi (research D8).
const (
	maxImageWidth  = 600
	maxImageHeight = 200
	// maxSourcePixels bounds what is decoded at all: a small file can claim
	// huge dimensions and make decoding allocate gigabytes.
	maxSourcePixels = 40_000_000
)

// ErrImageTooLarge is returned for images with more than maxSourcePixels.
var ErrImageTooLarge = errors.New("pdf: image too large")

func checkSize(c image.Config) error {
	if c.Width <= 0 || c.Height <= 0 || int64(c.Width)*int64(c.Height) > maxSourcePixels {
		return ErrImageTooLarge
	}
	return nil
}

// Image is a picture ready to be embedded.
type Image struct {
	Width, Height int
	filter        string // "DCTDecode" or "FlateDecode"
	gray          bool   // a passed-through greyscale JPEG
	data          []byte
	alpha         []byte // Flate-compressed DeviceGray soft mask, if any
}

// NewImage prepares a PNG or JPEG for embedding, scaling it down when it is
// larger than the logo needs.
func NewImage(data []byte) (*Image, error) {
	return newImage(data, maxImageWidth, maxImageHeight)
}

// maxPhotoSide bounds a vehicle photo, printed at most 40 × 30 mm (#153).
const maxPhotoSide = 800

// NewPhoto prepares a vehicle photo for embedding, scaled to fit 800 × 800.
// A small JPEG is embedded byte for byte, metadata included, so callers pass
// only photos they have already re-encoded (attachments.CleanPhoto).
func NewPhoto(data []byte) (*Image, error) {
	return newImage(data, maxPhotoSide, maxPhotoSide)
}

func newImage(data []byte, maxW, maxH int) (*Image, error) {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if err := checkSize(cfg); err != nil {
			return nil, err
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		return fromImage(shrink(img, maxW, maxH)), nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if err := checkSize(cfg); err != nil {
			return nil, err
		}
		if cfg.ColorModel != nil && cfg.Width <= maxW && cfg.Height <= maxH && isRGBorGray(data) {
			return &Image{Width: cfg.Width, Height: cfg.Height, filter: "DCTDecode", data: data, gray: cfg.ColorModel == color.GrayModel}, nil
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		var out bytes.Buffer
		small := shrink(img, maxW, maxH)
		if err := jpeg.Encode(&out, small, &jpeg.Options{Quality: 90}); err != nil {
			return nil, err
		}
		b := small.Bounds()
		return &Image{Width: b.Dx(), Height: b.Dy(), filter: "DCTDecode", data: out.Bytes()}, nil
	}
	return nil, ErrUnsupportedImage
}

// isRGBorGray reports whether a JPEG has 1 or 3 components; CMYK JPEGs are
// re-encoded, since passing them through would need an inverted Decode array.
func isRGBorGray(data []byte) bool {
	for i := 2; i+9 < len(data); {
		if data[i] != 0xFF {
			return false
		}
		marker := data[i+1]
		size := int(data[i+2])<<8 | int(data[i+3])
		if marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC {
			c := data[i+9]
			return c == 1 || c == 3
		}
		i += 2 + size
	}
	return false
}

// shrink scales img to fit maxW × maxH, keeping its aspect ratio; smaller
// images are returned unchanged.
func shrink(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return img
	}
	scale := min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	nw, nh := max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
	dst := image.NewNRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// fromImage stores img as 8-bit RGB with an alpha soft mask when any pixel
// isn't opaque.
func fromImage(img image.Image) *Image {
	b := img.Bounds()
	rgb := make([]byte, 0, b.Dx()*b.Dy()*3)
	alpha := make([]byte, 0, b.Dx()*b.Dy())
	transparent := false
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			// NRGBA keeps colours apart from alpha, as the soft mask needs.
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if c.A < 0xFF {
				transparent = true
			}
			rgb = append(rgb, c.R, c.G, c.B)
			alpha = append(alpha, c.A)
		}
	}
	out := &Image{Width: b.Dx(), Height: b.Dy(), filter: "FlateDecode", data: deflate(rgb)}
	if transparent {
		out.alpha = deflate(alpha)
	}
	return out
}

// write emits the image (and its mask) and returns the object number.
func (img *Image) write(w *writer) int {
	n := w.alloc()
	smask := ""
	if img.alpha != nil {
		m := w.alloc()
		w.stream(m, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode",
			img.Width, img.Height), img.alpha)
		smask = fmt.Sprintf(" /SMask %d 0 R", m)
	}
	cs := "/DeviceRGB"
	if img.gray {
		cs = "/DeviceGray"
	}
	w.stream(n, fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace %s /BitsPerComponent 8 /Filter /%s%s",
		img.Width, img.Height, cs, img.filter, smask), img.data)
	return n
}
