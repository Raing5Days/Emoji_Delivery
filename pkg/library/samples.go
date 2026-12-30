package library

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math"
)

type sampleSpec struct {
	Title    string
	Category string
	Tags     []string
	Data     []byte
}

// buildStarterSamples generates 4 lightweight built-in animated GIF & PNG stickers
// so a fresh install can immediately test drawer preview, re-compression and chat pasting.
func buildStarterSamples() []sampleSpec {
	return []sampleSpec{
		{
			Title:    "摸鱼收到",
			Category: "摸鱼日常",
			Tags:     []string{"收到", "摸鱼", "ok", "gif"},
			Data:     makeAnimatedPulseGIF(320, 320, 18, color.RGBA{R: 59, G: 130, B: 246, A: 255}, color.RGBA{R: 254, G: 240, B: 138, A: 255}),
		},
		{
			Title:    "飞书秒回点赞",
			Category: "工作飞书",
			Tags:     []string{"点赞", "飞书", "收到", "棒"},
			Data:     makeAnimatedPulseGIF(300, 300, 16, color.RGBA{R: 16, G: 185, B: 129, A: 255}, color.RGBA{R: 255, G: 255, B: 255, A: 255}),
		},
		{
			Title:    "准时下班冲刺",
			Category: "摸鱼日常",
			Tags:     []string{"下班", "溜了", "冲刺", "gif"},
			Data:     makeAnimatedBounceGIF(340, 260, 20),
		},
		{
			Title:    "代码能跑就行",
			Category: "程序猿",
			Tags:     []string{"代码", "bug", "能跑", "png"},
			Data:     makeTransparentBadgePNG(360, 360),
		},
	}
}

func makeAnimatedPulseGIF(w, h, frames int, bgCol, ringCol color.RGBA) []byte {
	pal := color.Palette{
		color.RGBA{0, 0, 0, 0},
		bgCol,
		ringCol,
		color.RGBA{R: 30, G: 41, B: 59, A: 255},
		color.RGBA{R: 251, G: 146, B: 60, A: 255},
		color.RGBA{R: 244, G: 63, B: 94, A: 255},
	}
	// Pad extra gradient entries so raw sample exercises palette quantization & delta compression.
	for i := len(pal); i < 128; i++ {
		pal = append(pal, color.RGBA{
			R: uint8((int(bgCol.R) + i*2) & 0xff),
			G: uint8((int(bgCol.G) + i*3) & 0xff),
			B: uint8((int(bgCol.B) + i*5) & 0xff),
			A: 255,
		})
	}

	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: w, Height: h}}
	cx, cy := float64(w)/2, float64(h)/2

	for f := 0; f < frames; f++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		phase := float64(f) / float64(frames) * 2 * math.Pi
		radius := float64(min(w, h))*0.24 + math.Sin(phase)*float64(min(w, h))*0.08

		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				// Rounded card background
				img.Pix[y*img.Stride+x] = 1
				dx := float64(x) - cx
				dy := float64(y) - cy
				dist := math.Hypot(dx, dy)
				if math.Abs(dist-radius) < 12 {
					img.Pix[y*img.Stride+x] = 2
				} else if dist < radius-12 {
					img.Pix[y*img.Stride+x] = 4
					// Smiling eyes & mouth inside badge
					if (math.Hypot(dx+radius*0.32, dy+radius*0.18) < 9) ||
						(math.Hypot(dx-radius*0.32, dy+radius*0.18) < 9) {
						img.Pix[y*img.Stride+x] = 3
					}
					if dy > radius*0.1 && dy < radius*0.42 && math.Abs(dist-radius*0.42) < 7 {
						img.Pix[y*img.Stride+x] = 5
					}
				}
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 6)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var buf bytes.Buffer
	_ = gif.EncodeAll(&buf, g)
	return buf.Bytes()
}

func makeAnimatedBounceGIF(w, h, frames int) []byte {
	pal := color.Palette{
		color.RGBA{0, 0, 0, 0},
		color.RGBA{R: 254, G: 243, B: 199, A: 255},
		color.RGBA{R: 245, G: 158, B: 11, A: 255},
		color.RGBA{R: 124, G: 45, B: 18, A: 255},
		color.RGBA{R: 239, G: 68, B: 68, A: 255},
	}
	g := &gif.GIF{Config: image.Config{ColorModel: pal, Width: w, Height: h}}
	for f := 0; f < frames; f++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for i := range img.Pix {
			img.Pix[i] = 1
		}
		t := float64(f) / float64(frames)
		bx := 50.0 + t*float64(w-100)
		by := float64(h)*0.62 - math.Abs(math.Sin(t*2*math.Pi))*float64(h)*0.32
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				d := math.Hypot(float64(x)-bx, float64(y)-by)
				if d < 36 {
					img.Pix[y*img.Stride+x] = 2
					if d > 29 {
						img.Pix[y*img.Stride+x] = 3
					}
				} else if y > int(float64(h)*0.78) && (x/16)%2 == f%2 {
					img.Pix[y*img.Stride+x] = 4
				}
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 5)
		g.Disposal = append(g.Disposal, gif.DisposalNone)
	}
	var buf bytes.Buffer
	_ = gif.EncodeAll(&buf, g)
	return buf.Bytes()
}

func makeTransparentBadgePNG(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	cx, cy := float64(w)/2, float64(h)/2
	rMax := float64(min(w, h)) * 0.42
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			d := math.Hypot(dx, dy)
			if d > rMax {
				continue // Transparent cutout background!
			}
			if d > rMax-14 {
				img.SetNRGBA(x, y, color.NRGBA{R: 99, G: 102, B: 241, A: 255})
			} else {
				img.SetNRGBA(x, y, color.NRGBA{R: 238, G: 242, B: 255, A: 255})
				// Checkmark glyph inside
				if (math.Abs((dx+28)-(dy-10)) < 11 && dx >= -48 && dx <= -8) ||
					(math.Abs((dx+8)+(dy-30)) < 11 && dx >= -8 && dx <= 54) {
					img.SetNRGBA(x, y, color.NRGBA{R: 22, G: 163, B: 74, A: 255})
				}
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
