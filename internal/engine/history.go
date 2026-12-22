package engine

import (
	"crypto/rand"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/history"
	"github.com/okysu/suture/internal/protocol"
)

// HistoryMemoryOnly is the HistoryDays value that keeps history off the disk.
const HistoryMemoryOnly = -1

// ErrSourceOffline means content that was never downloaded cannot be, because
// the device that has it is not connected.
var ErrSourceOffline = errors.New("source device is not connected")

func retention(days int) time.Duration {
	return time.Duration(max(days, 0)) * 24 * time.Hour
}

// History returns the clipboard timeline.
func (e *Engine) History() *history.Store { return e.history }

func (e *Engine) historyDir() string {
	if e.cfgPath != "" {
		return filepath.Join(filepath.Dir(e.cfgPath), "history")
	}
	return filepath.Join(config.ConfigDir(), "history")
}

// OpenHistory loads the saved timeline. It may block while the system unlocks
// the credential store; until then, and when there is none, the timeline is in
// memory only.
func (e *Engine) OpenHistory() error {
	cfg := e.Config()
	if cfg.HistoryDays == HistoryMemoryOnly {
		return nil
	}
	err := func() error {
		key, err := historyKey(cfg.DeviceID)
		if err != nil {
			return err
		}
		return e.history.Open(e.historyDir(), key)
	}()
	msg := ""
	if err != nil {
		log.Printf("[suture] clipboard history stays in memory: %v", err)
		msg = err.Error()
	}
	e.mu.Lock()
	e.historyErr = msg
	e.mu.Unlock()
	e.notify()
	return err
}

// historyKey returns the key the history is encrypted with, from the system's
// credential store, and makes one the first time.
func historyKey(deviceID string) ([]byte, error) {
	store, name := mygo.Secrets.Service("Suture"), "history-key-"+deviceID
	key, err := store.Get(name)
	if err == nil && len(key) == history.KeySize {
		return key, nil
	}
	if err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		return nil, err
	}
	key = make([]byte, history.KeySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, store.Set(name, key)
}

// SetHistoryDays sets how long history is kept: days, 0 for as long as it
// fits, or HistoryMemoryOnly, which deletes what is on disk.
func (e *Engine) SetHistoryDays(days int) error {
	e.mu.Lock()
	e.cfg.HistoryDays = days
	e.mu.Unlock()
	e.saveConfig()
	e.history.SetRetention(retention(days))
	if days == HistoryMemoryOnly {
		return e.history.Detach()
	}
	if !e.history.Persistent() {
		return e.OpenHistory()
	}
	return nil
}

// SetUIPrefs changes the settings only the interface reads, and saves them.
func (e *Engine) SetUIPrefs(change func(cfg *config.Config)) {
	e.mu.Lock()
	change(e.cfg)
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

// SuspendLockKey stops the pointer lock key from working, while the settings
// record a new one.
func (e *Engine) SuspendLockKey(suspend bool) { e.lockKeySuspended.Store(suspend) }

func (e *Engine) clipboardEnabled() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.EnableClipboard
}

// record adds a copy, made here or on a peer, to the timeline.
func (e *Engine) record(c clipboard.HistoryEntry) {
	entry, data := toHistory(c)
	if entry.Kind == "" {
		return
	}
	e.history.Add(entry, data)
}

func toHistory(c clipboard.HistoryEntry) (history.Entry, []byte) {
	o := c.Offer
	entry := history.Entry{
		ID:         o.OfferID,
		SourceID:   o.SourceDevice,
		SourceName: o.SourceName,
		Local:      c.IsLocal,
		Size:       o.TotalSize,
	}
	if len(o.Files) > 0 {
		entry.Kind = history.KindFiles
		for _, f := range o.Files {
			if !strings.Contains(strings.Trim(f.RelPath, "/"), "/") {
				entry.Files = append(entry.Files, f.Name)
			}
		}
		entry.Paths = append([]string(nil), c.StagedPaths...)
		return entry, nil
	}
	image := ""
	for _, f := range o.Formats {
		if f == "text/plain" {
			text := c.LocalData[f]
			entry.Kind = history.KindText
			if text == nil {
				entry.Text, entry.Partial = o.PreviewText, true
				return entry, nil
			}
			if strings.TrimSpace(string(text)) == "" {
				return history.Entry{}, nil
			}
			return entry, text
		}
		if strings.HasPrefix(f, "image/") && (image == "" || f == "image/png") {
			image = f
		}
	}
	if image == "" {
		return history.Entry{}, nil // nothing the list could show
	}
	entry.Kind, entry.MIME = history.KindImage, image
	return entry, c.LocalData[image]
}

// fetched completes an entry whose content just arrived from its device.
func (e *Engine) fetched(offerID, format string, data []byte, paths []string) {
	entry := e.history.Get(offerID)
	switch {
	case entry == nil:
	case len(paths) > 0:
		e.history.Fill(offerID, nil, paths)
	case format == "text/plain" && entry.Partial, format == entry.MIME && entry.BlobSize == 0:
		e.history.Fill(offerID, data, nil)
	}
}

// content returns what an entry holds, downloading it when it is still on the
// device it was copied on.
func (e *Engine) content(id string) (formats map[string][]byte, paths []string, err error) {
	entry := e.history.Get(id)
	if entry == nil {
		return nil, nil, history.ErrNoData
	}
	e.mu.RLock()
	online := entry.SourceID == e.cfg.DeviceID || e.peers[entry.SourceID] != nil
	e.mu.RUnlock()

	if entry.Kind == history.KindFiles {
		if allExist(entry.Paths) {
			return nil, entry.Paths, nil
		}
		if entry.Local {
			return nil, nil, history.ErrNoData
		}
		if !online {
			return nil, nil, ErrSourceOffline
		}
		paths, err := e.clipMgr.FetchFiles(id)
		if err == nil && !allExist(paths) {
			err = history.ErrNoData
		}
		return nil, paths, err
	}

	mime := "text/plain"
	if entry.Kind == history.KindImage {
		mime = entry.MIME
	}
	// The original formats, such as a web page's rich text, while still here.
	if cached := e.clipMgr.CachedFormats(id); len(cached[mime]) > 0 {
		return cached, nil, nil
	}
	data, err := e.history.Data(id)
	if err != nil && !entry.Local {
		if !online {
			return nil, nil, ErrSourceOffline
		}
		data, err = e.clipMgr.FetchFormat(id, mime)
	}
	if err != nil {
		return nil, nil, err
	}
	return map[string][]byte{mime: data}, nil, nil
}

func allExist(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return len(paths) > 0
}

// CopyFromHistory puts an entry on the clipboard, here and on the peers. It
// blocks while content is downloaded.
func (e *Engine) CopyFromHistory(id string) error {
	formats, paths, err := e.content(id)
	if err != nil {
		return err
	}
	bridge := e.ClipboardBridge()
	if bridge == nil {
		return errors.New("clipboard is not ready")
	}
	return bridge.WriteAgain(formats, paths)
}

// PinFromHistory puts an entry on the SuperHub shelf.
func (e *Engine) PinFromHistory(id string) error {
	formats, paths, err := e.content(id)
	if err != nil {
		return err
	}
	if len(paths) > 0 {
		_, err := e.superHub.AddLocalFiles(paths)
		return err
	}
	entry := e.history.Get(id)
	if entry != nil && entry.Kind == history.KindImage {
		e.superHub.AddLocalSnippet("image", "", entry.MIME, formats[entry.MIME])
		return nil
	}
	e.superHub.AddLocalSnippet("text", "", "text/plain", formats["text/plain"])
	return nil
}

// LockKeys are the keys that can lock the pointer to the current screen. They
// work alone, so they are keys nothing types with.
var LockKeys = map[string]protocol.VirtualKey{
	"ScrollLock": protocol.KeyScrollLock, "Pause": protocol.KeyPause,
	"F1": protocol.KeyF1, "F2": protocol.KeyF2, "F3": protocol.KeyF3, "F4": protocol.KeyF4,
	"F5": protocol.KeyF5, "F6": protocol.KeyF6, "F7": protocol.KeyF7, "F8": protocol.KeyF8,
	"F9": protocol.KeyF9, "F10": protocol.KeyF10, "F11": protocol.KeyF11, "F12": protocol.KeyF12,
}
