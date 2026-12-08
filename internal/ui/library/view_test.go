package library

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

type stubProvider struct {
	albums []androidmedia.PhotoAlbum
}

func (s *stubProvider) PickFolder(context.Context) (androidmedia.PickedFolder, error) {
	return androidmedia.PickedFolder{Cancelled: true}, nil
}
func (s *stubProvider) ListFolderVideos(context.Context, string, bool) (androidmedia.FolderScanResult, error) {
	return androidmedia.FolderScanResult{}, nil
}
func (s *stubProvider) RequestVideoPermission(context.Context) (androidmedia.PermissionStatus, error) {
	return androidmedia.PermissionGranted, nil
}
func (s *stubProvider) ListPhotoAlbums(context.Context) ([]androidmedia.PhotoAlbum, error) {
	return s.albums, nil
}
func (s *stubProvider) ListAlbumVideos(context.Context, string) ([]androidmedia.ScannedVideo, error) {
	return nil, nil
}
func (s *stubProvider) GetThumbnail(context.Context, string, string) (string, error) {
	return "", nil
}
func (s *stubProvider) ExtractMetadata(context.Context, string) (androidmedia.VideoMetadata, error) {
	return androidmedia.VideoMetadata{}, nil
}
func (s *stubProvider) MoveTaskToBack(context.Context) error { return nil }

func TestLibraryViewEmptyAndAddSourceSheet(t *testing.T) {
	repo := store.NewMemoryStore()
	svc := library.NewService(repo, &stubProvider{})
	v := NewView(svc, nil, nil)

	tt := ui.NewTester(v.View, 412, 860)
	texts := tt.Texts()
	if !slices.Contains(texts, "添加文件夹或相册") {
		t.Fatalf("expected empty-state CTA in %v", texts)
	}

	if err := tt.Click("添加文件夹或相册"); err != nil {
		t.Fatalf("Click CTA: %v", err)
	}
	tt.Frame()
	if !v.addSourceOpen {
		t.Fatalf("expected addSourceOpen to become true")
	}
	texts = tt.Texts()
	if !slices.Contains(texts, "选择本地文件夹") || !slices.Contains(texts, "从系统相册挑选") {
		t.Fatalf("expected add source options in %v", texts)
	}
}

func settleSheet(tt *ui.Tester) {
	tt.Frame()
	for range 60 {
		tt.Advance(16 * time.Millisecond)
	}
	tt.Frame()
}

func TestLibraryViewFilterAndRemoveSource(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertSource(ctx, store.Source{
		ID:          "src-folder",
		Kind:        store.SourceFolder,
		URIOrBucket: "content://tree/lectures",
		DisplayName: "Lectures",
		Status:      store.SourceOK,
		AddedAt:     1,
	})
	_ = repo.UpsertSource(ctx, store.Source{
		ID:          "src-album",
		Kind:        store.SourceAlbum,
		URIOrBucket: "bucket-99",
		DisplayName: "Camera",
		SortOrder:   1,
		Status:      store.SourceOK,
		AddedAt:     2,
	})
	_ = repo.SyncSourceVideos(ctx, "src-folder", []store.Video{
		{ID: "v1", SourceID: "src-folder", ContentURI: "u1", Title: "lecture_01.mp4", DurationMS: 65000, ModifiedAt: 200},
	}, nil)
	_ = repo.SyncSourceVideos(ctx, "src-album", []store.Video{
		{ID: "v2", SourceID: "src-album", ContentURI: "u2", Title: "camera_01.mp4", DurationMS: 12000, ModifiedAt: 100},
	}, nil)

	svc := library.NewService(repo, &stubProvider{})
	v := NewView(svc, nil, nil)
	snap, err := svc.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	v.SetSnapshot(snap)

	tt := ui.NewTester(v.View, 412, 860)
	texts := tt.Texts()
	if !slices.Contains(texts, "lecture_01.mp4") || !slices.Contains(texts, "camera_01.mp4") {
		t.Fatalf("expected both videos in initial All view, got %v", texts)
	}
	// Top bar and sort controls must be square icon buttons (no text CTA "+ 添加").
	if slices.Contains(texts, "+ 添加") {
		t.Fatalf("did not expect text button '+ 添加' in %v", texts)
	}
	for _, tc := range []struct {
		label string
		size  float32
	}{
		{"刷新", 36},
		{"添加媒体源", 36},
		{"设置", 36},
		{"排序", 32},
	} {
		rect, ok := tt.Find(tc.label)
		if !ok {
			t.Fatalf("expected accessible icon button %q", tc.label)
		}
		if rect.W != tc.size || rect.H != tc.size {
			t.Fatalf("expected %q to be a %vx%v icon button, got %+v", tc.label, tc.size, tc.size, rect)
		}
	}

	// Switch filter pill to Lectures.
	if err := tt.Click("Lectures"); err != nil {
		t.Fatalf("Click pill Lectures: %v", err)
	}
	tt.Frame()
	texts = tt.Texts()
	if !slices.Contains(texts, "lecture_01.mp4") || slices.Contains(texts, "camera_01.mp4") {
		t.Fatalf("expected only lecture_01.mp4 when filtered by Lectures, got %v", texts)
	}

	// Open settings sheet and remove Lectures.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("Click 设置: %v", err)
	}
	settleSheet(tt)
	if !v.settingsOpen {
		t.Fatalf("expected settings sheet to open")
	}
	if err := tt.Click("移除"); err != nil {
		t.Fatalf("Click 移除: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	removed := false
	for time.Now().Before(deadline) {
		tt.Frame()
		if !slices.Contains(tt.Texts(), "Lectures") {
			removed = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !removed || len(v.sources) != 1 || v.sources[0].ID != "src-album" {
		t.Fatalf("expected only src-album remaining, got %+v", v.sources)
	}
}

func TestLibraryViewSortingAndPersistence(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	_ = repo.UpsertSource(ctx, store.Source{
		ID:          "src-1",
		Kind:        store.SourceFolder,
		URIOrBucket: "content://tree/mix",
		DisplayName: "Mix",
		Status:      store.SourceOK,
		AddedAt:     1,
	})
	_ = repo.SyncSourceVideos(ctx, "src-1", []store.Video{
		{ID: "v1", SourceID: "src-1", ContentURI: "u1", Title: "zeta.mp4", DurationMS: 300000, SizeBytes: 100, ModifiedAt: 100, CapturedAt: 500},
		{ID: "v2", SourceID: "src-1", ContentURI: "u2", Title: "alpha.mp4", DurationMS: 100000, SizeBytes: 500, ModifiedAt: 300, CapturedAt: 0}, // fallback to ModifiedAt=300
		{ID: "v3", SourceID: "src-1", ContentURI: "u3", Title: "mid.mp4", DurationMS: 200000, SizeBytes: 250, ModifiedAt: 200, CapturedAt: 400},
	}, nil)

	svc := library.NewService(repo, &stubProvider{})
	v := NewView(svc, nil, nil)
	snap, err := svc.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	v.SetSnapshot(snap)

	tt := ui.NewTester(v.View, 412, 860)
	// Default: ModifiedAt DESC -> alpha (300), mid (200), zeta (100).
	assertOrder := func(want []string) {
		t.Helper()
		texts := tt.Texts()
		pos := make([]int, len(want))
		for i, w := range want {
			idx := slices.Index(texts, w)
			if idx < 0 {
				t.Fatalf("missing %q in texts %v", w, texts)
			}
			pos[i] = idx
		}
		for i := 1; i < len(pos); i++ {
			if pos[i] <= pos[i-1] {
				t.Fatalf("unexpected order for %v in texts %v", want, texts)
			}
		}
	}
	assertOrder([]string{"alpha.mp4", "mid.mp4", "zeta.mp4"})

	// Open sort sheet via icon button.
	if err := tt.Click("排序"); err != nil {
		t.Fatalf("Click 排序: %v", err)
	}
	settleSheet(tt)
	if !v.sortSheetOpen {
		t.Fatalf("expected sortSheetOpen=true")
	}

	// Switch to 正序 (ModifiedAt ASC -> zeta, mid, alpha).
	if err := tt.Click("正序"); err != nil {
		t.Fatalf("Click 正序: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"zeta.mp4", "mid.mp4", "alpha.mp4"})

	// Switch to 文件名称 (Title ASC -> alpha, mid, zeta).
	if err := tt.Click("文件名称"); err != nil {
		t.Fatalf("Click 文件名称: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"alpha.mp4", "mid.mp4", "zeta.mp4"})

	// Switch to 视频时长 + 倒序 (Duration DESC -> zeta 300s, mid 200s, alpha 100s).
	if err := tt.Click("视频时长"); err != nil {
		t.Fatalf("Click 视频时长: %v", err)
	}
	if err := tt.Click("倒序"); err != nil {
		t.Fatalf("Click 倒序: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"zeta.mp4", "mid.mp4", "alpha.mp4"})

	// Switch to 文件大小 + 正序 (Size ASC -> zeta 100B, mid 250B, alpha 500B).
	if err := tt.Click("文件大小"); err != nil {
		t.Fatalf("Click 文件大小: %v", err)
	}
	if err := tt.Click("正序"); err != nil {
		t.Fatalf("Click 正序: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"zeta.mp4", "mid.mp4", "alpha.mp4"})

	// Switch to 拍摄时间 + 倒序 (CapturedAt DESC: zeta 500, mid 400, alpha fallback 300).
	if err := tt.Click("拍摄时间"); err != nil {
		t.Fatalf("Click 拍摄时间: %v", err)
	}
	if err := tt.Click("倒序"); err != nil {
		t.Fatalf("Click 倒序: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"zeta.mp4", "mid.mp4", "alpha.mp4"})

	// Switch to 拍摄时间 + 正序 (alpha 300, mid 400, zeta 500).
	if err := tt.Click("正序"); err != nil {
		t.Fatalf("Click 正序: %v", err)
	}
	tt.Frame()
	assertOrder([]string{"alpha.mp4", "mid.mp4", "zeta.mp4"})

	// Verify persisted preferences.
	deadline := time.Now().Add(time.Second)
	var saved store.Preferences
	for time.Now().Before(deadline) {
		saved, _ = repo.GetPreferences(ctx)
		if saved.SortField == store.SortByCaptured && saved.SortDirection == store.SortAsc {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if saved.SortField != store.SortByCaptured || saved.SortDirection != store.SortAsc {
		t.Fatalf("expected SortByCaptured + SortAsc persisted, got %+v", saved)
	}
}

func TestLibraryViewThemeModesAndSettings(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	svc := library.NewService(repo, &stubProvider{})
	v := NewView(svc, nil, nil)

	var prefChanges []store.Preferences
	v.OnPreferencesChanged = func(p store.Preferences) {
		prefChanges = append(prefChanges, p)
	}

	var resolvedDark bool
	tt := ui.NewTester(func(c *ui.Context) {
		v.View(c)
		resolvedDark = c.Theme().Dark
	}, 412, 860)

	// ThemeSystem follows system dark/light toggles.
	tt.SetDark(false)
	tt.Frame()
	if resolvedDark {
		t.Fatalf("expected light theme when ThemeSystem and system is light")
	}
	tt.SetDark(true)
	tt.Frame()
	if !resolvedDark {
		t.Fatalf("expected dark theme when ThemeSystem and system is dark")
	}

	// Open settings: appearance options present, EndBehavior removed.
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("Click 设置: %v", err)
	}
	settleSheet(tt)
	texts := tt.Texts()
	for _, want := range []string{"外观", "跟随系统", "浅色", "深色"} {
		if !slices.Contains(texts, want) {
			t.Fatalf("expected %q in settings texts %v", want, texts)
		}
	}
	if slices.Contains(texts, "播放完成后") {
		t.Fatalf("did not expect 播放完成后 in settings texts %v", texts)
	}

	// Switch explicitly to 浅色 even while system is dark.
	if err := tt.Click("浅色"); err != nil {
		t.Fatalf("Click 浅色: %v", err)
	}
	tt.Frame()
	if resolvedDark {
		t.Fatalf("expected resolved light theme after clicking 浅色")
	}
	if len(prefChanges) == 0 || prefChanges[len(prefChanges)-1].ThemeMode != store.ThemeLight {
		t.Fatalf("expected ThemeLight in OnPreferencesChanged, got %+v", prefChanges)
	}

	// Switch explicitly to 深色 even while system is light.
	tt.SetDark(false)
	if err := tt.Click("深色"); err != nil {
		t.Fatalf("Click 深色: %v", err)
	}
	tt.Frame()
	if !resolvedDark {
		t.Fatalf("expected resolved dark theme after clicking 深色")
	}

	deadline := time.Now().Add(time.Second)
	var saved store.Preferences
	for time.Now().Before(deadline) {
		saved, _ = repo.GetPreferences(ctx)
		if saved.ThemeMode == store.ThemeDark {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if saved.ThemeMode != store.ThemeDark {
		t.Fatalf("expected ThemeDark persisted, got %+v", saved)
	}
}
