//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procOpenClipboard            = user32.NewProc("OpenClipboard")
	procCloseClipboard           = user32.NewProc("CloseClipboard")
	procEmptyClipboard           = user32.NewProc("EmptyClipboard")
	procSetClipboardData         = user32.NewProc("SetClipboardData")
	procSendInput                = user32.NewProc("SendInput")

	procGlobalAlloc          = kernel32.NewProc("GlobalAlloc")
	procGlobalFree           = kernel32.NewProc("GlobalFree")
	procGlobalLock           = kernel32.NewProc("GlobalLock")
	procGlobalUnlock         = kernel32.NewProc("GlobalUnlock")
	procOpenProcess          = kernel32.NewProc("OpenProcess")
	procCloseHandle          = kernel32.NewProc("CloseHandle")
	procQueryImageName       = kernel32.NewProc("QueryFullProcessImageNameW")
	procCreateMutexW         = kernel32.NewProc("CreateMutexW")
	procGetUserDefaultLocale = kernel32.NewProc("GetUserDefaultLocaleName")
)

const (
	cfUnicodeText           = 13
	gmemMoveable            = 0x0002
	processQueryLimitedInfo = 0x1000
	inputKeyboard           = 1
	keyeventfKeyUp          = 0x0002
	vkControl               = 0x11
	vkReturn                = 0x0D
	vkV                     = 0x56
	errorAlreadyExists      = 183
)

type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// input mirrors the Win32 INPUT structure. The padding makes the size match
// the largest union member (MOUSEINPUT) on both 32- and 64-bit Windows.
type input struct {
	typ uint32
	ki  keybdInput
	_   [8]byte
}

// foreground returns the pid and executable name (without ".exe") of the
// window that currently has keyboard focus.
func foreground() (uint32, string) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, ""
	}
	var pid uint32
	procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 0, ""
	}
	h, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return pid, ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	r, _, _ := procQueryImageName.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 {
		return pid, ""
	}
	path := syscall.UTF16ToString(buf[:size])
	return pid, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

// setClipboard replaces the clipboard contents with the given Unicode text.
func setClipboard(text string) bool {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\n", "\r\n")
	u, err := syscall.UTF16FromString(text)
	if err != nil {
		return false
	}
	opened := false
	for i := 0; i < 20; i++ {
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			opened = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !opened {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()

	size := uintptr(len(u) * 2)
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, size)
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	// ptr is memory owned by the OS (GlobalLock), not the Go heap.
	dst := unsafe.Slice(*(**uint16)(unsafe.Pointer(&ptr)), len(u))
	copy(dst, u)
	procGlobalUnlock.Call(hMem)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, hMem); r == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	return true // the system owns hMem now
}

func keyEvent(vk uint16, up bool) input {
	var flags uint32
	if up {
		flags = keyeventfKeyUp
	}
	return input{typ: inputKeyboard, ki: keybdInput{wVk: vk, dwFlags: flags}}
}

func sendKeys(events []input) {
	if len(events) == 0 {
		return
	}
	procSendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
}

func pressPaste() {
	sendKeys([]input{
		keyEvent(vkControl, false), keyEvent(vkV, false),
		keyEvent(vkV, true), keyEvent(vkControl, true),
	})
}

func pressEnter() {
	sendKeys([]input{keyEvent(vkReturn, false), keyEvent(vkReturn, true)})
}

// userLocale returns the Windows UI locale name (e.g. "en-US", "zh-CN", "ar-SA").
func userLocale() string {
	buf := make([]uint16, 85) // LOCALE_NAME_MAX_LENGTH
	r, _, _ := procGetUserDefaultLocale.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return "en"
	}
	return syscall.UTF16ToString(buf)
}

// acquireSingleInstance returns false if another VoiceBridge is already running.
func acquireSingleInstance() bool {
	name, _ := syscall.UTF16PtrFromString("Local\\VoiceBridgeSingleInstance")
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return true
	}
	return err != syscall.Errno(errorAlreadyExists)
}
