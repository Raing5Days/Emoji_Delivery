package main

import (
	"strings"

	"emojidelivery/pkg/library"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

func (s *appState) currentDrawerCat() string {
	if s.drawerCat != nil {
		return s.drawerCat.Get()
	}
	return s.activeCat.Get()
}

func (s *appState) setDrawerCat(cat string) {
	if s.drawerCat != nil {
		s.drawerCat.Set(cat)
		return
	}
	s.activeCat.Set(cat)
}

func (s *appState) isDrawerVisible() bool {
	if s.drawerVisible == nil {
		return true
	}
	return s.drawerVisible.Get()
}

// renderDrawer builds the compact NoActivate floating Sticker Drawer summoned by hotkey or tray click.
// When hidden, its heavy virtualized grid unmounts completely so 0 images or GIF decoders stay resident in RAM.
func (s *appState) renderDrawer(cx *core.Scope) core.Node {
	applyGildedSurface(cx, s.themeMode.GetUntracked())
	cx.OnKey("escape", s.hideDrawer)

	drawerFiltered := core.NewMemoFunc(cx, func() []library.Sticker {
		if !s.isDrawerVisible() {
			return nil
		}
		return library.FilterSorted(s.items.Get(), s.currentDrawerCat(), "", s.currentDrawerSort())
	}, func(_, _ []library.Sticker) bool { return false })

	return core.View{
		TestID:     "drawer-root",
		OnFileDrop: s.handleDroppedURIs,
		Style: core.Style{
			FlexGrow: 1,
			Padding:  core.All(6),
		},
		Children: []core.Node{
			core.Show{
				When: s.isDrawerVisible,
				Then: func(cx *core.Scope) core.Node {
					return core.View{
						TestID: "drawer-card",
						Style: core.Style{
							FlexGrow:     1,
							BorderWidth:  1,
							CornerRadius: 12,
							Overflow:     core.Hidden,
						},
						StyleFunc: func() core.Style {
							tk := tokensOf(cx)
							return core.Style{
								Background:  tk.CanvasBg,
								BorderColor: tk.GoldRim,
								Color:       tk.TextPrimary,
								Shadows: []core.BoxShadow{
									{Offset: core.Point{Y: 4}, Blur: 14, Color: tk.CardShadow},
								},
							}
						},
						Children: []core.Node{
							// Top-lit Gilded Drag Header
							core.View{
								Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOn},
								Style: core.Style{
									Direction:  core.Row,
									AlignItems: core.AlignCenter,
									Padding:    core.Symmetric(8, 12),
									Gap:        6,
								},
								StyleFunc: func() core.Style {
									tk := tokensOf(cx)
									return core.Style{
										Background: tk.HeaderTop,
										Gradients:  []core.Gradient{core.LinearGradient(180, tk.HeaderTop, tk.HeaderBot)},
									}
								},
								Children: []core.Node{
									gildedCrestIcon(cx, 22, 6, 12),
									core.Text{
										Content:   "表情速递",
										Style:     core.Style{FontSize: 13, FontWeight: ui.Semibold},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
									},
									ui.Spacer{},
									core.View{
										TestID:  "drawer-toggle-autopaste",
										Role:    core.RoleButton,
										Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
										LabelFunc: func() string {
											if s.autoPaste.Get() {
												return "自动粘贴：已开启"
											}
											return "自动粘贴：已关闭"
										},
										OnPress: func(core.PressEvent) { s.setAutoPaste(!s.autoPaste.GetUntracked()) },
										Style: core.Style{
											Width:          core.Pt(26),
											Height:         core.Pt(26),
											CornerRadius:   7,
											BorderWidth:    1,
											AlignItems:     core.AlignCenter,
											JustifyContent: core.JustifyCenter,
											Cursor:         core.CursorPointer,
										},
										StyleFunc: func() core.Style {
											tk := tokensOf(cx)
											if s.autoPaste.Get() {
												return core.Style{
													Background:  tk.SelectedFill,
													BorderColor: tk.GoldRim,
													Hover:       &core.Style{Background: ui.Alpha(tk.GoldPrimary, 0.32)},
												}
											}
											return core.Style{
												Background:  core.Transparent,
												BorderColor: core.Transparent,
												Hover:       &core.Style{Background: tk.SubtleFill},
											}
										},
										Children: []core.Node{
											core.Icon{
												SVG:   lucide.Zap(),
												Style: core.Style{Width: core.Pt(14), Height: core.Pt(14)},
												StyleFunc: func() core.Style {
													tk := tokensOf(cx)
													if s.autoPaste.Get() {
														return core.Style{Color: tk.GoldText}
													}
													return core.Style{Color: tk.TextFaint}
												},
											},
										},
									},
									core.View{
										Desktop: core.DesktopViewProps{WindowDrag: core.WindowDragOff},
										Style:   core.Style{FlexShrink: core.NoShrink},
										Children: []core.Node{
											ui.Menu{
												TestID:    "drawer-import-btn",
												Label:     "导入表情",
												Placement: core.PlaceBottom,
												Align:     core.AlignEnd,
												Trigger: ui.Button{
													Icon:     lucide.Plus,
													Variant:  ui.ButtonGhost,
													Side:     26,
													IconSize: 15,
													Style:    core.Style{Width: core.Pt(26), Height: core.Pt(26)},
												},
												Children: []core.Node{
													ui.MenuItem{
														TestID:   "drawer-import-local-item",
														Text:     "选择本地图片 / GIF...",
														Icon:     lucide.FilePlus,
														Disabled: func() bool { return s.busy != nil && s.busy.Get() },
														OnSelect: func() { s.pickAndImportFiles(cx) },
													},
													ui.MenuItem{
														TestID:   "drawer-import-im-item",
														Text:     "从 QQ / 微信导入...",
														Icon:     lucide.FolderOpen,
														Disabled: func() bool { return s.busy != nil && s.busy.Get() },
														OnSelect: func() {
															s.openStudio()
															s.openIMImportDialog()
														},
													},
												},
											},
										},
									},
									ui.IconButton{
										TestID:  "drawer-open-studio",
										Icon:    lucide.Maximize2,
										Size:    26,
										Label:   "打开主窗口",
										OnPress: s.openStudio,
									},
									ui.IconButton{
										TestID:  "drawer-hide-btn",
										Icon:    lucide.X,
										Size:    26,
										Label:   "收起抽屉",
										OnPress: s.hideDrawer,
									},
								},
							},
							gildedTrimLine(cx),

							// Horizontal category filter pills + pinned right Sort selector
							core.View{
								Style: core.Style{
									Direction:  core.Row,
									AlignItems: core.AlignCenter,
									Gap:        6,
									Padding:    core.Edges{Top: 8, Left: 12, Right: 12},
								},
								Children: []core.Node{
									core.Scroll{
										Horizontal:    true,
										HideIndicator: true,
										Style:         core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
										Children: []core.Node{
											core.Dynamic(func(cx *core.Scope) core.Node {
												pills := []struct{ id, label string }{
													{library.CategoryAll, "全部"},
													{library.CategoryRecent, "常用"},
													{library.CategoryFav, "收藏"},
													{library.CategoryGIF, "GIF"},
												}
												for _, c := range s.categories.Get() {
													pills = append(pills, struct{ id, label string }{c, c})
												}
												cur := s.currentDrawerCat()
												nodes := make([]core.Node, 0, len(pills))
												for _, p := range pills {
													pid, plabel := p.id, p.label
													active := cur == pid
													nodes = append(nodes, drawerCategoryPill(cx, "drawer-cat-"+sanitizeID(pid), plabel, active, func() {
														s.setDrawerCat(pid)
													}))
												}
												return core.View{
													Style:    core.Style{Direction: core.Row, Gap: 6, Padding: core.Symmetric(2, 0)},
													Children: nodes,
												}
											}),
										},
									},
									core.View{
										Style:     core.Style{Width: core.Pt(1), Height: core.Pt(14), FlexShrink: core.NoShrink},
										StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
									},
									s.renderDrawerSortMenu(cx),
								},
							},

							// Virtualized 3-column sticker speed-dial grid (only visible cells + MaxCells:6 mounted)
							core.Dynamic(func(cx *core.Scope) core.Node {
								still := s.stillGrid.Get()
								return core.List{
									TestID:        "drawer-grid",
									NumColumns:    3,
									Gap:           8,
									ColumnGap:     8,
									EstimatedSize: 120,
									MaxCells:      6,
									Style:         core.Style{FlexGrow: 1, Padding: core.Symmetric(8, 12)},
									Count:         func() int { return len(drawerFiltered.Get()) },
									Key: func(i int) any {
										items := drawerFiltered.Get()
										if i < 0 || i >= len(items) {
											return i
										}
										return items[i].ID
									},
									Empty: core.View{
										Style: core.Style{Padding: core.Symmetric(64, 16), AlignItems: core.AlignCenter, Gap: 6},
										Children: []core.Node{
											core.Text{
												Content:   "暂无表情",
												Style:     core.Style{FontSize: 13, FontWeight: ui.Semibold},
												StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
											},
										},
									},
									Row: func(cx *core.Scope, row core.ListRow) core.Node {
										return s.drawerVirtualTile(cx, drawerFiltered, row, still)
									},
								}
							}),

							// Transient feedback bar shown only when an action/error occurs
							core.Show{
								When: func() bool { return s.drawerNotice != nil && s.drawerNotice.Get() != "" },
								Then: func(cx *core.Scope) core.Node {
									return core.Group{
										core.View{
											Style:     core.Style{Height: core.Pt(1), FlexShrink: core.NoShrink},
											StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).Hairline} },
										},
										core.View{
											Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Symmetric(6, 12)},
											StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).ChromeBg} },
											Children: []core.Node{
												core.Text{
													TestID:      "drawer-notice",
													MaxLines:    1,
													Style:       core.Style{FontSize: 11, FlexGrow: 1},
													StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
													ContentFunc: s.drawerNotice.Get,
												},
											},
										},
									}
								},
							},
						},
					}
				},
			},
		},
	}
}

func sortModeCompactLabel(m library.SortMode) string {
	switch library.NormalizeSortMode(m) {
	case library.SortAddedDesc:
		return "最新"
	case library.SortAddedAsc:
		return "最早"
	default:
		return "LRU"
	}
}

func sortModeFullLabel(m library.SortMode) string {
	switch library.NormalizeSortMode(m) {
	case library.SortAddedDesc:
		return "最新加入"
	case library.SortAddedAsc:
		return "最早加入"
	default:
		return "常用优先 (LRU)"
	}
}

func sortModeSVG(m library.SortMode) *core.SVG {
	switch library.NormalizeSortMode(m) {
	case library.SortAddedDesc:
		return lucide.ArrowDownWideNarrow()
	case library.SortAddedAsc:
		return lucide.ArrowUpNarrowWide()
	default:
		return lucide.Clock()
	}
}

func (s *appState) renderDrawerSortMenu(cx *core.Scope) core.Node {
	return ui.Menu{
		TestID:    "drawer-sort-menu",
		Placement: core.PlaceBottom,
		Align:     core.AlignEnd,
		LabelFunc: func() string {
			return "排序方式：" + sortModeFullLabel(s.currentDrawerSort())
		},
		Trigger: ui.Button{
			Variant: ui.ButtonGhost,
			Style:   core.Style{CornerRadius: 99, FlexShrink: core.NoShrink},
		},
		Face: core.View{
			Style: core.Style{
				Direction:    core.Row,
				AlignItems:   core.AlignCenter,
				Gap:          4,
				Padding:      core.Symmetric(4, 9),
				CornerRadius: 99,
				BorderWidth:  1,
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
						SVG:       sortModeSVG(s.currentDrawerSort()),
						Style:     core.Style{Width: core.Pt(11), Height: core.Pt(11)},
						StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
					}
				}),
				core.Text{
					ContentFunc: func() string { return sortModeCompactLabel(s.currentDrawerSort()) },
					MaxLines:    1,
					Style:       core.Style{FontSize: 11, FontWeight: ui.Semibold},
					StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
				},
				core.Icon{
					SVG:       lucide.ChevronDown(),
					Style:     core.Style{Width: core.Pt(10), Height: core.Pt(10)},
					StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
				},
			},
		},
		Children: sortMenuItems("drawer-sort", s.currentDrawerSort, s.setDrawerSort),
	}
}

func sortMenuItems(prefix string, get func() library.SortMode, set func(library.SortMode)) []core.Node {
	return []core.Node{
		ui.MenuItem{
			TestID:   prefix + "-lru",
			Text:     "常用优先 (LRU)",
			Icon:     lucide.Clock,
			Checked:  func() bool { return get() == library.SortLRU },
			OnSelect: func() { set(library.SortLRU) },
		},
		ui.MenuItem{
			TestID:   prefix + "-added-desc",
			Text:     "最新加入 (时间逆序)",
			Icon:     lucide.ArrowDownWideNarrow,
			Checked:  func() bool { return get() == library.SortAddedDesc },
			OnSelect: func() { set(library.SortAddedDesc) },
		},
		ui.MenuItem{
			TestID:   prefix + "-added-asc",
			Text:     "最早加入 (时间正序)",
			Icon:     lucide.ArrowUpNarrowWide,
			Checked:  func() bool { return get() == library.SortAddedAsc },
			OnSelect: func() { set(library.SortAddedAsc) },
		},
	}
}

func gildedCrestIcon(_ *core.Scope, boxSize, _, _ core.Points) core.Node {
	return core.SVGView{
		SVG:   brandIconSVG(),
		Style: core.Style{Width: core.Pt(boxSize), Height: core.Pt(boxSize), FlexShrink: core.NoShrink},
	}
}

func drawerCategoryPill(cx *core.Scope, testID, label string, active bool, onPress func()) core.Node {
	return core.View{
		TestID:  testID,
		Role:    core.RoleButton,
		Label:   label,
		OnPress: func(core.PressEvent) { onPress() },
		Style:   core.Style{Padding: core.Symmetric(4, 11), CornerRadius: 99, Cursor: core.CursorPointer},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			if active {
				return core.Style{Background: tk.GoldPrimary}
			}
			return core.Style{
				Background: tk.SubtleFill,
				Hover:      &core.Style{Background: tk.BlueSoftFill},
			}
		},
		Children: []core.Node{
			core.Text{
				Content: label,
				Style:   core.Style{FontSize: 11, FontWeight: ui.Medium},
				StyleFunc: func() core.Style {
					tk := tokensOf(cx)
					if active {
						return core.Style{Color: tk.OnGoldFill, FontWeight: ui.Semibold}
					}
					return core.Style{Color: tk.TextMuted}
				},
			},
		},
	}
}

func (s *appState) drawerVirtualTile(cx *core.Scope, list *core.Memo[[]library.Sticker], row core.ListRow, still bool) core.Node {
	curItem := func() (library.Sticker, bool) {
		items := list.Get()
		idx := row.Index()
		if idx < 0 || idx >= len(items) {
			return library.Sticker{}, false
		}
		return items[idx], true
	}

	// Concentric corners: Card R=10, Padding=5 -> Inner image well r=5.
	return core.View{
		TestIDFunc: func() string {
			if it, ok := curItem(); ok {
				return "drawer-tile-" + it.ID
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
		OnPress: func(core.PressEvent) {
			if it, ok := curItem(); ok {
				s.deliverSticker(cx, it, true)
			}
		},
		OnContextMenu: func(ev core.ContextMenuEvent) {
			if it, ok := curItem(); ok {
				s.showStickerContextMenu(cx, it, ev.PagePosition, true)
			}
		},
		Style: core.Style{
			Padding:      core.All(5),
			Gap:          5,
			CornerRadius: 10,
			BorderWidth:  1,
			Overflow:     core.Hidden,
			Cursor:       core.CursorPointer,
		},
		StyleFunc: func() core.Style {
			tk := tokensOf(cx)
			return core.Style{
				Background:  tk.CardTop,
				BorderColor: tk.CardBorder,
				Gradients:   []core.Gradient{core.LinearGradient(180, tk.CardTop, tk.CardBot)},
				Hover:       &core.Style{BorderColor: tk.GoldRim},
			}
		},
		Children: []core.Node{
			core.View{
				TestIDFunc: func() string {
					if it, ok := curItem(); ok {
						return "drawer-sticker-" + it.ID
					}
					return ""
				},
				Style: core.Style{
					Height:         core.Pt(86),
					CornerRadius:   5,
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
						MaxPixels:  180,
						Style:      core.Style{Width: core.Pt(100), Height: core.Pt(80)},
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
			core.Text{
				ContentFunc: func() string {
					if it, ok := curItem(); ok {
						return it.Title
					}
					return ""
				},
				MaxLines:  1,
				Style:     core.Style{FontSize: 11, FontWeight: ui.Medium, Padding: core.Symmetric(0, 2)},
				StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
			},
		},
	}
}

func sanitizeID(raw string) string {
	r := strings.Trim(raw, "_")
	r = strings.ReplaceAll(r, " ", "-")
	if r == "" {
		return "empty"
	}
	return r
}
