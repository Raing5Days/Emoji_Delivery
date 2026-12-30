package main

import "github.com/nsgo-dev/nsgo/core"

// ThemeMode controls whether the gilded palette follows Windows system theme or pins Light / Dark.
type ThemeMode string

const (
	ThemeModeSystem ThemeMode = "system"
	ThemeModeLight  ThemeMode = "light"
	ThemeModeDark   ThemeMode = "dark"
)

// GildedTokens holds the resolved Light ("浅蓝浅黄镀金") or Dark ("深蓝深黄镀金") surface tokens.
type GildedTokens struct {
	Dark bool

	// Surfaces (Space & Pale Fill hierarchy, avoiding box-in-box)
	CanvasBg     core.Color
	ChromeBg     core.Color
	HeaderTop    core.Color
	HeaderBot    core.Color
	CardTop      core.Color
	CardBot      core.Color
	CardSelTop   core.Color
	CardSelBot   core.Color
	WellBg       core.Color
	SubtleFill   core.Color
	SelectedFill core.Color

	// Hairlines & Borders
	Hairline    core.Color
	CardBorder  core.Color
	GoldRim     core.Color
	BlueRim     core.Color
	TrimGoldStart core.Color
	TrimGoldMid   core.Color
	TrimBlueEnd   core.Color

	// Gilded Accents (Champagne 18K Gold & Porcelain/Sapphire Blue — zero neon orange)
	GoldPrimary   core.Color
	GoldHover     core.Color
	GoldPressed   core.Color
	GoldText      core.Color // Text written IN gold hue on normal surfaces
	OnGoldFill    core.Color // Text drawn ON a gold-plated button face
	BlueAccent    core.Color
	BlueSoftFill  core.Color

	// Typography & Semantic Status
	TextPrimary core.Color
	TextMuted   core.Color
	TextFaint   core.Color
	Success     core.Color
	Danger      core.Color
	CardShadow  core.Color
}

var (
	// LightGilded: 浅蓝浅黄镀金风 (Sky-Porcelain Mist Blue + Pale 18K Champagne Gold Filigree)
	lightGilded = GildedTokens{
		Dark:          false,
		CanvasBg:      core.RGB(0xF2F6FC),
		ChromeBg:      core.RGB(0xE8F0FA),
		HeaderTop:     core.RGB(0xF8FBFF),
		HeaderBot:     core.RGB(0xEBF2FB),
		CardTop:       core.RGB(0xFFFFFF),
		CardBot:       core.RGB(0xF7FAFF),
		CardSelTop:    core.RGB(0xFDF9EB),
		CardSelBot:    core.RGB(0xF7EFD4),
		WellBg:        core.RGB(0xEAF1FA),
		SubtleFill:    core.RGBA(0x3B6EA8, 0.07),
		SelectedFill:  core.RGB(0xF8F0D8),
		Hairline:      core.RGB(0xD6E1F0),
		CardBorder:    core.RGB(0xD5E1F2),
		GoldRim:       core.RGB(0xCFAF60),
		BlueRim:       core.RGB(0x8FB3DE),
		TrimGoldStart: core.RGB(0xDEC278),
		TrimGoldMid:   core.RGB(0xEFE0AE),
		TrimBlueEnd:   core.RGB(0x9BBEE6),
		GoldPrimary:   core.RGB(0xE5CB86),
		GoldHover:     core.RGB(0xECD79B),
		GoldPressed:   core.RGB(0xD6B86D),
		GoldText:      core.RGB(0x8F6D22),
		OnGoldFill:    core.RGB(0x1B2D48),
		BlueAccent:    core.RGB(0x3667A6),
		BlueSoftFill:  core.RGBA(0x3667A6, 0.10),
		TextPrimary:   core.RGB(0x1A2C47),
		TextMuted:     core.RGB(0x5A7194),
		TextFaint:     core.RGB(0x869AB8),
		Success:       core.RGB(0x1F8A65),
		Danger:        core.RGB(0xC84B55),
		CardShadow:    core.RGBA(0x1C3860, 0.07),
	}

	// DarkGilded: 深蓝深黄镀金风 (Royal Prussian Sapphire Blue + Burnished 24K Antique Brass Gold)
	darkGilded = GildedTokens{
		Dark:          true,
		CanvasBg:      core.RGB(0x111D33),
		ChromeBg:      core.RGB(0x0D1729),
		HeaderTop:     core.RGB(0x182A49),
		HeaderBot:     core.RGB(0x111F38),
		CardTop:       core.RGB(0x182A48),
		CardBot:       core.RGB(0x13223B),
		CardSelTop:    core.RGB(0x242F47),
		CardSelBot:    core.RGB(0x1B2438),
		WellBg:        core.RGB(0x0C1526),
		SubtleFill:    core.RGBA(0x6B9EE2, 0.10),
		SelectedFill:  core.RGBA(0xD4AF5A, 0.16),
		Hairline:      core.RGB(0x1F3354),
		CardBorder:    core.RGB(0x253D64),
		GoldRim:       core.RGB(0xCCA752),
		BlueRim:       core.RGB(0x4876B8),
		TrimGoldStart: core.RGB(0xC9A44E),
		TrimGoldMid:   core.RGB(0xE2C67B),
		TrimBlueEnd:   core.RGB(0x2F5996),
		GoldPrimary:   core.RGB(0xC9A44E),
		GoldHover:     core.RGB(0xD7B563),
		GoldPressed:   core.RGB(0xB48E3B),
		GoldText:      core.RGB(0xE4C87E),
		OnGoldFill:    core.RGB(0x0E182B),
		BlueAccent:    core.RGB(0x70A2E8),
		BlueSoftFill:  core.RGBA(0x70A2E8, 0.14),
		TextPrimary:   core.RGB(0xE8EFFA),
		TextMuted:     core.RGB(0x91A7C8),
		TextFaint:     core.RGB(0x5E769B),
		Success:       core.RGB(0x4CC39A),
		Danger:        core.RGB(0xE5737B),
		CardShadow:    core.RGBA(0x040914, 0.36),
	}
)

// tokensOf reactively selects LightGilded or DarkGilded following cx.Dark() (tracks system or forced appearance).
func tokensOf(cx *core.Scope) GildedTokens {
	if cx.Dark() {
		return darkGilded
	}
	return lightGilded
}

// gildedTheme builds an NSGo *core.Theme containing both LightGilded and DarkGilded palettes.
func gildedTheme() *core.Theme {
	t := core.DefaultTheme().Clone()
	t.Radius = 8

	buildPalette := func(tk GildedTokens, base map[string]core.Color, fieldBg, fieldRim, trackCol, knobCol core.Color) core.Palette {
		p := core.Palette{
			Background:     tk.CanvasBg,
			Surface:        tk.CardTop,
			SurfaceHover:   tk.SubtleFill,
			SurfacePressed: tk.BlueSoftFill,
			Border:         tk.Hairline,
			Text:           tk.TextPrimary,
			TextMuted:      tk.TextMuted,
			Accent:         tk.GoldPrimary,
			AccentHover:    tk.GoldHover,
			AccentPressed:  tk.GoldPressed,
			AccentText:     tk.OnGoldFill,
			Danger:         tk.Danger,
			Warning:        tk.GoldPrimary,
			Success:        tk.Success,
			Selection:      core.RGBA(0xD4AF5A, 0.25),
			Focus:          tk.GoldRim,
			Scrollbar:      core.RGBA(0x6896D2, 0.32),
		}
		for k, v := range base {
			p.SetColor(k, v)
		}
		for name, c := range map[string]core.Color{
			"inset":       tk.WellBg,
			"raised":      tk.CardTop,
			"field":       fieldBg,
			"fieldBorder": fieldRim,
			"line":        tk.Hairline,
			"faint":       tk.TextFaint,
			"accentFill":  tk.GoldPrimary,
			"light":       tk.GoldPrimary,
			"onLight":     tk.OnGoldFill,
			"track":       trackCol,
			"knob":        knobCol,
			"code":        tk.GoldText,
			"info":        tk.BlueAccent,
			"down":        tk.Danger,
		} {
			p.SetColor(name, c)
		}
		return p
	}

	t.Light = buildPalette(
		lightGilded,
		t.Light.Colors,
		core.RGB(0xFFFFFF),
		core.RGB(0xCBD9EC),
		core.RGB(0xC9D8EC),
		core.RGB(0xFFFFFF),
	)
	t.Dark = buildPalette(
		darkGilded,
		t.Dark.Colors,
		core.RGB(0x0D1729),
		core.RGB(0x28426B),
		core.RGB(0x22385C),
		core.RGB(0xF5ECD4),
	)
	return t
}

// appearanceForMode converts ThemeMode to core.Appearance.
func appearanceForMode(mode ThemeMode) core.Appearance {
	switch mode {
	case ThemeModeLight:
		return core.AppearanceLight
	case ThemeModeDark:
		return core.AppearanceDark
	default:
		return core.AppearanceSystem
	}
}

// applyGildedSurface attaches the dual Light/Dark gilded theme and active appearance mode to cx.
func applyGildedSurface(cx *core.Scope, mode ThemeMode) {
	cx.SetTheme(gildedTheme())
	cx.SetAppearance(appearanceForMode(mode))
}

// gildedTrimLine renders a refined 1pt Gold-Filigree-to-Porcelain/Sapphire hairline beneath headers.
func gildedTrimLine(cx *core.Scope) core.Node {
	return core.View{
		Style: core.Style{Height: core.Pt(1), FlexShrink: core.NoShrink},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			return core.Style{
				Gradients: []core.Gradient{
					core.LinearGradient(90, tk.TrimGoldStart, tk.TrimGoldMid, tk.TrimBlueEnd),
				},
			}
		},
	}
}
