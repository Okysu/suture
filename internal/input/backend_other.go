//go:build !linux && !windows && !darwin

package input

import (
	"context"

	"github.com/okysu/suture/internal/protocol"
)

type stubBackend struct{}

// NewBackend returns a stub input backend on unsupported platforms.
func NewBackend() (Backend, error) {
	return &stubBackend{}, nil
}

func (s *stubBackend) ScreenSize() (int, int)                             { return 1920, 1080 }
func (s *stubBackend) CursorPos() (int32, int32, error)                   { return 0, 0, nil }
func (s *stubBackend) Start(context.Context, func(CapturedEvent)) error   { return nil }
func (s *stubBackend) SetGrabbed(bool) error                              { return nil }
func (s *stubBackend) SetKeyboardGrabbed(bool) error                      { return nil }
func (s *stubBackend) WarpCursor(int32, int32) error                      { return nil }
func (s *stubBackend) InjectMouseMove(int32, int32) error                 { return nil }
func (s *stubBackend) InjectMouseRel(int32, int32) error                  { return nil }
func (s *stubBackend) InjectMouseButton(uint8, bool) error                { return nil }
func (s *stubBackend) InjectMouseWheel(int32, int32) error                { return nil }
func (s *stubBackend) InjectKey(protocol.KeyEvent) error                  { return nil }
func (s *stubBackend) ReleaseAllKeys()                                    {}
func (s *stubBackend) Close() error                                       { return nil }
