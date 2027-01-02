package main

import (
	"fmt"
	"runtime/debug"
	"strings"
	"time"

	"emojidelivery/pkg/compress"
	"emojidelivery/pkg/library"
	"emojidelivery/pkg/winpaste"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// renderStudio builds the decluttered Light/Dark Gilded Sticker Manager following Vibe Design Tips hierarchy rules:
// 1. Space & Pale Fill separation (zero box-in-box clutter).
// 2. Concentric nested corner radii (r = R - p).
// 3. Auto-collapsing right inspector (zero empty dead column) with 2-tab progressive disclosure.
// 4. Low-frequency engine preferences tucked into a clean Settings modal dialog.
func (s *appState) renderStudio(cx *core.Scope) core.Node {
	applyGildedSurface(cx, s.themeMode.GetUntracked())
	ui.SetAdapt(cx, ui.Adapt{Touch: ui.TouchAuto, Compact: ui.CompactAuto})
	if desktop.IsAvailable(cx) {
		desktop.SetTitleBar(cx, desktop.TitleBarHidden, studioHeaderHeight)
	}

	toaster := ui.NewToaster(cx)
	toaster.Limit = 1
	s.studioToaster = toaster

	// Release transient heap pages back to Windows whenever the Studio window minimizes to taskbar.
	cx.Effect(func() {
		if desktop.Minimized(cx) {
			go debug.FreeOSMemory()
		}
	})

	// When Studio is freshly opened from a NoActivate floating panel, raise & focus its Win32 HWND as soon as created.
	cx.Effect(func() {
		h, ok := desktop.NativeWindow(cx)
		if ok && h.Kind == desktop.NativeHandleWin32 && h.Handle != 0 && s.pendingRaiseStudio && winpaste.Supported() {
			s.pendingRaiseStudio = false
			hwnd := h.Handle
			go func() {
				time.Sleep(25 * time.Millisecond)
				winpaste.ActivateWindow(hwnd)
			}()
		}
	})

	cx.OnKeyWith("delete", core.KeyOptions{When: core.KeyNotEditing}, func() {
		if id := s.selectedID.GetUntracked(); id != "" {
			s.deleteStickerByID(id)
		}
	})
	cx.OnKey("ctrl+b", s.toggleSidebar)

	return core.View{
		TestID:     "studio-root",
		OnFileDrop: s.handleDroppedURIs,
		Style:      core.Style{FlexGrow: 1, Direction: core.Column},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			return core.Style{Background: tk.CanvasBg, Color: tk.TextPrimary}
		},
		Children: []core.Node{
			s.renderStudioCommandDeck(cx),
			gildedTrimLine(cx),
			core.View{
				Style: core.Style{FlexGrow: 1, Direction: core.Row, Overflow: core.Hidden},
				Children: []core.Node{
					s.renderStudioSidebar(cx),
					s.renderSidebarCollapseEdge(cx),
					s.renderStudioGallery(cx),
					// Progressive Right Inspector: mounts only when selected, open, and window not minimized!
					core.Show{
						When: func() bool {
							if desktop.Minimized(cx) {
								return false
							}
							_, ok := s.selectedSticker()
							return ok && s.inspectorOpen.Get()
						},
						Then: func(cx *core.Scope) core.Node {
							return core.Group{
								core.View{
									Style:     core.Style{Width: core.Pt(1), FlexShrink: core.NoShrink},
									StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
								},
								s.renderCompressionInspector(cx),
							}
						},
					},
				},
			},
			ui.Toasts{
				TestID:    "studio-toasts",
				Toaster:   toaster,
				Placement: ui.ToastBottomEnd,
				NoClose:   true,
				Polite:    true,
			},
			s.renderSettingsDialog(cx),
			s.renderIMImportDialog(cx),
			s.renderDeleteCategoryDialog(cx),
			s.renderRecompressAllDialog(cx),
		},
	}
}

// renderStudioCommandDeck renders a calm, well-proportioned 3-zone frameless gilded header bar.
func (s *appState) renderStudioCommandDeck(cx *core.Scope) core.Node {
	presetOpts := []ui.Option[compress.PresetID]{
		{Value: compress.PresetWeChat, Label: "微信 ≤950K", TestID: "preset-opt-wechat"},
		{Value: compress.PresetIMFast, Label: "极速 ≤2M", TestID: "preset-opt-imfast"},
		{Value: compress.PresetBalanced, Label: "高清 ≤4M", TestID: "preset-opt-balanced"},
		{Value: compress.PresetCustom, Label: "自定义", TestID: "preset-opt-custom"},
	}

	themeIcon := func() *core.SVG {
		switch s.themeMode.Get() {
		case ThemeModeLight:
			return lucide.Sun()
		case ThemeModeDark:
			return lucide.Moon()
		default:
			return lucide.Monitor()
		}
	}

	return core.View{
		TestID:  "studio-titlebar",
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			tb := desktop.TitleBar(cx)
			h := max(studioHeaderHeight, tb.Top)
			return core.Style{
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				FlexShrink: core.NoShrink,
				Height:     core.Pt(h),
				Background: tk.HeaderTop,
				Gradients:  []core.Gradient{core.LinearGradient(180, tk.HeaderTop, tk.HeaderBot)},
			}
		},
		Children: []core.Node{
			// Interactive Toolbar Zone: shrinks and clips cleanly before ever reaching Windows caption controls.
			core.View{
				TestID:  "studio-header-main",
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
				StyleFunc: func() core.Style {
					tb := desktop.TitleBar(cx)
					return core.Style{
						FlexGrow:   1,
						FlexShrink: core.Shrink(1),
						MinWidth:   core.Pt(0),
						Height:     core.Pct(100),
						Overflow:   core.Hidden,
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						Gap:        8,
						Padding: core.Edges{
							Left:  16 + tb.Left,
							Right: 6,
						},
					}
				},
				Children: []core.Node{
					// Left Zone: Gilded Emblem + Product Title + Quiet Hotkey Pill
					gildedCrestIcon(cx, 26, 7, 14),
					core.Text{
						Content:   "表情包速递",
						MaxLines:  1,
						Style:     core.Style{FontSize: 14.5, FontWeight: ui.Bold, FlexShrink: core.NoShrink},
						StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
					},
					core.View{
						Style: core.Style{Padding: core.Symmetric(2, 7), CornerRadius: 99, FlexShrink: core.NoShrink},
						StyleFunc: func() core.Style {
							return core.Style{Background: tokensOf(cx).SelectedFill}
						},
						Children: []core.Node{
							core.Text{
								TestID:      "hotkey-badge",
								ContentFunc: s.hotkeyStatus.Get,
								MaxLines:    1,
								Style:       core.Style{FontSize: 10, FontWeight: ui.Semibold},
								StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
							},
						},
					},

					// Center Zone: Elastic Search Field (shrinks smoothly on narrower windows!)
					ui.Input{
						TestID:      "studio-search",
						Role:        core.RoleSearchField,
						Placeholder: "搜索表情或标签...",
						Label:       "搜索表情包",
						Value:       s.searchQuery.Get,
						OnChange:    s.searchQuery.Set,
						Style: core.Style{
							Width:      core.Pt(212),
							MinWidth:   core.Pt(78),
							FlexShrink: core.Shrink(4),
							Margin:     core.Edges{Left: 4},
						},
					},

					ui.Spacer{},

					// Right Zone: Vertically Centered Preset Select + QQ/WeChat Sync + Primary Import + Action Icons
					ui.Select[compress.PresetID]{
						TestID:    "studio-preset-select",
						Label:     "入库压缩档位",
						Options:   presetOpts,
						Value:     s.preset.Get,
						OnChange:  s.setPreset,
						Placement: core.PlaceBottom,
						Style: core.Style{
							Width:      core.Pt(130),
							MinWidth:   core.Pt(124),
							FlexShrink: core.Shrink(1),
							AlignSelf:  core.AlignCenter,
						},
						PopupStyle: core.Style{MinWidth: core.Pt(156)},
					},
					s.renderStudioImportMenu(cx),
					ui.IconButton{
						TestID: "theme-mode-btn",
						Icon:   themeIcon,
						LabelFunc: func() string {
							return "外观：" + themeModeLabel(s.themeMode.Get())
						},
						OnPress: s.cycleThemeMode,
					},
					ui.IconButton{
						TestID:  "studio-summon-drawer-btn",
						Icon:    lucide.PanelRightOpen,
						Label:   "呼出悬浮抽屉",
						OnPress: s.toggleDrawerAtCursor,
					},
					ui.IconButton{
						TestID:  "top-settings-btn",
						Icon:    lucide.Settings,
						Label:   "设置",
						OnPress: func() { s.settingsOpen.Set(true) },
					},
				},
			},

			// Dedicated Non-Shrinking Right Caption Guard: strictly reserves the Windows [─] [□] [×] control zone
			// so toolbar buttons NEVER overlap or lose hit-testing to the minimize button at any window width.
			core.View{
				TestID:  "titlebar-caption-guard",
				Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
				StyleFunc: func() core.Style {
					tb := desktop.TitleBar(cx)
					guard := tb.Right
					if guard > 0 {
						guard += 10
					} else {
						guard = 16
					}
					return core.Style{
						Width:      core.Pt(guard),
						Height:     core.Pct(100),
						FlexShrink: core.NoShrink,
					}
				},
			},
		},
	}
}

// renderStudioImportMenu consolidates local file picking and QQ/WeChat migration into one gilded primary dropdown button.
func (s *appState) renderStudioImportMenu(cx *core.Scope) core.Node {
	return core.View{
		Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
		Style:   core.Style{AlignSelf: core.AlignCenter, FlexShrink: core.NoShrink},
		Children: []core.Node{
			ui.Menu{
				TestID:    "studio-import-btn",
				Label:     "导入表情",
				Placement: core.PlaceBottom,
				Align:     core.AlignEnd,
				Trigger: ui.Button{
					Variant: ui.ButtonPrimary,
					Style:   core.Style{Height: core.Pt(ui.ButtonHeight)},
				},
				Face: core.View{
					Style: core.Style{
						Height:         core.Pt(ui.ButtonHeight),
						Padding:        core.Symmetric(0, 10),
						CornerRadius:   8,
						Direction:      core.Row,
						AlignItems:     core.AlignCenter,
						JustifyContent: core.JustifyCenter,
						Gap:            5,
					},
					StyleFunc: func() core.Style {
						tk := tokensOf(cx)
						return core.Style{
							Background: tk.GoldPrimary,
							GroupStyle: &core.GroupStyle{
								Name:     "button",
								Hover:    &core.Style{Background: tk.GoldHover},
								Active:   &core.Style{Background: tk.GoldPressed},
								Expanded: &core.Style{Background: tk.GoldHover},
							},
						}
					},
					Children: []core.Node{
						core.Dynamic(func(cx *core.Scope) core.Node {
							if s.busy != nil && s.busy.Get() {
								return core.Group{
									ui.Spinner{Size: 13},
									core.Text{
										Content:   "压制中",
										MaxLines:  1,
										Style:     core.Style{FontSize: 13, FontWeight: ui.Medium},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).OnGoldFill} },
									},
								}
							}
							return core.Group{
								core.Icon{
									SVG:       lucide.Plus(),
									Style:     core.Style{Width: core.Pt(14), Height: core.Pt(14)},
									StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).OnGoldFill} },
								},
								core.Text{
									Content:   "导入表情",
									MaxLines:  1,
									Style:     core.Style{FontSize: 13, FontWeight: ui.Medium},
									StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).OnGoldFill} },
								},
								core.Icon{
									SVG:       lucide.ChevronDown(),
									Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12), Opacity: core.Alpha(0.76)},
									StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).OnGoldFill} },
								},
							}
						}),
					},
				},
				Children: []core.Node{
					ui.MenuItem{
						TestID:   "studio-import-local-item",
						Text:     "选择本地图片 / GIF...",
						Icon:     lucide.FilePlus,
						Disabled: func() bool { return s.busy != nil && s.busy.Get() },
						OnSelect: func() { s.pickAndImportFiles(cx) },
					},
					ui.MenuItem{
						TestID:   "im-import-btn",
						Text:     "从 QQ / 微信导入...",
						Icon:     lucide.FolderOpen,
						Disabled: func() bool { return s.busy != nil && s.busy.Get() },
						OnSelect: s.openIMImportDialog,
					},
				},
			},
		},
	}
}

// renderStudioSidebar renders a two-mode gilded navigation rail: 214pt full sidebar when expanded,
// or a sleek 56pt compact icon rail when collapsed, framed by a 2pt gilded outer rail trim.
func (s *appState) renderStudioSidebar(cx *core.Scope) core.Node {
	smartViews := []struct {
		id    string
		label string
		icon  func() *core.SVG
	}{
		{library.CategoryAll, "全部表情", lucide.Layers},
		{library.CategoryRecent, "最近常用", lucide.Clock},
		{library.CategoryFav, "常用收藏", lucide.Star},
		{library.CategoryGIF, "动态 GIF", lucide.Film},
	}

	// Single O(N) memoized pass tallies all smart and user category counts without slice allocations.
	countsMemo := core.NewMemoFunc(cx, func() library.CategoryCounts {
		return library.ComputeCategoryCounts(s.items.Get())
	}, func(_, _ library.CategoryCounts) bool { return false })

	return core.View{
		TestID: "studio-sidebar",
		Style:  core.Style{FlexShrink: core.NoShrink, Direction: core.Row},
		StyleFunc: func() core.Style {
			w := core.Points(214)
			if s.isSidebarCollapsed() {
				w = 56
			}
			return core.Style{
				Width:      core.Pt(w),
				Background: tokensOf(cx).ChromeBg,
			}
		},
		Children: []core.Node{
			// 2pt Gilded outer left rail trim
			core.View{
				Style: core.Style{Width: core.Pt(2), FlexShrink: core.NoShrink},
				StyleFunc: func() core.Style {
					tk := tokensOf(cx)
					return core.Style{
						Gradients: []core.Gradient{
							core.LinearGradient(180, tk.TrimGoldStart, tk.TrimGoldMid, tk.TrimBlueEnd),
						},
					}
				},
			},

			// Adaptive Expanded / Collapsed Rail Body
			core.Dynamic(func(cx *core.Scope) core.Node {
				if s.isSidebarCollapsed() {
					counts := countsMemo.Get()
					cur := s.activeCat.Get()

					railNodes := make([]core.Node, 0, len(smartViews)+len(s.categories.Get())+2)
					for _, sv := range smartViews {
						id, label, ic := sv.id, sv.label, sv.icon
						cnt := counts.For(id)
						railNodes = append(railNodes, s.sidebarCompactTile(cx, id, fmt.Sprintf("%s (%d)", label, cnt), ic, "", cur == id))
					}
					if cats := s.categories.Get(); len(cats) > 0 {
						railNodes = append(railNodes, core.View{
							Style:     core.Style{Width: core.Pt(26), Height: core.Pt(1), Margin: core.Symmetric(4, 0), AlignSelf: core.AlignCenter},
							StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
						})
						for _, c := range cats {
							catName := c
							cnt := counts.For(catName)
							railNodes = append(railNodes, s.sidebarCompactTile(cx, catName, fmt.Sprintf("%s (%d)", catName, cnt), nil, firstRune(catName), cur == catName))
						}
					}

					return core.View{
						Style: core.Style{FlexGrow: 1, Direction: core.Column, AlignItems: core.AlignCenter},
						Children: []core.Node{
							core.View{
								Style: core.Style{Padding: core.Edges{Top: 8, Bottom: 4}, AlignItems: core.AlignCenter},
								Children: []core.Node{
									ui.IconButton{
										TestID:  "toggle-sidebar-btn",
										Icon:    lucide.PanelLeftOpen,
										Size:    28,
										Label:   "展开左侧栏 (Ctrl+B)",
										OnPress: s.toggleSidebar,
									},
								},
							},
							core.Scroll{
								Style: core.Style{FlexGrow: 1, Width: core.Pct(100)},
								Children: []core.Node{
									core.View{
										Style:    core.Style{Padding: core.Symmetric(4, 0), Gap: 4, AlignItems: core.AlignCenter},
										Children: railNodes,
									},
								},
							},
						},
					}
				}

				// Expanded 214pt Navigation Sidebar
				return core.View{
					Style: core.Style{FlexGrow: 1, Direction: core.Column},
					Children: []core.Node{
						core.View{
							Style: core.Style{
								Direction:      core.Row,
								AlignItems:     core.AlignCenter,
								JustifyContent: core.JustifyEnd,
								Padding:        core.Edges{Top: 6, Left: 12, Right: 8, Bottom: 0},
								FlexShrink:     core.NoShrink,
							},
							Children: []core.Node{
								ui.IconButton{
									TestID:  "toggle-sidebar-btn",
									Icon:    lucide.PanelLeftClose,
									Size:    24,
									Label:   "收起侧栏 (Ctrl+B)",
									OnPress: s.toggleSidebar,
								},
							},
						},
						core.Scroll{
							Style: core.Style{FlexGrow: 1},
							Children: []core.Node{
								core.View{
									Style: core.Style{Padding: core.Edges{Top: 4, Left: 10, Right: 10, Bottom: 12}, Gap: 16},
									Children: []core.Node{
										core.Dynamic(func(cx *core.Scope) core.Node {
											counts := countsMemo.Get()
											cur := s.activeCat.Get()

											smartRows := make([]core.Node, 0, len(smartViews))
											for _, sv := range smartViews {
												id, label, ic := sv.id, sv.label, sv.icon
												cnt := counts.For(id)
												smartRows = append(smartRows, s.sidebarCategoryRow(cx, id, label, ic, cnt, cur == id, false))
											}

											userRows := make([]core.Node, 0, len(s.categories.Get())+1)
											userRows = append(userRows, core.Text{
												Content:   "分组",
												Style:     core.Style{FontSize: 11, FontWeight: ui.Semibold, Padding: core.Edges{Left: 8, Bottom: 2}},
												StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
											})
											for _, c := range s.categories.Get() {
												catName := c
												cnt := counts.For(catName)
												userRows = append(userRows, s.sidebarCategoryRow(cx, catName, catName, lucide.Folder, cnt, cur == catName, true))
											}

											return core.View{
												Style: core.Style{Gap: 14},
												Children: []core.Node{
													core.View{Style: core.Style{Gap: 2}, Children: smartRows},
													core.View{Style: core.Style{Gap: 2}, Children: userRows},
												},
											}
										}),

										core.View{
											Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
											Children: []core.Node{
												ui.Input{
													TestID:      "new-cat-input",
													Placeholder: "新建分组...",
													Label:       "新建表情分组名称",
													Value:       s.newCatDraft.Get,
													OnChange:    s.newCatDraft.Set,
													OnSubmit:    func(string) { s.createCategoryFromDraft() },
													Style:       core.Style{FlexGrow: 1},
												},
												ui.IconButton{
													TestID:  "add-cat-btn",
													Icon:    lucide.Plus,
													Size:    28,
													Label:   "创建分组",
													OnPress: s.createCategoryFromDraft,
												},
											},
										},
									},
								},
							},
						},

						core.View{
							Style:     core.Style{Height: core.Pt(1), FlexShrink: core.NoShrink},
							StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
						},
						core.Dynamic(func(cx *core.Scope) core.Node {
							_ = s.items.Get()
							count, origTotal, compTotal := s.store.Stats()
							summary := fmt.Sprintf("共 %d 枚表情", count)
							if origTotal > compTotal && origTotal > 0 {
								pct := float64(origTotal-compTotal) * 100.0 / float64(origTotal)
								summary = fmt.Sprintf("%d 枚 · %s (-%.0f%%)", count, compress.FormatBytes(compTotal), pct)
							}
							return core.View{
								TestID: "storage-stats-card",
								Style: core.Style{
									Direction:  core.Row,
									AlignItems: core.AlignCenter,
									Padding:    core.Symmetric(10, 14),
									FlexShrink: core.NoShrink,
								},
								Children: []core.Node{
									core.Text{
										Content:   summary,
										MaxLines:  1,
										Style:     core.Style{FontSize: 11.5, FontWeight: ui.Medium, FontVariant: core.FontTabularNums},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
									},
								},
							}
						}),
					},
				}
			}),
		},
	}
}

// renderSidebarCollapseEdge renders the interactive vertical sidebar border strip ("左侧栏边")
// with a centered gilded chevron handle that collapses or expands the sidebar on click.
func (s *appState) renderSidebarCollapseEdge(cx *core.Scope) core.Node {
	return core.View{
		TestID:  "sidebar-edge-toggle",
		Role:    core.RoleButton,
		Label:   "折叠或展开左侧栏",
		OnPress: func(core.PressEvent) { s.toggleSidebar() },
		Style: core.Style{
			Group:          "rail-edge",
			Width:          core.Pt(11),
			FlexShrink:     core.NoShrink,
			Cursor:         core.CursorPointer,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
		},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			return core.Style{
				Background: tk.ChromeBg,
				Hover:      &core.Style{Background: tk.SelectedFill},
			}
		},
		Children: []core.Node{
			// Continuous 1pt vertical seam line behind the handle
			core.View{
				Style: core.Style{
					Position: core.Absolute,
					Top:      core.Pt(0),
					Bottom:   core.Pt(0),
					Right:    core.Pt(0),
					Width:    core.Pt(1),
				},
				StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
			},
			// Tactile Gilded Pill Grip
			core.View{
				Style: core.Style{
					Width:          core.Pt(11),
					Height:         core.Pt(42),
					CornerRadius:   6,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifyCenter,
				},
				StyleFunc: func() core.Style {
					tk := tokensOf(cx)
					return core.Style{
						Background: tk.SubtleFill,
						GroupStyle: &core.GroupStyle{
							Name:  "rail-edge",
							Hover: &core.Style{Background: tk.GoldPrimary},
						},
					}
				},
				Children: []core.Node{
					core.Dynamic(func(cx *core.Scope) core.Node {
						sv := lucide.ChevronLeft()
						if s.isSidebarCollapsed() {
							sv = lucide.ChevronRight()
						}
						return core.Icon{
							SVG:   sv,
							Style: core.Style{Width: core.Pt(10), Height: core.Pt(10)},
							StyleFunc: func() core.Style {
								tk := tokensOf(cx)
								return core.Style{
									Color: tk.GoldText,
									GroupStyle: &core.GroupStyle{
										Name:  "rail-edge",
										Hover: &core.Style{Color: tk.OnGoldFill},
									},
								}
							},
						}
					}),
				},
			},
		},
	}
}

func firstRune(s string) string {
	for _, r := range strings.TrimSpace(s) {
		return strings.ToUpper(string(r))
	}
	return "组"
}

func (s *appState) sidebarCompactTile(cx *core.Scope, id, label string, icon func() *core.SVG, monogram string, active bool) core.Node {
	sanitized := sanitizeID(id)
	var glyph core.Node
	if icon != nil {
		glyph = core.Icon{
			SVG:   icon(),
			Style: core.Style{Width: core.Pt(15), Height: core.Pt(15)},
			StyleFunc: func() core.Style {
				tk := tokensOf(cx)
				if active {
					return core.Style{Color: tk.GoldText}
				}
				return core.Style{Color: tk.BlueAccent}
			},
		}
	} else {
		glyph = core.Text{
			Content: monogram,
			Style:   core.Style{FontSize: 12, FontWeight: ui.Bold},
			StyleFunc: func() core.Style {
				tk := tokensOf(cx)
				if active {
					return core.Style{Color: tk.GoldText}
				}
				return core.Style{Color: tk.TextMuted}
			},
		}
	}

	return core.View{
		TestID:  "sidebar-cat-" + sanitized,
		Role:    core.RoleButton,
		Label:   label,
		OnPress: func(core.PressEvent) { s.switchCategory(id) },
		Style: core.Style{
			Width:          core.Pt(38),
			Height:         core.Pt(34),
			CornerRadius:   9,
			AlignItems:     core.AlignCenter,
			JustifyContent: core.JustifyCenter,
			Cursor:         core.CursorPointer,
		},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			if active {
				return core.Style{Background: tk.SelectedFill}
			}
			return core.Style{Hover: &core.Style{Background: tk.SubtleFill}}
		},
		Children: []core.Node{glyph},
	}
}

func (s *appState) createCategoryFromDraft() {
	name := strings.TrimSpace(s.newCatDraft.GetUntracked())
	if name == "" || library.IsVirtualCategory(name) {
		return
	}
	_ = s.store.AddCategory(name)
	s.newCatDraft.Set("")
	s.refreshFromStore()
	s.switchCategory(name)
	s.notify("已新建分组「"+name+"」", ui.ToastSuccess)
}

// sidebarCategoryRow uses Pale Fill for active state (zero noisy borders around list rows!).
func (s *appState) sidebarCategoryRow(cx *core.Scope, id, label string, icon func() *core.SVG, count int, active, deletable bool) core.Node {
	sanitized := sanitizeID(id)

	children := []core.Node{
		core.View{
			TestID:  "sidebar-cat-" + sanitized,
			Role:    core.RoleButton,
			Label:   label,
			OnPress: func(core.PressEvent) { s.switchCategory(id) },
			Style: core.Style{
				FlexGrow:   1,
				Direction:  core.Row,
				AlignItems: core.AlignCenter,
				Gap:        8,
				Padding:    core.Symmetric(6, 8),
			},
			Children: []core.Node{
				core.Icon{
					SVG:   icon(),
					Style: core.Style{Width: core.Pt(14), Height: core.Pt(14), FlexShrink: core.NoShrink},
					StyleFunc: func() core.Style {
						tk := tokensOf(cx)
						if active {
							return core.Style{Color: tk.GoldText}
						}
						return core.Style{Color: tk.BlueAccent}
					},
				},
				core.Text{
					Content:  label,
					MaxLines: 1,
					Style:    core.Style{FontSize: 12.5, FlexGrow: 1},
					StyleFunc: func() core.Style {
						tk := tokensOf(cx)
						if active {
							return core.Style{Color: tk.TextPrimary, FontWeight: ui.Semibold}
						}
						return core.Style{Color: tk.TextMuted, FontWeight: ui.Regular}
					},
				},
				core.Text{
					Content: fmt.Sprintf("%d", count),
					Style:   core.Style{FontSize: 11, FontVariant: core.FontTabularNums, FlexShrink: core.NoShrink},
					StyleFunc: func() core.Style {
						tk := tokensOf(cx)
						if active {
							return core.Style{Color: tk.GoldText, FontWeight: ui.Semibold}
						}
						return core.Style{Color: tk.TextFaint}
					},
				},
			},
		},
	}

	if deletable {
		children = append(children, core.View{
			TestID:  "del-cat-" + sanitized,
			Role:    core.RoleButton,
			Label:   "删除分组 " + label,
			OnPress: func(core.PressEvent) { s.requestDeleteCategory(id) },
			Style: core.Style{
				Width:          core.Pt(24),
				Height:         core.Pt(24),
				Margin:         core.Edges{Right: 4},
				CornerRadius:   6,
				AlignItems:     core.AlignCenter,
				JustifyContent: core.JustifyCenter,
				FlexShrink:     core.NoShrink,
				Cursor:         core.CursorPointer,
			},
			StyleFunc: func() core.Style {
				return core.Style{
					Opacity: core.Alpha(0.28),
					GroupStyle: &core.GroupStyle{
						Name:  "cat-row",
						Hover: &core.Style{Opacity: core.Alpha(1)},
					},
					Hover: &core.Style{
						Opacity:    core.Alpha(1),
						Background: core.RGBA(0xE5737B, 0.16),
					},
				}
			},
			Children: []core.Node{
				core.Icon{
					SVG:       lucide.Trash(),
					Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12)},
					StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
				},
			},
		})
	}

	return core.View{
		Style: core.Style{
			Group:        "cat-row",
			Direction:    core.Row,
			AlignItems:   core.AlignCenter,
			CornerRadius: 8,
		},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			if active {
				return core.Style{Background: tk.SelectedFill}
			}
			return core.Style{
				Hover: &core.Style{Background: tk.SubtleFill},
			}
		},
		Children: children,
	}
}

func (s *appState) renderStudioGallery(cx *core.Scope) core.Node {
	filteredMemo := core.NewMemoFunc(cx, func() []library.Sticker {
		return library.FilterSorted(s.items.Get(), s.activeCat.Get(), s.searchQuery.Get(), s.currentStudioSort())
	}, func(_, _ []library.Sticker) bool { return false })
	galleryCols := core.NewSignal(cx, 4)

	return core.View{
		Style: core.Style{FlexGrow: 1, Direction: core.Column, Overflow: core.Hidden},
		OnLayout: func(b core.Bounds) {
			avail := b.Size.Width - 44
			cols := max(1, int((avail+12)/(156+12)))
			if cols != galleryCols.GetUntracked() {
				galleryCols.Set(cols)
			}
		},
		Children: []core.Node{
			// Quiet pinned header: Group Name + Count left, Sort & Contextual actions right
			core.Dynamic(func(cx *core.Scope) core.Node {
				curCat := s.activeCat.Get()
				filtered := filteredMemo.Get()
				catTitle := categoryDisplayName(curCat)
				_, hasSel := s.selectedSticker()

				actions := make([]core.Node, 0, 3)
				actions = append(actions, s.renderStudioSortMenu(cx))
				if !library.IsVirtualCategory(curCat) {
					actions = append(actions, ui.Button{
						TestID:  "gallery-del-cat-btn",
						Text:    "删除分组",
						Icon:    lucide.Trash,
						Size:    ui.SizeSmall,
						Variant: ui.ButtonGhost,
						OnPress: func() { s.requestDeleteCategory(curCat) },
					})
				}
				if hasSel && !s.inspectorOpen.Get() {
					actions = append(actions, ui.Button{
						TestID:  "reopen-inspector-btn",
						Text:    "详情",
						Icon:    lucide.SlidersHorizontal,
						Size:    ui.SizeSmall,
						Variant: ui.ButtonSecondary,
						OnPress: func() { s.inspectorOpen.Set(true) },
					})
				}

				return core.View{
					Style: core.Style{
						Direction:  core.Row,
						AlignItems: core.AlignCenter,
						Gap:        8,
						Padding:    core.Edges{Top: 14, Left: 22, Right: 22, Bottom: 10},
						FlexShrink: core.NoShrink,
					},
					Children: append([]core.Node{
						core.Text{
							Content:   catTitle,
							Style:     core.Style{FontSize: 17, FontWeight: ui.Bold},
							StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
						},
						core.Text{
							Content:   fmt.Sprintf("%d", len(filtered)),
							Style:     core.Style{FontSize: 13, FontWeight: ui.Medium, FontVariant: core.FontTabularNums},
							StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
						},
						ui.Spacer{},
					}, actions...),
				}
			}),

			// Virtualized Gallery Grid: mounts ONLY visible cards (+ MaxCells:6) and unmounts completely when minimized.
			core.Show{
				When: func() bool { return !desktop.Minimized(cx) },
				Then: func(cx *core.Scope) core.Node {
					return core.Dynamic(func(cx *core.Scope) core.Node {
						still := s.stillGrid.Get()
						cols := galleryCols.Get()
						return core.List{
							TestID:        "studio-grid",
							NumColumns:    cols,
							EstimatedSize: 176,
							Gap:           12,
							ColumnGap:     12,
							MaxCells:      6,
							Style:         core.Style{FlexGrow: 1, Padding: core.Edges{Top: 4, Left: 22, Right: 22, Bottom: 18}},
							Count:         func() int { return len(filteredMemo.Get()) },
							Key: func(i int) any {
								items := filteredMemo.Get()
								if i < 0 || i >= len(items) {
									return i
								}
								return items[i].ID
							},
							Empty: core.Dynamic(func(cx *core.Scope) core.Node {
								isSearch := strings.TrimSpace(s.searchQuery.Get()) != ""
								title := "拖入 GIF 或图片开始收藏"
								if isSearch {
									title = "未找到匹配的表情"
								}
								return core.View{
									Style: core.Style{
										Padding:        core.Symmetric(96, 24),
										AlignItems:     core.AlignCenter,
										JustifyContent: core.JustifyCenter,
										Gap:            12,
									},
									Children: []core.Node{
										core.View{
											Style: core.Style{
												Width:          core.Pt(52),
												Height:         core.Pt(52),
												CornerRadius:   16,
												AlignItems:     core.AlignCenter,
												JustifyContent: core.JustifyCenter,
											},
											StyleFunc: func() core.Style {
												return core.Style{Background: tokensOf(cx).SelectedFill}
											},
											Children: []core.Node{
												core.Icon{
													SVG:       lucide.Upload(),
													Style:     core.Style{Width: core.Pt(22), Height: core.Pt(22)},
													StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
												},
											},
										},
										core.Text{
											Content:   title,
											Style:     core.Style{FontSize: 15, FontWeight: ui.Semibold},
											StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
										},
										core.Show{
											When: func() bool { return isSearch },
											Then: func(cx *core.Scope) core.Node {
												return ui.Button{
													TestID:  "clear-search-btn",
													Text:    "清空搜索",
													Size:    ui.SizeSmall,
													Variant: ui.ButtonSecondary,
													OnPress: func() { s.searchQuery.Set("") },
												}
											},
										},
										core.Show{
											When: func() bool { return !isSearch },
											Then: func(cx *core.Scope) core.Node {
												return core.View{
													Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 10, Margin: core.Edges{Top: 4}},
													Children: []core.Node{
														ui.Button{
															Text:    "导入表情",
															Icon:    lucide.Plus,
															Variant: ui.ButtonPrimary,
															OnPress: func() { s.pickAndImportFiles(cx) },
														},
														ui.Button{
															TestID:  "empty-im-import-btn",
															Text:    "从 QQ / 微信导入",
															Icon:    lucide.FolderOpen,
															Variant: ui.ButtonSecondary,
															OnPress: s.openIMImportDialog,
														},
													},
												}
											},
										},
									},
								}
							}),
							Row: func(cx *core.Scope, row core.ListRow) core.Node {
								return s.virtualStudioCard(cx, filteredMemo, row, still)
							},
						}
					})
				},
			},
		},
	}
}

func (s *appState) renderStudioSortMenu(cx *core.Scope) core.Node {
	return ui.Menu{
		TestID:    "studio-sort-menu",
		Placement: core.PlaceBottom,
		Align:     core.AlignEnd,
		LabelFunc: func() string {
			return "排序方式：" + sortModeFullLabel(s.currentStudioSort())
		},
		Trigger: ui.Button{
			Variant: ui.ButtonGhost,
			Size:    ui.SizeSmall,
			Style:   core.Style{CornerRadius: 8},
		},
		Face: core.View{
			Style: core.Style{
				Height:       core.Pt(24),
				Padding:      core.Symmetric(0, 9),
				CornerRadius: 8,
				BorderWidth:  1,
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          5,
			},
			StyleFunc: func() core.Style {
				tk := tokensOf(cx)
				return core.Style{
					Background:  tk.SubtleFill,
					BorderColor: tk.CardBorder,
					GroupStyle: &core.GroupStyle{
						Name:     "button",
						Hover:    &core.Style{Background: tk.SelectedFill, BorderColor: tk.GoldRim},
						Expanded: &core.Style{Background: tk.SelectedFill, BorderColor: tk.GoldRim},
					},
				}
			},
			Children: []core.Node{
				core.Dynamic(func(cx *core.Scope) core.Node {
					return core.Icon{
						SVG:       sortModeSVG(s.currentStudioSort()),
						Style:     core.Style{Width: core.Pt(12), Height: core.Pt(12)},
						StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
					}
				}),
				core.Text{
					ContentFunc: func() string { return sortModeFullLabel(s.currentStudioSort()) },
					MaxLines:    1,
					Style:       core.Style{FontSize: 11.5, FontWeight: ui.Medium},
					StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
				},
				core.Icon{
					SVG:       lucide.ChevronDown(),
					Style:     core.Style{Width: core.Pt(11), Height: core.Pt(11)},
					StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
				},
			},
		},
		Children: sortMenuItems("studio-sort", s.currentStudioSort, s.setStudioSort),
	}
}

func categoryDisplayName(cat string) string {
	switch cat {
	case "", library.CategoryAll:
		return "全部表情"
	case library.CategoryRecent:
		return "最近常用"
	case library.CategoryFav:
		return "常用收藏"
	case library.CategoryGIF:
		return "动态 GIF"
	default:
		return cat
	}
}

// virtualStudioCard binds a recycled list cell reactively to filtered[row.Index()] with zero Dynamic
// rebuilds on scroll, filter, or selection changes.
func (s *appState) virtualStudioCard(cx *core.Scope, list *core.Memo[[]library.Sticker], row core.ListRow, still bool) core.Node {
	curItem := func() (library.Sticker, bool) {
		items := list.Get()
		idx := row.Index()
		if idx < 0 || idx >= len(items) {
			return library.Sticker{}, false
		}
		return items[idx], true
	}

	return core.View{
		TestIDFunc: func() string {
			if it, ok := curItem(); ok {
				return "studio-card-" + it.ID
			}
			return ""
		},
		OnContextMenu: func(ev core.ContextMenuEvent) {
			if it, ok := curItem(); ok {
				s.selectSticker(it, false)
				s.showStickerContextMenu(cx, it, ev.PagePosition, false)
			}
		},
		Style: core.Style{
			Group:        "sticker-card",
			Padding:      core.All(6),
			Gap:          6,
			CornerRadius: 12,
			BorderWidth:  1,
			Overflow:     core.Hidden,
		},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			it, ok := curItem()
			selected := ok && s.inspectorOpen.Get() && s.selectedID.Get() == it.ID
			if selected {
				return core.Style{
					Background:  tk.CardSelTop,
					BorderColor: tk.GoldRim,
					Gradients:   []core.Gradient{core.LinearGradient(180, tk.CardSelTop, tk.CardSelBot)},
					Shadows: []core.BoxShadow{
						core.Ring(1, tk.GoldRim),
						{Offset: core.Point{Y: 3}, Blur: 10, Color: tk.CardShadow},
					},
				}
			}
			return core.Style{
				Background:  tk.CardTop,
				BorderColor: tk.CardBorder,
				Gradients:   []core.Gradient{core.LinearGradient(180, tk.CardTop, tk.CardBot)},
				Shadows:     []core.BoxShadow{{Offset: core.Point{Y: 2}, Blur: 6, Color: tk.CardShadow}},
				Hover:       &core.Style{BorderColor: tk.GoldRim},
			}
		},
		Children: []core.Node{
			// Concentric preview well (r = 12 - 6 = 6pt); single-click inspects, double-click copies immediately
			core.View{
				TestIDFunc: func() string {
					if it, ok := curItem(); ok {
						return "card-select-" + it.ID
					}
					return ""
				},
				Role: core.RoleButton,
				LabelFunc: func() string {
					if it, ok := curItem(); ok {
						return it.Title
					}
					return ""
				},
				Desktop: core.DesktopViewProps{
					DragFiles: func() []string {
						if it, ok := curItem(); ok && it.FilePath != "" {
							return []string{it.FilePath}
						}
						return nil
					},
				},
				OnPress: func(ev core.PressEvent) {
					it, ok := curItem()
					if !ok {
						return
					}
					if ev.Clicks >= 2 {
						s.selectSticker(it, false)
						s.deliverSticker(cx, it, false)
						return
					}
					s.selectSticker(it, true)
				},
				Style: core.Style{Gap: 5, Cursor: core.CursorPointer},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							Height:         core.Pt(112),
							CornerRadius:   6,
							Overflow:       core.Hidden,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
						},
						StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).WellBg} },
						Children: []core.Node{
							core.Image{
								SourceFunc: func() core.ImageSource {
									if it, ok := curItem(); ok {
										return core.Src(it.FileURI)
									}
									return core.ImageSource{}
								},
								ResizeMode: core.Contain,
								Still:      still,
								MaxPixels:  240,
								Style:      core.Style{Width: core.Pt(134), Height: core.Pt(104)},
							},
							core.View{
								PointerEvents: core.PointerEventsNone,
								Style: core.Style{
									Position:     core.Absolute,
									Top:          core.Pt(4),
									Left:         core.Pt(4),
									Padding:      core.Symmetric(1, 5),
									CornerRadius: 4,
								},
								StyleFunc: func() core.Style {
									it, ok := curItem()
									if !ok || !it.Animated {
										return core.Style{Opacity: core.Alpha(0)}
									}
									tk := tokensOf(cx)
									if tk.Dark {
										return core.Style{Opacity: core.Alpha(1), Background: core.RGBA(0x0B1528, 0.78)}
									}
									return core.Style{Opacity: core.Alpha(1), Background: core.RGBA(0x1A2C47, 0.72)}
								},
								Children: []core.Node{
									core.Text{
										Content: "GIF",
										Style:   core.Style{FontSize: 9, FontWeight: ui.Semibold, Color: core.RGB(0xFFF6D6)},
									},
								},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 6, Padding: core.Symmetric(0, 2)},
						Children: []core.Node{
							core.Text{
								ContentFunc: func() string {
									if it, ok := curItem(); ok {
										return it.Title
									}
									return ""
								},
								MaxLines:  1,
								Style:     core.Style{FontSize: 12, FontWeight: ui.Medium, FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
								StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
							},
							core.Text{
								ContentFunc: func() string {
									if it, ok := curItem(); ok {
										return compress.FormatBytes(int64(it.CompressedBytes))
									}
									return ""
								},
								MaxLines:  1,
								Style:     core.Style{FontSize: 10, FontVariant: core.FontTabularNums, FlexShrink: core.NoShrink},
								StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
							},
						},
					},
				},
			},

			// Uniform 24pt action row: Copy CTA + gold-tinted Favorite + subtle hover-revealed Delete
			core.View{
				Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4},
				Children: []core.Node{
					ui.Button{
						Text:    "复制",
						Size:    ui.SizeSmall,
						Variant: ui.ButtonSecondary,
						Flex:    1,
						OnPress: func() {
							if it, ok := curItem(); ok {
								s.selectSticker(it, false)
								s.deliverSticker(cx, it, false)
							}
						},
					},
					ui.IconButton{
						Icon: lucide.Star,
						Size: 24,
						Selected: func() bool {
							it, ok := curItem()
							return ok && it.Favorite
						},
						Tint: func() core.Color {
							tk := tokensOf(cx)
							if it, ok := curItem(); ok && it.Favorite {
								return tk.GoldText
							}
							return tk.TextFaint
						},
						LabelFunc: func() string {
							if it, ok := curItem(); ok {
								return "收藏 " + it.Title
							}
							return "收藏"
						},
						OnPress: func() {
							if it, ok := curItem(); ok {
								_, _ = s.store.ToggleFavorite(it.ID)
								s.refreshFromStore()
							}
						},
					},
					core.View{
						TestIDFunc: func() string {
							if it, ok := curItem(); ok {
								return "card-del-" + it.ID
							}
							return ""
						},
						Role: core.RoleButton,
						LabelFunc: func() string {
							if it, ok := curItem(); ok {
								return "删除 " + it.Title
							}
							return "删除"
						},
						OnPress: func(core.PressEvent) {
							if it, ok := curItem(); ok {
								s.deleteStickerByID(it.ID)
							}
						},
						Style: core.Style{
							Width:          core.Pt(24),
							Height:         core.Pt(24),
							CornerRadius:   7,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							FlexShrink:     core.NoShrink,
							Cursor:         core.CursorPointer,
						},
						StyleFunc: func() core.Style {
							return core.Style{
								Opacity: core.Alpha(0.28),
								GroupStyle: &core.GroupStyle{
									Name:  "sticker-card",
									Hover: &core.Style{Opacity: core.Alpha(1)},
								},
								Hover: &core.Style{
									Opacity:    core.Alpha(1),
									Background: core.RGBA(0xE5737B, 0.16),
								},
							}
						},
						Children: []core.Node{
							core.Icon{
								SVG:       lucide.Trash(),
								Style:     core.Style{Width: core.Pt(13), Height: core.Pt(13)},
								StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
							},
						},
					},
				},
			},
		},
	}
}

// renderCompressionInspector shows details ONLY for the selected sticker, using a 3-column fact block
// and 2-tab progressive disclosure ("归属标签" vs "压制调参") so there is zero control clutter.
func (s *appState) renderCompressionInspector(cx *core.Scope) core.Node {
	return core.Scroll{
		NoShrink: true,
		Style:    core.Style{Width: core.Pt(308)},
		StyleFunc: func() core.Style {
			return core.Style{Background: tokensOf(cx).ChromeBg}
		},
		Children: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				it, ok := s.selectedSticker()
				if !ok {
					return nil
				}

				var previewNode core.Node
				if it.HasOriginal && it.OriginalURI != "" {
					// Solid WellBg on both layers prevents transparent PNG ghosting across the divider.
					previewNode = ui.ImageCompare{
						TestID:      "inspector-compare",
						Label:       "原图与现图对比",
						BeforeLabel: "原图 " + compress.FormatBytes(int64(it.OriginalBytes)),
						AfterLabel:  "现图 " + compress.FormatBytes(int64(it.CompressedBytes)),
						AspectRatio: 1.35,
						Position:    s.comparePos.Get,
						OnChange:    s.comparePos.Set,
						Before: core.View{
							Style:     core.Style{FlexGrow: 1, Padding: core.All(8)},
							StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).WellBg} },
							Children: []core.Node{
								core.Image{
									Source:     core.Src(it.OriginalURI),
									ResizeMode: core.Contain,
									Style:      core.Style{FlexGrow: 1},
								},
							},
						},
						After: core.View{
							Style:     core.Style{FlexGrow: 1, Padding: core.All(8)},
							StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).WellBg} },
							Children: []core.Node{
								core.Image{
									Source:     core.Src(it.FileURI),
									ResizeMode: core.Contain,
									Style:      core.Style{FlexGrow: 1},
								},
							},
						},
					}
				} else {
					previewNode = core.View{
						Style: core.Style{
							Height:         core.Pt(196),
							CornerRadius:   10,
							Overflow:       core.Hidden,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
						},
						StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).WellBg} },
						Children: []core.Node{
							core.Image{
								Source:     core.Src(it.FileURI),
								ResizeMode: core.Contain,
								Style:      core.Style{Width: core.Pt(268), Height: core.Pt(180)},
							},
						},
					}
				}

				specVal := strings.ToUpper(it.Format)
				if it.Animated {
					specVal = fmt.Sprintf("GIF · %d帧", it.Frames)
				}
				savedTag := compress.FormatBytes(int64(it.CompressedBytes))
				if it.SavedPercent() >= 1 {
					savedTag = fmt.Sprintf("%s (-%.0f%%)", savedTag, it.SavedPercent())
				}

				catOpts := make([]ui.Option[string], 0, len(s.categories.Get()))
				for _, c := range s.categories.Get() {
					catOpts = append(catOpts, ui.Option[string]{Value: c, Label: c})
				}
				if len(catOpts) == 0 {
					catOpts = append(catOpts, ui.Option[string]{Value: "默认分组", Label: "默认分组"})
				}

				return core.View{
					TestID: "inspector-panel",
					Style:  core.Style{Padding: core.All(16), Gap: 14},
					Children: []core.Node{
						// Top bar: Title left, Close Inspector X right
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								core.Text{
									Content:   it.Title,
									MaxLines:  1,
									Style:     core.Style{FontSize: 14, FontWeight: ui.Bold, FlexGrow: 1},
									StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
								},
								ui.IconButton{
									TestID:  "close-inspector-btn",
									Icon:    lucide.X,
									Size:    26,
									Label:   "收起详情栏",
									OnPress: func() { s.inspectorOpen.Set(false) },
								},
							},
						},

						previewNode,

						// 3-Column Aligned Fact Block
						core.View{
							Style: core.Style{
								Direction:    core.Row,
								Padding:      core.Symmetric(10, 12),
								CornerRadius: 10,
								Gap:          8,
							},
							StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).SubtleFill} },
							Children: []core.Node{
								factColumn(cx, "体积", savedTag, true),
								factColumn(cx, "尺寸", fmt.Sprintf("%d×%d", it.Width, it.Height), false),
								factColumn(cx, "格式", specVal, false),
							},
						},

						// Single Primary Action + Secondary Icon Actions
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								ui.Button{
									TestID:  "inspector-copy-btn",
									Text:    "复制表情",
									Icon:    lucide.Copy,
									Variant: ui.ButtonPrimary,
									Flex:    1,
									OnPress: func() { s.deliverSticker(cx, it, false) },
								},
								ui.IconButton{
									TestID:   "inspector-fav-btn",
									Icon:     lucide.Star,
									Label:    "收藏",
									Selected: func() bool { return it.Favorite },
									Tint: func() core.Color {
										tk := tokensOf(cx)
										if it.Favorite {
											return tk.GoldText
										}
										return tk.TextMuted
									},
									OnPress: func() {
										_, _ = s.store.ToggleFavorite(it.ID)
										s.refreshFromStore()
									},
								},
								ui.IconButton{
									TestID: "inspector-reveal-btn",
									Icon:   lucide.FolderOpen,
									Label:  "打开文件位置",
									OnPress: func() {
										desktop.RevealFile(cx, it.FilePath, func(error) {})
									},
								},
								ui.IconButton{
									TestID:  "inspector-delete-btn",
									Icon:    lucide.Trash,
									Label:   "删除表情",
									OnPress: func() { s.deleteStickerByID(it.ID) },
								},
							},
						},

						// 2-Tab Progressive Disclosure: Metadata vs Compression Tuning
						ui.Tabs[InspectorTab]{
							TestID: "inspector-tabs",
							Label:  "详情分页",
							Equal:  true,
							Size:   ui.SizeSmall,
							Options: []ui.Option[InspectorTab]{
								{Value: InspectorTabOverview, Label: "信息", TestID: "tab-overview"},
								{Value: InspectorTabTune, Label: "压制", TestID: "tab-tune"},
							},
							Value:    s.inspectorTab.Get,
							OnChange: s.inspectorTab.Set,
						},

						core.Dynamic(func(cx *core.Scope) core.Node {
							if s.inspectorTab.Get() == InspectorTabOverview {
								return core.View{
									Style: core.Style{Gap: 10},
									Children: []core.Node{
										s.labeledField(cx, "名称", ui.Input{
											TestID:      "meta-title-input",
											Label:       "表情名称",
											Placeholder: "输入名称",
											Value:       s.metaTitle.Get,
											OnChange:    s.metaTitle.Set,
											OnSubmit:    func(string) { s.saveSelectedMeta(it.ID) },
										}),
										s.labeledField(cx, "分组", ui.Select[string]{
											TestID:  "meta-cat-select",
											Label:   "所属分组",
											Options: catOpts,
											Value:   s.metaCategory.Get,
											OnChange: func(nextCat string) {
												s.metaCategory.Set(nextCat)
												s.saveSelectedMeta(it.ID)
											},
											Placement: core.PlaceBottom,
											Style:     core.Style{Width: core.Pct(100), AlignSelf: core.AlignStretch},
										}),
										s.labeledField(cx, "标签", ui.Input{
											TestID:      "meta-tags-input",
											Label:       "搜索标签",
											Placeholder: "逗号分隔",
											Value:       s.metaTags.Get,
											OnChange:    s.metaTags.Set,
											OnSubmit:    func(string) { s.saveSelectedMeta(it.ID) },
										}),
										ui.Button{
											TestID:  "meta-save-btn",
											Text:    "保存",
											Size:    ui.SizeSmall,
											Variant: ui.ButtonSecondary,
											Style:   core.Style{Width: core.Pct(100), Margin: core.Edges{Top: 2}},
											OnPress: func() { s.saveSelectedMeta(it.ID) },
										},
									},
								}
							}

							// Tab 2: Local GIF & Image Compression Tuning (does not alter global top-bar preset)
							return core.View{
								Style: core.Style{Gap: 10},
								Children: []core.Node{
									s.sliderControl(cx,
										"lab-edge-slider",
										func() string { return fmt.Sprintf("长边 %.0f px", s.labMaxEdge.Get()) },
										140, 640, 20,
										s.labMaxEdge.Get,
										func(v float64) {
											s.labMaxEdge.Set(v)
											if s.customMaxEdgeStore != nil {
												_ = s.customMaxEdgeStore.Set(int(v))
											}
										},
									),
									s.sliderControl(cx,
										"lab-fps-slider",
										func() string { return fmt.Sprintf("帧率 %.0f FPS", s.labMaxFPS.Get()) },
										6, 30, 1,
										s.labMaxFPS.Get,
										func(v float64) {
											s.labMaxFPS.Set(v)
											if s.customMaxFPSStore != nil {
												_ = s.customMaxFPSStore.Set(int(v))
											}
										},
									),
									s.sliderControl(cx,
										"lab-colors-slider",
										func() string { return fmt.Sprintf("色数 %.0f", s.labMaxColors.Get()) },
										32, 255, 1,
										s.labMaxColors.Get,
										func(v float64) {
											s.labMaxColors.Set(v)
											if s.customColorsStore != nil {
												_ = s.customColorsStore.Set(int(v))
											}
										},
									),
									s.sliderControl(cx,
										"lab-delta-slider",
										func() string { return fmt.Sprintf("帧间差分 %.0f", s.labDeltaTol.Get()) },
										0, 36, 2,
										s.labDeltaTol.Get,
										func(v float64) {
											s.labDeltaTol.Set(v)
											if s.customDeltaStore != nil {
												_ = s.customDeltaStore.Set(int(v))
											}
										},
									),
									ui.Button{
										TestID:    "recompress-one-btn",
										Text:      "从原图重压",
										Icon:      lucide.RefreshCw,
										Variant:   ui.ButtonPrimary,
										Busy:      s.busy.Get,
										BusyLabel: "压制中",
										Style:     core.Style{Width: core.Pct(100), Margin: core.Edges{Top: 4}},
										OnPress:   s.recompressSelected,
									},
									ui.Button{
										TestID:  "recompress-all-btn",
										Text:    "应用到整库",
										Variant: ui.ButtonGhost,
										Size:    ui.SizeSmall,
										Style:   core.Style{Width: core.Pct(100)},
										OnPress: func() {
											if s.confirmRecompressAll != nil {
												s.confirmRecompressAll.Set(true)
											} else {
												s.recompressEntireLibrary()
											}
										},
									},
								},
							}
						}),
					},
				}
			}),
		},
	}
}

func factColumn(cx *core.Scope, label, value string, goldHighlight bool) core.Node {
	return core.View{
		Style: core.Style{FlexGrow: 1, Gap: 2},
		Children: []core.Node{
			core.Text{
				Content:   label,
				Style:     core.Style{FontSize: 10},
				StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
			},
			core.Text{
				Content:  value,
				MaxLines: 1,
				Style:    core.Style{FontSize: 11.5, FontWeight: ui.Semibold, FontVariant: core.FontTabularNums},
				StyleFunc: func() core.Style {
					tk := tokensOf(cx)
					if goldHighlight {
						return core.Style{Color: tk.GoldText}
					}
					return core.Style{Color: tk.TextPrimary}
				},
			},
		},
	}
}

func (s *appState) labeledField(cx *core.Scope, label string, field core.Node) core.Node {
	return core.View{
		Style: core.Style{Gap: 4},
		Children: []core.Node{
			core.Text{
				Content:   label,
				Style:     core.Style{FontSize: 11, FontWeight: ui.Medium},
				StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
			},
			field,
		},
	}
}

func (s *appState) sliderControl(cx *core.Scope, testID string, labelFn func() string, minV, maxV, step float64, val func() float64, onChange func(float64)) core.Node {
	return core.View{
		Style: core.Style{Gap: 3},
		Children: []core.Node{
			core.Text{
				ContentFunc: labelFn,
				Style:       core.Style{FontSize: 11, FontWeight: ui.Medium, FontVariant: core.FontTabularNums},
				StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
			},
			ui.Slider{
				TestID:    testID,
				LabelFunc: labelFn,
				Min:       minV,
				Max:       maxV,
				Step:      step,
				Value:     val,
				OnChange:  onChange,
			},
		},
	}
}

// renderSettingsDialog houses low-frequency preferences cleanly out of the main workspace.
func (s *appState) renderSettingsDialog(cx *core.Scope) core.Node {
	hotkeyChoices := []ui.Option[string]{
		{Value: "alt+e", Label: "Alt + E"},
		{Value: "alt+s", Label: "Alt + S"},
		{Value: "ctrl+shift+e", Label: "Ctrl + Shift + E"},
		{Value: "alt+q", Label: "Alt + Q"},
	}

	return ui.Dialog{
		TestID: "settings-dialog",
		Title:  "设置",
		Open:   s.settingsOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) {
			s.settingsOpen.Set(open)
		},
		Footer: []core.Node{
			ui.Button{
				TestID:  "close-settings-btn",
				Text:    "完成",
				Variant: ui.ButtonPrimary,
				OnPress: func() { s.settingsOpen.Set(false) },
			},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 14, MinWidth: core.Pt(380)},
				Children: []core.Node{
					s.labeledField(cx, "外观", ui.Tabs[ThemeMode]{
						TestID: "settings-theme-tabs",
						Label:  "外观",
						Equal:  true,
						Size:   ui.SizeSmall,
						Options: []ui.Option[ThemeMode]{
							{Value: ThemeModeSystem, Label: "跟随系统", TestID: "theme-opt-system"},
							{Value: ThemeModeLight, Label: "浅色", TestID: "theme-opt-light"},
							{Value: ThemeModeDark, Label: "深色", TestID: "theme-opt-dark"},
						},
						Value:    s.themeMode.Get,
						OnChange: s.setThemeMode,
					}),

					s.labeledField(cx, "呼出热键", ui.Select[string]{
						TestID:    "hotkey-select",
						Label:     "呼出热键",
						Options:   hotkeyChoices,
						Value:     s.hotkey.Get,
						OnChange:  s.bindGlobalHotKey,
						Placement: core.PlaceBottom,
						Style:     core.Style{Width: core.Pct(100), AlignSelf: core.AlignStretch},
					}),

					s.labeledField(cx, "剪贴板格式", ui.Tabs[ClipboardMode]{
						TestID: "clipmode-tabs",
						Label:  "剪贴板格式",
						Equal:  true,
						Size:   ui.SizeSmall,
						Options: []ui.Option[ClipboardMode]{
							{Value: ClipboardFileCFHDROP, Label: "文件（保动图）"},
							{Value: ClipboardBitmap, Label: "位图"},
						},
						Value:    s.clipMode.Get,
						OnChange: s.setClipMode,
					}),

					core.View{
						Style:     core.Style{Padding: core.All(12), CornerRadius: 10, Gap: 10},
						StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).SubtleFill} },
						Children: []core.Node{
							s.switchRow(cx, "关闭窗口时最小化到任务栏", "close-taskbar-switch", s.isCloseToTaskbar, s.setCloseToTaskbar),
							s.switchRow(cx, "抽屉单击自动粘贴", "auto-paste-switch", s.autoPaste.Get, s.setAutoPaste),
							s.switchRow(cx, "发送后自动收起抽屉", "hide-on-send-switch", s.hideOnSend.Get, s.setHideOnSend),
							s.switchRow(cx, "网格仅显示动图首帧", "still-grid-switch", s.stillGrid.Get, s.setStillGrid),
							s.switchRow(cx, "保留原图用于重压", "keep-orig-switch", s.keepOriginal.Get, func(on bool) {
								s.keepOriginal.Set(on)
								if s.keepOrigStored != nil {
									_ = s.keepOrigStored.Set(on)
								}
							}),
							s.switchRow(cx, "开机自启", "autostart-switch", s.launchAtLogin.Get, func(on bool) {
								s.launchAtLogin.Set(on)
								desktop.SetLaunchAtLogin(s.app, on)
							}),
						},
					},

					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween},
						Children: []core.Node{
							core.Text{
								Content:   "原图缓存",
								Style:     core.Style{FontSize: 12},
								StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
							},
							ui.Button{
								TestID:  "prune-originals-btn",
								Text:    "清理",
								Size:    ui.SizeSmall,
								Variant: ui.ButtonOutline,
								OnPress: func() {
									freed := s.store.PruneOriginals()
									s.refreshFromStore()
									s.notify(fmt.Sprintf("已释放 %s 原图缓存", compress.FormatBytes(freed)), ui.ToastSuccess)
								},
							},
						},
					},
				},
			},
		},
	}
}

func (s *appState) switchRow(cx *core.Scope, label, testID string, checked func() bool, onChange func(bool)) core.Node {
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: 8},
		Children: []core.Node{
			core.Text{
				Content:   label,
				MaxLines:  1,
				Style:     core.Style{FontSize: 12, FlexGrow: 1},
				StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
			},
			ui.Switch{
				TestID:   testID,
				Label:    label,
				Size:     ui.SizeSmall,
				Checked:  checked,
				OnChange: onChange,
			},
		},
	}
}

func (s *appState) renderDeleteCategoryDialog(cx *core.Scope) core.Node {
	return ui.AlertDialog{
		TestID: "delete-cat-dialog",
		Open:   func() bool { return s.pendingDeleteCat.Get() != "" },
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open {
				s.pendingDeleteCat.Set("")
			}
		},
		TitleFunc: func() string {
			cat := s.pendingDeleteCat.Get()
			if cat == "" {
				return ""
			}
			return fmt.Sprintf("删除分组「%s」", cat)
		},
		DescriptionFunc: func() string {
			cat := s.pendingDeleteCat.Get()
			if cat == "" {
				return ""
			}
			cnt := library.CategoryCount(s.items.Get(), cat)
			return fmt.Sprintf("包含 %d 个表情，可移至默认分组或一并删除。", cnt)
		},
		Actions: []ui.AlertAction{
			{
				TestID:  "cancel-del-cat",
				Text:    "取消",
				Variant: ui.ButtonSecondary,
				Role:    core.AlertCancel,
				OnPress: func() { s.pendingDeleteCat.Set("") },
			},
			{
				TestID:  "confirm-del-cat-keep",
				Text:    "仅删分组",
				Variant: ui.ButtonPrimary,
				Default: true,
				OnPress: func() {
					s.confirmDeleteCategory(s.pendingDeleteCat.GetUntracked(), false)
				},
			},
			{
				TestID:  "confirm-del-cat-wipe",
				Text:    "连同表情删除",
				Variant: ui.ButtonDanger,
				Role:    core.AlertDestructive,
				OnPress: func() {
					s.confirmDeleteCategory(s.pendingDeleteCat.GetUntracked(), true)
				},
			},
		},
	}
}

func (s *appState) renderRecompressAllDialog(cx *core.Scope) core.Node {
	return ui.AlertDialog{
		TestID: "recompress-all-dialog",
		Open:   func() bool { return s.confirmRecompressAll != nil && s.confirmRecompressAll.Get() },
		OnOpenChange: func(open bool, _ base.Reason) {
			if !open && s.confirmRecompressAll != nil {
				s.confirmRecompressAll.Set(false)
			}
		},
		Title: "应用到整库",
		DescriptionFunc: func() string {
			return fmt.Sprintf("将当前参数应用到全部 %d 个表情？", len(s.items.Get()))
		},
		Actions: []ui.AlertAction{
			{
				TestID:  "cancel-recompress-all",
				Text:    "取消",
				Variant: ui.ButtonSecondary,
				Role:    core.AlertCancel,
				OnPress: func() {
					if s.confirmRecompressAll != nil {
						s.confirmRecompressAll.Set(false)
					}
				},
			},
			{
				TestID:  "confirm-recompress-all",
				Text:    "开始压制",
				Variant: ui.ButtonPrimary,
				Default: true,
				OnPress: func() {
					if s.confirmRecompressAll != nil {
						s.confirmRecompressAll.Set(false)
					}
					s.recompressEntireLibrary()
				},
			},
		},
	}
}
