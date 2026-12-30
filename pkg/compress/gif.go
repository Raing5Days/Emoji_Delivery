package compress

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"runtime"
	"sync"
)

type fullFrame struct {
	img     *image.NRGBA
	delayCs int // GIF delay in 1/100s (centiseconds)
}

func cloneNRGBA(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

func clearNRGBARect(canvas *image.NRGBA, r image.Rectangle) {
	r = r.Intersect(canvas.Bounds())
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		rowOff := (y-canvas.Rect.Min.Y)*canvas.Stride + (r.Min.X-canvas.Rect.Min.X)*4
		endOff := rowOff + r.Dx()*4
		clear(canvas.Pix[rowOff:endOff])
	}
}

// compositePalettedOverNRGBA directly composites a GIF paletted sub-frame over an NRGBA canvas
// without Go stdlib draw.Draw's generic interface At().RGBA() fallback (~25x faster).
func compositePalettedOverNRGBA(canvas *image.NRGBA, src *image.Paletted) (sawTransparent bool) {
	var palRGBA [256][4]uint8
	nPal := min(len(src.Palette), 256)
	for i := 0; i < nPal; i++ {
		if c, ok := src.Palette[i].(color.RGBA); ok {
			palRGBA[i] = [4]uint8{c.R, c.G, c.B, c.A}
		} else {
			r, g, b, a := src.Palette[i].RGBA()
			palRGBA[i] = [4]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(a >> 8)}
		}
		if palRGBA[i][3] < 128 {
			sawTransparent = true
		}
	}

	b := src.Bounds().Intersect(canvas.Bounds())
	if b.Empty() {
		return sawTransparent
	}
	cMinX, cMinY := canvas.Rect.Min.X, canvas.Rect.Min.Y
	sMinX, sMinY := src.Rect.Min.X, src.Rect.Min.Y
	cPix, cStride := canvas.Pix, canvas.Stride
	sPix, sStride := src.Pix, src.Stride

	for y := b.Min.Y; y < b.Max.Y; y++ {
		cRow := (y-cMinY)*cStride + (b.Min.X-cMinX)*4
		sRow := (y-sMinY)*sStride + (b.Min.X - sMinX)
		width := b.Max.X - b.Min.X
		for x := 0; x < width; x++ {
			col := palRGBA[sPix[sRow+x]]
			if col[3] == 0 {
				continue
			}
			off := cRow + x*4
			if col[3] == 255 {
				cPix[off] = col[0]
				cPix[off+1] = col[1]
				cPix[off+2] = col[2]
				cPix[off+3] = 255
			} else {
				a := uint32(col[3])
				invA := 255 - a
				cPix[off] = uint8((uint32(col[0])*a + uint32(cPix[off])*invA) / 255)
				cPix[off+1] = uint8((uint32(col[1])*a + uint32(cPix[off+1])*invA) / 255)
				cPix[off+2] = uint8((uint32(col[2])*a + uint32(cPix[off+2])*invA) / 255)
				cPix[off+3] = uint8(min(255, a+(uint32(cPix[off+3])*invA)/255))
			}
		}
	}
	return sawTransparent
}

type gifHeaderMeta struct {
	width, height int
	frames        int
	minDelayCs    int
}

// sniffGIFMeta scans GIF block headers without LZW decompression (~10µs, 0 allocs)
// so already-compliant stickers bypass full decode + re-encode entirely.
func sniffGIFMeta(raw []byte) (gifHeaderMeta, bool) {
	if len(raw) < 13 || (!bytes.HasPrefix(raw, []byte("GIF89a")) && !bytes.HasPrefix(raw, []byte("GIF87a"))) {
		return gifHeaderMeta{}, false
	}
	w := int(binary.LittleEndian.Uint16(raw[6:8]))
	h := int(binary.LittleEndian.Uint16(raw[8:10]))
	if w <= 0 || h <= 0 {
		return gifHeaderMeta{}, false
	}
	packed := raw[10]
	pos := 13
	if packed&0x80 != 0 {
		gctSize := 3 * (1 << ((packed & 0x07) + 1))
		pos += gctSize
	}
	if pos > len(raw) {
		return gifHeaderMeta{}, false
	}

	skipSubBlocks := func() bool {
		for {
			if pos >= len(raw) {
				return false
			}
			sz := int(raw[pos])
			pos++
			if sz == 0 {
				return true
			}
			pos += sz
			if pos > len(raw) {
				return false
			}
		}
	}

	meta := gifHeaderMeta{width: w, height: h, minDelayCs: 1 << 20}
	curDelay := 10
	for pos < len(raw) {
		sep := raw[pos]
		pos++
		switch sep {
		case 0x3B: // Trailer
			if meta.frames == 0 {
				return gifHeaderMeta{}, false
			}
			return meta, true
		case 0x21: // Extension
			if pos >= len(raw) {
				return gifHeaderMeta{}, false
			}
			label := raw[pos]
			pos++
			if label == 0xF9 && pos+5 < len(raw) && raw[pos] == 4 {
				d := int(binary.LittleEndian.Uint16(raw[pos+2 : pos+4]))
				if d <= 1 {
					d = 10
				}
				curDelay = d
				pos += 6 // block size(1) + 4 bytes + terminator(1)
				continue
			}
			if !skipSubBlocks() {
				return gifHeaderMeta{}, false
			}
		case 0x2C: // Image Descriptor
			if pos+9 > len(raw) {
				return gifHeaderMeta{}, false
			}
			imgPacked := raw[pos+8]
			pos += 9
			if imgPacked&0x80 != 0 {
				lctSize := 3 * (1 << ((imgPacked & 0x07) + 1))
				pos += lctSize
			}
			if pos >= len(raw) {
				return gifHeaderMeta{}, false
			}
			pos++ // LZW minimum code size
			if !skipSubBlocks() {
				return gifHeaderMeta{}, false
			}
			meta.frames++
			if curDelay < meta.minDelayCs {
				meta.minDelayCs = curDelay
			}
			curDelay = 10
		default:
			return gifHeaderMeta{}, false
		}
	}
	if meta.frames > 0 {
		return meta, true
	}
	return gifHeaderMeta{}, false
}

// reconstructFullFrames composites GIF sub-frames and disposal modes into full-canvas NRGBA frames
// while immediately folding frames faster than maxFPS to halve intermediate peak memory.
func reconstructFullFrames(g *gif.GIF, maxFPS int) ([]fullFrame, int, int, bool, error) {
	if len(g.Image) == 0 {
		return nil, 0, 0, false, fmt.Errorf("gif contains no frames")
	}
	w, h := g.Config.Width, g.Config.Height
	for _, fr := range g.Image {
		b := fr.Bounds()
		if b.Max.X > w {
			w = b.Max.X
		}
		if b.Max.Y > h {
			h = b.Max.Y
		}
	}
	if w <= 0 || h <= 0 {
		return nil, 0, 0, false, fmt.Errorf("invalid gif dimensions %dx%d", w, h)
	}

	minIntervalCs := 2
	if maxFPS > 0 && maxFPS < 50 {
		minIntervalCs = max(2, int(math.Round(100.0/float64(maxFPS))))
	}

	canvasRect := image.Rect(0, 0, w, h)
	canvas := image.NewNRGBA(canvasRect)
	frames := make([]fullFrame, 0, len(g.Image))
	pendingDelay := 0
	hasAnyTransparency := false

	for i, palImg := range g.Image {
		var disposal byte
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		var prevSnapshot *image.NRGBA
		if disposal == gif.DisposalPrevious {
			prevSnapshot = cloneNRGBA(canvas)
		}

		if compositePalettedOverNRGBA(canvas, palImg) {
			hasAnyTransparency = true
		}

		delay := 10
		if i < len(g.Delay) {
			delay = g.Delay[i]
		}
		if delay <= 1 {
			delay = 10
		}

		if len(frames) == 0 {
			frames = append(frames, fullFrame{
				img:     cloneNRGBA(canvas),
				delayCs: delay,
			})
		} else if frames[len(frames)-1].delayCs+pendingDelay < minIntervalCs {
			// Skip cloning intermediate frame that will be decimated by maxFPS anyway!
			pendingDelay += delay
		} else {
			frames[len(frames)-1].delayCs += pendingDelay
			pendingDelay = 0
			frames = append(frames, fullFrame{
				img:     cloneNRGBA(canvas),
				delayCs: delay,
			})
		}

		switch disposal {
		case gif.DisposalBackground:
			hasAnyTransparency = true
			clearNRGBARect(canvas, palImg.Bounds())
		case gif.DisposalPrevious:
			if prevSnapshot != nil {
				canvas = prevSnapshot
			}
		}
	}
	if pendingDelay > 0 && len(frames) > 0 {
		frames[len(frames)-1].delayCs += pendingDelay
	}
	return frames, w, h, hasAnyTransparency, nil
}

func frameMeanL1Diff(a, b *image.NRGBA) float64 {
	if len(a.Pix) != len(b.Pix) || len(a.Pix) == 0 {
		return 255
	}
	var total uint64
	var count uint64
	aPix, bPix := a.Pix, b.Pix
	for off := 0; off+3 < len(aPix); off += 16 {
		dr := absInt(int(aPix[off]) - int(bPix[off]))
		dg := absInt(int(aPix[off+1]) - int(bPix[off+1]))
		db := absInt(int(aPix[off+2]) - int(bPix[off+2]))
		da := absInt(int(aPix[off+3]) - int(bPix[off+3]))
		total += uint64(dr + dg + db + da)
		count += 4
	}
	if count == 0 {
		return 0
	}
	return float64(total) / float64(count)
}

// decimateFrames drops redundant frames to honor maxFPS and merges near-identical neighbors,
// folding dropped delays into kept frames so playback duration stays exact.
func decimateFrames(frames []fullFrame, maxFPS int, dupMeanThreshold float64) []fullFrame {
	if len(frames) <= 1 {
		return frames
	}
	minIntervalCs := 2
	if maxFPS > 0 && maxFPS < 50 {
		minIntervalCs = max(2, int(math.Round(100.0/float64(maxFPS))))
	}

	kept := make([]fullFrame, 0, len(frames))
	kept = append(kept, frames[0])
	pendingDelay := 0

	for i := 1; i < len(frames); i++ {
		cur := frames[i]
		last := &kept[len(kept)-1]

		if last.delayCs+pendingDelay < minIntervalCs {
			pendingDelay += cur.delayCs
			continue
		}

		if dupMeanThreshold > 0 && frameMeanL1Diff(last.img, cur.img) <= dupMeanThreshold {
			last.delayCs += pendingDelay + cur.delayCs
			pendingDelay = 0
			continue
		}

		last.delayCs += pendingDelay
		pendingDelay = 0
		kept = append(kept, cur)
	}
	if pendingDelay > 0 && len(kept) > 0 {
		kept[len(kept)-1].delayCs += pendingDelay
	}
	return kept
}

func targetDimensions(w, h, maxEdge int) (int, int) {
	if maxEdge <= 0 || (w <= maxEdge && h <= maxEdge) {
		return w, h
	}
	if w >= h {
		nh := max(1, int(math.Round(float64(h)*float64(maxEdge)/float64(w))))
		return maxEdge, nh
	}
	nw := max(1, int(math.Round(float64(w)*float64(maxEdge)/float64(h))))
	return nw, maxEdge
}

// resizeNRGBA performs fast fixed-point bilinear scaling directly on NRGBA Pix (~15x faster than CatmullRom).
func resizeNRGBA(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	srcW := src.Bounds().Dx()
	srcH := src.Bounds().Dy()
	if srcW == dstW && srcH == dstH {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	if srcW <= 0 || srcH <= 0 || dstW <= 0 || dstH <= 0 {
		return dst
	}

	// Precompute X source offsets and 8-bit fractional weights once for the entire image.
	xIdx0 := make([]int, dstW)
	xIdx1 := make([]int, dstW)
	xW1 := make([]uint32, dstW)
	scaleX := float64(srcW) / float64(dstW)
	maxSrcX := srcW - 1
	for x := 0; x < dstW; x++ {
		fx := (float64(x)+0.5)*scaleX - 0.5
		if fx < 0 {
			fx = 0
		}
		ix := int(fx)
		if ix >= maxSrcX {
			xIdx0[x] = maxSrcX * 4
			xIdx1[x] = maxSrcX * 4
			xW1[x] = 0
		} else {
			xIdx0[x] = ix * 4
			xIdx1[x] = (ix + 1) * 4
			xW1[x] = uint32((fx - float64(ix)) * 256.0)
		}
	}

	srcPix, srcStride := src.Pix, src.Stride
	dstPix, dstStride := dst.Pix, dst.Stride
	scaleY := float64(srcH) / float64(dstH)
	maxSrcY := srcH - 1

	for y := 0; y < dstH; y++ {
		fy := (float64(y)+0.5)*scaleY - 0.5
		if fy < 0 {
			fy = 0
		}
		iy := int(fy)
		var yOff0, yOff1 int
		var wy1 uint32
		if iy >= maxSrcY {
			yOff0 = maxSrcY * srcStride
			yOff1 = yOff0
			wy1 = 0
		} else {
			yOff0 = iy * srcStride
			yOff1 = (iy + 1) * srcStride
			wy1 = uint32((fy - float64(iy)) * 256.0)
		}
		wy0 := 256 - wy1
		dRow := y * dstStride

		for x := 0; x < dstW; x++ {
			wx1 := xW1[x]
			wx0 := 256 - wx1
			p00 := yOff0 + xIdx0[x]
			p10 := yOff0 + xIdx1[x]
			p01 := yOff1 + xIdx0[x]
			p11 := yOff1 + xIdx1[x]

			w00 := wx0 * wy0
			w10 := wx1 * wy0
			w01 := wx0 * wy1
			w11 := wx1 * wy1

			doff := dRow + x*4
			dstPix[doff] = uint8((uint32(srcPix[p00])*w00 + uint32(srcPix[p10])*w10 + uint32(srcPix[p01])*w01 + uint32(srcPix[p11])*w11 + 32768) >> 16)
			dstPix[doff+1] = uint8((uint32(srcPix[p00+1])*w00 + uint32(srcPix[p10+1])*w10 + uint32(srcPix[p01+1])*w01 + uint32(srcPix[p11+1])*w11 + 32768) >> 16)
			dstPix[doff+2] = uint8((uint32(srcPix[p00+2])*w00 + uint32(srcPix[p10+2])*w10 + uint32(srcPix[p01+2])*w01 + uint32(srcPix[p11+2])*w11 + 32768) >> 16)
			dstPix[doff+3] = uint8((uint32(srcPix[p00+3])*w00 + uint32(srcPix[p10+3])*w10 + uint32(srcPix[p01+3])*w01 + uint32(srcPix[p11+3])*w11 + 32768) >> 16)
		}
	}
	return dst
}

func scaleFrames(decimated []fullFrame, dstW, dstH int) []fullFrame {
	scaled := make([]fullFrame, len(decimated))
	if len(decimated) < 4 || (decimated[0].img.Bounds().Dx() == dstW && decimated[0].img.Bounds().Dy() == dstH) {
		for i, fr := range decimated {
			scaled[i] = fullFrame{
				img:     resizeNRGBA(fr.img, dstW, dstH),
				delayCs: fr.delayCs,
			}
		}
		return scaled
	}

	workers := min(len(decimated), max(2, runtime.GOMAXPROCS(0)/2))
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(workerID int) {
			defer wg.Done()
			for i := workerID; i < len(decimated); i += workers {
				scaled[i] = fullFrame{
					img:     resizeNRGBA(decimated[i].img, dstW, dstH),
					delayCs: decimated[i].delayCs,
				}
			}
		}(w)
	}
	wg.Wait()
	return scaled
}

func hasOpaqueToTransparentTransition(frames []*image.NRGBA) bool {
	if len(frames) <= 1 {
		return false
	}
	for i := 1; i < len(frames); i++ {
		prev := frames[i-1].Pix
		cur := frames[i].Pix
		for off := 3; off < len(cur) && off < len(prev); off += 4 {
			if prev[off] >= 128 && cur[off] < 128 {
				return true
			}
		}
	}
	return false
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// encodeOptimizedGIF encodes scaled full frames using adaptive RGB555 histogram Median-Cut quantization,
// inter-frame transparency delta masking and tight dirty-rectangle cropping.
func encodeOptimizedGIF(frames []fullFrame, loopCount int, hasTransparency bool, opts Options) ([]byte, int, int, error) {
	w := frames[0].img.Bounds().Dx()
	h := frames[0].img.Bounds().Dy()

	imgs := make([]*image.NRGBA, len(frames))
	for i := range frames {
		imgs[i] = frames[i].img
	}

	pal := BuildMedianCutPalette(imgs, opts.MaxColors)
	mapper := acquirePaletteMapper(pal)
	defer releasePaletteMapper(mapper)

	cutoutClearing := hasTransparency && hasOpaqueToTransparentTransition(imgs)

	outGIF := &gif.GIF{
		Image:     make([]*image.Paletted, 0, len(frames)),
		Delay:     make([]int, 0, len(frames)),
		Disposal:  make([]byte, 0, len(frames)),
		LoopCount: loopCount,
		Config: image.Config{
			ColorModel: pal,
			Width:      w,
			Height:     h,
		},
	}

	if cutoutClearing {
		for _, fr := range frames {
			p := QuantizeNRGBAToPaletted(fr.img, pal, mapper, opts.OrderedDither)
			outGIF.Image = append(outGIF.Image, p)
			outGIF.Delay = append(outGIF.Delay, fr.delayCs)
			outGIF.Disposal = append(outGIF.Disposal, gif.DisposalBackground)
		}
	} else {
		// Reuse a single displayed canvas and single delta buffer across all frames (zero per-frame allocs).
		displayed := make([]uint8, w*h)
		deltaBuf := make([]uint8, w*h)
		tolSum := opts.DeltaTolerance * 3
		palR, palG, palB := &mapper.palR, &mapper.palG, &mapper.palB

		for fi, fr := range frames {
			if fi == 0 {
				p0 := QuantizeNRGBAToPaletted(fr.img, pal, mapper, opts.OrderedDither)
				copy(displayed, p0.Pix)
				outGIF.Image = append(outGIF.Image, p0)
				outGIF.Delay = append(outGIF.Delay, fr.delayCs)
				outGIF.Disposal = append(outGIF.Disposal, gif.DisposalNone)
				continue
			}

			minX, minY := w, h
			maxX, maxY := -1, -1

			src := fr.img
			srcPix := src.Pix
			srcStride := src.Stride
			dither := opts.OrderedDither

			for y := 0; y < h; y++ {
				srcRow := y * srcStride
				rowIdx := y * w
				bayerRow := bayer4x4[y&3]
				for x := 0; x < w; x++ {
					off := srcRow + x*4
					pos := rowIdx + x
					if srcPix[off+3] < 128 {
						deltaBuf[pos] = 0
						continue
					}
					r, g, b := int(srcPix[off]), int(srcPix[off+1]), int(srcPix[off+2])
					prevIdx := displayed[pos]
					if prevIdx > 0 {
						if absInt(r-palR[prevIdx])+absInt(g-palG[prevIdx])+absInt(b-palB[prevIdx]) <= tolSum {
							deltaBuf[pos] = 0
							continue
						}
					}

					var newIdx uint8
					if dither {
						shift := bayerRow[x&3]
						newIdx = mapper.IndexOpaque(clampByte(r+shift), clampByte(g+shift), clampByte(b+shift))
					} else {
						newIdx = mapper.IndexOpaque(uint8(r), uint8(g), uint8(b))
					}
					if newIdx == prevIdx {
						deltaBuf[pos] = 0
						continue
					}

					deltaBuf[pos] = newIdx
					displayed[pos] = newIdx
					if x < minX {
						minX = x
					}
					if x > maxX {
						maxX = x
					}
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
				}
			}

			var sub *image.Paletted
			if maxX < minX || maxY < minY {
				sub = image.NewPaletted(image.Rect(0, 0, 1, 1), pal)
				sub.Pix[0] = 0
			} else {
				rect := image.Rect(minX, minY, maxX+1, maxY+1)
				sub = image.NewPaletted(rect, pal)
				subW := rect.Dx()
				for y := minY; y <= maxY; y++ {
					copy(sub.Pix[(y-minY)*sub.Stride:(y-minY)*sub.Stride+subW], deltaBuf[y*w+minX:y*w+minX+subW])
				}
			}

			outGIF.Image = append(outGIF.Image, sub)
			outGIF.Delay = append(outGIF.Delay, fr.delayCs)
			outGIF.Disposal = append(outGIF.Disposal, gif.DisposalNone)
		}
	}

	var buf bytes.Buffer
	buf.Grow(min(w*h*len(frames)/2, 256*1024))
	if err := gif.EncodeAll(&buf, outGIF); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}

// compressGIFPipeline runs the 5-stage animated GIF compression with header fast-path
// and predictive budget-fitting loop.
func compressGIFPipeline(raw []byte, opts Options) (*Result, error) {
	opts = opts.Normalized()

	// Ultra-fast header-only pass-through: if GIF already meets byte, dimension and FPS budgets,
	// skip LZW decode + re-quantize + re-encode entirely (~1000x faster, zero quality loss).
	if !opts.ForceRecompress && opts.MaxBytes > 0 && len(raw) <= opts.MaxBytes {
		if meta, ok := sniffGIFMeta(raw); ok && meta.frames > 1 {
			minIntervalCs := 2
			if opts.MaxFPS > 0 && opts.MaxFPS < 50 {
				minIntervalCs = max(2, int(math.Round(100.0/float64(opts.MaxFPS))))
			}
			edgeOK := opts.MaxEdge <= 0 || (meta.width <= opts.MaxEdge && meta.height <= opts.MaxEdge)
			fpsOK := meta.minDelayCs >= minIntervalCs
			if edgeOK && fpsOK {
				copied := append([]byte(nil), raw...)
				return &Result{
					Data:            copied,
					Format:          "gif",
					Ext:             ".gif",
					MIME:            "image/gif",
					Animated:        true,
					OriginalBytes:   len(raw),
					CompressedBytes: len(copied),
					OriginalWidth:   meta.width,
					OriginalHeight:  meta.height,
					Width:           meta.width,
					Height:          meta.height,
					OriginalFrames:  meta.frames,
					Frames:          meta.frames,
					Passes:          0,
				}, nil
			}
		}
	}

	srcGIF, err := gif.DecodeAll(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode gif: %w", err)
	}
	origFrameCount := len(srcGIF.Image)
	if origFrameCount <= 1 {
		return compressStaticPipeline(raw, opts)
	}
	loopCount := srcGIF.LoopCount

	origFrames, origW, origH, hasTransparency, err := reconstructFullFrames(srcGIF, opts.MaxFPS)
	srcGIF = nil // Release decoded source paletted frames immediately for GC.
	if err != nil {
		return nil, err
	}

	curOpts := opts
	var bestBytes []byte
	var bestW, bestH, bestFrames, passes int

	maxPasses := 1
	if opts.MaxBytes > 0 {
		maxPasses = 5
	}

	for pass := 1; pass <= maxPasses; pass++ {
		passes = pass
		dupThresh := 1.2 + float64(curOpts.DeltaTolerance)*0.12
		decimated := decimateFrames(origFrames, curOpts.MaxFPS, dupThresh)

		dstW, dstH := targetDimensions(origW, origH, curOpts.MaxEdge)
		scaled := scaleFrames(decimated, dstW, dstH)

		encoded, outW, outH, err := encodeOptimizedGIF(scaled, loopCount, hasTransparency, curOpts)
		if err != nil {
			return nil, err
		}

		bestBytes = encoded
		bestW, bestH = outW, outH
		bestFrames = len(scaled)

		if opts.MaxBytes <= 0 || len(encoded) <= opts.MaxBytes {
			break
		}

		// Predictive dimension tightening based on observed byte overshoot hits budget in fewer passes.
		ratio := float64(opts.MaxBytes) / float64(len(encoded))
		scaleFactor := math.Sqrt(ratio) * 0.92
		if scaleFactor > 0.84 {
			scaleFactor = 0.84
		}
		if scaleFactor < 0.56 {
			scaleFactor = 0.56
		}
		nextEdge := int(math.Round(float64(max(bestW, bestH)) * scaleFactor))
		curOpts.MaxEdge = max(140, nextEdge)
		curOpts.MaxFPS = max(8, curOpts.MaxFPS-3)
		curOpts.MaxColors = max(48, int(float64(curOpts.MaxColors)*0.72))
		curOpts.DeltaTolerance = min(32, curOpts.DeltaTolerance+5)
		curOpts.OrderedDither = false
	}

	if len(raw) < len(bestBytes) &&
		(opts.MaxBytes <= 0 || len(raw) <= opts.MaxBytes) &&
		(opts.MaxEdge <= 0 || (origW <= opts.MaxEdge && origH <= opts.MaxEdge)) {
		bestBytes = append([]byte(nil), raw...)
		bestW, bestH = origW, origH
		bestFrames = origFrameCount
	}

	return &Result{
		Data:            bestBytes,
		Format:          "gif",
		Ext:             ".gif",
		MIME:            "image/gif",
		Animated:        true,
		OriginalBytes:   len(raw),
		CompressedBytes: len(bestBytes),
		OriginalWidth:   origW,
		OriginalHeight:  origH,
		Width:           bestW,
		Height:          bestH,
		OriginalFrames:  origFrameCount,
		Frames:          bestFrames,
		Passes:          passes,
	}, nil
}
