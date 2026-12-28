//go:build windows

package main

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

// showAppWindow opens Wasel's own native window (WebView2 embedded in a
// Win32 window titled «واصل» with the و logo icon) hosting the loopback
// dashboard. No external browser, no console. Blocks until the window
// is closed or quit is requested from the UI, then returns so main can
// exit cleanly. The WebView2 runtime ships with Windows 10/11.
func showAppWindow(url string, quitCh <-chan struct{}) error {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "واصل — نقل الملفات بدون نت",
			Width:  1180,
			Height: 840,
			IconId: 2, // و logo icon resource embedded in the EXE
			Center: true,
		},
	})
	if w == nil {
		return fmt.Errorf("WebView2 runtime unavailable")
	}
	defer w.Destroy()
	applyTitleBarTheme(w.Window())
	go func() {
		<-quitCh
		w.Terminate()
	}()
	w.SetTitle("واصل — نقل الملفات بدون نت")
	w.Navigate(url)
	w.Run()
	return nil
}

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32.NewProc("MessageBoxW")
	dwmapi          = syscall.NewLazyDLL("dwmapi.dll")
	procDwmSetAttr  = dwmapi.NewProc("DwmSetWindowAttribute")
)

// DWM window attributes (dwmapi.h). Caption/text/border colors need
// Windows 11 (build 22000+); immersive dark mode works on Windows 10
// 1809+ (attribute 20, or 19 on the earliest builds). Unsupported
// attributes simply fail and are ignored — the window still opens.
const (
	dwmwaUseImmersiveDarkModeOld = 19
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaBorderColor             = 34
	dwmwaCaptionColor            = 35
	dwmwaTextColor               = 36
)

// colorRef converts #RRGGBB UI colors to Win32 COLORREF (0x00BBGGRR).
func colorRef(rgb uint32) uint32 {
	return (rgb&0xff)<<16 | (rgb & 0xff00) | (rgb>>16)&0xff
}

// applyTitleBarTheme colors the native title bar with Wasel's dark
// identity (dashboard --panel #0d1628, --text #eef3ff, --line #1e2c47)
// so the window frame matches the program instead of staying white.
func applyTitleBarTheme(hwnd unsafe.Pointer) {
	if hwnd == nil || procDwmSetAttr.Find() != nil {
		return
	}
	set := func(attr uint32, value unsafe.Pointer, size uintptr) {
		procDwmSetAttr.Call(uintptr(hwnd), uintptr(attr), uintptr(value), size)
	}
	dark := int32(1)
	set(dwmwaUseImmersiveDarkMode, unsafe.Pointer(&dark), unsafe.Sizeof(dark))
	set(dwmwaUseImmersiveDarkModeOld, unsafe.Pointer(&dark), unsafe.Sizeof(dark))
	caption := colorRef(0x0d1628)
	text := colorRef(0xeef3ff)
	border := colorRef(0x1e2c47)
	set(dwmwaCaptionColor, unsafe.Pointer(&caption), unsafe.Sizeof(caption))
	set(dwmwaTextColor, unsafe.Pointer(&text), unsafe.Sizeof(text))
	set(dwmwaBorderColor, unsafe.Pointer(&border), unsafe.Sizeof(border))
}

// showErrorMessage shows a native Windows message box (the GUI build has
// no console for the user to read errors from).
func showErrorMessage(title, msg string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(msg)
	// MB_OK | MB_ICONINFORMATION | MB_RIGHT | MB_RTLREADING
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)),
		uintptr(0x00000000|0x00000040|0x00080000|0x00100000))
}

// openBrowser is ONLY a last-resort fallback if the WebView2 runtime is
// missing; normal launches never leave the app window.
func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func openFolder(path string) {
	_ = exec.Command("explorer", path).Start()
}

// openExplorerWebDAV opens the phone-files WebDAV root in File
// Explorer via its UNC form (\\127.0.0.1@port\dav-token\), which the
// Windows WebClient redirector handles as a network folder. If the
// WebClient service is disabled Explorer shows its own error; the
// dashboard also displays the address to paste manually.
func openExplorerWebDAV(unc, url string) error {
	return exec.Command("explorer.exe", unc).Start()
}
