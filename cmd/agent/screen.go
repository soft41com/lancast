package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/jpeg"

	"github.com/kbinani/screenshot"
	"golang.org/x/image/draw"
)

func getPrimaryScreenSize() (int, int) {
	if screenshot.NumActiveDisplays() <= 0 {
		return 0, 0
	}
	b := screenshot.GetDisplayBounds(0)
	return b.Dx(), b.Dy()
}

// captureScreenJPEG captures the primary display, scales it cleanly to maxWidth
// while preserving aspect ratio, and returns base64-encoded JPEG along with original screen dimensions.
func captureScreenJPEG(maxWidth, quality int) (string, int, int, error) {
	var src image.Image
	var origW, origH int

	if screenshot.NumActiveDisplays() > 0 {
		bounds := screenshot.GetDisplayBounds(0)
		img, err := screenshot.CaptureRect(bounds)
		if err == nil {
			src = img
			origW = bounds.Dx()
			origH = bounds.Dy()
		}
	}

	if src == nil {
		fallbackImg, err := captureScreenFallback()
		if err != nil {
			return "", 0, 0, err
		}
		src = fallbackImg
		b := fallbackImg.Bounds()
		origW = b.Dx()
		origH = b.Dy()
	}

	if origW <= 0 || origH <= 0 {
		return "", 0, 0, errors.New("ekran görüntüsü alınamadı")
	}

	outImg := src
	if maxWidth > 0 && origW > maxWidth {
		dstW := maxWidth
		dstH := int(float64(origH) * (float64(dstW) / float64(origW)))
		if dstH < 1 {
			dstH = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
		outImg = dst
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: quality}); err != nil {
		return "", origW, origH, err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), origW, origH, nil
}
