package store

import "context"

// SourceKind identifies how a curated media source was added.
type SourceKind string

const (
	SourceFolder SourceKind = "folder"
	SourceAlbum  SourceKind = "album"
)

// SourceStatus tracks whether the app still holds valid access to a source.
type SourceStatus string

const (
	SourceOK      SourceStatus = "ok"
	SourceRevoked SourceStatus = "revoked"
)

// Source represents a user-selected local folder (SAF tree URI) or system photo album (bucket ID).
type Source struct {
	ID                string
	Kind              SourceKind
	URIOrBucket       string
	DisplayName       string
	IncludeSubfolders bool
	SortOrder         int
	Status            SourceStatus
	AddedAt           int64
}

// Video represents a video file belonging to one curated Source.
type Video struct {
	ID         string
	SourceID   string
	ContentURI string
	Title      string
	DurationMS int64
	Width      int
	Height     int
	SizeBytes  int64
	ModifiedAt int64
	CapturedAt int64
	ThumbPath  string
}

// PlaybackState stores resume position and completion metadata keyed by content URI.
type PlaybackState struct {
	ContentURI   string
	PositionMS   int64
	DurationMS   int64
	LastPlayedAt int64
	Completed    bool
}

// EndBehavior defines what the player does when playback reaches the end of a video.
type EndBehavior string

const (
	EndBehaviorStop    EndBehavior = "stop"
	EndBehaviorNext    EndBehavior = "next"
	EndBehaviorLoop    EndBehavior = "loop"
	EndBehaviorShuffle EndBehavior = "shuffle"
)

// ThemeMode defines Kino's appearance preference.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// SortField identifies which attribute orders videos in the library grid.
type SortField string

const (
	SortByModified SortField = "modified"
	SortByCaptured SortField = "captured"
	SortByTitle    SortField = "title"
	SortByDuration SortField = "duration"
	SortBySize     SortField = "size"
)

// SortDirection identifies ascending or descending video ordering.
type SortDirection string

const (
	SortAsc  SortDirection = "asc"
	SortDesc SortDirection = "desc"
)

// Preferences holds Kino's minimal user settings.
type Preferences struct {
	SeekStepSec           int
	BackgroundPlay        bool
	CenterDoubleTapToggle bool
	DefaultRate           float64
	EndBehavior           EndBehavior
	ThemeMode             ThemeMode
	SortField             SortField
	SortDirection         SortDirection
}

// DefaultPreferences returns Kino's initial out-of-the-box settings.
func DefaultPreferences() Preferences {
	return Preferences{
		SeekStepSec:           10,
		BackgroundPlay:        true,
		CenterDoubleTapToggle: true,
		DefaultRate:           1.0,
		EndBehavior:           EndBehaviorNext,
		ThemeMode:             ThemeSystem,
		SortField:             SortByModified,
		SortDirection:         SortDesc,
	}
}

// Repository persists curated sources, indexed videos, playback states, and user preferences.
type Repository interface {
	ListSources(ctx context.Context) ([]Source, error)
	UpsertSource(ctx context.Context, src Source) error
	UpdateSourceStatus(ctx context.Context, sourceID string, status SourceStatus) error
	DeleteSource(ctx context.Context, sourceID string) error

	ListVideos(ctx context.Context, sourceID string) ([]Video, error)
	SyncSourceVideos(ctx context.Context, sourceID string, upserts []Video, deleteURIs []string) error
	UpdateVideoThumb(ctx context.Context, contentURI, thumbPath string) error
	UpdateVideoMeta(ctx context.Context, contentURI string, durationMS int64, width, height int, capturedAt int64) error
	DeleteVideoByURI(ctx context.Context, contentURI string) error

	GetPlaybackStates(ctx context.Context) (map[string]PlaybackState, error)
	UpsertPlaybackState(ctx context.Context, state PlaybackState) error

	GetPreferences(ctx context.Context) (Preferences, error)
	SavePreferences(ctx context.Context, prefs Preferences) error

	Close() error
}
