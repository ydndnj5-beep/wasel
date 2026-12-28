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
)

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
