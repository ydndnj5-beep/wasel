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

func TestMergeRangeParallelCoverage(t *testing.T) {
	var ranges [][2]int64
	var covered int64
	ranges, covered = mergeRange(ranges, 0, 100)
	ranges, covered = mergeRange(ranges, 200, 300)
	if covered != 200 {
		t.Fatalf("covered=%d want 200", covered)
	}
	// Duplicate chunk retry must not double-count.
	ranges, covered = mergeRange(ranges, 0, 100)
	if covered != 200 {
		t.Fatalf("duplicate chunk double-counted: %d", covered)
	}
	ranges, covered = mergeRange(ranges, 100, 200)
	if covered != 300 || len(ranges) != 1 {
		t.Fatalf("merged covered=%d ranges=%v", covered, ranges)
	}
}

func TestSanitizeRelPath(t *testing.T) {
	if got := sanitizeRelPath("صور/2026/أ.jpg"); got != "صور/2026/أ.jpg" {
		t.Fatalf("valid rel path rejected: %q", got)
	}
	for _, bad := range []string{"../evil", "a/../../b", "a//b", "/abs", "a:b", "a|b", "", ".", "a/./b"} {
		if got := sanitizeRelPath(bad); got != "" {
			t.Errorf("bad rel path %q accepted as %q", bad, got)
		}
	}
}

func TestParseRange(t *testing.T) {
	cases := []struct {
		hdr        string
		start, end int64
		ok         bool
	}{
		{"bytes=0-99", 0, 99, true},
		{"bytes=100-", 100, 999, true},
		{"bytes=-50", 950, 999, true},
		{"bytes=900-5000", 900, 999, true},
		{"bytes=1000-", 0, 0, false},
		{"bytes=0-1,5-6", 0, 0, false},
		{"items=0-1", 0, 0, false},
	}
	for _, c := range cases {
		s, e, ok := parseRange(c.hdr, 1000)
		if ok != c.ok || (ok && (s != c.start || e != c.end)) {
			t.Errorf("parseRange(%q) = %d,%d,%v want %d,%d,%v", c.hdr, s, e, ok, c.start, c.end, c.ok)
		}
	}
}

func TestDavDisplayNameDuplicates(t *testing.T) {
	entries := []phoneEntry{{Name: "a.jpg"}, {Name: "b.jpg"}, {Name: "a.jpg"}, {Name: "a.jpg"}}
	want := []string{"a.jpg", "b.jpg", "a (2).jpg", "a (3).jpg"}
	for i := range entries {
		if got := davDisplayName(entries, i); got != want[i] {
			t.Errorf("davDisplayName(%d)=%q want %q", i, got, want[i])
		}
	}
}

func TestSpeedDiagBands(t *testing.T) {
	if d := speedDiag(wifiInfo{FreqMHz: 2437, LinkMbps: 72, RSSI: -60}, 4<<20, "wifi"); d["band"] != "2.4GHz" {
		t.Fatalf("2.4GHz not detected: %v", d)
	}
	if d := speedDiag(wifiInfo{FreqMHz: 5200, LinkMbps: 866, RSSI: -50}, 40<<20, "wifi"); d["band"] != "5GHz" {
		t.Fatalf("5GHz not detected: %v", d)
	}
}

// v1.6.1 USB cable mode: tethering subnet / RNDIS names classify as
// cable, cable hosts sort first, phone link classification and the
// cable speed diagnostic.
func TestCableDetection(t *testing.T) {
	if !isCableSubnetIP(net.ParseIP("192.168.42.129")) {
		t.Fatal("tethering gateway not cable subnet")
	}
	if isCableSubnetIP(net.ParseIP("192.168.1.5")) {
		t.Fatal("home LAN misclassified as cable")
	}
	for _, n := range []string{"Remote NDIS based Internet Sharing Device",
		"RNDIS", "USB Ethernet", "cdc_ncm", "usb0"} {
		if !isCableIfaceName(n) {
			t.Fatalf("iface %q not cable", n)
		}
	}
	if isCableIfaceName("Intel Wi-Fi 6 AX201") || isCableIfaceName("Realtek PCIe GbE") {
		t.Fatal("wifi/ethernet misclassified as cable")
	}
	if hostScore("192.168.42.10") >= hostScore("192.168.1.10") {
		t.Fatal("cable host must sort before wifi host")
	}
	if got := classifyPhoneLink("192.168.42.129"); got != "cable" {
		t.Fatalf("classifyPhoneLink tether = %q", got)
	}
	if got := classifyPhoneLink("192.168.1.20"); got != "wifi" {
		t.Fatalf("classifyPhoneLink lan = %q", got)
	}
	if got := classifyPhoneLink(""); got != "" {
		t.Fatalf("classifyPhoneLink empty = %q", got)
	}
	// Cable wins over the 2.4GHz warning in the diagnostic.
	d := speedDiag(wifiInfo{FreqMHz: 2437, LinkMbps: 72, RSSI: -60}, 4<<20, "cable")
	if d["link"] != "cable" {
		t.Fatalf("cable diag link = %v", d)
	}
}
