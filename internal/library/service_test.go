package library

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

type fakeProvider struct {
	pickFolderRes   androidmedia.PickedFolder
	pickFolderErr   error
	folderScans     map[string]androidmedia.FolderScanResult
	folderErrors    map[string]error
	permStatus      androidmedia.PermissionStatus
	permErr         error
	albums          []androidmedia.PhotoAlbum
	albumsErr       error
	albumVideos     map[string][]androidmedia.ScannedVideo
	albumErrors     map[string]error
	thumbs          map[string]string
	metas           map[string]androidmedia.VideoMetadata
	deletedURIs     []string
	deleteBatchRes  *androidmedia.BatchDeleteResult
	deleteBatchErr  error
	movedTaskToBack bool
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{
		folderScans:  make(map[string]androidmedia.FolderScanResult),
		folderErrors: make(map[string]error),
		albumVideos:  make(map[string][]androidmedia.ScannedVideo),
		albumErrors:  make(map[string]error),
		thumbs:       make(map[string]string),
		metas:        make(map[string]androidmedia.VideoMetadata),
		permStatus:   androidmedia.PermissionGranted,
	}
}

func (f *fakeProvider) PickFolder(context.Context) (androidmedia.PickedFolder, error) {
	return f.pickFolderRes, f.pickFolderErr
}

func (f *fakeProvider) ListFolderVideos(_ context.Context, treeURI string, _ bool) (androidmedia.FolderScanResult, error) {
	if err := f.folderErrors[treeURI]; err != nil {
		return androidmedia.FolderScanResult{}, err
	}
	return f.folderScans[treeURI], nil
}

func (f *fakeProvider) RequestVideoPermission(context.Context) (androidmedia.PermissionStatus, error) {
	return f.permStatus, f.permErr
}

func (f *fakeProvider) ListPhotoAlbums(context.Context) ([]androidmedia.PhotoAlbum, error) {
	return f.albums, f.albumsErr
}

func (f *fakeProvider) ListAlbumVideos(_ context.Context, bucketID string) ([]androidmedia.ScannedVideo, error) {
	if err := f.albumErrors[bucketID]; err != nil {
		return nil, err
	}
	return f.albumVideos[bucketID], nil
}

func (f *fakeProvider) GetThumbnail(_ context.Context, contentURI, _ string) (string, error) {
	return f.thumbs[contentURI], nil
}

func (f *fakeProvider) ExtractMetadata(_ context.Context, contentURI string) (androidmedia.VideoMetadata, error) {
	return f.metas[contentURI], nil
}

func (f *fakeProvider) DeleteVideos(_ context.Context, contentURIs []string) (androidmedia.BatchDeleteResult, error) {
	if f.deleteBatchErr != nil {
		return androidmedia.BatchDeleteResult{}, f.deleteBatchErr
	}
	if f.deleteBatchRes != nil {
		f.deletedURIs = append(f.deletedURIs, f.deleteBatchRes.DeletedURIs...)
		return *f.deleteBatchRes, nil
	}
	f.deletedURIs = append(f.deletedURIs, contentURIs...)
	return androidmedia.BatchDeleteResult{DeletedURIs: append([]string(nil), contentURIs...)}, nil
}

func (f *fakeProvider) MoveTaskToBack(context.Context) error {
	f.movedTaskToBack = true
	return nil
}

func TestCuratedAlbumInvariant(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	prov := newFakeProvider()
	prov.albums = []androidmedia.PhotoAlbum{
		{BucketID: "b1", DisplayName: "ScreenRecordings", VideoCount: 2},
		{BucketID: "b2", DisplayName: "Camera", VideoCount: 5},
	}
	prov.albumVideos["b1"] = []androidmedia.ScannedVideo{
		{ContentURI: "content://media/1", Title: "rec1.mp4", DurationMS: 15000, ModifiedAt: 200},
	}
	prov.albumVideos["b2"] = []androidmedia.ScannedVideo{
		{ContentURI: "content://media/2", Title: "cam1.mp4", DurationMS: 30000, ModifiedAt: 300},
	}

	svc := NewService(repo, prov)

	// Listing albums must NEVER insert anything into the store.
	res, err := svc.ListAlbums(ctx)
	if err != nil {
		t.Fatalf("ListAlbums: %v", err)
	}
	if len(res.Albums) != 2 {
		t.Fatalf("expected 2 albums, got %d", len(res.Albums))
	}
	snap, err := svc.LoadSnapshot(ctx)
	if err != nil {
		t.Fatalf("LoadSnapshot: %v", err)
	}
	if len(snap.Sources) != 0 || len(snap.Videos) != 0 {
		t.Fatalf("ListAlbums must not mutate store; got sources=%d videos=%d", len(snap.Sources), len(snap.Videos))
	}

	// Selecting only b1 adds only b1 and its videos; b2 remains absent.
	added, err := svc.AddAlbums(ctx, []AlbumCandidate{res.Albums[0]})
	if err != nil {
		t.Fatalf("AddAlbums: %v", err)
	}
	if len(added) != 1 || added[0].URIOrBucket != "b1" {
		t.Fatalf("unexpected added albums: %+v", added)
	}

	snap, _ = svc.LoadSnapshot(ctx)
	if len(snap.Sources) != 1 || len(snap.Videos) != 1 || snap.Videos[0].ContentURI != "content://media/1" {
		t.Fatalf("expected only b1 video in library, got %+v", snap.Videos)
	}

	// Listing albums again flags b1 as AlreadyAdded.
	res2, _ := svc.ListAlbums(ctx)
	if !res2.Albums[0].AlreadyAdded || res2.Albums[1].AlreadyAdded {
		t.Fatalf("expected AlreadyAdded flags [true, false], got [%v, %v]", res2.Albums[0].AlreadyAdded, res2.Albums[1].AlreadyAdded)
	}
}

func TestAddFolderAndIncrementalDiffAndRevocation(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemoryStore()
	prov := newFakeProvider()
	svc := NewService(repo, prov)
	svc.now = func() time.Time { return time.UnixMilli(123456) }

	// Cancelled pick does nothing.
	prov.pickFolderRes = androidmedia.PickedFolder{Cancelled: true}
	_, added, err := svc.AddFolder(ctx, false)
	if err != nil || added {
		t.Fatalf("expected cancelled add folder, got added=%v err=%v", added, err)
	}

	// Successful folder add scans videos.
	tree := "content://com.android.externalstorage.documents/tree/primary%3ACourses"
	prov.pickFolderRes = androidmedia.PickedFolder{TreeURI: tree, DisplayName: "Courses"}
	prov.folderScans[tree] = androidmedia.FolderScanResult{
		Videos: []androidmedia.ScannedVideo{
			{ContentURI: tree + "/doc/1.mp4", Title: "01.mp4", SizeBytes: 100, ModifiedAt: 1000},
			{ContentURI: tree + "/doc/2.mp4", Title: "02.mp4", SizeBytes: 200, ModifiedAt: 2000},
		},
	}

	src, added, err := svc.AddFolder(ctx, false)
	if err != nil || !added {
		t.Fatalf("AddFolder failed: added=%v err=%v", added, err)
	}
	if err := repo.UpdateVideoThumb(ctx, tree+"/doc/1.mp4", "/cache/thumbs/1.jpg"); err != nil {
		t.Fatalf("UpdateVideoThumb: %v", err)
	}
	if err := repo.UpdateVideoMeta(ctx, tree+"/doc/1.mp4", 90000, 1920, 1080, 0); err != nil {
		t.Fatalf("UpdateVideoMeta: %v", err)
	}
	if err := repo.UpsertPlaybackState(ctx, store.PlaybackState{
		ContentURI: tree + "/doc/1.mp4",
		PositionMS: 45000,
		DurationMS: 90000,
	}); err != nil {
		t.Fatalf("UpsertPlaybackState: %v", err)
	}

	// Incremental refresh: 1.mp4 unchanged (preserves thumb & duration, backfills newly provided CapturedAt), 2.mp4 removed, 3.mp4 added.
	prov.folderScans[tree] = androidmedia.FolderScanResult{
		Videos: []androidmedia.ScannedVideo{
			{ContentURI: tree + "/doc/1.mp4", Title: "01.mp4", SizeBytes: 100, ModifiedAt: 1000, CapturedAt: 850},
			{ContentURI: tree + "/doc/3.mp4", Title: "03.mp4", SizeBytes: 300, ModifiedAt: 3000},
		},
	}
	if err := svc.RefreshSource(ctx, src.ID); err != nil {
		t.Fatalf("RefreshSource: %v", err)
	}
	videos, _ := repo.ListVideos(ctx, src.ID)
	if len(videos) != 2 {
		t.Fatalf("expected 2 videos after diff, got %d", len(videos))
	}
	var got1 *store.Video
	for i := range videos {
		if videos[i].ContentURI == tree+"/doc/1.mp4" {
			got1 = &videos[i]
		}
	}
	if got1 == nil || got1.ThumbPath != "/cache/thumbs/1.jpg" || got1.DurationMS != 90000 || got1.CapturedAt != 850 {
		t.Fatalf("unchanged video lost cached thumb/meta or failed CapturedAt backfill: %+v", got1)
	}

	// Revoked permission marks source revoked without crashing or losing playback state.
	prov.folderErrors[tree] = androidmedia.ErrPermissionRevoked
	if err := svc.RefreshAll(ctx); err != nil {
		t.Fatalf("RefreshAll on revoked: %v", err)
	}
	sources, _ := repo.ListSources(ctx)
	if len(sources) != 1 || sources[0].Status != store.SourceRevoked {
		t.Fatalf("expected revoked status, got %+v", sources)
	}

	// Re-adding the same folder restores StatusOK.
	delete(prov.folderErrors, tree)
	srcAgain, addedAgain, err := svc.AddFolder(ctx, true)
	if err != nil || !addedAgain {
		t.Fatalf("re-AddFolder failed: added=%v err=%v", addedAgain, err)
	}
	sources, _ = repo.ListSources(ctx)
	if sources[0].Status != store.SourceOK || !sources[0].IncludeSubfolders || srcAgain.ID != src.ID {
		t.Fatalf("expected restored source, got %+v", sources[0])
	}

	// RemoveSource cleans videos but preserves playback state.
	if err := svc.RemoveSource(ctx, src.ID); err != nil {
		t.Fatalf("RemoveSource: %v", err)
	}
	snap, _ := svc.LoadSnapshot(ctx)
	if len(snap.Sources) != 0 || len(snap.Videos) != 0 {
		t.Fatalf("expected empty sources and videos after RemoveSource")
	}
	if snap.Playback[tree+"/doc/1.mp4"].PositionMS != 45000 {
		t.Fatalf("expected playback state preserved")
	}
}

func TestFilterAndSortAndFormatDuration(t *testing.T) {
	videos := []store.Video{
		{ID: "1", SourceID: "s1", ContentURI: "u1", Title: "zeta.mp4", DurationMS: 100000, SizeBytes: 500, ModifiedAt: 100, CapturedAt: 400},
		{ID: "2", SourceID: "s2", ContentURI: "u2", Title: "Alpha.mp4", DurationMS: 50000, SizeBytes: 300, ModifiedAt: 200, CapturedAt: 0}, // fallback to ModifiedAt=200
		{ID: "3", SourceID: "s1", ContentURI: "u3", Title: "beta.mp4", DurationMS: 20000, SizeBytes: 900, ModifiedAt: 300, CapturedAt: 150},
		{ID: "4", SourceID: "s1", ContentURI: "u4", Title: "gamma.mp4", DurationMS: 60000, SizeBytes: 100, ModifiedAt: 250, CapturedAt: 350},
	}
	playback := map[string]store.PlaybackState{
		"u1": {ContentURI: "u1", PositionMS: 25000, DurationMS: 100000},
		"u3": {ContentURI: "u3", PositionMS: 20000, DurationMS: 20000, Completed: true},
	}

	filtered := FilterAndSortVideos(videos, playback, "s1", SortSpec{Field: store.SortByTitle, Direction: store.SortAsc})
	if len(filtered) != 3 || filtered[0].Title != "beta.mp4" || filtered[1].Title != "gamma.mp4" || filtered[2].Title != "zeta.mp4" {
		t.Fatalf("unexpected title asc videos: %+v", filtered)
	}
	if filtered[0].HasProgress {
		t.Fatalf("completed video should not show resume bar")
	}
	if !filtered[2].HasProgress || filtered[2].Progress != 0.25 {
		t.Fatalf("expected 0.25 progress on u1, got Has=%v P=%v", filtered[2].HasProgress, filtered[2].Progress)
	}

	cases := []struct {
		name string
		spec SortSpec
		want []string
	}{
		{"default empty spec", SortSpec{}, []string{"beta.mp4", "gamma.mp4", "Alpha.mp4", "zeta.mp4"}},
		{"modified desc", SortSpec{Field: store.SortByModified, Direction: store.SortDesc}, []string{"beta.mp4", "gamma.mp4", "Alpha.mp4", "zeta.mp4"}},
		{"modified asc", SortSpec{Field: store.SortByModified, Direction: store.SortAsc}, []string{"zeta.mp4", "Alpha.mp4", "gamma.mp4", "beta.mp4"}},
		{"captured desc", SortSpec{Field: store.SortByCaptured, Direction: store.SortDesc}, []string{"zeta.mp4", "gamma.mp4", "Alpha.mp4", "beta.mp4"}},
		{"captured asc", SortSpec{Field: store.SortByCaptured, Direction: store.SortAsc}, []string{"beta.mp4", "Alpha.mp4", "gamma.mp4", "zeta.mp4"}},
		{"title asc", SortSpec{Field: store.SortByTitle, Direction: store.SortAsc}, []string{"Alpha.mp4", "beta.mp4", "gamma.mp4", "zeta.mp4"}},
		{"title desc", SortSpec{Field: store.SortByTitle, Direction: store.SortDesc}, []string{"zeta.mp4", "gamma.mp4", "beta.mp4", "Alpha.mp4"}},
		{"duration asc", SortSpec{Field: store.SortByDuration, Direction: store.SortAsc}, []string{"beta.mp4", "Alpha.mp4", "gamma.mp4", "zeta.mp4"}},
		{"duration desc", SortSpec{Field: store.SortByDuration, Direction: store.SortDesc}, []string{"zeta.mp4", "gamma.mp4", "Alpha.mp4", "beta.mp4"}},
		{"size asc", SortSpec{Field: store.SortBySize, Direction: store.SortAsc}, []string{"gamma.mp4", "Alpha.mp4", "zeta.mp4", "beta.mp4"}},
		{"size desc", SortSpec{Field: store.SortBySize, Direction: store.SortDesc}, []string{"beta.mp4", "zeta.mp4", "Alpha.mp4", "gamma.mp4"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FilterAndSortVideos(videos, playback, "", tc.spec)
			if len(got) != len(tc.want) {
				t.Fatalf("len=%d want %d", len(got), len(tc.want))
			}
			for i, w := range tc.want {
				if got[i].Title != w {
					t.Fatalf("idx %d got %s want %s (all=%v)", i, got[i].Title, w, got)
				}
			}
		})
	}

	if got := FormatDuration(0); got != "" {
		t.Fatalf("FormatDuration(0) = %q, want empty", got)
	}
	if got := FormatDuration(65000); got != "01:05" {
		t.Fatalf("FormatDuration(65000) = %q, want 01:05", got)
	}
	if got := FormatDuration(3661000); got != "1:01:01" {
		t.Fatalf("FormatDuration(3661000) = %q, want 1:01:01", got)
	}
	if !errors.Is(androidmedia.ErrPermissionRevoked, androidmedia.ErrPermissionRevoked) {
		t.Fatal("sentinel mismatch")
	}
}
