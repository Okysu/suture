package clipboard

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

const ChunkSize = 256 * 1024 // 256 KiB streaming chunks

// TransferState tracks an active or completed lazy clipboard/file transfer.
type TransferState struct {
	RequestID   string
	OfferID     string
	Format      string
	FileName    string
	BytesDone   int64
	TotalBytes  int64
	Completed   bool
	Error       string
	StartedAt   time.Time
	StagedPaths []string
}

// HistoryEntry records a clipboard offer (local or remote) for inspection & re-copy.
type HistoryEntry struct {
	Offer       protocol.ClipOffer
	IsLocal     bool
	Fetched     bool
	StagedPaths []string
	LocalData   map[string][]byte // Only populated if local or already fetched
}

// TransportHooks decouples the clipboard manager from the networking layer.
type TransportHooks struct {
	BroadcastOffer func(offer protocol.ClipOffer)
	SendRequest    func(targetDeviceID string, req protocol.ClipRequest) error
	SendChunk      func(targetDeviceID string, chunk protocol.ClipChunk) error
	SendError      func(targetDeviceID string, clipErr protocol.ClipError) error
	OnRemoteOffer  func(offer protocol.ClipOffer)
	OnStateChanged func()
	// OnRecord hears of each copy that belongs in the history.
	OnRecord func(entry HistoryEntry)
	// OnFetched hears of remote content that arrived: a format's bytes, or the
	// paths of downloaded files.
	OnFetched func(offerID, format string, data []byte, paths []string)
}

type pendingFetch struct {
	ch        chan fetchResult
	buf       bytes.Buffer
	fileOut   *os.File
	filePath  string
	totalSize int64
	received  int64
}

type fetchResult struct {
	data       []byte
	stagedPath string
	err        error
}

// Manager implements Suture's Lazy Transfer shared clipboard.
type Manager struct {
	mu             sync.Mutex
	deviceID       string
	deviceName     string
	stagingDir     string
	maxInlineBytes int64
	lazyEnabled    bool
	hooks          TransportHooks

	localOffers  map[string]*localOfferData
	remoteOffers map[string]*HistoryEntry
	history      []*HistoryEntry
	pending      map[string]*pendingFetch
	transfers    map[string]*TransferState

	lastLocalHash string
	suppressUntil time.Time
}

type localOfferData struct {
	offer     protocol.ClipOffer
	formats   map[string][]byte // MIME -> bytes (for text/image)
	filePaths []string          // Indexed parallel to offer.Files (empty string for IsDir entries)
	rootPaths []string          // Original top-level selected files/folders
}

// NewManager creates a Lazy Transfer clipboard manager.
func NewManager(deviceID, deviceName, stagingDir string, maxInlineBytes int64, lazyEnabled bool, hooks TransportHooks) *Manager {
	return &Manager{
		deviceID:       deviceID,
		deviceName:     deviceName,
		stagingDir:     stagingDir,
		maxInlineBytes: maxInlineBytes,
		lazyEnabled:    lazyEnabled,
		hooks:          hooks,
		localOffers:    make(map[string]*localOfferData),
		remoteOffers:   make(map[string]*HistoryEntry),
		pending:        make(map[string]*pendingFetch),
		transfers:      make(map[string]*TransferState),
	}
}

func (m *Manager) UpdateConfig(deviceName, stagingDir string, lazyEnabled bool) {
	m.mu.Lock()
	m.deviceName = deviceName
	m.stagingDir = stagingDir
	m.lazyEnabled = lazyEnabled
	m.mu.Unlock()
}

// CleanStaging removes staged subdirectories older than maxAge (or all if maxAge <= 0).
func (m *Manager) CleanStaging(maxAge time.Duration) error {
	m.mu.Lock()
	dir := m.stagingDir
	m.mu.Unlock()
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if maxAge <= 0 || info.ModTime().Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}

// SuppressLocalCapture temporarily ignores local clipboard change events
// to prevent echo loops when writing remote offers to the OS clipboard.
func (m *Manager) SuppressLocalCapture(d time.Duration) {
	m.mu.Lock()
	m.suppressUntil = time.Now().Add(d)
	m.mu.Unlock()
}

// IsSuppressed reports whether local clipboard capture is currently suppressed.
func (m *Manager) IsSuppressed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Now().Before(m.suppressUntil)
}

// collectLocalFiles walks all provided files and directories recursively and builds
// parallel FileMeta and full-path lists suitable for streaming transfer.
func collectLocalFiles(paths []string) (metas []protocol.FileMeta, flatPaths []string, rootPaths []string, totalSize int64) {
	const maxFiles = 2000
	for _, root := range paths {
		info, err := os.Stat(root)
		if err != nil {
			continue
		}
		rootPaths = append(rootPaths, root)
		baseName := filepath.Base(root)
		if !info.IsDir() {
			metas = append(metas, protocol.FileMeta{
				RelPath: filepath.ToSlash(baseName),
				Name:    baseName,
				Size:    info.Size(),
				IsDir:   false,
				ModTime: info.ModTime().Unix(),
			})
			flatPaths = append(flatPaths, root)
			totalSize += info.Size()
			continue
		}

		// Directory: record root dir and walk all nested entries.
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || len(metas) >= maxFiles {
				return nil
			}
			rel, err := filepath.Rel(filepath.Dir(root), p)
			if err != nil {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			if d.IsDir() {
				metas = append(metas, protocol.FileMeta{
					RelPath: filepath.ToSlash(rel),
					Name:    d.Name(),
					IsDir:   true,
					ModTime: fi.ModTime().Unix(),
				})
				flatPaths = append(flatPaths, "")
				return nil
			}
			metas = append(metas, protocol.FileMeta{
				RelPath: filepath.ToSlash(rel),
				Name:    d.Name(),
				Size:    fi.Size(),
				IsDir:   false,
				ModTime: fi.ModTime().Unix(),
			})
			flatPaths = append(flatPaths, p)
			totalSize += fi.Size()
			return nil
		})
	}
	return metas, flatPaths, rootPaths, totalSize
}

// PublishLocalData registers a newly copied local clipboard payload (text/images/files/folders)
// and broadcasts a lightweight ClipOffer to all connected peers.
func (m *Manager) PublishLocalData(formats map[string][]byte, filePaths []string) (protocol.ClipOffer, bool) {
	return m.publish(formats, filePaths, false)
}

// PublishUnrecorded offers content to peers without adding it to anyone's
// history: an entry copied again, or a password marked as confidential.
func (m *Manager) PublishUnrecorded(formats map[string][]byte, filePaths []string) (protocol.ClipOffer, bool) {
	return m.publish(formats, filePaths, true)
}

func (m *Manager) publish(formats map[string][]byte, filePaths []string, unrecorded bool) (protocol.ClipOffer, bool) {
	if len(formats) == 0 && len(filePaths) == 0 {
		return protocol.ClipOffer{}, false
	}

	hasher := sha256.New()
	var formatList []string
	var totalSize int64
	var preview string

	for f, b := range formats {
		formatList = append(formatList, f)
		totalSize += int64(len(b))
		hasher.Write([]byte(f))
		hasher.Write(b)
		if f == "text/plain" && preview == "" {
			preview = truncatePreview(string(b), 120)
		}
	}

	filesMeta, flatPaths, rootPaths, filesBytes := collectLocalFiles(filePaths)
	totalSize += filesBytes
	for _, fm := range filesMeta {
		hasher.Write([]byte(fm.RelPath))
		hasher.Write([]byte(fmt.Sprintf("%d:%d", fm.Size, fm.ModTime)))
	}

	if len(filesMeta) > 0 {
		formatList = appendUnique(formatList, "text/uri-list")
		if preview == "" {
			if len(rootPaths) == 1 {
				preview = filepath.Base(rootPaths[0])
			} else {
				preview = fmt.Sprintf("%s (+%d)", filepath.Base(rootPaths[0]), len(rootPaths)-1)
			}
		}
	}
	if preview == "" {
		for _, f := range formatList {
			if strings.HasPrefix(f, "image/") {
				preview = fmt.Sprintf("Image (%s, %s)", f, formatBytes(totalSize))
				break
			}
		}
	}

	hash := hex.EncodeToString(hasher.Sum(nil))

	m.mu.Lock()
	if hash == m.lastLocalHash && !unrecorded {
		m.mu.Unlock()
		return protocol.ClipOffer{}, false
	}
	m.lastLocalHash = hash

	offerID := randomID()
	offer := protocol.ClipOffer{
		OfferID:      offerID,
		SourceDevice: m.deviceID,
		SourceName:   m.deviceName,
		Timestamp:    time.Now().UnixMilli(),
		Formats:      formatList,
		TotalSize:    totalSize,
		PreviewText:  preview,
		Files:        filesMeta,
		Unrecorded:   unrecorded,
	}

	// Only inline tiny plain text below MaxInlineBytes; images and files ALWAYS use Lazy Transfer.
	if txt, ok := formats["text/plain"]; ok && len(filesMeta) == 0 && int64(len(txt)) <= m.maxInlineBytes {
		offer.InlineFormat = "text/plain"
		offer.InlineData = append([]byte(nil), txt...)
	}

	dataCopy := make(map[string][]byte, len(formats))
	for k, v := range formats {
		dataCopy[k] = append([]byte(nil), v...)
	}
	m.localOffers[offerID] = &localOfferData{
		offer:     offer,
		formats:   dataCopy,
		filePaths: flatPaths,
		rootPaths: rootPaths,
	}
	entry := &HistoryEntry{
		Offer:       offer,
		IsLocal:     true,
		Fetched:     true,
		StagedPaths: rootPaths,
		LocalData:   dataCopy,
	}
	m.prependHistoryLocked(entry)
	if len(m.localOffers) > 20 {
		m.evictOldLocalOffersLocked()
	}
	record := *entry
	m.mu.Unlock()

	if m.hooks.OnRecord != nil && !unrecorded {
		m.hooks.OnRecord(record)
	}
	if m.hooks.BroadcastOffer != nil {
		m.hooks.BroadcastOffer(offer)
	}
	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
	return offer, true
}

// HandleRemoteOffer records a peer's ClipOffer and notifies the OS bridge
// to register lazy clipboard providers.
func (m *Manager) HandleRemoteOffer(offer protocol.ClipOffer) {
	if offer.SourceDevice == m.deviceID {
		return
	}
	m.mu.Lock()
	entry := &HistoryEntry{
		Offer:     offer,
		IsLocal:   false,
		Fetched:   len(offer.InlineData) > 0,
		LocalData: make(map[string][]byte),
	}
	if offer.InlineFormat != "" && len(offer.InlineData) > 0 {
		entry.LocalData[offer.InlineFormat] = append([]byte(nil), offer.InlineData...)
	}
	m.remoteOffers[offer.OfferID] = entry
	m.prependHistoryLocked(entry)
	record := *entry
	m.mu.Unlock()

	if m.hooks.OnRecord != nil && !offer.Unrecorded {
		m.hooks.OnRecord(record)
	}
	if m.hooks.OnRemoteOffer != nil {
		m.hooks.OnRemoteOffer(offer)
	}
	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
}

// FetchFormat performs a Lazy Transfer for the requested MIME format of offerID.
func (m *Manager) FetchFormat(offerID, format string) ([]byte, error) {
	m.mu.Lock()
	entry, ok := m.remoteOffers[offerID]
	if !ok {
		if loc, okLoc := m.localOffers[offerID]; okLoc {
			if b, okFmt := loc.formats[format]; okFmt {
				m.mu.Unlock()
				return append([]byte(nil), b...), nil
			}
			if (format == "text/uri-list" || format == "application/x-mygo-file-list") && len(loc.rootPaths) > 0 {
				res := PathsToURIList(loc.rootPaths)
				m.mu.Unlock()
				return res, nil
			}
		}
		m.mu.Unlock()
		return nil, errors.New("clipboard: offer not found")
	}
	if cached, ok := entry.LocalData[format]; ok && len(cached) > 0 {
		m.mu.Unlock()
		return append([]byte(nil), cached...), nil
	}
	offer := entry.Offer
	m.mu.Unlock()

	if (format == "text/uri-list" || format == "application/x-mygo-file-list") && len(offer.Files) > 0 {
		paths, err := m.FetchFiles(offerID)
		if err != nil {
			return nil, err
		}
		uriBytes := PathsToURIList(paths)
		m.mu.Lock()
		if e, ok := m.remoteOffers[offerID]; ok {
			e.LocalData["text/uri-list"] = uriBytes
			e.LocalData["application/x-mygo-file-list"] = uriBytes
			e.StagedPaths = paths
			e.Fetched = true
		}
		m.mu.Unlock()
		return uriBytes, nil
	}

	data, _, err := m.requestStream(offer.SourceDevice, offerID, format, 0)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if e, ok := m.remoteOffers[offerID]; ok {
		e.LocalData[format] = data
		e.Fetched = true
	}
	m.mu.Unlock()
	if m.hooks.OnFetched != nil {
		m.hooks.OnFetched(offerID, format, data, nil)
	}
	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
	return data, nil
}

// FetchFiles lazily downloads all files and recreates folder structures for offerID
// inside Suture's local staging directory, returning the top-level staged paths.
func (m *Manager) FetchFiles(offerID string) ([]string, error) {
	m.mu.Lock()
	entry, ok := m.remoteOffers[offerID]
	stagingDir := m.stagingDir
	if !ok {
		if loc, okLoc := m.localOffers[offerID]; okLoc {
			paths := append([]string(nil), loc.rootPaths...)
			m.mu.Unlock()
			return paths, nil
		}
		m.mu.Unlock()
		return nil, errors.New("clipboard: offer not found")
	}
	if len(entry.StagedPaths) > 0 {
		paths := append([]string(nil), entry.StagedPaths...)
		m.mu.Unlock()
		return paths, nil
	}
	offer := entry.Offer
	m.mu.Unlock()

	if len(offer.Files) == 0 {
		return nil, errors.New("clipboard: offer has no files")
	}

	offerRoot := filepath.Join(stagingDir, offerID)
	if err := os.MkdirAll(offerRoot, 0o755); err != nil {
		return nil, err
	}

	seenTop := make(map[string]bool)
	var topPaths []string
	recordTop := func(rel string) {
		cleanRel := sanitizeRelPath(rel)
		if cleanRel == "" {
			return
		}
		first := strings.SplitN(cleanRel, "/", 2)[0]
		if first != "" && !seenTop[first] {
			seenTop[first] = true
			topPaths = append(topPaths, filepath.Join(offerRoot, first))
		}
	}

	for idx, fm := range offer.Files {
		rel := fm.RelPath
		if rel == "" {
			rel = fm.Name
		}
		recordTop(rel)
		if fm.IsDir {
			dirPath := filepath.Join(offerRoot, filepath.FromSlash(sanitizeRelPath(rel)))
			if err := os.MkdirAll(dirPath, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		_, _, err := m.requestStream(offer.SourceDevice, offerID, "text/uri-list", idx)
		if err != nil {
			return nil, err
		}
	}

	m.mu.Lock()
	if e, ok := m.remoteOffers[offerID]; ok {
		e.StagedPaths = topPaths
		e.Fetched = true
	}
	m.mu.Unlock()
	if m.hooks.OnFetched != nil {
		m.hooks.OnFetched(offerID, "", nil, topPaths)
	}
	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
	return topPaths, nil
}

func (m *Manager) requestStream(sourceDevice, offerID, format string, fileIdx int) ([]byte, string, error) {
	if m.hooks.SendRequest == nil {
		return nil, "", errors.New("clipboard: transport not connected")
	}

	reqID := randomID()
	pf := &pendingFetch{
		ch: make(chan fetchResult, 1),
	}

	m.mu.Lock()
	m.pending[reqID] = pf
	m.transfers[reqID] = &TransferState{
		RequestID: reqID,
		OfferID:   offerID,
		Format:    format,
		StartedAt: time.Now(),
	}
	m.mu.Unlock()

	req := protocol.ClipRequest{
		RequestID: reqID,
		OfferID:   offerID,
		Format:    format,
		FileIndex: fileIdx,
	}
	if err := m.hooks.SendRequest(sourceDevice, req); err != nil {
		m.mu.Lock()
		delete(m.pending, reqID)
		m.mu.Unlock()
		return nil, "", err
	}

	select {
	case res := <-pf.ch:
		return res.data, res.stagedPath, res.err
	case <-time.After(90 * time.Second):
		m.mu.Lock()
		delete(m.pending, reqID)
		if pf.fileOut != nil {
			_ = pf.fileOut.Close()
		}
		if tr, ok := m.transfers[reqID]; ok {
			tr.Error = "transfer timed out"
		}
		m.mu.Unlock()
		return nil, "", errors.New("clipboard: lazy transfer timed out")
	}
}

// HandleRequest serves a peer's lazy ClipRequest by streaming chunks back.
func (m *Manager) HandleRequest(requesterDeviceID string, req protocol.ClipRequest) {
	m.mu.Lock()
	loc, ok := m.localOffers[req.OfferID]
	m.mu.Unlock()

	if !ok {
		if m.hooks.SendError != nil {
			_ = m.hooks.SendError(requesterDeviceID, protocol.ClipError{
				RequestID: req.RequestID,
				OfferID:   req.OfferID,
				Message:   "clipboard offer expired or unavailable",
			})
		}
		return
	}

	if (req.Format == "text/uri-list" || req.Format == "application/x-mygo-file-list") &&
		req.FileIndex >= 0 && req.FileIndex < len(loc.filePaths) && loc.filePaths[req.FileIndex] != "" {
		relName := filepath.Base(loc.filePaths[req.FileIndex])
		if req.FileIndex < len(loc.offer.Files) && loc.offer.Files[req.FileIndex].RelPath != "" {
			relName = loc.offer.Files[req.FileIndex].RelPath
		}
		m.streamFile(requesterDeviceID, req, loc.filePaths[req.FileIndex], relName)
		return
	}

	data, exists := loc.formats[req.Format]
	if !exists {
		if m.hooks.SendError != nil {
			_ = m.hooks.SendError(requesterDeviceID, protocol.ClipError{
				RequestID: req.RequestID,
				OfferID:   req.OfferID,
				Message:   fmt.Sprintf("format %s not available", req.Format),
			})
		}
		return
	}

	total := int64(len(data))
	if total == 0 {
		_ = m.hooks.SendChunk(requesterDeviceID, protocol.ClipChunk{
			RequestID: req.RequestID,
			OfferID:   req.OfferID,
			Format:    req.Format,
			TotalSize: 0,
			EOF:       true,
		})
		return
	}

	for offset := int64(0); offset < total; offset += ChunkSize {
		end := min(offset+ChunkSize, total)
		_ = m.hooks.SendChunk(requesterDeviceID, protocol.ClipChunk{
			RequestID: req.RequestID,
			OfferID:   req.OfferID,
			Format:    req.Format,
			Offset:    offset,
			TotalSize: total,
			EOF:       end >= total,
			Data:      data[offset:end],
		})
	}
}

func (m *Manager) streamFile(requesterDeviceID string, req protocol.ClipRequest, fullPath, relPath string) {
	f, err := os.Open(fullPath)
	if err != nil {
		if m.hooks.SendError != nil {
			_ = m.hooks.SendError(requesterDeviceID, protocol.ClipError{
				RequestID: req.RequestID,
				OfferID:   req.OfferID,
				Message:   err.Error(),
			})
		}
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return
	}
	total := info.Size()
	buf := make([]byte, ChunkSize)
	var offset int64

	if total == 0 {
		_ = m.hooks.SendChunk(requesterDeviceID, protocol.ClipChunk{
			RequestID: req.RequestID,
			OfferID:   req.OfferID,
			Format:    req.Format,
			FileIndex: req.FileIndex,
			FileName:  relPath,
			TotalSize: 0,
			EOF:       true,
		})
		return
	}

	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			eof := offset+int64(n) >= total || readErr == io.EOF
			if err := m.hooks.SendChunk(requesterDeviceID, protocol.ClipChunk{
				RequestID: req.RequestID,
				OfferID:   req.OfferID,
				Format:    req.Format,
				FileIndex: req.FileIndex,
				FileName:  relPath,
				Offset:    offset,
				TotalSize: total,
				EOF:       eof,
				Data:      append([]byte(nil), buf[:n]...),
			}); err != nil {
				return
			}
			offset += int64(n)
			if eof {
				return
			}
		}
		if readErr != nil {
			return
		}
	}
}

// HandleChunk processes an incoming streaming chunk for an active lazy fetch.
func (m *Manager) HandleChunk(chunk protocol.ClipChunk) {
	m.mu.Lock()
	pf, ok := m.pending[chunk.RequestID]
	tr := m.transfers[chunk.RequestID]
	stagingDir := m.stagingDir
	m.mu.Unlock()
	if !ok {
		return
	}

	if chunk.FileName != "" {
		if pf.fileOut == nil {
			safeRel := sanitizeRelPath(chunk.FileName)
			if safeRel == "" {
				safeRel = "file.bin"
			}
			fullPath := filepath.Join(stagingDir, chunk.OfferID, filepath.FromSlash(safeRel))
			if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
				m.finishPending(chunk.RequestID, fetchResult{err: err})
				return
			}
			f, err := os.Create(fullPath)
			if err != nil {
				m.finishPending(chunk.RequestID, fetchResult{err: err})
				return
			}
			pf.fileOut = f
			pf.filePath = fullPath
		}
		if len(chunk.Data) > 0 {
			if _, err := pf.fileOut.Write(chunk.Data); err != nil {
				_ = pf.fileOut.Close()
				m.finishPending(chunk.RequestID, fetchResult{err: err})
				return
			}
		}
	} else {
		if len(chunk.Data) > 0 {
			pf.buf.Write(chunk.Data)
		}
	}

	pf.received += int64(len(chunk.Data))
	pf.totalSize = chunk.TotalSize

	if tr != nil {
		m.mu.Lock()
		tr.FileName = chunk.FileName
		tr.BytesDone = pf.received
		tr.TotalBytes = chunk.TotalSize
		if chunk.EOF {
			tr.Completed = true
		}
		m.mu.Unlock()
	}

	if chunk.EOF {
		if pf.fileOut != nil {
			_ = pf.fileOut.Close()
			m.finishPending(chunk.RequestID, fetchResult{stagedPath: pf.filePath})
		} else {
			m.finishPending(chunk.RequestID, fetchResult{data: pf.buf.Bytes()})
		}
	}

	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
}

// HandleError aborts an active lazy fetch with the peer's error message.
func (m *Manager) HandleError(clipErr protocol.ClipError) {
	m.mu.Lock()
	if tr, ok := m.transfers[clipErr.RequestID]; ok {
		tr.Error = clipErr.Message
	}
	m.mu.Unlock()
	m.finishPending(clipErr.RequestID, fetchResult{err: errors.New(clipErr.Message)})
}

func (m *Manager) finishPending(reqID string, res fetchResult) {
	m.mu.Lock()
	pf, ok := m.pending[reqID]
	if ok {
		delete(m.pending, reqID)
	}
	m.mu.Unlock()
	if ok {
		select {
		case pf.ch <- res:
		default:
		}
	}
}

// History returns a snapshot of recent clipboard offers (newest first).
func (m *Manager) History() []HistoryEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]HistoryEntry, 0, len(m.history))
	for _, h := range m.history {
		out = append(out, *h)
	}
	return out
}

// Transfers returns a snapshot of active and recent lazy transfers.
func (m *Manager) Transfers() []TransferState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TransferState, 0, len(m.transfers))
	for _, tr := range m.transfers {
		out = append(out, *tr)
	}
	return out
}

func (m *Manager) prependHistoryLocked(entry *HistoryEntry) {
	m.history = append([]*HistoryEntry{entry}, m.history...)
	if len(m.history) > 50 {
		m.history = m.history[:50]
	}
}

func (m *Manager) evictOldLocalOffersLocked() {
	var oldestID string
	var oldestTS int64 = 1<<63 - 1
	for id, loc := range m.localOffers {
		if loc.offer.Timestamp < oldestTS {
			oldestTS = loc.offer.Timestamp
			oldestID = id
		}
	}
	if oldestID != "" {
		delete(m.localOffers, oldestID)
	}
}

// sanitizeRelPath cleans a relative slash path and strips any path traversal segments.
func sanitizeRelPath(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	var clean []string
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." || part == ".." {
			continue
		}
		clean = append(clean, part)
	}
	return strings.Join(clean, "/")
}

// PathsToURIList encodes local filesystem paths as RFC 2483 text/uri-list bytes.
func PathsToURIList(paths []string) []byte {
	var lines []string
	for _, p := range paths {
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
		if len(abs) >= 2 && abs[1] == ':' {
			u.Path = "/" + filepath.ToSlash(abs)
		}
		lines = append(lines, u.String())
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

// URIListToPaths parses RFC 2483 text/uri-list bytes into local filesystem paths.
func URIListToPaths(data []byte) []string {
	var paths []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		u, err := url.Parse(line)
		if err != nil || u.Scheme != "file" {
			continue
		}
		p := u.Path
		if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		paths = append(paths, filepath.FromSlash(p))
	}
	return paths
}

// CachedFormats returns the formats of an offer whose bytes are here already.
func (m *Manager) CachedFormats(offerID string) map[string][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := map[string][]byte(nil)
	if loc, ok := m.localOffers[offerID]; ok {
		src = loc.formats
	} else if e, ok := m.remoteOffers[offerID]; ok {
		src = e.LocalData
	}
	out := make(map[string][]byte, len(src))
	for f, b := range src {
		if f != "text/uri-list" && f != "application/x-mygo-file-list" {
			out[f] = b
		}
	}
	return out
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func truncatePreview(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "..."
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
