//go:build windows

package winpaste

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestKeyboardInputWin32ABISizeAndOffsets(t *testing.T) {
	var ev keyboardInput
	gotSize := unsafe.Sizeof(ev)

	if runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64" {
		if gotSize != 40 {
			t.Fatalf("64-bit Win32 INPUT must be 40 bytes, got %d", gotSize)
		}
		if off := unsafe.Offsetof(ev.inputType); off != 0 {
			t.Fatalf("inputType offset = %d, want 0", off)
		}
		if off := unsafe.Offsetof(ev.ki); off != 8 {
			t.Fatalf("ki union offset = %d, want 8", off)
		}
		if off := unsafe.Offsetof(ev.ki) + unsafe.Offsetof(ev.ki.wVk); off != 8 {
			t.Fatalf("ki.wVk offset = %d, want 8", off)
		}
		if off := unsafe.Offsetof(ev.ki) + unsafe.Offsetof(ev.ki.wScan); off != 10 {
			t.Fatalf("ki.wScan offset = %d, want 10", off)
		}
		if off := unsafe.Offsetof(ev.ki) + unsafe.Offsetof(ev.ki.dwFlags); off != 12 {
			t.Fatalf("ki.dwFlags offset = %d, want 12", off)
		}
		if off := unsafe.Offsetof(ev.ki) + unsafe.Offsetof(ev.ki.time); off != 16 {
			t.Fatalf("ki.time offset = %d, want 16", off)
		}
		if off := unsafe.Offsetof(ev.ki) + unsafe.Offsetof(ev.ki.dwExtraInfo); off != 24 {
			t.Fatalf("ki.dwExtraInfo offset = %d, want 24", off)
		}
	} else {
		if gotSize != 28 {
			t.Fatalf("32-bit Win32 INPUT must be 28 bytes, got %d", gotSize)
		}
		if off := unsafe.Offsetof(ev.ki); off != 4 {
			t.Fatalf("32-bit ki offset = %d, want 4", off)
		}
	}
}

func TestMakeKeyEventPopulatesHardwareScanCodes(t *testing.T) {
	ctrlDown := makeKeyEvent(vkLControl, false)
	if ctrlDown.inputType != inputKeyboard || ctrlDown.ki.wVk != vkLControl || ctrlDown.ki.dwFlags != 0 {
		t.Fatalf("unexpected ctrlDown event: %+v", ctrlDown)
	}
	if ctrlDown.ki.wScan == 0 {
		t.Fatal("expected non-zero hardware scan code for VK_LCONTROL")
	}

	vUp := makeKeyEvent(vkV, true)
	if vUp.inputType != inputKeyboard || vUp.ki.wVk != vkV || vUp.ki.dwFlags != keyeventfKeyUp {
		t.Fatalf("unexpected vUp event: %+v", vUp)
	}
	if vUp.ki.wScan == 0 {
		t.Fatal("expected non-zero hardware scan code for VK_V")
	}
}

func TestShellWindowClassFilter(t *testing.T) {
	for _, cls := range []string{"Shell_TrayWnd", "NotifyIconOverflowWindow", "Progman", "WorkerW", "TopLevelWindowForOverflowXamlIsland"} {
		if !isShellWindowClass(cls) {
			t.Fatalf("expected %q to be treated as shell chrome", cls)
		}
	}
	for _, cls := range []string{"WeChatMainWndForPC", "Chrome_WidgetWin_1", "Qt51514QWindowIcon", "Notepad"} {
		if isShellWindowClass(cls) {
			t.Fatalf("expected %q to be allowed as paste target", cls)
		}
	}
}

func TestActivateWindowRejectsZeroAndInvalidHandles(t *testing.T) {
	if ActivateWindow(0) {
		t.Fatal("expected ActivateWindow(0) to return false")
	}
	if ActivateWindow(0xDEADBEEF) {
		t.Fatal("expected ActivateWindow on non-existent HWND to return false")
	}
}
