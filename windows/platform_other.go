//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// Non-Windows builds exist only for local protocol/self-update tests;
// they run headless and never open a window or browser in tests.
func showAppWindow(url string, quitCh <-chan struct{}) error {
	return fmt.Errorf("native app window is Windows-only")
}

func showErrorMessage(title, msg string) {
	fmt.Fprintln(os.Stderr, title+": "+msg)
}

func openBrowser(url string) {
	_ = exec.Command("xdg-open", url).Start()
}

func openFolder(path string) {
	_ = exec.Command("xdg-open", path).Start()
}

// Explorer WebDAV opening is Windows-only; other builds (tests) just
// report the URL.
func openExplorerWebDAV(unc, url string) error {
	return fmt.Errorf("Windows Explorer is Windows-only")
}
