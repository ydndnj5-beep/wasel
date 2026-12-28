//go:build !windows

package main

import "os/exec"

func openBrowser(url string) {
	_ = exec.Command("xdg-open", url).Start()
}

func openFolder(path string) {
	_ = exec.Command("xdg-open", path).Start()
}
