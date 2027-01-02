//go:build windows

package winpaste

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// ErrNoExternalTarget reports that no external destination window was active to receive Ctrl+V.
var ErrNoExternalTarget = errors.New("winpaste: no external target window")

var (
	user32                      = syscall.NewLazyDLL("user32.dll")
	kernel32                    = syscall.NewLazyDLL("kernel32.dll")
	dwmapi                      = syscall.NewLazyDLL("dwmapi.dll")
	procSendInput               = user32.NewProc("SendInput")
	procMapVirtualKeyW          = user32.NewProc("MapVirtualKeyW")
	procGetAsyncKeyState        = user32.NewProc("GetAsyncKeyState")
	procGetForegroundWindow     = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop        = user32.NewProc("BringWindowToTop")
	procShowWindow              = user32.NewProc("ShowWindow")
	procSetWindowPos            = user32.NewProc("SetWindowPos")
	procSetActiveWindow         = user32.NewProc("SetActiveWindow")
	procSwitchToThisWindow      = user32.NewProc("SwitchToThisWindow")
	procIsWindow                = user32.NewProc("IsWindow")
	procIsWindowVisible         = user32.NewProc("IsWindowVisible")
	procIsIconic                = user32.NewProc("IsIconic")
	procGetWindow               = user32.NewProc("GetWindow")
	procGetTopWindow            = user32.NewProc("GetTopWindow")
	procGetWindowThreadProcID   = user32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW           = user32.NewProc("GetClassNameW")
	procGetWindowLongPtrW       = user32.NewProc("GetWindowLongPtrW")
	procGetWindowLongW          = user32.NewProc("GetWindowLongW")
	procAttachThreadInput       = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadID      = kernel32.NewProc("GetCurrentThreadId")
	procDwmGetWindowAttribute   = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	inputKeyboard  = 1
	keyeventfKeyUp = 0x0002

	mapvkVKToVSC = 0

	vkLShift   = 0xA0
	vkRShift   = 0xA1
	vkLControl = 0xA2
	vkRControl = 0xA3
	vkLMenu    = 0xA4
	vkRMenu    = 0xA5
	vkLWin     = 0x5B
	vkRWin     = 0x5C
	vkV        = 0x56

	gwHwndNext = 2

	swShow    = 5
	swRestore = 9

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpShowWindow = 0x0040

	gwlExStyle     = ^uintptr(19) // -20 (GWL_EXSTYLE)
	wsExToolWindow = 0x00000080
	wsExNoActivate = 0x08000000

	dwmwaCloaked = 14
)

var (
	selfPID       = uint32(os.Getpid())
	hwndTopMost   = ^uintptr(0) // (HWND)-1
	hwndNoTopMost = ^uintptr(1) // (HWND)-2
)

// Supported reports whether synthetic Ctrl+V auto-paste into the foreground chat window is available.
func Supported() bool { return true }

// CaptureTargetWindow returns the best external top-level HWND to paste into.
// If the current foreground window is an external app (e.g. WeChat, QQ, Feishu), it returns that;
// if the foreground window is the taskbar/tray or our own process, it walks Z-order to find the
// topmost visible normal external window behind it.
func CaptureTargetWindow() uintptr {
	fg, _, _ := procGetForegroundWindow.Call()
	if isValidPasteTarget(fg) {
		return fg
	}
	hwnd, _, _ := procGetTopWindow.Call(0)
	for steps := 0; hwnd != 0 && steps < 256; steps++ {
		if isValidPasteTarget(hwnd) {
			return hwnd
		}
		hwnd, _, _ = procGetWindow.Call(hwnd, gwHwndNext)
	}
	return 0
}

// PasteToWindow waits settleDelay for clipboard/hide transitions, verifies or restores focus to
// an external destination window, and sends a clean Ctrl+V keystroke sequence.
func PasteToWindow(target uintptr, settleDelay time.Duration) error {
	if settleDelay <= 0 {
		settleDelay = 60 * time.Millisecond
	}
	time.Sleep(settleDelay)

	fg, _, _ := procGetForegroundWindow.Call()
	if !isValidPasteTarget(fg) {
		if target == 0 || !isValidPasteTarget(target) {
			target = CaptureTargetWindow()
		}
		if target == 0 {
			return ErrNoExternalTarget
		}
		if !restoreForeground(target) {
			return ErrNoExternalTarget
		}
		time.Sleep(40 * time.Millisecond)
	}
	return SendCtrlV()
}

// SendCtrlV synthesizes a clean Ctrl+V keystroke into the currently active foreground window.
func SendCtrlV() error {
	waitForModifiersReleased(180 * time.Millisecond)

	// Release any lingering Alt/Shift/Win modifiers so the target receives pure Ctrl+V.
	var release []keyboardInput
	for _, vk := range []uint16{vkLMenu, vkRMenu, vkLShift, vkRShift, vkLWin, vkRWin} {
		if isKeyDown(vk) {
			release = append(release, makeKeyEvent(vk, true))
		}
	}
	if len(release) > 0 {
		if err := sendInputs(release); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Send Ctrl down -> V down -> V up -> Ctrl up with short inter-event delays so
	// Electron (NTQQ/Feishu), Qt (WeChat 4.x) and Win32 message queues register the chord reliably.
	if err := sendInputs([]keyboardInput{makeKeyEvent(vkLControl, false)}); err != nil {
		return err
	}
	time.Sleep(15 * time.Millisecond)

	if err := sendInputs([]keyboardInput{makeKeyEvent(vkV, false)}); err != nil {
		_ = sendInputs([]keyboardInput{makeKeyEvent(vkLControl, true)})
		return err
	}
	time.Sleep(20 * time.Millisecond)

	if err := sendInputs([]keyboardInput{makeKeyEvent(vkV, true)}); err != nil {
		_ = sendInputs([]keyboardInput{makeKeyEvent(vkLControl, true)})
		return err
	}
	time.Sleep(10 * time.Millisecond)

	return sendInputs([]keyboardInput{makeKeyEvent(vkLControl, true)})
}

func makeKeyEvent(vk uint16, keyUp bool) keyboardInput {
	scan, _, _ := procMapVirtualKeyW.Call(uintptr(vk), mapvkVKToVSC)
	var flags uint32
	if keyUp {
		flags = keyeventfKeyUp
	}
	return keyboardInput{
		inputType: inputKeyboard,
		ki: keybdInput{
			wVk:     vk,
			wScan:   uint16(scan),
			dwFlags: flags,
		},
	}
}

func sendInputs(events []keyboardInput) error {
	if len(events) == 0 {
		return nil
	}
	ret, _, err := procSendInput.Call(
		uintptr(len(events)),
		uintptr(unsafe.Pointer(&events[0])),
		unsafe.Sizeof(events[0]),
	)
	if ret != uintptr(len(events)) {
		if err != nil && err != syscall.Errno(0) {
			return fmt.Errorf("SendInput sent %d/%d: %w", ret, len(events), err)
		}
		return fmt.Errorf("SendInput sent %d/%d", ret, len(events))
	}
	return nil
}

func isKeyDown(vk uint16) bool {
	state, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return (uint16(state) & 0x8000) != 0
}

func waitForModifiersReleased(timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !isKeyDown(vkLMenu) && !isKeyDown(vkRMenu) &&
			!isKeyDown(vkLShift) && !isKeyDown(vkRShift) &&
			!isKeyDown(vkLWin) && !isKeyDown(vkRWin) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func restoreForeground(target uintptr) bool {
	if target == 0 {
		return false
	}
	fg, _, _ := procGetForegroundWindow.Call()
	if fg == target {
		return true
	}

	curTID, _, _ := procGetCurrentThreadID.Call()
	var fgTID uintptr
	if fg != 0 {
		fgTID, _, _ = procGetWindowThreadProcID.Call(fg, 0)
	}
	targetTID, _, _ := procGetWindowThreadProcID.Call(target, 0)

	attachedFg := false
	if fgTID != 0 && fgTID != curTID {
		if ok, _, _ := procAttachThreadInput.Call(curTID, fgTID, 1); ok != 0 {
			attachedFg = true
		}
	}
	attachedTarget := false
	if targetTID != 0 && targetTID != curTID && targetTID != fgTID {
		if ok, _, _ := procAttachThreadInput.Call(curTID, targetTID, 1); ok != 0 {
			attachedTarget = true
		}
	}

	procBringWindowToTop.Call(target)
	procSetForegroundWindow.Call(target)

	if attachedTarget {
		procAttachThreadInput.Call(curTID, targetTID, 0)
	}
	if attachedFg {
		procAttachThreadInput.Call(curTID, fgTID, 0)
	}

	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) {
		nowFg, _, _ := procGetForegroundWindow.Call()
		if nowFg == target {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	nowFg, _, _ := procGetForegroundWindow.Call()
	return isValidPasteTarget(nowFg)
}

// ActivateWindow reliably unminimizes, raises above all normal windows, and focuses an owned HWND
// even when triggered from a WS_EX_NOACTIVATE floating panel while another app holds foreground lock.
func ActivateWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if ok, _, _ := procIsWindow.Call(hwnd); ok == 0 {
		return false
	}

	curTID, _, _ := procGetCurrentThreadID.Call()
	winTID, _, _ := procGetWindowThreadProcID.Call(hwnd, 0)
	fg, _, _ := procGetForegroundWindow.Call()
	var fgTID uintptr
	if fg != 0 && fg != hwnd {
		fgTID, _, _ = procGetWindowThreadProcID.Call(fg, 0)
	}

	attachedCurFg := false
	if fgTID != 0 && curTID != 0 && fgTID != curTID {
		if ok, _, _ := procAttachThreadInput.Call(curTID, fgTID, 1); ok != 0 {
			attachedCurFg = true
		}
	}
	attachedWinFg := false
	if fgTID != 0 && winTID != 0 && fgTID != winTID && winTID != curTID {
		if ok, _, _ := procAttachThreadInput.Call(winTID, fgTID, 1); ok != 0 {
			attachedWinFg = true
		}
	}
	attachedCurWin := false
	if winTID != 0 && curTID != 0 && winTID != curTID && winTID != fgTID {
		if ok, _, _ := procAttachThreadInput.Call(curTID, winTID, 1); ok != 0 {
			attachedCurWin = true
		}
	}
	defer func() {
		if attachedCurWin {
			procAttachThreadInput.Call(curTID, winTID, 0)
		}
		if attachedWinFg {
			procAttachThreadInput.Call(winTID, fgTID, 0)
		}
		if attachedCurFg {
			procAttachThreadInput.Call(curTID, fgTID, 0)
		}
	}()

	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}

	// Topmost -> NoTopmost promotion guarantees top Z-order above external windows even under ForegroundLock.
	flags := uintptr(swpNoMove | swpNoSize | swpShowWindow)
	procSetWindowPos.Call(hwnd, hwndTopMost, 0, 0, 0, 0, flags)
	procSetWindowPos.Call(hwnd, hwndNoTopMost, 0, 0, 0, 0, flags)

	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	procSetActiveWindow.Call(hwnd)

	if nowFg, _, _ := procGetForegroundWindow.Call(); nowFg != hwnd {
		if procSwitchToThisWindow.Find() == nil {
			procSwitchToThisWindow.Call(hwnd, 1)
		}
	}
	nowFg, _, _ := procGetForegroundWindow.Call()
	return nowFg == hwnd
}

func isValidPasteTarget(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	if ok, _, _ := procIsWindow.Call(hwnd); ok == 0 {
		return false
	}
	if vis, _, _ := procIsWindowVisible.Call(hwnd); vis == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == selfPID {
		return false
	}
	ex := getWindowExStyle(hwnd)
	if ex&(wsExToolWindow|wsExNoActivate) != 0 {
		return false
	}
	if isWindowCloaked(hwnd) {
		return false
	}
	cls := windowClassName(hwnd)
	return !isShellWindowClass(cls)
}

func isWindowCloaked(hwnd uintptr) bool {
	if procDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var cloaked uint32
	hr, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)),
		unsafe.Sizeof(cloaked),
	)
	return hr == 0 && cloaked != 0
}

func getWindowExStyle(hwnd uintptr) uintptr {
	if procGetWindowLongPtrW.Find() == nil {
		v, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
		return v
	}
	v, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyle)
	return v
}

func windowClassName(hwnd uintptr) string {
	var buf [128]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func isShellWindowClass(cls string) bool {
	switch strings.ToLower(strings.TrimSpace(cls)) {
	case "", "shell_traywnd", "shell_secondarytraywnd", "notifyiconoverflowwindow",
		"progman", "workerw", "toplevelwindowforoverflowxamlisland",
		"windows.ui.core.corewindow", "tasklistthumbnailwnd", "mstasklistwclass":
		return true
	default:
		return false
	}
}
