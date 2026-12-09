package player

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"sync"
	"time"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/store"
)

const (
	resumeThresholdMS = int64(5000)
	saveDebounce      = 3 * time.Second
)

// ScaleMode controls video framing inside the player viewport.
type ScaleMode string

const (
	ScaleContain ScaleMode = "contain"
	ScaleCover   ScaleMode = "cover"
)

// OrientationMode controls requested Android screen orientation while playing.
type OrientationMode string

const (
	OrientationAuto      OrientationMode = "auto"
	OrientationLandscape OrientationMode = "landscape"
	OrientationPortrait  OrientationMode = "portrait"
)

// RemoteCommand identifies media actions arriving from lockscreen / notification / headset.
type RemoteCommand string

const (
	RemotePlay        RemoteCommand = "play"
	RemotePause       RemoteCommand = "pause"
	RemoteToggle      RemoteCommand = "toggle"
	RemoteSeek        RemoteCommand = "seek"
	RemoteRewind      RemoteCommand = "rewind"
	RemoteFastForward RemoteCommand = "fastForward"
	RemoteNext        RemoteCommand = "next"
	RemotePrev        RemoteCommand = "prev"
	RemoteStop        RemoteCommand = "stop"
)

// OpenRequest describes everything the native playback engine needs to start a video.
type OpenRequest struct {
	ContentURI     string
	Title          string
	SourceName     string
	ThumbPath      string
	StartPosMS     int64
	Rate           float64
	AutoPlay       bool
	HasNext        bool
	HasPrev        bool
	ScaleMode      ScaleMode
	SeekStepSec    int
	BackgroundPlay bool
}

// BackendState represents the live playback snapshot emitted by the engine.
type BackendState struct {
	Ready      bool
	Playing    bool
	Ended      bool
	PositionMS int64
	DurationMS int64
	Width      int
	Height     int
	Rate       float64
	Error      string
}

// Backend abstracts the platform video playback engine (Media3 on Android, stub on desktop).
type Backend interface {
	Open(ctx context.Context, req OpenRequest) error
	Play(ctx context.Context) error
	Pause(ctx context.Context) error
	SeekTo(ctx context.Context, posMS int64) error
	SetRate(ctx context.Context, rate float64) error
	SetScaleMode(ctx context.Context, mode ScaleMode) error
	SetSeekStep(ctx context.Context, sec int) error
	SetBackgroundPlay(ctx context.Context, enabled bool) error
	OnAppBackground(ctx context.Context) error
	OnAppForeground(ctx context.Context) error
	Stop(ctx context.Context) error
}

// WindowControl manages Android activity orientation, keep-screen-on, and immersive bars.
type WindowControl interface {
	SetOrientation(ctx context.Context, mode OrientationMode) error
	SetKeepScreenOn(ctx context.Context, on bool) error
	SetImmersive(ctx context.Context, on bool) error
}

// FileDeleter permanently deletes a video file from device storage.
type FileDeleter interface {
	DeleteVideo(ctx context.Context, contentURI string) (deleted bool, err error)
}

// DeleteOutcome reports the result of deleting the currently playing video.
type DeleteOutcome struct {
	Deleted    bool
	QueueEmpty bool
}

// Controller coordinates playback state, queue navigation, resume persistence, and lifecycle.
type Controller struct {
	mu             sync.Mutex
	repo           store.Repository
	backend        Backend
	winCtrl        WindowControl
	deleter        FileDeleter
	now            func() time.Time
	randIntn       func(int) int
	sourceNames    map[string]string
	prefs          store.Preferences
	queue          []library.VideoItem
	queueIdx       int
	shuffleHistory []int
	shufflePos     int
	shuffleBag     []int
	item           library.VideoItem
	state          BackendState
	scaleMode      ScaleMode
	orientation    OrientationMode
	active         bool
	inBackground   bool
	endedHandled   bool
	lastSaveAt     time.Time
}

// NewController creates a playback Controller.
func NewController(repo store.Repository, backend Backend, winCtrl WindowControl) *Controller {
	return &Controller{
		repo:        repo,
		backend:     backend,
		winCtrl:     winCtrl,
		now:         time.Now,
		randIntn:    rand.IntN,
		sourceNames: make(map[string]string),
		prefs:       store.DefaultPreferences(),
		scaleMode:   ScaleContain,
		orientation: OrientationAuto,
	}
}

// SetPreferences updates cached preferences and forwards live changes to the backend.
func (c *Controller) SetPreferences(ctx context.Context, prefs store.Preferences) {
	c.mu.Lock()
	c.prefs = prefs
	active := c.active
	c.mu.Unlock()
	if active && c.backend != nil {
		_ = c.backend.SetSeekStep(ctx, prefs.SeekStepSec)
		_ = c.backend.SetBackgroundPlay(ctx, prefs.BackgroundPlay)
	}
}

// SetBackgroundPlay updates and persists whether audio continues when leaving the app.
func (c *Controller) SetBackgroundPlay(ctx context.Context, enabled bool) error {
	c.mu.Lock()
	c.prefs.BackgroundPlay = enabled
	active := c.active
	prefs := c.prefs
	c.mu.Unlock()

	if active && c.backend != nil {
		_ = c.backend.SetBackgroundPlay(ctx, enabled)
	}
	if c.repo != nil {
		return c.repo.SavePreferences(ctx, prefs)
	}
	return nil
}

// SetPlaybackMode changes and persists the playback progression mode (next/loop/shuffle/stop).
func (c *Controller) SetPlaybackMode(ctx context.Context, mode store.EndBehavior) error {
	switch mode {
	case store.EndBehaviorStop, store.EndBehaviorNext, store.EndBehaviorLoop, store.EndBehaviorShuffle:
	default:
		return fmt.Errorf("invalid playback mode: %q", mode)
	}

	c.mu.Lock()
	prevMode := c.prefs.EndBehavior
	c.prefs.EndBehavior = mode
	if mode == store.EndBehaviorShuffle && prevMode != store.EndBehaviorShuffle && c.active && len(c.queue) > 0 {
		c.resetShuffleLocked(c.queueIdx)
	}
	prefs := c.prefs
	c.mu.Unlock()

	if c.repo != nil {
		return c.repo.SavePreferences(ctx, prefs)
	}
	return nil
}

// SetSources indexes source IDs to display names for MediaSession metadata.
func (c *Controller) SetSources(sources []store.Source) {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.sourceNames)
	for _, s := range sources {
		c.sourceNames[s.ID] = s.DisplayName
	}
}

// SetDeleter configures the platform file deleter used by DeleteCurrent.
func (c *Controller) SetDeleter(d FileDeleter) {
	c.mu.Lock()
	c.deleter = d
	c.mu.Unlock()
}

// Open starts playback of item within queue, restoring saved resume position when eligible.
func (c *Controller) Open(ctx context.Context, item library.VideoItem, queue []library.VideoItem) error {
	if c.repo != nil {
		if prefs, err := c.repo.GetPreferences(ctx); err == nil {
			c.mu.Lock()
			c.prefs = prefs
			c.mu.Unlock()
		}
	}

	c.mu.Lock()
	if len(queue) == 0 {
		queue = []library.VideoItem{item}
	}
	idx := 0
	for i, q := range queue {
		if q.ContentURI == item.ContentURI {
			idx = i
			break
		}
	}
	c.queue = append([]library.VideoItem(nil), queue...)
	c.resetShuffleLocked(idx)
	c.mu.Unlock()

	return c.openAtIndex(ctx, idx)
}

func (c *Controller) openAtIndex(ctx context.Context, idx int) error {
	c.mu.Lock()
	if idx < 0 || idx >= len(c.queue) {
		c.mu.Unlock()
		return nil
	}
	item := c.queue[idx]
	c.mu.Unlock()

	var startPosMS int64
	if c.repo != nil {
		if states, err := c.repo.GetPlaybackStates(ctx); err == nil {
			if st, ok := states[item.ContentURI]; ok && !st.Completed && st.PositionMS >= resumeThresholdMS {
				dur := st.DurationMS
				if dur <= 0 {
					dur = item.DurationMS
				}
				if dur <= 0 || dur-st.PositionMS >= resumeThresholdMS {
					startPosMS = st.PositionMS
				}
			}
		}
	}

	c.mu.Lock()
	if idx < 0 || idx >= len(c.queue) {
		c.mu.Unlock()
		return nil
	}
	c.queueIdx = idx
	c.item = item
	c.active = true
	c.endedHandled = false
	c.state = BackendState{
		PositionMS: startPosMS,
		DurationMS: item.DurationMS,
		Rate:       c.prefs.DefaultRate,
	}
	sourceName := c.sourceNames[item.SourceID]
	inBg := c.inBackground
	req := OpenRequest{
		ContentURI:     item.ContentURI,
		Title:          item.Title,
		SourceName:     sourceName,
		ThumbPath:      item.ThumbPath,
		StartPosMS:     startPosMS,
		Rate:           c.prefs.DefaultRate,
		AutoPlay:       true,
		HasNext:        c.hasNextLocked(),
		HasPrev:        c.hasPrevLocked(),
		ScaleMode:      c.scaleMode,
		SeekStepSec:    c.prefs.SeekStepSec,
		BackgroundPlay: c.prefs.BackgroundPlay,
	}
	c.mu.Unlock()

	if !inBg && c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, true)
	}
	if c.backend != nil {
		return c.backend.Open(ctx, req)
	}
	return nil
}

// Play resumes playback.
func (c *Controller) Play(ctx context.Context) error {
	c.mu.Lock()
	c.endedHandled = false
	inBg := c.inBackground
	c.mu.Unlock()
	if !inBg && c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, true)
	}
	if c.backend != nil {
		return c.backend.Play(ctx)
	}
	return nil
}

// Pause pauses playback and flushes the current resume position immediately.
func (c *Controller) Pause(ctx context.Context) error {
	c.saveProgress(ctx, true)
	if c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, false)
	}
	if c.backend != nil {
		return c.backend.Pause(ctx)
	}
	return nil
}

// TogglePlayPause toggles between playing and paused states.
func (c *Controller) TogglePlayPause(ctx context.Context) error {
	c.mu.Lock()
	playing := c.state.Playing
	ended := c.state.Ended
	dur := c.state.DurationMS
	c.mu.Unlock()

	if playing {
		return c.Pause(ctx)
	}
	if ended && dur > 0 {
		if err := c.SeekTo(ctx, 0); err != nil {
			return err
		}
	}
	return c.Play(ctx)
}

// SeekTo jumps to an absolute clamped position in milliseconds and saves progress.
func (c *Controller) SeekTo(ctx context.Context, posMS int64) error {
	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return nil
	}
	dur := c.state.DurationMS
	if posMS < 0 {
		posMS = 0
	}
	if dur > 0 && posMS > dur {
		posMS = dur
	}
	c.state.PositionMS = posMS
	c.state.Ended = false
	c.endedHandled = false
	c.mu.Unlock()

	c.saveProgress(ctx, true)
	if c.backend != nil {
		return c.backend.SeekTo(ctx, posMS)
	}
	return nil
}

// SeekRelative jumps by deltaSec seconds from current position, clamped to [0, duration].
func (c *Controller) SeekRelative(ctx context.Context, deltaSec int) error {
	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return nil
	}
	target := c.state.PositionMS + int64(deltaSec)*1000
	c.mu.Unlock()
	return c.SeekTo(ctx, target)
}

// SetRate changes playback speed.
func (c *Controller) SetRate(ctx context.Context, rate float64) error {
	if rate <= 0 {
		rate = 1.0
	}
	c.mu.Lock()
	c.state.Rate = rate
	c.prefs.DefaultRate = rate
	c.mu.Unlock()
	if c.backend != nil {
		return c.backend.SetRate(ctx, rate)
	}
	return nil
}

// ToggleScaleMode cycles between Contain and Cover video framing.
func (c *Controller) ToggleScaleMode(ctx context.Context) ScaleMode {
	c.mu.Lock()
	if c.scaleMode == ScaleContain {
		c.scaleMode = ScaleCover
	} else {
		c.scaleMode = ScaleContain
	}
	mode := c.scaleMode
	c.mu.Unlock()
	if c.backend != nil {
		_ = c.backend.SetScaleMode(ctx, mode)
	}
	return mode
}

// ToggleOrientation toggles between Landscape and Portrait (starting from Auto -> Landscape).
func (c *Controller) ToggleOrientation(ctx context.Context) OrientationMode {
	c.mu.Lock()
	switch c.orientation {
	case OrientationLandscape:
		c.orientation = OrientationPortrait
	default:
		c.orientation = OrientationLandscape
	}
	mode := c.orientation
	c.mu.Unlock()
	if c.winCtrl != nil {
		_ = c.winCtrl.SetOrientation(ctx, mode)
	}
	return mode
}

// ResetOrientation restores OrientationAuto (e.g. when returning to the library).
func (c *Controller) ResetOrientation(ctx context.Context) {
	c.mu.Lock()
	c.orientation = OrientationAuto
	c.mu.Unlock()
	if c.winCtrl != nil {
		_ = c.winCtrl.SetOrientation(ctx, OrientationAuto)
	}
}

func (c *Controller) hasNextLocked() bool {
	if !c.active || len(c.queue) == 0 {
		return false
	}
	if c.prefs.EndBehavior == store.EndBehaviorShuffle {
		return len(c.queue) > 1
	}
	return c.queueIdx < len(c.queue)-1
}

func (c *Controller) hasPrevLocked() bool {
	if !c.active || len(c.queue) == 0 {
		return false
	}
	if c.prefs.EndBehavior == store.EndBehaviorShuffle {
		return c.shufflePos > 0
	}
	return c.queueIdx > 0
}

func (c *Controller) rng() func(int) int {
	if c.randIntn != nil {
		return c.randIntn
	}
	return rand.IntN
}

func (c *Controller) shuffleSliceLocked(items []int) {
	rng := c.rng()
	for i := len(items) - 1; i > 0; i-- {
		j := rng(i + 1)
		items[i], items[j] = items[j], items[i]
	}
}

func (c *Controller) resetShuffleLocked(currentIdx int) {
	c.shuffleHistory = []int{currentIdx}
	c.shufflePos = 0
	if len(c.queue) <= 1 {
		c.shuffleBag = nil
		return
	}
	bag := make([]int, 0, len(c.queue)-1)
	for i := range c.queue {
		if i == currentIdx {
			continue
		}
		bag = append(bag, i)
	}
	c.shuffleSliceLocked(bag)
	c.shuffleBag = bag
}

func (c *Controller) refillShuffleBagLocked(avoidFirstIdx int) {
	n := len(c.queue)
	if n == 0 {
		c.shuffleBag = nil
		return
	}
	bag := make([]int, n)
	for i := range n {
		bag[i] = i
	}
	c.shuffleSliceLocked(bag)
	if n > 1 && avoidFirstIdx >= 0 && bag[0] == avoidFirstIdx {
		rng := c.rng()
		swapIdx := 1 + rng(n-1)
		bag[0], bag[swapIdx] = bag[swapIdx], bag[0]
	}
	c.shuffleBag = bag
}

func (c *Controller) appendShuffleHistoryLocked(idx int) {
	c.shuffleHistory = append(c.shuffleHistory, idx)
	limit := max(1024, len(c.queue)*2)
	if len(c.shuffleHistory) > limit {
		drop := len(c.shuffleHistory) - limit
		c.shuffleHistory = append([]int(nil), c.shuffleHistory[drop:]...)
	}
	c.shufflePos = len(c.shuffleHistory) - 1
}

func (c *Controller) pickShuffleNextLocked() int {
	if len(c.queue) <= 1 {
		return c.queueIdx
	}
	if len(c.shuffleBag) == 0 {
		c.refillShuffleBagLocked(c.queueIdx)
	}
	nextIdx := c.shuffleBag[0]
	c.shuffleBag = c.shuffleBag[1:]
	c.appendShuffleHistoryLocked(nextIdx)
	return nextIdx
}

func (c *Controller) remapShuffleAfterDeleteLocked(removedIdx int) {
	if removedIdx < 0 {
		return
	}
	remappedBag := make([]int, 0, len(c.shuffleBag))
	for _, idx := range c.shuffleBag {
		if idx == removedIdx {
			continue
		}
		if idx > removedIdx {
			idx--
		}
		remappedBag = append(remappedBag, idx)
	}
	c.shuffleBag = remappedBag

	remappedHistory := make([]int, 0, len(c.shuffleHistory))
	newPos := 0
	for i, idx := range c.shuffleHistory {
		if idx == removedIdx {
			if i <= c.shufflePos && len(remappedHistory) > 0 {
				newPos = len(remappedHistory) - 1
			}
			continue
		}
		if idx > removedIdx {
			idx--
		}
		if len(remappedHistory) > 0 && remappedHistory[len(remappedHistory)-1] == idx {
			if i == c.shufflePos {
				newPos = len(remappedHistory) - 1
			}
			continue
		}
		remappedHistory = append(remappedHistory, idx)
		if i <= c.shufflePos {
			newPos = len(remappedHistory) - 1
		}
	}
	c.shuffleHistory = remappedHistory
	if len(c.shuffleHistory) == 0 {
		c.shufflePos = 0
	} else {
		c.shufflePos = newPos
	}
}

// HasNext reports whether there is a subsequent item in the queue.
func (c *Controller) HasNext() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hasNextLocked()
}

// HasPrev reports whether there is a previous item in the queue.
func (c *Controller) HasPrev() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hasPrevLocked()
}

// Next switches to the next video in the queue (or picks the next shuffled video).
func (c *Controller) Next(ctx context.Context) error {
	c.mu.Lock()
	if !c.active || len(c.queue) == 0 {
		c.mu.Unlock()
		return nil
	}
	var targetIdx int
	if c.prefs.EndBehavior == store.EndBehaviorShuffle {
		if len(c.queue) <= 1 {
			c.mu.Unlock()
			return nil
		}
		if c.shufflePos < len(c.shuffleHistory)-1 {
			c.shufflePos++
			targetIdx = c.shuffleHistory[c.shufflePos]
		} else {
			targetIdx = c.pickShuffleNextLocked()
		}
	} else {
		if c.queueIdx >= len(c.queue)-1 {
			c.mu.Unlock()
			return nil
		}
		targetIdx = c.queueIdx + 1
	}
	c.mu.Unlock()

	c.saveProgress(ctx, true)
	return c.openAtIndex(ctx, targetIdx)
}

// Prev switches to the previous video in the queue or shuffle history.
func (c *Controller) Prev(ctx context.Context) error {
	c.mu.Lock()
	if !c.active || len(c.queue) == 0 {
		c.mu.Unlock()
		return nil
	}
	var targetIdx int
	if c.prefs.EndBehavior == store.EndBehaviorShuffle {
		if c.shufflePos <= 0 {
			c.mu.Unlock()
			return nil
		}
		c.shufflePos--
		targetIdx = c.shuffleHistory[c.shufflePos]
	} else {
		if c.queueIdx <= 0 {
			c.mu.Unlock()
			return nil
		}
		targetIdx = c.queueIdx - 1
	}
	c.mu.Unlock()

	c.saveProgress(ctx, true)
	return c.openAtIndex(ctx, targetIdx)
}

// Stop flushes progress, clears active playback state, and stops the backend service.
func (c *Controller) Stop(ctx context.Context) error {
	c.saveProgress(ctx, true)
	c.mu.Lock()
	c.active = false
	c.state = BackendState{}
	c.mu.Unlock()
	if c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, false)
	}
	if c.backend != nil {
		return c.backend.Stop(ctx)
	}
	return nil
}

// DeleteCurrent pauses playback, permanently deletes the current video file, removes it
// from the store/queue, and advances to the next video or stops if the queue is empty.
func (c *Controller) DeleteCurrent(ctx context.Context) (DeleteOutcome, error) {
	c.mu.Lock()
	if !c.active || c.item.ContentURI == "" {
		c.mu.Unlock()
		return DeleteOutcome{}, errors.New("no active video")
	}
	deleter := c.deleter
	if deleter == nil {
		c.mu.Unlock()
		return DeleteOutcome{}, errors.New("file deleter unavailable")
	}
	uri := c.item.ContentURI
	thumbPath := c.item.ThumbPath
	c.mu.Unlock()

	_ = c.Pause(ctx)

	deleted, err := deleter.DeleteVideo(ctx, uri)
	if err != nil || !deleted {
		return DeleteOutcome{Deleted: false}, err
	}

	if c.repo != nil {
		_ = c.repo.DeleteVideoByURI(ctx, uri)
	}
	if thumbPath != "" {
		_ = os.Remove(thumbPath)
	}

	c.mu.Lock()
	removedIdx := -1
	filtered := make([]library.VideoItem, 0, len(c.queue))
	for i, q := range c.queue {
		if q.ContentURI == uri && removedIdx < 0 {
			removedIdx = i
			continue
		}
		filtered = append(filtered, q)
	}
	c.queue = filtered
	if len(c.queue) == 0 {
		c.queueIdx = 0
		c.shuffleHistory = nil
		c.shufflePos = 0
		c.shuffleBag = nil
		c.mu.Unlock()
		_ = c.Stop(ctx)
		return DeleteOutcome{Deleted: true, QueueEmpty: true}, nil
	}

	var nextIdx int
	if c.prefs.EndBehavior == store.EndBehaviorShuffle {
		c.remapShuffleAfterDeleteLocked(removedIdx)
		if len(c.queue) == 1 {
			nextIdx = 0
			c.shuffleBag = nil
			if len(c.shuffleHistory) == 0 || c.shuffleHistory[len(c.shuffleHistory)-1] != 0 {
				c.appendShuffleHistoryLocked(0)
			} else {
				c.shufflePos = len(c.shuffleHistory) - 1
			}
		} else {
			if len(c.shuffleBag) == 0 {
				c.refillShuffleBagLocked(-1)
			}
			nextIdx = c.shuffleBag[0]
			c.shuffleBag = c.shuffleBag[1:]
			c.appendShuffleHistoryLocked(nextIdx)
		}
	} else {
		nextIdx = removedIdx
		if nextIdx < 0 {
			nextIdx = c.queueIdx
		}
		if nextIdx >= len(c.queue) {
			nextIdx = len(c.queue) - 1
		}
		c.resetShuffleLocked(nextIdx)
	}
	c.mu.Unlock()

	if err := c.openAtIndex(ctx, nextIdx); err != nil {
		return DeleteOutcome{Deleted: true, QueueEmpty: false}, err
	}
	return DeleteOutcome{Deleted: true, QueueEmpty: false}, nil
}

// HandleBackendState updates live state, debounces resume persistence, and handles end behavior.
func (c *Controller) HandleBackendState(ctx context.Context, st BackendState) {
	c.mu.Lock()
	if !c.active {
		c.mu.Unlock()
		return
	}
	wasPlaying := c.state.Playing
	c.state = st
	if st.DurationMS > 0 && c.item.DurationMS == 0 {
		c.item.DurationMS = st.DurationMS
	}
	inBg := c.inBackground
	endedNow := st.Ended && !c.endedHandled
	if endedNow {
		c.endedHandled = true
	}
	endBehavior := c.prefs.EndBehavior
	hasNext := c.hasNextLocked()
	queueLen := len(c.queue)
	c.mu.Unlock()

	if c.winCtrl != nil && !inBg && wasPlaying != st.Playing {
		_ = c.winCtrl.SetKeepScreenOn(ctx, st.Playing)
	}

	c.saveProgress(ctx, endedNow || (!st.Playing && wasPlaying))

	if endedNow {
		switch endBehavior {
		case store.EndBehaviorLoop:
			_ = c.SeekTo(ctx, 0)
			_ = c.Play(ctx)
		case store.EndBehaviorNext:
			if hasNext {
				_ = c.Next(ctx)
			}
		case store.EndBehaviorShuffle:
			if queueLen > 1 {
				_ = c.Next(ctx)
			}
		case store.EndBehaviorStop:
		}
	}
}

// HandleRemoteCommand executes commands sent from Android's MediaSession notification or headset.
func (c *Controller) HandleRemoteCommand(ctx context.Context, cmd RemoteCommand, posMS int64) {
	c.mu.Lock()
	step := c.prefs.SeekStepSec
	active := c.active
	c.mu.Unlock()
	if !active {
		return
	}
	switch cmd {
	case RemotePlay:
		_ = c.Play(ctx)
	case RemotePause:
		_ = c.Pause(ctx)
	case RemoteToggle:
		_ = c.TogglePlayPause(ctx)
	case RemoteSeek:
		_ = c.SeekTo(ctx, posMS)
	case RemoteRewind:
		_ = c.SeekRelative(ctx, -step)
	case RemoteFastForward:
		_ = c.SeekRelative(ctx, step)
	case RemoteNext:
		_ = c.Next(ctx)
	case RemotePrev:
		_ = c.Prev(ctx)
	case RemoteStop:
		_ = c.Stop(ctx)
	}
}

// HandleSuspend flushes resume position and detaches video surface or pauses per BackgroundPlay.
func (c *Controller) HandleSuspend(ctx context.Context) {
	c.saveProgress(ctx, true)
	c.mu.Lock()
	c.inBackground = true
	active := c.active
	bgPlay := c.prefs.BackgroundPlay
	c.mu.Unlock()

	if c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, false)
	}
	if !active || c.backend == nil {
		return
	}
	if bgPlay {
		_ = c.backend.OnAppBackground(ctx)
	} else {
		_ = c.backend.Pause(ctx)
	}
}

// HandleResume re-attaches the video surface seamlessly when returning to the foreground.
func (c *Controller) HandleResume(ctx context.Context, onPlayerScreen bool) {
	c.mu.Lock()
	c.inBackground = false
	active := c.active
	playing := c.state.Playing
	c.mu.Unlock()

	if !active {
		return
	}
	if c.backend != nil {
		_ = c.backend.OnAppForeground(ctx)
	}
	if onPlayerScreen && playing && c.winCtrl != nil {
		_ = c.winCtrl.SetKeepScreenOn(ctx, true)
	}
}

// Snapshot returns an immutable view of the active playback item and state for UI rendering.
type Snapshot struct {
	Active      bool
	Item        library.VideoItem
	State       BackendState
	ScaleMode   ScaleMode
	Orientation OrientationMode
	HasNext     bool
	HasPrev     bool
	Preferences store.Preferences
}

// Snapshot reads the current controller snapshot thread-safely.
func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Snapshot{
		Active:      c.active,
		Item:        c.item,
		State:       c.state,
		ScaleMode:   c.scaleMode,
		Orientation: c.orientation,
		HasNext:     c.hasNextLocked(),
		HasPrev:     c.hasPrevLocked(),
		Preferences: c.prefs,
	}
}

func (c *Controller) saveProgress(ctx context.Context, force bool) {
	if c.repo == nil {
		return
	}
	c.mu.Lock()
	if !c.active || c.item.ContentURI == "" {
		c.mu.Unlock()
		return
	}
	now := c.now()
	if !force && !c.lastSaveAt.IsZero() && now.Sub(c.lastSaveAt) < saveDebounce {
		c.mu.Unlock()
		return
	}
	uri := c.item.ContentURI
	pos := c.state.PositionMS
	dur := c.state.DurationMS
	if dur <= 0 {
		dur = c.item.DurationMS
	}
	completed := c.state.Ended || (dur > 0 && dur-pos < resumeThresholdMS)
	if pos < resumeThresholdMS && !completed {
		// Still near start: record 0 unless completed.
		pos = 0
	}
	c.lastSaveAt = now
	c.mu.Unlock()

	_ = c.repo.UpsertPlaybackState(ctx, store.PlaybackState{
		ContentURI:   uri,
		PositionMS:   pos,
		DurationMS:   dur,
		LastPlayedAt: now.UnixMilli(),
		Completed:    completed,
	})
}
