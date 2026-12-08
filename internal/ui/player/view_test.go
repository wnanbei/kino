package player

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/player"
	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

type stubBackend struct {
	mu      sync.Mutex
	opens   []player.OpenRequest
	seeks   []int64
	plays   int
	pauses  int
	rates   []float64
	scales  []player.ScaleMode
	bgPlays []bool
	stopped int
}

func (b *stubBackend) Open(_ context.Context, req player.OpenRequest) error {
	b.mu.Lock()
	b.opens = append(b.opens, req)
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) Play(context.Context) error {
	b.mu.Lock()
	b.plays++
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) Pause(context.Context) error {
	b.mu.Lock()
	b.pauses++
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) SeekTo(_ context.Context, posMS int64) error {
	b.mu.Lock()
	b.seeks = append(b.seeks, posMS)
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) SetRate(_ context.Context, r float64) error {
	b.mu.Lock()
	b.rates = append(b.rates, r)
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) SetScaleMode(_ context.Context, m player.ScaleMode) error {
	b.mu.Lock()
	b.scales = append(b.scales, m)
	b.mu.Unlock()
	return nil
}

func (b *stubBackend) SetSeekStep(context.Context, int) error { return nil }
func (b *stubBackend) SetBackgroundPlay(_ context.Context, enabled bool) error {
	b.mu.Lock()
	b.bgPlays = append(b.bgPlays, enabled)
	b.mu.Unlock()
	return nil
}
func (b *stubBackend) OnAppBackground(context.Context) error { return nil }
func (b *stubBackend) OnAppForeground(context.Context) error { return nil }
func (b *stubBackend) Stop(context.Context) error {
	b.mu.Lock()
	b.stopped++
	b.mu.Unlock()
	return nil
}

type stubWinCtrl struct {
	mu           sync.Mutex
	orientations []player.OrientationMode
}

func (w *stubWinCtrl) SetOrientation(_ context.Context, o player.OrientationMode) error {
	w.mu.Lock()
	w.orientations = append(w.orientations, o)
	w.mu.Unlock()
	return nil
}
func (w *stubWinCtrl) SetKeepScreenOn(context.Context, bool) error { return nil }
func (w *stubWinCtrl) SetImmersive(context.Context, bool) error    { return nil }

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func tap(tt *ui.Tester, x, y float32) {
	tt.FingerDown(x, y)
	tt.Advance(20 * time.Millisecond)
	tt.FingerUp(x, y)
	tt.Frame()
}

func TestPlayerViewDoubleTapSeekAndSingleTapHUD(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &stubBackend{}
	ctrl := player.NewController(repo, be, nil)

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "film.mp4", DurationMS: 120000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 50000, DurationMS: 120000, Rate: 1.0})

	pv := NewView(ctrl)
	tt := ui.NewTester(pv.View, 400, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	if !pv.hudVisible {
		t.Fatalf("expected initial HUD visible after ResetForOpen")
	}
	// HUD auto-hides after 3s even while playback timer stops interacting.
	tt.Advance(hudAutoHideDelay)
	tt.Frame()
	if pv.hudVisible {
		t.Fatalf("expected HUD auto-hidden after %v", hudAutoHideDelay)
	}
	if _, ok := tt.Find("返回"); ok {
		t.Fatalf("expected back icon button absent while HUD hidden")
	}

	// Simulate an idle pause before tapping the video canvas to summon HUD back.
	tt.Advance(500 * time.Millisecond)
	tap(tt, 200, 400)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !pv.hudVisible {
		t.Fatalf("expected HUD visible after single finger tap")
	}
	if _, ok := tt.Find("返回"); !ok {
		t.Fatalf("expected back icon button visible after summoning HUD")
	}
	if !slices.Contains(tt.Texts(), "film.mp4") {
		t.Fatalf("expected title in HUD, got %v", tt.Texts())
	}

	// Operate the summoned HUD pause button with a finger tap.
	pauseRect, ok := tt.Find("暂停")
	if !ok {
		t.Fatalf("expected pause icon button after summoning HUD")
	}
	tap(tt, pauseRect.X+pauseRect.W/2, pauseRect.Y+pauseRect.H/2)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return be.pauses == 1
	})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: false, PositionMS: 50000, DurationMS: 120000, Rate: 1.0})
	tt.Frame()

	// Single tap again to hide HUD.
	tap(tt, 200, 400)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if pv.hudVisible {
		t.Fatalf("expected HUD hidden after second single tap")
	}

	// Dragging >16dp across the video canvas must not toggle HUD back open.
	tt.FingerDown(200, 400)
	tt.Advance(16 * time.Millisecond)
	tt.FingerMove(260, 400)
	tt.Advance(16 * time.Millisecond)
	tt.FingerUp(260, 400)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if pv.hudVisible {
		t.Fatalf("drag gesture must not toggle HUD open")
	}

	// Canceled touch must not toggle HUD open.
	tt.FingerDown(200, 400)
	tt.Advance(16 * time.Millisecond)
	tt.FingerCancel()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if pv.hudVisible {
		t.Fatalf("canceled touch must not toggle HUD open")
	}

	// Double-tap right side -> +10s seek without opening HUD, and 3rd tap -> +20s combo.
	tap(tt, 340, 400)
	tt.Advance(100 * time.Millisecond)
	tap(tt, 340, 400)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.seeks) == 1 && be.seeks[0] == 60000
	})
	if pv.hudVisible {
		t.Fatalf("double-tap seek must not force HUD open")
	}
	if !slices.Contains(tt.Texts(), "+10s") {
		t.Fatalf("expected ripple text '+10s' in %v", tt.Texts())
	}

	// Combo 3rd tap within 750ms -> seeks another +10s to 70000ms.
	tt.Advance(200 * time.Millisecond)
	tap(tt, 340, 400)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.seeks) == 2 && be.seeks[1] == 70000
	})
	if !slices.Contains(tt.Texts(), "+20s") {
		t.Fatalf("expected combo ripple text '+20s' in %v", tt.Texts())
	}

	// Wait out combo window, then double-tap left side -> -10s seek.
	tt.Advance(900 * time.Millisecond)
	tap(tt, 60, 400)
	tt.Advance(100 * time.Millisecond)
	tap(tt, 60, 400)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.seeks) == 3 && be.seeks[2] == 60000
	})
	if !slices.Contains(tt.Texts(), "-10s") {
		t.Fatalf("expected left ripple text '-10s' in %v", tt.Texts())
	}

	// Double-tap center toggles play.
	tt.Advance(900 * time.Millisecond)
	tap(tt, 200, 400)
	tt.Advance(100 * time.Millisecond)
	tap(tt, 200, 400)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return be.plays == 1
	})
}

func TestPlayerViewLockAndControls(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &stubBackend{}
	winCtrl := &stubWinCtrl{}
	ctrl := player.NewController(repo, be, winCtrl)

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "clip1.mp4", DurationMS: 90000}}
	v2 := library.VideoItem{Video: store.Video{ContentURI: "u2", Title: "clip2.mp4", DurationMS: 90000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 30000, DurationMS: 90000, Rate: 1.0})

	pv := NewView(ctrl)
	backCalled := false
	pv.OnBackToLibrary = func() { backCalled = true }
	tt := ui.NewTester(pv.View, 400, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	// Toggle scale mode via icon button: 适应 -> 铺满.
	if err := tt.Click("适应"); err != nil {
		t.Fatalf("Click 适应: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.scales) == 1 && be.scales[0] == player.ScaleCover
	})
	tt.Frame()
	if _, ok := tt.Find("铺满"); !ok {
		t.Fatalf("expected scale icon label updated to 铺满")
	}

	// Toggle orientation via icon button: 横屏 -> 竖屏.
	if err := tt.Click("横屏"); err != nil {
		t.Fatalf("Click 横屏: %v", err)
	}
	waitUntil(t, func() bool {
		winCtrl.mu.Lock()
		defer winCtrl.mu.Unlock()
		return len(winCtrl.orientations) == 1 && winCtrl.orientations[0] == player.OrientationLandscape
	})
	tt.Frame()
	if _, ok := tt.Find("竖屏"); !ok {
		t.Fatalf("expected orientation icon label updated to 竖屏")
	}

	// Toggle play/pause via central icon button.
	if err := tt.Click("暂停"); err != nil {
		t.Fatalf("Click 暂停: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return be.pauses == 1
	})

	// Next / Prev icon buttons.
	if err := tt.Click("下一集"); err != nil {
		t.Fatalf("Click 下一集: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.opens) == 2 && be.opens[1].ContentURI == "u2"
	})
	tt.Frame()
	if err := tt.Click("上一集"); err != nil {
		t.Fatalf("Click 上一集: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.opens) == 3 && be.opens[2].ContentURI == "u1"
	})
	tt.Frame()

	// Speed pill preserves numeric label while accessible under 播放倍速.
	if err := tt.Click("播放倍速"); err != nil {
		t.Fatalf("Click 播放倍速: %v", err)
	}
	settlePlayerSheet(tt)
	for _, label := range []string{"0.75x", "1.25x"} {
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("expected speed option %q in sheet", label)
		}
		if rect.W < 80 {
			t.Fatalf("expected speed option %q width >= 80dp, got %+v", label, rect)
		}
	}
	if err := tt.Click("0.75x"); err != nil {
		t.Fatalf("Click 0.75x: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.rates) == 1 && be.rates[0] == 0.75
	})
	settlePlayerSheet(tt)
	if !slices.Contains(tt.Texts(), "0.75x") {
		t.Fatalf("expected speed badge updated to 0.75x, got %v", tt.Texts())
	}

	if err := tt.Click("播放倍速"); err != nil {
		t.Fatalf("Click 播放倍速: %v", err)
	}
	settlePlayerSheet(tt)
	if err := tt.Click("1.25x"); err != nil {
		t.Fatalf("Click 1.25x: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.rates) == 2 && be.rates[1] == 1.25
	})
	settlePlayerSheet(tt)
	if !slices.Contains(tt.Texts(), "1.25x") {
		t.Fatalf("expected speed badge updated to 1.25x, got %v", tt.Texts())
	}

	// Slider scrubbing via 进度条 updates seek position on release.
	sliderRect, ok := tt.Find("进度条")
	if !ok {
		t.Fatalf("expected 进度条 slider in HUD")
	}
	midY := sliderRect.Y + sliderRect.H/2
	startX := sliderRect.X + sliderRect.W*0.25
	endX := sliderRect.X + sliderRect.W*0.75
	tt.FingerDown(startX, midY)
	tt.Advance(20 * time.Millisecond)
	tt.FingerMove(endX, midY)
	tt.Advance(20 * time.Millisecond)
	tt.FingerUp(endX, midY)
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.seeks) >= 1
	})

	// Lock screen -> auto-hides unlock button -> single tap reveals -> double-tap blocked -> unlock works.
	if err := tt.Click("锁定"); err != nil {
		t.Fatalf("Click 锁定: %v", err)
	}
	tt.Frame()
	if !pv.locked || !pv.unlockBtnVisible {
		t.Fatalf("expected locked=true and unlockBtnVisible=true")
	}
	tt.Advance(hudAutoHideDelay)
	tt.Frame()
	if pv.unlockBtnVisible {
		t.Fatalf("expected unlock icon button auto-hidden after %v", hudAutoHideDelay)
	}
	tap(tt, 200, 400)
	if !pv.unlockBtnVisible {
		t.Fatalf("expected finger tap while locked to reveal unlock icon button")
	}

	be.mu.Lock()
	seeksBeforeLock := len(be.seeks)
	be.mu.Unlock()
	tap(tt, 340, 400)
	tt.Advance(100 * time.Millisecond)
	tap(tt, 340, 400)
	tt.Advance(300 * time.Millisecond)
	be.mu.Lock()
	seeksAfterLock := len(be.seeks)
	be.mu.Unlock()
	if seeksAfterLock != seeksBeforeLock {
		t.Fatalf("expected double-tap seek blocked while locked, got %d new seeks", seeksAfterLock-seeksBeforeLock)
	}

	if err := tt.Click("解锁屏幕"); err != nil {
		t.Fatalf("Click 解锁屏幕: %v", err)
	}
	tt.Frame()
	if pv.locked || !pv.hudVisible {
		t.Fatalf("expected unlocked and HUD restored")
	}

	if err := tt.Click("返回"); err != nil {
		t.Fatalf("Click 返回: %v", err)
	}
	if !backCalled {
		t.Fatalf("expected OnBackToLibrary callback fired")
	}
}

func settlePlayerSheet(tt *ui.Tester) {
	tt.Frame()
	for range 100 {
		tt.Advance(16 * time.Millisecond)
	}
}

func TestPlayerViewPlaybackModeSheet(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &stubBackend{}
	ctrl := player.NewController(repo, be, nil)

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "one.mp4", DurationMS: 60000}}
	v2 := library.VideoItem{Video: store.Video{ContentURI: "u2", Title: "two.mp4", DurationMS: 60000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 10000, DurationMS: 60000, Rate: 1.0})

	pv := NewView(ctrl)
	tt := ui.NewTester(pv.View, 400, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	// Default mode icon button label on HUD should be 顺序.
	if err := tt.Click("顺序"); err != nil {
		t.Fatalf("Click 顺序: %v", err)
	}
	settlePlayerSheet(tt)
	texts := tt.Texts()
	for _, want := range []string{"播放模式", "顺序播放", "单曲循环", "随机播放", "播完停止"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("expected %q in mode sheet texts %v", want, texts)
		}
	}

	// Select 单曲循环 -> button label updates to 单曲.
	if err := tt.Click("单曲循环"); err != nil {
		t.Fatalf("Click 单曲循环: %v", err)
	}
	waitUntil(t, func() bool {
		return ctrl.Snapshot().Preferences.EndBehavior == store.EndBehaviorLoop
	})
	settlePlayerSheet(tt)
	if _, ok := tt.Find("单曲"); !ok {
		t.Fatalf("expected HUD mode icon label updated to 单曲")
	}

	// Open sheet again and switch to 随机播放 -> label updates to 随机.
	if err := tt.Click("单曲"); err != nil {
		t.Fatalf("Click 单曲: %v", err)
	}
	settlePlayerSheet(tt)
	if err := tt.Click("随机播放"); err != nil {
		t.Fatalf("Click 随机播放: %v", err)
	}
	waitUntil(t, func() bool {
		return ctrl.Snapshot().Preferences.EndBehavior == store.EndBehaviorShuffle
	})
	settlePlayerSheet(tt)
	if _, ok := tt.Find("随机"); !ok {
		t.Fatalf("expected HUD mode icon label updated to 随机")
	}
}

func TestPlayerViewBackgroundPlayQuickToggle(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &stubBackend{}
	ctrl := player.NewController(repo, be, nil)

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "bg.mp4", DurationMS: 60000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 5000, DurationMS: 60000, Rate: 1.0})

	pv := NewView(ctrl)
	tt := ui.NewTester(pv.View, 400, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	// Default is BackgroundPlay=true -> button label is "后台播放：开".
	if _, ok := tt.Find("后台播放：开"); !ok {
		t.Fatalf("expected 后台播放：开 button in HUD")
	}

	// Click to disable background playback.
	if err := tt.Click("后台播放：开"); err != nil {
		t.Fatalf("Click 后台播放：开: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.bgPlays) == 1 && !be.bgPlays[0]
	})
	tt.Frame()

	if ctrl.Snapshot().Preferences.BackgroundPlay {
		t.Fatalf("expected BackgroundPlay=false in controller")
	}
	saved, _ := repo.GetPreferences(ctx)
	if saved.BackgroundPlay {
		t.Fatalf("expected BackgroundPlay=false persisted in repo")
	}
	if _, ok := tt.Find("后台播放：关"); !ok {
		t.Fatalf("expected button label updated to 后台播放：关")
	}
	if !slices.Contains(tt.Texts(), "后台播放已关闭") {
		t.Fatalf("expected toast 后台播放已关闭 in %v", tt.Texts())
	}

	// Toast auto-hides after toastDuration.
	tt.Advance(toastDuration)
	tt.Frame()
	if slices.Contains(tt.Texts(), "后台播放已关闭") {
		t.Fatalf("expected toast auto-hidden after %v", toastDuration)
	}

	// Click again to re-enable background playback.
	if err := tt.Click("后台播放：关"); err != nil {
		t.Fatalf("Click 后台播放：关: %v", err)
	}
	waitUntil(t, func() bool {
		be.mu.Lock()
		defer be.mu.Unlock()
		return len(be.bgPlays) == 2 && be.bgPlays[1]
	})
	tt.Frame()
	if _, ok := tt.Find("后台播放：开"); !ok {
		t.Fatalf("expected button label updated back to 后台播放：开")
	}
	if !slices.Contains(tt.Texts(), "后台播放已开启") {
		t.Fatalf("expected toast 后台播放已开启 in %v", tt.Texts())
	}
}

type viewStubDeleter struct {
	mu  sync.Mutex
	res bool
	err error
}

func (d *viewStubDeleter) DeleteVideo(_ context.Context, _ string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.res, d.err
}

func TestPlayerViewLongTitleDoesNotSqueezeControls(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &stubBackend{}
	ctrl := player.NewController(repo, be, nil)

	longTitle := strings.Repeat("VeryLongVideoFileName_", 6) + "2026.mp4"
	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: longTitle, DurationMS: 60000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 5000, DurationMS: 60000, Rate: 0.75})

	pv := NewView(ctrl)
	const viewW = 360
	tt := ui.NewTester(pv.View, viewW, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	for _, tc := range []struct {
		label string
		minW  float32
	}{
		{"返回", 34},
		{"后台播放：开", 32},
		{"适应", 32},
		{"播放倍速", 44},
		{"删除视频", 32},
		{"锁定", 32},
	} {
		rect, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("expected top bar control %q", tc.label)
		}
		if rect.W < tc.minW {
			t.Fatalf("control %q squeezed: got width %.1f < %.1f (%+v)", tc.label, rect.W, tc.minW, rect)
		}
		if rect.X < 0 || rect.X+rect.W > float32(viewW) {
			t.Fatalf("control %q out of viewport [0, %d]: %+v", tc.label, viewW, rect)
		}
	}
}

func TestPlayerViewDeleteVideoFlow(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertSource(ctx, store.Source{ID: "s1", Kind: store.SourceFolder, URIOrBucket: "tree", DisplayName: "Clips", Status: store.SourceOK})
	_ = repo.SyncSourceVideos(ctx, "s1", []store.Video{
		{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "first.mp4", DurationMS: 60000},
		{ID: "2", SourceID: "s1", ContentURI: "u2", Title: "second.mp4", DurationMS: 60000},
	}, nil)

	be := &stubBackend{}
	del := &viewStubDeleter{err: androidmedia.ErrWritePermissionRequired}
	ctrl := player.NewController(repo, be, nil)
	ctrl.SetDeleter(del)

	v1 := library.VideoItem{Video: store.Video{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "first.mp4", DurationMS: 60000}}
	v2 := library.VideoItem{Video: store.Video{ID: "2", SourceID: "s1", ContentURI: "u2", Title: "second.mp4", DurationMS: 60000}}
	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2})
	ctrl.HandleBackendState(ctx, player.BackendState{Ready: true, Playing: true, PositionMS: 5000, DurationMS: 60000, Rate: 1.0})

	pv := NewView(ctrl)
	backCalls := 0
	pv.OnBackToLibrary = func() { backCalls++ }
	tt := ui.NewTester(pv.View, 400, 800)
	pv.ResetForOpen(tt.Now())
	tt.Frame()

	// Open delete sheet and cancel.
	if err := tt.Click("删除视频"); err != nil {
		t.Fatalf("Click 删除视频: %v", err)
	}
	settlePlayerSheet(tt)
	if !pv.deleteOpen {
		t.Fatalf("expected deleteOpen=true")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("Click 取消: %v", err)
	}
	settlePlayerSheet(tt)
	if pv.deleteOpen {
		t.Fatalf("expected deleteOpen=false after cancel")
	}

	// Confirm delete when ErrWritePermissionRequired -> shows guidance toast.
	if err := tt.Click("删除视频"); err != nil {
		t.Fatalf("Click 删除视频: %v", err)
	}
	settlePlayerSheet(tt)
	if err := tt.Click("永久删除"); err != nil {
		t.Fatalf("Click 永久删除: %v", err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return slices.Contains(tt.Texts(), "请重新授权该文件夹写入权限后再删除")
	})

	// Allow deletion -> deletes first.mp4 and advances to second.mp4.
	del.mu.Lock()
	del.err = nil
	del.res = true
	del.mu.Unlock()
	if err := tt.Click("删除视频"); err != nil {
		t.Fatalf("Click 删除视频: %v", err)
	}
	settlePlayerSheet(tt)
	if err := tt.Click("永久删除"); err != nil {
		t.Fatalf("Click 永久删除: %v", err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return ctrl.Snapshot().Item.ContentURI == "u2" && !pv.deleting
	})
	if backCalls != 0 {
		t.Fatalf("expected to stay in player when queue still has u2")
	}

	// Delete last video second.mp4 -> returns to library.
	if err := tt.Click("删除视频"); err != nil {
		t.Fatalf("Click 删除视频: %v", err)
	}
	settlePlayerSheet(tt)
	if err := tt.Click("永久删除"); err != nil {
		t.Fatalf("Click 永久删除: %v", err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return backCalls == 1
	})
}
