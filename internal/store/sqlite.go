package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

const (
	prefSeekStepSec           = "seek_step_sec"
	prefBackgroundPlay        = "background_play"
	prefCenterDoubleTapToggle = "center_double_tap_toggle"
	prefDefaultRate           = "default_rate"
	prefEndBehavior           = "end_behavior"
	prefThemeMode             = "theme_mode"
	prefSortField             = "sort_field"
	prefSortDirection         = "sort_direction"
)

type sqlStatement struct {
	SQL  string
	Args []any
}

type sqlDriver interface {
	Execute(ctx context.Context, sql string, args ...any) error
	Query(ctx context.Context, sql string, args ...any) ([][]any, error)
	Transaction(ctx context.Context, stmts []sqlStatement) error
	Close() error
}

// SQLiteStore implements Repository on top of platform-appropriate SQLite drivers.
type SQLiteStore struct {
	db sqlDriver
}

var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS sources (
		id                 TEXT PRIMARY KEY,
		kind               TEXT NOT NULL CHECK (kind IN ('folder', 'album')),
		uri_or_bucket      TEXT NOT NULL UNIQUE,
		display_name       TEXT NOT NULL,
		include_subfolders INTEGER NOT NULL DEFAULT 0,
		sort_order         INTEGER NOT NULL DEFAULT 0,
		status             TEXT NOT NULL DEFAULT 'ok' CHECK (status IN ('ok', 'revoked')),
		added_at           INTEGER NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS videos (
		id           TEXT PRIMARY KEY,
		source_id    TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
		content_uri  TEXT NOT NULL UNIQUE,
		title        TEXT NOT NULL,
		duration_ms  INTEGER NOT NULL DEFAULT 0,
		width        INTEGER NOT NULL DEFAULT 0,
		height       INTEGER NOT NULL DEFAULT 0,
		size_bytes   INTEGER NOT NULL DEFAULT 0,
		modified_at  INTEGER NOT NULL DEFAULT 0,
		captured_at  INTEGER NOT NULL DEFAULT 0,
		thumb_path   TEXT NOT NULL DEFAULT ''
	)`,
	`CREATE INDEX IF NOT EXISTS idx_videos_source_id ON videos(source_id)`,
	`CREATE TABLE IF NOT EXISTS playback_state (
		content_uri    TEXT PRIMARY KEY,
		position_ms    INTEGER NOT NULL DEFAULT 0,
		duration_ms    INTEGER NOT NULL DEFAULT 0,
		last_played_at INTEGER NOT NULL DEFAULT 0,
		completed      INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE TABLE IF NOT EXISTS preferences (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
}

// OpenSQLite opens (or creates) a SQLite database at dbPath and applies the Kino schema.
func OpenSQLite(ctx context.Context, dbPath string) (*SQLiteStore, error) {
	db, err := openSQLDriver(ctx, dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	for _, stmt := range schemaStatements {
		if err := db.Execute(ctx, stmt); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("init schema: %w", err)
		}
	}
	if err := migrateVideosSchema(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}
	return &SQLiteStore{db: db}, nil
}

func migrateVideosSchema(ctx context.Context, db sqlDriver) error {
	cols, err := db.Query(ctx, `PRAGMA table_info(videos)`)
	if err != nil {
		return err
	}
	for _, row := range cols {
		if len(row) > 1 && strings.EqualFold(asString(row[1]), "captured_at") {
			return nil
		}
	}
	return db.Execute(ctx, `ALTER TABLE videos ADD COLUMN captured_at INTEGER NOT NULL DEFAULT 0`)
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) ListSources(ctx context.Context) ([]Source, error) {
	values, err := s.db.Query(ctx,
		`SELECT id, kind, uri_or_bucket, display_name, include_subfolders, sort_order, status, added_at
		 FROM sources
		 ORDER BY sort_order ASC, added_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(values))
	for _, r := range values {
		out = append(out, Source{
			ID:                asString(r[0]),
			Kind:              SourceKind(asString(r[1])),
			URIOrBucket:       asString(r[2]),
			DisplayName:       asString(r[3]),
			IncludeSubfolders: asInt64(r[4]) != 0,
			SortOrder:         int(asInt64(r[5])),
			Status:            SourceStatus(asString(r[6])),
			AddedAt:           asInt64(r[7]),
		})
	}
	return out, nil
}

func (s *SQLiteStore) UpsertSource(ctx context.Context, src Source) error {
	if src.Status == "" {
		src.Status = SourceOK
	}
	return s.db.Execute(ctx,
		`INSERT INTO sources (id, kind, uri_or_bucket, display_name, include_subfolders, sort_order, status, added_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(uri_or_bucket) DO UPDATE SET
			display_name       = excluded.display_name,
			include_subfolders = excluded.include_subfolders,
			sort_order         = excluded.sort_order,
			status             = excluded.status`,
		src.ID, string(src.Kind), src.URIOrBucket, src.DisplayName,
		boolInt(src.IncludeSubfolders), src.SortOrder, string(src.Status), src.AddedAt,
	)
}

func (s *SQLiteStore) UpdateSourceStatus(ctx context.Context, sourceID string, status SourceStatus) error {
	return s.db.Execute(ctx,
		`UPDATE sources SET status = ? WHERE id = ?`,
		string(status), sourceID,
	)
}

func (s *SQLiteStore) DeleteSource(ctx context.Context, sourceID string) error {
	return s.db.Execute(ctx, `DELETE FROM sources WHERE id = ?`, sourceID)
}

func (s *SQLiteStore) ListVideos(ctx context.Context, sourceID string) ([]Video, error) {
	var (
		values [][]any
		err    error
	)
	if sourceID == "" {
		values, err = s.db.Query(ctx,
			`SELECT id, source_id, content_uri, title, duration_ms, width, height, size_bytes, modified_at, captured_at, thumb_path
			 FROM videos
			 ORDER BY modified_at DESC, title ASC`,
		)
	} else {
		values, err = s.db.Query(ctx,
			`SELECT id, source_id, content_uri, title, duration_ms, width, height, size_bytes, modified_at, captured_at, thumb_path
			 FROM videos
			 WHERE source_id = ?
			 ORDER BY modified_at DESC, title ASC`,
			sourceID,
		)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Video, 0, len(values))
	for _, r := range values {
		out = append(out, Video{
			ID:         asString(r[0]),
			SourceID:   asString(r[1]),
			ContentURI: asString(r[2]),
			Title:      asString(r[3]),
			DurationMS: asInt64(r[4]),
			Width:      int(asInt64(r[5])),
			Height:     int(asInt64(r[6])),
			SizeBytes:  asInt64(r[7]),
			ModifiedAt: asInt64(r[8]),
			CapturedAt: asInt64(r[9]),
			ThumbPath:  asString(r[10]),
		})
	}
	return out, nil
}

func (s *SQLiteStore) SyncSourceVideos(ctx context.Context, sourceID string, upserts []Video, deleteURIs []string) error {
	stmts := make([]sqlStatement, 0, len(upserts)+len(deleteURIs))
	for _, uri := range deleteURIs {
		stmts = append(stmts, sqlStatement{
			SQL:  `DELETE FROM videos WHERE source_id = ? AND content_uri = ?`,
			Args: []any{sourceID, uri},
		})
	}
	for _, v := range upserts {
		stmts = append(stmts, sqlStatement{
			SQL: `INSERT INTO videos (id, source_id, content_uri, title, duration_ms, width, height, size_bytes, modified_at, captured_at, thumb_path)
			      VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			      ON CONFLICT(content_uri) DO UPDATE SET
			          source_id   = excluded.source_id,
			          title       = excluded.title,
			          duration_ms = CASE WHEN excluded.duration_ms > 0 THEN excluded.duration_ms ELSE videos.duration_ms END,
			          width       = CASE WHEN excluded.width > 0 THEN excluded.width ELSE videos.width END,
			          height      = CASE WHEN excluded.height > 0 THEN excluded.height ELSE videos.height END,
			          size_bytes  = excluded.size_bytes,
			          modified_at = excluded.modified_at,
			          captured_at = CASE WHEN excluded.captured_at > 0 THEN excluded.captured_at ELSE videos.captured_at END,
			          thumb_path  = CASE WHEN excluded.thumb_path <> '' THEN excluded.thumb_path ELSE videos.thumb_path END`,
			Args: []any{
				v.ID, sourceID, v.ContentURI, v.Title,
				v.DurationMS, v.Width, v.Height, v.SizeBytes, v.ModifiedAt, v.CapturedAt, v.ThumbPath,
			},
		})
	}
	return s.db.Transaction(ctx, stmts)
}

func (s *SQLiteStore) UpdateVideoThumb(ctx context.Context, contentURI, thumbPath string) error {
	return s.db.Execute(ctx,
		`UPDATE videos SET thumb_path = ? WHERE content_uri = ?`,
		thumbPath, contentURI,
	)
}

func (s *SQLiteStore) UpdateVideoMeta(ctx context.Context, contentURI string, durationMS int64, width, height int, capturedAt int64) error {
	return s.db.Execute(ctx,
		`UPDATE videos SET
			duration_ms = CASE WHEN ? > 0 THEN ? ELSE duration_ms END,
			width       = CASE WHEN ? > 0 THEN ? ELSE width END,
			height      = CASE WHEN ? > 0 THEN ? ELSE height END,
			captured_at = CASE WHEN ? > 0 THEN ? ELSE captured_at END
		 WHERE content_uri = ?`,
		durationMS, durationMS,
		width, width,
		height, height,
		capturedAt, capturedAt,
		contentURI,
	)
}

func (s *SQLiteStore) DeleteVideoByURI(ctx context.Context, contentURI string) error {
	return s.db.Transaction(ctx, []sqlStatement{
		{SQL: `DELETE FROM videos WHERE content_uri = ?`, Args: []any{contentURI}},
		{SQL: `DELETE FROM playback_state WHERE content_uri = ?`, Args: []any{contentURI}},
	})
}

func (s *SQLiteStore) GetPlaybackStates(ctx context.Context) (map[string]PlaybackState, error) {
	values, err := s.db.Query(ctx,
		`SELECT content_uri, position_ms, duration_ms, last_played_at, completed FROM playback_state`,
	)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PlaybackState, len(values))
	for _, r := range values {
		uri := asString(r[0])
		out[uri] = PlaybackState{
			ContentURI:   uri,
			PositionMS:   asInt64(r[1]),
			DurationMS:   asInt64(r[2]),
			LastPlayedAt: asInt64(r[3]),
			Completed:    asInt64(r[4]) != 0,
		}
	}
	return out, nil
}

func (s *SQLiteStore) UpsertPlaybackState(ctx context.Context, state PlaybackState) error {
	return s.db.Execute(ctx,
		`INSERT INTO playback_state (content_uri, position_ms, duration_ms, last_played_at, completed)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(content_uri) DO UPDATE SET
			position_ms    = excluded.position_ms,
			duration_ms    = excluded.duration_ms,
			last_played_at = excluded.last_played_at,
			completed      = excluded.completed`,
		state.ContentURI, state.PositionMS, state.DurationMS, state.LastPlayedAt, boolInt(state.Completed),
	)
}

func (s *SQLiteStore) GetPreferences(ctx context.Context) (Preferences, error) {
	prefs := DefaultPreferences()
	values, err := s.db.Query(ctx, `SELECT key, value FROM preferences`)
	if err != nil {
		return prefs, err
	}
	for _, r := range values {
		k, v := asString(r[0]), asString(r[1])
		switch k {
		case prefSeekStepSec:
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				prefs.SeekStepSec = n
			}
		case prefBackgroundPlay:
			if b, err := strconv.ParseBool(v); err == nil {
				prefs.BackgroundPlay = b
			}
		case prefCenterDoubleTapToggle:
			if b, err := strconv.ParseBool(v); err == nil {
				prefs.CenterDoubleTapToggle = b
			}
		case prefDefaultRate:
			if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
				prefs.DefaultRate = f
			}
		case prefEndBehavior:
			switch EndBehavior(v) {
			case EndBehaviorStop, EndBehaviorNext, EndBehaviorLoop, EndBehaviorShuffle:
				prefs.EndBehavior = EndBehavior(v)
			}
		case prefThemeMode:
			switch ThemeMode(v) {
			case ThemeSystem, ThemeLight, ThemeDark:
				prefs.ThemeMode = ThemeMode(v)
			}
		case prefSortField:
			switch SortField(v) {
			case SortByModified, SortByCaptured, SortByTitle, SortByDuration, SortBySize:
				prefs.SortField = SortField(v)
			}
		case prefSortDirection:
			switch SortDirection(v) {
			case SortAsc, SortDesc:
				prefs.SortDirection = SortDirection(v)
			}
		}
	}
	return prefs, nil
}

func (s *SQLiteStore) SavePreferences(ctx context.Context, prefs Preferences) error {
	themeMode := prefs.ThemeMode
	if themeMode == "" {
		themeMode = ThemeSystem
	}
	sortField := prefs.SortField
	if sortField == "" {
		sortField = SortByModified
	}
	sortDirection := prefs.SortDirection
	if sortDirection == "" {
		sortDirection = SortDesc
	}
	entries := [][2]string{
		{prefSeekStepSec, strconv.Itoa(prefs.SeekStepSec)},
		{prefBackgroundPlay, strconv.FormatBool(prefs.BackgroundPlay)},
		{prefCenterDoubleTapToggle, strconv.FormatBool(prefs.CenterDoubleTapToggle)},
		{prefDefaultRate, strconv.FormatFloat(prefs.DefaultRate, 'f', 2, 64)},
		{prefEndBehavior, string(prefs.EndBehavior)},
		{prefThemeMode, string(themeMode)},
		{prefSortField, string(sortField)},
		{prefSortDirection, string(sortDirection)},
	}
	stmts := make([]sqlStatement, 0, len(entries))
	for _, kv := range entries {
		stmts = append(stmts, sqlStatement{
			SQL:  `INSERT INTO preferences (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			Args: []any{kv[0], kv[1]},
		})
	}
	return s.db.Transaction(ctx, stmts)
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func asString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case nil:
		return ""
	default:
		return fmt.Sprint(x)
	}
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	case int:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}
