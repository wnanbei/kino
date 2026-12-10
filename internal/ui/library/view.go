package library

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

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

type similarRowKind uint8

const (
	similarRowHeader similarRowKind = iota
	similarRowVideo
)

type similarRow struct {
	kind     similarRowKind
	key      string
	groupIdx int
	videoIdx int
	isLast   bool
}

// View renders the curated local video library, source filters, and bottom sheets.
type View struct {
	svc      *library.Service
	thumbs   *ThumbManager
	dispatch DispatchFunc

	OnOpenVideo          func(item library.VideoItem, queue []library.VideoItem)
	OnRootBack           func()
	OnPreferencesChanged func(store.Preferences)
	OnSnapshot           func(library.Snapshot)

	sources        []store.Source
	videos         []store.Video
	playback       map[string]store.PlaybackState
	prefs          store.Preferences
	selectedSource string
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

	sortSheetOpen bool
	settingsOpen  bool

	similarSheetOpen   bool
	similarOpts        library.SimilarOptions
	similarGroups      []library.SimilarGroup
	similarRows        []similarRow
	similarListState   ui.ListState
	similarSelected    map[string]bool
	similarConfirmOpen bool
	similarDeleting    bool
	similarScanning    bool
	similarScanDone    int
	similarScanTotal   int
	similarScanCancel  context.CancelFunc
	similarFeedback    string
	similarProbed      map[string]bool

	pendingMu sync.Mutex
	pending   []func()
}

// NewView constructs a Library View bound to svc and an optional ThumbManager.
func NewView(svc *library.Service, thumbs *ThumbManager, dispatch DispatchFunc) *View {
	v := &View{
		svc:             svc,
		thumbs:          thumbs,
		playback:        make(map[string]store.PlaybackState),
		prefs:           store.DefaultPreferences(),
		filteredDirty:   true,
		albumSelected:   make(map[string]bool),
		similarOpts:     library.DefaultSimilarOptions(),
		similarSelected: make(map[string]bool),
		similarProbed:   make(map[string]bool),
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
	if v.similarSheetOpen {
		present := make(map[string]bool, len(v.videos))
		for _, vid := range v.videos {
			present[vid.ContentURI] = true
		}
		for uri := range v.similarSelected {
			if !present[uri] {
				delete(v.similarSelected, uri)
			}
		}
		v.recomputeSimilarGroups()
	}
	if v.OnSnapshot != nil {
		v.OnSnapshot(snap)
	}
}

// ApplyThumbResult updates in-memory video metadata/thumb path after background decoding.
func (v *View) ApplyThumbResult(uri, thumbPath string, meta androidmedia.VideoMetadata) {
	thumbUpdated := false
	metaUpdated := false
	for i := range v.videos {
		if v.videos[i].ContentURI != uri {
			continue
		}
		if thumbPath != "" && v.videos[i].ThumbPath != thumbPath {
			v.videos[i].ThumbPath = thumbPath
			thumbUpdated = true
		}
		if meta.DurationMS > 0 && v.videos[i].DurationMS != meta.DurationMS {
			v.videos[i].DurationMS = meta.DurationMS
			metaUpdated = true
		}
		if meta.Width > 0 && v.videos[i].Width != meta.Width {
			v.videos[i].Width = meta.Width
			metaUpdated = true
		}
		if meta.Height > 0 && v.videos[i].Height != meta.Height {
			v.videos[i].Height = meta.Height
			metaUpdated = true
		}
		if meta.CapturedAt > 0 && v.videos[i].CapturedAt != meta.CapturedAt {
			v.videos[i].CapturedAt = meta.CapturedAt
			metaUpdated = true
		}
	}
	if thumbUpdated {
		for gi := range v.similarGroups {
			for vi := range v.similarGroups[gi].Videos {
				if v.similarGroups[gi].Videos[vi].ContentURI == uri {
					v.similarGroups[gi].Videos[vi].ThumbPath = thumbPath
				}
			}
		}
	}
	if thumbUpdated || metaUpdated {
		v.filteredDirty = true
	}
	if metaUpdated && v.similarSheetOpen {
		v.recomputeSimilarGroups()
	}
}

func (v *View) currentSortSpec() library.SortSpec {
	field := v.prefs.SortField
	if field == "" {
		field = store.SortByModified
	}
	dir := v.prefs.SortDirection
	if dir == "" {
		dir = store.SortDesc
	}
	return library.SortSpec{
		Field:     field,
		Direction: dir,
	}
}

func (v *View) filteredVideos() []library.VideoItem {
	if v.filteredDirty {
		v.filtered = library.FilterAndSortVideos(v.videos, v.playback, v.selectedSource, v.currentSortSpec())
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
	if v.similarConfirmOpen {
		v.similarConfirmOpen = false
		return true
	}
	if v.similarSheetOpen {
		v.closeSimilarSheet()
		return true
	}
	if v.albumSheetOpen {
		v.albumSheetOpen = false
		return true
	}
	if v.addSourceOpen {
		v.addSourceOpen = false
		return true
	}
	if v.sortSheetOpen {
		v.sortSheetOpen = false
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
	})

	v.renderAddSourceSheet(c, p)
	v.renderAlbumPickerSheet(c, p)
	v.renderSortSheet(c, p)
	v.renderSettingsSheet(c, p)
	v.renderSimilarSheet(c, p)
}

func libraryIconButton(c *ui.Context, icon *ui.SVG, size, iconSize float32, bg, border, fg ui.Color, label string) ui.Element {
	el := ui.ButtonBase(c).
		Size(size, size).
		Radius(size / 2).
		Background(bg).
		TextColor(fg).
		Label(label)
	if border.A > 0 {
		el.Border(1, border)
	}
	el.Children(func() {
		ui.Icon(c, icon).Size(iconSize, iconSize)
	})
	return el
}

func (v *View) renderTopBar(c *ui.Context, p theme.Palette) {
	ui.Row(c).FillWidth().Height(56).PaddingX(16).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "Kino").FontSize(22).Bold().TextColor(p.TextPrimary)
		ui.Spacer(c)

		if len(v.sources) > 0 {
			fg := p.TextMuted
			if v.busy {
				fg = p.TextMuted.Alpha(0.4)
			}
			if libraryIconButton(c, icons.Refresh, 36, 18, p.BgSurface, p.Border, fg, "刷新").Clicked() && !v.busy {
				v.RefreshAsync()
			}
		}

		if libraryIconButton(c, icons.Plus, 36, 18, p.BgSurface, p.Border, p.TextPrimary, "添加媒体源").Clicked() {
			v.addSourceOpen = true
		}

		if libraryIconButton(c, icons.Settings, 36, 18, p.BgSurface, p.Border, p.TextMuted, "设置").Clicked() {
			v.settingsOpen = true
		}
	})
}

func (v *View) renderStatusBanner(c *ui.Context, p theme.Palette) {
	ui.Row(c).FillWidth().Margin(0, 16, 8, 16).Padding(10, 14).Radius(12).
		Background(p.BgElevated).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, v.statusMessage).FontSize(13).TextColor(p.TextPrimary).Grow(1)
		if libraryIconButton(c, icons.Close, 28, 15, p.BgSurface, p.Border, p.TextMuted, "关闭").Clicked() {
			v.statusMessage = ""
		}
	})
}

func (v *View) renderEmptyState(c *ui.Context, p theme.Palette) {
	ui.Column(c).FillWidth().Grow(1).Center().Padding(32).Gap(12).Children(func() {
		ui.Column(c).Size(56, 56).Radius(28).Background(p.BgSurface).Border(1, p.Border).Center().Children(func() {
			ui.Icon(c, icons.Film).Size(24, 24).TextColor(p.TextMuted)
		})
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
	spec := v.currentSortSpec()
	sortIcon := icons.SortDesc
	if spec.Direction == store.SortAsc {
		sortIcon = icons.SortAsc
	}
	ui.Row(c).FillWidth().Padding(2, 16, 12, 16).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Basis(0).Scrollbars(false).Children(func() {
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

		if libraryIconButton(c, icons.Similar, 32, 17, p.BgSurface, p.Border, p.TextPrimary, "相似视频").Clicked() {
			v.openSimilarSheet()
		}

		if libraryIconButton(c, sortIcon, 32, 17, p.BgSurface, p.Border, p.TextPrimary, "排序").Clicked() {
			v.sortSheetOpen = true
		}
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
	btn := ui.Button(c.Key(uiKey{"pill", sourceID}), label).Height(32).PaddingX(14).Radius(16).
		Background(bg).TextColor(fg).FontSize(13)
	if active {
		btn.FontWeight(600)
	} else {
		btn.Border(1, p.Border)
	}
	if btn.Clicked() {
		if v.selectedSource != sourceID {
			v.selectedSource = sourceID
			v.filteredDirty = true
		}
	}
}

func (v *View) renderRevokedBanner(c *ui.Context, src store.Source, p theme.Palette) {
	ui.Row(c).FillWidth().Margin(0, 16, 10, 16).Padding(12, 14).Radius(12).
		Background(p.BgSurface).Border(1, p.Warning).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "访问权限已失效").FontSize(13).FontWeight(600).TextColor(p.Warning)
			ui.Text(c, "请重新授权该来源或将其从库中移除。").FontSize(12).TextColor(p.TextMuted)
		})
		if src.Kind == store.SourceFolder {
			if libraryIconButton(c, icons.Refresh, 32, 16, p.BgElevated, p.Border, p.TextPrimary, "重新授权").Clicked() {
				v.startAddFolder(src.IncludeSubfolders)
			}
		} else {
			if libraryIconButton(c, icons.Refresh, 32, 16, p.BgElevated, p.Border, p.TextPrimary, "重新授权").Clicked() {
				v.startOpenAlbumPicker()
			}
		}
		if libraryIconButton(c, icons.Trash, 32, 16, p.BgElevated, p.Border, p.Danger, "移除").Clicked() {
			v.removeSourceAsync(src.ID)
		}
	})
}

func (v *View) renderNoVideosState(c *ui.Context, p theme.Palette) {
	ui.Column(c).FillWidth().Grow(1).Center().Padding(24).Gap(10).Children(func() {
		ui.Column(c).Size(56, 56).Radius(28).Background(p.BgSurface).Border(1, p.Border).Center().Children(func() {
			ui.Icon(c, icons.Film).Size(24, 24).TextColor(p.TextMuted)
		})
		ui.Text(c, "当前来源下暂无视频").FontSize(15).FontWeight(600).TextColor(p.TextPrimary)
		ui.Text(c, "点击右上角加号图标添加其他文件夹或相册").FontSize(13).TextColor(p.TextMuted).TextAlign(ui.Center)
	})
}

func (v *View) renderVideoGrid(c *ui.Context, items []library.VideoItem, p theme.Palette) {
	v.gridState.Key = func(i int) any { return items[i].ContentURI }
	ui.GridView(c, &v.gridState, len(items), 156, 160, func(i int) {
		item := items[i]
		card := ui.Column(c.Key(item.ContentURI)).Fill().Gap(6).Padding(4).Radius(12).Role(ui.RoleButton).Label(item.Title)
		card.Children(func() {
			thumbBox := ui.Box(c).FillWidth().Height(104).Radius(12).Clip().Background(p.BgElevated).Border(1, p.Border)
			thumbBox.Children(func() {
				var bmp *ui.Bitmap
				if v.thumbs != nil {
					bmp = v.thumbs.Get(item.ContentURI, item.ThumbPath, item.DurationMS == 0 || item.CapturedAt == 0)
				}
				if bmp != nil {
					ui.Image(c, bmp).Fill().Fit(ui.Cover)
				} else {
					ui.Column(c).Fill().Center().Children(func() {
						ui.Icon(c, icons.Film).Size(24, 24).TextColor(p.TextMuted.Alpha(0.5))
					})
				}
				if dur := library.FormatDuration(item.DurationMS); dur != "" {
					ui.Text(c, dur).Absolute().Right(6).Bottom(6).FontSize(11).FontWeight(600).
						Padding(2, 6).Radius(5).Background(p.Scrim).TextColor(p.OnScrim)
				}
				if item.HasProgress {
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(3).Background(p.ProgressTrack)
					ui.Box(c).Absolute().Left(0).Bottom(0).Height(3).WidthPercent(item.Progress * 100).Background(p.ProgressFill)
				}
			})
			ui.Text(c, item.Title).FontSize(13).FontWeight(500).TextColor(p.TextPrimary).MaxLines(2).Ellipsis("...")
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
				Leading: func() {
					ui.Icon(c, icons.Folder).Size(20, 20).TextColor(p.TextPrimary)
				},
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
				Leading: func() {
					ui.Icon(c, icons.Film).Size(20, 20).TextColor(p.TextPrimary)
				},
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
				if libraryIconButton(c, icons.Close, 32, 16, p.BgElevated, p.Border, p.TextMuted, "取消").Clicked() {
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
								row := mobile.ListRow(c.Key(uiKey{"album", cand.BucketID}), mobile.RowOptions{
									Title:    cand.DisplayName,
									Subtitle: fmt.Sprintf("%d 个视频", cand.VideoCount),
									Trailing: func() {
										if cand.AlreadyAdded {
											ui.Text(c, "已添加").FontSize(12).TextColor(p.TextMuted)
										} else if checked {
											ui.Icon(c, icons.Check).Size(18, 18).TextColor(p.Accent)
										}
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

func (v *View) renderSortSheet(c *ui.Context, p theme.Palette) {
	sheet.Show(c, &v.sortSheetOpen, sheet.Options{
		HeightFraction: 0.62,
		Background:     p.BgSurface,
		Border:         p.Border,
		Grabber:        p.TextMuted.Alpha(0.35),
		Label:          "排序方式",
	}, func() {
		spec := v.currentSortSpec()
		ui.Scroll(c).Fill().Padding(8, 16, 20, 16).Children(func() {
			ui.Column(c).FillWidth().Gap(12).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, "排序方式").FontSize(17).Bold().TextColor(p.TextPrimary).Grow(1)
					if libraryIconButton(c, icons.Close, 32, 16, p.BgElevated, p.Border, p.TextMuted, "关闭排序").Clicked() {
						v.sortSheetOpen = false
					}
				})

				ui.Row(c).FillWidth().Gap(8).Children(func() {
					dirOptions := []struct {
						dir   store.SortDirection
						label string
						icon  *ui.SVG
					}{
						{store.SortAsc, "正序", icons.ArrowUp},
						{store.SortDesc, "倒序", icons.ArrowDown},
					}
					for _, opt := range dirOptions {
						active := spec.Direction == opt.dir
						bg := p.BgElevated
						fg := p.TextPrimary
						if active {
							bg = p.Accent
							fg = p.AccentText
						}
						btn := ui.ButtonBase(c.Key(uiKey{"sortdir", opt.dir})).
							Grow(1).Height(38).Radius(10).
							Background(bg).TextColor(fg).Label(opt.label)
						if !active {
							btn.Border(1, p.Border)
						}
						btn.Children(func() {
							ui.Row(c).Fill().Center().Gap(6).Children(func() {
								ui.Icon(c, opt.icon).Size(16, 16)
								ui.Text(c, opt.label).FontSize(14).FontWeight(600).TextColor(fg)
							})
						})
						if btn.Clicked() && spec.Direction != opt.dir {
							v.prefs.SortField = spec.Field
							v.prefs.SortDirection = opt.dir
							v.filteredDirty = true
							v.savePreferencesAsync()
						}
					}
				})

				fields := []struct {
					field store.SortField
					title string
					icon  *ui.SVG
				}{
					{store.SortByModified, "修改时间", icons.Clock},
					{store.SortByCaptured, "拍摄时间", icons.Camera},
					{store.SortByTitle, "文件名称", icons.TextLines},
					{store.SortByDuration, "视频时长", icons.Film},
					{store.SortBySize, "文件大小", icons.HardDrive},
				}
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for _, item := range fields {
						active := spec.Field == item.field
						iconColor := p.TextMuted
						if active {
							iconColor = p.Accent
						}
						f := item.field
						row := mobile.ListRow(c.Key(uiKey{"sortfield", f}), mobile.RowOptions{
							Title: item.title,
							Leading: func() {
								ui.Icon(c, item.icon).Size(18, 18).TextColor(iconColor)
							},
							Trailing: func() {
								if active {
									ui.Icon(c, icons.Check).Size(18, 18).TextColor(p.Accent)
								}
							},
						})
						if row.Clicked() && spec.Field != f {
							v.prefs.SortField = f
							v.prefs.SortDirection = spec.Direction
							v.filteredDirty = true
							v.savePreferencesAsync()
						}
					}
				})
			})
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
							srcIcon := icons.Folder
							if src.Kind == store.SourceAlbum {
								kindLabel = "相册"
								srcIcon = icons.Film
							}
							if src.Status == store.SourceRevoked {
								kindLabel += " · 已失效"
							}
							srcID := src.ID
							mobile.ListRow(c.Key(uiKey{"src", srcID}), mobile.RowOptions{
								Title:    src.DisplayName,
								Subtitle: kindLabel,
								Leading: func() {
									ui.Icon(c, srcIcon).Size(18, 18).TextColor(p.TextMuted)
								},
								Trailing: func() {
									if libraryIconButton(c.Key(uiKey{"rm", srcID}), icons.Trash, 32, 16, p.BgElevated, p.Border, p.Danger, "移除").Clicked() {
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

func (v *View) videosInCurrentScope() []store.Video {
	if v.selectedSource == "" {
		return append([]store.Video(nil), v.videos...)
	}
	out := make([]store.Video, 0)
	for _, vid := range v.videos {
		if vid.SourceID == v.selectedSource {
			out = append(out, vid)
		}
	}
	return out
}

func (v *View) sourceName(sourceID string) string {
	if s := v.findSource(sourceID); s != nil && s.DisplayName != "" {
		return s.DisplayName
	}
	return "本地视频"
}

func (v *View) recomputeSimilarGroups() {
	v.similarGroups = library.FindSimilarVideos(v.videosInCurrentScope(), v.similarOpts)
	rows := make([]similarRow, 0, len(v.similarGroups)*3)
	for gi, g := range v.similarGroups {
		rows = append(rows, similarRow{
			kind:     similarRowHeader,
			key:      "h:" + g.ID,
			groupIdx: gi,
		})
		for vi, vid := range g.Videos {
			rows = append(rows, similarRow{
				kind:     similarRowVideo,
				key:      "v:" + g.ID + ":" + vid.ContentURI,
				groupIdx: gi,
				videoIdx: vi,
				isLast:   vi == len(g.Videos)-1,
			})
		}
	}
	v.similarRows = rows
}

func (v *View) openSimilarSheet() {
	if v.similarScanCancel != nil {
		v.similarScanCancel()
		v.similarScanCancel = nil
	}
	v.similarSheetOpen = true
	v.similarConfirmOpen = false
	v.similarFeedback = ""
	v.similarListState = ui.ListState{}
	if v.similarSelected == nil {
		v.similarSelected = make(map[string]bool)
	}
	clear(v.similarSelected)
	v.recomputeSimilarGroups()

	scopeVideos := v.videosInCurrentScope()
	skip := make(map[string]bool, len(v.similarProbed))
	for k, val := range v.similarProbed {
		if val {
			skip[k] = true
		}
	}
	needCount := 0
	for _, vid := range scopeVideos {
		if !skip[vid.ContentURI] && (vid.DurationMS == 0 || vid.CapturedAt == 0) {
			needCount++
		}
	}
	if needCount == 0 {
		v.similarScanning = false
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	v.similarScanCancel = cancel
	v.similarScanning = true
	v.similarScanDone = 0
	v.similarScanTotal = needCount

	go func() {
		probed, updated := v.svc.BackfillMetadata(ctx, scopeVideos, skip, func(done, total int) {
			v.dispatch(func() {
				v.similarScanDone = done
				v.similarScanTotal = total
			})
		})
		var snap library.Snapshot
		var loadErr error
		if updated > 0 && ctx.Err() == nil {
			snap, loadErr = v.svc.LoadSnapshot(context.Background())
		}
		v.dispatch(func() {
			for _, uri := range probed {
				v.similarProbed[uri] = true
			}
			v.similarScanning = false
			if v.similarScanCancel != nil {
				v.similarScanCancel = nil
			}
			if updated > 0 && loadErr == nil {
				v.SetSnapshot(snap)
			} else if v.similarSheetOpen {
				v.recomputeSimilarGroups()
			}
		})
	}()
}

func (v *View) closeSimilarSheet() {
	v.similarSheetOpen = false
	v.similarConfirmOpen = false
	if v.similarScanCancel != nil {
		v.similarScanCancel()
		v.similarScanCancel = nil
	}
	v.similarScanning = false
}

func (v *View) similarSelectionStats() (count int, totalBytes int64) {
	if len(v.similarSelected) == 0 {
		return 0, 0
	}
	byURI := make(map[string]store.Video, len(v.videos))
	for _, vid := range v.videos {
		byURI[vid.ContentURI] = vid
	}
	for uri, sel := range v.similarSelected {
		if !sel {
			continue
		}
		if vid, ok := byURI[uri]; ok {
			count++
			if vid.SizeBytes > 0 {
				totalBytes += vid.SizeBytes
			}
		}
	}
	return count, totalBytes
}

func (v *View) selectAllSimilarDuplicates() {
	clear(v.similarSelected)
	for _, g := range v.similarGroups {
		if len(g.Videos) <= 1 {
			continue
		}
		for _, vid := range g.Videos[1:] {
			v.similarSelected[vid.ContentURI] = true
		}
	}
}

func (v *View) deleteSelectedSimilarAsync() {
	byURI := make(map[string]store.Video, len(v.videos))
	for _, vid := range v.videos {
		byURI[vid.ContentURI] = vid
	}
	var selected []store.Video
	for uri, sel := range v.similarSelected {
		if !sel {
			continue
		}
		if vid, ok := byURI[uri]; ok {
			selected = append(selected, vid)
		}
	}
	if len(selected) == 0 {
		v.similarConfirmOpen = false
		return
	}

	v.similarDeleting = true
	go func() {
		ctx := context.Background()
		res, err := v.svc.DeleteVideos(ctx, selected)
		snap, loadErr := v.svc.LoadSnapshot(ctx)

		var freed int64
		deletedSet := make(map[string]bool, len(res.DeletedURIs))
		for _, uri := range res.DeletedURIs {
			deletedSet[uri] = true
			if vid, ok := byURI[uri]; ok && vid.SizeBytes > 0 {
				freed += vid.SizeBytes
			}
		}

		v.dispatch(func() {
			v.similarDeleting = false
			v.similarConfirmOpen = false
			for uri := range deletedSet {
				delete(v.similarSelected, uri)
			}
			if loadErr == nil {
				v.SetSnapshot(snap)
			} else if v.similarSheetOpen {
				v.recomputeSimilarGroups()
			}
			switch {
			case err != nil:
				v.similarFeedback = "删除失败，请检查文件权限"
			case len(res.DeletedURIs) > 0 && res.FailedCount > 0:
				v.similarFeedback = fmt.Sprintf("已删除 %d 个视频（释放 %s），另有 %d 个未能删除", len(res.DeletedURIs), library.FormatSize(freed), res.FailedCount)
			case len(res.DeletedURIs) > 0:
				v.similarFeedback = fmt.Sprintf("已删除 %d 个视频，释放 %s", len(res.DeletedURIs), library.FormatSize(freed))
			case res.Cancelled:
				v.similarFeedback = "已取消删除"
			case res.WritePermissionRequired:
				v.similarFeedback = "缺少文件夹写入权限，请在设置中重新授权该文件夹"
			default:
				v.similarFeedback = "未删除任何视频"
			}
		})
	}()
}

func (v *View) renderSimilarSheet(c *ui.Context, p theme.Palette) {
	if !v.similarSheetOpen && v.similarScanCancel != nil {
		v.similarScanCancel()
		v.similarScanCancel = nil
		v.similarScanning = false
	}

	sheet.Show(c, &v.similarSheetOpen, sheet.Options{
		HeightFraction: 0.88,
		Background:     p.BgSurface,
		Border:         p.Border,
		Grabber:        p.TextMuted.Alpha(0.35),
		Label:          "相似视频筛选",
	}, func() {
		scopeVideos := v.videosInCurrentScope()
		scopeLabel := fmt.Sprintf("全部来源 · %d 个视频", len(scopeVideos))
		if v.selectedSource != "" {
			scopeLabel = fmt.Sprintf("%s · %d 个视频", v.sourceName(v.selectedSource), len(scopeVideos))
		}

		ui.Column(c).Fill().Padding(8, 16, 16, 16).Gap(10).Children(func() {
			// Header
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, "相似视频筛选").FontSize(17).Bold().TextColor(p.TextPrimary)
					ui.Text(c, scopeLabel).FontSize(12).TextColor(p.TextMuted)
				})
				if libraryIconButton(c, icons.Close, 32, 16, p.BgElevated, p.Border, p.TextMuted, "关闭相似视频").Clicked() {
					v.closeSimilarSheet()
				}
			})

			// Filter criteria chips
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				v.renderSimilarCriterionChip(c, "拍摄时间", &v.similarOpts.UseCapturedAt, p)
				v.renderSimilarCriterionChip(c, "视频时长", &v.similarOpts.UseDuration, p)
				v.renderSimilarCriterionChip(c, "文件大小", &v.similarOpts.UseSize, p)
			})
			ui.Text(c, "需同时满足已选条件，取消部分条件可扩宽筛选范围").FontSize(11).TextColor(p.TextMuted)

			if v.similarScanning {
				ui.Text(c, fmt.Sprintf("正在补全视频元数据 (%d/%d)...", v.similarScanDone, v.similarScanTotal)).
					FontSize(12).TextColor(p.TextMuted)
			}

			if v.similarFeedback != "" {
				ui.Row(c).FillWidth().Padding(8, 12).Radius(10).Background(p.BgElevated).Border(1, p.Border).
					AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, v.similarFeedback).FontSize(12).TextColor(p.TextPrimary).Grow(1)
					if libraryIconButton(c.Key(uiKey{"sim-fb-close", 0}), icons.Close, 24, 13, p.BgSurface, p.Border, p.TextMuted, "关闭提示").Clicked() {
						v.similarFeedback = ""
					}
				})
			}

			if len(v.similarGroups) == 0 {
				ui.Column(c).FillWidth().Grow(1).Center().Padding(24).Gap(10).Children(func() {
					ui.Column(c).Size(52, 52).Radius(26).Background(p.BgElevated).Border(1, p.Border).Center().Children(func() {
						ui.Icon(c, icons.Similar).Size(22, 22).TextColor(p.TextMuted)
					})
					ui.Text(c, "未发现相似视频").FontSize(15).FontWeight(600).TextColor(p.TextPrimary)
					ui.Text(c, "当前需同时满足已选条件，可点击取消上方部分条件以扩宽筛选范围。").
						FontSize(12).TextColor(p.TextMuted).TextAlign(ui.Center)
				})
				return
			}

			totalGroupVideos := 0
			for _, g := range v.similarGroups {
				totalGroupVideos += len(g.Videos)
			}
			selCount, selBytes := v.similarSelectionStats()

			// Summary + quick select duplicates
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, fmt.Sprintf("发现 %d 组共 %d 个疑似相似视频", len(v.similarGroups), totalGroupVideos)).
					FontSize(12).TextColor(p.TextMuted).Grow(1)
				quickLabel := "勾选重复项"
				if selCount > 0 {
					quickLabel = "取消全选"
				}
				if ui.Button(c.Key(uiKey{"sim-quick", selCount > 0}), quickLabel).Height(28).PaddingX(10).Radius(14).
					Background(p.BgElevated).Border(1, p.Border).TextColor(p.TextPrimary).FontSize(12).Clicked() {
					v.similarConfirmOpen = false
					if selCount > 0 {
						clear(v.similarSelected)
					} else {
						v.selectAllSimilarDuplicates()
					}
				}
			})

			// Virtualized scrollable groups list
			v.similarListState.Key = func(i int) any { return v.similarRows[i].key }
			ui.List(c, &v.similarListState, len(v.similarRows), func(i int) {
				row := v.similarRows[i]
				if row.kind == similarRowHeader {
					v.renderSimilarGroupHeaderRow(c, v.similarGroups[row.groupIdx], p)
				} else {
					v.renderSimilarVideoRow(c, v.similarGroups[row.groupIdx], row.videoIdx, row.isLast, p)
				}
			}).FillWidth().Grow(1).Basis(0)

			// Sticky bottom action bar
			if v.similarConfirmOpen {
				ui.Column(c).FillWidth().Padding(12).Radius(12).Background(p.BgElevated).Border(1, p.Danger).Gap(10).Children(func() {
					ui.Text(c, fmt.Sprintf("确认永久删除已选的 %d 个视频（约 %s）？此操作不可撤销。", selCount, library.FormatSize(selBytes))).
						FontSize(13).FontWeight(500).TextColor(p.TextPrimary)
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						if ui.Button(c.Key(uiKey{"sim-cancel", 0}), "取消").Grow(1).Height(38).Radius(19).
							Background(p.BgSurface).Border(1, p.Border).TextColor(p.TextPrimary).FontSize(13).
							Disabled(v.similarDeleting).Clicked() && !v.similarDeleting {
							v.similarConfirmOpen = false
						}
						delLabel := "确认删除"
						if v.similarDeleting {
							delLabel = "正在删除..."
						}
						if ui.Button(c.Key(uiKey{"sim-confirm", 0}), delLabel).Grow(1).Height(38).Radius(19).
							Background(p.Danger).TextColor(ui.Hex("#FFFFFF")).FontSize(13).FontWeight(600).
							Disabled(v.similarDeleting).Clicked() && !v.similarDeleting {
							v.deleteSelectedSimilarAsync()
						}
					})
				})
			} else {
				summary := "请勾选要删除的视频"
				if selCount > 0 {
					summary = fmt.Sprintf("已选 %d 个 · 可释放 %s", selCount, library.FormatSize(selBytes))
				}
				ui.Row(c).FillWidth().PaddingTop(4).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Text(c, summary).FontSize(13).TextColor(p.TextMuted).Grow(1)
					btnBg := p.BgElevated
					btnFg := p.TextMuted
					if selCount > 0 {
						btnBg = p.Danger
						btnFg = ui.Hex("#FFFFFF")
					}
					if ui.Button(c.Key(uiKey{"sim-del-btn", selCount}), fmt.Sprintf("删除已选 (%d)", selCount)).
						Height(40).PaddingX(16).Radius(20).
						Background(btnBg).TextColor(btnFg).FontSize(13).FontWeight(600).
						Disabled(selCount == 0 || v.similarDeleting).Clicked() && selCount > 0 && !v.similarDeleting {
						v.similarConfirmOpen = true
					}
				})
			}
		})
	})
}

func (v *View) renderSimilarCriterionChip(c *ui.Context, label string, field *bool, p theme.Palette) {
	active := *field
	bg := p.BgElevated
	fg := p.TextMuted
	if active {
		bg = p.Accent
		fg = p.AccentText
	}
	btn := ui.Button(c.Key(uiKey{"sim-opt", label}), label).Height(30).PaddingX(12).Radius(15).
		Background(bg).TextColor(fg).FontSize(12)
	if active {
		btn.FontWeight(600)
	} else {
		btn.Border(1, p.Border)
	}
	if btn.Clicked() {
		next := !active
		if !next {
			enabledCount := 0
			if v.similarOpts.UseCapturedAt {
				enabledCount++
			}
			if v.similarOpts.UseDuration {
				enabledCount++
			}
			if v.similarOpts.UseSize {
				enabledCount++
			}
			if enabledCount <= 1 {
				v.similarFeedback = "至少保留一项筛选条件"
				return
			}
		}
		*field = next
		v.similarConfirmOpen = false
		v.similarFeedback = ""
		v.similarListState = ui.ListState{}
		v.recomputeSimilarGroups()
	}
}

func (v *View) renderSimilarGroupHeaderRow(c *ui.Context, group library.SimilarGroup, p theme.Palette) {
	confLabel := "可能相似"
	confBg := p.BgSurface
	confFg := p.Warning
	if group.Confidence == library.MatchHigh {
		confLabel = "高度疑似"
		confBg = p.Accent
		confFg = p.AccentText
	}

	ui.Row(c).FillWidth().Padding(10, 10, 6, 10).Radius(14, 14, 0, 0).
		Background(p.BgElevated).AlignItems(ui.Center).Gap(6).Children(func() {
		ui.Text(c, confLabel).FontSize(11).FontWeight(600).Padding(2, 7).Radius(6).
			Background(confBg).TextColor(confFg)
		ui.Text(c, group.Reason).FontSize(12).TextColor(p.TextPrimary).MaxLines(1).Ellipsis("...").Grow(1)
		ui.Text(c, fmt.Sprintf("%d 个", len(group.Videos))).FontSize(11).TextColor(p.TextMuted)
	})
}

func (v *View) renderSimilarVideoRow(c *ui.Context, group library.SimilarGroup, idx int, isLast bool, p theme.Palette) {
	vid := group.Videos[idx]
	checked := v.similarSelected[vid.ContentURI]
	uri := vid.ContentURI
	title := vid.Title

	outer := ui.Box(c).FillWidth().Background(p.BgElevated)
	if isLast {
		outer.Padding(0, 10, 10, 10).Radius(0, 0, 14, 14).Margin(0, 0, 10, 0)
	} else {
		outer.Padding(0, 10, 6, 10)
	}

	outer.Children(func() {
		ui.Row(c).FillWidth().Padding(6).Radius(10).
			Background(p.BgSurface).Border(1, p.Border).AlignItems(ui.Center).Gap(8).Children(func() {
			// Selection checkbox
			chkBg := p.BgElevated
			chkBorder := p.Border
			if checked {
				chkBg = p.Danger
				chkBorder = p.Danger
			}
			chk := ui.ButtonBase(c.Key(uiKey{"sim-chk", uri})).Size(26, 26).Radius(7).
				Background(chkBg).Border(1, chkBorder).Label(fmt.Sprintf("勾选 %s", title))
			chk.Children(func() {
				if checked {
					ui.Icon(c, icons.Check).Size(15, 15).TextColor(ui.Hex("#FFFFFF"))
				}
			})
			if chk.Clicked() {
				v.similarSelected[uri] = !checked
				v.similarConfirmOpen = false
			}

			// Thumbnail preview box (stack layout so absolute duration badge overlays cleanly)
			thumbBox := ui.Box(c.Key(uiKey{"sim-play", uri})).Size(72, 46).Radius(8).Clip().
				Background(p.BgElevated).Border(1, p.Border).Role(ui.RoleButton).Label(fmt.Sprintf("预览 %s", title))
			thumbBox.Children(func() {
				var bmp *ui.Bitmap
				if v.thumbs != nil {
					bmp = v.thumbs.Get(uri, vid.ThumbPath, false)
				}
				if bmp != nil {
					ui.Image(c, bmp).Fill().Fit(ui.Cover)
				} else {
					ui.Column(c).Fill().Center().Children(func() {
						ui.Icon(c, icons.Play).Size(16, 16).TextColor(p.TextMuted)
					})
				}
				if dur := library.FormatDuration(vid.DurationMS); dur != "" {
					ui.Text(c, dur).Absolute().Right(3).Bottom(3).FontSize(10).FontWeight(600).
						Padding(1, 4).Radius(4).Background(p.Scrim).TextColor(p.OnScrim)
				}
			})
			if thumbBox.Clicked() && v.OnOpenVideo != nil {
				groupItems := make([]library.VideoItem, len(group.Videos))
				for i, gv := range group.Videos {
					groupItems[i] = library.VideoItem{Video: gv}
				}
				v.OnOpenVideo(groupItems[idx], groupItems)
			}

			// Metadata
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(p.TextPrimary).
						MaxLines(1).Ellipsis("...").Grow(1)
					if idx == 0 {
						ui.Text(c, "建议保留").FontSize(10).FontWeight(600).Padding(1, 5).Radius(4).
							Background(p.BgElevated).TextColor(p.Accent)
					}
				})

				metaLine := library.FormatSize(vid.SizeBytes)
				if dur := library.FormatDuration(vid.DurationMS); dur != "" {
					metaLine = dur + " · " + metaLine
				}
				if vid.Width > 0 && vid.Height > 0 {
					metaLine += fmt.Sprintf(" · %dx%d", vid.Width, vid.Height)
				}
				ui.Text(c, metaLine).FontSize(11).TextColor(p.TextMuted).MaxLines(1).Ellipsis("...")

				capStr := "无拍摄时间"
				if vid.CapturedAt > 0 {
					capStr = time.UnixMilli(vid.CapturedAt).Format("2006-01-02 15:04:05")
				}
				ui.Text(c, v.sourceName(vid.SourceID)+" · "+capStr).FontSize(11).TextColor(p.TextMuted).MaxLines(1).Ellipsis("...")
			})
		})
	})
}
