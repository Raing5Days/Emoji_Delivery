package library

import (
	"slices"
	"testing"

	"emojidelivery/pkg/compress"
)

func TestFilterSortedLRUAndAddedTimeAscDesc(t *testing.T) {
	// Simulate legacy items sharing an identical Unix-second AddedAt plus newer millisecond items.
	items := []Sticker{
		{ID: "c_newest_batch", Title: "最新批次C", Category: "默认分组", AddedAt: 1798800000},
		{ID: "b_mid_batch", Title: "中间批次B", Category: "默认分组", AddedAt: 1798800000},
		{ID: "a_oldest", Title: "最早贴纸A", Category: "默认分组", AddedAt: 1798700000},
	}

	desc := FilterSorted(items, CategoryAll, "", SortAddedDesc)
	asc := FilterSorted(items, CategoryAll, "", SortAddedAsc)

	descIDs := []string{desc[0].ID, desc[1].ID, desc[2].ID}
	wantDesc := []string{"c_newest_batch", "b_mid_batch", "a_oldest"}
	if !slices.Equal(descIDs, wantDesc) {
		t.Fatalf("SortAddedDesc = %v, want %v", descIDs, wantDesc)
	}

	// SortAddedAsc must be the exact reverse of SortAddedDesc even when AddedAt seconds tie.
	ascIDs := []string{asc[0].ID, asc[1].ID, asc[2].ID}
	wantAsc := []string{"a_oldest", "b_mid_batch", "c_newest_batch"}
	if !slices.Equal(ascIDs, wantAsc) {
		t.Fatalf("SortAddedAsc = %v, want %v", ascIDs, wantAsc)
	}

	// Before any sticker is used, SortLRU falls back cleanly to newest-added order.
	lruInitial := FilterSorted(items, CategoryAll, "", SortLRU)
	if lruInitial[0].ID != "c_newest_batch" || lruInitial[2].ID != "a_oldest" {
		t.Fatalf("initial SortLRU should fall back to AddedDesc, got %v", []string{lruInitial[0].ID, lruInitial[1].ID, lruInitial[2].ID})
	}

	// Mark oldest sticker used at t=1798800005s, then mid sticker used at t=1798800005500ms (mixed s/ms compatibility).
	items[2].UseCount = 3
	items[2].LastUsedAt = 1798800005
	items[1].UseCount = 1
	items[1].LastUsedAt = 1798800005500

	lruUsed := FilterSorted(items, CategoryAll, "", SortLRU)
	gotLRU := []string{lruUsed[0].ID, lruUsed[1].ID, lruUsed[2].ID}
	wantLRU := []string{"b_mid_batch", "a_oldest", "c_newest_batch"}
	if !slices.Equal(gotLRU, wantLRU) {
		t.Fatalf("SortLRU after usage = %v, want %v", gotLRU, wantLRU)
	}
}

func TestStoreMonotonicAddedAtAndRecordUseSubMillisecond(t *testing.T) {
	opts := compress.OptionsForPreset(compress.PresetWeChat)
	st, err := Open(t.TempDir(), opts)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := st.Snapshot()
	if len(items) < 3 {
		t.Fatalf("expected seeded starter items, got %d", len(items))
	}

	// Record two rapid consecutive uses in the same millisecond; monotonic stamps must distinguish them.
	oldestID := items[len(items)-1].ID
	secondID := items[len(items)-2].ID
	st.RecordUse(oldestID)
	st.RecordUse(secondID)

	after, _ := st.Snapshot()
	sorted := FilterSorted(after, CategoryAll, "", SortLRU)
	if sorted[0].ID != secondID || sorted[1].ID != oldestID {
		t.Fatalf("expected rapid RecordUse LRU order [%s, %s, ...], got [%s, %s]",
			secondID, oldestID, sorted[0].ID, sorted[1].ID)
	}
}
