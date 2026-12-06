package library

import (
	"container/list"
	"context"
	"log"
	"os"
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/wnanbei/kino/internal/library"
	"github.com/wnanbei/kino/plugins/androidmedia"
)

const defaultThumbCacheCap = 80

type thumbEntry struct {
	uri string
	bmp *ui.Bitmap
}

// ThumbLoadedFunc is called when a thumbnail or probed video metadata finishes loading.
type ThumbLoadedFunc func(uri, thumbPath string, meta androidmedia.VideoMetadata)

// ThumbManager asynchronously fetches, decodes, and LRU-caches video thumbnails.
type ThumbManager struct {
	mu       sync.Mutex
	cap      int
	items    map[string]*list.Element
	order    *list.List
	inFlight map[string]bool
	failed   map[string]bool
	sem      chan struct{}

	svc      *library.Service
	provider library.Provider
	onLoaded ThumbLoadedFunc
}

// NewThumbManager creates a bounded thumbnail loader and bitmap cache.
func NewThumbManager(svc *library.Service, provider library.Provider, onLoaded ThumbLoadedFunc) *ThumbManager {
	return &ThumbManager{
		cap:      defaultThumbCacheCap,
		items:    make(map[string]*list.Element, defaultThumbCacheCap),
		order:    list.New(),
		inFlight: make(map[string]bool),
		failed:   make(map[string]bool),
		sem:      make(chan struct{}, 3),
		svc:      svc,
		provider: provider,
		onLoaded: onLoaded,
	}
}

// Get returns a cached thumbnail bitmap if ready, or schedules background loading once.
func (m *ThumbManager) Get(contentURI, existingPath string, needMeta bool) *ui.Bitmap {
	m.mu.Lock()
	if elem, ok := m.items[contentURI]; ok {
		m.order.MoveToFront(elem)
		bmp := elem.Value.(*thumbEntry).bmp
		m.mu.Unlock()
		return bmp
	}
	if m.inFlight[contentURI] || m.failed[contentURI] || m.provider == nil {
		m.mu.Unlock()
		return nil
	}
	m.inFlight[contentURI] = true
	m.mu.Unlock()

	go m.load(contentURI, existingPath, needMeta)
	return nil
}

// Clear drops all cached thumbnail bitmaps, e.g. on memory warnings.
func (m *ThumbManager) Clear() {
	m.mu.Lock()
	m.items = make(map[string]*list.Element, m.cap)
	m.order.Init()
	clear(m.failed)
	m.mu.Unlock()
}

// ResetFailed clears previously failed thumbnail entries so a manual refresh can retry them.
func (m *ThumbManager) ResetFailed() {
	m.mu.Lock()
	clear(m.failed)
	m.mu.Unlock()
}

func (m *ThumbManager) load(contentURI, existingPath string, needMeta bool) {
	m.sem <- struct{}{}
	defer func() {
		<-m.sem
		m.mu.Lock()
		delete(m.inFlight, contentURI)
		m.mu.Unlock()
	}()

	ctx := context.Background()
	var (
		thumbPath = existingPath
		data      []byte
		err       error
	)

	if thumbPath != "" {
		data, err = os.ReadFile(thumbPath)
		if err != nil || len(data) == 0 {
			thumbPath = ""
		}
	}

	if thumbPath == "" {
		thumbPath, err = m.provider.GetThumbnail(ctx, contentURI, library.CacheKey(contentURI))
		if err != nil {
			log.Printf("kino: get thumbnail failed for %s: %v", contentURI, err)
		} else if thumbPath != "" {
			data, err = os.ReadFile(thumbPath)
			if err != nil {
				log.Printf("kino: read thumbnail file %s failed: %v", thumbPath, err)
				thumbPath = ""
			} else if m.svc != nil {
				_ = m.svc.UpdateVideoThumb(ctx, contentURI, thumbPath)
			}
		}
	}

	var meta androidmedia.VideoMetadata
	if needMeta {
		if probed, merr := m.provider.ExtractMetadata(ctx, contentURI); merr == nil && probed.DurationMS > 0 {
			meta = probed
			if m.svc != nil {
				_ = m.svc.UpdateVideoMeta(ctx, contentURI, meta.DurationMS, meta.Width, meta.Height)
			}
		}
	}

	var bmp *ui.Bitmap
	if len(data) > 0 {
		decoded, derr := ui.DecodeBitmapScaled(data, 480)
		if derr == nil {
			bmp = decoded
		} else {
			log.Printf("kino: decode thumbnail failed for %s: %v", contentURI, derr)
		}
	}

	m.mu.Lock()
	if bmp != nil {
		if elem, ok := m.items[contentURI]; ok {
			elem.Value.(*thumbEntry).bmp = bmp
			m.order.MoveToFront(elem)
		} else {
			elem := m.order.PushFront(&thumbEntry{uri: contentURI, bmp: bmp})
			m.items[contentURI] = elem
			for m.order.Len() > m.cap {
				back := m.order.Back()
				if back == nil {
					break
				}
				entry := back.Value.(*thumbEntry)
				delete(m.items, entry.uri)
				m.order.Remove(back)
			}
		}
	} else {
		m.failed[contentURI] = true
	}
	m.mu.Unlock()

	if (bmp != nil || meta.DurationMS > 0) && m.onLoaded != nil {
		m.onLoaded(contentURI, thumbPath, meta)
	}
}
