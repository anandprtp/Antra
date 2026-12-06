package tag

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // covers from some services are WebP
)

const (
	defaultJPEGQuality = 90
	maxCoverSide       = 12000
	maxCoverPixels     = 64_000_000
)

// ProcessCover prepares artwork for embedding: capped to maxEdge on the
// longest side (0 = no cap), as PNG when png is set else JPEG at quality.
// When the image is already in the target format, within the cap and the
// quality is the default, the original bytes are returned untouched.
func ProcessCover(raw []byte, maxEdge int, png bool, quality int) (Cover, error) {
	if len(raw) == 0 {
		return Cover{}, errors.New("tag: empty cover")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return Cover{}, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Cover{}, errors.New("tag: cover has no size")
	}
	// A small file can declare a huge canvas; refuse before decoding allocates it.
	if cfg.Width > maxCoverSide || cfg.Height > maxCoverSide || int64(cfg.Width)*int64(cfg.Height) > maxCoverPixels {
		return Cover{}, fmt.Errorf("tag: cover too large (%dx%d)", cfg.Width, cfg.Height)
	}
	if quality < 1 || quality > 100 {
		quality = defaultJPEGQuality
	}
	target := "jpeg"
	if png {
		target = "png"
	}
	oversize := maxEdge > 0 && max(cfg.Width, cfg.Height) > maxEdge
	if format == target && !oversize && (png || quality == defaultJPEGQuality) {
		return Cover{Data: raw, MIME: "image/" + format, W: cfg.Width, H: cfg.Height, Depth: depthOf(cfg.ColorModel, format)}, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return Cover{}, err
	}
	if oversize {
		w, h := cfg.Width, cfg.Height
		if w >= h {
			w, h = maxEdge, max(1, (h*maxEdge+w/2)/w)
		} else {
			w, h = max(1, (w*maxEdge+h/2)/h), maxEdge
		}
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		img = dst
	}
	b := img.Bounds()
	var out bytes.Buffer
	if png {
		alpha := hasAlpha(img) // png writes RGB without alpha when the image is opaque
		if err := (&pngEncoder).Encode(&out, img); err != nil {
			return Cover{}, err
		}
		d := 24
		if alpha {
			d = 32
		}
		return Cover{Data: out.Bytes(), MIME: "image/png", W: b.Dx(), H: b.Dy(), Depth: d}, nil
	}
	if hasAlpha(img) { // JPEG has no alpha: flatten onto white, not black
		flat := image.NewRGBA(b)
		draw.Draw(flat, b, image.White, image.Point{}, draw.Src)
		draw.Draw(flat, b, img, b.Min, draw.Over)
		img = flat
	}
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return Cover{}, err
	}
	return Cover{Data: out.Bytes(), MIME: "image/jpeg", W: b.Dx(), H: b.Dy(), Depth: 24}, nil
}

var pngEncoder = png.Encoder{CompressionLevel: png.BestCompression}

func hasAlpha(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return !o.Opaque()
	}
	return true
}

// depthOf is the bits per pixel for the FLAC picture block (Python: 32 PNG with alpha, else 24).
func depthOf(m color.Model, format string) int {
	if format == "png" {
		switch m {
		case color.NRGBAModel, color.RGBAModel, color.NRGBA64Model, color.RGBA64Model:
			return 32
		}
	}
	return 24
}
