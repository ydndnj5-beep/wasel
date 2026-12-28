package main

import (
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
