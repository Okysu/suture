package clipboard

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

// Files travel over connections of their own, beside the one that carries the
// mouse and keyboard: the receiver asks for ranges of files over a few
// connections at once, and gets raw bytes. What is missing after a broken
// connection is asked for again, so a transfer goes on where it stopped.

const (
	segmentSize  = 16 << 20 // what is asked for at once
	maxStreams   = 4
	stallTimeout = 20 * time.Second // without a single byte moving
	openTimeout  = 10 * time.Second
	spareDisk    = 200 << 20 // left free on the disk
	directAbove  = 128 << 10 // content bigger than this gets a data connection
	maxContent   = 1 << 30   // of content that is held in memory

	// MaxFiles is how many files and folders can be copied at once.
	MaxFiles    = 20000
	maxFileList = 6 << 20 // roughly, in bytes; a frame takes 16 MiB
	tickEvery   = 150 * time.Millisecond

	keepSucceeded = 6 * time.Second // how long ended transfers are still listed
	keepFailed    = 60 * time.Second
)

var (
	// ErrCanceled means the user, here or on the other device, stopped it.
	ErrCanceled = errors.New("transfer canceled")
	// ErrStillFetching means a download goes on in the background.
	ErrStillFetching = errors.New("still downloading")

	// ErrTooManyFiles means more was copied than MaxFiles.
	ErrTooManyFiles = errors.New("too many files at once")
	// ErrNoSpace means the staging folder's disk is too full.
	ErrNoSpace = errors.New("not enough free disk space")

	errNoData = errors.New("clipboard: no data connection")
)

// TransferState describes a transfer, running or just ended.
type TransferState struct {
	ID         string
	OfferID    string
	Name       string
	Peer       string // the other device's ID
	PeerName   string // empty when only the ID is known
	Sending    bool
	Files      int
	BytesDone  int64
	TotalBytes int64
	Speed      float64 // bytes per second
	StartedAt  time.Time
	EndedAt    time.Time // zero while running
	Completed  bool
	Error      string
	Err        error // what Error says

	Pasting    bool // a paste was too big to wait for
	PasteReady bool // it is on the clipboard now
}

// Active reports whether bytes are still to come.
func (t TransferState) Active() bool { return t.EndedAt.IsZero() }

// Remaining estimates the time left, or returns 0 when it cannot.
func (t TransferState) Remaining() time.Duration {
	if t.Speed < 1 || t.TotalBytes <= t.BytesDone {
		return 0
	}
	return time.Duration(float64(t.TotalBytes-t.BytesDone) / t.Speed * float64(time.Second))
}

// job is a TransferState being made. Its state is guarded by Manager.mu.
type job struct {
	state  TransferState
	moved  atomic.Int64 // bytes, including those of an earlier attempt
	ctx    context.Context
	cancel context.CancelFunc

	lastMoved int64
	lastTick  time.Time
}

func (m *Manager) newTransferLocked(s TransferState) *job {
	t := &job{state: s, lastTick: time.Now()}
	t.state.ID, t.state.StartedAt = randomID(), time.Now()
	t.ctx, t.cancel = context.WithCancel(context.Background())
	m.transfers[t.state.ID] = t
	if !m.ticking {
		m.ticking = true
		go m.tick()
	}
	return t
}

// tick keeps the numbers of transfers current and drops the ended ones. It
// runs while there are any.
func (m *Manager) tick() {
	for {
		time.Sleep(tickEvery)
		now, changed := time.Now(), false
		m.mu.Lock()
		for id, t := range m.transfers {
			if t.state.Active() {
				t.measure(now)
				changed = true
				continue
			}
			keep := keepSucceeded
			if t.state.Error != "" {
				keep = keepFailed
			}
			if now.Sub(t.state.EndedAt) > keep {
				delete(m.transfers, id)
				changed = true
			}
		}
		stop := len(m.transfers) == 0
		if stop {
			m.ticking = false
		}
		m.mu.Unlock()
		if changed {
			m.changed()
		}
		if stop {
			return
		}
	}
}

func (t *job) measure(now time.Time) {
	moved := t.moved.Load()
	if dt := now.Sub(t.lastTick).Seconds(); dt > 0.05 {
		speed := float64(moved-t.lastMoved) / dt
		if t.state.Speed == 0 {
			t.state.Speed = speed
		} else {
			t.state.Speed += (speed - t.state.Speed) * 0.15
		}
		t.lastMoved, t.lastTick = moved, now
	}
	t.state.BytesDone = moved
}

func (m *Manager) endTransfer(t *job, err error) {
	t.cancel()
	m.mu.Lock()
	if t.state.Active() {
		t.state.BytesDone = t.moved.Load()
		t.state.EndedAt = time.Now()
		switch {
		case err == nil:
			t.state.Completed = true
		case errors.Is(err, ErrCanceled):
			delete(m.transfers, t.state.ID)
		default:
			t.state.Error, t.state.Err = err.Error(), err
		}
	}
	m.mu.Unlock()
	m.changed()
}

func (m *Manager) changed() {
	if m.hooks.OnStateChanged != nil {
		m.hooks.OnStateChanged()
	}
}

// CancelTransfer stops a transfer, on both devices, or takes an ended one off
// the list.
func (m *Manager) CancelTransfer(id string) {
	m.mu.Lock()
	t := m.transfers[id]
	if t != nil && !t.state.Active() {
		delete(m.transfers, id)
	}
	m.mu.Unlock()
	if t != nil {
		t.cancel()
		m.changed()
	}
}

// --- Receiving ---

// FileFetch is a download of an offer's files, which callers share.
type FileFetch struct {
	Done  chan struct{} // closed when Paths and Err are set
	Paths []string
	Err   error
	t     *job
}

func endedFetch(paths []string, err error) *FileFetch {
	f := &FileFetch{Done: make(chan struct{}), Paths: paths, Err: err}
	close(f.Done)
	return f
}

// StartFetch downloads the files of an offer in the background, unless they
// are here or on their way already.
func (m *Manager) StartFetch(offerID string) *FileFetch {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.remoteOffers[offerID]
	if !ok {
		if loc, ok := m.localOffers[offerID]; ok {
			return endedFetch(append([]string(nil), loc.rootPaths...), nil)
		}
		return endedFetch(nil, errors.New("clipboard: offer not found"))
	}
	if f := m.fetching[offerID]; f != nil {
		return f
	}
	if allExist(entry.StagedPaths) {
		return endedFetch(append([]string(nil), entry.StagedPaths...), nil)
	}
	offer := entry.Offer
	if len(offer.Files) == 0 {
		return endedFetch(nil, errors.New("clipboard: offer has no files"))
	}
	files := 0
	for _, f := range offer.Files {
		if !f.IsDir {
			files++
		}
	}
	f := &FileFetch{Done: make(chan struct{})}
	f.t = m.newTransferLocked(TransferState{
		OfferID: offerID, Name: offerName(offer), Peer: offer.SourceDevice, PeerName: offer.SourceName,
		Files: files, TotalBytes: offer.TotalSize,
	})
	m.fetching[offerID] = f
	go func() {
		f.Paths, f.Err = m.download(f.t, offer)
		m.mu.Lock()
		delete(m.fetching, offerID)
		if e, ok := m.remoteOffers[offerID]; ok && f.Err == nil {
			e.StagedPaths, e.Fetched = f.Paths, true
		}
		m.mu.Unlock()
		if f.Err == nil && m.hooks.OnFetched != nil {
			m.hooks.OnFetched(offerID, "", nil, f.Paths)
		}
		m.endTransfer(f.t, f.Err)
		close(f.Done)
	}()
	return f
}

// FetchFiles downloads the files of an offer into the staging folder and
// returns the paths of the top-level files and folders.
func (m *Manager) FetchFiles(offerID string) ([]string, error) {
	f := m.StartFetch(offerID)
	<-f.Done
	return append([]string(nil), f.Paths...), f.Err
}

// WaitBriefly waits for a download that a drop or paste in another app is
// blocked on, but not longer than people take for granted: the interface
// stands still meanwhile.
func (f *FileFetch) WaitBriefly() bool {
	select {
	case <-f.Done:
		return true
	case <-time.After(500 * time.Millisecond):
	}
	if f.t != nil && f.t.moved.Load()*4 < f.t.state.TotalBytes { // TotalBytes never changes
		return false
	}
	select {
	case <-f.Done:
		return true
	case <-time.After(1500 * time.Millisecond):
		return false
	}
}

// setPaste marks the offer's transfer as one a paste waits for.
func (m *Manager) setPaste(offerID string, ready bool) {
	m.mu.Lock()
	for _, t := range m.transfers {
		if t.state.OfferID == offerID && !t.state.Sending {
			t.state.Pasting, t.state.PasteReady = true, ready
		}
	}
	m.mu.Unlock()
	m.changed()
}

func offerName(o protocol.ClipOffer) string {
	var top []string
	for _, f := range o.Files {
		if !strings.Contains(strings.Trim(f.RelPath, "/"), "/") {
			top = append(top, f.Name)
		}
	}
	switch len(top) {
	case 0:
		return o.PreviewText
	case 1:
		return top[0]
	}
	return fmt.Sprintf("%s (+%d)", top[0], len(top)-1)
}

type segment struct {
	file        int
	offset, len int64
}

// plan is what is left of a download. It outlives a failed attempt, so that
// the next one goes on where that stopped.
type plan struct {
	root  string
	paths []string // of offer.Files
	top   []string

	mu       sync.Mutex
	segments []segment
	left     []int64 // bytes missing of each file
	done     int64
}

func newPlan(root string, offer protocol.ClipOffer) (*plan, error) {
	p := &plan{root: root, paths: make([]string, len(offer.Files)), left: make([]int64, len(offer.Files))}
	if err := os.RemoveAll(root); err != nil { // left by an earlier run
		return nil, err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	taken, seenTop := map[string]bool{}, map[string]bool{}
	for i, f := range offer.Files {
		rel := safeRelPath(f.RelPath)
		if rel == "" {
			rel = safeRelPath(f.Name)
		}
		if rel == "" || !filepath.IsLocal(filepath.FromSlash(rel)) || f.Size < 0 {
			return nil, fmt.Errorf("clipboard: unusable file name %q", f.RelPath)
		}
		if !f.IsDir {
			// Two files of one name, copied from different folders.
			ext := filepath.Ext(rel)
			for n, base := 2, strings.TrimSuffix(rel, ext); taken[strings.ToLower(rel)]; n++ {
				rel = fmt.Sprintf("%s (%d)%s", base, n, ext)
			}
			taken[strings.ToLower(rel)] = true
		}
		p.paths[i] = filepath.Join(root, filepath.FromSlash(rel))
		if first, _, _ := strings.Cut(rel, "/"); !seenTop[first] {
			seenTop[first] = true
			p.top = append(p.top, filepath.Join(root, first))
		}
		if f.IsDir {
			if err := os.MkdirAll(p.paths[i], 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p.paths[i]), 0o755); err != nil {
			return nil, err
		}
		if f.Size == 0 {
			if err := os.WriteFile(p.paths[i], nil, 0o644); err != nil {
				return nil, err
			}
			continue
		}
		p.left[i] = f.Size
		for off := int64(0); off < f.Size; off += segmentSize {
			p.segments = append(p.segments, segment{i, off, min(segmentSize, f.Size-off)})
		}
	}
	return p, nil
}

func (p *plan) next() (segment, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.segments) == 0 {
		return segment{}, false
	}
	s := p.segments[0]
	p.segments = p.segments[1:]
	return s, true
}

// got records that the first n bytes of s arrived and puts back the rest. It
// reports whether the file is complete.
func (p *plan) got(s segment, n int64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done += n
	p.left[s.file] -= n
	if n < s.len {
		p.segments = append([]segment{{s.file, s.offset + n, s.len - n}}, p.segments...)
	}
	return p.left[s.file] == 0
}

func (p *plan) remaining() (bytes int64, segments int, done int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, n := range p.left {
		bytes += n
	}
	return bytes, len(p.segments), p.done
}

// offerDir is where an offer's files are staged. The ID comes from a peer.
func (m *Manager) offerDir(offerID string) (string, error) {
	for _, r := range offerID {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return "", errors.New("clipboard: invalid offer")
		}
	}
	m.mu.Lock()
	dir := m.stagingDir
	m.mu.Unlock()
	if offerID == "" || dir == "" {
		return "", errors.New("clipboard: invalid offer")
	}
	return filepath.Join(dir, offerID), nil
}

func (m *Manager) download(t *job, offer protocol.ClipOffer) ([]string, error) {
	root, err := m.offerDir(offer.OfferID)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	p := m.partial[offer.OfferID]
	m.mu.Unlock()
	if p == nil || p.root != root || !allExist([]string{root}) {
		if p, err = newPlan(root, offer); err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.partial[offer.OfferID] = p
		m.mu.Unlock()
	}

	missing, _, _ := p.remaining()
	if free, serr := freeSpace(root); serr == nil && free < missing+spareDisk {
		return nil, ErrNoSpace
	}
	if m.hasDataPeer(offer.SourceDevice) {
		err = m.downloadData(t, offer, p)
	} else {
		err = errNoData
	}
	if errors.Is(err, errNoData) {
		err = m.downloadChunks(t, offer, p)
	}
	if t.ctx.Err() != nil && err != nil {
		err = ErrCanceled
	}
	if err == nil || errors.Is(err, ErrCanceled) {
		m.mu.Lock()
		delete(m.partial, offer.OfferID)
		m.mu.Unlock()
	}
	if errors.Is(err, ErrCanceled) {
		_ = os.RemoveAll(root)
	}
	if err != nil {
		return nil, err
	}
	now := time.Now() // CleanStaging counts from here
	_ = os.Chtimes(root, now, now)
	return p.top, nil
}

func (m *Manager) hasDataPeer(peer string) bool {
	if m.hooks.DataPeer == nil {
		return false
	}
	ok, _ := m.hooks.DataPeer(peer)
	return ok
}

// keepStaged makes CleanStaging spare the offers that used reports.
func (m *Manager) keepStaged(used func(offerID string) bool) {
	m.mu.Lock()
	m.keep = append(m.keep, used)
	m.mu.Unlock()
}

// fetchContent gets content that is not files, such as an image: over a data
// connection when it is big, so that it doesn't hold up the mouse.
func (m *Manager) fetchContent(t *job, offer protocol.ClipOffer, format string) ([]byte, error) {
	if offer.TotalSize > directAbove && m.hasDataPeer(offer.SourceDevice) {
		var data []byte
		open := protocol.DataOpen{OfferID: offer.OfferID, Streams: 1, Bytes: offer.TotalSize, Format: format}
		err, fatal := m.receive(t, offer.SourceDevice, open, func(c net.Conn) (err error, fatal bool) {
			data, err = receiveContent(t, c)
			return err, false
		})
		switch {
		case t.ctx.Err() != nil:
			return nil, ErrCanceled
		case err == nil:
			return data, nil
		case fatal:
			return nil, err
		}
		t.moved.Store(0) // once more, the other way
	}
	return m.requestStream(t, offer.SourceDevice, offer.OfferID, format, 0, "")
}

func receiveContent(t *job, c net.Conn) ([]byte, error) {
	_ = c.SetDeadline(time.Now().Add(stallTimeout))
	if err := protocol.WriteJSON(c, protocol.MsgDataGet, protocol.DataGet{}); err != nil {
		return nil, err
	}
	frame, err := protocol.ReadFrame(c)
	if err != nil {
		return nil, err
	}
	var head protocol.DataHead
	if frame.Type != protocol.MsgDataHead || protocol.DecodeJSON(frame.Payload, &head) != nil || head.Size < 0 || head.Size > maxContent {
		return nil, errors.New("clipboard: unexpected answer")
	}
	if head.Error != "" {
		return nil, errors.New(head.Error)
	}
	data := make([]byte, head.Size)
	for rest := data; len(rest) > 0; {
		_ = c.SetReadDeadline(time.Now().Add(stallTimeout))
		n, err := io.ReadFull(c, rest[:min(len(rest), 256<<10)])
		t.moved.Add(int64(n))
		if err != nil {
			return nil, err
		}
		rest = rest[n:]
	}
	return data, nil
}

// downloadData gets what the plan lacks over data connections, opening new
// ones when they break. It returns errNoData when there never was one.
func (m *Manager) downloadData(t *job, offer protocol.ClipOffer, p *plan) error {
	connected, failures := false, 0
	for {
		bytes, segments, before := p.remaining()
		if bytes == 0 {
			return nil
		}
		t.moved.Store(before)
		streams := min(maxStreams, segments, 1+segments/8+int(bytes/(2*segmentSize)))
		open := protocol.DataOpen{OfferID: offer.OfferID, Streams: streams, Bytes: bytes}
		err, fatal := m.receive(t, offer.SourceDevice, open, func(c net.Conn) (error, bool) {
			return m.receiveStream(t, offer, p, c)
		})
		_, _, after := p.remaining()
		connected = connected || after > before
		switch {
		case t.ctx.Err() != nil:
			return ErrCanceled
		case fatal:
			return err
		case err == nil:
			continue
		case !connected:
			return err
		}
		if after > before {
			failures = 0
		}
		if failures++; failures > 5 {
			return err
		}
		// The devices may be connecting again.
		select {
		case <-t.ctx.Done():
		case <-time.After(time.Duration(failures) * time.Second):
		}
	}
}

// receiver is a group of data connections about to be opened, or open.
type receiver struct {
	conns chan net.Conn
	ready chan struct{}
	fail  chan protocol.ClipError
}

// receive opens a group of connections and runs stream on each until all have
// ended. A fatal error is one that trying again does not help.
func (m *Manager) receive(t *job, peer string, open protocol.DataOpen, stream func(net.Conn) (err error, fatal bool)) (err error, fatal bool) {
	token, streams := randomToken(), open.Streams
	open.Token = token
	r := &receiver{conns: make(chan net.Conn, streams), ready: make(chan struct{}, 1), fail: make(chan protocol.ClipError, 1)}
	m.mu.Lock()
	m.receiving[token] = r
	m.mu.Unlock()
	ctx, cancel := context.WithCancel(t.ctx)
	var conns []net.Conn
	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.receiving, token) // nothing is put in conns from here on
		m.mu.Unlock()
		for len(r.conns) > 0 {
			_ = (<-r.conns).Close()
		}
		for _, c := range conns {
			_ = c.Close()
		}
	}()

	if err := m.hooks.SendDataOpen(peer, open); err != nil {
		return err, false
	}
	type result struct {
		err   error
		fatal bool
	}
	results := make(chan result, streams)
	dialErrs := make(chan error, streams)
	timeout := time.NewTimer(openTimeout)
	defer timeout.Stop()
	active, dialsFailed := 0, 0
	for {
		select {
		case <-t.ctx.Done():
			for _, c := range conns {
				_ = c.Close()
			}
			for ; active > 0; active-- {
				<-results // files are closed before they are removed
			}
			return ErrCanceled, true
		case <-r.ready:
			for range streams {
				go func() {
					c, err := m.hooks.DialData(ctx, peer, token)
					if err != nil {
						dialErrs <- err
						return
					}
					m.HandleDataConn(token, c)
				}()
			}
		case <-dialErrs:
			if dialsFailed++; dialsFailed == streams {
				return errNoData, false
			}
		case e := <-r.fail:
			if e.Code == protocol.ClipErrNoRoute {
				return errNoData, false
			}
			if e.Code == protocol.ClipErrCanceled {
				t.cancel()
				continue
			}
			for _, c := range conns {
				_ = c.Close()
			}
			for ; active > 0; active-- {
				<-results
			}
			return errors.New(e.Message), true
		case <-timeout.C:
			if len(conns) == 0 {
				return errNoData, false
			}
		case c := <-r.conns:
			conns = append(conns, c)
			active++
			go func() {
				err, fatal := stream(c)
				_ = c.Close()
				results <- result{err, fatal}
			}()
		case res := <-results:
			active--
			if res.err != nil {
				err = res.err
			}
			if res.fatal {
				for _, c := range conns {
					_ = c.Close()
				}
				for ; active > 0; active-- {
					<-results
				}
				return res.err, true
			}
			if active == 0 {
				return err, false
			}
		}
	}
}

// receiveStream asks for one segment after another over a connection.
func (m *Manager) receiveStream(t *job, offer protocol.ClipOffer, p *plan, c net.Conn) (err error, fatal bool) {
	buf := make([]byte, 256<<10)
	for {
		s, ok := p.next()
		if !ok {
			return nil, false
		}
		n, err, fatal := receiveSegment(t, p, s, c, buf)
		complete := p.got(s, n)
		if err != nil {
			return err, fatal
		}
		if mod := offer.Files[s.file].ModTime; complete && mod > 0 {
			_ = os.Chtimes(p.paths[s.file], time.Time{}, time.Unix(mod, 0))
		}
	}
}

func receiveSegment(t *job, p *plan, s segment, c net.Conn, buf []byte) (n int64, err error, fatal bool) {
	_ = c.SetDeadline(time.Now().Add(stallTimeout))
	if err := protocol.WriteJSON(c, protocol.MsgDataGet, protocol.DataGet{FileIndex: s.file, Offset: s.offset, Length: s.len}); err != nil {
		return 0, err, false
	}
	frame, err := protocol.ReadFrame(c)
	if err != nil {
		return 0, err, false
	}
	var head protocol.DataHead
	if frame.Type != protocol.MsgDataHead || protocol.DecodeJSON(frame.Payload, &head) != nil {
		return 0, errors.New("clipboard: unexpected answer"), true
	}
	if head.Error != "" {
		return 0, errors.New(head.Error), true
	}
	f, err := os.OpenFile(p.paths[s.file], os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return 0, err, true
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err, fatal = cerr, true
		}
	}()
	for n < s.len {
		_ = c.SetReadDeadline(time.Now().Add(stallTimeout))
		// Fill the buffer: TLS hands out 16 KiB at a time.
		k, rerr := io.ReadFull(c, buf[:min(int64(len(buf)), s.len-n)])
		if k > 0 {
			if _, err := f.WriteAt(buf[:k], s.offset+n); err != nil {
				return n, err, true
			}
			n += int64(k)
			t.moved.Add(int64(k))
		}
		if rerr != nil {
			return n, rerr, false
		}
	}
	return n, nil, false
}

// HandleDataReady means the peer waits for the data connections of token.
func (m *Manager) HandleDataReady(token string) {
	m.mu.Lock()
	r := m.receiving[token]
	m.mu.Unlock()
	if r != nil {
		select {
		case r.ready <- struct{}{}:
		default:
		}
	}
}

// HandleDataConn takes a data connection, opened by either side, for the
// transfer its token belongs to.
func (m *Manager) HandleDataConn(token string, c net.Conn) {
	m.mu.Lock()
	if r := m.receiving[token]; r != nil {
		select {
		case r.conns <- c:
			c = nil
		default:
		}
	}
	s := m.sending[token]
	m.mu.Unlock()
	switch {
	case c == nil:
	case s != nil:
		m.serve(s, c)
	default:
		_ = c.Close()
	}
}

// --- Sending ---

type sender struct {
	token string
	loc   *localOfferData
	data  []byte // sent instead of files, when the peer named a format
	t     *job
	conns map[net.Conn]bool // guarded by Manager.mu
	ended bool
}

// HandleDataOpen prepares for a peer to fetch an offer's files.
func (m *Manager) HandleDataOpen(peer string, open protocol.DataOpen) {
	refuse := func(code, msg string) {
		if m.hooks.SendError != nil {
			_ = m.hooks.SendError(peer, protocol.ClipError{RequestID: open.Token, OfferID: open.OfferID, Code: code, Message: msg})
		}
	}
	m.mu.Lock()
	loc := m.localOffers[open.OfferID]
	if loc == nil || m.hooks.DataPeer == nil || len(open.Token) != 2*tokenSize || m.sending[open.Token] != nil {
		m.mu.Unlock()
		refuse("", "clipboard offer expired or unavailable")
		return
	}
	files := 0
	var data []byte
	if open.Format != "" {
		var ok bool
		if data, ok = loc.formats[open.Format]; !ok {
			m.mu.Unlock()
			refuse("", "format "+open.Format+" not available")
			return
		}
		open.Bytes = int64(len(data))
	} else {
		for _, f := range loc.offer.Files {
			if !f.IsDir {
				files++
			}
		}
	}
	s := &sender{token: open.Token, loc: loc, conns: map[net.Conn]bool{}}
	if open.Format != "" {
		s.data = append([]byte{}, data...) // never nil
	}
	s.t = m.newTransferLocked(TransferState{
		OfferID: open.OfferID, Name: offerName(loc.offer), Peer: peer, Sending: true, Files: files, TotalBytes: open.Bytes,
	})
	m.sending[open.Token] = s
	m.mu.Unlock()

	go func() {
		<-s.t.ctx.Done() // canceled here, or over
		m.mu.Lock()
		canceled := !s.ended
		m.mu.Unlock()
		if canceled {
			refuse(protocol.ClipErrCanceled, ErrCanceled.Error())
			m.endSender(s, ErrCanceled)
		}
	}()
	time.AfterFunc(openTimeout+stallTimeout, func() { m.endIdleSender(s) })

	if _, dial := m.hooks.DataPeer(peer); !dial {
		if m.hooks.SendDataReady(peer, protocol.DataReady{Token: open.Token}) != nil {
			m.endSender(s, ErrCanceled)
		}
		return
	}
	var failed atomic.Int32
	streams := min(max(open.Streams, 1), maxStreams)
	for range streams {
		go func() {
			c, err := m.hooks.DialData(s.t.ctx, peer, open.Token)
			if err == nil {
				m.serve(s, c)
			} else if int(failed.Add(1)) == streams {
				refuse(protocol.ClipErrNoRoute, err.Error())
				m.endSender(s, ErrCanceled) // the peer falls back
			}
		}()
	}
}

func (m *Manager) endSender(s *sender, err error) {
	m.mu.Lock()
	if s.ended {
		m.mu.Unlock()
		return
	}
	s.ended = true
	delete(m.sending, s.token)
	for c := range s.conns {
		_ = c.Close()
	}
	m.mu.Unlock()
	m.endTransfer(s.t, err)
}

// endIdleSender ends s when its peer has no connection open anymore.
func (m *Manager) endIdleSender(s *sender) {
	m.mu.Lock()
	idle := len(s.conns) == 0
	m.mu.Unlock()
	if !idle {
		return
	}
	if s.t.moved.Load() >= s.t.state.TotalBytes {
		m.endSender(s, nil)
	} else {
		// The peer gave up, or comes back with a new token. It says why.
		m.endSender(s, ErrCanceled)
	}
}

// serve answers the requests that come over a data connection.
func (m *Manager) serve(s *sender, c net.Conn) {
	m.mu.Lock()
	if s.ended || len(s.conns) >= maxStreams {
		m.mu.Unlock()
		_ = c.Close()
		return
	}
	s.conns[c] = true
	m.mu.Unlock()

	_ = s.sendAll(c)
	_ = c.Close()

	m.mu.Lock()
	delete(s.conns, c)
	last := len(s.conns) == 0
	m.mu.Unlock()
	if last {
		if s.t.moved.Load() >= s.t.state.TotalBytes {
			m.endIdleSender(s)
		} else {
			time.AfterFunc(time.Second, func() { m.endIdleSender(s) }) // others may be on their way
		}
	}
}

func (s *sender) sendAll(c net.Conn) error {
	buf := make([]byte, 256<<10)
	var f *os.File
	index := -1
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()
	for {
		// The peer asks again only once it wrote the last segment to disk.
		_ = c.SetDeadline(time.Now().Add(2 * time.Minute))
		frame, err := protocol.ReadFrame(c)
		if err != nil {
			return err
		}
		var get protocol.DataGet
		if frame.Type != protocol.MsgDataGet || protocol.DecodeJSON(frame.Payload, &get) != nil {
			return errors.New("clipboard: unexpected request")
		}
		if s.data != nil {
			if err := protocol.WriteJSON(c, protocol.MsgDataHead, protocol.DataHead{Size: int64(len(s.data))}); err != nil {
				return err
			}
			for rest := s.data; len(rest) > 0; {
				n := min(len(rest), len(buf))
				_ = c.SetWriteDeadline(time.Now().Add(stallTimeout))
				if _, err := c.Write(rest[:n]); err != nil {
					return err
				}
				rest = rest[n:]
				s.t.moved.Add(int64(n))
			}
			continue
		}
		if get.FileIndex != index {
			if f != nil {
				_ = f.Close()
			}
			index = get.FileIndex
			f, err = s.openFile(index)
		}
		if err == nil && (get.Offset < 0 || get.Length <= 0 || get.Offset > s.loc.offer.Files[index].Size-get.Length) {
			err = errors.New("clipboard: range outside the file")
		}
		if err != nil {
			_ = protocol.WriteJSON(c, protocol.MsgDataHead, protocol.DataHead{Error: err.Error()})
			return err
		}
		if err := protocol.WriteJSON(c, protocol.MsgDataHead, protocol.DataHead{}); err != nil {
			return err
		}
		r := io.NewSectionReader(f, get.Offset, get.Length)
		for left := get.Length; left > 0; {
			k, err := io.ReadFull(r, buf[:min(int64(len(buf)), left)])
			if err != nil {
				return err // the file shrank
			}
			_ = c.SetWriteDeadline(time.Now().Add(stallTimeout))
			if _, err := c.Write(buf[:k]); err != nil {
				return err
			}
			left -= int64(k)
			s.t.moved.Add(int64(k))
		}
	}
}

// openFile opens an offered file, which must still be as it was offered.
func (s *sender) openFile(index int) (*os.File, error) {
	if index < 0 || index >= len(s.loc.filePaths) || index >= len(s.loc.offer.Files) || s.loc.filePaths[index] == "" {
		return nil, errors.New("clipboard: no such file")
	}
	meta := s.loc.offer.Files[index]
	f, err := os.Open(s.loc.filePaths[index])
	if err != nil {
		return nil, fmt.Errorf("%s can no longer be read", meta.Name)
	}
	if info, err := f.Stat(); err != nil || info.Size() != meta.Size || info.ModTime().Unix() != meta.ModTime {
		_ = f.Close()
		return nil, fmt.Errorf("%s changed after it was copied", meta.Name)
	}
	return f, nil
}

const tokenSize = 16

func randomToken() string {
	var b [tokenSize]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func allExist(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return len(paths) > 0
}

// safeRelPath is sanitizeRelPath, without the characters that file names on
// this system cannot have.
func safeRelPath(rel string) string {
	rel = sanitizeRelPath(rel)
	if runtime.GOOS != "windows" {
		return rel
	}
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		p = strings.Map(func(r rune) rune {
			if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, p)
		if trimmed := strings.TrimRight(p, ". "); trimmed != p {
			p = trimmed + "_"
		}
		parts[i] = p
	}
	return strings.Join(parts, "/")
}
