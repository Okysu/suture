package clipboard

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

// HubItem represents an item held in Suture's Huawei-style SuperHub (中转站).
type HubItem struct {
	Meta        protocol.HubItemMeta
	IsLocal     bool
	Downloaded  bool
	LocalPaths  []string // Available immediately if IsLocal or after lazy download
	LocalBytes  []byte   // For text or image items
	Downloading bool
	Error       string
}

// SuperHubHooks connects SuperHub to the network layer and clipboard manager.
type SuperHubHooks struct {
	BroadcastSync   func(meta protocol.HubItemMeta)
	BroadcastRemove func(itemID string)
	OnChanged       func()
}

// SuperHub implements a cross-device staging shelf (similar to Huawei SuperHub / 中转站).
// Users can drag files, images, or text into the hub on one device, see them
// instantly on all connected devices (metadata-first), and drag/copy them out
// on any device with Lazy Transfer.
type SuperHub struct {
	mu         sync.Mutex
	deviceID   string
	deviceName string
	clipMgr    *Manager
	hooks      SuperHubHooks
	items      map[string]*HubItem
}

// NewSuperHub creates a new SuperHub backed by the Lazy Transfer clipboard manager.
func NewSuperHub(deviceID, deviceName string, clipMgr *Manager, hooks SuperHubHooks) *SuperHub {
	h := &SuperHub{
		deviceID:   deviceID,
		deviceName: deviceName,
		clipMgr:    clipMgr,
		hooks:      hooks,
		items:      make(map[string]*HubItem),
	}
	clipMgr.keepStaged(func(id string) bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.items[id] != nil
	})
	return h
}

// AddLocalFiles pins one or more local files or folders into the SuperHub and syncs metadata to peers.
func (h *SuperHub) AddLocalFiles(paths []string) (*HubItem, error) {
	metas, flatPaths, rootPaths, total, err := collectLocalFiles(paths)
	if err != nil {
		return nil, err
	}
	if len(metas) == 0 || len(rootPaths) == 0 {
		return nil, fmt.Errorf("superhub: no readable files provided")
	}

	itemID := randomID()
	title := filepath.Base(rootPaths[0])
	if len(rootPaths) > 1 {
		title = fmt.Sprintf("%s (+%d)", filepath.Base(rootPaths[0]), len(rootPaths)-1)
	}

	meta := protocol.HubItemMeta{
		ItemID:       itemID,
		SourceDevice: h.deviceID,
		SourceName:   h.deviceName,
		Kind:         "files",
		Title:        title,
		Preview:      fmt.Sprintf("%d item(s) · %s", len(metas), formatBytes(total)),
		MIME:         "text/uri-list",
		TotalSize:    total,
		Files:        metas,
		CreatedAt:    time.Now().UnixMilli(),
		Pinned:       true,
	}

	// Register in clipMgr's localOffers using the same itemID so peers can lazy-fetch chunks.
	h.clipMgr.mu.Lock()
	h.clipMgr.localOffers[itemID] = &localOfferData{
		offer: protocol.ClipOffer{
			OfferID:      itemID,
			SourceDevice: h.deviceID,
			SourceName:   h.deviceName,
			Timestamp:    meta.CreatedAt,
			Formats:      []string{"text/uri-list"},
			TotalSize:    total,
			Files:        metas,
		},
		formats:   map[string][]byte{"text/uri-list": PathsToURIList(rootPaths)},
		filePaths: flatPaths,
		rootPaths: rootPaths,
		shelved:   true,
	}
	h.clipMgr.mu.Unlock()

	item := &HubItem{
		Meta:       meta,
		IsLocal:    true,
		Downloaded: true,
		LocalPaths: rootPaths,
	}

	h.mu.Lock()
	h.items[itemID] = item
	h.mu.Unlock()

	if h.hooks.BroadcastSync != nil {
		h.hooks.BroadcastSync(meta)
	}
	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}
	return item, nil
}

// AddLocalSnippet pins a text or image snippet into the SuperHub.
func (h *SuperHub) AddLocalSnippet(kind, title, mime string, data []byte) *HubItem {
	itemID := randomID()
	preview := truncatePreview(string(data), 100)
	if kind == "image" {
		preview = fmt.Sprintf("Image (%s · %s)", mime, formatBytes(int64(len(data))))
	}
	if title == "" {
		if kind == "image" {
			title = "Screenshot / Image"
		} else {
			title = truncatePreview(string(data), 36)
		}
	}

	meta := protocol.HubItemMeta{
		ItemID:       itemID,
		SourceDevice: h.deviceID,
		SourceName:   h.deviceName,
		Kind:         kind,
		Title:        title,
		Preview:      preview,
		MIME:         mime,
		TotalSize:    int64(len(data)),
		CreatedAt:    time.Now().UnixMilli(),
		Pinned:       true,
	}

	h.clipMgr.mu.Lock()
	h.clipMgr.localOffers[itemID] = &localOfferData{
		offer: protocol.ClipOffer{
			OfferID:      itemID,
			SourceDevice: h.deviceID,
			SourceName:   h.deviceName,
			Timestamp:    meta.CreatedAt,
			Formats:      []string{mime},
			TotalSize:    int64(len(data)),
		},
		formats: map[string][]byte{mime: append([]byte(nil), data...)},
		shelved: true,
	}
	h.clipMgr.mu.Unlock()

	item := &HubItem{
		Meta:       meta,
		IsLocal:    true,
		Downloaded: true,
		LocalBytes: append([]byte(nil), data...),
	}

	h.mu.Lock()
	h.items[itemID] = item
	h.mu.Unlock()

	if h.hooks.BroadcastSync != nil {
		h.hooks.BroadcastSync(meta)
	}
	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}
	return item
}

// HandleRemoteSync adds or updates a peer's SuperHub item metadata (no payload downloaded yet!).
func (h *SuperHub) HandleRemoteSync(meta protocol.HubItemMeta) {
	if meta.SourceDevice == h.deviceID {
		return
	}

	// Register a matching remoteOffer in clipMgr so FetchFiles/FetchFormat works seamlessly.
	h.clipMgr.mu.Lock()
	if _, exists := h.clipMgr.remoteOffers[meta.ItemID]; !exists {
		h.clipMgr.remoteOffers[meta.ItemID] = &HistoryEntry{
			Offer: protocol.ClipOffer{
				OfferID:      meta.ItemID,
				SourceDevice: meta.SourceDevice,
				SourceName:   meta.SourceName,
				Timestamp:    meta.CreatedAt,
				Formats:      []string{meta.MIME},
				TotalSize:    meta.TotalSize,
				PreviewText:  meta.Preview,
				Files:        meta.Files,
			},
			LocalData: make(map[string][]byte),
		}
	}
	h.clipMgr.mu.Unlock()

	h.mu.Lock()
	if _, exists := h.items[meta.ItemID]; !exists {
		h.items[meta.ItemID] = &HubItem{
			Meta:       meta,
			IsLocal:    false,
			Downloaded: false,
		}
	}
	h.mu.Unlock()

	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}
}

// HandleRemoteRemove deletes an item removed on a peer.
func (h *SuperHub) HandleRemoteRemove(itemID string) {
	h.mu.Lock()
	delete(h.items, itemID)
	h.mu.Unlock()
	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}
}

// Remove deletes an item locally and broadcasts removal to peers.
func (h *SuperHub) Remove(itemID string) {
	h.mu.Lock()
	delete(h.items, itemID)
	h.mu.Unlock()
	h.clipMgr.mu.Lock()
	delete(h.clipMgr.localOffers, itemID)
	h.clipMgr.mu.Unlock()
	if h.hooks.BroadcastRemove != nil {
		h.hooks.BroadcastRemove(itemID)
	}
	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}
}

// EnsureDownloaded lazily fetches the item's payload or files from the source device
// if not already present locally.
func (h *SuperHub) EnsureDownloaded(itemID string) (*HubItem, error) {
	h.mu.Lock()
	item, ok := h.items[itemID]
	if !ok {
		h.mu.Unlock()
		return nil, fmt.Errorf("superhub: item %s not found", itemID)
	}
	if item.Downloaded {
		cp := *item
		h.mu.Unlock()
		return &cp, nil
	}
	item.Downloading = true
	item.Error = ""
	meta := item.Meta
	h.mu.Unlock()

	if h.hooks.OnChanged != nil {
		h.hooks.OnChanged()
	}

	if meta.Kind == "files" {
		paths, err := h.clipMgr.FetchFiles(itemID)
		h.mu.Lock()
		if cur, ok := h.items[itemID]; ok {
			cur.Downloading = false
			if err != nil {
				cur.Error = shownError(err)
			} else {
				cur.LocalPaths = paths
				cur.Downloaded = true
			}
			cp := *cur
			h.mu.Unlock()
			if h.hooks.OnChanged != nil {
				h.hooks.OnChanged()
			}
			return &cp, err
		}
		h.mu.Unlock()
		return nil, err
	}

	data, err := h.clipMgr.FetchFormat(itemID, meta.MIME)
	h.mu.Lock()
	if cur, ok := h.items[itemID]; ok {
		cur.Downloading = false
		if err != nil {
			cur.Error = shownError(err)
		} else {
			cur.LocalBytes = data
			cur.Downloaded = true
		}
		cp := *cur
		h.mu.Unlock()
		if h.hooks.OnChanged != nil {
			h.hooks.OnChanged()
		}
		return &cp, err
	}
	h.mu.Unlock()
	return nil, err
}

// Items returns all SuperHub items sorted newest-first.
func (h *SuperHub) Items() []HubItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]HubItem, 0, len(h.items))
	for _, it := range h.items {
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Meta.CreatedAt > out[j].Meta.CreatedAt
	})
	return out
}

// AllMetas returns metadata of all items (used to sync newly connected peers).
func (h *SuperHub) AllMetas() []protocol.HubItemMeta {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]protocol.HubItemMeta, 0, len(h.items))
	for _, it := range h.items {
		out = append(out, it.Meta)
	}
	return out
}

// shownError leaves out what the user did.
func shownError(err error) string {
	if errors.Is(err, ErrCanceled) {
		return ""
	}
	return err.Error()
}
