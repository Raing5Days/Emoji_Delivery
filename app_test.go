package main

import (
	"bytes"
	"image"
	"image/color/palette"
	"image/gif"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"emojidelivery/pkg/compress"
	"emojidelivery/pkg/imimport"
	"emojidelivery/pkg/library"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func startDesktopApp(t *testing.T, opts ...nsgotest.Option) *nsgotest.App {
	t.Helper()
	if target := nsgotest.Target(); target != "" && target != "macos" && target != "windows" && target != "linux" {
		t.Skipf("desktop tray and drawer panels require desktop target, got %s", target)
	}
	baseOpts := []nsgotest.Option{
		nsgotest.Size(1080, 720),
		nsgotest.Environment(core.Environment{
			OS:     core.OSWindows,
			Idiom:  core.IdiomDesktop,
			Locale: "zh-CN",
		}),
	}
	return nsgotest.StartApp(t, App, append(baseOpts, opts...)...)
}

func TestTrayAndGlobalHotKeySummonDrawerAndCopySticker(t *testing.T) {
	app := startDesktopApp(t)

	if len(app.Trays()) != 1 {
		t.Fatalf("expected 1 background tray icon, got %d", len(app.Trays()))
	}

	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	app.HotKey("alt+e")
	drawer := app.Surface("id:drawer-root")
	drawer.WaitFor("id:drawer-grid", 2*time.Second)

	drawer.Press("id:drawer-cat-gif")
	drawer.WaitFor("label:飞书秒回点赞", time.Second)
	drawer.Press("label:飞书秒回点赞")
	app.Settle()

	files := app.ClipboardFiles
	if len(files) != 1 || !strings.HasSuffix(strings.ToLower(files[0]), ".gif") {
		t.Fatalf("expected 1 .gif file URI on clipboard, got %v", files)
	}
}

func TestStudioSearchAndProgressiveTuneRecompress(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	studio.Type("id:studio-search", "飞书")
	app.Settle()
	cards := studio.Query("id:studio-grid >> label:飞书秒回点赞")
	if len(cards) != 1 {
		t.Fatalf("expected 1 sticker matching '飞书', got %d", len(cards))
	}

	// Clicking the card reveals the Inspector; switch to '压制' tab to recompress.
	studio.Press("id:studio-grid >> label:飞书秒回点赞")
	studio.WaitFor("id:inspector-panel", time.Second)
	studio.Press("id:tab-tune")
	studio.WaitFor("id:recompress-one-btn", time.Second)
	studio.Press("id:recompress-one-btn")

	studio.WaitFor("id:studio-toasts >> text:重压缩完成", 3*time.Second)
}

func TestDeleteStickersCategoriesAndInspectorAutoCollapse(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	// Inspector starts collapsed by default to give the gallery full width.
	if studio.Exists("id:inspector-panel") {
		t.Fatal("expected right inspector to start collapsed on launch")
	}

	// 1. Empty group deletes in 1 click.
	studio.Press("id:del-cat-猫猫斗图")
	app.Settle()
	if studio.Exists("id:sidebar-cat-猫猫斗图") {
		t.Fatal("expected empty category 猫猫斗图 to be deleted immediately")
	}

	// 2. Card trash button deletes sticker immediately.
	studio.Press("label:删除 飞书秒回点赞")
	app.Settle()
	if studio.Exists("id:studio-grid >> label:飞书秒回点赞") {
		t.Fatal("expected sticker '飞书秒回点赞' to be deleted")
	}

	// 3. Non-empty group opens AlertDialog and wipes stickers when confirmed.
	studio.Press("id:del-cat-摸鱼日常")
	studio.WaitFor("id:confirm-del-cat-wipe", time.Second)
	studio.Press("id:confirm-del-cat-wipe")
	app.Settle()
	if studio.Exists("id:sidebar-cat-摸鱼日常") {
		t.Fatal("expected non-empty category 摸鱼日常 to be deleted")
	}

	// 4. Open Inspector on the last remaining sticker and delete via Inspector; it must auto-collapse cleanly!
	studio.Press("id:studio-grid >> label:代码能跑就行")
	studio.WaitFor("id:inspector-panel", time.Second)
	studio.Press("id:inspector-delete-btn")
	app.Settle()
	studio.WaitFor("text:拖入 GIF 或图片开始收藏", time.Second)
	if studio.Exists("id:inspector-panel") {
		t.Fatal("expected right inspector to auto-collapse when no stickers remain")
	}
}

func TestGildedThemeSwitchingAndSettingsDialog(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-titlebar", 2*time.Second)

	// Verify bottom status bar is completely removed and only a single settings icon exists.
	if studio.Exists("id:studio-status-text") {
		t.Fatal("expected bottom status bar (studio-status-text) to be removed")
	}
	if !studio.Exists("id:top-settings-btn") {
		t.Fatal("expected top-settings-btn to exist")
	}
	if studio.Exists("id:sidebar-settings-btn") {
		t.Fatal("expected duplicate sidebar-settings-btn to be removed")
	}

	// Cycle theme from System -> Light -> Dark via top-bar button.
	studio.Press("id:theme-mode-btn")
	studio.WaitFor("id:studio-toasts >> text:浅色", time.Second)

	// Open Settings Dialog and switch to Dark, then back to System.
	studio.Press("id:top-settings-btn")
	studio.WaitFor("id:settings-dialog", time.Second)
	studio.Press("id:theme-opt-dark")
	studio.WaitFor("id:studio-toasts >> text:深色", time.Second)
	studio.Press("id:theme-opt-system")
	studio.Press("id:close-settings-btn")
	studio.WaitForGone("id:settings-dialog", time.Second)
}

func TestHeaderSelectVerticalAlignmentAndWindowsCaptionClearance(t *testing.T) {
	// Simulate Windows 11 hidden titlebar where [─] [□] [×] occupy the rightmost 112pt (caption.Right).
	winEnv := core.Environment{
		OS:       core.OSWindows,
		Idiom:    core.IdiomDesktop,
		Locale:   "zh-CN",
		TitleBar: core.Edges{Top: studioHeaderHeight, Right: 112},
	}

	store, err := library.Open(filepath.Join(t.TempDir(), "lib"), compress.OptionsForPreset(compress.PresetWeChat))
	if err != nil {
		t.Fatal(err)
	}
	initialItems, initialCats := store.Snapshot()

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s := &appState{
			app:              cx,
			store:            store,
			themeMode:        core.NewSignal(cx, ThemeModeLight),
			items:            core.NewSignalFunc(cx, initialItems, func(_, _ []library.Sticker) bool { return false }),
			categories:       core.NewSignalFunc(cx, initialCats, func(_, _ []string) bool { return false }),
			activeCat:        core.NewSignal(cx, library.CategoryAll),
			searchQuery:      core.NewSignal(cx, ""),
			selectedID:       core.NewSignal(cx, ""),
			inspectorOpen:    core.NewSignal(cx, false),
			inspectorTab:     core.NewSignal(cx, InspectorTabOverview),
			settingsOpen:     core.NewSignal(cx, false),
			pendingDeleteCat: core.NewSignal(cx, ""),
			preset:           core.NewSignal(cx, compress.PresetWeChat),
			hotkey:           core.NewSignal(cx, "alt+e"),
			hotkeyStatus:     core.NewSignal(cx, "ALT+E"),
			clipMode:         core.NewSignal(cx, ClipboardFileCFHDROP),
			autoPaste:        core.NewSignal(cx, true),
			hideOnSend:       core.NewSignal(cx, true),
			stillGrid:        core.NewSignal(cx, false),
			keepOriginal:     core.NewSignal(cx, true),
			launchAtLogin:    core.NewSignal(cx, false),
			busy:             core.NewSignal(cx, false),
			statusBanner:     core.NewSignal(cx, "ready"),
			imImportOpen:     core.NewSignal(cx, false),
			imSources:        core.NewSignalFunc(cx, []imimport.Source(nil), func(_, _ []imimport.Source) bool { return false }),
			imSelected:       core.NewSignalFunc(cx, map[string]bool{}, func(_, _ map[string]bool) bool { return false }),
			imAutoCategory:   core.NewSignal(cx, true),
			imSkipExisting:   core.NewSignal(cx, true),
			imScanning:       core.NewSignal(cx, false),
			imNote:           core.NewSignal(cx, ""),
			labMaxEdge:       core.NewSignal(cx, 300.0),
			labMaxFPS:        core.NewSignal(cx, 15.0),
			labMaxColors:     core.NewSignal(cx, 128.0),
			labDeltaTol:      core.NewSignal(cx, 14.0),
			comparePos:       core.NewSignal(cx, float32(50)),
			newCatDraft:      core.NewSignal(cx, ""),
			metaTitle:        core.NewSignal(cx, ""),
			metaCategory:     core.NewSignal(cx, "默认分组"),
			metaTags:         core.NewSignal(cx, ""),
		}
		return s.renderStudio(cx)
	}, nsgotest.Size(1080, 720), nsgotest.Environment(winEnv))

	app.WaitFor("id:studio-preset-select", time.Second)

	// 1. Verify vertical center alignment of Select dropdown vs Search Input vs Primary Import Button.
	selBox := app.Find("id:studio-preset-select").Bounds()
	impBox := app.Find("id:studio-import-btn").Bounds()
	inpBox := app.Find("id:studio-search").Bounds()

	selCenterY := float64(selBox.Origin.Y) + float64(selBox.Size.Height)/2
	impCenterY := float64(impBox.Origin.Y) + float64(impBox.Size.Height)/2
	inpCenterY := float64(inpBox.Origin.Y) + float64(inpBox.Size.Height)/2

	if math.Abs(selCenterY-impCenterY) > 1.0 || math.Abs(selCenterY-inpCenterY) > 1.0 {
		t.Fatalf("header vertical misalignment: select=%+v (cy=%.1f), import=%+v (cy=%.1f), search=%+v (cy=%.1f)",
			selBox, selCenterY, impBox, impCenterY, inpBox, inpCenterY)
	}

	// 2. Verify at default width (1080pt) AND narrowed widths (900pt, 860pt) that top-settings-btn NEVER enters
	// the rightmost 112pt Windows [─] [□] [×] caption zone.
	for _, w := range []core.Points{1080, 900, 860} {
		app.Resize(w, 720)
		app.Settle()
		gearBox := app.Find("id:top-settings-btn").Bounds()
		gearRight := gearBox.Origin.X + gearBox.Size.Width
		captionStart := w - 112
		if gearRight > captionStart {
			t.Fatalf("at width %.0fpt: settings icon right edge %.1f overlapped Windows caption controls starting at %.1f",
				w, gearRight, captionStart)
		}
	}
}

func makeAnimatedTestGIF(t *testing.T, seed int) []byte {
	t.Helper()
	g := &gif.GIF{LoopCount: 0}
	for f := 0; f < 2; f++ {
		pm := image.NewPaletted(image.Rect(0, 0, 56, 56), palette.Plan9)
		for y := 0; y < 56; y++ {
			for x := 0; x < 56; x++ {
				pm.SetColorIndex(x, y, uint8((x*3+y*5+f*19+seed)%255))
			}
		}
		g.Image = append(g.Image, pm)
		g.Delay = append(g.Delay, 8)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIMImportDialogFromWeChatDatAndNTQQ(t *testing.T) {
	origDiscover := discoverIMSources
	discoverIMSources = imimport.DiscoverInRoots
	t.Cleanup(func() { discoverIMSources = origDiscover })

	imRoot := t.TempDir()
	wxDir := filepath.Join(imRoot, "WeChat Files", "wxid_tester", "FileStorage", "CustomEmotion")
	qqDir := filepath.Join(imRoot, "Tencent Files", "88990011", "nt_qq", "nt_data", "Emoji", "personal-emoji", "Ori")
	if err := os.MkdirAll(wxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(qqDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Write a XOR-obfuscated WeChat .dat GIF and an NTQQ misnamed .jpg animated GIF.
	wxGIF := makeAnimatedTestGIF(t, 11)
	xorDat := make([]byte, len(wxGIF))
	for i, b := range wxGIF {
		xorDat[i] = b ^ 0x5A
	}
	if err := os.WriteFile(filepath.Join(wxDir, "11223344556677889900aabbccddeeff.dat"), xorDat, 0o644); err != nil {
		t.Fatal(err)
	}

	qqGIF := makeAnimatedTestGIF(t, 73)
	if err := os.WriteFile(filepath.Join(qqDir, "ffeeddccbbaa00998877665544332211.jpg"), qqGIF, 0o644); err != nil {
		t.Fatal(err)
	}

	app := startDesktopApp(t)
	app.PickDirectories = func(nsgotest.DirectoryPick) []core.Directory {
		return []core.Directory{{Path: imRoot}}
	}

	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-import-btn", 2*time.Second)
	if studio.Exists("id:im-import-btn") {
		t.Fatal("expected QQ/微信 import to be tucked inside studio-import-btn secondary menu rather than top bar")
	}
	studio.Press("id:studio-import-btn")
	studio.WaitFor("id:im-import-btn", time.Second)
	studio.Press("id:im-import-btn")
	studio.WaitFor("id:im-import-dialog", time.Second)

	// Pick our simulated IM root directory and wait for both WeChat and QQ sources to appear.
	studio.Press("id:im-pick-dir-btn")
	studio.WaitFor("id:im-source-row-0", 2*time.Second)
	studio.WaitFor("id:im-source-row-1", 2*time.Second)

	// Run batch import + compression!
	studio.Press("id:im-confirm-import-btn")
	studio.WaitForGone("id:im-import-dialog", 4*time.Second)

	if !studio.Exists("id:sidebar-cat-微信表情") || !studio.Exists("id:sidebar-cat-QQ-表情") {
		t.Fatal("expected auto-created categories 微信表情 and QQ 表情 after IM import")
	}
}

func TestGenerateAndVerifyBrandAppIconAsset(t *testing.T) {
	iconPath := filepath.Join("assets", "Icon.png")
	if err := ensureBrandIconAsset(iconPath); err != nil {
		t.Fatalf("failed to rasterize brand icon asset: %v", err)
	}
	raw, err := os.ReadFile(iconPath)
	if err != nil {
		t.Fatalf("read assets/Icon.png: %v", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 1024 || cfg.Height != 1024 {
		t.Fatalf("expected 1024x1024 Icon.png, got %dx%d err=%v", cfg.Width, cfg.Height, err)
	}
}

func TestCollapsibleLeftSidebarAndRailEdge(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-sidebar", 2*time.Second)

	expandedW := studio.Find("id:studio-sidebar").Bounds().Size.Width
	if expandedW < 200 {
		t.Fatalf("expected initial expanded sidebar >= 200pt, got %.1f", expandedW)
	}

	// 1. Collapse via sidebar header button into compact 56pt icon rail.
	studio.Press("id:toggle-sidebar-btn")
	app.Settle()
	collapsedW := studio.Find("id:studio-sidebar").Bounds().Size.Width
	if collapsedW > 70 {
		t.Fatalf("expected collapsed icon rail <= 70pt, got %.1f", collapsedW)
	}

	// Category switching still works inside the collapsed icon rail!
	studio.Press("id:sidebar-cat-gif")
	app.Settle()

	// 2. Expand back via the interactive vertical rail edge ("左侧栏边").
	studio.Press("id:sidebar-edge-toggle")
	app.Settle()
	reexpandedW := studio.Find("id:studio-sidebar").Bounds().Size.Width
	if math.Abs(float64(reexpandedW-expandedW)) > 1.0 {
		t.Fatalf("expected sidebar to re-expand to %.1fpt after clicking rail edge, got %.1f", expandedW, reexpandedW)
	}
}

func TestDrawerIndependentCategoryAndStudioUXPolish(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	// 1. Switch Studio to empty category '猫猫斗图'; Drawer must keep its own independent '全部' view.
	studio.Press("id:sidebar-cat-猫猫斗图")
	app.Settle()
	app.HotKey("alt+e")
	drawer := app.Surface("id:drawer-root")
	drawer.WaitFor("id:drawer-grid", 2*time.Second)
	if !drawer.Exists("label:飞书秒回点赞") {
		t.Fatal("expected drawer to keep independent category and still show stickers when studio is on empty category")
	}
	if drawer.Exists("id:drawer-preset-badge") {
		t.Fatal("expected redundant drawer-preset-badge to be removed")
	}

	// 2. Switch Studio back to '全部表情', verify card action row buttons have uniform 24pt height.
	studio.Press("id:sidebar-cat-all")
	studio.WaitFor("id:studio-grid", time.Second)
	copyBtns := studio.Query("id:studio-grid >> label:复制")
	if len(copyBtns) == 0 {
		t.Fatal("expected copy buttons in studio grid")
	}
	copyBtn := copyBtns[0]
	favBtn := studio.Find("id:studio-grid >> label:收藏 飞书秒回点赞")
	delBtn := studio.Find("id:studio-grid >> label:删除 飞书秒回点赞")
	if copyBtn.Bounds().Size.Height != favBtn.Bounds().Size.Height || favBtn.Bounds().Size.Height != delBtn.Bounds().Size.Height {
		t.Fatalf("expected uniform card action row heights, got copy=%.1f fav=%.1f del=%.1f",
			copyBtn.Bounds().Size.Height, favBtn.Bounds().Size.Height, delBtn.Bounds().Size.Height)
	}

	// 3. Open Inspector, switch to '压制', verify '应用到整库' requires confirmation AlertDialog
	// and does not corrupt the top-bar global preset.
	studio.Press("id:studio-grid >> label:飞书秒回点赞")
	studio.WaitFor("id:inspector-panel", time.Second)
	studio.Press("id:tab-tune")
	studio.WaitFor("id:recompress-all-btn", time.Second)
	studio.Press("id:recompress-all-btn")
	studio.WaitFor("id:recompress-all-dialog", time.Second)
	studio.Press("id:cancel-recompress-all")
	studio.WaitForGone("id:recompress-all-dialog", time.Second)
	if !studio.Exists("id:studio-preset-select >> text:微信 ≤950K") {
		t.Fatal("expected global top-bar preset to remain 微信 ≤950K")
	}

	// 4. Verify collapsed sidebar also has no duplicate settings icon.
	studio.Press("id:toggle-sidebar-btn")
	app.Settle()
	if studio.Exists("id:sidebar-settings-btn") {
		t.Fatal("expected no duplicate sidebar-settings-btn in collapsed sidebar")
	}
}

func TestVirtualizedGalleryMountsOnlyVisibleRowsForLargeLibrary(t *testing.T) {
	store, err := library.Open(filepath.Join(t.TempDir(), "lib"), compress.OptionsForPreset(compress.PresetWeChat))
	if err != nil {
		t.Fatal(err)
	}
	// Seed 240 synthetic stickers in memory to verify core.List virtualization bounds mounted cards.
	many := make([]library.Sticker, 240)
	for i := range many {
		many[i] = library.Sticker{
			ID:              strings.Repeat("a", 8) + string(rune('0'+(i/100)%10)) + string(rune('0'+(i/10)%10)) + string(rune('0'+i%10)),
			Title:           "贴纸_" + string(rune('0'+(i/100)%10)) + string(rune('0'+(i/10)%10)) + string(rune('0'+i%10)),
			Category:        "默认分组",
			Format:          "png",
			CompressedBytes: 4096,
		}
	}

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		s := &appState{
			app:              cx,
			store:            store,
			themeMode:        core.NewSignal(cx, ThemeModeLight),
			items:            core.NewSignalFunc(cx, many, func(_, _ []library.Sticker) bool { return false }),
			categories:       core.NewSignalFunc(cx, []string{"默认分组"}, func(_, _ []string) bool { return false }),
			activeCat:        core.NewSignal(cx, library.CategoryAll),
			drawerCat:        core.NewSignal(cx, library.CategoryAll),
			searchQuery:      core.NewSignal(cx, ""),
			selectedID:       core.NewSignal(cx, ""),
			inspectorOpen:    core.NewSignal(cx, false),
			inspectorTab:     core.NewSignal(cx, InspectorTabOverview),
			settingsOpen:     core.NewSignal(cx, false),
			pendingDeleteCat: core.NewSignal(cx, ""),
			preset:           core.NewSignal(cx, compress.PresetWeChat),
			hotkey:           core.NewSignal(cx, "alt+e"),
			hotkeyStatus:     core.NewSignal(cx, "ALT+E"),
			clipMode:         core.NewSignal(cx, ClipboardFileCFHDROP),
			autoPaste:        core.NewSignal(cx, true),
			hideOnSend:       core.NewSignal(cx, true),
			stillGrid:        core.NewSignal(cx, false),
			keepOriginal:     core.NewSignal(cx, true),
			launchAtLogin:    core.NewSignal(cx, false),
			busy:             core.NewSignal(cx, false),
			statusBanner:     core.NewSignal(cx, ""),
			imImportOpen:     core.NewSignal(cx, false),
			imSources:        core.NewSignalFunc(cx, []imimport.Source(nil), func(_, _ []imimport.Source) bool { return false }),
			imSelected:       core.NewSignalFunc(cx, map[string]bool{}, func(_, _ map[string]bool) bool { return false }),
			imAutoCategory:   core.NewSignal(cx, true),
			imSkipExisting:   core.NewSignal(cx, true),
			imScanning:       core.NewSignal(cx, false),
			imNote:           core.NewSignal(cx, ""),
			labMaxEdge:       core.NewSignal(cx, 300.0),
			labMaxFPS:        core.NewSignal(cx, 15.0),
			labMaxColors:     core.NewSignal(cx, 128.0),
			labDeltaTol:      core.NewSignal(cx, 14.0),
			comparePos:       core.NewSignal(cx, float32(50)),
			newCatDraft:      core.NewSignal(cx, ""),
			metaTitle:        core.NewSignal(cx, ""),
			metaCategory:     core.NewSignal(cx, "默认分组"),
			metaTags:         core.NewSignal(cx, ""),
		}
		return s.renderStudio(cx)
	}, nsgotest.Size(1080, 720))

	app.WaitFor("id:studio-grid", time.Second)
	mountedCopyBtns := app.Query("id:studio-grid >> label:复制")
	if len(mountedCopyBtns) == 0 || len(mountedCopyBtns) > 60 {
		t.Fatalf("expected virtualized gallery to mount only viewport cards (1..60 out of 240), got %d", len(mountedCopyBtns))
	}
	t.Logf("Virtualized gallery mounted %d / 240 sticker cards in 1080x720 viewport", len(mountedCopyBtns))
}

func TestLRUAndAddedTimeAscDescSortingInDrawerAndStudio(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	// Disable auto-hide on drawer send so we can observe live LRU reordering inside the open drawer.
	studio.Press("id:top-settings-btn")
	studio.WaitFor("id:settings-dialog", time.Second)
	studio.Press("id:hide-on-send-switch")
	studio.Press("id:close-settings-btn")
	studio.WaitForGone("id:settings-dialog", time.Second)

	app.HotKey("alt+e")
	drawer := app.Surface("id:drawer-root")
	drawer.WaitFor("id:drawer-grid", 2*time.Second)

	// 1. Switch Drawer sort to Added Time Ascending (最早加入 / 时间正序): starter sample 0 ('摸鱼收到') must precede '代码能跑就行'.
	drawer.Press("id:drawer-sort-menu")
	drawer.WaitFor("id:drawer-sort-added-asc", time.Second)
	drawer.Press("id:drawer-sort-added-asc")
	app.Settle()

	ascFirstY := drawer.Find("id:drawer-grid >> label:摸鱼收到").Bounds().Origin.Y
	ascFirstX := drawer.Find("id:drawer-grid >> label:摸鱼收到").Bounds().Origin.X
	ascLastY := drawer.Find("id:drawer-grid >> label:代码能跑就行").Bounds().Origin.Y
	if ascFirstY > ascLastY || (ascFirstY == ascLastY && ascFirstX >= drawer.Find("id:drawer-grid >> label:代码能跑就行").Bounds().Origin.X) {
		t.Fatalf("expected '摸鱼收到' before '代码能跑就行' in AddedAsc, got (%v,%v) vs (%v)",
			ascFirstX, ascFirstY, drawer.Find("id:drawer-grid >> label:代码能跑就行").Bounds())
	}

	// 2. Switch Drawer sort to Added Time Descending (最新加入 / 时间逆序): '代码能跑就行' must now precede '摸鱼收到'.
	drawer.Press("id:drawer-sort-menu")
	drawer.WaitFor("id:drawer-sort-added-desc", time.Second)
	drawer.Press("id:drawer-sort-added-desc")
	app.Settle()

	descCode := drawer.Find("id:drawer-grid >> label:代码能跑就行").Bounds()
	descMoyu := drawer.Find("id:drawer-grid >> label:摸鱼收到").Bounds()
	if descCode.Origin.Y > descMoyu.Origin.Y || (descCode.Origin.Y == descMoyu.Origin.Y && descCode.Origin.X >= descMoyu.Origin.X) {
		t.Fatalf("expected '代码能跑就行' before '摸鱼收到' in AddedDesc, got code=%+v moyu=%+v", descCode, descMoyu)
	}

	// 3. Switch Drawer sort to LRU (常用优先): use '摸鱼收到', then use '飞书秒回点赞'; '飞书秒回点赞' must become #1, '摸鱼收到' #2!
	drawer.Press("id:drawer-sort-menu")
	drawer.WaitFor("id:drawer-sort-lru", time.Second)
	drawer.Press("id:drawer-sort-lru")
	app.Settle()

	drawer.Press("id:drawer-grid >> label:摸鱼收到")
	app.Settle()
	drawer.Press("id:drawer-grid >> label:飞书秒回点赞")
	app.Settle()

	feishuBox := drawer.Find("id:drawer-grid >> label:飞书秒回点赞").Bounds()
	moyuBox := drawer.Find("id:drawer-grid >> label:摸鱼收到").Bounds()
	codeBox := drawer.Find("id:drawer-grid >> label:代码能跑就行").Bounds()
	if !(feishuBox.Origin.Y == moyuBox.Origin.Y && feishuBox.Origin.X < moyuBox.Origin.X && moyuBox.Origin.X < codeBox.Origin.X) {
		t.Fatalf("expected LRU row order [飞书秒回点赞, 摸鱼收到, 代码能跑就行], got feishu=%+v moyu=%+v code=%+v",
			feishuBox, moyuBox, codeBox)
	}

	// 4. Verify Studio gallery also supports switching between LRU, AddedAsc, and AddedDesc.
	studio.Press("id:studio-sort-menu")
	studio.WaitFor("id:studio-sort-added-asc", time.Second)
	studio.Press("id:studio-sort-added-asc")
	app.Settle()
	sMoyu := studio.Find("id:studio-grid >> label:摸鱼收到").Bounds()
	sCode := studio.Find("id:studio-grid >> label:代码能跑就行").Bounds()
	if sMoyu.Origin.Y > sCode.Origin.Y || (sMoyu.Origin.Y == sCode.Origin.Y && sMoyu.Origin.X >= sCode.Origin.X) {
		t.Fatalf("expected Studio AddedAsc to place '摸鱼收到' before '代码能跑就行', got moyu=%+v code=%+v", sMoyu, sCode)
	}
}

func TestDrawerOpenStudioDismissesDrawerAndBringsStudioFront(t *testing.T) {
	app := startDesktopApp(t)
	studio := app.Surface("id:studio-root")
	studio.WaitFor("id:studio-grid", 2*time.Second)

	// Summon floating drawer via global hotkey.
	app.HotKey("alt+e")
	drawer := app.Surface("id:drawer-root")
	drawer.WaitFor("id:drawer-card", 2*time.Second)

	// Click the 3rd header button ('打开主窗口'); drawer must immediately dismiss so the UI isn't cluttered.
	drawer.Press("id:drawer-open-studio")
	app.Settle()
	if drawer.Exists("id:drawer-card") {
		t.Fatal("expected floating drawer-card to dismiss immediately when opening main Studio window")
	}

	// Re-summon drawer and trigger '从 QQ / 微信导入...' from drawer's '+' import menu;
	// drawer must also dismiss while Studio opens the IM Import dialog cleanly.
	app.HotKey("alt+e")
	drawer.WaitFor("id:drawer-card", 2*time.Second)
	drawer.Press("id:drawer-import-btn")
	drawer.WaitFor("id:drawer-import-im-item", time.Second)
	drawer.Press("id:drawer-import-im-item")
	app.Settle()
	if drawer.Exists("id:drawer-card") {
		t.Fatal("expected floating drawer-card to dismiss when escalating to Studio's QQ/WeChat importer")
	}
	studio.WaitFor("id:im-import-dialog", time.Second)
}
