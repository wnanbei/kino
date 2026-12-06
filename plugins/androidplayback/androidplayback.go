package androidplayback

import (
	"context"
	"encoding/json"

	"github.com/egoist/mygo"

	"github.com/wnanbei/kino/internal/player"
)

const pluginID = "androidplayback"

// SurfaceView hosts the Android TextureView under Go's GPU SurfaceView via ui.WebView.
type SurfaceView = mygo.PluginView

// NewSurfaceView allocates a native kinoplayer PluginView on mobile hosts.
func NewSurfaceView(win *mygo.Window) (*SurfaceView, error) {
	return mygo.NewPluginView(win, "kinoplayer", nil)
}

// Client implements player.Backend over the Android Media3 playback plugin.
type Client struct{}

// NewClient constructs a Client bound to the androidplayback native plugin.
func NewClient() *Client {
	return &Client{}
}

// Available reports whether the current platform supports native mobile plugins.
func (c *Client) Available() bool {
	return mygo.Native(pluginID).Available()
}

func (c *Client) Open(ctx context.Context, req player.OpenRequest) error {
	return mygo.Native(pluginID).Call(ctx, "open", map[string]any{
		"contentUri":     req.ContentURI,
		"title":          req.Title,
		"sourceName":     req.SourceName,
		"thumbPath":      req.ThumbPath,
		"startPosMs":     req.StartPosMS,
		"rate":           req.Rate,
		"autoPlay":       req.AutoPlay,
		"hasNext":        req.HasNext,
		"hasPrev":        req.HasPrev,
		"scaleMode":      string(req.ScaleMode),
		"seekStepSec":    req.SeekStepSec,
		"backgroundPlay": req.BackgroundPlay,
	}, nil)
}

func (c *Client) Play(ctx context.Context) error {
	return mygo.Native(pluginID).Call(ctx, "play", nil, nil)
}

func (c *Client) Pause(ctx context.Context) error {
	return mygo.Native(pluginID).Call(ctx, "pause", nil, nil)
}

func (c *Client) SeekTo(ctx context.Context, posMS int64) error {
	return mygo.Native(pluginID).Call(ctx, "seekTo", map[string]any{
		"positionMs": posMS,
	}, nil)
}

func (c *Client) SetRate(ctx context.Context, rate float64) error {
	return mygo.Native(pluginID).Call(ctx, "setRate", map[string]any{
		"rate": rate,
	}, nil)
}

func (c *Client) SetScaleMode(ctx context.Context, mode player.ScaleMode) error {
	return mygo.Native(pluginID).Call(ctx, "setScaleMode", map[string]any{
		"mode": string(mode),
	}, nil)
}

func (c *Client) SetSeekStep(ctx context.Context, sec int) error {
	return mygo.Native(pluginID).Call(ctx, "setSeekStep", map[string]any{
		"sec": sec,
	}, nil)
}

func (c *Client) SetBackgroundPlay(ctx context.Context, enabled bool) error {
	return mygo.Native(pluginID).Call(ctx, "setBackgroundPlay", map[string]any{
		"enabled": enabled,
	}, nil)
}

func (c *Client) OnAppBackground(ctx context.Context) error {
	return mygo.Native(pluginID).Call(ctx, "onBackground", nil, nil)
}

func (c *Client) OnAppForeground(ctx context.Context) error {
	return mygo.Native(pluginID).Call(ctx, "onForeground", nil, nil)
}

func (c *Client) Stop(ctx context.Context) error {
	return mygo.Native(pluginID).Call(ctx, "stop", nil, nil)
}

// OnState subscribes to live playback state updates emitted by ExoPlayer.
func (c *Client) OnState(fn func(player.BackendState)) func() {
	return mygo.Native(pluginID).On("state", func(data []byte) {
		var raw struct {
			Ready      bool    `json:"ready"`
			Playing    bool    `json:"playing"`
			Ended      bool    `json:"ended"`
			PositionMS int64   `json:"positionMs"`
			DurationMS int64   `json:"durationMs"`
			Width      int     `json:"width"`
			Height     int     `json:"height"`
			Rate       float64 `json:"rate"`
			Error      string  `json:"error"`
		}
		if json.Unmarshal(data, &raw) != nil {
			return
		}
		fn(player.BackendState{
			Ready:      raw.Ready,
			Playing:    raw.Playing,
			Ended:      raw.Ended,
			PositionMS: raw.PositionMS,
			DurationMS: raw.DurationMS,
			Width:      raw.Width,
			Height:     raw.Height,
			Rate:       raw.Rate,
			Error:      raw.Error,
		})
	})
}

// OnRemoteCommand subscribes to lockscreen / notification media commands.
func (c *Client) OnRemoteCommand(fn func(cmd player.RemoteCommand, posMS int64)) func() {
	return mygo.Native(pluginID).On("remoteCommand", func(data []byte) {
		var raw struct {
			Command    string `json:"command"`
			PositionMS int64  `json:"positionMs"`
		}
		if json.Unmarshal(data, &raw) != nil || raw.Command == "" {
			return
		}
		fn(player.RemoteCommand(raw.Command), raw.PositionMS)
	})
}

// OnOpenPlayer subscribes to notification taps requesting the PlayerView.
func (c *Client) OnOpenPlayer(fn func()) func() {
	return mygo.Native(pluginID).On("openPlayer", func([]byte) {
		fn()
	})
}
