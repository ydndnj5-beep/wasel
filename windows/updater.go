package main

// In-app updates for the Windows companion.
//
// Flow: fetch a small JSON manifest from the embedded stable HTTPS URL
// (GitHub Releases; hidden from the user — one update button only),
// compare versions,
// download the new EXE next to the running one while hashing it, verify
// SHA-256 against the manifest, then swap files (running exe -> .old,
// new exe -> its place) and restart. Any failure before the swap leaves
// the current version untouched; a failed swap rolls back.
//
// The manifest format is shared with Android and documented in PROTOCOL.md.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// defaultManifestURL is embedded in the app: releases are published to
// GitHub Releases and the user never sees or handles the link. The
// WASEL_MANIFEST_URL environment variable overrides it for local tests only.
const defaultManifestURL = "https://github.com/ydndnj5-beep/wasel/releases/latest/download/update-manifest.json"

type updateAsset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type updateManifest struct {
	App         string      `json:"app"`
	Version     string      `json:"version"`
	VersionCode int         `json:"versionCode"`
	Notes       string      `json:"notes"`
	PublishedAt string      `json:"publishedAt,omitempty"`
	Windows     updateAsset `json:"windows"`
	Android     updateAsset `json:"android"`
}

// updateState is what the dashboard renders. State is one of:
// not-configured, idle, checking, up-to-date, available, downloading,
// verifying, restarting, error.
type updateState struct {
	State       string `json:"state"`
	Message     string `json:"message"`
	Version     string `json:"version,omitempty"`
	Notes       string `json:"notes,omitempty"`
	Downloaded  int64  `json:"downloaded"`
	Total       int64  `json:"total"`
	LastCheck   int64  `json:"lastCheck,omitempty"`

	manifest *updateManifest // last fetched manifest (not serialized)
	busy     bool
}

// --- settings persistence ---------------------------------------------------
// The pairing token survives restarts and self-updates, so the phone
// reconnects automatically without rescanning the QR code. ManifestURL is
// kept in the settings file only for compatibility; the embedded URL is
// always authoritative.

type appSettings struct {
	Token       string `json:"token"`
	ManifestURL string `json:"manifestUrl"`
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "Wasel", "settings.json")
}

func loadSettings() appSettings {
	var st appSettings
	data, err := os.ReadFile(settingsPath())
	if err == nil {
		_ = json.Unmarshal(data, &st)
	}
	st.ManifestURL = defaultManifestURL
	if override := os.Getenv("WASEL_MANIFEST_URL"); override != "" {
		st.ManifestURL = override
	}
	return st
}

func saveSettings(st appSettings) error {
	path := settingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// --- version + URL rules ----------------------------------------------------

// compareVersions compares dotted numeric versions ("1.10.0" > "1.9.9").
// Returns -1, 0 or 1. Non-numeric suffixes are ignored per segment.
func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na = leadingInt(pa[i])
		}
		if i < len(pb) {
			nb = leadingInt(pb[i])
		}
		if na != nb {
			if na < nb {
				return -1
			}
			return 1
		}
	}
	return 0
}

func leadingInt(s string) int {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

// validateUpdateURL enforces HTTPS for anything remote. Plain HTTP is
// allowed only for localhost, which exists for local testing.
func validateUpdateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("الرابط غير صالح")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return nil
		}
		return fmt.Errorf("لازم رابط التحديث يكون HTTPS عشان التحديث يوصل بأمان")
	default:
		return fmt.Errorf("لازم رابط التحديث يبدأ بـ https://")
	}
}

func parseManifest(data []byte) (*updateManifest, error) {
	var m updateManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("ملف التحديثات مش مفهوم (JSON غير صالح)")
	}
	if m.App != "" && m.App != "wasel" {
		return nil, fmt.Errorf("ملف التحديثات ده مش بتاع «واصل»")
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, fmt.Errorf("ملف التحديثات ناقص رقم الإصدار")
	}
	return &m, nil
}

func (m *updateManifest) validateWindowsAsset() error {
	if err := validateUpdateURL(m.Windows.URL); err != nil {
		return err
	}
	if !isSHA256Hex(m.Windows.SHA256) {
		return fmt.Errorf("ملف التحديثات ناقص بصمة التحقق SHA-256 لنسخة الويندوز")
	}
	return nil
}

func isSHA256Hex(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// updateHTTPClient validates every redirect hop with the same URL rules
// (GitHub Releases redirects to a signed HTTPS URL — allowed; a redirect
// down to plain HTTP — refused).
func updateHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 8 {
				return fmt.Errorf("تحويلات كتير في رابط التحديث")
			}
			return validateUpdateURL(req.URL.String())
		},
	}
}

// cacheBustURL appends a unique t=<unix millis> query parameter so no
// intermediary (GitHub CDN, ISP proxy, browser-style cache) can serve a
// stale manifest or asset. URL validation runs before and after, so the
// cache-buster can never smuggle an unsafe URL past the rules.
func cacheBustURL(raw string) (string, error) {
	if err := validateUpdateURL(raw); err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("الرابط غير صالح")
	}
	q := u.Query()
	q.Set("t", strconv.FormatInt(time.Now().UnixMilli(), 10))
	u.RawQuery = q.Encode()
	out := u.String()
	if err := validateUpdateURL(out); err != nil {
		return "", err
	}
	return out, nil
}

// newUpdateRequest builds a GET that explicitly refuses cached responses:
// no-cache headers plus the cache-busting query from cacheBustURL.
func newUpdateRequest(rawURL string) (*http.Request, error) {
	busted, err := cacheBustURL(rawURL)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, busted, nil)
	if err != nil {
		return nil, fmt.Errorf("الرابط غير صالح")
	}
	req.Header.Set("Cache-Control", "no-cache, no-store, max-age=0")
	req.Header.Set("Pragma", "no-cache")
	req.Header.Set("User-Agent", "Wasel/"+appVersion+" (Windows)")
	return req, nil
}

func fetchManifest(manifestURL string) (*updateManifest, error) {
	req, err := newUpdateRequest(manifestURL)
	if err != nil {
		return nil, err
	}
	resp, err := updateHTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return nil, fmt.Errorf("تعذر الوصول لرابط التحديثات — اتأكد من الإنترنت والرابط")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("رابط التحديثات رد بخطأ (%d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("تعذر قراءة ملف التحديثات")
	}
	return parseManifest(data)
}

// downloadVerified downloads asset to destPath while hashing, and only
// keeps the file if size (when known) and SHA-256 match the manifest.
func downloadVerified(asset updateAsset, destPath string, progress func(done, total int64)) error {
	if err := validateUpdateURL(asset.URL); err != nil {
		return err
	}
	req, err := newUpdateRequest(asset.URL)
	if err != nil {
		return err
	}
	resp, err := updateHTTPClient(30 * time.Minute).Do(req)
	if err != nil {
		return fmt.Errorf("تعذر تنزيل التحديث — اتأكد من الإنترنت وحاول تاني")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("تنزيل التحديث فشل (%d)", resp.StatusCode)
	}
	total := asset.Size
	if total <= 0 {
		total = resp.ContentLength
	}
	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("تعذر حفظ التحديث جنب البرنامج — جرّب تنقل البرنامج لمجلد تقدر تكتب فيه")
	}
	hash := sha256.New()
	buf := make([]byte, 256*1024)
	var done int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(destPath)
				return fmt.Errorf("تعذر كتابة ملف التحديث على القرص")
			}
			hash.Write(buf[:n])
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			os.Remove(destPath)
			return fmt.Errorf("انقطع تنزيل التحديث في النص — حاول تاني")
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(destPath)
		return fmt.Errorf("تعذر إنهاء حفظ ملف التحديث")
	}
	if asset.Size > 0 && done != asset.Size {
		os.Remove(destPath)
		return fmt.Errorf("حجم التحديث اللي نزل مش مطابق للمتوقع، فرفضناه حفاظًا على أمانك")
	}
	got := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(asset.SHA256)) {
		os.Remove(destPath)
		return fmt.Errorf("بصمة التحقق SHA-256 مش مطابقة، فرفضنا التحديث حفاظًا على أمانك")
	}
	return nil
}

// replaceExecutable swaps the running binary with the downloaded one.
// On Windows a running EXE can be renamed but not overwritten, so:
// current -> current.old, new -> current. Rolls back on any failure.
// The .old file is cleaned up on next launch.
func replaceExecutable(currentPath, newPath string) error {
	oldPath := currentPath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(currentPath, oldPath); err != nil {
		return fmt.Errorf("تعذر تجهيز الاستبدال: %v", err)
	}
	if err := os.Rename(newPath, currentPath); err != nil {
		// Roll back so the current version keeps working.
		_ = os.Rename(oldPath, currentPath)
		return fmt.Errorf("تعذر تثبيت النسخة الجديدة، والنسخة الحالية زي ما هي: %v", err)
	}
	return nil
}

// startupExePath is captured before any self-update rename: afterwards
// os.Executable() may report the renamed (.old) path, which would relaunch
// the old version instead of the new one.
var startupExePath = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}()

// cleanupOldExecutable removes the previous version left by a self-update.
// Retries briefly because the old process may still be exiting.
func cleanupOldExecutable() {
	if startupExePath == "" {
		return
	}
	oldPath := startupExePath + ".old"
	for i := 0; i < 20; i++ {
		if err := os.Remove(oldPath); err == nil || os.IsNotExist(err) {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// --- server integration -----------------------------------------------------

func (s *server) setUpdateState(mut func(*updateState)) {
	s.mu.Lock()
	mut(&s.update)
	s.mu.Unlock()
}

func (s *server) updateSnapshot() updateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap := s.update
	snap.manifest = nil
	return snap
}

// checkForUpdate fetches the manifest and updates dashboard state.
// Safe to call in a goroutine; overlapping calls are ignored.
func (s *server) checkForUpdate() {
	s.mu.Lock()
	if s.update.busy {
		s.mu.Unlock()
		return
	}
	manifestURL := s.settings.ManifestURL
	s.update.busy = true
	s.update.manifest = nil // never present a stale manifest as current
	s.update.Version = ""
	s.update.Notes = ""
	s.update.State = "checking"
	s.update.Message = "بنتحقق من وجود تحديث…"
	s.mu.Unlock()

	manifest, err := fetchManifest(manifestURL)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.update.busy = false
	s.update.LastCheck = time.Now().Unix()
	if err != nil {
		s.update.State = "error"
		s.update.Message = err.Error()
		return
	}
	s.update.manifest = manifest
	s.update.Version = manifest.Version
	s.update.Notes = manifest.Notes
	if compareVersions(manifest.Version, appVersion) > 0 {
		if verr := manifest.validateWindowsAsset(); verr != nil {
			s.update.State = "error"
			s.update.Message = verr.Error()
			return
		}
		s.update.State = "available"
		s.update.Message = fmt.Sprintf("في تحديث جديد: إصدار %s (أنت على %s)", manifest.Version, appVersion)
		s.update.Total = manifest.Windows.Size
	} else {
		s.update.State = "up-to-date"
		s.update.Message = fmt.Sprintf("أنت على أحدث إصدار (%s) ✅", appVersion)
	}
}

// applyUpdate downloads, verifies, swaps and restarts. It blocks until the
// swap is done (progress is reported through update state), then returns
// true if the caller should restart the process.
func (s *server) applyUpdate() error {
	s.mu.Lock()
	if s.update.busy {
		s.mu.Unlock()
		return fmt.Errorf("في عملية تحديث شغالة دلوقتي")
	}
	s.mu.Unlock()
	// Always fetch a fresh, cache-busted manifest right before downloading,
	// so an update published moments ago is the one that gets installed.
	s.checkForUpdate()
	s.mu.Lock()
	manifest := s.update.manifest
	state := s.update.State
	s.mu.Unlock()
	if manifest == nil || state != "available" {
		return fmt.Errorf("ما فيش تحديث جديد متاح دلوقتي")
	}
	if err := manifest.validateWindowsAsset(); err != nil {
		s.setUpdateState(func(u *updateState) { u.State, u.Message = "error", err.Error() })
		return err
	}

	exe := startupExePath
	if exe == "" {
		return fmt.Errorf("تعذر تحديد مكان البرنامج الحالي")
	}
	tmpPath := filepath.Join(filepath.Dir(exe), ".wasel-update-"+newToken()[:8]+".tmp")

	s.setUpdateState(func(u *updateState) {
		u.busy = true
		u.State = "downloading"
		u.Message = "بننزّل التحديث…"
		u.Downloaded, u.Total = 0, manifest.Windows.Size
	})
	err := downloadVerified(manifest.Windows, tmpPath, func(done, total int64) {
		s.setUpdateState(func(u *updateState) { u.Downloaded, u.Total = done, total })
	})
	if err != nil {
		s.setUpdateState(func(u *updateState) { u.busy = false; u.State, u.Message = "error", err.Error() })
		return err
	}

	s.setUpdateState(func(u *updateState) {
		u.State = "verifying"
		u.Message = "اتأكدنا من بصمة التحديث ✅ بنثبّته دلوقتي…"
	})
	if err := replaceExecutable(exe, tmpPath); err != nil {
		os.Remove(tmpPath)
		s.setUpdateState(func(u *updateState) { u.busy = false; u.State, u.Message = "error", err.Error() })
		return err
	}
	s.setUpdateState(func(u *updateState) {
		u.busy = false
		u.State = "restarting"
		u.Message = "اتثبّت التحديث 🎉 البرنامج هيعيد تشغيل نفسه بالنسخة الجديدة…"
	})
	return nil
}

// restartSelf launches the (new) executable and exits this process.
// The new process waits briefly for the dashboard port to free up and
// cleans up the .old file.
func restartSelf() {
	exe := startupExePath
	if exe == "" {
		return
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "WASEL_RESTARTED=1")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		fmt.Println("تعذر إعادة التشغيل تلقائيًا — اقفل البرنامج وافتحه تاني وهتلاقي النسخة الجديدة.")
		return
	}
	time.Sleep(300 * time.Millisecond)
	os.Exit(0)
}

// --- dashboard endpoints (loopback only) ------------------------------------

func (s *server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	go s.checkForUpdate()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	go func() {
		if err := s.applyUpdate(); err != nil {
			fmt.Println("التحديث ما كملش:", err)
			return
		}
		fmt.Println("اتثبّت التحديث — إعادة تشغيل…")
		restartSelf()
	}()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
