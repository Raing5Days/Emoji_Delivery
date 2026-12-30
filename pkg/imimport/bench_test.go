package imimport

import "testing"

func BenchmarkDecodeWeChatXOR4MB(b *testing.B) {
	raw := make([]byte, 4*1024*1024)
	copy(raw, []byte("GIF89a"))
	for i := 6; i < len(raw); i++ {
		raw[i] = byte(i * 31)
	}
	for i := range raw {
		raw[i] ^= 0x5A
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := DecodeStickerBytes(raw); err != nil {
			b.Fatal(err)
		}
	}
}
