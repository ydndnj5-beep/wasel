//go:build windows

package main

import "testing"

func TestColorRef(t *testing.T) {
	// Dashboard --panel #0d1628 -> COLORREF 0x00BBGGRR = 0x28160d.
	if got := colorRef(0x0d1628); got != 0x28160d {
		t.Errorf("colorRef(0x0d1628) = %#x, want 0x28160d", got)
	}
	if got := colorRef(0xeef3ff); got != 0xfff3ee {
		t.Errorf("colorRef(0xeef3ff) = %#x, want 0xfff3ee", got)
	}
}
