package compress

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand"
	"testing"
)

func makeBloatedAnimatedGIF(w, h, numFrames int) []byte {
	pal := make(color.Palette, 256)
	for i := 0; i < 256; i++ {
		pal[i] = color.RGBA{
			R: uint8((i * 37) & 0xff),
			G: uint8((i * 73) & 0xff),
			B: uint8((i * 119) & 0xff),
			A: 255,
		}
	}
	rng := rand.New(rand.NewSource(42))
	// Build a static noisy background + a moving sticker box + jitter noise so raw GIF is large.
	bg := make([]uint8, w*h)
	for i := range bg {
		bg[i] = uint8(1 + rng.Intn(220))
	}

	g := &gif.GIF{
		Config: image.Config{ColorModel: pal, Width: w, Height: h},
	}
	for f := 0; f < numFrames; f++ {
		fr := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for i, v := range bg {
			// Slight +/-1 camera sensor noise on background that delta tolerance should zero out!
			jit := rng.Intn(3) - 1
			nv := int(v) + jit
			if nv < 1 {
				nv = 1
			}
			if nv > 254 {
				nv = 254
			}
			fr.Pix[i] = uint8(nv)
		}
		// Draw moving animated foreground badge.
		bx := (f * 11) % max(1, w-80)
		by := (f * 7) % max(1, h-80)
		for y := by; y < min(h, by+72); y++ {
			for x := bx; x < min(w, bx+72); x++ {
				fr.Pix[y*fr.Stride+x] = uint8(230 + (f % 20))
			}
		}
		g.Image = append(g.Image, fr)
		g.Delay = append(g.Delay, 4) // 25 FPS (40 ms per frame)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func TestCompressGIFWeChatBudgetAndTiming(t *testing.T) {
	raw := makeBloatedAnimatedGIF(480, 480, 32)
	opts := OptionsForPreset(PresetWeChat)

	res, err := CompressBytes(raw, opts)
	if err != nil {
		t.Fatalf("CompressBytes GIF failed: %v", err)
	}
	if !res.Animated || res.Format != "gif" {
		t.Fatalf("expected animated gif result, got animated=%v format=%q", res.Animated, res.Format)
	}
	if res.CompressedBytes > opts.MaxBytes {
		t.Fatalf("compressed GIF %d bytes exceeded WeChat MaxBytes %d", res.CompressedBytes, opts.MaxBytes)
	}
	if res.Width > 300 || res.Height > 300 {
		t.Fatalf("expected WeChat dimensions <= 300, got %dx%d", res.Width, res.Height)
	}
	if res.CompressedBytes >= res.OriginalBytes {
		t.Fatalf("expected significant reduction, got %d -> %d", res.OriginalBytes, res.CompressedBytes)
	}

	// Verify decoded output GIF has matching total playback duration (within 1 frame delay).
	decoded, err := gif.DecodeAll(bytes.NewReader(res.Data))
	if err != nil {
		t.Fatalf("re-decode compressed gif: %v", err)
	}
	totalDelay := 0
	for _, d := range decoded.Delay {
		totalDelay += d
	}
	origTotal := 32 * 4
	if absInt(totalDelay-origTotal) > 8 {
		t.Fatalf("playback duration drifted: got %d cs, want ~%d cs", totalDelay, origTotal)
	}
	t.Logf("GIF WeChat compression: %s", res.SummaryLine())
}

func TestCompressStaticTransparentPNG8(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 640, 640))
	for y := 60; y < 580; y++ {
		for x := 60; x < 580; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 255), G: uint8(y % 180), B: 140, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	raw := buf.Bytes()

	res, err := CompressBytes(raw, OptionsForPreset(PresetIMFast))
	if err != nil {
		t.Fatalf("CompressBytes PNG failed: %v", err)
	}
	if res.Format != "png" || res.Animated {
		t.Fatalf("expected static png, got format=%s animated=%v", res.Format, res.Animated)
	}
	if res.Width > 420 || res.Height > 420 {
		t.Fatalf("expected dimensions <= 420, got %dx%d", res.Width, res.Height)
	}
	outImg, err := png.Decode(bytes.NewReader(res.Data))
	if err != nil {
		t.Fatalf("decode output png: %v", err)
	}
	// Corner pixel (0,0) must remain transparent!
	_, _, _, a := outImg.At(0, 0).RGBA()
	if a != 0 {
		t.Fatalf("expected transparent corner alpha=0, got %d", a)
	}
	t.Logf("Static PNG-8 compression: %s", res.SummaryLine())
}
