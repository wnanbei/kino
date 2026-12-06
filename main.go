package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/player"
	"github.com/wnanbei/kino/internal/store"
	libraryui "github.com/wnanbei/kino/internal/ui/library"
	playerui "github.com/wnanbei/kino/internal/ui/player"
	"github.com/wnanbei/kino/plugins/androidmedia"
	"github.com/wnanbei/kino/plugins/androidplayback"
)

type activeScreen int32

const (
	screenLibrary activeScreen = iota
	screenPlayer
)

type androidWindowControl struct {
	available bool
}

func (w androidWindowControl) SetOrientation(ctx context.Context, mode player.OrientationMode) error {
	if !w.available {
		return nil
	}
	return androidmedia.SetOrientation(ctx, string(mode))
}

func (w androidWindowControl) SetKeepScreenOn(ctx context.Context, on bool) error {
	if !w.available {
		return nil
	}
	return androidmedia.SetKeepScreenOn(ctx, on)
}

func (w androidWindowControl) SetImmersive(ctx context.Context, on bool) error {
	if !w.available {
		return nil
	}
	return androidmedia.SetImmersive(ctx, on)
}

func openRepository(ctx context.Context) store.Repository {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err == nil && dir != "" {
		if mkErr := os.MkdirAll(dir, 0o755); mkErr == nil {
			dbPath := filepath.Join(dir, "kino.db")
			if s, openErr := store.OpenSQLite(ctx, dbPath); openErr == nil {
				return s
			} else {
				log.Printf("kino: sqlite unavailable (%v), falling back to memory store", openErr)
			}
		}
	}
	return store.NewMemoryStore()
}

func toMyGoThemeSource(mode store.ThemeMode) mygo.ThemeSource {
	switch mode {
	case store.ThemeLight:
		return mygo.ThemeLight
	case store.ThemeDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}

func applyAppearance(mode store.ThemeMode, onPlayer bool) {
	mygo.Theme.SetSource(toMyGoThemeSource(mode))
	if onPlayer {
		mygo.SystemBars.SetStyle(mygo.BarStyleLight)
		return
	}
	switch mode {
	case store.ThemeDark:
		mygo.SystemBars.SetStyle(mygo.BarStyleLight)
	case store.ThemeLight:
		mygo.SystemBars.SetStyle(mygo.BarStyleDark)
	default:
		mygo.SystemBars.SetStyle(mygo.BarStyleAuto)
	}
}

func main() {
	var winPtr atomic.Pointer[mygo.Window]
	var screen atomic.Int32
	var initialized atomic.Bool

	var repo store.Repository
	var libView *libraryui.View
	var plyView *playerui.View
	var plyCtrl *player.Controller
	var thumbs *libraryui.ThumbManager
	var surfaceView *androidplayback.SurfaceView

	dispatch := func(fn func()) {
		if w := winPtr.Load(); w != nil {
			w.Update(fn)
			return
		}
		fn()
	}

	syncMiniPlayer := func() {
		if libView == nil || plyCtrl == nil {
			return
		}
		snap := plyCtrl.Snapshot()
		libView.MiniPlayer = libraryui.MiniPlayerState{
			Active:  snap.Active,
			Title:   snap.Item.Title,
			Playing: snap.State.Playing,
		}
	}

	mygo.App.WhenReady(func() {
		ctx := context.Background()
		repo = openRepository(ctx)
		initialPrefs, err := repo.GetPreferences(ctx)
		if err != nil {
			initialPrefs = store.DefaultPreferences()
		}
		applyAppearance(initialPrefs.ThemeMode, false)
		mygo.Theme.OnUpdated(func() {
			dispatch(func() {})
		})

		provider := library.NewAndroidProvider()
		svc := library.NewService(repo, provider)

		pbClient := androidplayback.NewClient()
		mobileAvailable := pbClient.Available()
		var backend player.Backend
		if mobileAvailable {
			backend = pbClient
		}
		winCtrl := androidWindowControl{available: mobileAvailable}

		plyCtrl = player.NewController(repo, backend, winCtrl)
		plyView = playerui.NewView(plyCtrl)

		thumbs = libraryui.NewThumbManager(svc, provider, func(uri, thumbPath string, meta androidmedia.VideoMetadata) {
			dispatch(func() {
				if libView != nil {
					libView.ApplyThumbResult(uri, thumbPath, meta)
				}
			})
		})
		libView = libraryui.NewView(svc, thumbs, dispatch)

		enterPlayer := func() {
			screen.Store(int32(screenPlayer))
			mygo.SystemBars.SetStyle(mygo.BarStyleLight)
			plyView.ResetForOpen(time.Now())
			if w := winPtr.Load(); w != nil {
				w.Invalidate()
			}
			go func() {
				_ = winCtrl.SetImmersive(context.Background(), true)
			}()
		}

		leavePlayerToLibrary := func() {
			screen.Store(int32(screenLibrary))
			applyAppearance(plyCtrl.Snapshot().Preferences.ThemeMode, false)
			syncMiniPlayer()
			if w := winPtr.Load(); w != nil {
				w.Invalidate()
			}
			go func() {
				_ = winCtrl.SetImmersive(context.Background(), false)
				_ = winCtrl.SetKeepScreenOn(context.Background(), false)
				plyCtrl.ResetOrientation(context.Background())
			}()
			libView.LoadAsync()
		}

		libView.OnSnapshot = func(snap library.Snapshot) {
			applyAppearance(snap.Preferences.ThemeMode, activeScreen(screen.Load()) == screenPlayer)
			plyCtrl.SetSources(snap.Sources)
			plyCtrl.SetPreferences(context.Background(), snap.Preferences)
			plyView.SyncPreferences(snap.Preferences.SeekStepSec, snap.Preferences.CenterDoubleTapToggle)
		}

		libView.OnPreferencesChanged = func(prefs store.Preferences) {
			applyAppearance(prefs.ThemeMode, activeScreen(screen.Load()) == screenPlayer)
			plyView.SyncPreferences(prefs.SeekStepSec, prefs.CenterDoubleTapToggle)
			go func() {
				plyCtrl.SetPreferences(context.Background(), prefs)
			}()
		}

		libView.OnOpenVideo = func(item library.VideoItem, queue []library.VideoItem) {
			enterPlayer()
			go func() {
				_ = plyCtrl.Open(context.Background(), item, queue)
				dispatch(syncMiniPlayer)
			}()
		}

		libView.OnReopenPlayer = func() {
			if !plyCtrl.Snapshot().Active {
				return
			}
			enterPlayer()
			if plyCtrl.Snapshot().State.Playing {
				go func() {
					_ = winCtrl.SetKeepScreenOn(context.Background(), true)
				}()
			}
		}

		libView.OnMiniTogglePlay = func() {
			go func() {
				_ = plyCtrl.TogglePlayPause(context.Background())
				dispatch(syncMiniPlayer)
			}()
		}

		libView.OnMiniClose = func() {
			go func() {
				_ = plyCtrl.Stop(context.Background())
				dispatch(syncMiniPlayer)
			}()
		}

		libView.OnRootBack = func() {
			go func() {
				_ = svc.MoveTaskToBack(context.Background())
			}()
		}

		plyView.OnBackToLibrary = leavePlayerToLibrary

		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Kino",
			Width:     412,
			Height:    860,
			MinWidth:  320,
			MinHeight: 480,
			StateKey:  "main",
			Content: ui.View(func(c *ui.Context) {
				if activeScreen(screen.Load()) == screenPlayer {
					plyView.View(c)
				} else {
					libView.View(c)
				}
			}),
		})
		winPtr.Store(win)

		if mobileAvailable {
			if sv, err := androidplayback.NewSurfaceView(win); err == nil {
				surfaceView = sv
				plyView.VideoView = sv
			} else {
				log.Printf("kino: failed to create video surface view: %v", err)
			}

			pbClient.OnState(func(st player.BackendState) {
				go func() {
					plyCtrl.HandleBackendState(context.Background(), st)
					dispatch(syncMiniPlayer)
				}()
			})
			pbClient.OnRemoteCommand(func(cmd player.RemoteCommand, posMS int64) {
				go func() {
					plyCtrl.HandleRemoteCommand(context.Background(), cmd, posMS)
					dispatch(syncMiniPlayer)
				}()
			})
			pbClient.OnOpenPlayer(func() {
				dispatch(func() {
					if plyCtrl.Snapshot().Active {
						enterPlayer()
					}
				})
			})
		}

		initialized.Store(true)
		libView.LoadAsync()
	})

	mygo.Power.OnSuspend(func() {
		if !initialized.Load() || plyCtrl == nil {
			return
		}
		go func() {
			plyCtrl.HandleSuspend(context.Background())
			dispatch(syncMiniPlayer)
		}()
	})

	mygo.Power.OnResume(func() {
		if !initialized.Load() || plyCtrl == nil {
			return
		}
		onPlayer := activeScreen(screen.Load()) == screenPlayer
		go func() {
			plyCtrl.HandleResume(context.Background(), onPlayer)
			dispatch(syncMiniPlayer)
		}()
	})

	mygo.App.OnDidBecomeActive(func() {
		if initialized.Load() && libView != nil && activeScreen(screen.Load()) == screenLibrary {
			libView.RefreshAsync()
		}
	})

	mygo.App.OnMemoryWarning(func() {
		if thumbs != nil {
			thumbs.Clear()
		}
	})

	mygo.App.OnQuit(func() {
		if surfaceView != nil {
			surfaceView.Destroy()
		}
		if repo != nil {
			_ = repo.Close()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
