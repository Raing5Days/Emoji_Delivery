package compress

import "fmt"

// PresetID identifies a built-in or custom sticker compression profile.
type PresetID string

const (
	// PresetWeChat targets WeChat custom animated sticker limits (<1 MB, <=300 px).
	PresetWeChat PresetID = "wechat"
	// PresetIMFast targets instant inline pasting in QQ, WeChat chat and Feishu (<2 MB, <=420 px).
	PresetIMFast PresetID = "im_fast"
	// PresetBalanced keeps high clarity while shrinking bloated raw GIFs/PNGs (<4 MB, <=512 px).
	PresetBalanced PresetID = "balanced"
	// PresetCustom uses caller-supplied parameters without preset overrides.
	PresetCustom PresetID = "custom"
)

// Options controls static image and animated GIF compression.
type Options struct {
	Preset PresetID `json:"preset"`
	// MaxBytes is the target maximum output file size in bytes (0 disables budget loop).
	MaxBytes int `json:"max_bytes"`
	// MaxEdge caps width and height proportionally in pixels (0 keeps original dimensions).
	MaxEdge int `json:"max_edge"`
	// MaxFPS caps animated GIF playback frame rate while preserving total duration via delay merging.
	MaxFPS int `json:"max_fps"`
	// MaxColors caps the adaptive palette size for GIFs and PNG-8 quantization (16..255).
	MaxColors int `json:"max_colors"`
	// DeltaTolerance is the per-channel L1 threshold (0..48) under which unchanged inter-frame GIF pixels
	// become transparent so LZW compresses static background runs to near-zero bytes.
	DeltaTolerance int `json:"delta_tolerance"`
	// OrderedDither applies spatially stable Bayer 4x4 dithering (avoids Floyd-Steinberg inter-frame LZW noise).
	OrderedDither bool `json:"ordered_dither"`
	// PNGQuantize quantizes static PNGs/stickers to an indexed 256-color PNG-8 with alpha preservation.
	PNGQuantize bool `json:"png_quantize"`
	// JPEGQuality is the initial JPEG quality (40..95) for opaque photographic static memes.
	JPEGQuality int `json:"jpeg_quality"`
	// ForceRecompress disables header-only fast-path pass-through (used for manual Inspector re-tuning).
	ForceRecompress bool `json:"-"`
}

// PresetInfo describes a compression preset for UI presentation.
type PresetInfo struct {
	ID          PresetID
	Title       string
	Subtitle    string
	DefaultOpts Options
}

// BuiltinPresets returns the ordered list of compression presets.
func BuiltinPresets() []PresetInfo {
	return []PresetInfo{
		{
			ID:       PresetWeChat,
			Title:    "微信表情模式 (≤950 KB)",
			Subtitle: "300px · 15 FPS · 128色 · 严控 1MB 红线防变文件",
			DefaultOpts: Options{
				Preset:         PresetWeChat,
				MaxBytes:       950 * 1024,
				MaxEdge:        300,
				MaxFPS:         15,
				MaxColors:      128,
				DeltaTolerance: 14,
				OrderedDither:  false,
				PNGQuantize:    true,
				JPEGQuality:    80,
			},
		},
		{
			ID:       PresetIMFast,
			Title:    "QQ / 飞书极速 (≤2 MB)",
			Subtitle: "420px · 18 FPS · 192色 · 聊天框秒发不卡顿",
			DefaultOpts: Options{
				Preset:         PresetIMFast,
				MaxBytes:       2 * 1024 * 1024,
				MaxEdge:        420,
				MaxFPS:         18,
				MaxColors:      192,
				DeltaTolerance: 10,
				OrderedDither:  true,
				PNGQuantize:    true,
				JPEGQuality:    84,
			},
		},
		{
			ID:       PresetBalanced,
			Title:    "高清收藏均衡 (≤4 MB)",
			Subtitle: "512px · 24 FPS · 255色 · 保留字幕锐度与细节",
			DefaultOpts: Options{
				Preset:         PresetBalanced,
				MaxBytes:       4 * 1024 * 1024,
				MaxEdge:        512,
				MaxFPS:         24,
				MaxColors:      255,
				DeltaTolerance: 6,
				OrderedDither:  true,
				PNGQuantize:    true,
				JPEGQuality:    88,
			},
		},
		{
			ID:       PresetCustom,
			Title:    "自定义压缩参数",
			Subtitle: "手动微调尺寸、帧率、调色板色数与帧间差分容差",
			DefaultOpts: Options{
				Preset:         PresetCustom,
				MaxBytes:       1500 * 1024,
				MaxEdge:        360,
				MaxFPS:         15,
				MaxColors:      160,
				DeltaTolerance: 12,
				OrderedDither:  false,
				PNGQuantize:    true,
				JPEGQuality:    82,
			},
		},
	}
}

// OptionsForPreset returns the default options for id.
func OptionsForPreset(id PresetID) Options {
	for _, p := range BuiltinPresets() {
		if p.ID == id {
			return p.DefaultOpts
		}
	}
	return BuiltinPresets()[0].DefaultOpts
}

// Normalized clamps o into safe encoder bounds.
func (o Options) Normalized() Options {
	if o.Preset != "" && o.Preset != PresetCustom && o.MaxEdge == 0 && o.MaxColors == 0 {
		o = OptionsForPreset(o.Preset)
	}
	if o.MaxEdge < 0 {
		o.MaxEdge = 0
	}
	if o.MaxFPS <= 0 {
		o.MaxFPS = 15
	}
	if o.MaxFPS > 50 {
		o.MaxFPS = 50
	}
	if o.MaxColors <= 0 {
		o.MaxColors = 192
	}
	if o.MaxColors < 16 {
		o.MaxColors = 16
	}
	if o.MaxColors > 255 {
		o.MaxColors = 255
	}
	if o.DeltaTolerance < 0 {
		o.DeltaTolerance = 0
	}
	if o.DeltaTolerance > 64 {
		o.DeltaTolerance = 64
	}
	if o.JPEGQuality <= 0 {
		o.JPEGQuality = 82
	}
	if o.JPEGQuality < 35 {
		o.JPEGQuality = 35
	}
	if o.JPEGQuality > 95 {
		o.JPEGQuality = 95
	}
	return o
}

// FormatBytes formats a byte size into a compact human-readable KB/MB string.
func FormatBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	kb := float64(n) / 1024.0
	if kb < 1000 {
		return fmt.Sprintf("%.1f KB", kb)
	}
	return fmt.Sprintf("%.2f MB", kb/1024.0)
}
