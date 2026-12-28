package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestUniquePath(t *testing.T) {
	dir := t.TempDir()
	if got := uniquePath(dir, "a.txt"); got != filepath.Join(dir, "a.txt") {
		t.Fatalf("free name changed: %s", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644)
	if got := uniquePath(dir, "a.txt"); got != filepath.Join(dir, "a (1).txt") {
		t.Fatalf("duplicate not renamed: %s", got)
	}
	_ = os.WriteFile(filepath.Join(dir, "a (1).txt"), []byte("x"), 0o644)
	if got := uniquePath(dir, "a.txt"); got != filepath.Join(dir, "a (2).txt") {
		t.Fatalf("second duplicate not renamed: %s", got)
	}
}

func TestPartPathRejectsTraversal(t *testing.T) {
	for _, bad := range []string{"", "../x", "a/b", "a\\b", "a b", "a.txt"} {
		if _, err := partPath("/tmp", bad); err == nil {
			t.Fatalf("transfer id %q accepted", bad)
		}
	}
	if _, err := partPath("/tmp", "550e8400-e29b-41d4-a716-446655440000"); err != nil {
		t.Fatalf("uuid rejected: %v", err)
	}
}

func TestHumanSizeAndHostScore(t *testing.T) {
	if humanSize(512) != "512 B" || humanSize(1536) != "1.5 KB" {
		t.Fatalf("humanSize wrong: %s %s", humanSize(512), humanSize(1536))
	}
	if !(hostScore("192.168.43.2") < hostScore("192.168.1.5") &&
		hostScore("192.168.1.5") < hostScore("10.0.0.5")) {
		t.Fatal("hotspot subnet must be preferred")
	}
}

func TestPrivateLanGuard(t *testing.T) {
	for _, h := range []string{"192.168.1.5", "192.168.43.10", "10.0.0.7",
		"172.16.0.2", "172.31.255.1", "169.254.10.20"} {
		if !isPrivateLanIP(net.ParseIP(h)) {
			t.Errorf("private LAN host %s rejected", h)
		}
	}
	for _, h := range []string{"8.8.8.8", "1.1.1.1", "172.32.0.1", "172.15.0.1",
		"192.169.1.1", "100.64.0.1", "203.0.113.9", "127.0.0.1"} {
		if isPrivateLanIP(net.ParseIP(h)) {
			t.Errorf("non-LAN host %s accepted for advertising", h)
		}
	}
	got := filterPrivateLanHosts([]string{"8.8.8.8", "192.168.1.5", "example.com", "10.1.2.3"})
	if len(got) != 2 || got[0] != "192.168.1.5" || got[1] != "10.1.2.3" {
		t.Errorf("filterPrivateLanHosts = %v", got)
	}
	for _, h := range lanHosts() {
		if h != "127.0.0.1" && !isPrivateLanIP(net.ParseIP(h)) {
			t.Errorf("lanHosts advertised non-LAN address %s", h)
		}
	}
}

func TestPhoneStateOf(t *testing.T) {
	now := int64(1_800_000_000)
	cases := map[int64]string{
		0: "disconnected", now - 5: "connected", now - 44: "connected",
		now - 45: "waking", now - 179: "waking", now - 180: "disconnected",
	}
	for last, want := range cases {
		if got := phoneStateOf(last, now); got != want {
			t.Errorf("phoneStateOf(%d) = %s, want %s", last, got, want)
		}
	}
}
