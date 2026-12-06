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
	calls atomic.Int32
	fn    func(uri, key string) (string, error)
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
func (p *thumbStubProvider) ExtractMetadata(context.Context, string) (androidmedia.VideoMetadata, error) {
	return androidmedia.VideoMetadata{}, nil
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
