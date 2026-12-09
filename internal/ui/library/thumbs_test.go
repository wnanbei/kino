package library

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

type thumbStubProvider struct {
	calls     atomic.Int32
	metaCalls atomic.Int32
	fn        func(uri, key string) (string, error)
	metaFn    func(uri string) (androidmedia.VideoMetadata, error)
}

func (p *thumbStubProvider) PickFolder(context.Context) (androidmedia.PickedFolder, error) {
	return androidmedia.PickedFolder{Cancelled: true}, nil
}
func (p *thumbStubProvider) ListFolderVideos(context.Context, string, bool) (androidmedia.FolderScanResult, error) {
	return androidmedia.FolderScanResult{}, nil
}
func (p *thumbStubProvider) RequestVideoPermission(context.Context) (androidmedia.PermissionStatus, error) {
	return androidmedia.PermissionGranted, nil
}
func (p *thumbStubProvider) ListPhotoAlbums(context.Context) ([]androidmedia.PhotoAlbum, error) {
	return nil, nil
}
func (p *thumbStubProvider) ListAlbumVideos(context.Context, string) ([]androidmedia.ScannedVideo, error) {
	return nil, nil
}
func (p *thumbStubProvider) GetThumbnail(_ context.Context, contentURI, cacheKey string) (string, error) {
	p.calls.Add(1)
	if p.fn != nil {
		return p.fn(contentURI, cacheKey)
	}
	return "", nil
}
func (p *thumbStubProvider) ExtractMetadata(_ context.Context, uri string) (androidmedia.VideoMetadata, error) {
	p.metaCalls.Add(1)
	if p.metaFn != nil {
		return p.metaFn(uri)
	}
	return androidmedia.VideoMetadata{}, nil
}
func (p *thumbStubProvider) DeleteVideos(_ context.Context, uris []string) (androidmedia.BatchDeleteResult, error) {
	return androidmedia.BatchDeleteResult{DeletedURIs: append([]string(nil), uris...)}, nil
}
func (p *thumbStubProvider) MoveTaskToBack(context.Context) error { return nil }

func writeTestJPEG(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			img.SetRGBA(x, y, color.RGBA{R: 220, G: 120, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatalf("encode test jpeg: %v", err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write test jpeg: %v", err)
	}
	return p
}

func TestThumbManagerLoadAndResetFailedRetry(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	src := store.Source{ID: "src-1", Kind: store.SourceAlbum, URIOrBucket: "b1", DisplayName: "mv", Status: store.SourceOK}
	if err := repo.UpsertSource(ctx, src); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if err := repo.SyncSourceVideos(ctx, src.ID, []store.Video{{
		ID:         "v1",
		SourceID:   src.ID,
		ContentURI: "content://media/external/video/media/100",
		Title:      "sample.mp4",
		DurationMS: 5000,
	}}, nil); err != nil {
		t.Fatalf("SyncSourceVideos: %v", err)
	}

	jpgPath := writeTestJPEG(t, t.TempDir(), "cover.jpg")
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	prov := &thumbStubProvider{
		fn: func(uri, key string) (string, error) {
			if shouldFail.Load() {
				return "", errors.New("temporary decode error")
			}
			return jpgPath, nil
		},
	}
	svc := library.NewService(repo, prov)

	var (
		mu       sync.Mutex
		loadedTo string
	)
	tm := NewThumbManager(svc, prov, func(uri, thumbPath string, _ androidmedia.VideoMetadata) {
		mu.Lock()
		loadedTo = thumbPath
		mu.Unlock()
	})

	// First attempt fails and records URI in failed set.
	if bmp := tm.Get("content://media/external/video/media/100", "", false); bmp != nil {
		t.Fatalf("expected nil before async load")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tm.mu.Lock()
		failed := tm.failed["content://media/external/video/media/100"]
		inFlight := tm.inFlight["content://media/external/video/media/100"]
		tm.mu.Unlock()
		if failed && !inFlight {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if prov.calls.Load() != 1 {
		t.Fatalf("expected 1 provider call, got %d", prov.calls.Load())
	}

	// Without ResetFailed, repeated Get should not re-query failed URI.
	if bmp := tm.Get("content://media/external/video/media/100", "", false); bmp != nil {
		t.Fatalf("expected nil for failed URI")
	}
	if prov.calls.Load() != 1 {
		t.Fatalf("expected failed URI skipped before ResetFailed, got %d calls", prov.calls.Load())
	}

	// Allow success and ResetFailed -> retry succeeds, persists path, decodes bitmap.
	shouldFail.Store(false)
	tm.ResetFailed()
	if bmp := tm.Get("content://media/external/video/media/100", "", false); bmp != nil {
		t.Fatalf("expected nil immediately on retry schedule")
	}

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if bmp := tm.Get("content://media/external/video/media/100", "", false); bmp != nil {
			mu.Lock()
			gotPath := loadedTo
			mu.Unlock()
			if gotPath != jpgPath {
				t.Fatalf("expected onLoaded path %q, got %q", jpgPath, gotPath)
			}
			vids, _ := repo.ListVideos(ctx, "")
			if len(vids) != 1 || vids[0].ThumbPath != jpgPath {
				t.Fatalf("expected persisted ThumbPath %q, got %+v", jpgPath, vids)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for retried thumbnail bitmap")
}

func TestThumbManagerMetaProbeCapturedAtAndDedupe(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	src := store.Source{ID: "src-1", Kind: store.SourceFolder, URIOrBucket: "content://tree/cam", DisplayName: "Cam", Status: store.SourceOK}
	_ = repo.UpsertSource(ctx, src)
	_ = repo.SyncSourceVideos(ctx, src.ID, []store.Video{
		{ID: "v1", SourceID: src.ID, ContentURI: "u-cap", Title: "cap.mp4", DurationMS: 12000},
		{ID: "v2", SourceID: src.ID, ContentURI: "u-nodate", Title: "nodate.mp4", DurationMS: 9000},
	}, nil)

	jpgPath := writeTestJPEG(t, t.TempDir(), "thumb.jpg")
	prov := &thumbStubProvider{
		fn: func(uri, key string) (string, error) { return jpgPath, nil },
		metaFn: func(uri string) (androidmedia.VideoMetadata, error) {
			if uri == "u-cap" {
				return androidmedia.VideoMetadata{CapturedAt: 1700000000000}, nil
			}
			return androidmedia.VideoMetadata{}, nil
		},
	}
	svc := library.NewService(repo, prov)

	var (
		mu         sync.Mutex
		loadedMeta = make(map[string]androidmedia.VideoMetadata)
	)
	tm := NewThumbManager(svc, prov, func(uri, _ string, meta androidmedia.VideoMetadata) {
		mu.Lock()
		loadedMeta[uri] = meta
		mu.Unlock()
	})

	// First Get loads thumb AND probes metadata (with existing thumb cached, or fresh load).
	tm.Get("u-cap", jpgPath, true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := loadedMeta["u-cap"].CapturedAt
		mu.Unlock()
		if got == 1700000000000 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	vids, _ := repo.ListVideos(ctx, src.ID)
	for _, v := range vids {
		if v.ContentURI == "u-cap" {
			if v.CapturedAt != 1700000000000 || v.DurationMS != 12000 {
				t.Fatalf("expected CapturedAt=1700000000000 and preserved DurationMS=12000, got %+v", v)
			}
		}
	}

	// Video without capture date is probed once; subsequent Get(needMeta=true) does not re-probe.
	tm.Get("u-nodate", jpgPath, true)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tm.mu.Lock()
		probed := tm.metaProbed["u-nodate"]
		inFlight := tm.inFlight["u-nodate"]
		tm.mu.Unlock()
		if probed && !inFlight {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	callsAfterFirst := prov.metaCalls.Load()
	// Repeated Get on cached bitmap with needMeta=true should NOT call ExtractMetadata again.
	if bmp := tm.Get("u-nodate", jpgPath, true); bmp == nil {
		t.Fatalf("expected cached bitmap for u-nodate")
	}
	time.Sleep(30 * time.Millisecond)
	if prov.metaCalls.Load() != callsAfterFirst {
		t.Fatalf("expected no repeated meta probe for u-nodate; calls %d -> %d", callsAfterFirst, prov.metaCalls.Load())
	}
}
