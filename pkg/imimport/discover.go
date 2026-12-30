package imimport

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"
)

// AppKind identifies which IM client a discovered sticker folder belongs to.
type AppKind string

const (
	AppWeChat AppKind = "微信"
	AppQQ     AppKind = "QQ"
	AppCustom AppKind = "自定义目录"
)

// Source describes a discovered local QQ or WeChat sticker directory on disk.
type Source struct {
	ID                string
	App               AppKind
	Account           string
	KindLabel         string
	Path              string
	SuggestedCategory string
	ApproxCount       int
	DefaultSelected   bool
}

// DisplayTitle formats a concise human-readable label for checklists.
func (s Source) DisplayTitle() string {
	if s.Account != "" {
		return string(s.App) + " · " + s.Account + " (" + s.KindLabel + ")"
	}
	return string(s.App) + " · " + s.KindLabel
}

// DiscoverInRoots probes only the supplied roots for WeChat and QQ sticker directories
// without inspecting host OS drives or user profile directories.
func DiscoverInRoots(roots ...string) []Source {
	var wechat3Bases, wechat4Bases, qqBases []string
	for _, r := range uniqueDirs(roots) {
		wechat3Bases = append(wechat3Bases, filepath.Join(r, "WeChat Files"))
		wechat4Bases = append(wechat4Bases, filepath.Join(r, "xwechat_files"))
		qqBases = append(qqBases, filepath.Join(r, "Tencent Files"))
		switch strings.ToLower(filepath.Base(r)) {
		case "wechat files":
			wechat3Bases = append(wechat3Bases, r)
		case "xwechat_files":
			wechat4Bases = append(wechat4Bases, r)
		case "tencent files":
			qqBases = append(qqBases, r)
		}
	}
	return discoverFromBases(wechat3Bases, wechat4Bases, qqBases)
}

// DiscoverSources probes standard and config-relocated Windows directories for WeChat (3.x & 4.x)
// and QQ (NTQQ 9.9+ & Classic QQ) custom sticker folders, plus any caller-supplied extraRoots.
func DiscoverSources(extraRoots ...string) []Source {
	home, _ := os.UserHomeDir()
	appData := os.Getenv("APPDATA")
	publicDir := os.Getenv("PUBLIC")
	if home != "" && appData == "" && runtime.GOOS == "windows" {
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	if publicDir == "" && runtime.GOOS == "windows" {
		publicDir = `C:\Users\Public`
	}

	docRoots := candidateDocumentRoots(home, extraRoots...)

	var wechat3Bases []string
	var wechat4Bases []string
	var qqBases []string

	// 1. Check WeChat 3.x relocation config (%APPDATA%\Tencent\WeChat\All Users\config\3ebffe94.ini)
	if appData != "" {
		iniPath := filepath.Join(appData, "Tencent", "WeChat", "All Users", "config", "3ebffe94.ini")
		if custom := parseWeChatSaveIni(iniPath, home); custom != "" {
			if strings.EqualFold(filepath.Base(custom), "WeChat Files") {
				wechat3Bases = append(wechat3Bases, custom)
			} else {
				wechat3Bases = append(wechat3Bases, filepath.Join(custom, "WeChat Files"), custom)
			}
		}
	}

	// 2. Check QQ / NTQQ relocation config (%PUBLIC%\Documents\Tencent\QQ\UserDataInfo.ini)
	if publicDir != "" {
		qqIni := filepath.Join(publicDir, "Documents", "Tencent", "QQ", "UserDataInfo.ini")
		if custom := parseQQUserDataIni(qqIni); custom != "" {
			if strings.EqualFold(filepath.Base(custom), "Tencent Files") {
				qqBases = append(qqBases, custom)
			} else {
				qqBases = append(qqBases, filepath.Join(custom, "Tencent Files"), custom)
			}
		}
	}

	// 3. Standard & multi-drive roots
	if home != "" {
		wechat4Bases = append(wechat4Bases, filepath.Join(home, "xwechat_files"))
	}
	for _, r := range docRoots {
		wechat3Bases = append(wechat3Bases, filepath.Join(r, "WeChat Files"))
		wechat4Bases = append(wechat4Bases, filepath.Join(r, "xwechat_files"))
		qqBases = append(qqBases, filepath.Join(r, "Tencent Files"))
		// Allow extraRoots passed directly as WeChat Files / xwechat_files / Tencent Files
		base := strings.ToLower(filepath.Base(r))
		switch base {
		case "wechat files":
			wechat3Bases = append(wechat3Bases, r)
		case "xwechat_files":
			wechat4Bases = append(wechat4Bases, r)
		case "tencent files":
			qqBases = append(qqBases, r)
		}
	}

	return discoverFromBases(wechat3Bases, wechat4Bases, qqBases)
}

func discoverFromBases(wechat3Bases, wechat4Bases, qqBases []string) []Source {
	seenPaths := make(map[string]struct{})
	var out []Source

	addSource := func(src Source) {
		clean := filepath.Clean(src.Path)
		key := strings.ToLower(clean)
		if _, dup := seenPaths[key]; dup {
			return
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		cnt := QuickCountCandidates(clean, 2500)
		if cnt == 0 {
			return
		}
		seenPaths[key] = struct{}{}
		src.Path = clean
		src.ID = key
		src.ApproxCount = cnt
		out = append(out, src)
	}

	// Probe WeChat 3.x accounts
	for _, base := range uniqueDirs(wechat3Bases) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, acc := range entries {
			if !acc.IsDir() || isWeChatSharedDir(acc.Name()) {
				continue
			}
			accDir := filepath.Join(base, acc.Name())
			addSource(Source{
				App:               AppWeChat,
				Account:           acc.Name(),
				KindLabel:         "收藏与斗图表情",
				Path:              filepath.Join(accDir, "FileStorage", "CustomEmotion"),
				SuggestedCategory: "微信表情",
				DefaultSelected:   true,
			})
			addSource(Source{
				App:               AppWeChat,
				Account:           acc.Name(),
				KindLabel:         "自定义表情",
				Path:              filepath.Join(accDir, "CustomEmotion"),
				SuggestedCategory: "微信表情",
				DefaultSelected:   true,
			})
		}
	}

	// Probe WeChat 4.x (xwechat_files) accounts
	for _, base := range uniqueDirs(wechat4Bases) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, acc := range entries {
			if !acc.IsDir() || isWeChatSharedDir(acc.Name()) {
				continue
			}
			accDir := filepath.Join(base, acc.Name())
			addSource(Source{
				App:               AppWeChat,
				Account:           acc.Name(),
				KindLabel:         "4.x 收藏表情库",
				Path:              filepath.Join(accDir, "business", "emoticon"),
				SuggestedCategory: "微信表情",
				DefaultSelected:   true,
			})
			addSource(Source{
				App:               AppWeChat,
				Account:           acc.Name(),
				KindLabel:         "自定义表情",
				Path:              filepath.Join(accDir, "FileStorage", "CustomEmotion"),
				SuggestedCategory: "微信表情",
				DefaultSelected:   true,
			})
			// Monthly cache/YYYY-MM/Emoticon directories in WeChat 4.x
			if months, err := os.ReadDir(filepath.Join(accDir, "cache")); err == nil {
				for _, m := range months {
					if !m.IsDir() {
						continue
					}
					addSource(Source{
						App:               AppWeChat,
						Account:           acc.Name(),
						KindLabel:         "表情缓存 " + m.Name(),
						Path:              filepath.Join(accDir, "cache", m.Name(), "Emoticon"),
						SuggestedCategory: "微信表情",
						DefaultSelected:   true,
					})
				}
			}
		}
	}

	// Probe NTQQ & Classic QQ accounts
	for _, base := range uniqueDirs(qqBases) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, acc := range entries {
			if !acc.IsDir() || isQQSharedDir(acc.Name()) {
				continue
			}
			accDir := filepath.Join(base, acc.Name())

			// NTQQ: nt_qq or nt_qq_<hash>
			if subEntries, err := os.ReadDir(accDir); err == nil {
				for _, sub := range subEntries {
					if !sub.IsDir() || !strings.HasPrefix(strings.ToLower(sub.Name()), "nt_qq") {
						continue
					}
					emojiRoot := filepath.Join(accDir, sub.Name(), "nt_data", "Emoji")
					for _, favName := range []string{"personal-emoji", "personal_emoji", "emoji-fav"} {
						addSource(Source{
							App:               AppQQ,
							Account:           acc.Name(),
							KindLabel:         "NTQQ 收藏表情",
							Path:              filepath.Join(emojiRoot, favName),
							SuggestedCategory: "QQ 表情",
							DefaultSelected:   true,
						})
					}
					addSource(Source{
						App:               AppQQ,
						Account:           acc.Name(),
						KindLabel:         "NTQQ 聊天接收表情",
						Path:              filepath.Join(emojiRoot, "emoji-recv"),
						SuggestedCategory: "QQ 表情",
						DefaultSelected:   false, // Opt-in so chat history spam doesn't flood favorites by default
					})
				}
			}

			// Classic QQ: Image\CustomFace & Image\Image\CustomFace
			for _, rel := range []string{
				filepath.Join("Image", "CustomFace"),
				filepath.Join("Image", "Image", "CustomFace"),
				"CustomFace",
			} {
				addSource(Source{
					App:               AppQQ,
					Account:           acc.Name(),
					KindLabel:         "QQ 自定义表情",
					Path:              filepath.Join(accDir, rel),
					SuggestedCategory: "QQ 表情",
					DefaultSelected:   true,
				})
			}
		}
	}

	return out
}

func candidateDocumentRoots(home string, extra ...string) []string {
	var roots []string
	roots = append(roots, extra...)
	if home != "" {
		roots = append(roots,
			filepath.Join(home, "Documents"),
			filepath.Join(home, "OneDrive", "Documents"),
			filepath.Join(home, "OneDrive", "文档"),
		)
	}
	if runtime.GOOS == "windows" {
		for _, drive := range []string{"C:", "D:", "E:", "F:", "G:"} {
			roots = append(roots,
				drive+`\`,
				filepath.Join(drive+`\`, "Documents"),
				filepath.Join(drive+`\`, "My Documents"),
			)
		}
	}
	return uniqueDirs(roots)
}

func uniqueDirs(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		k := strings.ToLower(clean)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func isWeChatSharedDir(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return slices.Contains([]string{"all users", "all_users", "applet", "wmpf", "backup", "locales", "config"}, low)
}

func isQQSharedDir(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return slices.Contains([]string{"all users", "all_users", "nt_qq_global", "qqvip", "com.tencent.qq"}, low)
}

func parseWeChatSaveIni(iniPath, home string) string {
	raw, err := os.ReadFile(iniPath)
	if err != nil || len(raw) == 0 {
		return ""
	}
	text := strings.TrimSpace(decodeIniBytes(raw))
	if text == "" {
		return ""
	}
	// Take first non-empty line
	if idx := strings.IndexAny(text, "\r\n"); idx >= 0 {
		text = strings.TrimSpace(text[:idx])
	}
	if strings.EqualFold(text, "MyDocument:") {
		if home != "" {
			return filepath.Join(home, "Documents")
		}
		return ""
	}
	return text
}

func parseQQUserDataIni(iniPath string) string {
	raw, err := os.ReadFile(iniPath)
	if err != nil || len(raw) == 0 {
		return ""
	}
	text := decodeIniBytes(raw)
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if k, v, ok := strings.Cut(line, "="); ok && strings.EqualFold(strings.TrimSpace(k), "UserDataSavePath") {
			val := strings.TrimSpace(v)
			if val != "" {
				return val
			}
		}
	}
	return ""
}

func decodeIniBytes(raw []byte) string {
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		u16 := make([]uint16, (len(raw)-2)/2)
		for i := range u16 {
			u16[i] = binary.LittleEndian.Uint16(raw[2+i*2:])
		}
		return string(utf16.Decode(u16))
	}
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	return string(bytes.Trim(raw, "\x00"))
}
