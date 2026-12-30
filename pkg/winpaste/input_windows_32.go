//go:build windows && (386 || arm)

package winpaste

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// keyboardInput matches Win32 INPUT (28 bytes on 32-bit Windows):
// DWORD type (4) + KEYBDINPUT (20) + MOUSEINPUT tail pad (4).
type keyboardInput struct {
	inputType uint32
	ki        keybdInput
	_         [4]byte
}
