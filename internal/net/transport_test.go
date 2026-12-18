package net

import (
	"context"
	"testing"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

func TestTLSTransportAndPIN(t *testing.T) {
	idHost, err := LoadOrCreateIdentity(t.TempDir(), "Host-Linux")
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity host: %v", err)
	}
	idClient, err := LoadOrCreateIdentity(t.TempDir(), "Client-Win")
	if err != nil {
		t.Fatalf("LoadOrCreateIdentity client: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	gotMove := make(chan protocol.MouseMove, 1)
	srv := NewServer(
		0,
		idHost.ServerTLSConfig(),
		protocol.Hello{Version: protocol.ProtocolVersion, DeviceID: "host-1", DeviceName: "Linux", OS: "linux", Width: 1920, Height: 1080},
		"8421",
		nil,
		func(_ *PeerConn, f protocol.Frame) {
			if f.Type == protocol.MsgMouseMove {
				if mv, err := protocol.DecodeMouseMove(f.Payload); err == nil {
					gotMove <- mv
				}
			}
		},
		nil,
	)
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}

	// Wrong PIN should be rejected
	_, _, err = Dial(ctx, srv.Addr(), idClient.ClientTLSConfig(), protocol.Hello{
		Version: protocol.ProtocolVersion, DeviceID: "cli-1", DeviceName: "Win", OS: "windows", PIN: "0000",
	})
	if err == nil {
		t.Fatalf("expected Dial with wrong PIN to fail")
	}

	// Matching PIN should succeed and forward binary KVM frames
	peer, ack, err := Dial(ctx, srv.Addr(), idClient.ClientTLSConfig(), protocol.Hello{
		Version: protocol.ProtocolVersion, DeviceID: "cli-1", DeviceName: "Win", OS: "windows", PIN: "8421",
	})
	if err != nil {
		t.Fatalf("Dial with valid PIN failed: %v", err)
	}
	defer peer.Close()
	if !ack.Accepted || ack.DeviceID != "host-1" {
		t.Fatalf("unexpected ack: %+v", ack)
	}

	want := protocol.MouseMove{X: 1234, Y: 567}
	if err := peer.Send(protocol.MsgMouseMove, protocol.EncodeMouseMove(want)); err != nil {
		t.Fatalf("Send: %v", err)
	}

	select {
	case got := <-gotMove:
		if got != want {
			t.Fatalf("got %+v want %+v", got, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for MouseMove")
	}
}
