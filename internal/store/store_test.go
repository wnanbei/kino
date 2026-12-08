package store

import (
	"context"
	"strings"
	"testing"
)

func TestMemoryRepository(t *testing.T) {
	repo := NewMemoryStore()
	defer repo.Close()
	runRepositoryTests(t, repo)
}

func TestSQLiteRepository(t *testing.T) {
	if err := sqliteNativeAvailable(); err != nil && strings.Contains(err.Error(), "mygo native build") {
		t.Skip(err)
	}
	repo, err := OpenSQLite(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("OpenSQLite: %v", err)
	}
	defer repo.Close()
	runRepositoryTests(t, repo)
}

func runRepositoryTests(t *testing.T, repo Repository) {
	t.Helper()
	ctx := context.Background()

	// 1. Default preferences
	prefs, err := repo.GetPreferences(ctx)
	if err != nil {
		t.Fatalf("GetPreferences default: %v", err)
	}
	if prefs.SeekStepSec != 10 || !prefs.BackgroundPlay || !prefs.CenterDoubleTapToggle || prefs.EndBehavior != EndBehaviorNext || prefs.ThemeMode != ThemeSystem || prefs.SortField != SortByModified || prefs.SortDirection != SortDesc {
		t.Fatalf("unexpected default prefs: %+v", prefs)
	}

	// Save and reload preferences
	wantPrefs := Preferences{
		SeekStepSec:           15,
		BackgroundPlay:        false,
		CenterDoubleTapToggle: false,
		DefaultRate:           1.25,
		EndBehavior:           EndBehaviorShuffle,
		ThemeMode:             ThemeLight,
		SortField:             SortByCaptured,
		SortDirection:         SortAsc,
	}
	if err := repo.SavePreferences(ctx, wantPrefs); err != nil {
		t.Fatalf("SavePreferences: %v", err)
	}
	gotPrefs, err := repo.GetPreferences(ctx)
	if err != nil {
		t.Fatalf("GetPreferences after save: %v", err)
	}
	if gotPrefs != wantPrefs {
		t.Fatalf("got prefs %+v, want %+v", gotPrefs, wantPrefs)
	}

	// 2. Source CRUD and unique URI/bucket upsert
	src1 := Source{
		ID:          "src-1",
		Kind:        SourceFolder,
		URIOrBucket: "content://tree/movies",
		DisplayName: "Movies",
		Status:      SourceOK,
		AddedAt:     1000,
	}
	src2 := Source{
		ID:          "src-2",
		Kind:        SourceAlbum,
		URIOrBucket: "bucket-42",
		DisplayName: "Camera",
		SortOrder:   1,
		Status:      SourceOK,
		AddedAt:     2000,
	}
	if err := repo.UpsertSource(ctx, src1); err != nil {
		t.Fatalf("UpsertSource src1: %v", err)
	}
	if err := repo.UpsertSource(ctx, src2); err != nil {
		t.Fatalf("UpsertSource src2: %v", err)
	}

	// Re-upserting same uri_or_bucket updates metadata cleanly.
	src1Updated := src1
	src1Updated.ID = "src-ignored-duplicate"
	src1Updated.DisplayName = "Films"
	src1Updated.IncludeSubfolders = true
	if err := repo.UpsertSource(ctx, src1Updated); err != nil {
		t.Fatalf("UpsertSource duplicate uri: %v", err)
	}

	sources, err := repo.ListSources(ctx)
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("expected 2 sources, got %d", len(sources))
	}
	if sources[0].ID != "src-1" || sources[0].DisplayName != "Films" || !sources[0].IncludeSubfolders {
		t.Fatalf("unexpected updated source[0]: %+v", sources[0])
	}

	if err := repo.UpdateSourceStatus(ctx, "src-1", SourceRevoked); err != nil {
		t.Fatalf("UpdateSourceStatus: %v", err)
	}
	sources, _ = repo.ListSources(ctx)
	if sources[0].Status != SourceRevoked {
		t.Fatalf("expected revoked status, got %s", sources[0].Status)
	}

	// 3. Video sync + metadata/thumb updates + playback state preservation on cascade delete
	v1 := Video{
		ID:         "v-1",
		SourceID:   "src-1",
		ContentURI: "content://tree/movies/a.mp4",
		Title:      "a.mp4",
		DurationMS: 60000,
		Width:      1920,
		Height:     1080,
		SizeBytes:  1024,
		ModifiedAt: 500,
		CapturedAt: 450,
	}
	v2 := Video{
		ID:         "v-2",
		SourceID:   "src-1",
		ContentURI: "content://tree/movies/b.mp4",
		Title:      "b.mp4",
		SizeBytes:  2048,
		ModifiedAt: 600,
	}
	v3 := Video{
		ID:         "v-3",
		SourceID:   "src-2",
		ContentURI: "content://media/external/video/media/3",
		Title:      "clip.mp4",
		DurationMS: 12000,
		SizeBytes:  512,
		ModifiedAt: 700,
	}
	if err := repo.SyncSourceVideos(ctx, "src-1", []Video{v1, v2}, nil); err != nil {
		t.Fatalf("SyncSourceVideos src-1: %v", err)
	}
	if err := repo.SyncSourceVideos(ctx, "src-2", []Video{v3}, nil); err != nil {
		t.Fatalf("SyncSourceVideos src-2: %v", err)
	}

	if err := repo.UpdateVideoThumb(ctx, v1.ContentURI, "/cache/thumbs/v1.jpg"); err != nil {
		t.Fatalf("UpdateVideoThumb: %v", err)
	}
	if err := repo.UpdateVideoMeta(ctx, v2.ContentURI, 45000, 1280, 720, 420); err != nil {
		t.Fatalf("UpdateVideoMeta: %v", err)
	}
	// Updating only captured_at must preserve previously stored duration and dimensions.
	if err := repo.UpdateVideoMeta(ctx, v2.ContentURI, 0, 0, 0, 430); err != nil {
		t.Fatalf("UpdateVideoMeta capturedAt only: %v", err)
	}
	src1VideosBefore, _ := repo.ListVideos(ctx, "src-1")
	for _, vid := range src1VideosBefore {
		if vid.ContentURI == v2.ContentURI && (vid.DurationMS != 45000 || vid.Width != 1280 || vid.CapturedAt != 430) {
			t.Fatalf("expected UpdateVideoMeta to preserve duration/width and update capturedAt=430, got %+v", vid)
		}
	}

	// Upsert v1 again with empty thumb_path, zero duration, and zero captured_at; existing values should survive.
	v1Refresh := v1
	v1Refresh.DurationMS = 0
	v1Refresh.CapturedAt = 0
	v1Refresh.ThumbPath = ""
	v1Refresh.SizeBytes = 1025
	if err := repo.SyncSourceVideos(ctx, "src-1", []Video{v1Refresh}, []string{v2.ContentURI}); err != nil {
		t.Fatalf("SyncSourceVideos refresh: %v", err)
	}

	src1Videos, err := repo.ListVideos(ctx, "src-1")
	if err != nil {
		t.Fatalf("ListVideos src-1: %v", err)
	}
	if len(src1Videos) != 1 || src1Videos[0].ThumbPath != "/cache/thumbs/v1.jpg" || src1Videos[0].DurationMS != 60000 || src1Videos[0].CapturedAt != 450 || src1Videos[0].SizeBytes != 1025 {
		t.Fatalf("unexpected refreshed src-1 videos: %+v", src1Videos)
	}

	// Playback state recorded for v1
	if err := repo.UpsertPlaybackState(ctx, PlaybackState{
		ContentURI:   v1.ContentURI,
		PositionMS:   15000,
		DurationMS:   60000,
		LastPlayedAt: 9999,
	}); err != nil {
		t.Fatalf("UpsertPlaybackState: %v", err)
	}

	// Deleting src-1 removes src-1 videos, keeps src-2 videos and playback_state!
	if err := repo.DeleteSource(ctx, "src-1"); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	allVideos, err := repo.ListVideos(ctx, "")
	if err != nil {
		t.Fatalf("ListVideos all: %v", err)
	}
	if len(allVideos) != 1 || allVideos[0].SourceID != "src-2" {
		t.Fatalf("expected only src-2 video after delete, got %+v", allVideos)
	}
	states, err := repo.GetPlaybackStates(ctx)
	if err != nil {
		t.Fatalf("GetPlaybackStates: %v", err)
	}
	if st, ok := states[v1.ContentURI]; !ok || st.PositionMS != 15000 {
		t.Fatalf("expected playback_state preserved after source delete, got %+v", states)
	}

	// DeleteVideoByURI deletes v3 and its playback state while keeping other playback states.
	if err := repo.UpsertPlaybackState(ctx, PlaybackState{
		ContentURI:   v3.ContentURI,
		PositionMS:   4000,
		DurationMS:   12000,
		LastPlayedAt: 10000,
	}); err != nil {
		t.Fatalf("UpsertPlaybackState v3: %v", err)
	}
	if err := repo.DeleteVideoByURI(ctx, v3.ContentURI); err != nil {
		t.Fatalf("DeleteVideoByURI v3: %v", err)
	}
	allVideos, err = repo.ListVideos(ctx, "")
	if err != nil || len(allVideos) != 0 {
		t.Fatalf("expected 0 videos after DeleteVideoByURI, got %+v, err=%v", allVideos, err)
	}
	states, err = repo.GetPlaybackStates(ctx)
	if err != nil {
		t.Fatalf("GetPlaybackStates after DeleteVideoByURI: %v", err)
	}
	if _, exists := states[v3.ContentURI]; exists {
		t.Fatalf("expected v3 playback state deleted, got %+v", states)
	}
	if _, ok := states[v1.ContentURI]; !ok {
		t.Fatalf("expected v1 playback state untouched, got %+v", states)
	}
}
