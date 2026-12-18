package net

import (
	"context"
	"encoding/json"
	"fmt"
	stdnet "net"
	"sync"
	"time"
)

// DiscoveredPeer represents a Suture instance announced on the local network.
type DiscoveredPeer struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	OS         string    `json:"os"`
	Role       string    `json:"role"`
	Port       int       `json:"port"`
	Address    string    `json:"address"`
	LastSeen   time.Time `json:"-"`
}

type beaconPacket struct {
	Magic      string `json:"magic"`
	Kind       string `json:"kind,omitempty"` // "announce" or "probe"
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	OS         string `json:"os"`
	Role       string `json:"role"`
	Port       int    `json:"port"`
}

const (
	discoveryMagic     = "SUTURE_BEACON_V1"
	multicastGroupAddr = "239.255.248.1"
)

// Discovery broadcasts, multicasts, and listens for Suture peers across all
// active IPv4 subnets (Ethernet, Wi-Fi, and virtual/VPN adapters like 10.x.x.x).
type Discovery struct {
	mu        sync.RWMutex
	port      int
	self      beaconPacket
	peers     map[string]DiscoveredPeer
	onChange  func([]DiscoveredPeer)
	triggerCh chan struct{}
}

// NewDiscovery creates a LAN peer discovery service.
func NewDiscovery(discoveryPort int, deviceID, deviceName, osName, role string, listenPort int, onChange func([]DiscoveredPeer)) *Discovery {
	return &Discovery{
		port: discoveryPort,
		self: beaconPacket{
			Magic:      discoveryMagic,
			Kind:       "announce",
			DeviceID:   deviceID,
			DeviceName: deviceName,
			OS:         osName,
			Role:       role,
			Port:       listenPort,
		},
		peers:     make(map[string]DiscoveredPeer),
		onChange:  onChange,
		triggerCh: make(chan struct{}, 1),
	}
}

// UpdateSelf updates the advertised device name or role.
func (d *Discovery) UpdateSelf(deviceName, role string, listenPort int) {
	d.mu.Lock()
	d.self.DeviceName = deviceName
	d.self.Role = role
	d.self.Port = listenPort
	d.mu.Unlock()
	d.Trigger()
}

// Trigger immediately sends a discovery probe across all active IPv4 subnets.
func (d *Discovery) Trigger() {
	select {
	case d.triggerCh <- struct{}{}:
	default:
	}
}

// Peers returns a snapshot of currently visible LAN peers.
func (d *Discovery) Peers() []DiscoveredPeer {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]DiscoveredPeer, 0, len(d.peers))
	for _, p := range d.peers {
		out = append(out, p)
	}
	return out
}

// Start runs the UDP broadcast/multicast listener, broadcaster, and stale-peer pruner.
func (d *Discovery) Start(ctx context.Context) {
	go d.listenBroadcastLoop(ctx)
	go d.listenMulticastLoop(ctx)
	go d.broadcastLoop(ctx)
	go d.pruneLoop(ctx)
}

func (d *Discovery) handlePacket(buf []byte, remote *stdnet.UDPAddr, replyConn *stdnet.UDPConn) {
	var pkt beaconPacket
	if err := json.Unmarshal(buf, &pkt); err != nil || pkt.Magic != discoveryMagic {
		return
	}
	d.mu.Lock()
	if pkt.DeviceID == "" || pkt.DeviceID == d.self.DeviceID {
		d.mu.Unlock()
		return
	}
	selfPkt := d.self
	selfPkt.Kind = "announce"
	peer := DiscoveredPeer{
		DeviceID:   pkt.DeviceID,
		DeviceName: pkt.DeviceName,
		OS:         pkt.OS,
		Role:       pkt.Role,
		Port:       pkt.Port,
		Address:    remote.IP.String(),
		LastSeen:   time.Now(),
	}
	// Deduplicate by both DeviceID and Address:Port (removes stale entries if a peer
	// restarted with a new config/DeviceID on the same IP).
	for oldID, oldPeer := range d.peers {
		if oldID != pkt.DeviceID && oldPeer.Address == peer.Address && oldPeer.Port == peer.Port {
			delete(d.peers, oldID)
		}
	}
	prev, existed := d.peers[pkt.DeviceID]
	d.peers[pkt.DeviceID] = peer
	changed := !existed || prev.DeviceName != peer.DeviceName || prev.Address != peer.Address || prev.Role != peer.Role || prev.Port != peer.Port
	d.mu.Unlock()

	// If the remote peer sent a probe, immediately unicast our own announcement back!
	if pkt.Kind == "probe" && replyConn != nil {
		if data, err := json.Marshal(selfPkt); err == nil {
			_, _ = replyConn.WriteToUDP(data, &stdnet.UDPAddr{IP: remote.IP, Port: d.port})
		}
	}

	if changed && d.onChange != nil {
		d.onChange(d.Peers())
	}
}

func (d *Discovery) listenBroadcastLoop(ctx context.Context) {
	addr := &stdnet.UDPAddr{IP: stdnet.IPv4zero, Port: d.port}
	conn, err := stdnet.ListenUDP("udp4", addr)
	if err != nil {
		return
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	buf := make([]byte, 2048)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		d.handlePacket(buf[:n], remote, conn)
	}
}

func (d *Discovery) listenMulticastLoop(ctx context.Context) {
	maddr := &stdnet.UDPAddr{IP: stdnet.ParseIP(multicastGroupAddr), Port: d.port}
	conn, err := stdnet.ListenMulticastUDP("udp4", nil, maddr)
	if err != nil {
		return
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	buf := make([]byte, 2048)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		d.handlePacket(buf[:n], remote, nil)
	}
}

func (d *Discovery) broadcastLoop(ctx context.Context) {
	conn, err := stdnet.ListenUDP("udp4", &stdnet.UDPAddr{IP: stdnet.IPv4zero, Port: 0})
	if err != nil {
		return
	}
	defer conn.Close()

	ticker := time.NewTicker(1500 * time.Millisecond)
	defer ticker.Stop()

	sendBeacon := func(kind string) {
		d.mu.RLock()
		pkt := d.self
		d.mu.RUnlock()
		pkt.Kind = kind
		data, err := json.Marshal(pkt)
		if err != nil {
			return
		}

		// Collect every directed subnet broadcast address + global broadcast + multicast
		targets := subnetBroadcastTargets(d.port)
		targets = append(targets,
			&stdnet.UDPAddr{IP: stdnet.IPv4bcast, Port: d.port},
			&stdnet.UDPAddr{IP: stdnet.ParseIP(multicastGroupAddr), Port: d.port},
		)
		for _, dst := range targets {
			_, _ = conn.WriteToUDP(data, dst)
		}
	}

	sendBeacon("probe")
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.triggerCh:
			sendBeacon("probe")
		case <-ticker.C:
			sendBeacon("announce")
		}
	}
}

func subnetBroadcastTargets(port int) []*stdnet.UDPAddr {
	var out []*stdnet.UDPAddr
	seen := make(map[string]bool)

	ifaces, err := stdnet.Interfaces()
	if err != nil {
		return out
	}
	for _, iface := range ifaces {
		if iface.Flags&stdnet.FlagUp == 0 || iface.Flags&stdnet.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*stdnet.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || len(ipnet.Mask) != 4 {
				continue
			}
			bcast := make(stdnet.IP, 4)
			for i := 0; i < 4; i++ {
				bcast[i] = ip4[i] | ^ipnet.Mask[i]
			}
			key := bcast.String()
			if !seen[key] {
				seen[key] = true
				out = append(out, &stdnet.UDPAddr{IP: bcast, Port: port})
			}
		}
	}
	return out
}

func (d *Discovery) pruneLoop(ctx context.Context) {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-12 * time.Second)
			changed := false
			d.mu.Lock()
			for id, p := range d.peers {
				if p.LastSeen.Before(cutoff) {
					delete(d.peers, id)
					changed = true
				}
			}
			d.mu.Unlock()
			if changed && d.onChange != nil {
				d.onChange(d.Peers())
			}
		}
	}
}

// LocalIPv4Addresses returns non-loopback IPv4 addresses of this machine for display in UI.
func LocalIPv4Addresses() []string {
	var ips []string
	ifaces, err := stdnet.Interfaces()
	if err != nil {
		return ips
	}
	for _, iface := range ifaces {
		if iface.Flags&stdnet.FlagUp == 0 || iface.Flags&stdnet.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*stdnet.IPNet); ok {
				if ip4 := ipnet.IP.To4(); ip4 != nil {
					ips = append(ips, ip4.String())
				}
			}
		}
	}
	if len(ips) == 0 {
		ips = append(ips, fmt.Sprintf("127.0.0.1"))
	}
	return ips
}
