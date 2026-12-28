package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.1.0", "1.0.0", 1},
		{"1.0.0", "1.1.0", -1},
		{"1.1.0", "1.1.0", 0},
		{"1.10.0", "1.9.9", 1},
		{"2.0", "1.99.99", 1},
		{"1.1", "1.1.0", 0},
		{"1.2.0-beta", "1.1.0", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q)=%d want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestValidateUpdateURL(t *testing.T) {
	ok := []string{
		"https://github.com/wasel-app/wasel/releases/download/v1.3.0/update-manifest.json",
		"http://127.0.0.1:9999/update-manifest.json",
		"http://localhost:9999/x.json",
	}
	for _, u := range ok {
		if err := validateUpdateURL(u); err != nil {
			t.Errorf("valid URL rejected: %s (%v)", u, err)
		}
	}
	bad := []string{
		"http://example.com/update-manifest.json", // plain HTTP remote
		"ftp://example.com/x",
		"not a url",
		"",
		"https://",
	}
	for _, u := range bad {
		if err := validateUpdateURL(u); err == nil {
			t.Errorf("unsafe URL accepted: %q", u)
		}
	}
}

func TestParseManifest(t *testing.T) {
	good := []byte(`{"app":"wasel","version":"1.2.0","versionCode":3,"notes":"جديد",
		"windows":{"url":"https://example.com/Wasel-Windows.exe","sha256":"` + strings.Repeat("a", 64) + `","size":123},
		"android":{"url":"https://example.com/Wasel-Android.apk","sha256":"` + strings.Repeat("b", 64) + `","size":456}}`)
	m, err := parseManifest(good)
	if err != nil {
		t.Fatalf("good manifest rejected: %v", err)
	}
	if m.Version != "1.2.0" || m.VersionCode != 3 || m.Windows.Size != 123 {
		t.Fatalf("manifest parsed wrong: %+v", m)
	}
	if err := m.validateWindowsAsset(); err != nil {
		t.Fatalf("good windows asset rejected: %v", err)
	}
	for _, bad := range []string{
		`not json`,
		`{"app":"other","version":"9.9.9"}`,
		`{"app":"wasel"}`,
	} {
		if _, err := parseManifest([]byte(bad)); err == nil {
			t.Errorf("bad manifest accepted: %s", bad)
		}
	}
	// Missing/invalid hash must be refused before any download.
	m.Windows.SHA256 = "xyz"
	if err := m.validateWindowsAsset(); err == nil {
		t.Error("manifest with invalid sha256 accepted")
	}
	m.Windows.SHA256 = strings.Repeat("a", 64)
	m.Windows.URL = "http://example.com/Wasel-Windows.exe"
	if err := m.validateWindowsAsset(); err == nil {
		t.Error("manifest with plain-http asset accepted")
	}
}

func TestDownloadVerifiedAcceptAndReject(t *testing.T) {
	payload := []byte("fake-new-exe-content")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	dir := t.TempDir()

	// Correct hash -> kept.
	dest := filepath.Join(dir, "new.exe")
	asset := updateAsset{URL: srv.URL + "/Wasel-Windows.exe",
		SHA256: hex.EncodeToString(sum[:]), Size: int64(len(payload))}
	var progressed bool
	if err := downloadVerified(asset, dest, func(done, total int64) { progressed = done > 0 }); err != nil {
		t.Fatalf("verified download failed: %v", err)
	}
	if !progressed {
		t.Error("progress callback never fired")
	}
	if got, _ := os.ReadFile(dest); string(got) != string(payload) {
		t.Error("downloaded content differs")
	}

	// Wrong hash -> refused and file removed.
	badDest := filepath.Join(dir, "bad.exe")
	asset.SHA256 = strings.Repeat("0", 64)
	if err := downloadVerified(asset, badDest, nil); err == nil {
		t.Fatal("hash mismatch accepted")
	}
	if _, err := os.Stat(badDest); !os.IsNotExist(err) {
		t.Error("rejected download left on disk")
	}

	// Wrong size -> refused.
	asset.SHA256 = hex.EncodeToString(sum[:])
	asset.Size = int64(len(payload)) + 1
	if err := downloadVerified(asset, badDest, nil); err == nil {
		t.Fatal("size mismatch accepted")
	}
}

func TestReplaceExecutableAndRollback(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "Wasel-Windows.exe")
	next := filepath.Join(dir, ".wasel-update.tmp")
	_ = os.WriteFile(current, []byte("v1.1"), 0o755)
	_ = os.WriteFile(next, []byte("v1.2"), 0o755)

	if err := replaceExecutable(current, next); err != nil {
		t.Fatalf("replace failed: %v", err)
	}
	if got, _ := os.ReadFile(current); string(got) != "v1.2" {
		t.Fatalf("new version not in place: %s", got)
	}
	if got, _ := os.ReadFile(current + ".old"); string(got) != "v1.1" {
		t.Fatalf("old version not preserved as .old: %s", got)
	}

	// Rollback: new file missing -> current version must survive untouched.
	missing := filepath.Join(dir, "does-not-exist.tmp")
	if err := replaceExecutable(current, missing); err == nil {
		t.Fatal("replace with missing new file succeeded")
	}
	if got, _ := os.ReadFile(current); string(got) != "v1.2" {
		t.Fatalf("rollback failed, current = %s", got)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	want := appSettings{Token: "abc123", ManifestURL: defaultManifestURL}
	if err := saveSettings(want); err != nil {
		t.Fatalf("saveSettings: %v", err)
	}
	if got := loadSettings(); got != want {
		t.Fatalf("settings round trip: got %+v want %+v", got, want)
	}
}

func TestFetchManifestRejectsPlainHTTPRemote(t *testing.T) {
	if _, err := fetchManifest("http://example.com/update-manifest.json"); err == nil {
		t.Fatal("plain-http remote manifest accepted")
	}
	// Localhost manifest (test setup) works.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"app":"wasel","version":"9.9.9","versionCode":99}`)
	}))
	defer srv.Close()
	m, err := fetchManifest(srv.URL + "/update-manifest.json")
	if err != nil || m.Version != "9.9.9" {
		t.Fatalf("localhost manifest: m=%+v err=%v", m, err)
	}
}

func TestEmbeddedManifestURL(t *testing.T) {
	want := "https://github.com/ydndnj5-beep/wasel/releases/latest/download/update-manifest.json"
	if defaultManifestURL != want {
		t.Fatalf("embedded manifest URL = %q, want %q", defaultManifestURL, want)
	}
	if err := validateUpdateURL(defaultManifestURL); err != nil {
		t.Fatalf("embedded manifest URL invalid: %v", err)
	}
}

func TestUpdateRequestsBypassCache(t *testing.T) {
	var seen []struct{ path, query, cacheControl, pragma string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, struct{ path, query, cacheControl, pragma string }{
			r.URL.Path, r.URL.RawQuery, r.Header.Get("Cache-Control"), r.Header.Get("Pragma")})
		if strings.HasSuffix(r.URL.Path, ".json") {
			fmt.Fprintf(w, `{"app":"wasel","version":"9.9.9","versionCode":99}`)
			return
		}
		_, _ = w.Write([]byte("payload"))
	}))
	defer srv.Close()

	if _, err := fetchManifest(srv.URL + "/update-manifest.json?channel=stable"); err != nil {
		t.Fatalf("fetchManifest: %v", err)
	}
	payload := []byte("payload")
	sum := sha256.Sum256(payload)
	asset := updateAsset{URL: srv.URL + "/Wasel-Windows.exe",
		SHA256: hex.EncodeToString(sum[:]), Size: int64(len(payload))}
	if err := downloadVerified(asset, filepath.Join(t.TempDir(), "new.exe"), nil); err != nil {
		t.Fatalf("downloadVerified: %v", err)
	}
	if len(seen) != 2 {
		t.Fatalf("expected 2 requests, got %d", len(seen))
	}
	for _, r := range seen {
		if !strings.Contains(r.cacheControl, "no-cache") || !strings.Contains(r.cacheControl, "no-store") {
			t.Errorf("%s missing no-cache headers: %q", r.path, r.cacheControl)
		}
		if r.pragma != "no-cache" {
			t.Errorf("%s missing Pragma no-cache: %q", r.path, r.pragma)
		}
		if !strings.Contains(r.query, "t=") {
			t.Errorf("%s missing cache-busting t= query: %q", r.path, r.query)
		}
	}
	if !strings.Contains(seen[0].query, "channel=stable") {
		t.Errorf("existing query params lost: %q", seen[0].query)
	}
	// Cache-busting must not weaken URL validation.
	if _, err := cacheBustURL("http://example.com/update-manifest.json"); err == nil {
		t.Error("cacheBustURL accepted plain-http remote URL")
	}
	if _, err := fetchManifest("http://example.com/update-manifest.json?t=1"); err == nil {
		t.Error("fetchManifest accepted plain-http remote URL with cache-buster")
	}
}
