package androidmedia

import (
	"context"
	"errors"

	"github.com/egoist/mygo"
)

const pluginID = "androidmedia"

// ErrPermissionRevoked indicates that a persisted SAF tree URI or media permission
// is no longer readable and needs re-authorization or removal by the user.
var ErrPermissionRevoked = errors.New("androidmedia: permission revoked")

// ErrWritePermissionRequired indicates that a SAF tree URI lacks write/delete permission
// and needs to be re-authorized by the user.
var ErrWritePermissionRequired = errors.New("androidmedia: write permission required")

// PermissionStatus describes the current video media library permission state.
type PermissionStatus string

const (
	PermissionGranted PermissionStatus = "granted"
	PermissionPartial PermissionStatus = "partial"
	PermissionDenied  PermissionStatus = "denied"
)

// PickedFolder is returned by PickFolder when the user picks or cancels a SAF directory.
type PickedFolder struct {
	Cancelled   bool   `json:"cancelled"`
	TreeURI     string `json:"treeUri"`
	DisplayName string `json:"displayName"`
}

// ScannedVideo describes one video discovered inside a SAF folder or MediaStore album.
type ScannedVideo struct {
	ContentURI string `json:"contentUri"`
	Title      string `json:"title"`
	DurationMS int64  `json:"durationMs"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	SizeBytes  int64  `json:"sizeBytes"`
	ModifiedAt int64  `json:"modifiedAt"`
	CapturedAt int64  `json:"capturedAt"`
}

// FolderScanResult contains the videos scanned from a SAF folder tree, or Revoked=true.
type FolderScanResult struct {
	Revoked bool           `json:"revoked"`
	Videos  []ScannedVideo `json:"videos"`
}

// PhotoAlbum summarizes a MediaStore video bucket shown in the one-shot album picker.
type PhotoAlbum struct {
	BucketID         string `json:"bucketId"`
	DisplayName      string `json:"displayName"`
	VideoCount       int    `json:"videoCount"`
	LatestModifiedAt int64  `json:"latestModifiedAt"`
	CoverURI         string `json:"coverUri"`
}

// VideoMetadata contains probed duration, dimensions, and capture timestamp for a video URI.
type VideoMetadata struct {
	DurationMS int64 `json:"durationMs"`
	Width      int   `json:"width"`
	Height     int   `json:"height"`
	CapturedAt int64 `json:"capturedAt"`
}

// PickFolder launches Android's SAF directory picker and persists read permission.
func PickFolder(ctx context.Context) (PickedFolder, error) {
	var out PickedFolder
	err := mygo.Native(pluginID).Call(ctx, "pickFolder", nil, &out)
	return out, mapError(err)
}

// ListFolderVideos scans videos inside a persisted SAF tree URI.
func ListFolderVideos(ctx context.Context, treeURI string, includeSubfolders bool) (FolderScanResult, error) {
	var out FolderScanResult
	err := mygo.Native(pluginID).Call(ctx, "listFolderVideos", map[string]any{
		"treeUri":           treeURI,
		"includeSubfolders": includeSubfolders,
	}, &out)
	if out.Revoked && err == nil {
		return out, ErrPermissionRevoked
	}
	return out, mapError(err)
}

// RequestVideoPermission checks/requests Android MediaStore video read access.
func RequestVideoPermission(ctx context.Context) (PermissionStatus, error) {
	var out struct {
		Status PermissionStatus `json:"status"`
	}
	err := mygo.Native(pluginID).Call(ctx, "requestVideoPermission", nil, &out)
	return out.Status, mapError(err)
}

// ListPhotoAlbums returns available MediaStore video buckets without storing any selection.
func ListPhotoAlbums(ctx context.Context) ([]PhotoAlbum, error) {
	var out struct {
		Albums []PhotoAlbum `json:"albums"`
	}
	err := mygo.Native(pluginID).Call(ctx, "listPhotoAlbums", nil, &out)
	return out.Albums, mapError(err)
}

// ListAlbumVideos returns videos belonging to a specific MediaStore bucket ID.
func ListAlbumVideos(ctx context.Context, bucketID string) ([]ScannedVideo, error) {
	var out struct {
		Videos []ScannedVideo `json:"videos"`
	}
	err := mygo.Native(pluginID).Call(ctx, "listAlbumVideos", map[string]any{
		"bucketId": bucketID,
	}, &out)
	return out.Videos, mapError(err)
}

// GetThumbnail returns a local cached JPEG thumbnail path for contentURI.
func GetThumbnail(ctx context.Context, contentURI, cacheKey string) (string, error) {
	var out struct {
		Path string `json:"path"`
	}
	err := mygo.Native(pluginID).Call(ctx, "getThumbnail", map[string]any{
		"contentUri": contentURI,
		"cacheKey":   cacheKey,
	}, &out)
	return out.Path, mapError(err)
}

// ExtractMetadata probes duration and dimensions for contentURI via MediaMetadataRetriever.
func ExtractMetadata(ctx context.Context, contentURI string) (VideoMetadata, error) {
	var out VideoMetadata
	err := mygo.Native(pluginID).Call(ctx, "extractMetadata", map[string]any{
		"contentUri": contentURI,
	}, &out)
	return out, mapError(err)
}

// MoveTaskToBack sends the Android activity task to the background without quitting.
func MoveTaskToBack(ctx context.Context) error {
	return mapError(mygo.Native(pluginID).Call(ctx, "moveTaskToBack", nil, nil))
}

// SetOrientation sets the Android activity screen orientation ("auto", "landscape", "portrait").
func SetOrientation(ctx context.Context, mode string) error {
	return mapError(mygo.Native(pluginID).Call(ctx, "setOrientation", map[string]any{
		"mode": mode,
	}, nil))
}

// SetKeepScreenOn toggles FLAG_KEEP_SCREEN_ON on the Android activity window.
func SetKeepScreenOn(ctx context.Context, on bool) error {
	return mapError(mygo.Native(pluginID).Call(ctx, "setKeepScreenOn", map[string]any{
		"on": on,
	}, nil))
}

// SetImmersive hides or shows Android system status and navigation bars.
func SetImmersive(ctx context.Context, on bool) error {
	return mapError(mygo.Native(pluginID).Call(ctx, "setImmersive", map[string]any{
		"on": on,
	}, nil))
}

// DeleteVideo permanently deletes a video file identified by contentURI.
func DeleteVideo(ctx context.Context, contentURI string) (bool, error) {
	var out struct {
		Deleted bool `json:"deleted"`
	}
	err := mygo.Native(pluginID).Call(ctx, "deleteVideo", map[string]any{
		"contentUri": contentURI,
	}, &out)
	return out.Deleted, mapError(err)
}

// BatchDeleteResult reports the per-URI outcome of DeleteVideos.
type BatchDeleteResult struct {
	DeletedURIs             []string `json:"deletedUris"`
	Cancelled               bool     `json:"cancelled"`
	WritePermissionRequired bool     `json:"writePermissionRequired"`
}

// DeleteVideos permanently deletes a batch of video files identified by contentURIs.
func DeleteVideos(ctx context.Context, contentURIs []string) (BatchDeleteResult, error) {
	var out BatchDeleteResult
	err := mygo.Native(pluginID).Call(ctx, "deleteVideos", map[string]any{
		"contentUris": contentURIs,
	}, &out)
	return out, mapError(err)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	var pe *mygo.NativeError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "PermissionRevoked":
			return ErrPermissionRevoked
		case "WritePermissionRequired":
			return ErrWritePermissionRequired
		}
	}
	return err
}
