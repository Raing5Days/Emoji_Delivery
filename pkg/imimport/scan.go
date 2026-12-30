package imimport

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const (
	minStickerFileBytes = 64
	maxStickerFileBytes = 32 * 1024 * 1024
)

// Candidate is a decoded sticker ready to be compressed and added into library.Store.
type Candidate struct {
	RawBytes   []byte
	Ext        string
	Kind       DecodeKind
	Title      string
	Category   string
	Tags       []string
	SourcePath string
}

// ScanStats summarizes what a QQ/WeChat directory scan discovered and decoded.
type ScanStats struct {
	FilesExamined      int
	DecodedCount       int
	DecodedWeChatDat   int
	RescuedExtension   int
	SkippedThumbnails  int
	SkippedEncryptedV2 int
	SkippedNonImage    int
}

type rawEntry struct {
	path    string
	stem    string
	isThumb bool
	modUnix int64
}

// QuickCountCandidates performs a fast stat-free filename walk so discovered QQ/WeChat accounts
// display an immediate approximate count without allocating entries or sorting.
func QuickCountCandidates(root string, capCount int) int {
	if capCount <= 0 {
		capCount = 2000
	}
	seenStems := make(map[string]struct{}, min(capCount, 256))
	count := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		lowName := strings.ToLower(d.Name())
		if d.IsDir() {
			switch lowName {
			case "db_storage", "sqlite", "mmkv", "video", "voice", "weappicon", "applet", "wmpf", "xplugin", "radium", "crashinfo", "log", "logs":
				return filepath.SkipDir
			}
			return nil
		}
		if shouldSkipFilename(lowName) {
			return nil
		}
		stem, _ := normalizeStickerStem(d.Name())
		if stem != "" {
			if _, ok := seenStems[stem]; ok {
				return nil
			}
			seenStems[stem] = struct{}{}
		}
		count++
		if count >= capCount {
			return fs.SkipAll
		}
		return nil
	})
	return count
}

// ScanSourceStream walks src and streams each decoded sticker to emit without retaining all raw
// bytes in memory at once (keeps peak memory low even for 1000+ sticker QQ/WeChat folders).
func ScanSourceStream(src Source, maxItems int, emit func(Candidate) bool) ScanStats {
	if maxItems <= 0 {
		maxItems = 1500
	}
	var stats ScanStats
	files := collectOrderedFiles(src.Path, maxItems*3)

	seenStems := make(map[string]struct{}, len(files))
	emitted := 0

	for _, f := range files {
		if emitted >= maxItems {
			break
		}
		if f.stem != "" {
			if _, exists := seenStems[f.stem]; exists {
				stats.SkippedThumbnails++
				continue
			}
		}

		stats.FilesExamined++
		raw, err := os.ReadFile(f.path)
		if err != nil || len(raw) < minStickerFileBytes || len(raw) > maxStickerFileBytes {
			stats.SkippedNonImage++
			continue
		}

		decoded, ext, kind, err := DecodeStickerBytesInPlace(raw)
		if err != nil {
			if err == ErrWeChatV2Encrypted {
				stats.SkippedEncryptedV2++
			} else {
				stats.SkippedNonImage++
			}
			continue
		}

		if f.stem != "" {
			seenStems[f.stem] = struct{}{}
		}
		stats.DecodedCount++
		if kind == DecodeXOR || kind == DecodeWeChatV1 {
			stats.DecodedWeChatDat++
		} else if origExt := strings.ToLower(filepath.Ext(f.path)); origExt != ext {
			stats.RescuedExtension++
		}

		cat := src.SuggestedCategory
		if strings.TrimSpace(cat) == "" {
			cat = "导入表情"
		}
		emitted++
		if !emit(Candidate{
			RawBytes:   decoded,
			Ext:        ext,
			Kind:       kind,
			Title:      friendlyStickerTitle(src.App, f.path, f.stem),
			Category:   cat,
			Tags:       buildImportTags(src.App, ext, kind),
			SourcePath: f.path,
		}) {
			break
		}
	}
	return stats
}

// ScanSource walks a single discovered QQ/WeChat/Custom source, prioritizes Ori over Thumb,
// decodes raw/misnamed/XOR/V1-.dat sticker files, and returns ready-to-import Candidates.
func ScanSource(src Source, maxItems int) ([]Candidate, ScanStats) {
	if maxItems <= 0 {
		maxItems = 1500
	}
	out := make([]Candidate, 0, min(64, maxItems))
	stats := ScanSourceStream(src, maxItems, func(c Candidate) bool {
		out = append(out, c)
		return true
	})
	return out, stats
}

// collectOrderedFiles walks root, filters obvious non-sticker metadata/sidecars, and orders
// full-resolution ("Ori") files ahead of fallback ("Thumb") files and newest files first.
func collectOrderedFiles(root string, limit int) []rawEntry {
	var oriList []rawEntry
	var thumbList []rawEntry

	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		lowName := strings.ToLower(name)
		if d.IsDir() {
			// Skip unrelated temp/database/icon subdirectories if user picked a broad parent directory.
			switch lowName {
			case "db_storage", "sqlite", "mmkv", "video", "voice", "weappicon", "applet", "wmpf", "xplugin", "radium", "crashinfo", "log", "logs":
				return filepath.SkipDir
			}
			return nil
		}
		if shouldSkipFilename(lowName) {
			return nil
		}
		info, sErr := d.Info()
		if sErr != nil || !info.Mode().IsRegular() {
			return nil
		}
		sz := info.Size()
		if sz < minStickerFileBytes || sz > maxStickerFileBytes {
			return nil
		}

		inThumbDir := pathHasSegment(path, "thumb")
		stem, nameIsThumb := normalizeStickerStem(name)
		entry := rawEntry{
			path:    path,
			stem:    stem,
			isThumb: inThumbDir || nameIsThumb,
			modUnix: info.ModTime().Unix(),
		}
		if entry.isThumb {
			thumbList = append(thumbList, entry)
		} else {
			oriList = append(oriList, entry)
		}
		if limit > 0 && len(oriList) >= limit {
			return fs.SkipAll
		}
		return nil
	})

	// Sort newest stickers first within Ori, then fallback Thumb entries for missing stems.
	sort.Slice(oriList, func(i, j int) bool { return oriList[i].modUnix > oriList[j].modUnix })
	sort.Slice(thumbList, func(i, j int) bool { return thumbList[i].modUnix > thumbList[j].modUnix })

	oriStems := make(map[string]struct{}, len(oriList))
	for _, e := range oriList {
		if e.stem != "" {
			oriStems[e.stem] = struct{}{}
		}
	}
	merged := make([]rawEntry, 0, len(oriList)+len(thumbList))
	merged = append(merged, oriList...)
	for _, t := range thumbList {
		if t.stem != "" {
			if _, hasOri := oriStems[t.stem]; hasOri {
				continue
			}
		}
		merged = append(merged, t)
	}
	if limit > 0 && len(merged) > limit {
		merged = merged[:limit]
	}
	return merged
}

func shouldSkipFilename(lowName string) bool {
	if strings.HasPrefix(lowName, ".") {
		return true
	}
	for _, badSuffix := range []string{
		".db", ".db-wal", ".db-shm", ".ini", ".cfg", ".json", ".xml", ".txt", ".log",
		".crc", ".idx", ".tmp", ".temp", ".lock", ".mp4", ".silk", ".amr", ".mp3", ".wav", ".zip", ".7z",
	} {
		if strings.HasSuffix(lowName, badSuffix) {
			return true
		}
	}
	return false
}

func pathHasSegment(p, targetLower string) bool {
	for seg := range strings.SplitSeq(filepath.ToSlash(p), "/") {
		if strings.EqualFold(seg, targetLower) {
			return true
		}
	}
	return false
}

// normalizeStickerStem strips extension and WeChat/QQ thumbnail suffixes (_thumb, _thm, _t)
// so `<md5>` and `<md5>_thumb` share the exact same deduplication stem.
func normalizeStickerStem(fileName string) (stem string, isThumb bool) {
	base := fileName
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	// Handle double extensions such as `abc_t.dat` or `abc.gif.dat`
	if ext2 := filepath.Ext(base); ext2 != "" {
		lowExt2 := strings.ToLower(ext2)
		if lowExt2 == ".gif" || lowExt2 == ".png" || lowExt2 == ".jpg" || lowExt2 == ".webp" {
			base = strings.TrimSuffix(base, ext2)
		}
	}
	low := strings.ToLower(base)
	for _, suf := range []string{"_thumb", "_thm", "_small", "_s", "_t"} {
		if strings.HasSuffix(low, suf) && len(low) > len(suf)+6 {
			return low[:len(low)-len(suf)], true
		}
	}
	// Classic QQ sometimes appends trailing 't' to a 32-char hex MD5 (`<32hex>t`).
	if len(low) == 33 && low[32] == 't' && isHexString(low[:32]) {
		return low[:32], true
	}
	return low, false
}

func isHexString(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func friendlyStickerTitle(app AppKind, fullPath, stem string) string {
	base := filepath.Base(fullPath)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	clean := strings.TrimSpace(base)
	// If filename is an opaque MD5/SHA hex digest or random numeric cache ID, generate a clean readable title.
	if len(clean) >= 16 && (isHexString(clean) || isHexOrUnderscore(clean) || isAllDigits(clean)) {
		short := stem
		if len(short) > 6 {
			short = short[:6]
		}
		prefix := "导入表情"
		switch app {
		case AppWeChat:
			prefix = "微信表情"
		case AppQQ:
			prefix = "QQ表情"
		}
		return prefix + "_" + strings.ToUpper(short)
	}
	return clean
}

func isHexOrUnderscore(s string) bool {
	for _, r := range s {
		if r == '_' || r == '-' {
			continue
		}
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return true
}

func isAllDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return len(s) > 0
}

func buildImportTags(app AppKind, ext string, kind DecodeKind) []string {
	var tags []string
	switch app {
	case AppWeChat:
		tags = append(tags, "微信导入")
	case AppQQ:
		tags = append(tags, "QQ导入")
	default:
		tags = append(tags, "目录导入")
	}
	if ext == ".gif" {
		tags = append(tags, "动图")
	}
	if kind == DecodeXOR || kind == DecodeWeChatV1 {
		tags = append(tags, "dat解密")
	}
	return tags
}
