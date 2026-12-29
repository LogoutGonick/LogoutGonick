package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	pRegisterClass   = user32.NewProc("RegisterClassExW")
	pCreateWindow    = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pShowWindow      = user32.NewProc("ShowWindow")
	pGetMessage      = user32.NewProc("GetMessageW")
	pTranslate       = user32.NewProc("TranslateMessage")
	pDispatch        = user32.NewProc("DispatchMessageW")
	pPostQuit        = user32.NewProc("PostQuitMessage")
	pDestroyWindow   = user32.NewProc("DestroyWindow")
	pGetMetrics      = user32.NewProc("GetSystemMetrics")
	pLoadImage       = user32.NewProc("LoadImageW")
	pLoadCursor      = user32.NewProc("LoadCursorW")
	pGetDpiForSystem = user32.NewProc("GetDpiForSystem")
	pCoInitialize    = ole32.NewProc("CoInitializeEx")
)

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background windows.Handle
	menuName, className                *uint16
	iconSm                             windows.Handle
}

type point struct{ x, y int32 }

type message struct {
	hwnd    windows.HWND
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type minMaxInfo struct{ reserved, maxSize, maxPos, minTrack, maxTrack point }

func alert(s string) {
	t, _ := windows.UTF16PtrFromString(s)
	c, _ := windows.UTF16PtrFromString(appName)
	windows.MessageBox(0, t, c, windows.MB_OK|windows.MB_ICONINFORMATION)
}

func openPath(p string) error {
	v, _ := windows.UTF16PtrFromString("open")
	f, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, v, f, nil, nil, windows.SW_SHOWNORMAL)
}

// openBrowser 는 WebView2 가 없을 때의 대안이다. Edge 를 창 모양으로 띄우고, 안 되면 기본 브라우저를 쓴다.
func openBrowser(url string) {
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		p := filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`)
		if _, err := os.Stat(p); root != "" && err == nil {
			if exec.Command(p, "--app="+url, "--window-size=1180,820").Start() == nil {
				return
			}
		}
	}
	if err := openPath(url); err != nil {
		alert("화면을 띄울 브라우저를 찾지 못했습니다. 아래 주소를 브라우저에 직접 넣으십시오.\n\n" + url)
	}
}

func runWindow(url string, wait func()) {
	runtime.LockOSThread()
	var once sync.Once
	fallback := func(error) {
		once.Do(func() {
			openBrowser(url)
			wait()
			os.Exit(0)
		})
	}
	if v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || v == "" {
		fallback(err)
		return
	}
	pCoInitialize.Call(0, 2) // 단일 스레드 방식
	var inst windows.Handle
	windows.GetModuleHandleEx(0, nil, &inst)
	scale := 1.0
	if pGetDpiForSystem.Find() == nil {
		if d, _, _ := pGetDpiForSystem.Call(); d > 0 {
			scale = float64(d) / 96
		}
	}

	chromium := edge.NewChromium()
	chromium.SetErrorCallback(fallback)
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	chromium.DataPath = filepath.Join(cache, "LogoutGonick", "WebView2")
	ready := false

	proc := windows.NewCallback(func(hwnd windows.HWND, msg uint32, wp, lp uintptr) uintptr {
		switch msg {
		case 0x0003: // WM_MOVE
			if ready {
				chromium.NotifyParentWindowPositionChanged()
			}
		case 0x0005: // WM_SIZE
			if ready && wp != 1 {
				chromium.Resize()
			}
		case 0x0006: // WM_ACTIVATE
			if ready && wp&0xffff != 0 {
				chromium.Focus()
			}
		case 0x0024: // WM_GETMINMAXINFO
			(*minMaxInfo)(*(*unsafe.Pointer)(unsafe.Pointer(&lp))).minTrack = point{int32(820 * scale), int32(560 * scale)}
			return 0
		case 0x0010: // WM_CLOSE
			chromium.ShuttingDown()
			pDestroyWindow.Call(uintptr(hwnd))
			return 0
		case 0x0002: // WM_DESTROY
			pPostQuit.Call(0)
			return 0
		}
		r, _, _ := pDefWindowProc.Call(uintptr(hwnd), uintptr(msg), wp, lp)
		return r
	})
	cls, _ := windows.UTF16PtrFromString("LogoutGonickWindow")
	title, _ := windows.UTF16PtrFromString(appName)
	icon, _, _ := pLoadImage.Call(uintptr(inst), 1, 1, 0, 0, 0x40)
	cur, _, _ := pLoadCursor.Call(0, 32512)
	wc := wndClassEx{wndProc: proc, instance: inst, className: cls, icon: windows.Handle(icon), iconSm: windows.Handle(icon), cursor: windows.Handle(cur), background: 6}
	wc.size = uint32(unsafe.Sizeof(wc))
	pRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))

	sw, _, _ := pGetMetrics.Call(0)
	sh, _, _ := pGetMetrics.Call(1)
	w := min(int(1180*scale), int(sw)*95/100)
	h := min(int(820*scale), int(sh)*90/100)
	x, y := (int(sw)-w)/2, (int(sh)-h)*2/5
	hwnd, _, _ := pCreateWindow.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), 0x00CF0000,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, uintptr(inst), 0)
	if hwnd == 0 {
		fallback(nil)
		return
	}
	pShowWindow.Call(hwnd, 5)
	chromium.Embed(hwnd)
	if s, err := chromium.GetSettings(); err == nil {
		s.PutIsStatusBarEnabled(false)
		s.PutAreDevToolsEnabled(false)
		s.PutIsZoomControlEnabled(true)
	}
	ready = true
	chromium.Resize()
	chromium.Navigate(url)
	chromium.Focus()

	var m message
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslate.Call(uintptr(unsafe.Pointer(&m)))
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}
