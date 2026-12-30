package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"sync"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/image/svg"
)

// appBrandIconSVG is the vector master for Emoji Delivery (表情包速递):
// a Royal Prussian Sapphire & 18K Champagne-Gold squircle framing a peeled-corner
// golden sticker mascot with a speed-delivery lightning medallion.
var appBrandIconSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256">
  <defs>
    <linearGradient id="goldBezel" x1="16" y1="12" x2="240" y2="244" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#FFF5D1"/>
      <stop offset="0.45" stop-color="#E5C472"/>
      <stop offset="1" stop-color="#9E7729"/>
    </linearGradient>
    <linearGradient id="sapphireFace" x1="24" y1="20" x2="228" y2="236" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#244B8A"/>
      <stop offset="0.52" stop-color="#152B52"/>
      <stop offset="1" stop-color="#0B172E"/>
    </linearGradient>
    <linearGradient id="stickerGold" x1="52" y1="54" x2="188" y2="196" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#FFFDF5"/>
      <stop offset="0.55" stop-color="#F8E7B6"/>
      <stop offset="1" stop-color="#E2BD67"/>
    </linearGradient>
    <linearGradient id="curlFlap" x1="152" y1="154" x2="194" y2="196" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#FFF9E6"/>
      <stop offset="1" stop-color="#C89E44"/>
    </linearGradient>
    <linearGradient id="badgeSapphire" x1="160" y1="38" x2="216" y2="98" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#2A58A2"/>
      <stop offset="1" stop-color="#102140"/>
    </linearGradient>
    <linearGradient id="boltBright" x1="176" y1="42" x2="200" y2="95" gradientUnits="userSpaceOnUse">
      <stop offset="0" stop-color="#FFFFFF"/>
      <stop offset="0.45" stop-color="#FCE9AC"/>
      <stop offset="1" stop-color="#E5B954"/>
    </linearGradient>
  </defs>

  <rect x="12" y="12" width="232" height="232" rx="54" fill="url(#goldBezel)"/>
  <rect x="20" y="20" width="216" height="216" rx="46" fill="url(#sapphireFace)"/>
  <path d="M 34 66 C 34 39 54 27 82 27 L 174 27 C 202 27 222 39 222 66 C 178 82 78 82 34 66 Z" fill="#B5D4FF" fill-opacity="0.14"/>

  <path d="M 74 62 L 170 62 C 185 62 197 74 197 89 L 197 161 L 153 205 L 74 205 C 59 205 47 193 47 178 L 47 89 C 47 74 59 62 74 62 Z" fill="#060E1F" fill-opacity="0.46"/>

  <path d="M 71 56 L 167 56 C 181.9 56 194 68.1 194 83 L 194 155 L 150 199 L 71 199 C 56.1 199 44 186.9 44 172 L 44 83 C 44 68.1 56.1 56 71 56 Z" fill="url(#stickerGold)" stroke="#FFF9E4" stroke-width="2.5"/>
  <path d="M 150 199 L 150 169 C 150 159.5 155.5 155 165 155 L 194 155 Z" fill="url(#curlFlap)" stroke="#FFF9E6" stroke-width="2" stroke-linejoin="round"/>

  <ellipse cx="73" cy="138" rx="11.5" ry="6.8" fill="#E6886A" fill-opacity="0.48"/>
  <ellipse cx="159" cy="138" rx="11.5" ry="6.8" fill="#E6886A" fill-opacity="0.48"/>

  <circle cx="88" cy="115" r="12" fill="#13274B"/>
  <circle cx="84.2" cy="110.8" r="4.2" fill="#FFFFFF"/>

  <path d="M 149 106 L 133 115 L 149 124" fill="none" stroke="#13274B" stroke-width="8.5" stroke-linecap="round" stroke-linejoin="round"/>

  <path d="M 97 139 Q 107.5 153 118 140.5 Q 128.5 153 139 139" fill="none" stroke="#13274B" stroke-width="8" stroke-linecap="round" stroke-linejoin="round"/>

  <circle cx="190" cy="68" r="34" fill="url(#badgeSapphire)" stroke="url(#goldBezel)" stroke-width="5.5"/>
  <polygon points="195,43 173,71 189,71 184,94 207,65 191,65" fill="url(#boltBright)"/>
</svg>`)

var (
	parsedBrandSVGOnce sync.Once
	parsedBrandSVG     *core.SVG
)

// brandIconSVG returns the parsed in-app vector brand emblem for crisp HiDPI rendering in headers and drawers.
func brandIconSVG() *core.SVG {
	parsedBrandSVGOnce.Do(func() {
		parsedBrandSVG = core.MustParseSVG(appBrandIconSVG)
	})
	return parsedBrandSVG
}

// renderBrandIconPNG rasterizes the vector brand emblem at size x size as PNG bytes.
func renderBrandIconPNG(size int) ([]byte, error) {
	rgba, err := svg.Rasterize(appBrandIconSVG, size, size)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// makeTrayIconPNG renders a crisp 64x64 HiDPI PNG for the Windows system notification tray.
func makeTrayIconPNG() []byte {
	raw, err := renderBrandIconPNG(64)
	if err != nil {
		return nil
	}
	return raw
}

// ensureBrandIconAsset writes assets/Icon.png (1024x1024) used by nsgo.yaml for Windows .exe / Taskbar / Installer icons.
func ensureBrandIconAsset(destPath string) error {
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return err
	}
	raw, err := renderBrandIconPNG(1024)
	if err != nil {
		return err
	}
	return os.WriteFile(destPath, raw, 0o644)
}
