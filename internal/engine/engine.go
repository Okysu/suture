package engine

import (
	"context"
	"fmt"
	"log"
	"net"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/okysu/suture/internal/autostart"
	"github.com/okysu/suture/internal/clipboard"
	"github.com/okysu/suture/internal/config"
	"github.com/okysu/suture/internal/history"
	"github.com/okysu/suture/internal/input"
	snet "github.com/okysu/suture/internal/net"
	"github.com/okysu/suture/internal/protocol"
	"github.com/okysu/suture/internal/topology"
)

// PeerStatus summarizes a connected peer for the UI.
type PeerStatus struct {
	DeviceID    string
	DeviceName  string
	OS          string
	RemoteAddr  string
	Fingerprint string
	Width       int
	Height      int
	Active      bool
}

// Snapshot is an immutable view of Suture's live runtime state for the UI.
type Snapshot struct {
	Running        bool
	Role           config.Role
	DeviceID       string
	DeviceName     string
	ListenPort     int
	HostAddress    string
	LocalIPs       []string
	Fingerprint    string
	ActiveScreenID string
	CursorLocked   bool
	InputError     string
	InputAccess    string // the macOS permission that InputError is about, if any
	LastError      string
	Peers          []PeerStatus
	KnownPeers     []config.KnownPeer
	Discovered     []snet.DiscoveredPeer
	Screens        []topology.Screen
	HistoryError   string // why the clipboard history is not saved, if so
	Transfers      []clipboard.TransferState
	HubItems       []clipboard.HubItem
}

// Engine orchestrates KVM input sharing, screen virtualization, TLS networking,
// LAN auto-discovery, Lazy Transfer clipboard, and SuperHub.
type Engine struct {
	mu           sync.RWMutex
	cfg          *config.Config
	cfgPath      string
	identity     *snet.Identity
	topo         *topology.Topology
	inputBackend input.Backend
	clipMgr      *clipboard.Manager
	history      *history.Store
	superHub     *clipboard.SuperHub
	clipBridge   *clipboard.MyGoBridge
	discovery    *snet.Discovery

	peers               map[string]*snet.PeerConn
	dialingPeers        map[string]bool
	suppressedAutoPeers map[string]bool
	activeScreenID      string // Screen controlled by THIS device's mouse
	kbdTargetID         string // Screen receiving THIS device's keyboard (Unified Keyboard)
	remoteCursorX       int32
	remoteCursorY       int32
	arrival             arrival        // how the pointer got to activeScreenID
	exitX, exitY        int32          // where the pointer left this screen
	heldButtons         map[uint8]bool // pressed here for the remote screen
	grabRetryAt         time.Time      // no new attempt to grab the input before this
	cursorLocked        bool
	running             bool
	inputErr            string
	inputAccess         string
	lastErr             string
	grabErr             string // lastErr, if it is about a failed grab
	historyErr          string // why the history is not saved
	lockKeySuspended    atomic.Bool
	seqID               uint64
	edgePendingTo       string
	edgeHitAt           time.Time
	injector            *snet.PeerConn // Peer currently injecting input into this device
	pointerOwner        *snet.PeerConn // Peer whose pointer is on this screen
	ownerMovedAt        time.Time
	injectedAt          time.Time // when a peer last moved the pointer here

	// inputMu makes each hand-over of the pointer, and each event that depends
	// on who has it, one step. It is taken before mu.
	inputMu sync.Mutex

	offerMu  sync.Mutex
	offers   []protocol.ClipOffer
	offering bool

	saveMu sync.Mutex
	ipMu   sync.Mutex
	ips    []string
	ipsAt  time.Time
	ipScan bool // a scan is running

	cancel   context.CancelFunc
	onChange func()
	refused  func(err error)
}

// newBackend is replaced in tests.
var newBackend = input.NewBackend

// New constructs a Suture Engine from config.
func New(cfg *config.Config, cfgPath string, onChange func()) (*Engine, error) {
	id, err := snet.LoadOrCreateIdentity(filepath.Join(config.ConfigDir(), "tls"), cfg.DeviceName)
	if err != nil {
		return nil, fmt.Errorf("engine: init TLS identity: %w", err)
	}

	e := &Engine{
		cfg:                 cfg,
		cfgPath:             cfgPath,
		identity:            id,
		topo:                topology.New(cfg.CornerDeadzone),
		peers:               make(map[string]*snet.PeerConn),
		dialingPeers:        make(map[string]bool),
		suppressedAutoPeers: make(map[string]bool),
		activeScreenID:      cfg.DeviceID,
		kbdTargetID:         cfg.DeviceID,
		heldButtons:         make(map[uint8]bool),
		onChange:            onChange,
	}

	// Initialize OS input backend (non-fatal if headless/display unavailable so UI still starts).
	backend, err := newBackend()
	var sw, sh int // unknown: keep what was saved
	if err != nil {
		e.inputErr = err.Error()
	} else {
		e.inputBackend = backend
		sw, sh = backend.ScreenSize()
		if n, ok := backend.(input.StatusNotifier); ok {
			n.SetStatusFunc(e.onInputStatus)
		}
	}

	e.topo.LoadPlacements(cfg.Screens)
	e.topo.UpsertScreen(topology.Screen{
		DeviceID:   cfg.DeviceID,
		DeviceName: cfg.DeviceName,
		OS:         runtime.GOOS,
		Width:      sw,
		Height:     sh,
		Online:     true,
		IsLocal:    true,
	})

	e.history = history.New(retention(cfg.HistoryDays), e.notify)
	e.clipMgr = clipboard.NewManager(
		cfg.DeviceID,
		cfg.DeviceName,
		cfg.StagingDir,
		cfg.MaxInlineBytes,
		cfg.LazyTransfer,
		clipboard.TransportHooks{
			BroadcastOffer: func(offer protocol.ClipOffer) {
				if e.clipboardEnabled() {
					e.broadcastJSON(protocol.MsgClipOffer, offer)
				}
			},
			SendRequest: func(targetDeviceID string, req protocol.ClipRequest) error {
				return e.sendToPeerJSON(targetDeviceID, protocol.MsgClipRequest, req)
			},
			SendChunk: func(targetDeviceID string, chunk protocol.ClipChunk) error {
				return e.sendToPeerJSON(targetDeviceID, protocol.MsgClipChunk, chunk)
			},
			SendError: func(targetDeviceID string, clipErr protocol.ClipError) error {
				return e.sendToPeerJSON(targetDeviceID, protocol.MsgClipError, clipErr)
			},
			OnRemoteOffer: func(offer protocol.ClipOffer) {
				e.mu.RLock()
				enabled := e.cfg.EnableClipboard
				bridge := e.clipBridge
				e.mu.RUnlock()
				if enabled && bridge != nil {
					_ = bridge.ApplyRemoteOffer(offer)
				}
			},
			OnStateChanged: e.notify,
			OnRecord:       e.record,
			OnFetched:      e.fetched,
			OnRefused: func(err error) {
				e.mu.RLock()
				fn := e.refused
				e.mu.RUnlock()
				if fn != nil {
					fn(err)
				}
			},
			DataPeer: func(deviceID string) (ok, dial bool) {
				p := e.peer(deviceID)
				return p != nil && slices.Contains(p.Caps, protocol.CapData), p != nil && p.DialAddr != ""
			},
			DialData: e.dialData,
			SendDataOpen: func(deviceID string, open protocol.DataOpen) error {
				return e.sendToPeerJSON(deviceID, protocol.MsgDataOpen, open)
			},
			SendDataReady: func(deviceID string, ready protocol.DataReady) error {
				return e.sendToPeerJSON(deviceID, protocol.MsgDataReady, ready)
			},
		},
	)

	e.superHub = clipboard.NewSuperHub(
		cfg.DeviceID,
		cfg.DeviceName,
		e.clipMgr,
		clipboard.SuperHubHooks{
			BroadcastSync: func(meta protocol.HubItemMeta) {
				e.broadcastJSON(protocol.MsgHubSync, meta)
			},
			BroadcastRemove: func(itemID string) {
				e.broadcastJSON(protocol.MsgHubRemove, protocol.HubRemove{ItemID: itemID})
			},
			OnChanged: e.notify,
		},
	)

	e.discovery = snet.NewDiscovery(
		cfg.DiscoveryPort,
		cfg.DeviceID,
		cfg.DeviceName,
		runtime.GOOS,
		string(cfg.Role),
		cfg.ListenPort,
		func(found []snet.DiscoveredPeer) {
			e.tryAutoConnectDiscovered(found)
			e.notify()
		},
	)

	return e, nil
}

// AttachClipboardBridge attaches the MyGo native clipboard bridge once MyGo is ready.
func (e *Engine) AttachClipboardBridge() {
	e.mu.Lock()
	if e.clipBridge == nil {
		e.clipBridge = clipboard.NewMyGoBridge(e.clipMgr)
		e.clipBridge.Start()
	}
	e.mu.Unlock()
}

// Start launches symmetric P2P networking (always listens for incoming peers AND
// allows connecting out to any peer), LAN discovery, and local KVM input capture.
func (e *Engine) Start() error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	e.running = true
	e.lastErr = ""
	autoDiscover := e.cfg.AutoDiscover
	savedHost := e.cfg.HostAddress
	autoClean := e.cfg.AutoCleanStaging
	e.mu.Unlock()

	if autoDiscover {
		e.discovery.Start(ctx)
	}

	if autoClean {
		go func() {
			for {
				_ = e.clipMgr.CleanStaging(24 * time.Hour)
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Hour):
				}
			}
		}()
	}

	if e.inputBackend != nil {
		e.setInputErr(nil)
		if err := e.inputBackend.Start(ctx, e.onLocalInputEvent); err != nil {
			log.Printf("[suture] input backend: %v", err)
			e.setInputErr(err)
		}
		go e.watchScreenSize(ctx)
	}

	// Symmetric P2P: EVERY device listens for incoming peer connections so either
	// side can connect to the other and either side's mouse/keyboard can control any screen!
	if err := e.startHost(ctx); err != nil {
		e.mu.Lock()
		e.lastErr = err.Error()
		e.running = false
		e.mu.Unlock()
		cancel()
		e.notify()
		return err
	}

	// If user previously connected to a peer address, dial it in the background.
	if savedHost != "" && !e.connectedTo(savedHost) {
		go e.dialPeerOnce(ctx, savedHost)
	}

	e.notify()
	return nil
}

// Stop halts networking, releases any input grabs, and disconnects peers.
func (e *Engine) Stop() {
	e.inputMu.Lock()
	e.mu.Lock()
	cancel := e.cancel
	e.cancel = nil
	e.running = false
	e.activeScreenID = e.cfg.DeviceID
	e.kbdTargetID = e.cfg.DeviceID
	peers := make([]*snet.PeerConn, 0, len(e.peers))
	for _, p := range e.peers {
		peers = append(peers, p)
	}
	e.peers = make(map[string]*snet.PeerConn)
	e.injector, e.pointerOwner = nil, nil
	clear(e.heldButtons)
	e.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if e.inputBackend != nil {
		e.inputBackend.ReleaseAllKeys()
		_ = e.inputBackend.SetKeyboardGrabbed(false)
		_ = e.inputBackend.SetGrabbed(false)
	}
	e.setIdleHidden(false)
	e.inputMu.Unlock()
	for _, p := range peers {
		p.Close()
		e.topo.SetOnline(p.DeviceID, false)
	}
	e.notify()
}

// Close shuts down the engine and releases OS resources.
func (e *Engine) Close() {
	e.Stop()
	if err := e.history.Flush(); err != nil {
		log.Printf("[suture] saving history: %v", err)
	}
	if e.clipBridge != nil {
		e.clipBridge.Stop()
	}
	if e.inputBackend != nil {
		_ = e.inputBackend.Close()
	}
}

func (e *Engine) localHello() protocol.Hello {
	e.mu.RLock()
	defer e.mu.RUnlock()
	sw, sh := 1920, 1080
	if sc, ok := e.topo.Get(e.cfg.DeviceID); ok {
		sw, sh = sc.Width, sc.Height
	}
	return protocol.Hello{
		Version:    protocol.ProtocolVersion,
		DeviceID:   e.cfg.DeviceID,
		DeviceName: e.cfg.DeviceName,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Width:      sw,
		Height:     sh,
		PIN:        e.cfg.PairingPIN,
	}
}

func (e *Engine) startHost(ctx context.Context) error {
	e.mu.RLock()
	port := e.cfg.ListenPort
	requireTLS := e.cfg.RequireTLS
	pin := e.cfg.PairingPIN
	e.mu.RUnlock()

	var tlsCfg = e.identity.ServerTLSConfig()
	if !requireTLS {
		tlsCfg = nil
	}

	srv := snet.NewServer(
		port,
		tlsCfg,
		e.localHello(),
		pin,
		e.onPeerConnected,
		e.onPeerFrame,
		e.onPeerDisconnected,
	)
	srv.OnData = e.clipMgr.HandleDataConn
	srv.LocalInfo = e.localHello
	return srv.Start(ctx)
}

func (e *Engine) peer(deviceID string) *snet.PeerConn {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.peers[deviceID]
}

// dialData opens a data connection to a peer this device dialed.
func (e *Engine) dialData(ctx context.Context, deviceID, token string) (net.Conn, error) {
	p := e.peer(deviceID)
	if p == nil || p.DialAddr == "" {
		return nil, fmt.Errorf("engine: peer %s cannot be dialed", deviceID)
	}
	tlsCfg := e.identity.ClientTLSConfig()
	if p.Fingerprint == "" { // the main connection has no TLS either
		tlsCfg = nil
	}
	return snet.DialData(ctx, p.DialAddr, tlsCfg, p.Fingerprint, token)
}

func (e *Engine) dialPeerOnce(ctx context.Context, addr string) {
	e.mu.RLock()
	requireTLS := e.cfg.RequireTLS
	e.mu.RUnlock()

	var tlsCfg = e.identity.ClientTLSConfig()
	if !requireTLS {
		tlsCfg = nil
	}

	peer, _, err := snet.Dial(ctx, addr, tlsCfg, e.localHello())
	if err != nil {
		e.mu.Lock()
		e.lastErr = fmt.Sprintf("Connect %s: %v", addr, err)
		e.mu.Unlock()
		e.notify()
		return
	}

	e.mu.Lock()
	e.lastErr = ""
	e.mu.Unlock()

	e.onPeerConnected(peer)
	peer.ReadLoop(e.onPeerFrame)
	e.onPeerDisconnected(peer)
}

func (e *Engine) onPeerConnected(peer *snet.PeerConn) {
	e.mu.Lock()
	if old, ok := e.peers[peer.DeviceID]; ok && old != peer {
		if e.crossedLocked(old, peer) {
			delete(e.dialingPeers, peer.DeviceID)
			e.mu.Unlock()
			peer.Close()
			return
		}
		old.Close()
	}
	e.peers[peer.DeviceID] = peer
	delete(e.dialingPeers, peer.DeviceID)
	delete(e.suppressedAutoPeers, peer.DeviceID)
	e.upsertKnownPeerLocked(config.KnownPeer{
		DeviceID:    peer.DeviceID,
		DeviceName:  peer.DeviceName,
		OS:          peer.OS,
		LastAddr:    peer.RemoteAddr,
		AutoConnect: true,
	})
	e.mu.Unlock()
	e.saveConfig()

	e.topo.UpsertScreen(topology.Screen{
		DeviceID:   peer.DeviceID,
		DeviceName: peer.DeviceName,
		OS:         peer.OS,
		Width:      peer.Width,
		Height:     peer.Height,
		Online:     true,
		IsLocal:    false,
	})
	e.persistTopology()

	// Sync existing SuperHub metadata to the newly connected peer.
	for _, meta := range e.superHub.AllMetas() {
		_ = peer.SendJSON(protocol.MsgHubSync, meta)
	}

	// Every device must see the same arrangement of screens. Only one of the two
	// may send its own: if both did, they would just swap them, and an edge would
	// lead to the other screen on one device and nowhere, or back, on the other.
	if e.localID() < peer.DeviceID {
		e.broadcastTopology()
	}

	// Until a peer moves onto this screen its pointer is unused: hide it. The
	// local mouse, or a peer entering, brings it back.
	e.mu.RLock()
	idle := e.pointerOwner == nil && e.activeScreenID == e.cfg.DeviceID
	e.mu.RUnlock()
	if idle && e.inputBackend != nil {
		e.setIdleHidden(true)
	}

	e.notify()
}

// crossedLocked reports whether two devices that dialed each other at the same
// time have to drop the newer connection. Both must decide alike, or each
// closes the connection that the other one keeps.
func (e *Engine) crossedLocked(old, peer *snet.PeerConn) bool {
	dialedOld, dialedNew := old.DialAddr != "", peer.DialAddr != ""
	select {
	case <-old.Done():
		return false
	default:
	}
	if dialedOld == dialedNew || time.Since(old.ConnectedAt) > 3*time.Second {
		return false
	}
	return dialedOld == (e.cfg.DeviceID < peer.DeviceID)
}

func (e *Engine) connectedTo(addr string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	for _, p := range e.peers {
		if p.DialAddr == addr {
			return true
		}
	}
	return false
}

func (e *Engine) localID() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.cfg.DeviceID
}

// watchScreenSize follows changes of resolution and of the connected displays,
// which move the edges that lead to other screens.
func (e *Engine) watchScreenSize(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		w, h := e.inputBackend.ScreenSize()
		if !e.topo.Resize(e.localID(), w, h) {
			continue
		}
		e.persistTopology()
		e.sendScreenInfo()
		e.notify()
	}
}

// sendScreenInfo tells all peers the name and the screen size of this device.
func (e *Engine) sendScreenInfo() {
	h := e.localHello()
	e.broadcastJSON(protocol.MsgScreenInfo, protocol.ScreenInfo{
		DeviceID: h.DeviceID, DeviceName: h.DeviceName, Width: h.Width, Height: h.Height,
	})
}

func (e *Engine) broadcastTopology() {
	e.broadcastJSON(protocol.MsgTopologyUpdate, e.topo.ExportPlacements())
}

func (e *Engine) onPeerFrame(peer *snet.PeerConn, frame protocol.Frame) {
	if e.onPeerInput(peer, frame) {
		return
	}
	switch frame.Type {
	case protocol.MsgScreenInfo:
		var info protocol.ScreenInfo
		if protocol.DecodeJSON(frame.Payload, &info) == nil {
			// Snapshot reads peer fields under e.mu.
			e.mu.Lock()
			peer.DeviceName = info.DeviceName
			if info.Width > 0 && info.Height > 0 { // older versions send 0
				peer.Width, peer.Height = info.Width, info.Height
			}
			e.mu.Unlock()
			e.topo.Rename(peer.DeviceID, info.DeviceName)
			e.topo.Resize(peer.DeviceID, info.Width, info.Height)
			e.persistTopology()
			e.notify()
		}

	case protocol.MsgClipOffer:
		var offer protocol.ClipOffer
		if protocol.DecodeJSON(frame.Payload, &offer) == nil && e.clipboardEnabled() {
			e.queueOffer(offer)
		}

	case protocol.MsgClipRequest:
		var req protocol.ClipRequest
		if protocol.DecodeJSON(frame.Payload, &req) == nil {
			go e.clipMgr.HandleRequest(peer.DeviceID, req)
		}

	case protocol.MsgClipChunk:
		var chunk protocol.ClipChunk
		if protocol.DecodeJSON(frame.Payload, &chunk) == nil {
			e.clipMgr.HandleChunk(chunk)
		}

	case protocol.MsgClipError:
		var clipErr protocol.ClipError
		if protocol.DecodeJSON(frame.Payload, &clipErr) == nil {
			e.clipMgr.HandleError(clipErr)
		}

	case protocol.MsgDataOpen:
		var open protocol.DataOpen
		if protocol.DecodeJSON(frame.Payload, &open) == nil {
			e.clipMgr.HandleDataOpen(peer.DeviceID, open)
		}

	case protocol.MsgDataReady:
		var ready protocol.DataReady
		if protocol.DecodeJSON(frame.Payload, &ready) == nil {
			e.clipMgr.HandleDataReady(ready.Token)
		}

	case protocol.MsgHubSync:
		var meta protocol.HubItemMeta
		if protocol.DecodeJSON(frame.Payload, &meta) == nil {
			e.superHub.HandleRemoteSync(meta)
		}

	case protocol.MsgDisconnect:
		// Peer intentionally disconnected: close only that peer connection (keep our P2P listener running).
		peer.Close()

	case protocol.MsgTopologyUpdate:
		var placements []config.ScreenPlacement
		if protocol.DecodeJSON(frame.Payload, &placements) == nil {
			e.topo.ReplaceAllPlacements(placements)
			e.persistTopology()
			e.notify()
		}

	case protocol.MsgHubRemove:
		var rm protocol.HubRemove
		if protocol.DecodeJSON(frame.Payload, &rm) == nil {
			e.superHub.HandleRemoteRemove(rm.ItemID)
		}
	}
}

func (e *Engine) broadcastJSON(msgType protocol.MsgType, v any) {
	e.mu.RLock()
	peers := make([]*snet.PeerConn, 0, len(e.peers))
	for _, p := range e.peers {
		peers = append(peers, p)
	}
	e.mu.RUnlock()
	for _, p := range peers {
		_ = p.SendJSON(msgType, v)
	}
}

func (e *Engine) sendToPeerJSON(deviceID string, msgType protocol.MsgType, v any) error {
	e.mu.RLock()
	peer := e.peers[deviceID]
	e.mu.RUnlock()
	if peer == nil {
		return fmt.Errorf("engine: peer %s is not connected", deviceID)
	}
	return peer.SendJSON(msgType, v)
}

// --- Public Actions invoked by the UI ---

func (e *Engine) Config() *config.Config {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return cloneConfig(e.cfg)
}

func (e *Engine) UpdateDeviceName(name string) {
	if name == "" {
		return
	}
	e.mu.Lock()
	e.cfg.DeviceName = name
	localID := e.cfg.DeviceID
	role := string(e.cfg.Role)
	port := e.cfg.ListenPort
	e.mu.Unlock()

	e.mu.RLock()
	stagingDir, lazy := e.cfg.StagingDir, e.cfg.LazyTransfer
	e.mu.RUnlock()
	e.topo.Rename(localID, name)
	e.clipMgr.UpdateConfig(name, stagingDir, lazy)
	e.discovery.UpdateSelf(name, role, port)
	e.sendScreenInfo()
	e.saveConfig()
	e.notify()
}

func (e *Engine) UpdateNetworkSettings(role config.Role, port int, hostAddr string) {
	e.mu.Lock()
	wasRunning := e.running
	e.cfg.Role = role
	if port > 0 {
		e.cfg.ListenPort = port
	}
	e.cfg.HostAddress = hostAddr
	name, listenPort := e.cfg.DeviceName, e.cfg.ListenPort
	e.mu.Unlock()

	e.discovery.UpdateSelf(name, string(role), listenPort)
	e.saveConfig()
	if wasRunning {
		e.Stop()
		_ = e.Start()
	} else {
		e.notify()
	}
}

func (e *Engine) ConnectToHost(addr string) {
	e.mu.Lock()
	e.cfg.HostAddress = addr
	running := e.running
	e.mu.Unlock()
	e.saveConfig()

	if !running {
		_ = e.Start()
		return
	}
	go e.dialPeerOnce(context.Background(), addr)
}

func (e *Engine) UpdateClipboardSettings(enabled, lazy bool, stagingDir string) {
	e.mu.Lock()
	e.cfg.EnableClipboard = enabled
	e.cfg.LazyTransfer = lazy
	if stagingDir != "" {
		e.cfg.StagingDir = stagingDir
	}
	name := e.cfg.DeviceName
	dir := e.cfg.StagingDir
	e.mu.Unlock()

	e.clipMgr.UpdateConfig(name, dir, lazy)
	e.saveConfig()
	e.notify()
}

func (e *Engine) UpdateCornerDeadzone(px int) {
	e.mu.Lock()
	e.cfg.CornerDeadzone = max(0, px)
	e.mu.Unlock()
	e.topo.SetCornerDeadzone(px)
	e.saveConfig()
	e.notify()
}

func (e *Engine) UpdateSwitchDelay(ms int) {
	e.mu.Lock()
	e.cfg.SwitchDelayMs = max(0, ms)
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

func (e *Engine) UpdatePairingPIN(pin string) {
	e.mu.Lock()
	wasRunning := e.running
	e.cfg.PairingPIN = pin
	e.mu.Unlock()
	e.saveConfig()
	if wasRunning {
		e.Stop()
		_ = e.Start()
	} else {
		e.notify()
	}
}

func (e *Engine) SetMinimizeToTray(v bool) {
	e.mu.Lock()
	e.cfg.MinimizeToTray = v
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

func (e *Engine) SetAutoStartOnLogin(v bool) error {
	if err := autostart.SetEnabled(v); err != nil {
		return err
	}
	e.mu.Lock()
	e.cfg.AutoStartOnLogin = v
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
	return nil
}

func (e *Engine) AutoStartOnLogin() bool {
	return autostart.IsEnabled()
}

func (e *Engine) SetAutoCleanStaging(v bool) {
	e.mu.Lock()
	e.cfg.AutoCleanStaging = v
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

func (e *Engine) ClearStagingCache() error {
	return e.clipMgr.CleanStaging(0)
}

func (e *Engine) TriggerDiscovery() {
	if e.discovery != nil {
		e.discovery.Trigger()
	}
}

func (e *Engine) SetDarkTheme(dark bool) {
	e.mu.Lock()
	e.cfg.DarkTheme = dark
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

func (e *Engine) SetLanguage(lang string) {
	e.mu.Lock()
	e.cfg.Language = lang
	e.mu.Unlock()
	e.saveConfig()
	e.notify()
}

func (e *Engine) tryAutoConnectDiscovered(found []snet.DiscoveredPeer) {
	e.mu.Lock()
	if !e.running {
		e.mu.Unlock()
		return
	}
	known := make(map[string]bool, len(e.cfg.KnownPeers))
	for _, kp := range e.cfg.KnownPeers {
		if kp.AutoConnect {
			known[kp.DeviceID] = true
		}
	}
	var toDial []snet.DiscoveredPeer
	for _, d := range found {
		if !known[d.DeviceID] {
			continue
		}
		if _, already := e.peers[d.DeviceID]; already {
			continue
		}
		if e.dialingPeers[d.DeviceID] || e.suppressedAutoPeers[d.DeviceID] {
			continue
		}
		// Tie-breaker: only the peer with lexicographically smaller DeviceID dials
		// automatically, preventing simultaneous duplicate crossed connections.
		if e.cfg.DeviceID < d.DeviceID {
			e.dialingPeers[d.DeviceID] = true
			toDial = append(toDial, d)
		}
	}
	e.mu.Unlock()

	for _, target := range toDial {
		t := target
		go func() {
			addr := fmt.Sprintf("%s:%d", t.Address, t.Port)
			e.dialPeerOnce(context.Background(), addr)
			e.mu.Lock()
			delete(e.dialingPeers, t.DeviceID)
			e.mu.Unlock()
		}()
	}
}

func (e *Engine) upsertKnownPeerLocked(kp config.KnownPeer) {
	for i := range e.cfg.KnownPeers {
		if e.cfg.KnownPeers[i].DeviceID == kp.DeviceID {
			e.cfg.KnownPeers[i].DeviceName = kp.DeviceName
			if kp.OS != "" {
				e.cfg.KnownPeers[i].OS = kp.OS
			}
			if kp.LastAddr != "" {
				e.cfg.KnownPeers[i].LastAddr = kp.LastAddr
			}
			return
		}
	}
	e.cfg.KnownPeers = append(e.cfg.KnownPeers, kp)
}

func (e *Engine) ForgetPeer(deviceID string) {
	e.mu.Lock()
	// New slice: in-place filtering would mutate arrays shared with config copies.
	filtered := make([]config.KnownPeer, 0, len(e.cfg.KnownPeers))
	for _, kp := range e.cfg.KnownPeers {
		if kp.DeviceID != deviceID {
			filtered = append(filtered, kp)
		}
	}
	e.cfg.KnownPeers = filtered
	e.suppressedAutoPeers[deviceID] = true
	p := e.peers[deviceID]
	e.mu.Unlock()
	e.saveConfig()
	if p != nil {
		_ = p.Send(protocol.MsgDisconnect, nil)
		time.Sleep(20 * time.Millisecond)
		p.Close()
	}
	e.notify()
}

func (e *Engine) SetPeerAutoConnect(deviceID string, enabled bool) {
	e.mu.Lock()
	for i := range e.cfg.KnownPeers {
		if e.cfg.KnownPeers[i].DeviceID == deviceID {
			e.cfg.KnownPeers[i].AutoConnect = enabled
		}
	}
	if enabled {
		delete(e.suppressedAutoPeers, deviceID)
	}
	e.mu.Unlock()
	e.saveConfig()
	if enabled {
		e.tryAutoConnectDiscovered(e.discovery.Peers())
	}
	e.notify()
}

func (e *Engine) DisconnectPeer(deviceID string) {
	e.mu.Lock()
	p := e.peers[deviceID]
	e.cfg.HostAddress = ""
	e.suppressedAutoPeers[deviceID] = true
	e.mu.Unlock()
	e.saveConfig()

	if p != nil {
		_ = p.Send(protocol.MsgDisconnect, nil)
		time.Sleep(30 * time.Millisecond)
		p.Close()
	}
}

func (e *Engine) MoveScreen(deviceID string, x, y float64, snap bool) {
	e.topo.MoveScreen(deviceID, x, y, snap)
	e.persistTopology()
	e.broadcastTopology()
	e.notify()
}

func (e *Engine) PlaceScreenRelative(targetID, anchorID string, edge topology.Edge) {
	e.topo.PlaceRelative(targetID, anchorID, edge)
	e.persistTopology()
	e.broadcastTopology()
	e.notify()
}

func (e *Engine) handleRemoteFocusChange(targetID string) {
	e.mu.Lock()
	if !e.cfg.UnifiedKeyboard || e.cursorLocked {
		e.mu.Unlock()
		return
	}
	localID := e.cfg.DeviceID
	if targetID != localID && e.peers[targetID] == nil {
		e.mu.Unlock()
		return
	}
	e.kbdTargetID = targetID
	pointerOnLocal := e.activeScreenID == localID
	e.mu.Unlock()

	if pointerOnLocal && e.inputBackend != nil {
		if err := e.inputBackend.SetKeyboardGrabbed(targetID != localID); err != nil {
			log.Printf("[suture] SetKeyboardGrabbed(%v) error: %v", targetID != localID, err)
		}
	}
}

func (e *Engine) SetUnifiedKeyboard(enabled bool) {
	e.mu.Lock()
	e.cfg.UnifiedKeyboard = enabled
	localID := e.cfg.DeviceID
	if !enabled {
		e.kbdTargetID = localID
	}
	e.mu.Unlock()
	if !enabled && e.inputBackend != nil {
		_ = e.inputBackend.SetKeyboardGrabbed(false)
	}
	e.saveConfig()
	e.notify()
}

func (e *Engine) ToggleCursorLock() {
	e.mu.Lock()
	e.cursorLocked = !e.cursorLocked
	locked := e.cursorLocked
	if locked {
		e.kbdTargetID = e.cfg.DeviceID
	}
	e.mu.Unlock()
	if locked && e.inputBackend != nil {
		_ = e.inputBackend.SetKeyboardGrabbed(false)
	}
	e.notify()
}

func (e *Engine) SuperHub() *clipboard.SuperHub {
	return e.superHub
}

func (e *Engine) ClipboardManager() *clipboard.Manager {
	return e.clipMgr
}

func (e *Engine) ClipboardBridge() *clipboard.MyGoBridge {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.clipBridge
}

func (e *Engine) Snapshot() Snapshot {
	ips := e.localIPs()
	e.mu.RLock()
	peers := make([]PeerStatus, 0, len(e.peers))
	for _, p := range e.peers {
		peers = append(peers, PeerStatus{
			DeviceID:    p.DeviceID,
			DeviceName:  p.DeviceName,
			OS:          p.OS,
			RemoteAddr:  p.RemoteAddr,
			Fingerprint: p.Fingerprint,
			Width:       p.Width,
			Height:      p.Height,
			Active:      p.DeviceID == e.activeScreenID,
		})
	}
	snap := Snapshot{
		Running:        e.running,
		Role:           e.cfg.Role,
		DeviceID:       e.cfg.DeviceID,
		DeviceName:     e.cfg.DeviceName,
		ListenPort:     e.cfg.ListenPort,
		HostAddress:    e.cfg.HostAddress,
		LocalIPs:       ips,
		Fingerprint:    e.identity.Fingerprint,
		ActiveScreenID: e.activeScreenID,
		CursorLocked:   e.cursorLocked,
		InputError:     e.inputErr,
		InputAccess:    e.inputAccess,
		LastError:      e.lastErr,
		Peers:          peers,
		KnownPeers:     append([]config.KnownPeer(nil), e.cfg.KnownPeers...),
		HistoryError:   e.historyErr,
	}
	e.mu.RUnlock()
	// These have locks of their own. Waiting for them with e.mu held would
	// stall the pointer.
	snap.Discovered = e.discovery.Peers()
	snap.Screens = e.topo.Screens()
	snap.Transfers = e.clipMgr.Transfers()
	snap.HubItems = e.superHub.Items()
	return snap
}

func (e *Engine) persistTopology() {
	e.mu.Lock()
	e.cfg.Screens = e.topo.ExportPlacements()
	e.mu.Unlock()
	e.saveConfig()
}

func (e *Engine) saveConfig() {
	e.mu.RLock()
	cfg := cloneConfig(e.cfg)
	path := e.cfgPath
	e.mu.RUnlock()
	// Serialize writers so concurrent saves never interleave in the file.
	e.saveMu.Lock()
	defer e.saveMu.Unlock()
	_ = config.Save(path, cfg)
}

// cloneConfig copies cfg including its slices, which are otherwise shared
// with the live config and mutated in place under e.mu.
func cloneConfig(c *config.Config) *config.Config {
	cp := *c
	cp.KnownPeers = append([]config.KnownPeer(nil), c.KnownPeers...)
	cp.Screens = append([]config.ScreenPlacement(nil), c.Screens...)
	return &cp
}

// localIPs caches the interface scan: Snapshot runs on every UI redraw, and a
// scan can take a while, so it runs in the background.
func (e *Engine) localIPs() []string {
	e.ipMu.Lock()
	defer e.ipMu.Unlock()
	if !e.ipScan && time.Since(e.ipsAt) > 5*time.Second {
		e.ipScan = true
		go func() {
			ips := snet.LocalIPv4Addresses()
			e.ipMu.Lock()
			changed := !slices.Equal(ips, e.ips)
			e.ips, e.ipsAt, e.ipScan = ips, time.Now(), false
			e.ipMu.Unlock()
			if changed {
				e.notify()
			}
		}()
	}
	return append([]string(nil), e.ips...)
}

func (e *Engine) SetOnChange(fn func()) {
	e.mu.Lock()
	e.onChange = fn
	e.mu.Unlock()
}

// SetOnRefused sets what is called, on any goroutine, when something copied
// here cannot be offered to other devices.
func (e *Engine) SetOnRefused(fn func(err error)) {
	e.mu.Lock()
	e.refused = fn
	e.mu.Unlock()
}

func (e *Engine) notify() {
	e.mu.RLock()
	fn := e.onChange
	e.mu.RUnlock()
	if fn != nil {
		fn()
	}
}
