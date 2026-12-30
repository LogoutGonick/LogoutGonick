package main

import (
	"fmt"
	"golang.org/x/sys/windows"
	"runtime"
	"unsafe"
)

// BROWSEINFOW uses a pointer-sized callback and LPARAM.
type browseInfo struct {
	owner, root     uintptr
	display, title  *uint16
	flags           uint32
	callback, param uintptr
	image           int32
}

func pickFolder() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := pCoInitialize.Call(0, 2)
	if int32(hr) < 0 {
		return "", fmt.Errorf("CoInitializeEx: %x", hr)
	}
	defer ole32.NewProc("CoUninitialize").Call()
	shell := windows.NewLazySystemDLL("shell32.dll")
	owner, _, _ := user32.NewProc("GetForegroundWindow").Call()
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(owner), &pid)
	if pid != windows.GetCurrentProcessId() {
		owner = 0
	}
	title, _ := windows.UTF16PtrFromString("인물별 폴더가 바로 들어 있는 자료 폴더를 선택하세요.")
	var display [windows.MAX_PATH]uint16
	info := browseInfo{owner: owner, title: title, display: &display[0], flags: 0x51}
	item, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if item == 0 {
		return "", nil
	}
	defer ole32.NewProc("CoTaskMemFree").Call(item)
	var path [windows.MAX_PATH]uint16
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(item, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return "", fmt.Errorf("SHGetPathFromIDListW")
	}
	return windows.UTF16ToString(path[:]), nil
}
