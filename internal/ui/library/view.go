package library

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/internal/ui/icons"
	"github.com/wnanbei/kino/internal/ui/sheet"
	"github.com/wnanbei/kino/internal/ui/theme"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

// DispatchFunc runs fn on the UI thread to mutate view state and schedule a frame.
type DispatchFunc func(fn func())

type uiKey struct {
	kind string
	id   any
}

// MiniPlayerState describes active background playback shown on the library Mini Playing Bar.
type MiniPlayerState struct {
	Active  bool
	Title   string
	Playing bool
}

// View renders the curated local video library, source filters, and bottom sheets.
type View struct {
	svc      *library.Service
	thumbs   *ThumbManager
	dispatch DispatchFunc

	OnOpenVideo          func(item library.VideoItem, queue []library.VideoItem)
	OnRootBack           func()
	OnReopenPlayer       func()
	OnMiniTogglePlay     func()
	OnMiniClose          func()
	OnPreferencesChanged func(store.Preferences)
	OnSnapshot           func(library.Snapshot)

	MiniPlayer MiniPlayerState

	sources        []store.Source
	videos         []store.Video
	playback       map[string]store.PlaybackState
	prefs          store.Preferences
	selectedSource string
	sortBy         library.SortOrder
	filtered       []library.VideoItem
	filteredDirty  bool
	gridState      ui.GridState

	busy          bool
	statusMessage string

	addSourceOpen     bool
	includeSubfolders bool

	albumSheetOpen  bool
	albumLoading    bool
	albumPerm       androidmedia.PermissionStatus
	albumCandidates []library.AlbumCandidate
	albumSelected   map[string]bool

	settingsOpen bool

	pendingMu sync.Mutex
	pending   []func()
}

// NewView constructs a Library View bound to svc and an optional ThumbManager.
func NewView(svc *library.Service, thumbs *ThumbManager, dispatch DispatchFunc) *View {
	v := &View{
		svc:           svc,
		thumbs:        thumbs,
		playback:      make(map[string]store.PlaybackState),
		prefs:         store.DefaultPreferences(),
		sortBy:        library.SortNewestFirst,
		filteredDirty: true,
		albumSelected: make(map[string]bool),
	}
	if dispatch != nil {
		v.dispatch = dispatch
	} else {
		v.dispatch = func(fn func()) {
			v.pendingMu.Lock()
			v.pending = append(v.pending, fn)
			v.pendingMu.Unlock()
		}
	}
	return v
}

// SetSnapshot replaces the displayed library snapshot (useful for initial load and tests).
func (v *View) SetSnapshot(snap library.Snapshot) {
	v.sources = snap.Sources
	v.videos = snap.Videos
	if snap.Playback != nil {
		v.playback = snap.Playback
	} else {
		v.playback = make(map[string]store.PlaybackState)
	}
	v.prefs = snap.Preferences
	if v.selectedSource != "" && !v.hasSource(v.selectedSource) {
		v.selectedSource = ""
	}
	v.filteredDirty = true
	if v.OnSnapshot != nil {
		v.OnSnapshot(snap)
	}
}

// ApplyThumbResult updates in-memory video metadata/thumb path after background decoding.
func (v *View) ApplyThumbResult(uri, thumbPath string, meta androidmedia.VideoMetadata) {
	updated := false
	for i := range v.videos {
		if v.videos[i].ContentURI != uri {
			continue
		}
		if thumbPath != "" {
			v.videos[i].ThumbPath = thumbPath
			updated = true
		}
		if meta.DurationMS > 0 {
			v.videos[i].DurationMS = meta.DurationMS
			updated = true
		}
		if meta.Width > 0 {
			v.videos[i].Width = meta.Width
			updated = true
		}
		if meta.Height > 0 {
			v.videos[i].Height = meta.Height
			updated = true
		}
	}
	if updated {
		v.filteredDirty = true
	}
}

func (v *View) filteredVideos() []library.VideoItem {
	if v.filteredDirty {
		v.filtered = library.FilterAndSortVideos(v.videos, v.playback, v.selectedSource, v.sortBy)
		v.filteredDirty = false
	}
	return v.filtered
}

// LoadAsync loads the persisted snapshot from SQLite and then triggers an incremental refresh.
func (v *View) LoadAsync() {
	go func() {
		ctx := context.Background()
		snap, err := v.svc.LoadSnapshot(ctx)
		if err != nil {
			v.dispatch(func() {
				v.statusMessage = "读取媒体库失败"
			})
			return
		}
		v.dispatch(func() {
			v.SetSnapshot(snap)
		})
		if len(snap.Sources) > 0 {
			v.RefreshAsync()
		}
	}()
}

// RefreshAsync incrementally re-scans all curated sources in the background.
func (v *View) RefreshAsync() {
	v.dispatch(func() {
		v.busy = true
		if v.thumbs != nil {
			v.thumbs.ResetFailed()
		}
	})
	go func() {
		ctx := context.Background()
		err := v.svc.RefreshAll(ctx)
		snap, loadErr := v.svc.LoadSnapshot(ctx)
		v.dispatch(func() {
			v.busy = false
			if loadErr == nil {
				v.SetSnapshot(snap)
			}
			if err != nil {
				v.statusMessage = "刷新媒体源时出错"
			}
		})
	}()
}

// HandleBack closes any open sheet or notifies OnRootBack when at library root.
func (v *View) HandleBack() bool {
	if v.albumSheetOpen {
		v.albumSheetOpen = false
		return true
	}
	if v.addSourceOpen {
		v.addSourceOpen = false
		return true
	}
	if v.settingsOpen {
		v.settingsOpen = false
		return true
	}
	if v.OnRootBack != nil {
		v.OnRootBack()
		return true
	}
	return false
}

// View builds the LibraryView UI tree.
func (v *View) View(c *ui.Context) {
	v.drainPending()
	systemDark := c.Theme().Dark
	isDark := theme.ResolveDark(v.prefs.ThemeMode, systemDark)
	p := theme.PaletteFor(isDark)
	c.SetTheme(theme.KinoTheme(isDark))

	if c.Shortcut(0, ui.KeyBack) || c.Shortcut(0, ui.KeyEscape) {
		v.HandleBack()
	}

	top, right, bottom, left := c.SafeArea()
	filtered := v.filteredVideos()

	root := ui.Column(c).Fill().Background(p.BgApp).Padding(top, right, bottom, left)
	root.Children(func() {
		v.renderTopBar(c, p)

		if v.statusMessage != "" {
			v.renderStatusBanner(c, p)
		}

		if len(v.sources) == 0 {
			v.renderEmptyState(c, p)
		} else {
			v.renderSourcePills(c, p)
			if active := v.findSource(v.selectedSource); active != nil && active.Status == store.SourceRevoked {
				v.renderRevokedBanner(c, *active, p)
			}
			if len(filtered) == 0 {
				v.renderNoVideosState(c, p)
			} else {
				v.renderVideoGrid(c, filtered, p)
			}
		}

		if v.MiniPlayer.Active {
			v.renderMiniPlayingBar(c, p)
		}
	})

	v.renderAddSourceSheet(c, p)
	v.renderAlbumPickerSheet(c, p)
	v.renderSettingsSheet(c, p)
}

func (v *View) renderMiniPlayingBar(c *ui.Context, p theme.Palette) {
	bar := ui.Row(c).FillWidth().Margin(4, 12, 10, 12).Padding(10, 12).Radius(14).
		Background(p.BgSurface).Border(1, p.Border).AlignItems(ui.Center).Gap(10)
	bar.Children(func() {
		statusIcon := icons.Pause
		if v.MiniPlayer.Playing {
			statusIcon = icons.Play
		}
		ui.Icon(c, statusIcon).Size(16, 16).TextColor(p.Accent)
		title := v.MiniPlayer.Title
		if title == "" {
			title = "正在后台播放"
		}
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(p.TextPrimary).
			Grow(1).MaxLines(1).Ellipsis("...")

		toggleIcon := icons.Play
		toggleLabel := "播放"
		if v.MiniPlayer.Playing {
			toggleIcon = icons.Pause
			toggleLabel = "暂停"
		}
		if miniIconButton(c, toggleIcon, p.BgElevated, p.TextPrimary, toggleLabel).Clicked() {
			if v.OnMiniTogglePlay != nil {
				v.OnMiniTogglePlay()
			}
		}
		if miniIconButton(c, icons.Close, p.BgElevated, p.TextMuted, "停止").Clicked() {
			if v.OnMiniClose != nil {
				v.OnMiniClose()
			}
		}
	})
	if bar.Clicked() && v.OnReopenPlayer != nil {
		v.OnReopenPlayer()
	}
}

func miniIconButton(c *ui.Context, icon *ui.SVG, bg, fg ui.Color, label string) ui.Element {
	el := ui.ButtonBase(c).
		Size(34, 34).
		Radius(17).
		Background(bg).
		TextColor(fg).
		Label(label)
	el.Children(func() {
		ui.Icon(c, icon).Size(17, 17)
	})
	return el
}

func (v *View) renderTopBar(c *ui.Context, p theme.Palette) {
	ui.Row(c).FillWidth().Height(56).PaddingX(16).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "Kino").FontSize(22).Bold().TextColor(p.TextPrimary)
		ui.Spacer(c)

		if len(v.sources) > 0 {
			refreshLabel := "刷新"
			if v.busy {
				refreshLabel = "扫描中"
			}
			if ui.Button(c, refreshLabel).Height(34).PaddingX(12).Radius(17).
				Background(p.BgSurface).TextColor(p.TextMuted).Clicked() && !v.busy {
				v.RefreshAsync()
			}
		}

		if ui.Button(c, "+ 添加").Height(34).PaddingX(12).Radius(17).
			Background(p.BgElevated).TextColor(p.TextPrimary).Clicked() {
			v.addSourceOpen = true
		}

		if ui.Button(c, "设置").Height(34).PaddingX(12).Radius(17).
			Background(p.BgSurface).TextColor(p.TextMuted).Clicked() {
			v.settingsOpen = true
		}
	})
}

func (v *View) renderStatusBanner(c *ui.Context, p theme.Palette) {
	ui.Row(c).FillWidth().Margin(0, 16, 8, 16).Padding(10, 14).Radius(10).
		Background(p.BgElevated).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, v.statusMessage).FontSize(13).TextColor(p.TextPrimary).Grow(1)
		if ui.Button(c, "关闭").FontSize(12).Padding(4, 8).Background(p.BgSurface).TextColor(p.TextMuted).Clicked() {
			v.statusMessage = ""
		}
	})
}

func (v *View) renderEmptyState(c *ui.Context, p theme.Palette) {
	ui.Column(c).FillWidth().Grow(1).Center().Padding(32).Gap(12).Children(func() {
		ui.Text(c, "仅展示手动添加的文件夹或相册").FontSize(16).FontWeight(600).TextColor(p.TextPrimary)
		ui.Text(c, "Kino 不会自动扫描全盘视频，你的本地媒体完全由你决定。").FontSize(13).TextColor(p.TextMuted).TextAlign(ui.Center)
		ui.Box(c).Height(6)
		if ui.PrimaryButton(c, "添加文件夹或相册").Height(44).PaddingX(20).Radius(22).
			Background(p.Accent).TextColor(p.AccentText).Clicked() {
			v.addSourceOpen = true
		}
	})
}

func (v *View) renderSourcePills(c *ui.Context, p theme.Palette) {
	ui.ScrollHorizontal(c).FillWidth().Scrollbars(false).Padding(4, 16, 10, 16).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			v.renderPill(c, "全部", "", v.selectedSource == "", false, p)
			for _, src := range v.sources {
				label := src.DisplayName
				if src.Status == store.SourceRevoked {
					label += " · 失效"
				}
				v.renderPill(c, label, src.ID, v.selectedSource == src.ID, src.Status == store.SourceRevoked, p)
			}
		})
	})
}

func (v *View) renderPill(c *ui.Context, label, sourceID string, active, revoked bool, p theme.Palette) {
	bg := p.BgSurface
	fg := p.TextMuted
	if active {
		bg = p.Accent
		fg = p.AccentText
	} else if revoked {
		fg = p.Warning
	}
	if ui.Button(c.Key(uiKey{"pill", sourceID}), label).Height(32).PaddingX(14).Radius(16).
		Background(bg).TextColor(fg).FontSize(13).Clicked() {
		if v.selectedSource != sourceID {
			v.selectedSource = sourceID
			v.filteredDirty = true
		}
	}
}

func (v *View) renderRevokedBanner(c *ui.Context, src store.Source, p theme.Palette) {
	ui.Row(c).FillWidth().Margin(0, 16, 10, 16).Padding(12, 14).Radius(10).
		Background(p.BgSurface).Border(1, p.Warning).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "访问权限已失效").FontSize(13).FontWeight(600).TextColor(p.Warning)
			ui.Text(c, "请重新选择该来源以恢复访问，或将其从库中移除。").FontSize(12).TextColor(p.TextMuted)
		})
		if src.Kind == store.SourceFolder {
			if ui.Button(c, "重新授权").Height(32).PaddingX(10).Radius(8).Background(p.BgElevated).TextColor(p.TextPrimary).FontSize(12).Clicked() {
				v.startAddFolder(src.IncludeSubfolders)
			}
		} else {
			if ui.Button(c, "重新授权").Height(32).PaddingX(10).Radius(8).Background(p.BgElevated).TextColor(p.TextPrimary).FontSize(12).Clicked() {
				v.startOpenAlbumPicker()
			}
		}
		if ui.Button(c, "移除").Height(32).PaddingX(10).Radius(8).Background(p.BgElevated).TextColor(p.Danger).FontSize(12).Clicked() {
			v.removeSourceAsync(src.ID)
		}
	})
}

func (v *View) renderNoVideosState(c *ui.Context, p theme.Palette) {
	ui.Column(c).FillWidth().Grow(1).Center().Padding(24).Gap(8).Children(func() {
		ui.Text(c, "当前来源下暂无视频").FontSize(15).TextColor(p.TextPrimary)
		ui.Text(c, "你可以点击顶部「+ 添加」加入其他文件夹或相册").FontSize(13).TextColor(p.TextMuted)
	})
}

func (v *View) renderVideoGrid(c *ui.Context, items []library.VideoItem, p theme.Palette) {
	v.gridState.Key = func(i int) any { return items[i].ContentURI }
	ui.GridView(c, &v.gridState, len(items), 156, 152, func(i int) {
		item := items[i]
		card := ui.Column(c.Key(item.ContentURI)).Fill().Gap(6).Padding(4).Radius(10).Role(ui.RoleButton).Label(item.Title)
		card.Children(func() {
			thumbBox := ui.Box(c).FillWidth().Height(96).Radius(10).Clip().Background(p.BgElevated).Border(1, p.Border)
			thumbBox.Children(func() {
				var bmp *ui.Bitmap
				if v.thumbs != nil {
					bmp = v.thumbs.Get(item.ContentURI, item.ThumbPath, item.DurationMS == 0)
				}
				if bmp != nil {
					ui.Image(c, bmp).Fill().Fit(ui.Cover)
				} else {
					ui.Column(c).Fill().Center().Children(func() {
						ui.Text(c, "VIDEO").FontSize(11).TextColor(p.TextMuted)
					})
				}
				if dur := library.FormatDuration(item.DurationMS); dur != "" {
					ui.Text(c, dur).Absolute().Right(6).Bottom(6).FontSize(11).
						Padding(2, 6).Radius(4).Background(p.Scrim).TextColor(p.OnScrim)
				}
				if item.HasProgress {
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(2).Background(p.ProgressTrack)
					ui.Box(c).Absolute().Left(0).Bottom(0).Height(2).WidthPercent(item.Progress * 100).Background(p.ProgressFill)
				}
			})
			ui.Text(c, item.Title).FontSize(13).TextColor(p.TextPrimary).MaxLines(2).Ellipsis("...")
		})
		if card.Clicked() {
			if v.OnOpenVideo != nil {
				v.OnOpenVideo(item, items)
			} else {
				v.statusMessage = fmt.Sprintf("已选择：%s", item.Title)
			}
		}
	}).FillWidth().Grow(1).Padding(0, 12, 16, 12).Gap(8)
}

func (v *View) renderAddSourceSheet(c *ui.Context, p theme.Palette) {
	sheet.Show(c, &v.addSourceOpen, sheet.Options{
		HeightFraction: 0.38,
		Background:     p.BgSurface,
		Border:         p.Border,
		Grabber:        p.TextMuted.Alpha(0.35),
		Label:          "添加媒体源",
	}, func() {
		ui.Column(c).Fill().Padding(8, 16, 16, 16).Gap(10).Children(func() {
			ui.Text(c, "添加媒体源").FontSize(17).Bold().TextColor(p.TextPrimary)

			if mobile.ListRow(c, mobile.RowOptions{
				Title:    "选择本地文件夹",
				Subtitle: "通过系统文件选择器授权单个文件夹",
			}).Clicked() {
				v.addSourceOpen = false
				v.startAddFolder(v.includeSubfolders)
			}

			ui.Row(c).FillWidth().Padding(4, 16).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "包含子文件夹").FontSize(14).TextColor(p.TextMuted).Grow(1)
				mobile.Switch(c, &v.includeSubfolders)
			})

			if mobile.ListRow(c, mobile.RowOptions{
				Title:    "从系统相册挑选",
				Subtitle: "仅添加你明确勾选的相册",
			}).Clicked() {
				v.addSourceOpen = false
				v.startOpenAlbumPicker()
			}
		})
	})
}

func (v *View) renderAlbumPickerSheet(c *ui.Context, p theme.Palette) {
	sheet.Show(c, &v.albumSheetOpen, sheet.Options{
		HeightFraction: 0.72,
		Background:     p.BgSurface,
		Border:         p.Border,
		Grabber:        p.TextMuted.Alpha(0.35),
		Label:          "挑选系统相册",
	}, func() {
		ui.Column(c).Fill().Padding(8, 16, 16, 16).Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, "从系统相册挑选").FontSize(17).Bold().TextColor(p.TextPrimary).Grow(1)
				if ui.Button(c, "取消").FontSize(13).Background(p.BgElevated).TextColor(p.TextMuted).Clicked() {
					v.albumSheetOpen = false
				}
			})

			switch {
			case v.albumLoading:
				ui.Column(c).FillWidth().Grow(1).Center().Children(func() {
					ui.Text(c, "正在读取系统相册...").FontSize(14).TextColor(p.TextMuted)
				})
			case v.albumPerm == androidmedia.PermissionDenied:
				ui.Column(c).FillWidth().Grow(1).Center().Gap(10).Children(func() {
					ui.Text(c, "未获得视频访问权限").FontSize(15).TextColor(p.TextPrimary)
					ui.Text(c, "请允许访问视频后挑选相册，或改用「选择本地文件夹」（无需权限）。").FontSize(13).TextColor(p.TextMuted).TextAlign(ui.Center)
					if ui.PrimaryButton(c, "重新请求权限").Height(40).PaddingX(16).Radius(20).Background(p.Accent).TextColor(p.AccentText).Clicked() {
						v.startOpenAlbumPicker()
					}
				})
			default:
				if v.albumPerm == androidmedia.PermissionPartial {
					ui.Text(c, "当前为部分视频授权，仅展示你允许访问的相册条目。").FontSize(12).TextColor(p.Warning)
				}
				if len(v.albumCandidates) == 0 {
					ui.Column(c).FillWidth().Grow(1).Center().Children(func() {
						ui.Text(c, "未找到包含视频的系统相册").FontSize(14).TextColor(p.TextMuted)
					})
				} else {
					ui.Scroll(c).FillWidth().Grow(1).Children(func() {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							for _, cand := range v.albumCandidates {
								checked := v.albumSelected[cand.BucketID]
								mark := "○"
								if cand.AlreadyAdded {
									mark = "已添加"
								} else if checked {
									mark = "✓"
								}
								row := mobile.ListRow(c.Key(uiKey{"album", cand.BucketID}), mobile.RowOptions{
									Title:    cand.DisplayName,
									Subtitle: fmt.Sprintf("%d 个视频", cand.VideoCount),
									Trailing: func() {
										fg := p.TextMuted
										if checked {
											fg = p.Accent
										}
										ui.Text(c, mark).FontSize(14).TextColor(fg)
									},
								})
								if row.Clicked() && !cand.AlreadyAdded {
									v.albumSelected[cand.BucketID] = !checked
								}
							}
						})
					})
					count := v.selectedAlbumCount()
					btnLabel := "添加已选相册"
					if count > 0 {
						btnLabel = fmt.Sprintf("添加已选相册 (%d)", count)
					}
					if ui.PrimaryButton(c, btnLabel).FillWidth().Height(44).Radius(22).
						Background(p.Accent).TextColor(p.AccentText).Clicked() && count > 0 {
						v.commitSelectedAlbums()
					}
				}
			}
		})
	})
}

func (v *View) renderSettingsSheet(c *ui.Context, p theme.Palette) {
	sheet.Show(c, &v.settingsOpen, sheet.Options{
		HeightFraction: 0.82,
		Background:     p.BgSurface,
		Border:         p.Border,
		Grabber:        p.TextMuted.Alpha(0.35),
		Label:          "设置",
	}, func() {
		ui.Scroll(c).Fill().Padding(8, 16, 20, 16).Children(func() {
			ui.Column(c).FillWidth().Gap(16).Children(func() {
				ui.Text(c, "设置").FontSize(18).Bold().TextColor(p.TextPrimary)

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Text(c, "外观").FontSize(13).TextColor(p.TextMuted)
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						themeOptions := []struct {
							label string
							val   store.ThemeMode
						}{
							{"跟随系统", store.ThemeSystem},
							{"浅色", store.ThemeLight},
							{"深色", store.ThemeDark},
						}
						curMode := v.prefs.ThemeMode
						if curMode == "" {
							curMode = store.ThemeSystem
						}
						for _, opt := range themeOptions {
							active := curMode == opt.val
							bg := p.BgElevated
							fg := p.TextPrimary
							if active {
								bg = p.Accent
								fg = p.AccentText
							}
							if ui.Button(c.Key(uiKey{"theme", opt.val}), opt.label).Grow(1).Height(36).Radius(10).
								Background(bg).TextColor(fg).Clicked() {
								v.prefs.ThemeMode = opt.val
								v.savePreferencesAsync()
							}
						}
					})
				})

				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Text(c, "双击快进 / 回退秒数").FontSize(13).TextColor(p.TextMuted)
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						for _, sec := range []int{5, 10, 15, 30} {
							active := v.prefs.SeekStepSec == sec
							bg := p.BgElevated
							fg := p.TextPrimary
							if active {
								bg = p.Accent
								fg = p.AccentText
							}
							if ui.Button(c.Key(uiKey{"step", sec}), strconv.Itoa(sec)+"s").Grow(1).Height(36).Radius(10).
								Background(bg).TextColor(fg).Clicked() {
								v.prefs.SeekStepSec = sec
								v.savePreferencesAsync()
							}
						}
					})
				})

				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().PaddingY(6).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, "后台播放").FontSize(15).TextColor(p.TextPrimary)
							ui.Text(c, "锁屏或切出应用后继续播放音频").FontSize(12).TextColor(p.TextMuted)
						})
						sw := mobile.Switch(c, &v.prefs.BackgroundPlay)
						if sw.Changed() {
							v.savePreferencesAsync()
						}
					})

					ui.Row(c).FillWidth().PaddingY(6).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, "双击中间区域暂停/播放").FontSize(15).TextColor(p.TextPrimary)
							ui.Text(c, "关闭后仅保留左右两侧双击快进退").FontSize(12).TextColor(p.TextMuted)
						})
						sw := mobile.Switch(c, &v.prefs.CenterDoubleTapToggle)
						if sw.Changed() {
							v.savePreferencesAsync()
						}
					})
				})

				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, "已添加的媒体源").FontSize(13).TextColor(p.TextMuted)
					if len(v.sources) == 0 {
						ui.Text(c, "暂无已添加的文件夹或相册").FontSize(13).TextColor(p.TextMuted)
					} else {
						for _, src := range v.sources {
							kindLabel := "文件夹"
							if src.Kind == store.SourceAlbum {
								kindLabel = "相册"
							}
							if src.Status == store.SourceRevoked {
								kindLabel += " · 已失效"
							}
							srcID := src.ID
							mobile.ListRow(c.Key(uiKey{"src", srcID}), mobile.RowOptions{
								Title:    src.DisplayName,
								Subtitle: kindLabel,
								Trailing: func() {
									if ui.Button(c.Key(uiKey{"rm", srcID}), "移除").Height(30).PaddingX(10).Radius(8).
										Background(p.BgElevated).TextColor(p.Danger).FontSize(12).Clicked() {
										v.removeSourceAsync(srcID)
									}
								},
							})
						}
					}
				})
			})
		})
	})
}

func (v *View) startAddFolder(includeSubfolders bool) {
	v.busy = true
	go func() {
		ctx := context.Background()
		src, added, err := v.svc.AddFolder(ctx, includeSubfolders)
		snap, loadErr := v.svc.LoadSnapshot(ctx)
		v.dispatch(func() {
			v.busy = false
			if loadErr == nil {
				v.SetSnapshot(snap)
			}
			if added && src != nil {
				v.selectedSource = src.ID
				v.filteredDirty = true
			}
			if err != nil {
				v.statusMessage = "添加文件夹失败"
			}
		})
	}()
}

func (v *View) startOpenAlbumPicker() {
	v.albumSheetOpen = true
	v.albumLoading = true
	v.albumCandidates = nil
	v.albumSelected = make(map[string]bool)
	go func() {
		ctx := context.Background()
		res, err := v.svc.ListAlbums(ctx)
		v.dispatch(func() {
			v.albumLoading = false
			if err != nil {
				v.albumPerm = androidmedia.PermissionDenied
				v.statusMessage = "读取相册列表失败"
				return
			}
			v.albumPerm = res.Permission
			v.albumCandidates = res.Albums
		})
	}()
}

func (v *View) selectedAlbumCount() int {
	n := 0
	for _, cand := range v.albumCandidates {
		if !cand.AlreadyAdded && v.albumSelected[cand.BucketID] {
			n++
		}
	}
	return n
}

func (v *View) commitSelectedAlbums() {
	var chosen []library.AlbumCandidate
	for _, cand := range v.albumCandidates {
		if !cand.AlreadyAdded && v.albumSelected[cand.BucketID] {
			chosen = append(chosen, cand)
		}
	}
	if len(chosen) == 0 {
		return
	}
	v.albumSheetOpen = false
	v.busy = true
	go func() {
		ctx := context.Background()
		_, err := v.svc.AddAlbums(ctx, chosen)
		snap, loadErr := v.svc.LoadSnapshot(ctx)
		v.dispatch(func() {
			v.busy = false
			if loadErr == nil {
				v.SetSnapshot(snap)
			}
			if err != nil {
				v.statusMessage = "添加相册失败"
			}
		})
	}()
}

func (v *View) removeSourceAsync(sourceID string) {
	go func() {
		ctx := context.Background()
		err := v.svc.RemoveSource(ctx, sourceID)
		snap, loadErr := v.svc.LoadSnapshot(ctx)
		v.dispatch(func() {
			if loadErr == nil {
				v.SetSnapshot(snap)
			}
			if err != nil {
				v.statusMessage = "移除来源失败"
			}
		})
	}()
}

func (v *View) savePreferencesAsync() {
	prefs := v.prefs
	if v.OnPreferencesChanged != nil {
		v.OnPreferencesChanged(prefs)
	}
	go func() {
		_ = v.svc.SavePreferences(context.Background(), prefs)
	}()
}

func (v *View) drainPending() {
	v.pendingMu.Lock()
	fns := v.pending
	v.pending = nil
	v.pendingMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (v *View) hasSource(id string) bool {
	return v.findSource(id) != nil
}

func (v *View) findSource(id string) *store.Source {
	if id == "" {
		return nil
	}
	for i := range v.sources {
		if v.sources[i].ID == id {
			return &v.sources[i]
		}
	}
	return nil
}
