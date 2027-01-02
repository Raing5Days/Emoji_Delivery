//go:build !windows

package winpaste

import (
	"errors"
	"time"
)

// ErrNoExternalTarget reports that no external destination window was active to receive Ctrl+V.
var ErrNoExternalTarget = errors.New("winpaste: no external target window")

// Supported reports whether synthetic Ctrl+V auto-paste is implemented on this target.
func Supported() bool { return false }

// CaptureTargetWindow returns 0 outside Windows.
func CaptureTargetWindow() uintptr { return 0 }

// PasteToWindow is a no-op outside Windows.
func PasteToWindow(_ uintptr, _ time.Duration) error { return nil }

// SendCtrlV is a no-op outside Windows.
func SendCtrlV() error { return nil }

// ActivateWindow is a no-op outside Windows.
func ActivateWindow(_ uintptr) bool { return false }
