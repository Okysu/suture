package clipboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	snet "github.com/okysu/suture/internal/net"
	"github.com/okysu/suture/internal/protocol"
)

// device is a manager connected to another over real TLS connections.
type device struct {
	*Manager
	peer  *snet.PeerConn
	dial  func(ctx context.Context, token string) (net.Conn, error)
	data  bool
	dials atomic.Int32
}

func (d *device) frame(_ *snet.PeerConn, f protocol.Frame) {
	switch f.Type {
	case protocol.MsgClipOffer:
		handle(f, d.HandleRemoteOffer)
	case protocol.MsgClipRequest:
		handle(f, func(r protocol.ClipRequest) { go d.HandleRequest("peer", r) })
	case protocol.MsgClipChunk:
		handle(f, d.HandleChunk)
	case protocol.MsgClipError:
		handle(f, d.HandleError)
	case protocol.MsgDataOpen:
		handle(f, func(o protocol.DataOpen) { d.HandleDataOpen("peer", o) })
	case protocol.MsgDataReady:
		handle(f, func(r protocol.DataReady) { d.HandleDataReady(r.Token) })
	}
}

func handle[T any](f protocol.Frame, fn func(T)) {
	var v T
	if protocol.DecodeJSON(f.Payload, &v) == nil {
		fn(v)
	}
}

// pair connects two devices; the second dialed the first.
func pair(t testing.TB, data bool) (host, guest *device) {
	t.Helper()
	newDevice := func(id string) *device {
		d := &device{data: data}
		d.Manager = NewManager(id, id, t.TempDir(), 1024, true, TransportHooks{
			BroadcastOffer: func(o protocol.ClipOffer) { _ = d.peer.SendJSON(protocol.MsgClipOffer, o) },
			SendRequest:    func(_ string, r protocol.ClipRequest) error { return d.peer.SendJSON(protocol.MsgClipRequest, r) },
			SendChunk:      func(_ string, c protocol.ClipChunk) error { return d.peer.SendJSON(protocol.MsgClipChunk, c) },
			SendError:      func(_ string, e protocol.ClipError) error { return d.peer.SendJSON(protocol.MsgClipError, e) },
			DataPeer: func(string) (bool, bool) {
				return d.data && slices.Contains(d.peer.Caps, protocol.CapData), d.peer.DialAddr != ""
			},
			DialData: func(ctx context.Context, _, token string) (net.Conn, error) {
				d.dials.Add(1)
				return d.dial(ctx, token)
			},
			SendDataOpen:  func(_ string, o protocol.DataOpen) error { return d.peer.SendJSON(protocol.MsgDataOpen, o) },
			SendDataReady: func(_ string, r protocol.DataReady) error { return d.peer.SendJSON(protocol.MsgDataReady, r) },
		})
		return d
	}
	host, guest = newDevice("host"), newDevice("guest")
	hostID, err := snet.LoadOrCreateIdentity(t.TempDir(), "host")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	connected := func() protocol.Hello { return protocol.Hello{Version: protocol.ProtocolVersion} }
	ready := newSignal()
	srv := snet.NewServer(0, hostID.ServerTLSConfig(), connected(), "", func(p *snet.PeerConn) { host.peer = p; close(ready) }, host.frame, nil)
	srv.OnData = host.HandleDataConn
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(srv.Addr())
	p, _, err := snet.Dial(ctx, "127.0.0.1:"+port, hostID.ClientTLSConfig(), connected())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	guest.peer = p
	guest.dial = func(ctx context.Context, token string) (net.Conn, error) {
		return snet.DialData(ctx, p.DialAddr, hostID.ClientTLSConfig(), p.Fingerprint, token)
	}
	<-ready
	go p.ReadLoop(guest.frame)
	return host, guest
}

func newSignal() chan struct{} { return make(chan struct{}) }

func writeRandom(t testing.TB, path string, size int64) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := io.CopyN(f, rand.New(rand.NewSource(size)), size); err != nil {
		t.Fatal(err)
	}
}

func sum(t testing.TB, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	_, _ = io.Copy(h, f)
	return string(h.Sum(nil))
}

func waitFor(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
	}
}

func offerTo(t testing.TB, from, to *device, paths ...string) string {
	t.Helper()
	o, ok := from.PublishLocalData(nil, paths)
	if !ok {
		t.Fatal("not offered")
	}
	waitFor(t, "offer", func() bool {
		to.mu.Lock()
		defer to.mu.Unlock()
		return to.remoteOffers[o.OfferID] != nil
	})
	return o.OfferID
}

// A folder with a big file, small files and an empty one arrives whole in
// both directions, over data connections and without them.
func TestTransferFolder(t *testing.T) {
	for _, tc := range []struct {
		name         string
		data, toHost bool
	}{{"dialer receives", true, false}, {"dialer sends", true, true}, {"old peer", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			from, to := pair(t, tc.data)
			dialer := to
			if tc.toHost {
				from, to = to, from
				dialer = from
			}
			src := filepath.Join(t.TempDir(), "素材")
			writeRandom(t, filepath.Join(src, "big.bin"), 3*segmentSize+12345)
			for i := range 30 {
				writeRandom(t, filepath.Join(src, "sub", strconv.Itoa(i)+".txt"), int64(i*100))
			}
			old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
			_ = os.Chtimes(filepath.Join(src, "big.bin"), old, old)

			paths, err := to.FetchFiles(offerTo(t, from, to, src))
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) != 1 || filepath.Base(paths[0]) != "素材" {
				t.Fatalf("paths %q", paths)
			}
			files := []string{"big.bin"}
			for i := range 30 {
				files = append(files, filepath.Join("sub", strconv.Itoa(i)+".txt"))
			}
			for _, f := range files {
				if sum(t, filepath.Join(src, f)) != sum(t, filepath.Join(paths[0], f)) {
					t.Errorf("%s differs", f)
				}
			}
			if got := dialer.dials.Load(); (got > 1) != tc.data {
				t.Errorf("%d data connections", got)
			}
			if tc.data {
				if info, _ := os.Stat(filepath.Join(paths[0], "big.bin")); !info.ModTime().Equal(old) {
					t.Errorf("modified %v, want %v", info.ModTime(), old)
				}
				waitFor(t, "sender done", func() bool {
					l := from.Transfers()
					return len(l) == 1 && l[0].Sending && l[0].Completed
				})
			}
			if l := to.Transfers(); len(l) != 1 || !l[0].Completed || l[0].BytesDone != l[0].TotalBytes {
				t.Errorf("transfers %+v", l)
			}
		})
	}
}

// flakyConn breaks after some bytes.
type flakyConn struct {
	net.Conn
	left atomic.Int64
}

func (c *flakyConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if c.left.Add(-int64(n)) < 0 {
		_ = c.Conn.Close()
		return 0, errors.New("broken")
	}
	return n, err
}

func TestTransferResumes(t *testing.T) {
	host, guest := pair(t, true)
	src := filepath.Join(t.TempDir(), "big.bin")
	writeRandom(t, src, 4*segmentSize+99)
	dial := guest.dial
	guest.dial = func(ctx context.Context, token string) (net.Conn, error) {
		c, err := dial(ctx, token)
		if err != nil || guest.dials.Load() > maxStreams {
			return c, err
		}
		f := &flakyConn{Conn: c}
		f.left.Store(5 << 20)
		return f, nil
	}
	paths, err := guest.FetchFiles(offerTo(t, host, guest, src))
	if err != nil {
		t.Fatal(err)
	}
	if sum(t, src) != sum(t, paths[0]) {
		t.Fatal("file differs")
	}
	if l := guest.Transfers(); l[0].BytesDone != l[0].TotalBytes {
		t.Errorf("%d of %d bytes: what had arrived was fetched again", l[0].BytesDone, l[0].TotalBytes)
	}
}

// slowConn lets a test act while a transfer runs.
type slowConn struct{ net.Conn }

func (c slowConn) Read(b []byte) (int, error) {
	time.Sleep(3 * time.Millisecond)
	return c.Conn.Read(b)
}

func TestTransferCancel(t *testing.T) {
	for _, bySender := range []bool{false, true} {
		host, guest := pair(t, true)
		src := filepath.Join(t.TempDir(), "big.bin")
		writeRandom(t, src, 4*segmentSize)
		dial := guest.dial
		guest.dial = func(ctx context.Context, token string) (net.Conn, error) {
			c, err := dial(ctx, token)
			return slowConn{c}, err
		}
		id := offerTo(t, host, guest, src)
		f := guest.StartFetch(id)
		if guest.StartFetch(id) != f {
			t.Error("a second fetch started")
		}
		by := guest
		if bySender {
			by = host
		}
		waitFor(t, "progress", func() bool { return f.t.moved.Load() > 1<<20 })
		by.CancelTransfer(by.Transfers()[0].ID)
		select {
		case <-f.Done:
		case <-time.After(5 * time.Second):
			t.Fatal("not canceled")
		}
		if !errors.Is(f.Err, ErrCanceled) {
			t.Fatalf("error %v", f.Err)
		}
		if left, _ := os.ReadDir(guest.stagingDir); len(left) > 0 {
			t.Error("a part of the file is left")
		}
		waitFor(t, "both ended", func() bool { return len(host.Transfers())+len(guest.Transfers()) == 0 })
	}
}

func TestTransferRefusesChangedFile(t *testing.T) {
	host, guest := pair(t, true)
	src := filepath.Join(t.TempDir(), "a.bin")
	writeRandom(t, src, 1000)
	id := offerTo(t, host, guest, src)
	writeRandom(t, src, 2000)
	if _, err := guest.FetchFiles(id); err == nil {
		t.Fatal("got a file that is not the one copied")
	}
}

func TestPlanKeepsFilesInside(t *testing.T) {
	root := filepath.Join(t.TempDir(), "offer")
	p, err := newPlan(root, protocol.ClipOffer{Files: []protocol.FileMeta{
		{RelPath: "../../evil.txt", Size: 1}, {RelPath: "a.txt", Size: 1}, {RelPath: "a.txt", Size: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(root, "evil.txt"), filepath.Join(root, "a.txt"), filepath.Join(root, "a (2).txt")}
	if !slices.Equal(p.paths, want) {
		t.Fatalf("paths %q", p.paths)
	}
	m := NewManager("a", "a", t.TempDir(), 0, true, TransportHooks{})
	for _, id := range []string{"", "..", "../x", `a\b`} {
		if _, err := m.offerDir(id); err == nil {
			t.Errorf("offer ID %q accepted", id)
		}
	}
}

func TestShelvedOffersStay(t *testing.T) {
	m := NewManager("a", "a", t.TempDir(), 0, true, TransportHooks{})
	h := NewSuperHub("a", "a", m, SuperHubHooks{})
	item := h.AddLocalSnippet("text", "", "text/plain", []byte("keep"))
	for i := range 40 {
		m.PublishLocalData(map[string][]byte{"text/plain": bytes.Repeat([]byte("x"), i+1)}, nil)
	}
	if _, err := m.FetchFormat(item.Meta.ItemID, "text/plain"); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkTransfer(b *testing.B) {
	const size = 256 << 20
	src := filepath.Join(b.TempDir(), "big.bin")
	writeRandom(b, src, size)
	for name, data := range map[string]bool{"before": false, "after": true} {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(size)
			for b.Loop() {
				b.StopTimer()
				host, guest := pair(b, data)
				id := offerTo(b, host, guest, src)
				b.StartTimer()
				if _, err := guest.FetchFiles(id); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Big content that is not files goes over a data connection too.
func TestTransferImage(t *testing.T) {
	for _, data := range []bool{true, false} {
		host, guest := pair(t, data)
		img := make([]byte, 5<<20+7)
		_, _ = rand.New(rand.NewSource(1)).Read(img)
		for _, dir := range [][2]*device{{host, guest}, {guest, host}} {
			from, to := dir[0], dir[1]
			o, _ := from.PublishLocalData(map[string][]byte{"image/png": img}, nil)
			waitFor(t, "offer", func() bool {
				to.mu.Lock()
				defer to.mu.Unlock()
				return to.remoteOffers[o.OfferID] != nil
			})
			got, err := to.FetchFormat(o.OfferID, "image/png")
			if err != nil || !bytes.Equal(got, img) {
				t.Fatalf("data connection %v: %d bytes, %v", data, len(got), err)
			}
			if data {
				if _, err := to.FetchFormat(o.OfferID, "image/gif"); err == nil {
					t.Error("got a format that was not offered")
				}
			}
		}
		if (guest.dials.Load() >= 2) != data {
			t.Errorf("%d data connections", guest.dials.Load())
		}
	}
}

func TestTooManyFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for i := range 2500 { // more than used to be sent
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var refused error
	m := NewManager("a", "a", t.TempDir(), 0, true, TransportHooks{OnRefused: func(err error) { refused = err }})
	o, ok := m.PublishLocalData(nil, []string{dir})
	if !ok || len(o.Files) != 2501 {
		t.Fatalf("%d of 2501 offered", len(o.Files))
	}
	var many []string
	for len(many) <= MaxFiles {
		many = append(many, filepath.Join(dir, "0"))
	}
	if _, ok := m.PublishLocalData(nil, many); ok || !errors.Is(refused, ErrTooManyFiles) {
		t.Fatalf("offered %v, refused with %v", ok, refused)
	}
}

func TestCleanStagingSparesWhatIsUsed(t *testing.T) {
	staging := t.TempDir()
	m := NewManager("a", "a", staging, 0, true, TransportHooks{})
	m.keepStaged(func(id string) bool { return id == "used" })
	old := time.Now().Add(-48 * time.Hour)
	for _, id := range []string{"used", "old", "new"} {
		if err := os.Mkdir(filepath.Join(staging, id), 0o755); err != nil {
			t.Fatal(err)
		}
		if id != "new" {
			_ = os.Chtimes(filepath.Join(staging, id), old, old)
		}
	}
	if err := m.CleanStaging(24 * time.Hour); err != nil {
		t.Fatal(err)
	}
	left, _ := os.ReadDir(staging)
	if len(left) != 2 || left[0].Name() != "new" || left[1].Name() != "used" {
		t.Fatalf("left %v", left)
	}
}

func TestFreeSpace(t *testing.T) {
	if n, err := freeSpace(t.TempDir()); err != nil || n <= 0 {
		t.Fatalf("%d, %v", n, err)
	}
}
