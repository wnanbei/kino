package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/wnanbei/kino/internal/store"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

// SortSpec controls video ordering field and direction inside the library grid.
type SortSpec struct {
	Field     store.SortField
	Direction store.SortDirection
}

// Snapshot represents all persisted state needed to render the library view.
type Snapshot struct {
	Sources     []store.Source
	Videos      []store.Video
	Playback    map[string]store.PlaybackState
	Preferences store.Preferences
}

// AlbumCandidate is a MediaStore video album shown in the one-shot picker sheet.
type AlbumCandidate struct {
	androidmedia.PhotoAlbum
	AlreadyAdded bool
}

// AlbumPickerResult returns the permission state and available albums without mutating storage.
type AlbumPickerResult struct {
	Permission androidmedia.PermissionStatus
	Albums     []AlbumCandidate
}

// VideoItem enriches store.Video with computed resume progress (0..1) for display.
type VideoItem struct {
	store.Video
	Progress    float32
	HasProgress bool
}

// Service orchestrates curated media sources, incremental folder/album syncing, and preferences.
type Service struct {
	repo     store.Repository
	provider Provider
	now      func() time.Time
}

// NewService constructs a curated library Service.
func NewService(repo store.Repository, provider Provider) *Service {
	return &Service{
		repo:     repo,
		provider: provider,
		now:      time.Now,
	}
}

// LoadSnapshot reads all curated sources, videos, playback states, and preferences.
func (s *Service) LoadSnapshot(ctx context.Context) (Snapshot, error) {
	sources, err := s.repo.ListSources(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	videos, err := s.repo.ListVideos(ctx, "")
	if err != nil {
		return Snapshot{}, err
	}
	playback, err := s.repo.GetPlaybackStates(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	prefs, err := s.repo.GetPreferences(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{
		Sources:     sources,
		Videos:      videos,
		Playback:    playback,
		Preferences: prefs,
	}, nil
}

// AddFolder prompts the user to select a folder via SAF, persists it, and scans its videos.
func (s *Service) AddFolder(ctx context.Context, includeSubfolders bool) (*store.Source, bool, error) {
	picked, err := s.provider.PickFolder(ctx)
	if err != nil {
		return nil, false, err
	}
	if picked.Cancelled || picked.TreeURI == "" {
		return nil, false, nil
	}
	sources, err := s.repo.ListSources(ctx)
	if err != nil {
		return nil, false, err
	}
	var src store.Source
	var found bool
	for _, existing := range sources {
		if existing.Kind == store.SourceFolder && existing.URIOrBucket == picked.TreeURI {
			src = existing
			src.DisplayName = picked.DisplayName
			src.IncludeSubfolders = includeSubfolders
			src.Status = store.SourceOK
			found = true
			break
		}
	}
	if !found {
		src = store.Source{
			ID:                stableID("folder", picked.TreeURI),
			Kind:              store.SourceFolder,
			URIOrBucket:       picked.TreeURI,
			DisplayName:       picked.DisplayName,
			IncludeSubfolders: includeSubfolders,
			SortOrder:         len(sources),
			Status:            store.SourceOK,
			AddedAt:           s.now().UnixMilli(),
		}
	}
	if err := s.repo.UpsertSource(ctx, src); err != nil {
		return nil, false, err
	}
	if err := s.RefreshSource(ctx, src.ID); err != nil {
		return &src, true, err
	}
	return &src, true, nil
}

// ListAlbums requests MediaStore video permission and lists albums without writing to the store.
func (s *Service) ListAlbums(ctx context.Context) (AlbumPickerResult, error) {
	perm, err := s.provider.RequestVideoPermission(ctx)
	if err != nil {
		return AlbumPickerResult{}, err
	}
	if perm == androidmedia.PermissionDenied {
		return AlbumPickerResult{Permission: perm}, nil
	}
	albums, err := s.provider.ListPhotoAlbums(ctx)
	if err != nil {
		if errors.Is(err, androidmedia.ErrPermissionRevoked) {
			return AlbumPickerResult{Permission: androidmedia.PermissionDenied}, nil
		}
		return AlbumPickerResult{}, err
	}
	sources, err := s.repo.ListSources(ctx)
	if err != nil {
		return AlbumPickerResult{}, err
	}
	added := make(map[string]bool, len(sources))
	for _, src := range sources {
		if src.Kind == store.SourceAlbum {
			added[src.URIOrBucket] = true
		}
	}
	out := make([]AlbumCandidate, 0, len(albums))
	for _, a := range albums {
		out = append(out, AlbumCandidate{
			PhotoAlbum:   a,
			AlreadyAdded: added[a.BucketID],
		})
	}
	return AlbumPickerResult{
		Permission: perm,
		Albums:     out,
	}, nil
}

// AddAlbums persists ONLY the explicitly selected albums and indexes their videos.
func (s *Service) AddAlbums(ctx context.Context, selected []AlbumCandidate) ([]store.Source, error) {
	if len(selected) == 0 {
		return nil, nil
	}
	existingSources, err := s.repo.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	byBucket := make(map[string]store.Source, len(existingSources))
	for _, src := range existingSources {
		if src.Kind == store.SourceAlbum {
			byBucket[src.URIOrBucket] = src
		}
	}

	nextOrder := len(existingSources)
	added := make([]store.Source, 0, len(selected))
	for _, cand := range selected {
		src, ok := byBucket[cand.BucketID]
		if ok {
			src.DisplayName = cand.DisplayName
			src.Status = store.SourceOK
		} else {
			src = store.Source{
				ID:          stableID("album", cand.BucketID),
				Kind:        store.SourceAlbum,
				URIOrBucket: cand.BucketID,
				DisplayName: cand.DisplayName,
				SortOrder:   nextOrder,
				Status:      store.SourceOK,
				AddedAt:     s.now().UnixMilli(),
			}
			nextOrder++
		}
		if err := s.repo.UpsertSource(ctx, src); err != nil {
			return added, err
		}
		if err := s.RefreshSource(ctx, src.ID); err != nil {
			return added, err
		}
		added = append(added, src)
	}
	return added, nil
}

// RemoveSource removes a curated source and cascades deletion of its indexed videos.
func (s *Service) RemoveSource(ctx context.Context, sourceID string) error {
	return s.repo.DeleteSource(ctx, sourceID)
}

// RefreshAll incrementally refreshes every curated source in order.
func (s *Service) RefreshAll(ctx context.Context) error {
	sources, err := s.repo.ListSources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if err := s.refreshSourceModel(ctx, src); err != nil {
			return err
		}
	}
	return nil
}

// RefreshSource incrementally refreshes a single curated source by ID.
func (s *Service) RefreshSource(ctx context.Context, sourceID string) error {
	sources, err := s.repo.ListSources(ctx)
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.ID == sourceID {
			return s.refreshSourceModel(ctx, src)
		}
	}
	return nil
}

func (s *Service) refreshSourceModel(ctx context.Context, src store.Source) error {
	var scanned []androidmedia.ScannedVideo
	switch src.Kind {
	case store.SourceFolder:
		res, err := s.provider.ListFolderVideos(ctx, src.URIOrBucket, src.IncludeSubfolders)
		if errors.Is(err, androidmedia.ErrPermissionRevoked) || res.Revoked {
			return s.repo.UpdateSourceStatus(ctx, src.ID, store.SourceRevoked)
		}
		if err != nil {
			return err
		}
		scanned = res.Videos
	case store.SourceAlbum:
		videos, err := s.provider.ListAlbumVideos(ctx, src.URIOrBucket)
		if errors.Is(err, androidmedia.ErrPermissionRevoked) {
			return s.repo.UpdateSourceStatus(ctx, src.ID, store.SourceRevoked)
		}
		if err != nil {
			return err
		}
		scanned = videos
	default:
		return fmt.Errorf("unknown source kind: %s", src.Kind)
	}

	if src.Status != store.SourceOK {
		if err := s.repo.UpdateSourceStatus(ctx, src.ID, store.SourceOK); err != nil {
			return err
		}
	}

	existing, err := s.repo.ListVideos(ctx, src.ID)
	if err != nil {
		return err
	}
	upserts, deleteURIs := ComputeDiff(src.ID, existing, scanned)
	if len(upserts) == 0 && len(deleteURIs) == 0 {
		return nil
	}
	return s.repo.SyncSourceVideos(ctx, src.ID, upserts, deleteURIs)
}

// ComputeDiff computes incremental upserts and deletions for a source.
// Unchanged files preserve existing thumb_path and extracted metadata.
func ComputeDiff(sourceID string, existing []store.Video, scanned []androidmedia.ScannedVideo) (upserts []store.Video, deleteURIs []string) {
	byURI := make(map[string]store.Video, len(existing))
	for _, v := range existing {
		byURI[v.ContentURI] = v
	}
	seen := make(map[string]bool, len(scanned))

	for _, sc := range scanned {
		seen[sc.ContentURI] = true
		prev, ok := byURI[sc.ContentURI]
		if !ok {
			upserts = append(upserts, store.Video{
				ID:         stableID("video", sc.ContentURI),
				SourceID:   sourceID,
				ContentURI: sc.ContentURI,
				Title:      sc.Title,
				DurationMS: sc.DurationMS,
				Width:      sc.Width,
				Height:     sc.Height,
				SizeBytes:  sc.SizeBytes,
				ModifiedAt: sc.ModifiedAt,
				CapturedAt: sc.CapturedAt,
			})
			continue
		}

		// File unchanged: skip DB write unless incoming metadata newly provides duration/dimensions/capturedAt.
		unchanged := prev.ModifiedAt == sc.ModifiedAt && prev.SizeBytes == sc.SizeBytes && prev.Title == sc.Title
		newMeta := (prev.DurationMS == 0 && sc.DurationMS > 0) || (prev.Width == 0 && sc.Width > 0) || (prev.CapturedAt == 0 && sc.CapturedAt > 0)
		if unchanged && !newMeta {
			continue
		}

		next := prev
		next.SourceID = sourceID
		next.Title = sc.Title
		next.SizeBytes = sc.SizeBytes
		next.ModifiedAt = sc.ModifiedAt
		if sc.DurationMS > 0 {
			next.DurationMS = sc.DurationMS
		}
		if sc.Width > 0 {
			next.Width = sc.Width
		}
		if sc.Height > 0 {
			next.Height = sc.Height
		}
		if sc.CapturedAt > 0 {
			next.CapturedAt = sc.CapturedAt
		}
		// Keep prev.ThumbPath if the underlying file timestamp and byte size are unchanged.
		if prev.ModifiedAt != sc.ModifiedAt || prev.SizeBytes != sc.SizeBytes {
			next.ThumbPath = ""
		}
		upserts = append(upserts, next)
	}

	for _, prev := range existing {
		if !seen[prev.ContentURI] {
			deleteURIs = append(deleteURIs, prev.ContentURI)
		}
	}
	return upserts, deleteURIs
}

// SavePreferences persists user preferences.
func (s *Service) SavePreferences(ctx context.Context, prefs store.Preferences) error {
	return s.repo.SavePreferences(ctx, prefs)
}

// UpdateVideoThumb persists a generated thumbnail path for a video.
func (s *Service) UpdateVideoThumb(ctx context.Context, contentURI, thumbPath string) error {
	return s.repo.UpdateVideoThumb(ctx, contentURI, thumbPath)
}

// UpdateVideoMeta persists probed duration, dimensions, and capture timestamp for a video.
func (s *Service) UpdateVideoMeta(ctx context.Context, contentURI string, durationMS int64, width, height int, capturedAt int64) error {
	return s.repo.UpdateVideoMeta(ctx, contentURI, durationMS, width, height, capturedAt)
}

// MoveTaskToBack minimizes the Android activity without stopping playback.
func (s *Service) MoveTaskToBack(ctx context.Context) error {
	return s.provider.MoveTaskToBack(ctx)
}

// FilterAndSortVideos filters by sourceID (empty means all sources), attaches resume
// progress from playback states, and sorts deterministically by spec.
func FilterAndSortVideos(videos []store.Video, playback map[string]store.PlaybackState, sourceID string, spec SortSpec) []VideoItem {
	items := make([]VideoItem, 0, len(videos))
	for _, v := range videos {
		if sourceID != "" && v.SourceID != sourceID {
			continue
		}
		item := VideoItem{Video: v}
		if st, ok := playback[v.ContentURI]; ok && !st.Completed && st.PositionMS > 0 {
			dur := st.DurationMS
			if dur <= 0 {
				dur = v.DurationMS
			}
			if dur > 0 {
				p := float32(st.PositionMS) / float32(dur)
				if p > 1 {
					p = 1
				}
				if p > 0 {
					item.Progress = p
					item.HasProgress = true
				}
			}
		}
		items = append(items, item)
	}

	field := spec.Field
	if field == "" {
		field = store.SortByModified
	}
	dir := spec.Direction
	if dir == "" {
		dir = store.SortDesc
	}
	asc := dir == store.SortAsc

	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch field {
		case store.SortByTitle:
			la, lb := strings.ToLower(a.Title), strings.ToLower(b.Title)
			if la != lb {
				if asc {
					return la < lb
				}
				return la > lb
			}
			if a.Title != b.Title {
				if asc {
					return a.Title < b.Title
				}
				return a.Title > b.Title
			}
		case store.SortByDuration:
			if a.DurationMS != b.DurationMS {
				if asc {
					return a.DurationMS < b.DurationMS
				}
				return a.DurationMS > b.DurationMS
			}
		case store.SortBySize:
			if a.SizeBytes != b.SizeBytes {
				if asc {
					return a.SizeBytes < b.SizeBytes
				}
				return a.SizeBytes > b.SizeBytes
			}
		case store.SortByCaptured:
			ca, cb := effectiveCapturedAt(a.Video), effectiveCapturedAt(b.Video)
			if ca != cb {
				if asc {
					return ca < cb
				}
				return ca > cb
			}
		default: // store.SortByModified
			if a.ModifiedAt != b.ModifiedAt {
				if asc {
					return a.ModifiedAt < b.ModifiedAt
				}
				return a.ModifiedAt > b.ModifiedAt
			}
		}

		// Deterministic tie-breakers.
		la, lb := strings.ToLower(a.Title), strings.ToLower(b.Title)
		if la != lb {
			return la < lb
		}
		if a.ModifiedAt != b.ModifiedAt {
			return a.ModifiedAt > b.ModifiedAt
		}
		return a.ContentURI < b.ContentURI
	})
	return items
}

func effectiveCapturedAt(v store.Video) int64 {
	if v.CapturedAt > 0 {
		return v.CapturedAt
	}
	return v.ModifiedAt
}

// FormatDuration formats milliseconds as MM:SS or H:MM:SS.
func FormatDuration(ms int64) string {
	if ms <= 0 {
		return ""
	}
	totalSec := ms / 1000
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	sec := totalSec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

// CacheKey returns a stable filename-safe key for a video URI.
func CacheKey(contentURI string) string {
	sum := sha256.Sum256([]byte(contentURI))
	return hex.EncodeToString(sum[:12])
}

func stableID(prefix, key string) string {
	sum := sha256.Sum256([]byte(prefix + ":" + key))
	return prefix + "-" + hex.EncodeToString(sum[:8])
}
