package store

import (
	"context"
	"sort"
	"sync"
)

// MemoryStore implements Repository in memory for deterministic unit tests and
// desktop preview environments without SQLite native binaries.
type MemoryStore struct {
	mu       sync.RWMutex
	sources  map[string]Source
	videos   map[string]Video
	playback map[string]PlaybackState
	prefs    Preferences
}

// NewMemoryStore creates an initialized in-memory Repository with default preferences.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		sources:  make(map[string]Source),
		videos:   make(map[string]Video),
		playback: make(map[string]PlaybackState),
		prefs:    DefaultPreferences(),
	}
}

func (m *MemoryStore) Close() error { return nil }

func (m *MemoryStore) ListSources(ctx context.Context) ([]Source, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Source, 0, len(m.sources))
	for _, s := range m.sources {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].AddedAt < out[j].AddedAt
	})
	return out, nil
}

func (m *MemoryStore) UpsertSource(ctx context.Context, src Source) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if src.Status == "" {
		src.Status = SourceOK
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, existing := range m.sources {
		if existing.URIOrBucket == src.URIOrBucket {
			existing.DisplayName = src.DisplayName
			existing.IncludeSubfolders = src.IncludeSubfolders
			existing.SortOrder = src.SortOrder
			existing.Status = src.Status
			m.sources[id] = existing
			return nil
		}
	}
	m.sources[src.ID] = src
	return nil
}

func (m *MemoryStore) UpdateSourceStatus(ctx context.Context, sourceID string, status SourceStatus) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sources[sourceID]; ok {
		s.Status = status
		m.sources[sourceID] = s
	}
	return nil
}

func (m *MemoryStore) DeleteSource(ctx context.Context, sourceID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sources, sourceID)
	for uri, v := range m.videos {
		if v.SourceID == sourceID {
			delete(m.videos, uri)
		}
	}
	return nil
}

func (m *MemoryStore) ListVideos(ctx context.Context, sourceID string) ([]Video, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Video, 0, len(m.videos))
	for _, v := range m.videos {
		if sourceID == "" || v.SourceID == sourceID {
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ModifiedAt != out[j].ModifiedAt {
			return out[i].ModifiedAt > out[j].ModifiedAt
		}
		return out[i].Title < out[j].Title
	})
	return out, nil
}

func (m *MemoryStore) SyncSourceVideos(ctx context.Context, sourceID string, upserts []Video, deleteURIs []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, uri := range deleteURIs {
		if v, ok := m.videos[uri]; ok && v.SourceID == sourceID {
			delete(m.videos, uri)
		}
	}
	for _, v := range upserts {
		v.SourceID = sourceID
		if prev, ok := m.videos[v.ContentURI]; ok {
			if v.DurationMS == 0 {
				v.DurationMS = prev.DurationMS
			}
			if v.Width == 0 {
				v.Width = prev.Width
			}
			if v.Height == 0 {
				v.Height = prev.Height
			}
			if v.CapturedAt == 0 {
				v.CapturedAt = prev.CapturedAt
			}
			if v.ThumbPath == "" {
				v.ThumbPath = prev.ThumbPath
			}
		}
		m.videos[v.ContentURI] = v
	}
	return nil
}

func (m *MemoryStore) UpdateVideoThumb(ctx context.Context, contentURI, thumbPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[contentURI]; ok {
		v.ThumbPath = thumbPath
		m.videos[contentURI] = v
	}
	return nil
}

func (m *MemoryStore) UpdateVideoMeta(ctx context.Context, contentURI string, durationMS int64, width, height int, capturedAt int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.videos[contentURI]; ok {
		if durationMS > 0 {
			v.DurationMS = durationMS
		}
		if width > 0 {
			v.Width = width
		}
		if height > 0 {
			v.Height = height
		}
		if capturedAt > 0 {
			v.CapturedAt = capturedAt
		}
		m.videos[contentURI] = v
	}
	return nil
}

func (m *MemoryStore) GetPlaybackStates(ctx context.Context) (map[string]PlaybackState, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]PlaybackState, len(m.playback))
	for k, v := range m.playback {
		out[k] = v
	}
	return out, nil
}

func (m *MemoryStore) UpsertPlaybackState(ctx context.Context, state PlaybackState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.playback[state.ContentURI] = state
	return nil
}

func (m *MemoryStore) GetPreferences(ctx context.Context) (Preferences, error) {
	if err := ctx.Err(); err != nil {
		return Preferences{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.prefs, nil
}

func (m *MemoryStore) SavePreferences(ctx context.Context, prefs Preferences) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prefs = prefs
	return nil
}

func (m *MemoryStore) DeleteVideoByURI(ctx context.Context, contentURI string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.videos, contentURI)
	delete(m.playback, contentURI)
	return nil
}
