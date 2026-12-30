package compress

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

func toNRGBA(img image.Image) *image.NRGBA {
	if nrgba, ok := img.(*image.NRGBA); ok && nrgba.Bounds().Min == (image.Point{}) {
		return nrgba
	}
	// Fast copy for opaque *image.RGBA (common JPEG/BMP output) avoiding draw.Draw overhead.
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
	}
	b := img.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// analyzeAlphaAndColors uses a 512-byte stack bitset (0 heap allocations) instead of a Go map.
func analyzeAlphaAndColors(img *image.NRGBA) (hasAlpha bool, approxUniqueColors int) {
	var seen [64]uint64 // 4096-bit RGB444 presence bitset on stack
	pix := img.Pix
	nPx := len(pix) / 4
	stepPx := max(1, nPx/16000)

	// Fast pass for alpha & sampled 12-bit color diversity.
	for i := 0; i < nPx; i++ {
		off := i * 4
		a := pix[off+3]
		if a < 250 {
			hasAlpha = true
		}
		if i%stepPx == 0 && a >= 128 {
			key := (uint16(pix[off]>>4) << 8) | (uint16(pix[off+1]>>4) << 4) | uint16(pix[off+2]>>4)
			word := key >> 6
			bit := uint64(1) << (key & 63)
			if seen[word]&bit == 0 {
				seen[word] |= bit
				approxUniqueColors++
			}
		}
	}
	return hasAlpha, approxUniqueColors
}

func encodePNG8(img *image.NRGBA, maxColors int, dither bool) ([]byte, error) {
	pal := BuildMedianCutPalette([]*image.NRGBA{img}, min(maxColors, 255))
	mapper := acquirePaletteMapper(pal)
	palImg := QuantizeNRGBAToPaletted(img, pal, mapper, dither)
	releasePaletteMapper(mapper)

	var buf bytes.Buffer
	buf.Grow(min(len(palImg.Pix)/2, 64*1024))
	enc := png.Encoder{CompressionLevel: png.DefaultCompression}
	if err := enc.Encode(&buf, palImg); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeJPEGToBudget(img *image.NRGBA, hasAlpha bool, initialQuality, maxBytes int) ([]byte, int, error) {
	var opaque *image.RGBA
	if !hasAlpha {
		// Zero-copy *image.RGBA alias unlocks Go stdlib's fast rgbaToYCbCr JPEG encoder path!
		opaque = &image.RGBA{Pix: img.Pix, Stride: img.Stride, Rect: img.Rect}
	} else {
		// Fast direct composite over white (avoiding slow generic draw.Over).
		b := img.Bounds()
		opaque = image.NewRGBA(b)
		srcPix, dstPix := img.Pix, opaque.Pix
		for off := 0; off+3 < len(srcPix); off += 4 {
			a := uint32(srcPix[off+3])
			if a == 255 {
				dstPix[off] = srcPix[off]
				dstPix[off+1] = srcPix[off+1]
				dstPix[off+2] = srcPix[off+2]
				dstPix[off+3] = 255
			} else {
				invA := 255 - a
				dstPix[off] = uint8((uint32(srcPix[off])*a + 255*invA) / 255)
				dstPix[off+1] = uint8((uint32(srcPix[off+1])*a + 255*invA) / 255)
				dstPix[off+2] = uint8((uint32(srcPix[off+2])*a + 255*invA) / 255)
				dstPix[off+3] = 255
			}
		}
	}

	q := initialQuality
	var best []byte
	passes := 0
	for q >= 38 {
		passes++
		var buf bytes.Buffer
		buf.Grow(32 * 1024)
		if err := jpeg.Encode(&buf, opaque, &jpeg.Options{Quality: q}); err != nil {
			return nil, passes, err
		}
		best = buf.Bytes()
		if maxBytes <= 0 || len(best) <= maxBytes {
			break
		}
		q -= 10
	}
	return best, passes, nil
}

// compressStaticPipeline compresses PNG, JPEG, WebP, BMP and single-frame GIF stickers.
func compressStaticPipeline(raw []byte, opts Options) (*Result, error) {
	opts = opts.Normalized()

	// Ultra-fast header-only pass-through for already-tiny native stickers (<= 24 KB & within MaxEdge).
	if !opts.ForceRecompress && len(raw) <= 24*1024 && (opts.MaxBytes <= 0 || len(raw) <= opts.MaxBytes) {
		if cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil &&
			(fmtName == "png" || fmtName == "jpeg") &&
			(opts.MaxEdge <= 0 || (cfg.Width <= opts.MaxEdge && cfg.Height <= opts.MaxEdge)) {
			copied := append([]byte(nil), raw...)
			ext, mime := ".png", "image/png"
			if fmtName == "jpeg" {
				ext, mime = ".jpg", "image/jpeg"
			}
			return &Result{
				Data:            copied,
				Format:          fmtName,
				Ext:             ext,
				MIME:            mime,
				Animated:        false,
				OriginalBytes:   len(raw),
				CompressedBytes: len(copied),
				OriginalWidth:   cfg.Width,
				OriginalHeight:  cfg.Height,
				Width:           cfg.Width,
				Height:          cfg.Height,
				OriginalFrames:  1,
				Frames:          1,
				Passes:          0,
			}, nil
		}
	}

	srcImg, srcFmt, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	origB := srcImg.Bounds()
	origW, origH := origB.Dx(), origB.Dy()
	nrgba := toNRGBA(srcImg)
	srcImg = nil

	dstW, dstH := targetDimensions(origW, origH, opts.MaxEdge)
	scaled := resizeNRGBA(nrgba, dstW, dstH)

	var outBytes []byte
	var outFmt, outExt, outMIME string
	passes := 1

	// JPEGs are always opaque photographs: skip alpha/color histogram scan and PNG-8 fallback completely.
	if srcFmt == "jpeg" {
		jpgBytes, p, err := encodeJPEGToBudget(scaled, false, opts.JPEGQuality, opts.MaxBytes)
		if err != nil {
			return nil, err
		}
		passes = p
		outBytes = jpgBytes
		outFmt, outExt, outMIME = "jpeg", ".jpg", "image/jpeg"
	} else {
		hasAlpha, uniqueBuckets := analyzeAlphaAndColors(scaled)
		if hasAlpha || (srcFmt == "png" && uniqueBuckets <= 380) {
			if opts.PNGQuantize {
				outBytes, err = encodePNG8(scaled, opts.MaxColors, opts.OrderedDither)
				// Only check lossless PNG when quantized output didn't shrink well (e.g. smooth synthetic gradients).
				if err != nil || len(outBytes) > len(raw)/2 {
					var losslessBuf bytes.Buffer
					enc := png.Encoder{CompressionLevel: png.DefaultCompression}
					if err2 := enc.Encode(&losslessBuf, scaled); err2 == nil && (err != nil || losslessBuf.Len() < len(outBytes)) {
						outBytes = losslessBuf.Bytes()
						err = nil
					}
				}
			} else {
				var buf bytes.Buffer
				enc := png.Encoder{CompressionLevel: png.DefaultCompression}
				err = enc.Encode(&buf, scaled)
				outBytes = buf.Bytes()
			}
			if err != nil {
				return nil, err
			}
			outFmt, outExt, outMIME = "png", ".png", "image/png"

			if opts.MaxBytes > 0 && len(outBytes) > opts.MaxBytes {
				passes++
				smallerW, smallerH := targetDimensions(dstW, dstH, max(160, int(float64(max(dstW, dstH))*0.78)))
				smaller := resizeNRGBA(scaled, smallerW, smallerH)
				if b2, err2 := encodePNG8(smaller, max(64, opts.MaxColors/2), false); err2 == nil {
					outBytes = b2
					dstW, dstH = smallerW, smallerH
				}
			}
		} else {
			jpgBytes, p, err := encodeJPEGToBudget(scaled, hasAlpha, opts.JPEGQuality, opts.MaxBytes)
			if err != nil {
				return nil, err
			}
			passes = p
			outBytes = jpgBytes
			outFmt, outExt, outMIME = "jpeg", ".jpg", "image/jpeg"

			if opts.PNGQuantize && uniqueBuckets <= 220 {
				if pngBytes, err2 := encodePNG8(scaled, opts.MaxColors, false); err2 == nil && len(pngBytes) < len(outBytes) {
					outBytes = pngBytes
					outFmt, outExt, outMIME = "png", ".png", "image/png"
				}
			}
		}
	}

	if (srcFmt == "png" || srcFmt == "jpeg" || srcFmt == "gif") &&
		len(raw) < len(outBytes) &&
		(opts.MaxBytes <= 0 || len(raw) <= opts.MaxBytes) &&
		(opts.MaxEdge <= 0 || (origW <= opts.MaxEdge && origH <= opts.MaxEdge)) {
		outBytes = append([]byte(nil), raw...)
		dstW, dstH = origW, origH
		switch srcFmt {
		case "png":
			outFmt, outExt, outMIME = "png", ".png", "image/png"
		case "jpeg":
			outFmt, outExt, outMIME = "jpeg", ".jpg", "image/jpeg"
		case "gif":
			outFmt, outExt, outMIME = "gif", ".gif", "image/gif"
		}
	}

	return &Result{
		Data:            outBytes,
		Format:          outFmt,
		Ext:             outExt,
		MIME:            outMIME,
		Animated:        false,
		OriginalBytes:   len(raw),
		CompressedBytes: len(outBytes),
		OriginalWidth:   origW,
		OriginalHeight:  origH,
		Width:           dstW,
		Height:          dstH,
		OriginalFrames:  1,
		Frames:          1,
		Passes:          passes,
	}, nil
}
