package history

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/image/draw"
)

const (
	// KeySize is the length of the key Open takes.
	KeySize = 32

	maxEntries    = 10000
	maxBlob       = 32 << 20 // larger images are listed, not kept
	maxDiskBlobs  = 1 << 30
	maxMemBlobs   = 128 << 20
	thumbSide     = 192
	maxThumbInput = 64 << 20 // pixels
	saveDelay     = 800 * time.Millisecond
	indexName     = "history.bin"
)

var magic = []byte("SUTHIST1")

// ErrNoData means the entry's content is not on this device.
var ErrNoData = errors.New("history: content is not kept on this device")

// Store is the timeline, oldest entry first. It starts in memory; Open ties it
// to a folder. All methods are safe for concurrent use.
type Store struct {
	mu        sync.Mutex
	entries   []*Entry
	byID      map[string]*Entry
	version   uint64
	retention time.Duration // 0 keeps entries until the store is full

	dir   string
	aead  cipher.AEAD
	blobs map[string][]byte // in memory, while there is no folder
	timer *time.Timer
	dirty bool

	saveMu   sync.Mutex // serializes writing the index
	onChange func()
}

// New returns a store in memory. onChange runs after each change, on the
// goroutine that made it.
func New(retention time.Duration, onChange func()) *Store {
	return &Store{byID: map[string]*Entry{}, blobs: map[string][]byte{}, retention: retention, onChange: onChange}
}

func (s *Store) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// Open loads the timeline kept in dir, encrypted with key, merges what was
// copied meanwhile, and keeps the store there from now on.
func (s *Store) Open(dir string, key []byte) error {
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var saved []*Entry
	path := filepath.Join(dir, indexName)
	sealed, err := os.ReadFile(path)
	switch {
	case err == nil:
		plain, err := unseal(aead, indexName, sealed)
		if err == nil {
			err = json.Unmarshal(plain, &saved)
		}
		if err != nil {
			// Never overwrite what another key may still open.
			aside := fmt.Sprintf("%s.unreadable-%d", path, time.Now().Unix())
			if rerr := os.Rename(path, aside); rerr != nil {
				return fmt.Errorf("history: %w", err)
			}
			log.Printf("[suture] history cannot be read (%v); kept as %s", err, aside)
			saved = nil
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}

	s.mu.Lock()
	s.dir, s.aead = dir, aead
	all := make([]*Entry, 0, len(saved)+len(s.entries))
	byID := make(map[string]*Entry, cap(all))
	for _, e := range append(saved, s.entries...) {
		if e == nil || byID[e.ID] != nil {
			continue
		}
		e.index()
		byID[e.ID] = e
		all = append(all, e)
	}
	s.entries, s.byID = all, byID
	for name, b := range s.blobs {
		if err := s.writeBlobLocked(name, b); err != nil {
			log.Printf("[suture] history: %v", err)
		}
	}
	s.blobs = map[string][]byte{}
	s.pruneLocked()
	s.removeOrphansLocked()
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
	return nil
}

// Persistent reports whether the timeline is kept on disk.
func (s *Store) Persistent() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir != ""
}

// Detach deletes what is on disk and keeps the timeline in memory only.
// Images kept on disk go with it.
func (s *Store) Detach() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	dir := s.dir
	s.dir, s.aead = "", nil
	kept := s.entries[:0:0]
	for _, e := range s.entries {
		cp := *e
		cp.BlobSize, cp.HasThumb = 0, false
		if e.Kind == KindText && e.BlobSize > 0 {
			cp.Partial = true
		}
		kept = append(kept, &cp)
		s.byID[e.ID] = &cp
	}
	s.entries = kept
	s.version++
	s.mu.Unlock()
	s.changed()
	if dir == "" {
		return nil
	}
	return DeleteFiles(dir)
}

// DeleteFiles removes the files a store wrote to dir, and nothing else.
func DeleteFiles(dir string) error {
	var errs []error
	for _, pattern := range []string{indexName + "*", "*.blob"} {
		names, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, n := range names {
			errs = append(errs, os.Remove(n))
		}
	}
	return errors.Join(errs...)
}

// Version changes whenever the timeline does.
func (s *Store) Version() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

// All returns the timeline, newest first, and its version.
func (s *Store) All() ([]*Entry, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Entry, len(s.entries))
	for i, e := range s.entries {
		out[len(out)-1-i] = e
	}
	return out, s.version
}

// Get returns an entry, or nil.
func (s *Store) Get(id string) *Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

// Add appends an entry with its data: the whole text, or an image's bytes.
// data may be nil when the content is not on this device yet.
func (s *Store) Add(e Entry, data []byte) {
	if e.ID == "" {
		return
	}
	if e.Time == 0 {
		e.Time = time.Now().UnixMilli()
	}
	thumb := prepare(&e, data)
	s.mu.Lock()
	if s.byID[e.ID] != nil {
		s.mu.Unlock()
		return
	}
	if n := len(s.entries); n > 0 && sameText(s.entries[n-1], &e) {
		// The same text again, such as a remote copy landing back here.
		s.mu.Unlock()
		return
	}
	s.storeDataLocked(&e, data, thumb)
	e.index()
	s.entries = append(s.entries, &e)
	s.byID[e.ID] = &e
	s.pruneLocked()
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
}

// Fill gives an entry content that arrived later: a text or image, or the
// paths of downloaded files.
func (s *Store) Fill(id string, data []byte, paths []string) {
	old := s.Get(id)
	if old == nil {
		return
	}
	e := *old
	if len(paths) > 0 {
		e.Paths = append([]string(nil), paths...)
	}
	var thumb []byte
	if len(data) > 0 {
		thumb = prepare(&e, data)
	}
	s.mu.Lock()
	if s.byID[id] != old {
		s.mu.Unlock()
		return
	}
	if len(data) > 0 {
		s.storeDataLocked(&e, data, thumb)
	}
	e.index()
	s.byID[id] = &e
	for i, x := range s.entries {
		if x == old {
			s.entries[i] = &e
		}
	}
	s.pruneLocked()
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
}

func sameText(a, b *Entry) bool {
	return a.Text != "" && a.Text == b.Text && a.Kind == b.Kind && a.Size == b.Size && !a.Partial && !b.Partial
}

// prepare fills in what data tells about e, and returns an image's thumbnail.
func prepare(e *Entry, data []byte) (thumb []byte) {
	switch e.Kind {
	case KindText, KindLink:
		if data == nil {
			return nil
		}
		text := string(data)
		e.Kind = ClassifyText(text)
		e.Secret = LooksSecret(text)
		e.Size = int64(len(data))
		e.Partial = false
		e.Text = text
		if len(text) > maxInlineText {
			e.Text = string(bytes.ToValidUTF8(data[:maxInlineText], nil))
		}
	case KindImage:
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		e.Width, e.Height, e.Size = cfg.Width, cfg.Height, int64(len(data))
		if cfg.Width*cfg.Height > maxThumbInput {
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		if m := max(w, h); m > thumbSide {
			w, h = max(w*thumbSide/m, 1), max(h*thumbSide/m, 1)
		}
		small := image.NewRGBA(image.Rect(0, 0, w, h))
		draw.Draw(small, small.Bounds(), image.White, image.Point{}, draw.Src)
		draw.ApproxBiLinear.Scale(small, small.Bounds(), img, b, draw.Over, nil)
		var out bytes.Buffer
		if jpeg.Encode(&out, small, &jpeg.Options{Quality: 82}) == nil {
			return out.Bytes()
		}
	}
	return nil
}

func (s *Store) storeDataLocked(e *Entry, data, thumb []byte) {
	needBlob := e.Kind == KindImage || len(data) > maxInlineText
	if len(data) == 0 || !needBlob {
		return
	}
	if len(data) > maxBlob {
		e.Partial = e.Kind != KindImage
		return
	}
	if err := s.writeBlobLocked(e.ID, data); err != nil {
		log.Printf("[suture] history: %v", err)
		e.Partial = e.Kind != KindImage
		return
	}
	e.BlobSize = int64(len(data))
	if thumb != nil && s.writeBlobLocked(e.ID+"-t", thumb) == nil {
		e.HasThumb = true
	}
}

// Data returns an entry's whole text or its image.
func (s *Store) Data(id string) ([]byte, error) {
	e := s.Get(id)
	if e == nil {
		return nil, ErrNoData
	}
	if e.BlobSize > 0 {
		return s.readBlob(id)
	}
	if (e.Kind == KindText || e.Kind == KindLink) && !e.Partial {
		return []byte(e.Text), nil
	}
	return nil, ErrNoData
}

// Thumb returns an image's thumbnail, a JPEG.
func (s *Store) Thumb(id string) ([]byte, error) { return s.readBlob(id + "-t") }

// Delete removes one entry.
func (s *Store) Delete(id string) {
	s.mu.Lock()
	e := s.byID[id]
	if e == nil {
		s.mu.Unlock()
		return
	}
	s.dropLocked(func(x *Entry) bool { return x == e })
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
}

// Clear removes everything, also from disk, at once.
func (s *Store) Clear() error {
	s.mu.Lock()
	s.dropLocked(func(*Entry) bool { return true })
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
	return s.Flush()
}

// SetRetention sets how long entries are kept, 0 for as long as they fit.
func (s *Store) SetRetention(d time.Duration) {
	s.mu.Lock()
	s.retention = d
	s.pruneLocked()
	s.touchLocked()
	s.mu.Unlock()
	s.changed()
}

// Prune drops entries that got too old; Add does so too.
func (s *Store) Prune() {
	s.mu.Lock()
	n := len(s.entries)
	s.pruneLocked()
	dropped := len(s.entries) != n
	if dropped {
		s.touchLocked()
	}
	s.mu.Unlock()
	if dropped {
		s.changed()
	}
}

func (s *Store) pruneLocked() {
	limit := int64(maxDiskBlobs)
	if s.dir == "" {
		limit = maxMemBlobs
	}
	// From the newest back: what still fits stays.
	drop := map[*Entry]bool{}
	var used int64
	cutoff := time.Now().Add(-s.retention).UnixMilli()
	for i := len(s.entries) - 1; i >= 0; i-- {
		e := s.entries[i]
		used += e.BlobSize
		if len(s.entries)-i > maxEntries || s.retention > 0 && e.Time < cutoff || e.BlobSize > 0 && used > limit {
			drop[e] = true
		}
	}
	if len(drop) > 0 {
		s.dropLocked(func(e *Entry) bool { return drop[e] })
	}
}

func (s *Store) dropLocked(gone func(*Entry) bool) {
	kept := s.entries[:0:0]
	for _, e := range s.entries {
		if !gone(e) {
			kept = append(kept, e)
			continue
		}
		delete(s.byID, e.ID)
		for _, name := range []string{e.ID, e.ID + "-t"} {
			delete(s.blobs, name)
			if s.dir != "" && e.BlobSize > 0 {
				_ = os.Remove(s.blobPath(name))
			}
		}
	}
	s.entries = kept
}

func (s *Store) removeOrphansLocked() {
	files, _ := filepath.Glob(filepath.Join(s.dir, "*.blob"))
	known := map[string]bool{}
	for _, e := range s.entries {
		if e.BlobSize > 0 {
			known[s.blobPath(e.ID)], known[s.blobPath(e.ID+"-t")] = true, true
		}
	}
	for _, f := range files {
		if !known[f] {
			_ = os.Remove(f)
		}
	}
}

// touchLocked notes a change and saves it a moment later, so that a burst of
// copies writes the index once.
func (s *Store) touchLocked() {
	s.version++
	if s.dir == "" {
		return
	}
	s.dirty = true
	if s.timer == nil {
		s.timer = time.AfterFunc(saveDelay, func() {
			if err := s.Flush(); err != nil {
				log.Printf("[suture] saving history: %v", err)
			}
		})
	}
}

// Flush writes pending changes to disk.
func (s *Store) Flush() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if s.dir == "" || !s.dirty {
		s.mu.Unlock()
		return nil
	}
	s.dirty = false
	dir, aead := s.dir, s.aead
	list := append([]*Entry(nil), s.entries...) // entries are never changed in place
	s.mu.Unlock()

	err := func() error {
		plain, err := json.Marshal(list)
		if err != nil {
			return err
		}
		sealed, err := seal(aead, indexName, plain)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(dir, indexName), sealed)
	}()
	if err != nil {
		s.mu.Lock()
		s.dirty = true
		s.mu.Unlock()
	}
	return err
}

func (s *Store) blobPath(name string) string { return filepath.Join(s.dir, name+".blob") }

func (s *Store) writeBlobLocked(name string, b []byte) error {
	if s.dir == "" {
		s.blobs[name] = b
		return nil
	}
	if name != filepath.Base(name) {
		return fmt.Errorf("invalid entry ID %q", name)
	}
	sealed, err := seal(s.aead, name, b)
	if err != nil {
		return err
	}
	return writeFile(s.blobPath(name), sealed)
}

func (s *Store) readBlob(name string) ([]byte, error) {
	s.mu.Lock()
	b, ok := s.blobs[name]
	dir, aead := s.dir, s.aead
	path := s.blobPath(name)
	s.mu.Unlock()
	if ok {
		return b, nil
	}
	if dir == "" || name != filepath.Base(name) {
		return nil, ErrNoData
	}
	sealed, err := os.ReadFile(path)
	if err != nil {
		return nil, ErrNoData
	}
	return unseal(aead, name, sealed)
}

func writeFile(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// seal encrypts b, bound to name so that files cannot be swapped.
func seal(aead cipher.AEAD, name string, b []byte) ([]byte, error) {
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte(nil), magic...), nonce...)
	return aead.Seal(out, nonce, b, append(append([]byte(nil), magic...), name...)), nil
}

func unseal(aead cipher.AEAD, name string, b []byte) ([]byte, error) {
	head := len(magic) + aead.NonceSize()
	if len(b) < head || !bytes.Equal(b[:len(magic)], magic) {
		return nil, errors.New("not a history file")
	}
	return aead.Open(nil, b[len(magic):head], b[head:], append(append([]byte(nil), magic...), name...))
}
