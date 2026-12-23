package net

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	stdnet "net"
	"sync"
	"time"

	"github.com/okysu/suture/internal/protocol"
)

const (
	// HeartbeatInterval is how often each side sends MsgHeartbeat.
	HeartbeatInterval = 2 * time.Second
	// HeartbeatTimeout closes a connection that has been silent this long,
	// once the peer has shown it sends heartbeats. TCP keepalive alone takes
	// ~90s to notice a dead peer on macOS, leaving input grabbed meanwhile.
	HeartbeatTimeout = 8 * time.Second
)

// PeerConn wraps an active TCP/TLS connection to a Suture peer with
// non-blocking buffered writes, input-first prioritization, heartbeats and
// clean shutdown.
type PeerConn struct {
	DeviceID    string
	DeviceName  string
	OS          string
	Width       int
	Height      int
	RemoteAddr  string
	Fingerprint string
	Caps        []string
	DialAddr    string // the address dialed; empty when the peer dialed

	raw     stdnet.Conn
	inputCh chan protocol.Frame // KVM input & screen switching: always written first
	sendCh  chan protocol.Frame // bulk traffic (clipboard chunks, hub, topology)
	done    chan struct{}
	once    sync.Once
}

func newPeerConn(c stdnet.Conn) *PeerConn {
	if tcp, ok := c.(*stdnet.TCPConn); ok {
		_ = tcp.SetNoDelay(true)
		_ = tcp.SetKeepAlive(true)
		_ = tcp.SetKeepAlivePeriod(10 * time.Second)
	}
	fp := ""
	if tc, ok := c.(*tls.Conn); ok {
		if tcp, ok := tc.NetConn().(*stdnet.TCPConn); ok {
			_ = tcp.SetNoDelay(true)
			_ = tcp.SetKeepAlive(true)
			_ = tcp.SetKeepAlivePeriod(10 * time.Second)
		}
		state := tc.ConnectionState()
		if len(state.PeerCertificates) > 0 {
			fp = CertFingerprint(state.PeerCertificates[0].Raw)
		}
	}
	p := &PeerConn{
		RemoteAddr:  c.RemoteAddr().String(),
		Fingerprint: fp,
		raw:         c,
		inputCh:     make(chan protocol.Frame, 1024),
		sendCh:      make(chan protocol.Frame, 512),
		done:        make(chan struct{}),
	}
	go p.writeLoop()
	go p.heartbeatLoop()
	return p
}

// isInputFrame reports whether a frame belongs on the low-latency input lane.
func isInputFrame(t protocol.MsgType) bool {
	switch t {
	case protocol.MsgHeartbeat, protocol.MsgScreenEnter, protocol.MsgScreenLeave, protocol.MsgFocusChange,
		protocol.MsgMouseMove, protocol.MsgMouseMoveRel, protocol.MsgMouseButton,
		protocol.MsgMouseWheel, protocol.MsgKeyEvent, protocol.MsgDisconnect:
		return true
	}
	return false
}

func (p *PeerConn) writeLoop() {
	bw := bufio.NewWriterSize(p.raw, 64*1024)
	for {
		var f protocol.Frame
		// Input frames always go first, so a large clipboard transfer never
		// delays (or drops) mouse and keyboard events behind it.
		select {
		case f = <-p.inputCh:
		default:
			select {
			case <-p.done:
				return
			case f = <-p.inputCh:
			case f = <-p.sendCh:
			}
		}
		if err := protocol.WriteFrame(bw, f.Type, f.Payload); err != nil {
			p.Close()
			return
		}
		// Coalesce queued input into one flush; flush input immediately even
		// when bulk frames are still waiting.
		if len(p.inputCh) == 0 && (isInputFrame(f.Type) || len(p.sendCh) == 0) {
			if err := bw.Flush(); err != nil {
				p.Close()
				return
			}
		}
	}
}

func (p *PeerConn) heartbeatLoop() {
	t := time.NewTicker(HeartbeatInterval)
	defer t.Stop()
	for {
		select {
		case <-p.done:
			return
		case <-t.C:
			_ = p.Send(protocol.MsgHeartbeat, nil)
		}
	}
}

// Send queues a raw frame to the peer.
func (p *PeerConn) Send(msgType protocol.MsgType, payload []byte) error {
	ch := p.sendCh
	if isInputFrame(msgType) {
		ch = p.inputCh
	}
	frame := protocol.Frame{Type: msgType, Payload: payload}
	select {
	case <-p.done:
		return errors.New("net: peer connection closed")
	case ch <- frame:
		return nil
	default:
		// Drop high-frequency moves and heartbeats if the lane is saturated
		// rather than blocking KVM; the next move carries the latest position.
		switch msgType {
		case protocol.MsgMouseMove, protocol.MsgMouseMoveRel, protocol.MsgHeartbeat:
			return nil
		}
		select {
		case <-p.done:
			return errors.New("net: peer connection closed")
		case ch <- frame:
			return nil
		case <-time.After(3 * time.Second):
			return errors.New("net: send timeout")
		}
	}
}

// SendJSON marshals v and queues it on the connection.
func (p *PeerConn) SendJSON(msgType protocol.MsgType, v any) error {
	var buf []byte
	var err error
	if v != nil {
		buf, err = json.Marshal(v)
		if err != nil {
			return err
		}
	}
	return p.Send(msgType, buf)
}

// Close terminates the connection.
func (p *PeerConn) Close() {
	p.once.Do(func() {
		close(p.done)
		_ = p.raw.Close()
	})
}

// Done returns a channel closed when the connection terminates.
func (p *PeerConn) Done() <-chan struct{} {
	return p.done
}

// ReadLoop reads frames until the connection closes and invokes handler.
// Heartbeats are consumed here. Once the peer has sent one, silence longer
// than HeartbeatTimeout closes the connection (older peers without
// heartbeats are never timed out).
func (p *PeerConn) ReadLoop(handler func(p *PeerConn, frame protocol.Frame)) {
	br := bufio.NewReaderSize(p.raw, 64*1024)
	sendsHeartbeats := false
	for {
		if sendsHeartbeats {
			_ = p.raw.SetReadDeadline(time.Now().Add(HeartbeatTimeout))
		}
		frame, err := protocol.ReadFrame(br)
		if err != nil {
			p.Close()
			return
		}
		if frame.Type == protocol.MsgHeartbeat {
			sendsHeartbeats = true
			continue
		}
		handler(p, frame)
	}
}

// Server listens for incoming Suture client connections.
type Server struct {
	addr        string
	tlsConfig   *tls.Config
	localInfo   protocol.Hello
	requiredPIN string
	ln          stdnet.Listener
	onConnect   func(*PeerConn)
	onFrame     func(*PeerConn, protocol.Frame)
	onClose     func(*PeerConn)

	// OnData takes a data connection and the token it came with.
	OnData func(token string, c stdnet.Conn)
}

// NewServer creates a Suture KVM & Clipboard server.
func NewServer(port int, tlsCfg *tls.Config, localInfo protocol.Hello, requiredPIN string,
	onConnect func(*PeerConn),
	onFrame func(*PeerConn, protocol.Frame),
	onClose func(*PeerConn),
) *Server {
	return &Server{
		addr:        fmt.Sprintf(":%d", port),
		tlsConfig:   tlsCfg,
		localInfo:   localInfo,
		requiredPIN: requiredPIN,
		onConnect:   onConnect,
		onFrame:     onFrame,
		onClose:     onClose,
	}
}

// Start begins accepting connections until ctx is cancelled.
func (s *Server) Start(ctx context.Context) error {
	var ln stdnet.Listener
	var err error
	if s.tlsConfig != nil {
		ln, err = tls.Listen("tcp", s.addr, s.tlsConfig)
	} else {
		ln, err = stdnet.Listen("tcp", s.addr)
	}
	if err != nil {
		return err
	}
	s.ln = ln

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				continue
			}
			go s.handleConn(conn)
		}
	}()
	return nil
}

// Addr returns the bound listener address (useful in tests with port 0).
func (s *Server) Addr() string {
	if s.ln == nil {
		return s.addr
	}
	return s.ln.Addr().String()
}

func (s *Server) handleConn(c stdnet.Conn) {
	if tc, ok := c.(*tls.Conn); ok {
		_ = tc.SetDeadline(time.Now().Add(5 * time.Second))
		if err := tc.Handshake(); err != nil {
			_ = c.Close()
			return
		}
		_ = tc.SetDeadline(time.Time{})
	}

	// Expect Hello frame first.
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	frame, err := protocol.ReadFrame(c)
	_ = c.SetReadDeadline(time.Time{})
	if err == nil && frame.Type == protocol.MsgDataHello && s.OnData != nil {
		var hello protocol.DataHello
		if protocol.DecodeJSON(frame.Payload, &hello) != nil {
			_ = c.Close()
			return
		}
		s.OnData(hello.Token, c)
		return
	}
	if err != nil || frame.Type != protocol.MsgHello {
		_ = c.Close()
		return
	}
	var hello protocol.Hello
	if err := protocol.DecodeJSON(frame.Payload, &hello); err != nil {
		_ = c.Close()
		return
	}

	ack := protocol.HelloAck{
		Accepted:   hello.Version == protocol.ProtocolVersion,
		DeviceID:   s.localInfo.DeviceID,
		DeviceName: s.localInfo.DeviceName,
		OS:         s.localInfo.OS,
		Width:      s.localInfo.Width,
		Height:     s.localInfo.Height,
		Caps:       []string{protocol.CapData},
	}
	if !ack.Accepted {
		ack.Reason = fmt.Sprintf("protocol version mismatch: client=%d server=%d", hello.Version, protocol.ProtocolVersion)
		_ = protocol.WriteJSON(c, protocol.MsgHelloAck, ack)
		_ = c.Close()
		return
	}
	if s.requiredPIN != "" && hello.PIN != s.requiredPIN {
		ack.Accepted = false
		ack.Reason = "invalid pairing PIN"
		_ = protocol.WriteJSON(c, protocol.MsgHelloAck, ack)
		_ = c.Close()
		return
	}
	if err := protocol.WriteJSON(c, protocol.MsgHelloAck, ack); err != nil {
		_ = c.Close()
		return
	}

	peer := newPeerConn(c)
	peer.DeviceID = hello.DeviceID
	peer.DeviceName = hello.DeviceName
	peer.OS = hello.OS
	peer.Width = hello.Width
	peer.Height = hello.Height
	peer.Caps = hello.Caps

	if s.onConnect != nil {
		s.onConnect(peer)
	}
	peer.ReadLoop(s.onFrame)
	if s.onClose != nil {
		s.onClose(peer)
	}
}

// Dial connects to a Suture host, performs the Hello handshake, and returns a live PeerConn.
func Dial(ctx context.Context, addr string, tlsCfg *tls.Config, localInfo protocol.Hello) (*PeerConn, protocol.HelloAck, error) {
	dialer := &stdnet.Dialer{Timeout: 5 * time.Second}
	var conn stdnet.Conn
	var err error
	if tlsCfg != nil {
		tlsDialer := &tls.Dialer{NetDialer: dialer, Config: tlsCfg}
		conn, err = tlsDialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, protocol.HelloAck{}, err
	}

	localInfo.Caps = []string{protocol.CapData}
	if err := protocol.WriteJSON(conn, protocol.MsgHello, localInfo); err != nil {
		_ = conn.Close()
		return nil, protocol.HelloAck{}, err
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	frame, err := protocol.ReadFrame(conn)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return nil, protocol.HelloAck{}, err
	}
	if frame.Type != protocol.MsgHelloAck {
		_ = conn.Close()
		return nil, protocol.HelloAck{}, fmt.Errorf("net: expected HelloAck, got %d", frame.Type)
	}

	var ack protocol.HelloAck
	if err := protocol.DecodeJSON(frame.Payload, &ack); err != nil {
		_ = conn.Close()
		return nil, protocol.HelloAck{}, err
	}
	if !ack.Accepted {
		_ = conn.Close()
		return nil, ack, fmt.Errorf("net: host rejected connection: %s", ack.Reason)
	}

	peer := newPeerConn(conn)
	peer.DeviceID = ack.DeviceID
	peer.DeviceName = ack.DeviceName
	peer.OS = ack.OS
	peer.Width = ack.Width
	peer.Height = ack.Height
	peer.Caps = ack.Caps
	peer.DialAddr = addr
	return peer, ack, nil
}

// DialData opens a data connection to a peer that Dial reached before. With
// TLS, the peer must still have the certificate it had then.
func DialData(ctx context.Context, addr string, tlsCfg *tls.Config, fingerprint, token string) (stdnet.Conn, error) {
	dialer := &stdnet.Dialer{Timeout: 5 * time.Second}
	var conn stdnet.Conn
	var err error
	if tlsCfg != nil {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return nil, err
	}
	if tc, ok := conn.(*tls.Conn); ok {
		certs := tc.ConnectionState().PeerCertificates
		if len(certs) == 0 || CertFingerprint(certs[0].Raw) != fingerprint {
			_ = conn.Close()
			return nil, errors.New("net: the peer's certificate changed")
		}
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := protocol.WriteJSON(conn, protocol.MsgDataHello, protocol.DataHello{Token: token}); err != nil {
		_ = conn.Close()
		return nil, err
	}
	_ = conn.SetWriteDeadline(time.Time{})
	return conn, nil
}
