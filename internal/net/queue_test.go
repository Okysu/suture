package net

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

// A receiver that stalls must catch up at once, with the click in its place.
func TestStalledReceiverSkipsOldMoves(t *testing.T) {
	serverID, err := LoadOrCreateIdentity(t.TempDir(), "server")
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := LoadOrCreateIdentity(t.TempDir(), "client")
	if err != nil {
		t.Fatal(err)
	}
	const moves = 3000
	var handled atomic.Int32
	type seen struct {
		t protocol.MsgType
		x int32
	}
	got := make(chan seen, 2*moves)
	started, release := make(chan struct{}), make(chan struct{})
	srv := NewServer(0, serverID.ServerTLSConfig(),
		protocol.Hello{Version: protocol.ProtocolVersion, DeviceID: "server"}, "", nil,
		func(_ *PeerConn, f protocol.Frame) {
			if handled.Add(1) == 1 {
				close(started)
				<-release
			}
			s := seen{t: f.Type}
			if f.Type == protocol.MsgMouseMove {
				mv, _ := protocol.DecodeMouseMove(f.Payload)
				s.x = mv.X
			}
			got <- s
		}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	peer, _, err := Dial(ctx, "127.0.0.1"+srv.Addr()[len("[::]"):], clientID.ClientTLSConfig(),
		protocol.Hello{Version: protocol.ProtocolVersion, DeviceID: "client"})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()

	move := func(x int32) {
		_ = peer.Send(protocol.MsgMouseMove, protocol.EncodeMouseMove(protocol.MouseMove{X: x}))
	}
	move(0)
	<-started
	for x := int32(1); x <= moves; x++ {
		move(x)
		if x == moves/2 {
			_ = peer.Send(protocol.MsgMouseButton, protocol.EncodeMouseButton(protocol.MouseButton{Button: 1, Down: true}))
		}
		if x%100 == 0 { // let some of them out onto the wire
			time.Sleep(time.Millisecond)
		}
	}
	_ = peer.Send(protocol.MsgMouseButton, protocol.EncodeMouseButton(protocol.MouseButton{Button: 1}))
	time.Sleep(200 * time.Millisecond)
	close(release)

	var all []seen
	for buttons := 0; buttons < 2; {
		select {
		case s := <-got:
			all = append(all, s)
			if s.t == protocol.MsgMouseButton {
				buttons++
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("frames missing after %v", all)
		}
	}
	want := []seen{{protocol.MsgMouseMove, 0}, {protocol.MsgMouseMove, moves / 2}, {t: protocol.MsgMouseButton},
		{protocol.MsgMouseMove, moves}, {t: protocol.MsgMouseButton}}
	if len(all) != len(want) {
		t.Fatalf("got %v, want %v", all, want)
	}
	for i := range want {
		if all[i] != want[i] {
			t.Errorf("frame %d: got %v, want %v", i, all[i], want[i])
		}
	}
}

func TestFrameQueueLimits(t *testing.T) {
	q := newFrameQueue(2, 100)
	key := protocol.Frame{Type: protocol.MsgKeyEvent, Payload: make([]byte, 10)}
	if !q.push(key) || !q.push(key) || q.push(key) {
		t.Fatal("the queue does not stop at its limit")
	}
	q.pop()
	if q.push(protocol.Frame{Type: protocol.MsgClipChunk, Payload: make([]byte, 95)}) {
		t.Fatal("too many bytes")
	}
	q.pop()
	if !q.push(protocol.Frame{Type: protocol.MsgClipChunk, Payload: make([]byte, 500)}) {
		t.Fatal("a frame larger than the queue would never get through")
	}
	rel := func(dx, dy int32) protocol.Frame {
		return protocol.Frame{Type: protocol.MsgMouseMoveRel, Payload: protocol.EncodeMouseMoveRel(protocol.MouseMoveRel{DX: dx, DY: dy})}
	}
	q = newFrameQueue(10, 100)
	q.push(rel(3, 4))
	q.push(rel(-1, 6))
	f, _ := q.pop()
	if m, _ := protocol.DecodeMouseMoveRel(f.Payload); m.DX != 2 || m.DY != 10 || !q.empty() {
		t.Errorf("relative moves add up to %+v", m)
	}
}
