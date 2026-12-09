package library

import (
	"context"

	"github.com/wnanbei/kino/plugins/androidmedia"
)

// Provider abstracts platform-specific Android media access so the library
// domain layer can be unit tested deterministically on the host.
type Provider interface {
	PickFolder(ctx context.Context) (androidmedia.PickedFolder, error)
	ListFolderVideos(ctx context.Context, treeURI string, includeSubfolders bool) (androidmedia.FolderScanResult, error)
	RequestVideoPermission(ctx context.Context) (androidmedia.PermissionStatus, error)
	ListPhotoAlbums(ctx context.Context) ([]androidmedia.PhotoAlbum, error)
	ListAlbumVideos(ctx context.Context, bucketID string) ([]androidmedia.ScannedVideo, error)
	GetThumbnail(ctx context.Context, contentURI, cacheKey string) (string, error)
	ExtractMetadata(ctx context.Context, contentURI string) (androidmedia.VideoMetadata, error)
	DeleteVideos(ctx context.Context, contentURIs []string) (androidmedia.BatchDeleteResult, error)
	MoveTaskToBack(ctx context.Context) error
}

type androidProvider struct{}

// NewAndroidProvider returns the production Provider backed by plugins/androidmedia.
func NewAndroidProvider() Provider {
	return androidProvider{}
}

func (androidProvider) PickFolder(ctx context.Context) (androidmedia.PickedFolder, error) {
	return androidmedia.PickFolder(ctx)
}

func (androidProvider) ListFolderVideos(ctx context.Context, treeURI string, includeSubfolders bool) (androidmedia.FolderScanResult, error) {
	return androidmedia.ListFolderVideos(ctx, treeURI, includeSubfolders)
}

func (androidProvider) RequestVideoPermission(ctx context.Context) (androidmedia.PermissionStatus, error) {
	return androidmedia.RequestVideoPermission(ctx)
}

func (androidProvider) ListPhotoAlbums(ctx context.Context) ([]androidmedia.PhotoAlbum, error) {
	return androidmedia.ListPhotoAlbums(ctx)
}

func (androidProvider) ListAlbumVideos(ctx context.Context, bucketID string) ([]androidmedia.ScannedVideo, error) {
	return androidmedia.ListAlbumVideos(ctx, bucketID)
}

func (androidProvider) GetThumbnail(ctx context.Context, contentURI, cacheKey string) (string, error) {
	return androidmedia.GetThumbnail(ctx, contentURI, cacheKey)
}

func (androidProvider) ExtractMetadata(ctx context.Context, contentURI string) (androidmedia.VideoMetadata, error) {
	return androidmedia.ExtractMetadata(ctx, contentURI)
}

func (androidProvider) DeleteVideos(ctx context.Context, contentURIs []string) (androidmedia.BatchDeleteResult, error) {
	return androidmedia.DeleteVideos(ctx, contentURIs)
}

func (androidProvider) MoveTaskToBack(ctx context.Context) error {
	return androidmedia.MoveTaskToBack(ctx)
}
