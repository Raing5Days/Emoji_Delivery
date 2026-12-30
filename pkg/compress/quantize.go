package compress

import (
	"image"
	"image/color"
	"sync"
)

// bayer4x4 is a normalized [-7.5 .. +7.5] 4x4 ordered dither matrix.
// Unlike Floyd-Steinberg error diffusion, ordered Bayer dithering is spatially
// deterministic across frames, preserving temporal coherence and LZW dictionary runs.
var bayer4x4 = [4][4]int{
	{-7, 1, -5, 3},
	{5, -3, 7, -1},
	{-4, 4, -6, 2},
	{8, -2, 6, 0},
}

type histEntry struct {
	r5, g5, b5 uint8
	_          uint8
	count      uint32
}

type histBox struct {
	entries                []histEntry
	total                  uint64
	rMin, rMax, gMin, gMax uint8
	bMin, bMax             uint8
}

func (b *histBox) computeBounds() {
	if len(b.entries) == 0 {
		b.total = 0
		return
	}
	rMin, rMax := uint8(31), uint8(0)
	gMin, gMax := uint8(31), uint8(0)
	bMin, bMax := uint8(31), uint8(0)
	var total uint64
	for _, e := range b.entries {
		total += uint64(e.count)
		if e.r5 < rMin {
			rMin = e.r5
		}
		if e.r5 > rMax {
			rMax = e.r5
		}
		if e.g5 < gMin {
			gMin = e.g5
		}
		if e.g5 > gMax {
			gMax = e.g5
		}
		if e.b5 < bMin {
			bMin = e.b5
		}
		if e.b5 > bMax {
			bMax = e.b5
		}
	}
	b.rMin, b.rMax = rMin, rMax
	b.gMin, b.gMax = gMin, gMax
	b.bMin, b.bMax = bMin, bMax
	b.total = total
}

func (b *histBox) longestAxisScore() uint64 {
	if len(b.entries) <= 1 {
		return 0
	}
	dr := uint64(b.rMax - b.rMin)
	dg := uint64(b.gMax - b.gMin)
	db := uint64(b.bMax - b.bMin)
	span := max(dr, max(dg, db))
	if span == 0 {
		return 0
	}
	return span * (b.total + 32)
}

func (b *histBox) averageColor() color.RGBA {
	if b.total == 0 {
		return color.RGBA{A: 255}
	}
	var sr, sg, sb uint64
	for _, e := range b.entries {
		w := uint64(e.count)
		sr += uint64((e.r5<<3)|4) * w
		sg += uint64((e.g5<<3)|4) * w
		sb += uint64((e.b5<<3)|4) * w
	}
	n := b.total
	return color.RGBA{
		R: uint8((sr + n/2) / n),
		G: uint8((sg + n/2) / n),
		B: uint8((sb + n/2) / n),
		A: 255,
	}
}

var (
	histCountsPool = sync.Pool{New: func() any { return new([32768]uint32) }}
	mapperPool     = sync.Pool{New: func() any { return new(PaletteMapper) }}
)

// BuildMedianCutPalette constructs an adaptive palette of up to maxOpaqueColors opaque entries
// preceded by index 0 reserved for full transparency (color.RGBA{0, 0, 0, 0}).
// Uses an O(N) RGB555 histogram + O(K) 5-bit counting partition (zero O(M log M) sorting).
func BuildMedianCutPalette(frames []*image.NRGBA, maxOpaqueColors int) color.Palette {
	if maxOpaqueColors < 15 {
		maxOpaqueColors = 15
	}
	if maxOpaqueColors > 255 {
		maxOpaqueColors = 255
	}

	totalPixels := 0
	for _, f := range frames {
		totalPixels += f.Rect.Dx() * f.Rect.Dy()
	}
	stepPx := max(1, totalPixels/48000)
	stepBytes := stepPx * 4

	counts := histCountsPool.Get().(*[32768]uint32)
	clear(counts[:])
	defer histCountsPool.Put(counts)

	usedKeys := make([]uint16, 0, 1024)
	for _, f := range frames {
		pix := f.Pix
		n := len(pix) - 3
		for off := 0; off < n; off += stepBytes {
			if pix[off+3] < 128 {
				continue
			}
			key := (uint16(pix[off]>>3) << 10) | (uint16(pix[off+1]>>3) << 5) | uint16(pix[off+2]>>3)
			if counts[key] == 0 {
				usedKeys = append(usedKeys, key)
			}
			counts[key]++
		}
	}

	pal := make(color.Palette, 1, maxOpaqueColors+1)
	pal[0] = color.RGBA{0, 0, 0, 0} // Index 0 is strictly transparent.

	if len(usedKeys) == 0 {
		pal = append(pal, color.RGBA{0, 0, 0, 255})
		return pal
	}

	entries := make([]histEntry, len(usedKeys))
	for i, k := range usedKeys {
		entries[i] = histEntry{
			r5:    uint8(k >> 10),
			g5:    uint8((k >> 5) & 31),
			b5:    uint8(k & 31),
			count: counts[k],
		}
	}

	// Fast path: if unique RGB555 buckets already fit inside maxOpaqueColors, emit them directly!
	if len(entries) <= maxOpaqueColors {
		for _, e := range entries {
			pal = append(pal, color.RGBA{
				R: (e.r5 << 3) | 4,
				G: (e.g5 << 3) | 4,
				B: (e.b5 << 3) | 4,
				A: 255,
			})
		}
		return pal
	}

	root := histBox{entries: entries}
	root.computeBounds()
	boxes := make([]histBox, 1, maxOpaqueColors)
	boxes[0] = root

	var axisWeight [32]uint64
	for len(boxes) < maxOpaqueColors {
		bestIdx := -1
		var bestScore uint64
		for i := range boxes {
			score := boxes[i].longestAxisScore()
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx < 0 || bestScore == 0 {
			break
		}

		target := boxes[bestIdx]
		dr := target.rMax - target.rMin
		dg := target.gMax - target.gMin
		db := target.bMax - target.bMin

		// 0=G, 1=R, 2=B (prioritize green on ties)
		axis := 0
		if dr > dg && dr >= db {
			axis = 1
		} else if db > dg && db > dr {
			axis = 2
		}

		clear(axisWeight[:])
		switch axis {
		case 0:
			for _, e := range target.entries {
				axisWeight[e.g5] += uint64(e.count)
			}
		case 1:
			for _, e := range target.entries {
				axisWeight[e.r5] += uint64(e.count)
			}
		default:
			for _, e := range target.entries {
				axisWeight[e.b5] += uint64(e.count)
			}
		}

		half := target.total / 2
		var acc uint64
		splitBin := uint8(0)
		for bin := 0; bin < 32; bin++ {
			acc += axisWeight[bin]
			if acc >= half {
				splitBin = uint8(bin)
				break
			}
		}

		// In-place O(K) Lomuto partition around splitBin (no sorting needed!).
		s := target.entries
		mid := 0
		switch axis {
		case 0:
			for i := range s {
				if s[i].g5 <= splitBin {
					s[mid], s[i] = s[i], s[mid]
					mid++
				}
			}
		case 1:
			for i := range s {
				if s[i].r5 <= splitBin {
					s[mid], s[i] = s[i], s[mid]
					mid++
				}
			}
		default:
			for i := range s {
				if s[i].b5 <= splitBin {
					s[mid], s[i] = s[i], s[mid]
					mid++
				}
			}
		}
		if mid == 0 || mid == len(s) {
			// All weights fell on one side of splitBin; retry with strict < splitBin.
			mid = 0
			switch axis {
			case 0:
				for i := range s {
					if s[i].g5 < splitBin {
						s[mid], s[i] = s[i], s[mid]
						mid++
					}
				}
			case 1:
				for i := range s {
					if s[i].r5 < splitBin {
						s[mid], s[i] = s[i], s[mid]
						mid++
					}
				}
			default:
				for i := range s {
					if s[i].b5 < splitBin {
						s[mid], s[i] = s[i], s[mid]
						mid++
					}
				}
			}
		}
		if mid == 0 || mid == len(s) {
			mid = len(s) / 2
		}

		left := histBox{entries: s[:mid]}
		right := histBox{entries: s[mid:]}
		left.computeBounds()
		right.computeBounds()

		boxes[bestIdx] = left
		boxes = append(boxes, right)
	}

	for i := range boxes {
		pal = append(pal, boxes[i].averageColor())
	}
	return pal
}

// PaletteMapper accelerates RGB -> nearest opaque palette index (1..len(pal)-1)
// via a 32 KB zero-init RGB555 LUT and flat L1-friendly palette RGB arrays.
type PaletteMapper struct {
	palLen int
	palR   [256]int
	palG   [256]int
	palB   [256]int
	lut    [32768]uint8 // 0 = uncached; valid opaque indices are 1..255
}

func (m *PaletteMapper) reset(pal color.Palette) {
	n := min(len(pal), 256)
	m.palLen = n
	for i := 0; i < n; i++ {
		if rgba, ok := pal[i].(color.RGBA); ok {
			m.palR[i] = int(rgba.R)
			m.palG[i] = int(rgba.G)
			m.palB[i] = int(rgba.B)
		} else {
			r, g, b, _ := pal[i].RGBA()
			m.palR[i] = int(r >> 8)
			m.palG[i] = int(g >> 8)
			m.palB[i] = int(b >> 8)
		}
	}
	clear(m.lut[:])
}

// NewPaletteMapper initializes an O(1) lazy RGB555 lookup table for pal (skipping transparent index 0).
func NewPaletteMapper(pal color.Palette) *PaletteMapper {
	m := &PaletteMapper{}
	m.reset(pal)
	return m
}

func acquirePaletteMapper(pal color.Palette) *PaletteMapper {
	m := mapperPool.Get().(*PaletteMapper)
	m.reset(pal)
	return m
}

func releasePaletteMapper(m *PaletteMapper) {
	if m != nil {
		mapperPool.Put(m)
	}
}

// IndexOpaque returns the nearest opaque palette index (>= 1) for (r, g, b).
func (m *PaletteMapper) IndexOpaque(r, g, b uint8) uint8 {
	key := (int(r>>3) << 10) | (int(g>>3) << 5) | int(b>>3)
	if cached := m.lut[key]; cached != 0 {
		return cached
	}
	// Evaluate against center of the 5-bit bucket so reused entries remain unbiased.
	cr := int(r&0xf8) | 4
	cg := int(g&0xf8) | 4
	cb := int(b&0xf8) | 4

	bestIdx := 1
	bestDist := 1 << 30
	n := m.palLen
	for i := 1; i < n; i++ {
		dr := cr - m.palR[i]
		dg := cg - m.palG[i]
		db := cb - m.palB[i]
		dist := 3*dr*dr + 4*dg*dg + 2*db*db
		if dist < bestDist {
			bestDist = dist
			bestIdx = i
			if dist == 0 {
				break
			}
		}
	}
	m.lut[key] = uint8(bestIdx)
	return uint8(bestIdx)
}

func clampByte(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(v)
}

// QuantizeNRGBAToPaletted converts an NRGBA image to a Paletted image using pal (index 0 = transparent).
func QuantizeNRGBAToPaletted(src *image.NRGBA, pal color.Palette, mapper *PaletteMapper, dither bool) *image.Paletted {
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	dst := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	srcPix := src.Pix
	dstPix := dst.Pix
	srcStride := src.Stride
	dstStride := dst.Stride

	if !dither {
		for y := 0; y < h; y++ {
			srcRow := y * srcStride
			dstRow := y * dstStride
			for x := 0; x < w; x++ {
				off := srcRow + x*4
				if srcPix[off+3] < 128 {
					dstPix[dstRow+x] = 0
					continue
				}
				dstPix[dstRow+x] = mapper.IndexOpaque(srcPix[off], srcPix[off+1], srcPix[off+2])
			}
		}
		return dst
	}

	for y := 0; y < h; y++ {
		srcRow := y * srcStride
		dstRow := y * dstStride
		bayerRow := bayer4x4[y&3]
		for x := 0; x < w; x++ {
			off := srcRow + x*4
			if srcPix[off+3] < 128 {
				dstPix[dstRow+x] = 0
				continue
			}
			shift := bayerRow[x&3]
			r := clampByte(int(srcPix[off]) + shift)
			g := clampByte(int(srcPix[off+1]) + shift)
			b := clampByte(int(srcPix[off+2]) + shift)
			dstPix[dstRow+x] = mapper.IndexOpaque(r, g, b)
		}
	}
	return dst
}
