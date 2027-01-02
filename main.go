package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"emojidelivery/pkg/compress"
	"emojidelivery/pkg/imimport"
	"emojidelivery/pkg/library"
	"emojidelivery/pkg/winpaste"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// ClipboardMode selects how a clicked sticker is written to the OS clipboard.
type ClipboardMode string

const (
	ClipboardFileCFHDROP ClipboardMode = "file"
	ClipboardBitmap      ClipboardMode = "bitmap"
)

// InspectorTab separates routine sticker metadata from advanced compression tuning knobs.
type InspectorTab string

const (
	InspectorTabOverview InspectorTab = "overview"
	InspectorTabTune     InspectorTab = "tune"
)

const studioHeaderHeight core.Points = 50

func main() {
	nsgo.Run(
		App,
		nsgo.WindowSize(1080, 720),
		nsgo.WindowTitleBar(desktop.TitleBarHidden, studioHeaderHeight),
	)
}

type appState struct {
	app   *core.Scope
	store *library.Store

	// Persistent preferences
	themeModeStored    *core.Persisted[string]
	presetStored       *core.Persisted[string]
	hotkeyStored       *core.Persisted[string]
	clipModeStored     *core.Persisted[string]
	autoPasteStored    *core.Persisted[bool]
	hideOnSendStored   *core.Persisted[bool]
	stillGridStored    *core.Persisted[bool]
	keepOrigStored         *core.Persisted[bool]
	sidebarCollapsedStored *core.Persisted[bool]
	closeToTaskbarStored   *core.Persisted[bool]
	studioSortStored       *core.Persisted[string]
	drawerSortStored       *core.Persisted[string]
	customMaxEdgeStore     *core.Persisted[int]
	customMaxFPSStore      *core.Persisted[int]
	customColorsStore      *core.Persisted[int]
	customDeltaStore       *core.Persisted[int]
	imCustomRootStored     *core.Persisted[string]

	// Live reactive signals (engine goroutine exclusively)
	themeMode            *core.Signal[ThemeMode]
	items                *core.Signal[[]library.Sticker]
	categories           *core.Signal[[]string]
	activeCat            *core.Signal[string]
	drawerCat            *core.Signal[string]
	studioSort           *core.Signal[library.SortMode]
	drawerSort           *core.Signal[library.SortMode]
	searchQuery          *core.Signal[string]
	selectedID           *core.Signal[string]
	sidebarCollapsed     *core.Signal[bool]
	closeToTaskbar       *core.Signal[bool]
	inspectorOpen        *core.Signal[bool]
	inspectorTab         *core.Signal[InspectorTab]
	settingsOpen         *core.Signal[bool]
	confirmRecompressAll *core.Signal[bool]
	pendingDeleteCat     *core.Signal[string]
	preset               *core.Signal[compress.PresetID]
	hotkey               *core.Signal[string]
	hotkeyStatus         *core.Signal[string]
	clipMode             *core.Signal[ClipboardMode]
	autoPaste            *core.Signal[bool]
	hideOnSend           *core.Signal[bool]
	stillGrid            *core.Signal[bool]
	keepOriginal         *core.Signal[bool]
	launchAtLogin        *core.Signal[bool]
	busy                 *core.Signal[bool]
	statusBanner         *core.Signal[string]
	drawerVisible        *core.Signal[bool]
	drawerNotice         *core.Signal[string]
	drawerNoticeSeq      int
	studioToaster        *ui.Toaster

	// QQ / WeChat sticker importer signals
	imImportOpen   *core.Signal[bool]
	imSources      *core.Signal[[]imimport.Source]
	imSelected     *core.Signal[map[string]bool]
	imAutoCategory *core.Signal[bool]
	imSkipExisting *core.Signal[bool]
	imScanning     *core.Signal[bool]
	imNote         *core.Signal[string]
	imExtraRoots   []string

	// Compression lab live tuning knobs
	labMaxEdge   *core.Signal[float64]
	labMaxFPS    *core.Signal[float64]
	labMaxColors *core.Signal[float64]
	labDeltaTol  *core.Signal[float64]
	comparePos   *core.Signal[float32]
	newCatDraft  *core.Signal[string]
	metaTitle    *core.Signal[string]
	metaCategory *core.Signal[string]
	metaTags     *core.Signal[string]

	// Managed desktop surfaces & native handles
	drawerPanel        *desktop.Window
	studioWindow       *desktop.Window
	tray               *desktop.Tray
	stopHotKey         func()
	lastPasteTarget    uintptr
	pendingRaiseStudio bool
}

func App(app *core.Scope) {
	// Keep idle Go heap tight for a resident tray utility without hurting throughput.
	debug.SetGCPercent(50)

	themeModeStored := core.NewPersisted(app, "ui.theme_mode", string(ThemeModeSystem), core.PersistOptions{})
	initThemeMode := normalizeThemeMode(ThemeMode(themeModeStored.GetUntracked()))
	applyGildedSurface(app, initThemeMode)

	// 6 MiB unkept image cache keeps resident RAM low while SSD-backed local stickers decode in <1ms via WIC.
	app.SetImageCacheLimit(6 << 20)
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	presetStored := core.NewPersisted(app, "compress.preset", string(compress.PresetWeChat), core.PersistOptions{})
	hotkeyStored := core.NewPersisted(app, "drawer.hotkey", "alt+e", core.PersistOptions{})
	clipModeStored := core.NewPersisted(app, "delivery.clip_mode", string(ClipboardFileCFHDROP), core.PersistOptions{})
	autoPasteStored := core.NewPersisted(app, "delivery.auto_paste", true, core.PersistOptions{})
	hideOnSendStored := core.NewPersisted(app, "delivery.hide_on_send", true, core.PersistOptions{})
	stillGridStored := core.NewPersisted(app, "ui.still_grid", false, core.PersistOptions{})
	keepOrigStored := core.NewPersisted(app, "compress.keep_original", true, core.PersistOptions{})
	sidebarCollapsedStored := core.NewPersisted(app, "ui.sidebar_collapsed", false, core.PersistOptions{})
	closeToTaskbarStored := core.NewPersisted(app, "ui.close_to_taskbar", true, core.PersistOptions{})
	studioSortStored := core.NewPersisted(app, "ui.studio_sort", string(library.SortLRU), core.PersistOptions{})
	drawerSortStored := core.NewPersisted(app, "ui.drawer_sort", string(library.SortLRU), core.PersistOptions{})
	customMaxEdgeStore := core.NewPersisted(app, "compress.max_edge", 300, core.PersistOptions{})
	customMaxFPSStore := core.NewPersisted(app, "compress.max_fps", 15, core.PersistOptions{})
	customColorsStore := core.NewPersisted(app, "compress.max_colors", 128, core.PersistOptions{})
	customDeltaStore := core.NewPersisted(app, "compress.delta_tol", 14, core.PersistOptions{})
	imCustomRootStored := core.NewPersisted(app, "imimport.custom_root", "", core.PersistOptions{})

	initPreset := compress.PresetID(presetStored.GetUntracked())
	if initPreset == "" {
		initPreset = compress.PresetWeChat
	}
	initOpts := compress.OptionsForPreset(initPreset)

	dataDir := app.DataDir()
	if dataDir == "" {
		dataDir = filepath.Join(os.TempDir(), "emojidelivery-data")
	}
	store, err := library.Open(filepath.Join(dataDir, "library"), initOpts)
	if err != nil {
		store, _ = library.Open(filepath.Join(os.TempDir(), "emojidelivery-fallback"), initOpts)
	}
	initialItems, initialCats := store.Snapshot()
	firstID, firstTitle, firstCat, firstTags := "", "", "默认分组", ""
	if len(initialCats) > 0 {
		firstCat = initialCats[0]
	}
	if len(initialItems) > 0 {
		firstID = initialItems[0].ID
		firstTitle = initialItems[0].Title
		firstCat = initialItems[0].Category
		firstTags = strings.Join(initialItems[0].Tags, ", ")
	}

	s := &appState{
		app:                    app,
		store:                  store,
		themeModeStored:        themeModeStored,
		presetStored:           presetStored,
		hotkeyStored:           hotkeyStored,
		clipModeStored:         clipModeStored,
		autoPasteStored:        autoPasteStored,
		hideOnSendStored:       hideOnSendStored,
		stillGridStored:        stillGridStored,
		keepOrigStored:         keepOrigStored,
		sidebarCollapsedStored: sidebarCollapsedStored,
		closeToTaskbarStored:   closeToTaskbarStored,
		studioSortStored:       studioSortStored,
		drawerSortStored:       drawerSortStored,
		customMaxEdgeStore:     customMaxEdgeStore,
		customMaxFPSStore:      customMaxFPSStore,
		customColorsStore:      customColorsStore,
		customDeltaStore:       customDeltaStore,
		imCustomRootStored:     imCustomRootStored,

		themeMode:            core.NewSignal(app, initThemeMode),
		items:                core.NewSignalFunc(app, initialItems, func(_, _ []library.Sticker) bool { return false }),
		categories:           core.NewSignalFunc(app, initialCats, func(_, _ []string) bool { return false }),
		activeCat:            core.NewSignal(app, library.CategoryAll),
		drawerCat:            core.NewSignal(app, library.CategoryAll),
		studioSort:           core.NewSignal(app, library.NormalizeSortMode(library.SortMode(studioSortStored.GetUntracked()))),
		drawerSort:           core.NewSignal(app, library.NormalizeSortMode(library.SortMode(drawerSortStored.GetUntracked()))),
		searchQuery:          core.NewSignal(app, ""),
		selectedID:           core.NewSignal(app, firstID),
		sidebarCollapsed:     core.NewSignal(app, sidebarCollapsedStored.GetUntracked()),
		closeToTaskbar:       core.NewSignal(app, closeToTaskbarStored.GetUntracked()),
		inspectorOpen:        core.NewSignal(app, false),
		inspectorTab:         core.NewSignal(app, InspectorTabOverview),
		settingsOpen:         core.NewSignal(app, false),
		confirmRecompressAll: core.NewSignal(app, false),
		pendingDeleteCat:     core.NewSignal(app, ""),
		preset:               core.NewSignal(app, initPreset),
		hotkey:               core.NewSignal(app, hotkeyStored.GetUntracked()),
		hotkeyStatus:         core.NewSignal(app, ""),
		clipMode:             core.NewSignal(app, ClipboardMode(clipModeStored.GetUntracked())),
		autoPaste:            core.NewSignal(app, autoPasteStored.GetUntracked()),
		hideOnSend:           core.NewSignal(app, hideOnSendStored.GetUntracked()),
		stillGrid:            core.NewSignal(app, stillGridStored.GetUntracked()),
		keepOriginal:         core.NewSignal(app, keepOrigStored.GetUntracked()),
		launchAtLogin:        core.NewSignal(app, false),
		busy:                 core.NewSignal(app, false),
		statusBanner:         core.NewSignal(app, ""),
		drawerVisible:        core.NewSignal(app, false),
		drawerNotice:         core.NewSignal(app, ""),

		imImportOpen:   core.NewSignal(app, false),
		imSources:      core.NewSignalFunc(app, []imimport.Source(nil), func(_, _ []imimport.Source) bool { return false }),
		imSelected:     core.NewSignalFunc(app, map[string]bool{}, func(_, _ map[string]bool) bool { return false }),
		imAutoCategory: core.NewSignal(app, true),
		imSkipExisting: core.NewSignal(app, true),
		imScanning:     core.NewSignal(app, false),
		imNote:         core.NewSignal(app, "点击扫描本地目录"),

		labMaxEdge:   core.NewSignal(app, float64(customMaxEdgeStore.GetUntracked())),
		labMaxFPS:    core.NewSignal(app, float64(customMaxFPSStore.GetUntracked())),
		labMaxColors: core.NewSignal(app, float64(customColorsStore.GetUntracked())),
		labDeltaTol:  core.NewSignal(app, float64(customDeltaStore.GetUntracked())),
		comparePos:   core.NewSignal(app, float32(50)),
		newCatDraft:  core.NewSignal(app, ""),
		metaTitle:    core.NewSignal(app, firstTitle),
		metaCategory: core.NewSignal(app, firstCat),
		metaTags:     core.NewSignal(app, firstTags),
	}
	s.applyPresetToSliders(initPreset)

	app.OnQuit(func(context.Context) {
		if s.store != nil {
			s.store.Flush()
		}
	})

	desktop.LaunchAtLogin(app, func(on bool) {
		s.launchAtLogin.Set(on)
	})

	s.drawerPanel = desktop.OpenPanel(app, desktop.PanelOptions{
		Key:         "sticker-drawer",
		Width:       416,
		Height:      520,
		Transparent: true,
		NoActivate:  true,
		NoAnimation: true,
	}, s.renderDrawer)

	s.bindGlobalHotKey(s.hotkey.GetUntracked())
	desktop.RegisterHotKey(app, "ctrl+shift+m", s.openStudio)

	s.tray = desktop.NewTray(app, desktop.TrayOptions{
		Icon:    makeTrayIconPNG(),
		Title:   "表情包速递",
		Tooltip: "表情包速递",
		OnClick: s.toggleDrawerAtCursor,
		Menu:    s.trayMenu,
	})

	desktop.OnOpenFiles(app, func(paths []string) {
		s.importLocalPaths(paths)
	})
	desktop.OnReopen(app, func() {
		s.openStudio()
	})

	if !desktop.LaunchedAtLogin(app) {
		s.openStudio()
	}
}

func normalizeThemeMode(m ThemeMode) ThemeMode {
	switch m {
	case ThemeModeLight, ThemeModeDark, ThemeModeSystem:
		return m
	default:
		return ThemeModeSystem
	}
}

func themeModeLabel(m ThemeMode) string {
	switch m {
	case ThemeModeLight:
		return "浅色"
	case ThemeModeDark:
		return "深色"
	default:
		return "跟随系统"
	}
}

// setThemeMode updates appearance live across the app root, Studio window and Floating Drawer.
func (s *appState) setThemeMode(mode ThemeMode) {
	mode = normalizeThemeMode(mode)
	s.themeMode.Set(mode)
	_ = s.themeModeStored.Set(string(mode))
	ap := appearanceForMode(mode)
	s.app.SetAppearance(ap)
	if s.studioWindow != nil && s.studioWindow.Scope() != nil {
		s.studioWindow.Scope().SetAppearance(ap)
	}
	if s.drawerPanel != nil && s.drawerPanel.Scope() != nil {
		s.drawerPanel.Scope().SetAppearance(ap)
	}
	s.notify("主题已切换为: "+themeModeLabel(mode), ui.ToastInfo)
}

// cycleThemeMode steps System -> LightGilded -> DarkGilded -> System on 1 click.
func (s *appState) cycleThemeMode() {
	switch s.themeMode.GetUntracked() {
	case ThemeModeSystem:
		s.setThemeMode(ThemeModeLight)
	case ThemeModeLight:
		s.setThemeMode(ThemeModeDark)
	default:
		s.setThemeMode(ThemeModeSystem)
	}
}

func (s *appState) bindGlobalHotKey(combo string) {
	if strings.TrimSpace(combo) == "" {
		combo = "alt+e"
	}
	s.hotkey.Set(combo)
	_ = s.hotkeyStored.Set(combo)

	if s.stopHotKey != nil {
		s.stopHotKey()
		s.stopHotKey = nil
	}
	s.stopHotKey = s.app.Effect(func() {
		hk := desktop.RegisterHotKey(s.app, combo, s.toggleDrawerAtCursor)
		s.app.Effect(func() {
			if hk == nil {
				s.hotkeyStatus.Set("")
				return
			}
			switch hk.State() {
			case desktop.HotKeyRegistered:
				s.hotkeyStatus.Set(strings.ToUpper(combo))
			case desktop.HotKeyTaken:
				s.hotkeyStatus.Set(strings.ToUpper(combo) + " 冲突")
			default:
				s.hotkeyStatus.Set(strings.ToUpper(combo))
			}
		})
	})
}

// notify records the latest status message and shows a non-intrusive floating toast when Studio is active.
func (s *appState) notify(msg string, kind ui.ToastType) {
	if s.statusBanner != nil {
		s.statusBanner.Set(msg)
	}
	if msg == "" || s.studioToaster == nil {
		return
	}
	if s.studioWindow != nil && s.studioWindow.Closed() {
		return
	}
	s.studioToaster.Show(ui.ToastContent{
		ID:       "studio-feedback",
		Type:     kind,
		Title:    msg,
		Duration: 2200 * time.Millisecond,
		NoClose:  true,
	})
}

func (s *appState) hideDrawer() {
	if s.drawerVisible != nil {
		s.drawerVisible.Set(false)
	}
	if s.drawerPanel != nil {
		s.drawerPanel.Hide()
	}
	go debug.FreeOSMemory()
}

func (s *appState) toggleDrawerAtCursor() {
	if s.drawerPanel == nil {
		return
	}
	if s.drawerPanel.Visible() {
		s.hideDrawer()
		return
	}
	if winpaste.Supported() {
		s.lastPasteTarget = winpaste.CaptureTargetWindow()
	}
	if s.drawerVisible != nil {
		s.drawerVisible.Set(true)
	}
	desktop.CursorPoint(s.app, func(pt core.Point, ok bool) {
		if s.drawerPanel == nil {
			return
		}
		if ok {
			_ = s.drawerPanel.ShowAt(core.Bounds{Origin: pt}, core.PlaceBottom, core.AlignCenter)
			return
		}
		s.drawerPanel.Show()
	})
}

func (s *appState) showDrawerNotice(msg string) {
	if s.drawerNotice == nil {
		return
	}
	s.drawerNoticeSeq++
	seq := s.drawerNoticeSeq
	s.drawerNotice.Set(msg)
	if msg == "" {
		return
	}
	go func() {
		time.Sleep(2200 * time.Millisecond)
		s.app.Post(func() {
			if s.drawerNoticeSeq == seq {
				s.drawerNotice.Set("")
			}
		})
	}()
}

func (s *appState) isSidebarCollapsed() bool {
	if s.sidebarCollapsed == nil {
		return false
	}
	return s.sidebarCollapsed.Get()
}

func (s *appState) toggleSidebar() {
	if s.sidebarCollapsed == nil {
		return
	}
	next := !s.sidebarCollapsed.GetUntracked()
	s.sidebarCollapsed.Set(next)
	if s.sidebarCollapsedStored != nil {
		_ = s.sidebarCollapsedStored.Set(next)
	}
}

func (s *appState) isCloseToTaskbar() bool {
	if s.closeToTaskbar == nil {
		return true
	}
	return s.closeToTaskbar.Get()
}

func (s *appState) setCloseToTaskbar(on bool) {
	if s.closeToTaskbar == nil {
		return
	}
	s.closeToTaskbar.Set(on)
	if s.closeToTaskbarStored != nil {
		_ = s.closeToTaskbarStored.Set(on)
	}
}

func (s *appState) openStudio() {
	// Always dismiss the topmost floating mini-drawer when escalating to the full Studio window
	// so the two surfaces never overlap or compete visually.
	if (s.drawerPanel != nil && s.drawerPanel.Visible()) || (s.drawerVisible != nil && s.drawerVisible.GetUntracked()) {
		s.hideDrawer()
	}
	s.pendingRaiseStudio = true

	if s.studioWindow != nil && !s.studioWindow.Closed() {
		if s.studioWindow.Scope() != nil {
			desktop.OrderFront(s.studioWindow.Scope())
		}
		s.studioWindow.Focus()
		s.raiseStudioToForeground()
		return
	}
	s.studioWindow = desktop.OpenWindow(s.app, desktop.WindowOptions{
		Key:            "emoji-studio",
		Title:          "表情包速递",
		Width:          1080,
		Height:         720,
		TitleBar:       desktop.TitleBarHidden,
		TitleBarHeight: studioHeaderHeight,
		Constraints: desktop.WindowConstraints{
			MinWidth:  900,
			MinHeight: 560,
		},
	}, s.renderStudio)
	if s.studioWindow != nil {
		desktop.SetMainWindow(s.app, s.studioWindow)
		s.studioWindow.OnClosing(s.app, func(c *desktop.WindowClosing) {
			if s.closeToTaskbar != nil && s.closeToTaskbar.GetUntracked() && s.studioWindow.Scope() != nil {
				c.Cancel()
				desktop.MinimizeWindow(s.studioWindow.Scope())
			}
		})
		s.raiseStudioToForeground()
	}
}

// raiseStudioToForeground bypasses Windows ForegroundLock when Studio is summoned from a NoActivate floating panel.
func (s *appState) raiseStudioToForeground() {
	if !winpaste.Supported() || s.studioWindow == nil || s.studioWindow.Closed() {
		return
	}
	var (
		h  desktop.NativeHandle
		ok bool
	)
	if s.app != nil {
		s.app.Untrack(func() {
			h, ok = s.studioWindow.NativeHandle()
		})
	} else {
		h, ok = s.studioWindow.NativeHandle()
	}
	if !ok || h.Kind != desktop.NativeHandleWin32 || h.Handle == 0 {
		return
	}
	s.pendingRaiseStudio = false
	hwnd := h.Handle
	go func() {
		time.Sleep(25 * time.Millisecond)
		winpaste.ActivateWindow(hwnd)
	}()
}

func (s *appState) trayMenu() []desktop.MenuItem {
	curPreset := s.preset.GetUntracked()
	curTheme := s.themeMode.GetUntracked()
	return []desktop.MenuItem{
		{Label: "呼出悬浮抽屉 (" + strings.ToUpper(s.hotkey.GetUntracked()) + ")", OnSelect: s.toggleDrawerAtCursor},
		{Label: "打开主窗口", OnSelect: s.openStudio},
		{Separator: true},
		{Label: "导入表情...", OnSelect: func() { s.pickAndImportFiles(s.app) }},
		{Label: "从 QQ / 微信导入...", OnSelect: func() {
			s.openStudio()
			s.openIMImportDialog()
		}},
		{Label: "压缩档位", Items: []desktop.MenuItem{
			{Label: "微信 (≤950 KB)", Checkable: true, Checked: curPreset == compress.PresetWeChat, OnSelect: func() { s.setPreset(compress.PresetWeChat) }},
			{Label: "极速 (≤2 MB)", Checkable: true, Checked: curPreset == compress.PresetIMFast, OnSelect: func() { s.setPreset(compress.PresetIMFast) }},
			{Label: "高清 (≤4 MB)", Checkable: true, Checked: curPreset == compress.PresetBalanced, OnSelect: func() { s.setPreset(compress.PresetBalanced) }},
		}},
		{Label: "外观主题", Items: []desktop.MenuItem{
			{Label: "跟随系统", Checkable: true, Checked: curTheme == ThemeModeSystem, OnSelect: func() { s.setThemeMode(ThemeModeSystem) }},
			{Label: "浅色", Checkable: true, Checked: curTheme == ThemeModeLight, OnSelect: func() { s.setThemeMode(ThemeModeLight) }},
			{Label: "深色", Checkable: true, Checked: curTheme == ThemeModeDark, OnSelect: func() { s.setThemeMode(ThemeModeDark) }},
		}},
		{Separator: true},
		{Label: "抽屉点击自动粘贴", Checkable: true, Checked: s.autoPaste.GetUntracked(), OnSelect: func() {
			s.setAutoPaste(!s.autoPaste.GetUntracked())
		}},
		{Label: "开机自启", Checkable: true, Checked: s.launchAtLogin.GetUntracked(), OnSelect: func() {
			next := !s.launchAtLogin.GetUntracked()
			s.launchAtLogin.Set(next)
			desktop.SetLaunchAtLogin(s.app, next)
		}},
		{Separator: true},
		{Label: "退出", OnSelect: func() { s.app.Quit() }},
	}
}

// activeCompressOptions returns the global compression options selected in the top bar for new imports.
func (s *appState) activeCompressOptions() compress.Options {
	p := s.preset.GetUntracked()
	if p != compress.PresetCustom {
		return compress.OptionsForPreset(p).Normalized()
	}
	return s.labCompressOptions()
}

// labCompressOptions returns the inspector's fine-tuning parameters without altering the global preset.
func (s *appState) labCompressOptions() compress.Options {
	p := s.preset.GetUntracked()
	base := compress.OptionsForPreset(p)
	base.Preset = compress.PresetCustom
	base.MaxEdge = int(s.labMaxEdge.GetUntracked())
	base.MaxFPS = int(s.labMaxFPS.GetUntracked())
	base.MaxColors = int(s.labMaxColors.GetUntracked())
	base.DeltaTolerance = int(s.labDeltaTol.GetUntracked())
	return base.Normalized()
}

func (s *appState) applyPresetToSliders(p compress.PresetID) {
	opts := compress.OptionsForPreset(p)
	s.labMaxEdge.Set(float64(opts.MaxEdge))
	s.labMaxFPS.Set(float64(opts.MaxFPS))
	s.labMaxColors.Set(float64(opts.MaxColors))
	s.labDeltaTol.Set(float64(opts.DeltaTolerance))
	_ = s.customMaxEdgeStore.Set(opts.MaxEdge)
	_ = s.customMaxFPSStore.Set(opts.MaxFPS)
	_ = s.customColorsStore.Set(opts.MaxColors)
	_ = s.customDeltaStore.Set(opts.DeltaTolerance)
}

func (s *appState) setPreset(p compress.PresetID) {
	s.preset.Set(p)
	_ = s.presetStored.Set(string(p))
	if p != compress.PresetCustom {
		s.applyPresetToSliders(p)
	}
	s.notify("默认入库档位: "+presetShortLabel(p), ui.ToastInfo)
}

func (s *appState) setAutoPaste(on bool) {
	s.autoPaste.Set(on)
	_ = s.autoPasteStored.Set(on)
}

func (s *appState) setHideOnSend(on bool) {
	s.hideOnSend.Set(on)
	_ = s.hideOnSendStored.Set(on)
}

func (s *appState) setStillGrid(on bool) {
	s.stillGrid.Set(on)
	_ = s.stillGridStored.Set(on)
}

func (s *appState) setClipMode(mode ClipboardMode) {
	s.clipMode.Set(mode)
	_ = s.clipModeStored.Set(string(mode))
}

func (s *appState) currentStudioSort() library.SortMode {
	if s.studioSort != nil {
		return library.NormalizeSortMode(s.studioSort.Get())
	}
	return library.SortLRU
}

func (s *appState) currentStudioSortUntracked() library.SortMode {
	if s.studioSort != nil {
		return library.NormalizeSortMode(s.studioSort.GetUntracked())
	}
	return library.SortLRU
}

func (s *appState) setStudioSort(mode library.SortMode) {
	mode = library.NormalizeSortMode(mode)
	if s.studioSort != nil {
		s.studioSort.Set(mode)
	}
	if s.studioSortStored != nil {
		_ = s.studioSortStored.Set(string(mode))
	}
}

func (s *appState) currentDrawerSort() library.SortMode {
	if s.drawerSort != nil {
		return library.NormalizeSortMode(s.drawerSort.Get())
	}
	return library.SortLRU
}

func (s *appState) setDrawerSort(mode library.SortMode) {
	mode = library.NormalizeSortMode(mode)
	if s.drawerSort != nil {
		s.drawerSort.Set(mode)
	}
	if s.drawerSortStored != nil {
		_ = s.drawerSortStored.Set(string(mode))
	}
}

func (s *appState) switchCategory(cat string) {
	s.activeCat.Set(cat)
	visible := library.FilterSorted(s.items.GetUntracked(), cat, s.searchQuery.GetUntracked(), s.currentStudioSortUntracked())
	curID := s.selectedID.GetUntracked()
	for _, it := range visible {
		if it.ID == curID {
			return
		}
	}
	if len(visible) > 0 {
		s.selectSticker(visible[0], false)
	}
}

func (s *appState) refreshFromStore() {
	items, cats := s.store.Snapshot()
	s.items.Set(items)
	s.categories.Set(cats)

	curCat := s.activeCat.GetUntracked()
	if !library.IsVirtualCategory(curCat) {
		catExists := false
		for _, c := range cats {
			if c == curCat {
				catExists = true
				break
			}
		}
		if !catExists {
			curCat = library.CategoryAll
			s.activeCat.Set(curCat)
		}
	}

	if s.drawerCat != nil {
		dCat := s.drawerCat.GetUntracked()
		if !library.IsVirtualCategory(dCat) {
			dExists := false
			for _, c := range cats {
				if c == dCat {
					dExists = true
					break
				}
			}
			if !dExists {
				s.drawerCat.Set(library.CategoryAll)
			}
		}
	}

	curID := s.selectedID.GetUntracked()
	for _, it := range items {
		if it.ID == curID {
			s.metaTitle.Set(it.Title)
			s.metaCategory.Set(it.Category)
			s.metaTags.Set(strings.Join(it.Tags, ", "))
			return
		}
	}

	visible := library.FilterSorted(items, curCat, s.searchQuery.GetUntracked(), s.currentStudioSortUntracked())
	if len(visible) > 0 {
		s.selectSticker(visible[0], false)
	} else if len(items) > 0 {
		s.selectSticker(items[0], false)
	} else {
		s.selectedID.Set("")
		s.inspectorOpen.Set(false)
		s.metaTitle.Set("")
		s.metaTags.Set("")
	}
}

func (s *appState) selectSticker(it library.Sticker, revealInspector bool) {
	s.selectedID.Set(it.ID)
	s.metaTitle.Set(it.Title)
	s.metaCategory.Set(it.Category)
	s.metaTags.Set(strings.Join(it.Tags, ", "))
	if revealInspector {
		s.inspectorOpen.Set(true)
	}
}

func (s *appState) selectedSticker() (library.Sticker, bool) {
	id := s.selectedID.Get()
	for _, it := range s.items.Get() {
		if it.ID == id {
			return it, true
		}
	}
	return library.Sticker{}, false
}

func (s *appState) deleteStickerByID(id string) {
	if id == "" {
		return
	}
	title, err := s.store.Delete(id)
	if err != nil {
		s.notify(fmt.Sprintf("删除失败: %v", err), ui.ToastError)
		return
	}
	s.refreshFromStore()
	s.notify(fmt.Sprintf("已删除「%s」", title), ui.ToastInfo)
}

func (s *appState) requestDeleteCategory(cat string) {
	if library.IsVirtualCategory(cat) {
		return
	}
	count := library.CategoryCount(s.items.GetUntracked(), cat)
	if count == 0 {
		_, _, err := s.store.DeleteCategory(cat, false)
		if err != nil {
			s.notify(fmt.Sprintf("删除分组失败: %v", err), ui.ToastError)
			return
		}
		if s.activeCat.GetUntracked() == cat {
			s.activeCat.Set(library.CategoryAll)
		}
		s.refreshFromStore()
		s.notify(fmt.Sprintf("已删除分组「%s」", cat), ui.ToastInfo)
		return
	}
	s.pendingDeleteCat.Set(cat)
}

func (s *appState) confirmDeleteCategory(cat string, deleteStickers bool) {
	s.pendingDeleteCat.Set("")
	if library.IsVirtualCategory(cat) {
		return
	}
	n, fallback, err := s.store.DeleteCategory(cat, deleteStickers)
	if err != nil {
		s.notify(fmt.Sprintf("删除分组失败: %v", err), ui.ToastError)
		return
	}
	if s.activeCat.GetUntracked() == cat {
		if deleteStickers || fallback == "" {
			s.activeCat.Set(library.CategoryAll)
		} else {
			s.activeCat.Set(fallback)
		}
	}
	s.refreshFromStore()
	if deleteStickers {
		s.notify(fmt.Sprintf("已删除分组「%s」及组内 %d 个表情", cat, n), ui.ToastInfo)
	} else {
		s.notify(fmt.Sprintf("已删除分组「%s」，%d 个表情已移入「%s」", cat, n, fallback), ui.ToastInfo)
	}
}

func (s *appState) showStickerContextMenu(cx *core.Scope, it library.Sticker, at core.Point, fromDrawer bool) {
	cats := s.categories.GetUntracked()
	moveItems := make([]desktop.MenuItem, 0, len(cats))
	for _, c := range cats {
		targetCat := c
		moveItems = append(moveItems, desktop.MenuItem{
			Label:     targetCat,
			Checkable: true,
			Checked:   it.Category == targetCat,
			OnSelect: func() {
				_ = s.store.UpdateMeta(it.ID, it.Title, targetCat, it.Tags)
				s.refreshFromStore()
				s.notify(fmt.Sprintf("已移至「%s」", targetCat), ui.ToastInfo)
			},
		})
	}

	favLabel := "收藏"
	if it.Favorite {
		favLabel = "取消收藏"
	}

	menu := []desktop.MenuItem{
		{Label: "复制表情 (" + compress.FormatBytes(int64(it.CompressedBytes)) + ")", OnSelect: func() {
			s.deliverSticker(cx, it, fromDrawer)
		}},
		{Label: favLabel, OnSelect: func() {
			_, _ = s.store.ToggleFavorite(it.ID)
			s.refreshFromStore()
		}},
	}
	if !fromDrawer {
		menu = append(menu, desktop.MenuItem{Label: "打开压制详情", OnSelect: func() {
			s.selectSticker(it, true)
		}})
	}
	if len(moveItems) > 0 {
		menu = append(menu, desktop.MenuItem{Label: "移动到分组", Items: moveItems})
	}
	menu = append(menu,
		desktop.MenuItem{Label: "定位本地文件", OnSelect: func() {
			desktop.RevealFile(cx, it.FilePath, func(error) {})
		}},
		desktop.MenuItem{Separator: true},
		desktop.MenuItem{Label: "删除表情", OnSelect: func() {
			s.deleteStickerByID(it.ID)
		}},
	)
	desktop.PopupMenu(cx, menu, at, nil)
}

func (s *appState) saveSelectedMeta(id string) {
	if id == "" {
		return
	}
	rawTags := strings.Split(s.metaTags.GetUntracked(), ",")
	tags := make([]string, 0, len(rawTags))
	for _, t := range rawTags {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			tags = append(tags, trimmed)
		}
	}
	_ = s.store.UpdateMeta(id, s.metaTitle.GetUntracked(), s.metaCategory.GetUntracked(), tags)
	s.refreshFromStore()
	s.notify("已保存表情信息", ui.ToastSuccess)
}

func (s *appState) deliverSticker(cx *core.Scope, it library.Sticker, fromDrawer bool) {
	mode := s.clipMode.GetUntracked()
	autoPaste := s.autoPaste.GetUntracked() && fromDrawer
	hideAfter := s.hideOnSend.GetUntracked() && fromDrawer
	targetHWND := s.lastPasteTarget

	finishDelivery := func(err error, asyncClipboard bool) {
		if err != nil {
			msg := fmt.Sprintf("复制失败: %v", err)
			s.notify(msg, ui.ToastError)
			if fromDrawer {
				s.showDrawerNotice(msg)
			}
			return
		}
		// O(1) in-memory record with coalesced disk persistence; refresh snapshot so LRU order updates live.
		s.store.RecordUse(it.ID)
		s.refreshFromStore()

		if hideAfter {
			s.hideDrawer()
		}
		_, hasRealHWND := desktop.NativeWindow(cx)
		if autoPaste && winpaste.Supported() && hasRealHWND {
			settle := 65 * time.Millisecond
			if asyncClipboard {
				settle = 150 * time.Millisecond
			}
			go func() {
				pErr := winpaste.PasteToWindow(targetHWND, settle)
				s.app.Post(func() {
					switch {
					case pErr == nil:
						msg := fmt.Sprintf("已粘贴「%s」", it.Title)
						s.statusBanner.Set(msg)
						if !hideAfter {
							s.showDrawerNotice(msg)
						}
					case errors.Is(pErr, winpaste.ErrNoExternalTarget):
						msg := fmt.Sprintf("已复制「%s」· 请切换至聊天框粘贴", it.Title)
						s.statusBanner.Set(msg)
						if !hideAfter {
							s.showDrawerNotice("已复制 · 请切换至聊天框粘贴")
						}
					default:
						msg := fmt.Sprintf("已复制「%s」· 自动粘贴失败，请手动 Ctrl+V", it.Title)
						s.notify(msg, ui.ToastWarning)
						if !hideAfter {
							s.showDrawerNotice("自动粘贴失败，请手动 Ctrl+V")
						}
					}
				})
			}()
		} else {
			msg := fmt.Sprintf("已复制「%s」", it.Title)
			if !fromDrawer {
				s.notify(msg, ui.ToastSuccess)
			} else {
				s.statusBanner.Set(msg)
				if !hideAfter {
					s.showDrawerNotice(msg)
				}
			}
		}
	}

	if mode == ClipboardFileCFHDROP && it.FilePath != "" {
		cx.WriteClipboardFiles([]string{it.FilePath}, func(err error) {
			if err != nil {
				if raw, rErr := os.ReadFile(it.FilePath); rErr == nil {
					cx.SetClipboardImage(raw)
					finishDelivery(nil, true)
					return
				}
			}
			finishDelivery(err, false)
		})
		return
	}

	raw, err := os.ReadFile(it.FilePath)
	if err != nil {
		finishDelivery(err, false)
		return
	}
	cx.SetClipboardImage(raw)
	finishDelivery(nil, true)
}

func (s *appState) pickAndImportFiles(cx *core.Scope) {
	cx.PickFiles(core.PickFilesOptions{
		Multiple:  true,
		Title:     "选择图片或 GIF 动图",
		Button:    "导入并压缩",
		TypesName: "Images & GIFs",
		Types:     []string{"image/gif", "image/png", "image/jpeg", "image/webp", "image/bmp"},
	}, func(files []core.File, err error) {
		if err != nil || len(files) == 0 {
			return
		}
		paths := make([]string, 0, len(files))
		for _, f := range files {
			if f.Path != "" {
				paths = append(paths, f.Path)
			}
		}
		s.importLocalPaths(paths)
	})
}

func (s *appState) handleDroppedURIs(uris []string) {
	paths := make([]string, 0, len(uris))
	for _, u := range uris {
		if f, err := core.FileFromURL(u); err == nil && f.Path != "" {
			paths = append(paths, f.Path)
		}
	}
	s.importLocalPaths(paths)
}

func (s *appState) importLocalPaths(paths []string) {
	if len(paths) == 0 || s.busy.GetUntracked() {
		return
	}
	opts := s.activeCompressOptions()
	cat := s.activeCat.GetUntracked()
	keepOrig := s.keepOriginal.GetUntracked()

	s.busy.Set(true)
	s.statusBanner.Set(fmt.Sprintf("正在压制 %d 个表情...", len(paths)))

	go func() {
		var readErr error
		res := s.store.ImportStream(opts, keepOrig, false, func(emit func(library.BatchEntry)) {
			for _, p := range paths {
				raw, err := os.ReadFile(p)
				if err != nil {
					if readErr == nil {
						readErr = err
					}
					continue
				}
				base := filepath.Base(p)
				title := strings.TrimSuffix(base, filepath.Ext(base))
				emit(library.BatchEntry{
					Raw:      raw,
					Title:    title,
					Category: cat,
				})
			}
		})
		if res.FirstErr == nil {
			res.FirstErr = readErr
		}
		if len(paths) >= 4 {
			runtime.GC()
			debug.FreeOSMemory()
		}
		s.app.Post(func() {
			s.busy.Set(false)
			s.refreshFromStore()
			if res.LastID != "" {
				for _, it := range s.items.GetUntracked() {
					if it.ID == res.LastID {
						s.selectSticker(it, true)
						break
					}
				}
			}
			if res.Imported == 0 && res.FirstErr != nil {
				s.notify(fmt.Sprintf("导入失败: %v", res.FirstErr), ui.ToastError)
				return
			}
			s.notify(fmt.Sprintf("入库 %d 个表情 · 省下 %s", res.Imported, compress.FormatBytes(res.SavedBytes)), ui.ToastSuccess)
		})
	}()
}

func (s *appState) recompressSelected() {
	id := s.selectedID.GetUntracked()
	if id == "" || s.busy.GetUntracked() {
		return
	}
	opts := s.labCompressOptions()
	s.busy.Set(true)
	s.statusBanner.Set("正在重新压制...")

	go func() {
		updated, err := s.store.Recompress(id, opts)
		s.app.Post(func() {
			s.busy.Set(false)
			if err != nil {
				s.notify(fmt.Sprintf("重压缩失败: %v", err), ui.ToastError)
				return
			}
			s.refreshFromStore()
			s.notify(fmt.Sprintf("重压缩完成「%s」: %s → %s (-%.0f%%)",
				updated.Title,
				compress.FormatBytes(int64(updated.OriginalBytes)),
				compress.FormatBytes(int64(updated.CompressedBytes)),
				updated.SavedPercent(),
			), ui.ToastSuccess)
		})
	}()
}

func (s *appState) recompressEntireLibrary() {
	if s.busy.GetUntracked() {
		return
	}
	opts := s.labCompressOptions()
	s.busy.Set(true)
	s.statusBanner.Set("正在批量压制整库...")

	go func() {
		n, err := s.store.RecompressAll(opts)
		runtime.GC()
		debug.FreeOSMemory()
		s.app.Post(func() {
			s.busy.Set(false)
			s.refreshFromStore()
			if err != nil {
				s.notify(fmt.Sprintf("批量重压缩失败: %v", err), ui.ToastError)
				return
			}
			_, origTotal, compTotal := s.store.Stats()
			s.notify(fmt.Sprintf("已压制 %d 个表情 · %s → %s",
				n, compress.FormatBytes(origTotal), compress.FormatBytes(compTotal)), ui.ToastSuccess)
		})
	}()
}

func presetShortLabel(p compress.PresetID) string {
	switch p {
	case compress.PresetWeChat:
		return "微信 ≤950K"
	case compress.PresetIMFast:
		return "极速 ≤2M"
	case compress.PresetBalanced:
		return "高清 ≤4M"
	default:
		return "自定义"
	}
}
