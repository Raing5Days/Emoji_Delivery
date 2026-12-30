package compress

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func makeSmallCompliantGIF(w, h, numFrames int) []byte {
	pal := color.Palette{
		color.RGBA{0, 0, 0, 0},
		color.RGBA{240, 244, 250, 255},
		color.RGBA{59, 130, 246, 255},
		color.RGBA{234, 179, 8, 255},
	}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: w, Height: h}}
	for f := 0; f < numFrames; f++ {
		fr := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for i := range fr.Pix {
			fr.Pix[i] = 1
		}
		bx := (f * 12) % max(1, w-40)
		for y := 20; y < min(h, 60); y++ {
			for x := bx; x < min(w, bx+40); x++ {
				fr.Pix[y*fr.Stride+x] = uint8(2 + f%2)
			}
		}
		g.Image = append(g.Image, fr)
		g.Delay = append(g.Delay, 8)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func makeStaticPNGBytes(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 40; y < h-40; y++ {
		for x := 40; x < w-40; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8((x * 3) & 255), G: uint8((y * 2) & 255), B: 140, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func makeStaticJPEGBytes(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x * 255 / w), G: uint8(y * 255 / h), B: uint8((x + y) & 255), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func BenchmarkCompressGIFWeChat(b *testing.B) {
	raw := makeBloatedAnimatedGIF(480, 480, 32)
	opts := OptionsForPreset(PresetWeChat)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CompressBytes(raw, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompressGIFAlreadyCompliant(b *testing.B) {
	raw := makeSmallCompliantGIF(240, 240, 12)
	opts := OptionsForPreset(PresetWeChat)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CompressBytes(raw, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompressStaticPNG(b *testing.B) {
	raw := makeStaticPNGBytes(640, 640)
	opts := OptionsForPreset(PresetIMFast)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CompressBytes(raw, opts); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCompressStaticJPEG(b *testing.B) {
	raw := makeStaticJPEGBytes(800, 800)
	opts := OptionsForPreset(PresetWeChat)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := CompressBytes(raw, opts); err != nil {
			b.Fatal(err)
		}
	}
}
