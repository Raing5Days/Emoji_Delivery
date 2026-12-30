package imimport

import (
	"bytes"
	"crypto/aes"
	"encoding/binary"
	"errors"
	"fmt"
)

// DecodeKind describes how raw sticker bytes from QQ or WeChat were recovered.
type DecodeKind string

const (
	DecodeRaw      DecodeKind = "raw"
	DecodeXOR      DecodeKind = "wechat_xor"
	DecodeWeChatV1 DecodeKind = "wechat_v1_aes"
)

var (
	// ErrUnrecognizedFormat indicates the file is neither a supported image nor a decodable WeChat .dat file.
	ErrUnrecognizedFormat = errors.New("未识别的图片或加密格式")
	// ErrWeChatV2Encrypted indicates a WeChat 4.x V2 runtime-key encrypted .dat file (07 08 56 32 08 07).
	ErrWeChatV2Encrypted = errors.New("微信 4.x V2 动态密钥加密文件")
)

var (
	wechatV1Magic = []byte{0x07, 0x08, 0x56, 0x31, 0x08, 0x07} // "\x07\x08V1\x08\x07"
	wechatV2Magic = []byte{0x07, 0x08, 0x56, 0x32, 0x08, 0x07} // "\x07\x08V2\x08\x07"
	wechatV1Key   = []byte("cfcd208495d565ef")                 // Static 16-byte AES-128-ECB key for V1 .dat
	pngSignature  = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}
	pngTail       = []byte{'I', 'E', 'N', 'D', 0xAE, 0x42, 0x60, 0x82}
)

// DetectImageExt inspects unencrypted magic bytes and returns the canonical lowercase extension
// (.gif, .png, .webp, .jpg, .bmp), rescuing NTQQ misnamed .jpg GIFs and WeChat extensionless files.
func DetectImageExt(b []byte) string {
	if len(b) < 6 {
		return ""
	}
	switch {
	case bytes.HasPrefix(b, []byte("GIF89a")) || bytes.HasPrefix(b, []byte("GIF87a")):
		return ".gif"
	case len(b) >= 8 && bytes.HasPrefix(b, pngSignature):
		return ".png"
	case len(b) >= 12 && bytes.Equal(b[0:4], []byte("RIFF")) && bytes.Equal(b[8:12], []byte("WEBP")):
		return ".webp"
	case b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF && isValidJPEGMarker(b[3]):
		return ".jpg"
	case len(b) >= 18 && b[0] == 'B' && b[1] == 'M':
		declared := binary.LittleEndian.Uint32(b[2:6])
		dibSize := binary.LittleEndian.Uint32(b[14:18])
		if declared == uint32(len(b)) || dibSize == 12 || dibSize == 40 || dibSize == 108 || dibSize == 124 {
			return ".bmp"
		}
	}
	return ""
}

func isValidJPEGMarker(m byte) bool {
	switch m {
	case 0xE0, 0xE1, 0xE2, 0xEE, 0xDB, 0xC0, 0xC2, 0xC4, 0xFE, 0xDD:
		return true
	default:
		return m >= 0xE0 && m <= 0xEF
	}
}

// DecodeStickerBytesInPlace decodes sticker bytes reusing raw's backing slice for XOR files
// (0 extra allocation for callers that own raw, such as ScanSourceStream).
func DecodeStickerBytesInPlace(raw []byte) ([]byte, string, DecodeKind, error) {
	if len(raw) < 16 {
		return nil, "", "", ErrUnrecognizedFormat
	}
	if ext := DetectImageExt(raw); ext != "" {
		return raw, ext, DecodeRaw, nil
	}
	if bytes.HasPrefix(raw, wechatV2Magic) {
		return nil, "", "", ErrWeChatV2Encrypted
	}
	if bytes.HasPrefix(raw, wechatV1Magic) {
		out, ext, err := decodeWeChatV1Dat(raw)
		if err != nil {
			return nil, "", "", err
		}
		return out, ext, DecodeWeChatV1, nil
	}
	if key, ext, ok := detectSingleByteXOR(raw); ok {
		xorBytesFast(raw, raw, key)
		return raw, ext, DecodeXOR, nil
	}
	return nil, "", "", ErrUnrecognizedFormat
}

// DecodeStickerBytes recovers standard image/GIF bytes from:
//  1. Direct GIF/PNG/JPEG/WebP/BMP files (including extensionless files or NTQQ GIFs saved with .jpg extension).
//  2. WeChat V1 .dat files (07 08 56 31 08 07: 15-byte header + AES-128-ECB + raw middle + tail XOR).
//  3. WeChat V0 .dat files (whole-file single-byte XOR obfuscation).
func DecodeStickerBytes(raw []byte) ([]byte, string, DecodeKind, error) {
	if len(raw) < 16 {
		return nil, "", "", ErrUnrecognizedFormat
	}

	// 1. Check direct unencrypted magic header first.
	if ext := DetectImageExt(raw); ext != "" {
		return raw, ext, DecodeRaw, nil
	}

	// 2. Check WeChat 4.x / 3.9+ V1 & V2 structured .dat headers.
	if bytes.HasPrefix(raw, wechatV2Magic) {
		return nil, "", "", ErrWeChatV2Encrypted
	}
	if bytes.HasPrefix(raw, wechatV1Magic) {
		out, ext, err := decodeWeChatV1Dat(raw)
		if err != nil {
			return nil, "", "", err
		}
		return out, ext, DecodeWeChatV1, nil
	}

	// 3. Check WeChat classic single-byte XOR .dat obfuscation (64-bit SWAR accelerated).
	if key, ext, ok := detectSingleByteXOR(raw); ok {
		out := make([]byte, len(raw))
		xorBytesFast(out, raw, key)
		return out, ext, DecodeXOR, nil
	}

	return nil, "", "", ErrUnrecognizedFormat
}

// xorBytesFast XORs src with single-byte key into dst using 64-bit word operations (~6-8x faster).
func xorBytesFast(dst, src []byte, key byte) {
	n := len(src)
	key64 := uint64(key) * 0x0101010101010101
	i := 0
	for ; i+32 <= n; i += 32 {
		binary.LittleEndian.PutUint64(dst[i:], binary.LittleEndian.Uint64(src[i:])^key64)
		binary.LittleEndian.PutUint64(dst[i+8:], binary.LittleEndian.Uint64(src[i+8:])^key64)
		binary.LittleEndian.PutUint64(dst[i+16:], binary.LittleEndian.Uint64(src[i+16:])^key64)
		binary.LittleEndian.PutUint64(dst[i+24:], binary.LittleEndian.Uint64(src[i+24:])^key64)
	}
	for ; i+8 <= n; i += 8 {
		binary.LittleEndian.PutUint64(dst[i:], binary.LittleEndian.Uint64(src[i:])^key64)
	}
	for ; i < n; i++ {
		dst[i] = src[i] ^ key
	}
}

// decodeWeChatV1Dat decodes a V1 WeChat .dat container:
//
//	[0:6]   signature: 07 08 56 31 08 07
//	[6:10]  aesSize (uint32 LE): unpadded plaintext byte count at start of image
//	[10:14] xorSize (uint32 LE): XOR-obfuscated byte count at tail of image
//	[14]    reserved header byte (total header = 15 bytes)
//	[15 : 15+aesAligned] PKCS#7-padded AES-128-ECB ciphertext with key "cfcd208495d565ef"
//	[15+aesAligned : len-xorSize] unencrypted middle bytes
//	[len-xorSize : len] single-byte XOR tail
func decodeWeChatV1Dat(raw []byte) ([]byte, string, error) {
	if len(raw) < 31 {
		return nil, "", ErrUnrecognizedFormat
	}
	aesSize := int(binary.LittleEndian.Uint32(raw[6:10]))
	xorSize := int(binary.LittleEndian.Uint32(raw[10:14]))
	if aesSize <= 0 || xorSize < 0 {
		return nil, "", ErrUnrecognizedFormat
	}
	// PKCS#7 always pads 1..16 bytes, so ciphertext size is strictly the next multiple of 16 above aesSize.
	aesAligned := aesSize + (16 - (aesSize % 16))
	if 15+aesAligned+xorSize > len(raw) {
		// Fallback in case a writer stored pre-aligned aesSize without extra block.
		if aesSize%16 == 0 && 15+aesSize+xorSize <= len(raw) {
			aesAligned = aesSize
		} else {
			return nil, "", fmt.Errorf("%w: V1 长度越界", ErrUnrecognizedFormat)
		}
	}

	block, err := aes.NewCipher(wechatV1Key)
	if err != nil {
		return nil, "", err
	}
	cipherSeg := raw[15 : 15+aesAligned]
	plainHead := make([]byte, len(cipherSeg))
	for off := 0; off < len(cipherSeg); off += aes.BlockSize {
		block.Decrypt(plainHead[off:off+aes.BlockSize], cipherSeg[off:off+aes.BlockSize])
	}
	// Strip PKCS#7 padding if present, then trim to exact aesSize.
	if unpadded, ok := stripPKCS7(plainHead, aes.BlockSize); ok && len(unpadded) == aesSize {
		plainHead = unpadded
	} else if aesSize <= len(plainHead) {
		plainHead = plainHead[:aesSize]
	}

	ext := DetectImageExt(plainHead)
	if ext == "" {
		return nil, "", ErrUnrecognizedFormat
	}

	midStart := 15 + aesAligned
	tailStart := len(raw) - xorSize
	midSeg := raw[midStart:tailStart]
	tailSeg := raw[tailStart:]

	out := make([]byte, 0, len(plainHead)+len(midSeg)+len(tailSeg))
	out = append(out, plainHead...)
	out = append(out, midSeg...)

	if xorSize > 0 {
		xorKey := deduceTailXORKey(ext, tailSeg)
		base := len(out)
		out = out[:base+len(tailSeg)]
		xorBytesFast(out[base:], tailSeg, xorKey)
	}
	return out, ext, nil
}

func stripPKCS7(b []byte, blockSize int) ([]byte, bool) {
	if len(b) == 0 || len(b)%blockSize != 0 {
		return nil, false
	}
	pad := int(b[len(b)-1])
	if pad <= 0 || pad > blockSize || pad > len(b) {
		return nil, false
	}
	for i := len(b) - pad; i < len(b); i++ {
		if int(b[i]) != pad {
			return nil, false
		}
	}
	return b[:len(b)-pad], true
}

func deduceTailXORKey(ext string, tail []byte) byte {
	n := len(tail)
	if n == 0 {
		return 0
	}
	switch ext {
	case ".gif":
		// Standard GIF streams terminate with trailer 0x3B (';').
		return tail[n-1] ^ 0x3B
	case ".png":
		if n >= len(pngTail) {
			k := tail[n-1] ^ pngTail[len(pngTail)-1]
			match := true
			for i := 0; i < len(pngTail); i++ {
				if (tail[n-len(pngTail)+i] ^ k) != pngTail[i] {
					match = false
					break
				}
			}
			if match {
				return k
			}
		}
		return tail[n-1] ^ 0x82
	case ".jpg":
		if n >= 2 {
			k1 := tail[n-2] ^ 0xFF
			k2 := tail[n-1] ^ 0xD9
			if k1 == k2 {
				return k1
			}
		}
	}
	return 0
}

func detectSingleByteXOR(raw []byte) (key byte, ext string, ok bool) {
	// 1. GIF89a / GIF87a (6-byte verification)
	for _, sig := range [][]byte{[]byte("GIF89a"), []byte("GIF87a")} {
		k := raw[0] ^ sig[0]
		if k != 0 && matchXORPrefix(raw, sig, k) {
			return k, ".gif", true
		}
	}
	// 2. PNG (8-byte signature verification)
	if len(raw) >= 8 {
		k := raw[0] ^ pngSignature[0]
		if k != 0 && matchXORPrefix(raw, pngSignature, k) {
			return k, ".png", true
		}
	}
	// 3. WebP: "RIFF" at 0..4 and "WEBP" at 8..12
	if len(raw) >= 12 {
		k := raw[0] ^ 'R'
		if k != 0 && matchXORPrefix(raw, []byte("RIFF"), k) && matchXORAt(raw, 8, []byte("WEBP"), k) {
			return k, ".webp", true
		}
	}
	// 4. JPEG: FF D8 FF + valid marker + either FF D9 trailer or valid segment length
	if len(raw) >= 10 {
		k := raw[0] ^ 0xFF
		if k != 0 && (raw[1]^k) == 0xD8 && (raw[2]^k) == 0xFF && isValidJPEGMarker(raw[3]^k) {
			tailMatch := (raw[len(raw)-2]^k) == 0xFF && (raw[len(raw)-1]^k) == 0xD9
			segLen := int(raw[4]^k)<<8 | int(raw[5]^k)
			if tailMatch || (segLen >= 4 && segLen < len(raw)) {
				return k, ".jpg", true
			}
		}
	}
	// 5. BMP: "BM" + exact 32-bit file size match
	if len(raw) >= 18 {
		k := raw[0] ^ 'B'
		if k != 0 && (raw[1]^k) == 'M' {
			sz := uint32(raw[2]^k) | uint32(raw[3]^k)<<8 | uint32(raw[4]^k)<<16 | uint32(raw[5]^k)<<24
			if sz == uint32(len(raw)) {
				return k, ".bmp", true
			}
		}
	}
	return 0, "", false
}

func matchXORPrefix(raw, sig []byte, key byte) bool {
	return matchXORAt(raw, 0, sig, key)
}

func matchXORAt(raw []byte, offset int, sig []byte, key byte) bool {
	if offset+len(sig) > len(raw) {
		return false
	}
	for i, want := range sig {
		if (raw[offset+i] ^ key) != want {
			return false
		}
	}
	return true
}
