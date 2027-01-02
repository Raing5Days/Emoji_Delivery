package library

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"emojidelivery/pkg/compress"
)

// Built-in virtual filter views.
const (
	CategoryAll    = "__all__"
	CategoryRecent = "__recent__"
	CategoryFav    = "__fav__"
	CategoryGIF    = "__gif__"
)

// SortMode controls how filtered stickers are ordered in Studio and Floating Drawer.
type SortMode string

const (
	SortLRU       SortMode = "lru"        // Most recently used first (LRU), falling back to newest added
	SortAddedDesc SortMode = "added_desc" // Added time descending (newest first)
	SortAddedAsc  SortMode = "added_asc"  // Added time ascending (oldest first)
)

// NormalizeSortMode returns a valid SortMode, defaulting to SortLRU.
func NormalizeSortMode(m SortMode) SortMode {
	switch m {
	case SortLRU, SortAddedDesc, SortAddedAsc:
		return m
	default:
		return SortLRU
	}
}

// normEpochMillis normalizes legacy Unix-second timestamps and millisecond timestamps onto one scale.
func normEpochMillis(ts int64) int64 {
	if ts <= 0 {
		return 0
	}
	if ts < 100_000_000_000 {
		return ts * 1000
	}
	return ts
}

// IsVirtualCategory reports whether cat is a built-in smart filter rather than a deletable user group.
func IsVirtualCategory(cat string) bool {
	return cat == "" || strings.HasPrefix(cat, "__")
}

// Sticker represents one managed sticker entry in the local library.
type Sticker struct {
	ID              string            `json:"id"`
	Title           string            `json:"title"`
	Category        string            `json:"category"`
	Tags            []string          `json:"tags"`
	Format          string            `json:"format"`
	Ext             string            `json:"ext"`
	Animated        bool              `json:"animated"`
	OriginalBytes   int               `json:"original_bytes"`
	CompressedBytes int               `json:"compressed_bytes"`
	OriginalWidth   int               `json:"original_width"`
	OriginalHeight  int               `json:"original_height"`
	Width           int               `json:"width"`
	Height          int               `json:"height"`
	OriginalFrames  int               `json:"original_frames"`
	Frames          int               `json:"frames"`
	PresetUsed      compress.PresetID `json:"preset_used"`
	HasOriginal     bool              `json:"has_original"`
	Favorite        bool              `json:"favorite"`
	UseCount        int               `json:"use_count"`
	AddedAt         int64             `json:"added_at"`
	UpdatedAt       int64             `json:"updated_at"`
	LastUsedAt      int64             `json:"last_used_at"`
	Revision        int               `json:"revision"`

	// Runtime-only derived fields (never serialized to index.json).
	FilePath     string `json:"-"`
	OriginalPath string `json:"-"`
	FileURI      string `json:"-"`
	OriginalURI  string `json:"-"`
	searchBlob   string `json:"-"`
}

// SavedPercent reports the compression ratio percentage in [0, 100).
func (s Sticker) SavedPercent() float64 {
	if s.OriginalBytes <= 0 || s.CompressedBytes >= s.OriginalBytes {
		return 0
	}
	return float64(s.OriginalBytes-s.CompressedBytes) * 100.0 / float64(s.OriginalBytes)
}

// WeChatReady reports whether the sticker fits WeChat's < 1 MB inline animated sticker rule.
func (s Sticker) WeChatReady() bool {
	return s.CompressedBytes > 0 && s.CompressedBytes <= 1000*1024
}

func buildSearchBlob(s *Sticker) string {
	var b strings.Builder
	b.Grow(len(s.Title) + len(s.Category) + len(s.Format) + len(s.Tags)*12 + 8)
	b.WriteString(strings.ToLower(s.Title))
	b.WriteByte(0)
	b.WriteString(strings.ToLower(s.Category))
	b.WriteByte(0)
	b.WriteString(strings.ToLower(s.Format))
	for _, t := range s.Tags {
		b.WriteByte(0)
		b.WriteString(strings.ToLower(t))
	}
	return b.String()
}

// CategoryCounts holds pre-aggregated counts for all smart and user categories from a single O(N) scan.
type CategoryCounts struct {
	All        int
	Recent     int
	Fav        int
	GIF        int
	ByCategory map[string]int
}

// For returns the count for any smart or user category in O(1).
func (c CategoryCounts) For(cat string) int {
	switch cat {
	case "", CategoryAll:
		return c.All
	case CategoryRecent:
		return c.Recent
	case CategoryFav:
		return c.Fav
	case CategoryGIF:
		return c.GIF
	default:
		return c.ByCategory[cat]
	}
}

// ComputeCategoryCounts tallies all smart and user category counts in one allocation-light O(N) pass.
func ComputeCategoryCounts(items []Sticker) CategoryCounts {
	cc := CategoryCounts{
		All:        len(items),
		ByCategory: make(map[string]int, 8),
	}
	for i := range items {
		it := &items[i]
		if it.UseCount > 0 || it.LastUsedAt > 0 {
			cc.Recent++
		}
		if it.Favorite {
			cc.Fav++
		}
		if it.Animated {
			cc.GIF++
		}
		if it.Category != "" {
			cc.ByCategory[it.Category]++
		}
	}
	return cc
}

// BatchEntry describes one sticker queued for parallel batch/stream import.
type BatchEntry struct {
	Raw      []byte
	Title    string
	Category string
	Tags     []string
}

// BatchResult summarizes a parallel batch or streaming import run.
type BatchResult struct {
	Imported   int
	SkippedDup int
	SavedBytes int64
	LastID     string
	LastCat    string
	FirstErr   error
}

type indexData struct {
	Version    int       `json:"version"`
	SeededDemo bool      `json:"seeded_demo"`
	Categories []string  `json:"categories"`
	Items      []Sticker `json:"items"`
}

// Store manages the on-disk sticker repository, original backups and JSON index.
type Store struct {
	mu          sync.Mutex
	rootDir     string
	stickersDir string
	origDir     string
	indexPath   string
	data        indexData
	idIndex     map[string]int // O(1) sticker ID -> index in data.Items
	lastStampMS int64          // Monotonic millisecond watermark for deterministic LRU & AddedAt order
	saveDirty   bool
	saveTimer   *time.Timer
}

func (s *Store) nextStampMSLocked() int64 {
	now := time.Now().UnixMilli()
	if now <= s.lastStampMS {
		now = s.lastStampMS + 1
	}
	s.lastStampMS = now
	return now
}

// Open opens or initializes a sticker Store under rootDir.
func Open(rootDir string, defaultOpts compress.Options) (*Store, error) {
	stickersDir := filepath.Join(rootDir, "stickers")
	origDir := filepath.Join(rootDir, "originals")
	if err := os.MkdirAll(stickersDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(origDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		rootDir:     rootDir,
		stickersDir: stickersDir,
		origDir:     origDir,
		indexPath:   filepath.Join(rootDir, "index.json"),
		idIndex:     make(map[string]int, 64),
		data: indexData{
			Version:    1,
			Categories: []string{"摸鱼日常", "工作飞书", "程序猿", "猫猫斗图"},
		},
	}
	loadedFromDisk := false
	if raw, err := os.ReadFile(s.indexPath); err == nil && len(raw) > 0 {
		if json.Unmarshal(raw, &s.data) == nil {
			loadedFromDisk = true
		}
	}
	for i := range s.data.Items {
		s.hydratePaths(&s.data.Items[i])
		if a := normEpochMillis(s.data.Items[i].AddedAt); a > s.lastStampMS {
			s.lastStampMS = a
		}
		if u := normEpochMillis(s.data.Items[i].LastUsedAt); u > s.lastStampMS {
			s.lastStampMS = u
		}
	}
	s.rebuildIndexLocked()
	if !loadedFromDisk && !s.data.SeededDemo && len(s.data.Items) == 0 {
		s.seedSamplesLocked(defaultOpts)
		s.data.SeededDemo = true
		_ = s.saveLocked()
	} else {
		s.sweepOrphanFilesLocked()
	}
	return s, nil
}

func (s *Store) rebuildIndexLocked() {
	clear(s.idIndex)
	for i := range s.data.Items {
		s.idIndex[s.data.Items[i].ID] = i
	}
}

// Flush immediately persists any pending debounced metadata writes (e.g. RecordUse) to disk.
func (s *Store) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.saveTimer != nil {
		s.saveTimer.Stop()
		s.saveTimer = nil
	}
	if s.saveDirty {
		s.saveDirty = false
		_ = s.saveLocked()
	}
}

func (s *Store) scheduleSaveLocked() {
	s.saveDirty = true
	if s.saveTimer != nil {
		s.saveTimer.Reset(800 * time.Millisecond)
		return
	}
	s.saveTimer = time.AfterFunc(800*time.Millisecond, func() {
		s.Flush()
	})
}

func (s *Store) sweepOrphanFilesLocked() {
	keepStickers := make(map[string]struct{}, len(s.data.Items))
	keepOrigs := make(map[string]struct{}, len(s.data.Items))
	for _, it := range s.data.Items {
		if it.FilePath != "" {
			keepStickers[filepath.Base(it.FilePath)] = struct{}{}
		}
		keepOrigs[it.ID+".orig"] = struct{}{}
	}
	if entries, err := os.ReadDir(s.stickersDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				if _, ok := keepStickers[e.Name()]; !ok {
					_ = os.Remove(filepath.Join(s.stickersDir, e.Name()))
				}
			}
		}
	}
	if entries, err := os.ReadDir(s.origDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				if _, ok := keepOrigs[e.Name()]; !ok {
					_ = os.Remove(filepath.Join(s.origDir, e.Name()))
				}
			}
		}
	}
}

func pathToFileURI(absPath string) string {
	slashed := filepath.ToSlash(absPath)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

func (s *Store) hydratePaths(it *Sticker) {
	ext := it.Ext
	if ext == "" {
		ext = ".gif"
	}
	fileName := fmt.Sprintf("%s_r%d%s", it.ID, it.Revision, ext)
	legacyName := it.ID + ext
	p := filepath.Join(s.stickersDir, fileName)
	if _, err := os.Stat(p); err != nil {
		if _, err2 := os.Stat(filepath.Join(s.stickersDir, legacyName)); err2 == nil {
			p = filepath.Join(s.stickersDir, legacyName)
		}
	}
	it.FilePath = p
	it.FileURI = pathToFileURI(p)

	origPath := filepath.Join(s.origDir, it.ID+".orig")
	if _, err := os.Stat(origPath); err == nil {
		it.HasOriginal = true
		it.OriginalPath = origPath
		it.OriginalURI = pathToFileURI(origPath)
	} else {
		it.HasOriginal = false
		it.OriginalPath = ""
		it.OriginalURI = ""
	}
	it.searchBlob = buildSearchBlob(it)
}

// saveLocked atomically persists compact index.json with a Windows file-lock fallback.
func (s *Store) saveLocked() error {
	s.data.SeededDemo = true
	s.saveDirty = false
	if s.saveTimer != nil {
		s.saveTimer.Stop()
		s.saveTimer = nil
	}
	raw, err := json.Marshal(s.data)
	if err != nil {
		return err
	}
	tmp := s.indexPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err == nil {
		if err := os.Rename(tmp, s.indexPath); err == nil {
			return nil
		}
		_ = os.Remove(tmp)
	}
	return os.WriteFile(s.indexPath, raw, 0o644)
}

func (s *Store) seedSamplesLocked(opts compress.Options) {
	for _, sp := range buildStarterSamples() {
		_, _ = s.importBytesLocked(sp.Data, sp.Title, sp.Category, sp.Tags, opts, true)
	}
}

// Snapshot returns a copy of all items and user categories.
func (s *Store) Snapshot() ([]Sticker, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]Sticker, len(s.data.Items))
	copy(items, s.data.Items)
	cats := make([]string, len(s.data.Categories))
	copy(cats, s.data.Categories)
	return items, cats
}

// Stats returns aggregate counts and total bytes before vs after compression.
func (s *Store) Stats() (count int, origTotal, compTotal int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Items {
		it := &s.data.Items[i]
		count++
		origTotal += int64(it.OriginalBytes)
		compTotal += int64(it.CompressedBytes)
	}
	return count, origTotal, compTotal
}

// AddCategory registers a custom user category if not already present.
func (s *Store) AddCategory(name string) error {
	name = strings.TrimSpace(name)
	if IsVirtualCategory(name) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Contains(s.data.Categories, name) {
		s.data.Categories = append(s.data.Categories, name)
		return s.saveLocked()
	}
	return nil
}

// DeleteCategory removes a user category. When deleteStickers is true, all stickers inside name
// are deleted too; when false, stickers inside name move safely to a fallback category.
func (s *Store) DeleteCategory(name string, deleteStickers bool) (affected int, fallbackCat string, err error) {
	name = strings.TrimSpace(name)
	if IsVirtualCategory(name) {
		return 0, "", fmt.Errorf("内置视图不可删除")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	s.data.Categories = slices.DeleteFunc(s.data.Categories, func(c string) bool { return c == name })

	if deleteStickers {
		kept := make([]Sticker, 0, len(s.data.Items))
		for _, it := range s.data.Items {
			if it.Category == name {
				affected++
				if it.FilePath != "" {
					_ = os.Remove(it.FilePath)
				}
				if it.OriginalPath != "" {
					_ = os.Remove(it.OriginalPath)
				}
				continue
			}
			kept = append(kept, it)
		}
		s.data.Items = kept
		s.rebuildIndexLocked()
		if len(s.data.Categories) == 0 {
			s.data.Categories = []string{"默认分组"}
		}
		fallbackCat = CategoryAll
		return affected, fallbackCat, s.saveLocked()
	}

	if len(s.data.Categories) > 0 {
		fallbackCat = s.data.Categories[0]
	} else {
		fallbackCat = "默认分组"
	}
	for i := range s.data.Items {
		if s.data.Items[i].Category == name {
			s.data.Items[i].Category = fallbackCat
			s.data.Items[i].searchBlob = buildSearchBlob(&s.data.Items[i])
			affected++
		}
	}
	if affected > 0 && !slices.Contains(s.data.Categories, fallbackCat) {
		s.data.Categories = append(s.data.Categories, fallbackCat)
	}
	return affected, fallbackCat, s.saveLocked()
}

// ImportFile reads a local image/GIF file, compresses it with opts, archives its raw bytes if keepOriginal is set, and indexes it.
func (s *Store) ImportFile(path, category string, opts compress.Options, keepOriginal bool) (Sticker, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Sticker{}, err
	}
	base := filepath.Base(path)
	title := strings.TrimSuffix(base, filepath.Ext(base))
	return s.ImportBytes(raw, title, category, nil, opts, keepOriginal)
}

func contentID(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// HasRawBytes reports in O(1) whether raw sticker bytes already exist in the store.
func (s *Store) HasRawBytes(raw []byte) bool {
	id := contentID(raw)
	s.mu.Lock()
	_, ok := s.idIndex[id]
	s.mu.Unlock()
	return ok
}

// ImportBytes compresses raw image/GIF bytes and inserts or updates the sticker in the library.
func (s *Store) ImportBytes(raw []byte, title, category string, tags []string, opts compress.Options, keepOriginal bool) (Sticker, error) {
	res, err := compress.CompressBytes(raw, opts)
	if err != nil {
		return Sticker{}, err
	}
	id := contentID(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	it, err := s.commitCompressedLocked(id, raw, res, title, category, tags, opts.Preset, keepOriginal)
	if err != nil {
		return Sticker{}, err
	}
	if err := s.saveLocked(); err != nil {
		return Sticker{}, err
	}
	return it, nil
}

// ImportBatch compresses entries in parallel across CPU cores and commits index.json once.
func (s *Store) ImportBatch(entries []BatchEntry, opts compress.Options, keepOriginal, skipExisting bool) BatchResult {
	return s.ImportStream(opts, keepOriginal, skipExisting, func(emit func(BatchEntry)) {
		for _, e := range entries {
			emit(e)
		}
	})
}

// ImportStream pulls entries from produce through a bounded parallel worker pool, keeping peak RAM
// small while saturating CPU cores and persisting index.json exactly once at the end.
func (s *Store) ImportStream(opts compress.Options, keepOriginal, skipExisting bool, produce func(emit func(BatchEntry))) BatchResult {
	type indexedJob struct {
		seq   int
		entry BatchEntry
	}
	workers := min(max(runtime.GOMAXPROCS(0), 2), 8)
	jobs := make(chan indexedJob, workers*2)

	type prepared struct {
		seq        int
		id         string
		it         Sticker
		oldPath    string
		isUpdate   bool
		savedBytes int64
	}

	var (
		resMu      sync.Mutex
		seenBatch  = make(map[string]struct{}, 64)
		preparedOk []prepared
		out        BatchResult
		wg         sync.WaitGroup
	)

	// Snapshot existing IDs and revisions once so workers can dedup & pick revision numbers without blocking.
	s.mu.Lock()
	existingRev := make(map[string]int, len(s.data.Items))
	defaultCat := "默认分组"
	if len(s.data.Categories) > 0 {
		defaultCat = s.data.Categories[0]
	}
	for i := range s.data.Items {
		existingRev[s.data.Items[i].ID] = s.data.Items[i].Revision
	}
	s.mu.Unlock()

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for item := range jobs {
				job := item.entry
				if len(job.Raw) == 0 {
					continue
				}
				id := contentID(job.Raw)

				resMu.Lock()
				if _, dupInBatch := seenBatch[id]; dupInBatch {
					out.SkippedDup++
					resMu.Unlock()
					continue
				}
				prevRev, existed := existingRev[id]
				if skipExisting && existed {
					out.SkippedDup++
					resMu.Unlock()
					continue
				}
				seenBatch[id] = struct{}{}
				resMu.Unlock()

				comp, err := compress.CompressBytes(job.Raw, opts)
				if err != nil {
					resMu.Lock()
					if out.FirstErr == nil {
						out.FirstErr = err
					}
					resMu.Unlock()
					continue
				}

				rev := 1
				if existed {
					rev = prevRev + 1
				}
				outName := fmt.Sprintf("%s_r%d%s", id, rev, comp.Ext)
				outPath := filepath.Join(s.stickersDir, outName)
				if err := os.WriteFile(outPath, comp.Data, 0o644); err != nil {
					resMu.Lock()
					if out.FirstErr == nil {
						out.FirstErr = err
					}
					resMu.Unlock()
					continue
				}
				hasOrig := false
				origPath := ""
				origURI := ""
				if keepOriginal {
					origPath = filepath.Join(s.origDir, id+".orig")
					if os.WriteFile(origPath, job.Raw, 0o644) == nil {
						hasOrig = true
						origURI = pathToFileURI(origPath)
					}
				}
				// Drop reference to raw bytes immediately so GC can reclaim them while other items run.
				job.Raw = nil

				cat := job.Category
				if IsVirtualCategory(cat) {
					cat = defaultCat
				}
				title := strings.TrimSpace(job.Title)
				if title == "" {
					title = "表情_" + id[:6]
				}
				now := time.Now().Unix()
				it := Sticker{
					ID:              id,
					Title:           title,
					Category:        cat,
					Tags:            job.Tags,
					Format:          comp.Format,
					Ext:             comp.Ext,
					Animated:        comp.Animated,
					OriginalBytes:   comp.OriginalBytes,
					CompressedBytes: comp.CompressedBytes,
					OriginalWidth:   comp.OriginalWidth,
					OriginalHeight:  comp.OriginalHeight,
					Width:           comp.Width,
					Height:          comp.Height,
					OriginalFrames:  comp.OriginalFrames,
					Frames:          comp.Frames,
					PresetUsed:      opts.Preset,
					HasOriginal:     hasOrig,
					AddedAt:         now,
					UpdatedAt:       now,
					Revision:        rev,
					FilePath:        outPath,
					FileURI:         pathToFileURI(outPath),
					OriginalPath:    origPath,
					OriginalURI:     origURI,
				}
				it.searchBlob = buildSearchBlob(&it)

				var saved int64
				if it.OriginalBytes > it.CompressedBytes {
					saved = int64(it.OriginalBytes - it.CompressedBytes)
				}

				resMu.Lock()
				preparedOk = append(preparedOk, prepared{
					seq:        item.seq,
					id:         id,
					it:         it,
					isUpdate:   existed,
					savedBytes: saved,
				})
				resMu.Unlock()
			}
		}()
	}

	nextSeq := 0
	produce(func(e BatchEntry) {
		jobs <- indexedJob{seq: nextSeq, entry: e}
		nextSeq++
	})
	close(jobs)
	wg.Wait()

	if len(preparedOk) == 0 {
		return out
	}
	slices.SortFunc(preparedOk, func(a, b prepared) int {
		return cmp.Compare(a.seq, b.seq)
	})

	// Single locked commit + single compact index.json write!
	s.mu.Lock()
	newItems := make([]Sticker, 0, len(preparedOk))
	for _, p := range preparedOk {
		it := p.it
		if !slices.Contains(s.data.Categories, it.Category) {
			s.data.Categories = append(s.data.Categories, it.Category)
		}
		if idx, exists := s.idIndex[it.ID]; exists {
			old := s.data.Items[idx]
			if old.FilePath != "" && old.FilePath != it.FilePath {
				_ = os.Remove(old.FilePath)
			}
			it.Favorite = old.Favorite
			it.UseCount = old.UseCount
			it.AddedAt = old.AddedAt
			it.LastUsedAt = old.LastUsedAt
			it.UpdatedAt = s.nextStampMSLocked()
			if len(it.Tags) == 0 {
				it.Tags = old.Tags
				it.searchBlob = buildSearchBlob(&it)
			}
			s.data.Items[idx] = it
		} else {
			stamp := s.nextStampMSLocked()
			it.AddedAt = stamp
			it.UpdatedAt = stamp
			newItems = append(newItems, it)
		}
		out.Imported++
		out.SavedBytes += p.savedBytes
		out.LastID = it.ID
		out.LastCat = it.Category
	}
	if len(newItems) > 0 {
		// Reverse so newest emitted item sits at index 0, matching single-item prepend order.
		slices.Reverse(newItems)
		combined := make([]Sticker, len(newItems)+len(s.data.Items))
		copy(combined, newItems)
		copy(combined[len(newItems):], s.data.Items)
		s.data.Items = combined
		s.rebuildIndexLocked()
	}
	_ = s.saveLocked()
	s.mu.Unlock()

	if len(preparedOk) >= 8 {
		runtime.GC()
		debug.FreeOSMemory()
	}
	return out
}

func (s *Store) importBytesLocked(raw []byte, title, category string, tags []string, opts compress.Options, keepOriginal bool) (Sticker, error) {
	res, err := compress.CompressBytes(raw, opts)
	if err != nil {
		return Sticker{}, err
	}
	return s.commitCompressedLocked(contentID(raw), raw, res, title, category, tags, opts.Preset, keepOriginal)
}

func (s *Store) commitCompressedLocked(id string, raw []byte, res *compress.Result, title, category string, tags []string, preset compress.PresetID, keepOriginal bool) (Sticker, error) {
	now := s.nextStampMSLocked()

	if IsVirtualCategory(category) {
		if len(s.data.Categories) > 0 {
			category = s.data.Categories[0]
		} else {
			category = "默认分组"
		}
	}
	if !slices.Contains(s.data.Categories, category) {
		s.data.Categories = append(s.data.Categories, category)
	}
	if strings.TrimSpace(title) == "" {
		title = "表情_" + id[:6]
	}

	if keepOriginal {
		origPath := filepath.Join(s.origDir, id+".orig")
		_ = os.WriteFile(origPath, raw, 0o644)
	}

	existingIdx, exists := s.idIndex[id]
	rev := 1
	if exists {
		rev = s.data.Items[existingIdx].Revision + 1
	}

	outName := fmt.Sprintf("%s_r%d%s", id, rev, res.Ext)
	outPath := filepath.Join(s.stickersDir, outName)
	if err := os.WriteFile(outPath, res.Data, 0o644); err != nil {
		return Sticker{}, err
	}

	it := Sticker{
		ID:              id,
		Title:           title,
		Category:        category,
		Tags:            tags,
		Format:          res.Format,
		Ext:             res.Ext,
		Animated:        res.Animated,
		OriginalBytes:   res.OriginalBytes,
		CompressedBytes: res.CompressedBytes,
		OriginalWidth:   res.OriginalWidth,
		OriginalHeight:  res.OriginalHeight,
		Width:           res.Width,
		Height:          res.Height,
		OriginalFrames:  res.OriginalFrames,
		Frames:          res.Frames,
		PresetUsed:      preset,
		AddedAt:         now,
		UpdatedAt:       now,
		Revision:        rev,
	}
	if exists {
		old := s.data.Items[existingIdx]
		if old.FilePath != "" && old.FilePath != outPath {
			_ = os.Remove(old.FilePath)
		}
		it.Favorite = old.Favorite
		it.UseCount = old.UseCount
		it.AddedAt = old.AddedAt
		it.LastUsedAt = old.LastUsedAt
		if len(it.Tags) == 0 {
			it.Tags = old.Tags
		}
		s.hydratePaths(&it)
		s.data.Items[existingIdx] = it
		return it, nil
	}

	s.hydratePaths(&it)
	s.data.Items = append([]Sticker{it}, s.data.Items...)
	s.rebuildIndexLocked()
	return it, nil
}

// Recompress re-runs compression on sticker id from its lossless original backup (or current file if pruned).
func (s *Store) Recompress(id string, opts compress.Options) (Sticker, error) {
	opts.ForceRecompress = true

	s.mu.Lock()
	idx, ok := s.idIndex[id]
	if !ok {
		s.mu.Unlock()
		return Sticker{}, fmt.Errorf("sticker %s not found", id)
	}
	cur := s.data.Items[idx]
	s.mu.Unlock()

	srcPath := cur.FilePath
	if cur.HasOriginal && cur.OriginalPath != "" {
		srcPath = cur.OriginalPath
	}
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return Sticker{}, err
	}
	res, err := compress.CompressBytes(raw, opts)
	if err != nil {
		return Sticker{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok = s.idIndex[id]
	if !ok {
		return Sticker{}, fmt.Errorf("sticker %s not found", id)
	}
	cur = s.data.Items[idx]
	oldPath := cur.FilePath
	cur.Revision++
	outName := fmt.Sprintf("%s_r%d%s", cur.ID, cur.Revision, res.Ext)
	outPath := filepath.Join(s.stickersDir, outName)
	if err := os.WriteFile(outPath, res.Data, 0o644); err != nil {
		return Sticker{}, err
	}
	if oldPath != "" && oldPath != outPath {
		_ = os.Remove(oldPath)
	}

	cur.Format = res.Format
	cur.Ext = res.Ext
	cur.Animated = res.Animated
	if cur.HasOriginal {
		cur.OriginalBytes = res.OriginalBytes
		cur.OriginalWidth = res.OriginalWidth
		cur.OriginalHeight = res.OriginalHeight
		cur.OriginalFrames = res.OriginalFrames
	}
	cur.CompressedBytes = res.CompressedBytes
	cur.Width = res.Width
	cur.Height = res.Height
	cur.Frames = res.Frames
	cur.PresetUsed = opts.Preset
	cur.UpdatedAt = time.Now().Unix()
	s.hydratePaths(&cur)
	s.data.Items[idx] = cur
	if err := s.saveLocked(); err != nil {
		return Sticker{}, err
	}
	return cur, nil
}

// RecompressAll batch-recompresses every sticker in parallel across CPU cores and commits index.json once.
func (s *Store) RecompressAll(opts compress.Options) (int, error) {
	opts.ForceRecompress = true
	items, _ := s.Snapshot()
	if len(items) == 0 {
		return 0, nil
	}

	type doneItem struct {
		id  string
		res *compress.Result
		rev int
		out string
	}

	workers := min(len(items), min(max(runtime.GOMAXPROCS(0), 2), 8))
	jobs := make(chan Sticker, workers*2)
	var (
		mu      sync.Mutex
		results = make([]doneItem, 0, len(items))
		wg      sync.WaitGroup
	)

	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for cur := range jobs {
				srcPath := cur.FilePath
				if cur.HasOriginal && cur.OriginalPath != "" {
					srcPath = cur.OriginalPath
				}
				raw, err := os.ReadFile(srcPath)
				if err != nil {
					continue
				}
				res, err := compress.CompressBytes(raw, opts)
				if err != nil {
					continue
				}
				rev := cur.Revision + 1
				outPath := filepath.Join(s.stickersDir, fmt.Sprintf("%s_r%d%s", cur.ID, rev, res.Ext))
				if err := os.WriteFile(outPath, res.Data, 0o644); err != nil {
					continue
				}
				res.Data = nil // Release compressed buffer immediately after writing to disk.
				mu.Lock()
				results = append(results, doneItem{id: cur.ID, res: res, rev: rev, out: outPath})
				mu.Unlock()
			}
		}()
	}

	for _, it := range items {
		jobs <- it
	}
	close(jobs)
	wg.Wait()

	if len(results) == 0 {
		return 0, nil
	}

	s.mu.Lock()
	updated := 0
	now := time.Now().Unix()
	for _, d := range results {
		idx, ok := s.idIndex[d.id]
		if !ok {
			_ = os.Remove(d.out)
			continue
		}
		cur := s.data.Items[idx]
		oldPath := cur.FilePath
		if oldPath != "" && oldPath != d.out {
			_ = os.Remove(oldPath)
		}
		cur.Revision = d.rev
		cur.Format = d.res.Format
		cur.Ext = d.res.Ext
		cur.Animated = d.res.Animated
		if cur.HasOriginal {
			cur.OriginalBytes = d.res.OriginalBytes
			cur.OriginalWidth = d.res.OriginalWidth
			cur.OriginalHeight = d.res.OriginalHeight
			cur.OriginalFrames = d.res.OriginalFrames
		}
		cur.CompressedBytes = d.res.CompressedBytes
		cur.Width = d.res.Width
		cur.Height = d.res.Height
		cur.Frames = d.res.Frames
		cur.PresetUsed = opts.Preset
		cur.UpdatedAt = now
		s.hydratePaths(&cur)
		s.data.Items[idx] = cur
		updated++
	}
	err := s.saveLocked()
	s.mu.Unlock()

	if updated >= 8 {
		runtime.GC()
		debug.FreeOSMemory()
	}
	return updated, err
}

// RecordUse increments usage count in O(1) and coalesces disk writes asynchronously for zero click latency.
func (s *Store) RecordUse(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.idIndex[id]
	if !ok {
		return
	}
	s.data.Items[idx].UseCount++
	s.data.Items[idx].LastUsedAt = s.nextStampMSLocked()
	s.scheduleSaveLocked()
}

// ToggleFavorite flips the favorite flag on sticker id in O(1).
func (s *Store) ToggleFavorite(id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.idIndex[id]
	if !ok {
		return false, fmt.Errorf("not found")
	}
	next := !s.data.Items[idx].Favorite
	s.data.Items[idx].Favorite = next
	return next, s.saveLocked()
}

// UpdateMeta updates a sticker's title, category and tags in O(1).
func (s *Store) UpdateMeta(id, title, category string, tags []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.idIndex[id]
	if !ok {
		return fmt.Errorf("not found")
	}
	if strings.TrimSpace(title) != "" {
		s.data.Items[idx].Title = strings.TrimSpace(title)
	}
	if !IsVirtualCategory(category) {
		s.data.Items[idx].Category = category
		if !slices.Contains(s.data.Categories, category) {
			s.data.Categories = append(s.data.Categories, category)
		}
	}
	if tags != nil {
		s.data.Items[idx].Tags = tags
	}
	s.data.Items[idx].searchBlob = buildSearchBlob(&s.data.Items[idx])
	return s.saveLocked()
}

// Delete removes sticker id from the index in O(1) lookup and cleans up its disk files best-effort.
func (s *Store) Delete(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.idIndex[id]
	if !ok {
		return "", fmt.Errorf("sticker not found")
	}
	it := s.data.Items[idx]
	s.data.Items = slices.Delete(s.data.Items, idx, idx+1)
	s.rebuildIndexLocked()
	err := s.saveLocked()
	if it.FilePath != "" {
		_ = os.Remove(it.FilePath)
	}
	if it.OriginalPath != "" {
		_ = os.Remove(it.OriginalPath)
	}
	return it.Title, err
}

// DeleteByCategory removes all stickers belonging to category name while keeping the category itself.
func (s *Store) DeleteByCategory(category string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	kept := make([]Sticker, 0, len(s.data.Items))
	for _, it := range s.data.Items {
		match := false
		switch category {
		case CategoryAll:
			match = true
		case CategoryFav:
			match = it.Favorite
		case CategoryGIF:
			match = it.Animated
		case CategoryRecent:
			match = it.UseCount > 0 || it.LastUsedAt > 0
		default:
			match = it.Category == category
		}
		if match {
			removed++
			if it.FilePath != "" {
				_ = os.Remove(it.FilePath)
			}
			if it.OriginalPath != "" {
				_ = os.Remove(it.OriginalPath)
			}
			continue
		}
		kept = append(kept, it)
	}
	s.data.Items = kept
	s.rebuildIndexLocked()
	return removed, s.saveLocked()
}

// PruneOriginals deletes cached raw originals to free disk space while keeping all compressed stickers.
func (s *Store) PruneOriginals() (freed int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Items {
		orig := s.data.Items[i].OriginalPath
		if orig != "" {
			if info, err := os.Stat(orig); err == nil {
				freed += info.Size()
			}
			_ = os.Remove(orig)
		}
		s.data.Items[i].HasOriginal = false
		s.data.Items[i].OriginalPath = ""
		s.data.Items[i].OriginalURI = ""
	}
	_ = s.saveLocked()
	return freed
}

// CategoryCount returns how many items belong to categoryFilter without allocating a result slice.
func CategoryCount(items []Sticker, categoryFilter string) int {
	switch categoryFilter {
	case "", CategoryAll:
		return len(items)
	case CategoryRecent:
		n := 0
		for i := range items {
			if items[i].UseCount > 0 || items[i].LastUsedAt > 0 {
				n++
			}
		}
		return n
	case CategoryFav:
		n := 0
		for i := range items {
			if items[i].Favorite {
				n++
			}
		}
		return n
	case CategoryGIF:
		n := 0
		for i := range items {
			if items[i].Animated {
				n++
			}
		}
		return n
	default:
		n := 0
		for i := range items {
			if items[i].Category == categoryFilter {
				n++
			}
		}
		return n
	}
}

func matchSticker(it *Sticker, categoryFilter, q string) bool {
	switch categoryFilter {
	case "", CategoryAll:
	case CategoryRecent:
		if it.UseCount == 0 && it.LastUsedAt == 0 {
			return false
		}
	case CategoryFav:
		if !it.Favorite {
			return false
		}
	case CategoryGIF:
		if !it.Animated {
			return false
		}
	default:
		if it.Category != categoryFilter {
			return false
		}
	}
	if q != "" {
		if it.searchBlob != "" {
			if !strings.Contains(it.searchBlob, q) {
				return false
			}
		} else {
			matched := strings.Contains(strings.ToLower(it.Title), q) ||
				strings.Contains(strings.ToLower(it.Category), q) ||
				strings.Contains(strings.ToLower(it.Format), q)
			if !matched {
				for _, tag := range it.Tags {
					if strings.Contains(strings.ToLower(tag), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				return false
			}
		}
	}
	return true
}

// Filter returns items matching categoryFilter and case-insensitive search query.
func Filter(items []Sticker, categoryFilter, query string) []Sticker {
	if categoryFilter == CategoryRecent {
		return FilterSorted(items, categoryFilter, query, SortLRU)
	}
	return FilterSorted(items, categoryFilter, query, SortAddedDesc)
}

// FilterSorted filters items by category and query, then orders them by SortLRU, SortAddedDesc, or SortAddedAsc
// without mutating the backing items slice. SortAddedAsc is guaranteed to be the exact reverse of SortAddedDesc.
func FilterSorted(items []Sticker, categoryFilter, query string, sortBy SortMode) []Sticker {
	if len(items) == 0 {
		return nil
	}
	sortBy = NormalizeSortMode(sortBy)
	q := strings.ToLower(strings.TrimSpace(query))

	idxs := make([]int, 0, min(len(items), 128))
	for i := range items {
		if matchSticker(&items[i], categoryFilter, q) {
			idxs = append(idxs, i)
		}
	}
	if len(idxs) == 0 {
		return nil
	}

	slices.SortFunc(idxs, func(ia, ib int) int {
		a := &items[ia]
		b := &items[ib]
		switch sortBy {
		case SortAddedAsc:
			if c := cmp.Compare(normEpochMillis(a.AddedAt), normEpochMillis(b.AddedAt)); c != 0 {
				return c
			}
			return cmp.Compare(ib, ia)
		case SortAddedDesc:
			if c := cmp.Compare(normEpochMillis(b.AddedAt), normEpochMillis(a.AddedAt)); c != 0 {
				return c
			}
			return cmp.Compare(ia, ib)
		default: // SortLRU
			usedA := a.LastUsedAt > 0 || a.UseCount > 0
			usedB := b.LastUsedAt > 0 || b.UseCount > 0
			if usedA != usedB {
				if usedA {
					return -1
				}
				return 1
			}
			if usedA && usedB {
				if c := cmp.Compare(normEpochMillis(b.LastUsedAt), normEpochMillis(a.LastUsedAt)); c != 0 {
					return c
				}
				if c := cmp.Compare(b.UseCount, a.UseCount); c != 0 {
					return c
				}
			}
			if c := cmp.Compare(normEpochMillis(b.AddedAt), normEpochMillis(a.AddedAt)); c != 0 {
				return c
			}
			return cmp.Compare(ia, ib)
		}
	})

	out := make([]Sticker, len(idxs))
	for k, idx := range idxs {
		out[k] = items[idx]
	}
	return out
}
