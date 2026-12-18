package protocol

import (
	"bytes"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	mv := MouseMove{X: 1920, Y: 1080}
	if err := WriteFrame(&buf, MsgMouseMove, EncodeMouseMove(mv)); err != nil {
		t.Fatalf("WriteFrame: %v", err)
	}
	ke := KeyEvent{Key: KeyC, ScanCode: 46, Modifiers: ModCtrl, Down: true}
	if err := WriteFrame(&buf, MsgKeyEvent, EncodeKeyEvent(ke)); err != nil {
		t.Fatalf("WriteFrame key: %v", err)
	}

	f1, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame 1: %v", err)
	}
	if f1.Type != MsgMouseMove {
		t.Fatalf("got type %v want %v", f1.Type, MsgMouseMove)
	}
	gotMV, err := DecodeMouseMove(f1.Payload)
	if err != nil || gotMV != mv {
		t.Fatalf("got %+v (%v) want %+v", gotMV, err, mv)
	}

	f2, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame 2: %v", err)
	}
	gotKE, err := DecodeKeyEvent(f2.Payload)
	if err != nil || gotKE != ke {
		t.Fatalf("got %+v (%v) want %+v", gotKE, err, ke)
	}
}

func TestKeymapCrossOS(t *testing.T) {
	if got := FromWindowsVK('C'); got != KeyC {
		t.Fatalf("FromWindowsVK('C') = %v", got)
	}
	if got := ToX11KeySym(KeyC); got != 'c' {
		t.Fatalf("ToX11KeySym(KeyC) = %#x", got)
	}
	if got := FromX11KeySym(0xFFE3); got != KeyCtrlLeft {
		t.Fatalf("FromX11KeySym(Ctrl_L) = %v", got)
	}
	if got := ToWindowsVK(KeyCtrlLeft); got != 0xA2 && got != 0x11 {
		t.Fatalf("ToWindowsVK(KeyCtrlLeft) = %#x", got)
	}
}
