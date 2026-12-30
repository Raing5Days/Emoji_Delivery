//go:build windows && (amd64 || arm64)

package winpaste

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	_           uint32 // align dwExtraInfo to 8 bytes on 64-bit Windows
	dwExtraInfo uintptr
}

// keyboardInput matches Win32 INPUT (40 bytes on amd64/arm64):
// DWORD type (4) + union alignment pad (4) + KEYBDINPUT (24) + MOUSEINPUT tail pad (8).
type keyboardInput struct {
	inputType uint32
	_         uint32
	ki        keybdInput
	_         [8]byte
}
