package player

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/store"
)

type fakeBackend struct {
	opened      []OpenRequest
	playCount   int
	pauseCount  int
	stopCount   int
	seeks       []int64
	rates       []float64
	scaleModes  []ScaleMode
	bgCount     int
	fgCount     int
	seekStepSec int
	bgPlay      bool
}

func (b *fakeBackend) Open(_ context.Context, req OpenRequest) error {
	b.opened = append(b.opened, req)
	return nil
}
func (b *fakeBackend) Play(context.Context) error  { b.playCount++; return nil }
func (b *fakeBackend) Pause(context.Context) error { b.pauseCount++; return nil }
func (b *fakeBackend) SeekTo(_ context.Context, posMS int64) error {
	b.seeks = append(b.seeks, posMS)
	return nil
}
func (b *fakeBackend) SetRate(_ context.Context, rate float64) error {
	b.rates = append(b.rates, rate)
	return nil
}
func (b *fakeBackend) SetScaleMode(_ context.Context, mode ScaleMode) error {
	b.scaleModes = append(b.scaleModes, mode)
	return nil
}
func (b *fakeBackend) SetSeekStep(_ context.Context, sec int) error {
	b.seekStepSec = sec
	return nil
}
func (b *fakeBackend) SetBackgroundPlay(_ context.Context, enabled bool) error {
	b.bgPlay = enabled
	return nil
}
func (b *fakeBackend) OnAppBackground(context.Context) error { b.bgCount++; return nil }
func (b *fakeBackend) OnAppForeground(context.Context) error { b.fgCount++; return nil }
func (b *fakeBackend) Stop(context.Context) error            { b.stopCount++; return nil }

type fakeWinCtrl struct {
	orientations []OrientationMode
	keepOn       []bool
	immersive    []bool
}

func (w *fakeWinCtrl) SetOrientation(_ context.Context, m OrientationMode) error {
	w.orientations = append(w.orientations, m)
	return nil
}
func (w *fakeWinCtrl) SetKeepScreenOn(_ context.Context, on bool) error {
	w.keepOn = append(w.keepOn, on)
	return nil
}
func (w *fakeWinCtrl) SetImmersive(_ context.Context, on bool) error {
	w.immersive = append(w.immersive, on)
	return nil
}

func TestControllerResumeThresholdsAndClamping(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &fakeBackend{}
	wc := &fakeWinCtrl{}
	ctrl := NewController(repo, be, wc)

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "one.mp4", DurationMS: 60000}}
	v2 := library.VideoItem{Video: store.Video{ContentURI: "u2", Title: "two.mp4", DurationMS: 60000}}
	v3 := library.VideoItem{Video: store.Video{ContentURI: "u3", Title: "three.mp4", DurationMS: 60000}}

	// Stored positions: v1 mid-video (20s), v2 near start (<5s), v3 near end (<5s left).
	_ = repo.UpsertPlaybackState(ctx, store.PlaybackState{ContentURI: "u1", PositionMS: 20000, DurationMS: 60000})
	_ = repo.UpsertPlaybackState(ctx, store.PlaybackState{ContentURI: "u2", PositionMS: 3000, DurationMS: 60000})
	_ = repo.UpsertPlaybackState(ctx, store.PlaybackState{ContentURI: "u3", PositionMS: 57000, DurationMS: 60000})

	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2, v3})
	if be.opened[0].StartPosMS != 20000 {
		t.Fatalf("v1 should resume at 20000ms, got %d", be.opened[0].StartPosMS)
	}

	// Clamp relative seek at upper bound 60000 and lower bound 0.
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: true, PositionMS: 55000, DurationMS: 60000})
	_ = ctrl.SeekRelative(ctx, 10)
	if be.seeks[len(be.seeks)-1] != 60000 {
		t.Fatalf("expected seek clamped to 60000, got %d", be.seeks[len(be.seeks)-1])
	}
	_ = ctrl.SeekRelative(ctx, -120)
	if be.seeks[len(be.seeks)-1] != 0 {
		t.Fatalf("expected seek clamped to 0, got %d", be.seeks[len(be.seeks)-1])
	}

	_ = ctrl.Open(ctx, v2, []library.VideoItem{v1, v2, v3})
	if be.opened[1].StartPosMS != 0 {
		t.Fatalf("v2 (<5s) should start at 0, got %d", be.opened[1].StartPosMS)
	}

	_ = ctrl.Open(ctx, v3, []library.VideoItem{v1, v2, v3})
	if be.opened[2].StartPosMS != 0 {
		t.Fatalf("v3 (<5s remaining) should start at 0, got %d", be.opened[2].StartPosMS)
	}
}

func TestControllerBackgroundAndEndBehaviors(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &fakeBackend{}
	wc := &fakeWinCtrl{}
	ctrl := NewController(repo, be, wc)
	now := time.Unix(2000, 0)
	ctrl.now = func() time.Time { return now }

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "ep1.mp4", DurationMS: 40000}}
	v2 := library.VideoItem{Video: store.Video{ContentURI: "u2", Title: "ep2.mp4", DurationMS: 50000}}

	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2})
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: true, PositionMS: 12000, DurationMS: 40000})

	// BackgroundPlay enabled -> OnAppBackground called instead of Pause.
	ctrl.HandleSuspend(ctx)
	if be.bgCount != 1 || be.pauseCount != 0 {
		t.Fatalf("expected OnAppBackground once without Pause, got bg=%d pause=%d", be.bgCount, be.pauseCount)
	}
	ctrl.HandleResume(ctx, true)
	if be.fgCount != 1 {
		t.Fatalf("expected OnAppForeground once, got %d", be.fgCount)
	}

	// BackgroundPlay disabled -> Suspend pauses playback even if state.Playing wasn't true yet (e.g. buffering).
	if err := ctrl.SetBackgroundPlay(ctx, false); err != nil {
		t.Fatalf("SetBackgroundPlay(false): %v", err)
	}
	if be.bgPlay {
		t.Fatalf("expected backend SetBackgroundPlay(false)")
	}
	savedPrefs, _ := repo.GetPreferences(ctx)
	if savedPrefs.BackgroundPlay {
		t.Fatalf("expected BackgroundPlay=false persisted")
	}
	ctrl.HandleBackendState(ctx, BackendState{Ready: false, Playing: false, PositionMS: 12000, DurationMS: 40000})
	ctrl.HandleSuspend(ctx)
	if be.pauseCount != 1 {
		t.Fatalf("expected Pause when background play disabled, got %d", be.pauseCount)
	}

	// Re-enable BackgroundPlay -> stays active in background and auto-advances without keepScreenOn.
	if err := ctrl.SetBackgroundPlay(ctx, true); err != nil {
		t.Fatalf("SetBackgroundPlay(true): %v", err)
	}
	if !be.bgPlay {
		t.Fatalf("expected backend SetBackgroundPlay(true)")
	}
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: true, PositionMS: 12000, DurationMS: 40000})
	ctrl.HandleSuspend(ctx)

	// Remote fastForward uses configured SeekStepSec (10s).
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: true, PositionMS: 15000, DurationMS: 40000})
	ctrl.HandleRemoteCommand(ctx, RemoteFastForward, 0)
	if len(be.seeks) == 0 || be.seeks[len(be.seeks)-1] != 25000 {
		t.Fatalf("expected remote fastForward to 25000ms, got %+v", be.seeks)
	}

	// EndBehaviorNext advances automatically to v2 while in background without turning screen on.
	keepOnBefore := len(wc.keepOn)
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 40000, DurationMS: 40000})
	if len(be.opened) != 2 || be.opened[1].ContentURI != "u2" {
		t.Fatalf("expected auto-advance to u2, got %+v", be.opened)
	}
	for _, on := range wc.keepOn[keepOnBefore:] {
		if on {
			t.Fatalf("expected SetKeepScreenOn(true) NOT called while in background, got %+v", wc.keepOn[keepOnBefore:])
		}
	}

	// Verify debounced progress saved.
	states, _ := repo.GetPlaybackStates(ctx)
	if !states["u1"].Completed {
		t.Fatalf("expected u1 marked completed, got %+v", states["u1"])
	}
}

func TestControllerPlaybackModesAndShuffle(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &fakeBackend{}
	ctrl := NewController(repo, be, nil)
	ctrl.randIntn = func(n int) int { return 0 } // Always pick the first unvisited candidate deterministically.

	v1 := library.VideoItem{Video: store.Video{ContentURI: "u1", Title: "one.mp4", DurationMS: 30000}}
	v2 := library.VideoItem{Video: store.Video{ContentURI: "u2", Title: "two.mp4", DurationMS: 30000}}
	v3 := library.VideoItem{Video: store.Video{ContentURI: "u3", Title: "three.mp4", DurationMS: 30000}}
	queue := []library.VideoItem{v1, v2, v3}

	// Open last item and switch to EndBehaviorShuffle.
	_ = ctrl.Open(ctx, v3, queue)
	if err := ctrl.SetPlaybackMode(ctx, store.EndBehaviorShuffle); err != nil {
		t.Fatalf("SetPlaybackMode shuffle: %v", err)
	}
	saved, err := repo.GetPreferences(ctx)
	if err != nil || saved.EndBehavior != store.EndBehaviorShuffle {
		t.Fatalf("expected shuffle persisted, got %+v, err=%v", saved, err)
	}
	if !ctrl.HasNext() {
		t.Fatalf("expected HasNext=true on last item when shuffle active with >1 item")
	}
	if ctrl.HasPrev() {
		t.Fatalf("expected HasPrev=false at initial shufflePos=0 even when starting on last item")
	}

	// Fisher-Yates with rng=0 shifts remaining [0, 1] -> [1, 0], so order from u3 is u2 -> u1.
	// Next round refills all 3 [0, 1, 2] -> [1, 2, 0] (u2 first).
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 30000, DurationMS: 30000})
	if got := be.opened[len(be.opened)-1].ContentURI; got != "u2" {
		t.Fatalf("first shuffle step: got %s, want u2", got)
	}
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 30000, DurationMS: 30000})
	if got := be.opened[len(be.opened)-1].ContentURI; got != "u1" {
		t.Fatalf("second shuffle step: got %s, want u1", got)
	}
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 30000, DurationMS: 30000})
	if got := be.opened[len(be.opened)-1].ContentURI; got != "u2" {
		t.Fatalf("after full cycle shuffle should start new full cycle avoiding u1, got %s", got)
	}

	// Prev walks back through shuffle history: u2 -> u1 -> u2 -> u3, then stops at start.
	_ = ctrl.Prev(ctx)
	if got := ctrl.Snapshot().Item.ContentURI; got != "u1" {
		t.Fatalf("shuffle prev 1: got %s, want u1", got)
	}
	_ = ctrl.Prev(ctx)
	if got := ctrl.Snapshot().Item.ContentURI; got != "u2" {
		t.Fatalf("shuffle prev 2: got %s, want u2", got)
	}
	_ = ctrl.Prev(ctx)
	if got := ctrl.Snapshot().Item.ContentURI; got != "u3" {
		t.Fatalf("shuffle prev 3: got %s, want u3", got)
	}
	if ctrl.HasPrev() {
		t.Fatalf("expected HasPrev=false at start of shuffle history")
	}

	// EndBehaviorLoop seeks to 0 and replays without opening a new item.
	openedBefore := len(be.opened)
	seeksBefore := len(be.seeks)
	playsBefore := be.playCount
	_ = ctrl.SetPlaybackMode(ctx, store.EndBehaviorLoop)
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 30000, DurationMS: 30000})
	if len(be.opened) != openedBefore {
		t.Fatalf("loop should not open new item")
	}
	if len(be.seeks) != seeksBefore+1 || be.seeks[len(be.seeks)-1] != 0 || be.playCount != playsBefore+1 {
		t.Fatalf("loop expected SeekTo(0) + Play(), seeks=%v plays=%d", be.seeks, be.playCount)
	}

	// EndBehaviorStop neither replays nor advances on end.
	_ = ctrl.SetPlaybackMode(ctx, store.EndBehaviorStop)
	seeksBefore = len(be.seeks)
	playsBefore = be.playCount
	openedBefore = len(be.opened)
	ctrl.HandleBackendState(ctx, BackendState{Ready: true, Playing: false, Ended: true, PositionMS: 30000, DurationMS: 30000})
	if len(be.opened) != openedBefore || len(be.seeks) != seeksBefore || be.playCount != playsBefore {
		t.Fatalf("stop expected no seek/play/open on end")
	}
}

type fakeDeleter struct {
	deletedURIs []string
	res         bool
	err         error
}

func (d *fakeDeleter) DeleteVideo(_ context.Context, contentURI string) (bool, error) {
	if d.err != nil {
		return false, d.err
	}
	if d.res {
		d.deletedURIs = append(d.deletedURIs, contentURI)
	}
	return d.res, nil
}

func TestControllerDeleteCurrent(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertSource(ctx, store.Source{ID: "s1", Kind: store.SourceFolder, URIOrBucket: "tree", DisplayName: "Clips", Status: store.SourceOK})
	_ = repo.SyncSourceVideos(ctx, "s1", []store.Video{
		{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "one.mp4", DurationMS: 30000},
		{ID: "2", SourceID: "s1", ContentURI: "u2", Title: "two.mp4", DurationMS: 40000},
	}, nil)

	be := &fakeBackend{}
	del := &fakeDeleter{res: true}
	ctrl := NewController(repo, be, nil)
	ctrl.SetDeleter(del)

	v1 := library.VideoItem{Video: store.Video{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "one.mp4", DurationMS: 30000}}
	v2 := library.VideoItem{Video: store.Video{ID: "2", SourceID: "s1", ContentURI: "u2", Title: "two.mp4", DurationMS: 40000}}

	_ = ctrl.Open(ctx, v1, []library.VideoItem{v1, v2})

	// Cancelled deletion keeps repo and queue intact.
	del.res = false
	out, err := ctrl.DeleteCurrent(ctx)
	if err != nil || out.Deleted || out.QueueEmpty {
		t.Fatalf("expected cancelled delete outcome, got %+v, err=%v", out, err)
	}
	vids, _ := repo.ListVideos(ctx, "")
	if len(vids) != 2 || ctrl.Snapshot().Item.ContentURI != "u1" {
		t.Fatalf("expected repo and current item untouched on cancel")
	}

	// Error keeps repo and queue intact.
	del.err = errors.New("permission denied")
	out, err = ctrl.DeleteCurrent(ctx)
	if err == nil || out.Deleted {
		t.Fatalf("expected error on delete failure, got %+v, err=%v", out, err)
	}
	vids, _ = repo.ListVideos(ctx, "")
	if len(vids) != 2 {
		t.Fatalf("expected repo untouched on error")
	}

	// Successful deletion of u1 pauses, deletes from repo, and advances to u2.
	del.err = nil
	del.res = true
	out, err = ctrl.DeleteCurrent(ctx)
	if err != nil || !out.Deleted || out.QueueEmpty {
		t.Fatalf("expected Deleted=true, QueueEmpty=false, got %+v, err=%v", out, err)
	}
	if ctrl.Snapshot().Item.ContentURI != "u2" {
		t.Fatalf("expected current item advanced to u2, got %s", ctrl.Snapshot().Item.ContentURI)
	}
	vids, _ = repo.ListVideos(ctx, "")
	if len(vids) != 1 || vids[0].ContentURI != "u2" {
		t.Fatalf("expected only u2 remaining in repo, got %+v", vids)
	}

	// Deleting the last remaining video u2 stops playback and returns QueueEmpty=true.
	out, err = ctrl.DeleteCurrent(ctx)
	if err != nil || !out.Deleted || !out.QueueEmpty {
		t.Fatalf("expected Deleted=true, QueueEmpty=true, got %+v, err=%v", out, err)
	}
	if ctrl.Snapshot().Active || be.stopCount == 0 {
		t.Fatalf("expected controller stopped when queue becomes empty")
	}
	vids, _ = repo.ListVideos(ctx, "")
	if len(vids) != 0 {
		t.Fatalf("expected 0 videos remaining, got %+v", vids)
	}
}

func TestControllerShuffleFullCycleNoRepeatAndUniformity(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	be := &fakeBackend{}
	ctrl := NewController(repo, be, nil)
	seeded := rand.New(rand.NewPCG(42, 99))
	ctrl.randIntn = seeded.IntN

	const n = 10
	queue := make([]library.VideoItem, n)
	for i := range n {
		queue[i] = library.VideoItem{Video: store.Video{
			ContentURI: fmt.Sprintf("u%d", i),
			Title:      fmt.Sprintf("v%d.mp4", i),
			DurationMS: 30000,
		}}
	}

	_ = ctrl.Open(ctx, queue[0], queue)
	if err := ctrl.SetPlaybackMode(ctx, store.EndBehaviorShuffle); err != nil {
		t.Fatalf("SetPlaybackMode: %v", err)
	}

	prevURI := ctrl.Snapshot().Item.ContentURI
	for round := range 50 {
		seen := map[string]bool{prevURI: true}
		if round > 0 {
			// For subsequent rounds, the round starts at the first Next() after previous round.
			seen = make(map[string]bool)
			_ = ctrl.Next(ctx)
			cur := ctrl.Snapshot().Item.ContentURI
			if cur == prevURI {
				t.Fatalf("round %d repeated boundary item %s", round, cur)
			}
			seen[cur] = true
			prevURI = cur
		}
		for len(seen) < n {
			_ = ctrl.Next(ctx)
			cur := ctrl.Snapshot().Item.ContentURI
			if seen[cur] {
				t.Fatalf("round %d repeated %s before full cycle completed (seen=%d)", round, cur, len(seen))
			}
			seen[cur] = true
			prevURI = cur
		}
	}

	// Uniformity check over 2000 rounds on a 5-item queue.
	const m = 5
	q5 := queue[:m]
	posCounts := make([][]int, m)
	for i := range m {
		posCounts[i] = make([]int, m)
	}
	ctrl2 := NewController(store.NewMemoryStore(), &fakeBackend{}, nil)
	rng2 := rand.New(rand.NewPCG(123, 456))
	ctrl2.randIntn = rng2.IntN
	_ = ctrl2.Open(ctx, q5[0], q5)
	_ = ctrl2.SetPlaybackMode(ctx, store.EndBehaviorShuffle)

	// Drain initial partial round so we measure full refills cleanly.
	for range m - 1 {
		_ = ctrl2.Next(ctx)
	}
	for range 2000 {
		for pos := range m {
			_ = ctrl2.Next(ctx)
			uri := ctrl2.Snapshot().Item.ContentURI
			var idx int
			_, _ = fmt.Sscanf(uri, "u%d", &idx)
			posCounts[pos][idx]++
		}
	}
	for pos := range m {
		for idx := range m {
			cnt := posCounts[pos][idx]
			if cnt < 310 || cnt > 490 {
				t.Fatalf("position %d item %d count %d outside expected uniform range [310, 490]", pos, idx, cnt)
			}
		}
	}
}

func TestControllerShuffleDeletePreservesCycleAndIdempotentMode(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertSource(ctx, store.Source{ID: "s1", Kind: store.SourceFolder, URIOrBucket: "tree", DisplayName: "Clips", Status: store.SourceOK})
	videos := make([]store.Video, 5)
	queue := make([]library.VideoItem, 5)
	for i := range 5 {
		uri := fmt.Sprintf("u%d", i)
		videos[i] = store.Video{ID: fmt.Sprintf("%d", i), SourceID: "s1", ContentURI: uri, Title: fmt.Sprintf("v%d.mp4", i), DurationMS: 30000}
		queue[i] = library.VideoItem{Video: videos[i]}
	}
	_ = repo.SyncSourceVideos(ctx, "s1", videos, nil)

	be := &fakeBackend{}
	del := &fakeDeleter{res: true}
	ctrl := NewController(repo, be, nil)
	ctrl.SetDeleter(del)
	rng := rand.New(rand.NewPCG(7, 11))
	ctrl.randIntn = rng.IntN

	_ = ctrl.Open(ctx, queue[0], queue)
	_ = ctrl.SetPlaybackMode(ctx, store.EndBehaviorShuffle)

	// Calling SetPlaybackMode(Shuffle) again while already in shuffle must NOT reset the bag.
	ctrl.mu.Lock()
	bagBefore := append([]int(nil), ctrl.shuffleBag...)
	ctrl.mu.Unlock()
	_ = ctrl.SetPlaybackMode(ctx, store.EndBehaviorShuffle)
	ctrl.mu.Lock()
	bagAfter := append([]int(nil), ctrl.shuffleBag...)
	ctrl.mu.Unlock()
	if len(bagBefore) != len(bagAfter) {
		t.Fatalf("expected idempotent SetPlaybackMode(shuffle) to preserve bag, got %v -> %v", bagBefore, bagAfter)
	}
	for i := range bagBefore {
		if bagBefore[i] != bagAfter[i] {
			t.Fatalf("expected idempotent SetPlaybackMode(shuffle) to preserve bag order, got %v -> %v", bagBefore, bagAfter)
		}
	}

	// Play 2nd item (u0 already played, now playing 2nd), then delete it.
	first := ctrl.Snapshot().Item.ContentURI
	_ = ctrl.Next(ctx)
	second := ctrl.Snapshot().Item.ContentURI
	out, err := ctrl.DeleteCurrent(ctx)
	if err != nil || !out.Deleted || out.QueueEmpty {
		t.Fatalf("DeleteCurrent failed: out=%+v err=%v", out, err)
	}

	// The remaining 3 unplayed items must all play before `first` repeats.
	seenAfterDelete := map[string]bool{ctrl.Snapshot().Item.ContentURI: true}
	if seenAfterDelete[first] || seenAfterDelete[second] {
		t.Fatalf("unexpected item immediately after delete: %s (first=%s, deleted=%s)", ctrl.Snapshot().Item.ContentURI, first, second)
	}
	for range 2 {
		_ = ctrl.Next(ctx)
		cur := ctrl.Snapshot().Item.ContentURI
		if cur == first || cur == second || seenAfterDelete[cur] {
			t.Fatalf("expected remaining unplayed item before repeating %s, got %s (seen=%v)", first, cur, seenAfterDelete)
		}
		seenAfterDelete[cur] = true
	}
}
