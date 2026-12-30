package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"emojidelivery/pkg/compress"
	"emojidelivery/pkg/imimport"
	"emojidelivery/pkg/library"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// discoverIMSources is swappable in tests to avoid scanning the host machine's real IM accounts.
var discoverIMSources = imimport.DiscoverSources

// openIMImportDialog opens the QQ / WeChat sticker importer modal and triggers an async local account scan.
func (s *appState) openIMImportDialog() {
	s.imImportOpen.Set(true)
	s.rescanIMSources()
}

// rescanIMSources probes Windows WeChat (3.x & 4.x) and QQ (NTQQ & Classic) directories off the UI thread.
func (s *appState) rescanIMSources() {
	if s.imScanning.GetUntracked() {
		return
	}
	s.imScanning.Set(true)
	s.imNote.Set("正在扫描...")

	var extras []string
	if saved := strings.TrimSpace(s.imCustomRootStored.GetUntracked()); saved != "" {
		extras = append(extras, saved)
	}
	extras = append(extras, s.imExtraRoots...)

	go func() {
		discovered := discoverIMSources(extras...)
		// Also preserve any custom raw folder directly picked by the user that isn't a parent WeChat/Tencent root.
		for _, customDir := range extras {
			alreadyCovered := false
			lowCustom := strings.ToLower(filepath.Clean(customDir))
			for _, d := range discovered {
				lowPath := strings.ToLower(filepath.Clean(d.Path))
				if lowPath == lowCustom || strings.HasPrefix(lowPath, lowCustom+string(filepath.Separator)) {
					alreadyCovered = true
					break
				}
			}
			if !alreadyCovered {
				if cnt := imimport.QuickCountCandidates(customDir, 2500); cnt > 0 {
					discovered = append(discovered, imimport.Source{
						ID:                "custom:" + lowCustom,
						App:               imimport.AppCustom,
						Account:           filepath.Base(customDir),
						KindLabel:         "自选表情目录",
						Path:              filepath.Clean(customDir),
						SuggestedCategory: "导入表情",
						ApproxCount:       cnt,
						DefaultSelected:   true,
					})
				}
			}
		}

		s.app.Post(func() {
			s.imScanning.Set(false)
			prevSel := s.imSelected.GetUntracked()
			nextSel := make(map[string]bool, len(discovered))
			for _, src := range discovered {
				if val, existed := prevSel[src.ID]; existed {
					nextSel[src.ID] = val
				} else {
					nextSel[src.ID] = src.DefaultSelected
				}
			}
			s.imSources.Set(discovered)
			s.imSelected.Set(nextSel)
			if len(discovered) == 0 {
				s.imNote.Set("未检测到默认目录，可手动选择目录")
			} else {
				s.imNote.Set(fmt.Sprintf("发现 %d 个目录", len(discovered)))
			}
		})
	}()
}

// addCustomIMRoot registers an explicit folder (either WeChat Files / xwechat_files / Tencent Files or any direct sticker folder)
// and refreshes the discovered source list immediately.
func (s *appState) addCustomIMRoot(dirPath string) {
	dirPath = strings.TrimSpace(dirPath)
	if dirPath == "" {
		return
	}
	clean := filepath.Clean(dirPath)
	s.imExtraRoots = append(s.imExtraRoots, clean)
	_ = s.imCustomRootStored.Set(clean)
	s.rescanIMSources()
}

func (s *appState) pickCustomIMDirectory(cx *core.Scope) {
	cx.PickDirectories(core.PickDirectoriesOptions{
		Title:  "选择 QQ / 微信或表情目录",
		Button: "扫描此目录",
	}, func(dirs []core.Directory, err error) {
		if err != nil || len(dirs) == 0 {
			return
		}
		for _, d := range dirs {
			if d.Path != "" {
				s.addCustomIMRoot(d.Path)
			}
		}
	})
}

func (s *appState) toggleIMSource(id string, checked bool) {
	cur := s.imSelected.GetUntracked()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[id] = checked
	s.imSelected.Set(next)
}

// startSelectedIMImport decodes, deduplicates, compresses, and imports stickers from all checked QQ/WeChat sources.
func (s *appState) startSelectedIMImport() {
	if s.busy.GetUntracked() || s.imScanning.GetUntracked() {
		return
	}
	sources := s.imSources.GetUntracked()
	sel := s.imSelected.GetUntracked()
	var chosen []imimport.Source
	for _, src := range sources {
		if sel[src.ID] {
			chosen = append(chosen, src)
		}
	}
	if len(chosen) == 0 {
		s.imNote.Set("请至少勾选一个目录")
		return
	}

	autoCat := s.imAutoCategory.GetUntracked()
	skipDup := s.imSkipExisting.GetUntracked()
	activeCat := s.activeCat.GetUntracked()
	opts := s.activeCompressOptions()
	keepOrig := s.keepOriginal.GetUntracked()

	s.busy.Set(true)
	s.imNote.Set("正在导入并压制...")
	s.statusBanner.Set("正在从 QQ / 微信导入表情...")

	go func() {
		var (
			datDecoded  int
			extRescued  int
			v2Encrypted int
		)

		// Stream decoded files directly into bounded parallel compression workers so peak RAM
		// stays tiny (~20 MB instead of retaining hundreds of MB of raw bytes in memory).
		res := s.store.ImportStream(opts, keepOrig, skipDup, func(emit func(library.BatchEntry)) {
			for _, src := range chosen {
				st := imimport.ScanSourceStream(src, 1200, func(c imimport.Candidate) bool {
					targetCat := c.Category
					if !autoCat {
						targetCat = activeCat
					}
					emit(library.BatchEntry{
						Raw:      c.RawBytes,
						Title:    c.Title,
						Category: targetCat,
						Tags:     c.Tags,
					})
					return true
				})
				datDecoded += st.DecodedWeChatDat
				extRescued += st.RescuedExtension
				v2Encrypted += st.SkippedEncryptedV2
			}
		})
		runtime.GC()
		debug.FreeOSMemory()

		s.app.Post(func() {
			s.busy.Set(false)
			s.refreshFromStore()

			if res.Imported > 0 {
				if autoCat && res.LastCat != "" {
					s.switchCategory(res.LastCat)
				}
				if res.LastID != "" {
					for _, it := range s.items.GetUntracked() {
						if it.ID == res.LastID {
							s.selectSticker(it, false)
							break
						}
					}
				}
			}

			var parts []string
			parts = append(parts, fmt.Sprintf("新增入库 %d 枚", res.Imported))
			if res.SkippedDup > 0 {
				parts = append(parts, fmt.Sprintf("跳过已存在 %d 枚", res.SkippedDup))
			}
			if datDecoded > 0 {
				parts = append(parts, fmt.Sprintf("解密微信 .dat %d 枚", datDecoded))
			}
			if extRescued > 0 {
				parts = append(parts, fmt.Sprintf("修复动图后缀 %d 枚", extRescued))
			}
			if res.SavedBytes > 0 {
				parts = append(parts, "瘦身省下 "+compress.FormatBytes(res.SavedBytes))
			}
			if res.Imported == 0 && v2Encrypted > 0 {
				parts = append(parts, fmt.Sprintf("跳过 %d 个微信 4.x 加密文件", v2Encrypted))
			}

			summary := strings.Join(parts, " · ")
			s.imNote.Set(summary)
			s.notify("导入完成: "+summary, ui.ToastSuccess)
			if res.Imported > 0 {
				s.imImportOpen.Set(false)
			}
		})
	}()
}

func shortDisplayPath(p string) string {
	slashed := filepath.ToSlash(filepath.Clean(p))
	parts := strings.Split(slashed, "/")
	if len(parts) <= 3 {
		return p
	}
	return ".../" + strings.Join(parts[len(parts)-3:], "/")
}

// renderIMImportDialog renders the QQ / WeChat Sticker Import dialog.
func (s *appState) renderIMImportDialog(cx *core.Scope) core.Node {
	return ui.Dialog{
		TestID: "im-import-dialog",
		Title:  "从 QQ / 微信导入",
		Open:   s.imImportOpen.Get,
		OnOpenChange: func(open bool, _ base.Reason) {
			s.imImportOpen.Set(open)
		},
		Style: core.Style{Width: core.Pt(500)},
		Footer: []core.Node{
			ui.Button{
				TestID:  "im-pick-dir-btn",
				Text:    "选择目录...",
				Icon:    lucide.FolderOpen,
				Size:    ui.SizeSmall,
				Variant: ui.ButtonOutline,
				OnPress: func() { s.pickCustomIMDirectory(cx) },
			},
			ui.Spacer{},
			ui.Button{
				TestID:  "im-cancel-btn",
				Text:    "关闭",
				Size:    ui.SizeSmall,
				Variant: ui.ButtonSecondary,
				OnPress: func() { s.imImportOpen.Set(false) },
			},
			ui.Button{
				TestID:    "im-confirm-import-btn",
				Text:      "开始导入",
				Icon:      lucide.Plus,
				Size:      ui.SizeSmall,
				Variant:   ui.ButtonPrimary,
				Busy:      s.busy.Get,
				BusyLabel: "导入中",
				Disabled: func() bool {
					if s.imScanning.Get() || s.busy.Get() {
						return true
					}
					sel := s.imSelected.Get()
					for _, src := range s.imSources.Get() {
						if sel[src.ID] {
							return false
						}
					}
					return true
				},
				OnPress: s.startSelectedIMImport,
			},
		},
		Children: []core.Node{
			core.View{
				Style: core.Style{Gap: 14, Padding: core.Edges{Top: 4}},
				Children: []core.Node{
					// Top status bar + rescan trigger
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
						Children: []core.Node{
							core.Text{
								TestID:      "im-scan-status",
								ContentFunc: s.imNote.Get,
								MaxLines:    2,
								Style:       core.Style{FontSize: 12, FlexGrow: 1, FlexShrink: core.Shrink(1)},
								StyleFunc:   func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
							},
							ui.Button{
								TestID:   "im-rescan-btn",
								Text:     "重新扫描",
								Icon:     lucide.RefreshCw,
								Size:     ui.SizeSmall,
								Variant:  ui.ButtonGhost,
								Disabled: s.imScanning.Get,
								OnPress:  s.rescanIMSources,
							},
						},
					},

					// Discovered QQ / WeChat Account List (Pale Fill cards, zero box-in-box borders)
					core.Dynamic(func(cx *core.Scope) core.Node {
						sources := s.imSources.Get()
						sel := s.imSelected.Get()

						if len(sources) == 0 {
							return core.View{
								TestID: "im-empty-hint",
								Style:  core.Style{Padding: core.Symmetric(24, 16), CornerRadius: 10, Gap: 6},
								StyleFunc: func() core.Style {
									return core.Style{Background: tokensOf(cx).SubtleFill}
								},
								Children: []core.Node{
									core.Text{
										Content:   "未找到默认 QQ / 微信目录",
										Style:     core.Style{FontSize: 12.5, FontWeight: ui.Semibold},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
									},
									core.Text{
										Content:   "可点击左下角「选择目录...」手动指定文件夹",
										Style:     core.Style{FontSize: 11.5},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextMuted} },
									},
								},
							}
						}

						rows := make([]core.Node, 0, len(sources))
						for idx, item := range sources {
							src := item
							checked := sel[src.ID]
							badgeText := string(src.App)
							rows = append(rows, core.View{
								TestID: fmt.Sprintf("im-source-row-%d", idx),
								Style: core.Style{
									Padding:      core.Symmetric(9, 11),
									CornerRadius: 9,
									Direction:    core.Row,
									AlignItems:   core.AlignCenter,
									Gap:          10,
								},
								StyleFunc: func() core.Style {
									tk := tokensOf(cx)
									if checked {
										return core.Style{Background: tk.SelectedFill}
									}
									return core.Style{Background: tk.SubtleFill}
								},
								Children: []core.Node{
									ui.Checkbox{
										TestID:  fmt.Sprintf("im-source-check-%d", idx),
										Label:   src.DisplayTitle(),
										Checked: func() bool { return s.imSelected.Get()[src.ID] },
										OnChange: func(next bool) {
											s.toggleIMSource(src.ID, next)
										},
										Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1)},
										Children: []core.Node{
											core.View{
												Style: core.Style{Gap: 2, FlexGrow: 1, FlexShrink: core.Shrink(1)},
												Children: []core.Node{
													core.View{
														Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
														Children: []core.Node{
															core.View{
																Style: core.Style{Padding: core.Symmetric(1, 6), CornerRadius: 99, FlexShrink: core.NoShrink},
																StyleFunc: func() core.Style {
																	tk := tokensOf(cx)
																	if src.App == imimport.AppWeChat {
																		return core.Style{Background: ui.Alpha(tk.Success, 0.16)}
																	}
																	return core.Style{Background: ui.Alpha(tk.BlueAccent, 0.16)}
																},
																Children: []core.Node{
																	core.Text{
																		Content: badgeText,
																		Style:   core.Style{FontSize: 10.5, FontWeight: ui.Semibold},
																		StyleFunc: func() core.Style {
																			tk := tokensOf(cx)
																			if src.App == imimport.AppWeChat {
																				return core.Style{Color: tk.Success}
																			}
																			return core.Style{Color: tk.BlueAccent}
																		},
																	},
																},
															},
															core.Text{
																Content:   src.Account + " · " + src.KindLabel,
																MaxLines:  1,
																Style:     core.Style{FontSize: 12.5, FontWeight: ui.Semibold, FlexGrow: 1, FlexShrink: core.Shrink(1)},
																StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextPrimary} },
															},
														},
													},
													core.Text{
														Content:   shortDisplayPath(src.Path),
														MaxLines:  1,
														Style:     core.Style{FontSize: 10.5},
														StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).TextFaint} },
													},
												},
											},
										},
									},
									core.Text{
										Content:   fmt.Sprintf("约 %d 枚", src.ApproxCount),
										Style:     core.Style{FontSize: 11.5, FontWeight: ui.Semibold, FontVariant: core.FontTabularNums, FlexShrink: core.NoShrink},
										StyleFunc: func() core.Style { return core.Style{Color: tokensOf(cx).GoldText} },
									},
								},
							})
						}

						return core.Scroll{
							Style: core.Style{MaxHeight: core.Pt(230)},
							Children: []core.Node{
								core.View{Style: core.Style{Gap: 6}, Children: rows},
							},
						}
					}),

					core.View{
						Style:     core.Style{Padding: core.All(11), CornerRadius: 10, Gap: 9},
						StyleFunc: func() core.Style { return core.Style{Background: tokensOf(cx).SubtleFill} },
						Children: []core.Node{
							s.switchRow(cx, "按来源自动分组", "im-autocat-switch", s.imAutoCategory.Get, s.imAutoCategory.Set),
							s.switchRow(cx, "跳过已有表情", "im-skipdup-switch", s.imSkipExisting.Get, s.imSkipExisting.Set),
						},
					},
				},
			},
		},
	}
}
