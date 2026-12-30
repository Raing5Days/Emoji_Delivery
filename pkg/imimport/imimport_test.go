package imimport

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"image"
	"image/color"
	"image/color/palette"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func makeSampleGIFBytes(t *testing.T) []byte {
	t.Helper()
	g := &gif.GIF{LoopCount: 0}
	for f := 0; f < 2; f++ {
		pm := image.NewPaletted(image.Rect(0, 0, 48, 48), palette.Plan9)
		for y := 0; y < 48; y++ {
			for x := 0; x < 48; x++ {
				pm.SetColorIndex(x, y, uint8((x+y+f*17)%255))
			}
		}
		g.Image = append(g.Image, pm)
		g.Delay = append(g.Delay, 8)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("encode sample gif: %v", err)
	}
	return buf.Bytes()
}

func makeSamplePNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 40; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 229, G: 203, B: 134, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode sample png: %v", err)
	}
	return buf.Bytes()
}

// buildWeChatV1Dat encodes raw image bytes into an authentic WeChat V1 .dat envelope
// (15-byte header + PKCS#7 AES-128-ECB head + raw middle + single-byte XOR tail).
func buildWeChatV1Dat(t *testing.T, plain []byte, aesSize, xorSize int, xorKey byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(wechatV1Key)
	if err != nil {
		t.Fatalf("aes cipher: %v", err)
	}
	head := append([]byte(nil), plain[:aesSize]...)
	padLen := 16 - (len(head) % 16)
	for i := 0; i < padLen; i++ {
		head = append(head, byte(padLen))
	}
	encHead := make([]byte, len(head))
	for off := 0; off < len(head); off += 16 {
		block.Encrypt(encHead[off:off+16], head[off:off+16])
	}

	mid := plain[aesSize : len(plain)-xorSize]
	tail := make([]byte, xorSize)
	for i, b := range plain[len(plain)-xorSize:] {
		tail[i] = b ^ xorKey
	}

	var out bytes.Buffer
	out.Write(wechatV1Magic)
	var sizes [8]byte
	binary.LittleEndian.PutUint32(sizes[0:4], uint32(aesSize))
	binary.LittleEndian.PutUint32(sizes[4:8], uint32(xorSize))
	out.Write(sizes[:])
	out.WriteByte(0x00) // 15th header byte
	out.Write(encHead)
	out.Write(mid)
	out.Write(tail)
	return out.Bytes()
}

func TestDecodeWeChatXORAndV1AndMisnamedNTQQ(t *testing.T) {
	gifRaw := makeSampleGIFBytes(t)
	pngRaw := makeSamplePNGBytes(t)

	// 1. Single-byte XOR .dat (GIF)
	xorDat := make([]byte, len(gifRaw))
	for i, b := range gifRaw {
		xorDat[i] = b ^ 0xA5
	}
	gotGIF, ext, kind, err := DecodeStickerBytes(xorDat)
	if err != nil || ext != ".gif" || kind != DecodeXOR || !bytes.Equal(gotGIF, gifRaw) {
		t.Fatalf("XOR GIF decode mismatch: err=%v ext=%s kind=%s match=%v", err, ext, kind, bytes.Equal(gotGIF, gifRaw))
	}

	// 2. WeChat V1 AES-128-ECB + Raw + XOR .dat (GIF & PNG)
	v1GIF := buildWeChatV1Dat(t, gifRaw, 128, 64, 0x5F)
	gotV1GIF, ext, kind, err := DecodeStickerBytes(v1GIF)
	if err != nil || ext != ".gif" || kind != DecodeWeChatV1 || !bytes.Equal(gotV1GIF, gifRaw) {
		t.Fatalf("V1 GIF decode mismatch: err=%v ext=%s kind=%s match=%v", err, ext, kind, bytes.Equal(gotV1GIF, gifRaw))
	}

	v1PNG := buildWeChatV1Dat(t, pngRaw, 50, 32, 0x3C)
	gotV1PNG, ext, kind, err := DecodeStickerBytes(v1PNG)
	if err != nil || ext != ".png" || kind != DecodeWeChatV1 || !bytes.Equal(gotV1PNG, pngRaw) {
		t.Fatalf("V1 PNG decode mismatch: err=%v ext=%s kind=%s match=%v", err, ext, kind, bytes.Equal(gotV1PNG, pngRaw))
	}
}

func TestDiscoverAndScanQQAndWeChatDirectories(t *testing.T) {
	root := t.TempDir()
	gifRaw := makeSampleGIFBytes(t)
	pngRaw := makeSamplePNGBytes(t)

	// 1. Simulate WeChat 3.x CustomEmotion with XOR .dat + extensionless GIF + _thumb sidecar
	wxDir := filepath.Join(root, "WeChat Files", "wxid_demo888", "FileStorage", "CustomEmotion")
	if err := os.MkdirAll(wxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	xorBytes := make([]byte, len(gifRaw))
	for i, b := range gifRaw {
		xorBytes[i] = b ^ 0x6B
	}
	md5A := "ca101610d31985a94a0c2c7fb82a31c8"
	if err := os.WriteFile(filepath.Join(wxDir, md5A+".dat"), xorBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	// Thumbnail sidecar for the exact same MD5 must be deduplicated automatically!
	if err := os.WriteFile(filepath.Join(wxDir, md5A+"_thumb"), pngRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Simulate NTQQ personal-emoji with Ori (misnamed .jpg that is actually GIF89a) and duplicate Thumb
	qqOri := filepath.Join(root, "Tencent Files", "123456789", "nt_qq", "nt_data", "Emoji", "personal-emoji", "Ori")
	qqThumb := filepath.Join(root, "Tencent Files", "123456789", "nt_qq", "nt_data", "Emoji", "personal-emoji", "Thumb")
	if err := os.MkdirAll(qqOri, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(qqThumb, 0o755); err != nil {
		t.Fatal(err)
	}
	md5B := "ff0cd0893c70d0af3987b136b3e2a01f"
	if err := os.WriteFile(filepath.Join(qqOri, md5B+".jpg"), gifRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(qqThumb, md5B+".jpg"), pngRaw, 0o644); err != nil {
		t.Fatal(err)
	}

	sources := DiscoverSources(root)
	var foundWX, foundQQ *Source
	for i := range sources {
		if sources[i].Account == "wxid_demo888" {
			foundWX = &sources[i]
		}
		if sources[i].Account == "123456789" {
			foundQQ = &sources[i]
		}
	}
	if foundWX == nil || foundQQ == nil {
		t.Fatalf("expected both WeChat and NTQQ sources discovered, got: %+v", sources)
	}

	wxCands, wxStats := ScanSource(*foundWX, 100)
	if len(wxCands) != 1 || wxCands[0].Ext != ".gif" || wxStats.DecodedWeChatDat != 1 {
		t.Fatalf("WeChat scan expected 1 decoded GIF (skipping _thumb), got cands=%d stats=%+v", len(wxCands), wxStats)
	}

	qqCands, qqStats := ScanSource(*foundQQ, 100)
	if len(qqCands) != 1 || qqCands[0].Ext != ".gif" || qqStats.RescuedExtension != 1 {
		t.Fatalf("NTQQ scan expected 1 rescued .jpg->.gif from Ori (skipping Thumb), got cands=%d stats=%+v", len(qqCands), qqStats)
	}
}
