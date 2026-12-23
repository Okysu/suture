package protocol

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// ProtocolVersion is bumped on incompatible wire changes.
const ProtocolVersion = 1

// MaxFrameSize guards against malformed frames (16 MiB per frame; large files
// are streamed in 256 KiB chunks).
const MaxFrameSize = 16 * 1024 * 1024

// MsgType identifies the payload type of a Suture wire frame.
type MsgType uint8

const (
	MsgHello          MsgType = 1
	MsgHelloAck       MsgType = 2
	MsgHeartbeat      MsgType = 3
	MsgScreenInfo     MsgType = 4
	MsgScreenEnter    MsgType = 5
	MsgScreenLeave    MsgType = 6
	MsgDisconnect     MsgType = 7 // Graceful manual disconnect (suppress client auto-reconnect)
	MsgFocusChange    MsgType = 8 // Global active screen focus change (for Unified Keyboard routing)
	MsgMouseMove      MsgType = 10
	MsgMouseMoveRel   MsgType = 11
	MsgMouseButton    MsgType = 12
	MsgMouseWheel     MsgType = 13
	MsgKeyEvent       MsgType = 14
	MsgClipOffer      MsgType = 20 // Lazy Transfer: broadcast MIME metadata only
	MsgClipRequest    MsgType = 21 // Lazy Transfer: target pressed Ctrl+V / requested MIME
	MsgClipChunk      MsgType = 22 // Streaming payload chunk (images, text, files)
	MsgClipError      MsgType = 23 // Transfer failed / expired
	MsgHubSync        MsgType = 30 // SuperHub (中转站) item metadata broadcast
	MsgHubRemove      MsgType = 31 // SuperHub item removed
	MsgHubRequest     MsgType = 32 // SuperHub lazy download request
	MsgTopologyUpdate MsgType = 40 // Host broadcasts updated screen arrangement

	// Files travel over data connections, which start with MsgDataHello
	// instead of MsgHello. Only peers with CapData know them.
	MsgDataOpen  MsgType = 50 // Receiver asks for an offer's files
	MsgDataReady MsgType = 51 // Sender waits for the receiver to connect
	MsgDataHello MsgType = 52 // First frame of a data connection
	MsgDataGet   MsgType = 53 // Asks for a range of a file
	MsgDataHead  MsgType = 54 // Answers MsgDataGet; the raw bytes follow
)

// CapData means a device can send files over data connections.
const CapData = "data1"

// Hello is sent immediately after TLS handshake to identify a device.
type Hello struct {
	Version    int    `json:"version"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	PIN        string `json:"pin,omitempty"`

	Caps []string `json:"caps,omitempty"`
}

// HelloAck confirms connection acceptance and returns host metadata.
type HelloAck struct {
	Accepted   bool   `json:"accepted"`
	Reason     string `json:"reason,omitempty"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	OS         string `json:"os"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`

	Caps []string `json:"caps,omitempty"`
}

// ScreenInfo updates a peer's resolution or device name dynamically.
type ScreenInfo struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}

// ScreenEnter instructs a client that the shared cursor has entered its screen
// at normalized coordinates (NormX, NormY in [0.0, 1.0]) or pixel (X, Y).
type ScreenEnter struct {
	X          int32   `json:"x"`
	Y          int32   `json:"y"`
	NormX      float64 `json:"norm_x"`
	NormY      float64 `json:"norm_y"`
	Modifiers  uint32  `json:"modifiers"`
	SequenceID uint64  `json:"seq_id"`
}

// ScreenLeave notifies a client that the cursor has left its screen.
type ScreenLeave struct {
	SequenceID uint64 `json:"seq_id"`
}

// FocusChange broadcasts which device currently holds global user focus so any
// peer with Unified Keyboard enabled routes its keyboard to TargetDeviceID.
type FocusChange struct {
	TargetDeviceID string `json:"target_device_id"`
}

// MouseMove encodes absolute cursor position on the active remote screen.
// Compact binary encoding (8 bytes) for minimal KVM latency.
type MouseMove struct {
	X int32
	Y int32
}

// MouseMoveRel encodes relative pointer delta (dx, dy) for smooth gaming / grab mode.
type MouseMoveRel struct {
	DX int32
	DY int32
}

// MouseButton encodes a press or release of a mouse button.
// Button: 1=Left, 2=Middle, 3=Right, 4=Back(X1), 5=Forward(X2).
type MouseButton struct {
	Button uint8
	Down   bool
}

// MouseWheel encodes scroll wheel deltas (standard 120 units per notch).
type MouseWheel struct {
	DX int32
	DY int32
}

// KeyEvent encodes a keyboard press or release using Suture's cross-platform VirtualKey.
type KeyEvent struct {
	Key       VirtualKey
	ScanCode  uint32
	Modifiers uint32
	Down      bool
	Repeat    bool
}

// FileMeta describes a single file offered via Lazy Clipboard or SuperHub.
type FileMeta struct {
	RelPath string `json:"rel_path"` // Relative path (preserves folder structure)
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	IsDir   bool   `json:"is_dir"`
	ModTime int64  `json:"mod_time"`
}

// ClipOffer is broadcast whenever a device copies something.
// Only lightweight metadata (MIME types, sizes, preview, file list) is sent;
// actual payload bytes are fetched lazily on paste unless InlineData is set
// for tiny text snippets.
type ClipOffer struct {
	OfferID      string     `json:"offer_id"`
	SourceDevice string     `json:"source_device"`
	SourceName   string     `json:"source_name"`
	Timestamp    int64      `json:"timestamp"`
	Formats      []string   `json:"formats"` // e.g., "text/plain", "image/png", "text/uri-list"
	TotalSize    int64      `json:"total_size"`
	PreviewText  string     `json:"preview_text,omitempty"`
	Files        []FileMeta `json:"files,omitempty"`
	InlineFormat string     `json:"inline_format,omitempty"`
	InlineData   []byte     `json:"inline_data,omitempty"` // Optional eager payload for tiny text
	Unrecorded   bool       `json:"unrecorded,omitempty"`  // Keep it out of clipboard histories
}

// ClipRequest asks the source device to stream a specific MIME format (or file)
// for a previously offered clipboard item.
type ClipRequest struct {
	RequestID string `json:"request_id"`
	OfferID   string `json:"offer_id"`
	Format    string `json:"format"`
	FileIndex int    `json:"file_index"` // Used when Format == "text/uri-list"
}

// ClipChunk carries a chunk of lazy-transferred clipboard or SuperHub data.
type ClipChunk struct {
	RequestID string `json:"request_id"`
	OfferID   string `json:"offer_id"`
	Format    string `json:"format"`
	FileIndex int    `json:"file_index"`
	FileName  string `json:"file_name,omitempty"`
	Offset    int64  `json:"offset"`
	TotalSize int64  `json:"total_size"`
	EOF       bool   `json:"eof"`
	Data      []byte `json:"data"`
}

// ClipError reports why a lazy transfer request could not be fulfilled.
type ClipError struct {
	RequestID string `json:"request_id"`
	OfferID   string `json:"offer_id"`
	Message   string `json:"message"`
	Code      string `json:"code,omitempty"`
}

// Codes of a ClipError that answers a DataOpen, whose token is its RequestID.
const (
	ClipErrCanceled = "canceled"
	ClipErrNoRoute  = "no-route" // the sender could not connect to the receiver
)

// DataOpen asks for the files of an offer. The device that dialed the main
// connection dials the data connections too, as only that way is known to be
// open; the token shows which transfer they belong to.
type DataOpen struct {
	Token   string `json:"token"`
	OfferID string `json:"offer_id"`
	Streams int    `json:"streams"`
	Format  string `json:"format,omitempty"` // of content that is not files, such as an image
	Bytes   int64  `json:"bytes"`            // still missing at the receiver
}

// DataReady answers DataOpen when the receiver is to dial.
type DataReady struct {
	Token string `json:"token"`
}

// DataHello starts a data connection.
type DataHello struct {
	Token string `json:"token"`
}

// DataGet asks for Length bytes of a file of the offer.
type DataGet struct {
	FileIndex int   `json:"file"`
	Offset    int64 `json:"offset"`
	Length    int64 `json:"length"`
}

// DataHead comes before the bytes asked for, or says why there are none.
type DataHead struct {
	Size  int64  `json:"size,omitempty"` // of the content, when DataOpen named a format
	Error string `json:"error,omitempty"`
}

// HubItemMeta describes an item pinned in the Huawei-style SuperHub (中转站).
type HubItemMeta struct {
	ItemID       string     `json:"item_id"`
	SourceDevice string     `json:"source_device"`
	SourceName   string     `json:"source_name"`
	Kind         string     `json:"kind"` // "text", "image", "files"
	Title        string     `json:"title"`
	Preview      string     `json:"preview"`
	MIME         string     `json:"mime"`
	TotalSize    int64      `json:"total_size"`
	Files        []FileMeta `json:"files,omitempty"`
	CreatedAt    int64      `json:"created_at"`
	Pinned       bool       `json:"pinned"`
}

// HubRemove notifies peers to remove an item from the SuperHub.
type HubRemove struct {
	ItemID string `json:"item_id"`
}

// Frame is a raw protocol message on the wire:
// [1 byte MsgType][4 bytes big-endian payload length][payload bytes]
type Frame struct {
	Type    MsgType
	Payload []byte
}

// WriteFrame writes a single length-prefixed frame to w.
func WriteFrame(w io.Writer, msgType MsgType, payload []byte) error {
	if len(payload) > MaxFrameSize {
		return fmt.Errorf("protocol: frame too large (%d > %d)", len(payload), MaxFrameSize)
	}
	var hdr [5]byte
	hdr[0] = byte(msgType)
	binary.BigEndian.PutUint32(hdr[1:5], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := w.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

// ReadFrame reads a single length-prefixed frame from r.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	msgType := MsgType(hdr[0])
	length := binary.BigEndian.Uint32(hdr[1:5])
	if length > MaxFrameSize {
		return Frame{}, fmt.Errorf("protocol: incoming frame exceeds limit (%d > %d)", length, MaxFrameSize)
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return Frame{}, err
		}
	}
	return Frame{Type: msgType, Payload: payload}, nil
}

// WriteJSON encodes v as JSON and writes it as a frame.
func WriteJSON(w io.Writer, msgType MsgType, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return WriteFrame(w, msgType, b)
}

// DecodeJSON unmarshals a frame's payload into dst.
func DecodeJSON(payload []byte, dst any) error {
	return json.Unmarshal(payload, dst)
}

// Fast binary codecs for high-frequency input events (zero JSON overhead on the hot path!).

func EncodeMouseMove(m MouseMove) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint32(b[0:4], uint32(m.X))
	binary.BigEndian.PutUint32(b[4:8], uint32(m.Y))
	return b
}

func DecodeMouseMove(b []byte) (MouseMove, error) {
	if len(b) < 8 {
		return MouseMove{}, errors.New("protocol: short MouseMove")
	}
	return MouseMove{
		X: int32(binary.BigEndian.Uint32(b[0:4])),
		Y: int32(binary.BigEndian.Uint32(b[4:8])),
	}, nil
}

func EncodeMouseMoveRel(m MouseMoveRel) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint32(b[0:4], uint32(m.DX))
	binary.BigEndian.PutUint32(b[4:8], uint32(m.DY))
	return b
}

func DecodeMouseMoveRel(b []byte) (MouseMoveRel, error) {
	if len(b) < 8 {
		return MouseMoveRel{}, errors.New("protocol: short MouseMoveRel")
	}
	return MouseMoveRel{
		DX: int32(binary.BigEndian.Uint32(b[0:4])),
		DY: int32(binary.BigEndian.Uint32(b[4:8])),
	}, nil
}

func EncodeMouseButton(m MouseButton) []byte {
	var down byte
	if m.Down {
		down = 1
	}
	return []byte{m.Button, down}
}

func DecodeMouseButton(b []byte) (MouseButton, error) {
	if len(b) < 2 {
		return MouseButton{}, errors.New("protocol: short MouseButton")
	}
	return MouseButton{Button: b[0], Down: b[1] != 0}, nil
}

func EncodeMouseWheel(m MouseWheel) []byte {
	b := make([]byte, 8)
	binary.BigEndian.PutUint32(b[0:4], uint32(m.DX))
	binary.BigEndian.PutUint32(b[4:8], uint32(m.DY))
	return b
}

func DecodeMouseWheel(b []byte) (MouseWheel, error) {
	if len(b) < 8 {
		return MouseWheel{}, errors.New("protocol: short MouseWheel")
	}
	return MouseWheel{
		DX: int32(binary.BigEndian.Uint32(b[0:4])),
		DY: int32(binary.BigEndian.Uint32(b[4:8])),
	}, nil
}

func EncodeKeyEvent(k KeyEvent) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint16(b[0:2], uint16(k.Key))
	binary.BigEndian.PutUint32(b[2:6], k.ScanCode)
	binary.BigEndian.PutUint32(b[6:10], k.Modifiers)
	if k.Down {
		b[10] = 1
	}
	if k.Repeat {
		b[11] = 1
	}
	return b
}

func DecodeKeyEvent(b []byte) (KeyEvent, error) {
	if len(b) < 12 {
		return KeyEvent{}, errors.New("protocol: short KeyEvent")
	}
	return KeyEvent{
		Key:       VirtualKey(binary.BigEndian.Uint16(b[0:2])),
		ScanCode:  binary.BigEndian.Uint32(b[2:6]),
		Modifiers: binary.BigEndian.Uint32(b[6:10]),
		Down:      b[10] != 0,
		Repeat:    b[11] != 0,
	}, nil
}
