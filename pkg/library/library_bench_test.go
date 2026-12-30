package library

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"emojidelivery/pkg/compress"
)

func makeBenchPNG(seed int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 240, 240))
	for y := 20; y < 220; y++ {
		for x := 20; x < 220; x++ {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x + seed*13) & 255),
				G: uint8((y + seed*29) & 255),
				B: uint8((seed * 53) & 255),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func makeSyntheticItems(n int) ([]Sticker, []string) {
	cats := []string{"摸鱼日常", "工作飞书", "程序猿", "猫猫斗图", "微信表情", "QQ 表情"}
	items := make([]Sticker, n)
	for i := range items {
		items[i] = Sticker{
			ID:              fmt.Sprintf("%016x", i+1),
			Title:           fmt.Sprintf("QQ表情_%06X", i),
			Category:        cats[i%len(cats)],
			Tags:            []string{"qq导入", "动图", cats[i%len(cats)]},
			Format:          "gif",
			Animated:        i%3 == 0,
			Favorite:        i%7 == 0,
			UseCount:        i % 5,
			LastUsedAt:      int64(i * 10),
			CompressedBytes: 32000 + i*10,
			OriginalBytes:   200000,
		}
		items[i].searchBlob = buildSearchBlob(&items[i])
	}
	return items, cats
}

func BenchmarkSidebarCountsAndFilter1000(b *testing.B) {
	items, cats := makeSyntheticItems(1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		cc := ComputeCategoryCounts(items)
		_ = cc.For(CategoryAll)
		_ = cc.For(CategoryRecent)
		_ = cc.For(CategoryFav)
		_ = cc.For(CategoryGIF)
		for _, c := range cats {
			_ = cc.For(c)
		}
		_ = Filter(items, CategoryAll, "飞书")
	}
}

func BenchmarkStoreImportAndRecordUse(b *testing.B) {
	opts := compress.OptionsForPreset(compress.PresetWeChat)
	entries := make([]BatchEntry, 24)
	for i := range entries {
		entries[i] = BatchEntry{
			Raw:      makeBenchPNG(i + 1),
			Title:    fmt.Sprintf("s_%d", i),
			Category: "默认分组",
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st, err := Open(b.TempDir(), opts)
		if err != nil {
			b.Fatal(err)
		}
		st.ImportBatch(entries, opts, false, false)
		items, _ := st.Snapshot()
		for j := 0; j < 20 && j < len(items); j++ {
			st.RecordUse(items[j].ID)
		}
		st.Flush()
	}
}

func BenchmarkRecordUseClickHotPath(b *testing.B) {
	opts := compress.OptionsForPreset(compress.PresetWeChat)
	st, err := Open(b.TempDir(), opts)
	if err != nil {
		b.Fatal(err)
	}
	items, _ := st.Snapshot()
	id := items[0].ID
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		st.RecordUse(id)
	}
	b.StopTimer()
	st.Flush()
}
