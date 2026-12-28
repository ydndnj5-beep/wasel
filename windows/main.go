// Wasel (واصل) — Windows companion.
//
// One self-contained binary: native app window (WebView2) hosting the
// Arabic dashboard served on loopback only, token-authenticated TLS
// upload endpoint on the LAN (certificate pinned via the QR
// fingerprint), UDP discovery responder. No console window, no browser.
// File data never leaves the local network.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	appVersion     = "1.5.2"
	appVersionCode = 13
	defaultPort    = 47821 // phone-facing TLS port (in the QR code)
	dashboardPort  = 47823 // loopback-only dashboard port
	discoveryPort  = 47822
	discoverMagic  = "WASEL_DISCOVER_V1"
)

type transferState struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Device     string `json:"device"`
	Total      int64  `json:"total"`
	Received   int64  `json:"received"`
	Done       bool   `json:"done"`
	Failed     string `json:"failed,omitempty"`
	StartedAt  int64  `json:"startedAt"`
	UpdatedAt  int64  `json:"updatedAt"`
	FinalName  string `json:"finalName,omitempty"`
	bytesAtWin int64
	winStart   time.Time
	SpeedBps   int64 `json:"speedBps"`
}

type receivedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
}

type server struct {
	mu        sync.Mutex
	token     string
	identity  *tlsIdentity
	port      int
	dashPort  int
	pcName    string
	folder    string
	transfers map[string]*transferState
	order     []string
	lastPhone string
	lastSeen  int64
	settings  appSettings
	update    updateState
	browse    phoneBrowseState
	quitOnce  sync.Once
	quitCh    chan struct{}
}

// setupLogging sends logs to a file next to the settings: the Windows
// build is a GUI-subsystem app with no console window, so stdout/stderr
// go nowhere the user can see. Headless/test runs keep stderr too.
func setupLogging() {
	log.SetFlags(log.LstdFlags)
	dir := filepath.Dir(settingsPath())
	if err := os.MkdirAll(dir, 0o755); err == nil {
		if f, err := os.OpenFile(filepath.Join(dir, "wasel.log"),
			os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			if headless() {
				log.SetOutput(io.MultiWriter(os.Stderr, f))
			} else {
				log.SetOutput(f)
			}
			return
		}
	}
}

// headless is for local tests only: no app window, servers only.
func headless() bool {
	return os.Getenv("WASEL_HEADLESS") != "" || os.Getenv("WASEL_NO_BROWSER") != ""
}

// fatalf logs, shows a native error dialog when there is a GUI, exits.
func fatalf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
	if !headless() {
		showErrorMessage("واصل", msg)
	}
	os.Exit(1)
}

func main() {
	setupLogging()
	home, _ := os.UserHomeDir()
	folder := filepath.Join(home, "Downloads", "Wasel")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		fatalf("تعذر إنشاء مجلد الاستقبال: %v", err)
	}
	pcName, _ := os.Hostname()
	if pcName == "" {
		pcName = "Windows PC"
	}
	settings := loadSettings()
	if settings.Token == "" {
		settings.Token = newToken()
		_ = saveSettings(settings)
	}
	identity, err := loadOrCreateIdentity()
	if err != nil {
		fatalf("تعذر تجهيز شهادة التشفير: %v", err)
	}
	s := &server{
		token:     settings.Token,
		identity:  identity,
		pcName:    pcName,
		folder:    folder,
		transfers: map[string]*transferState{},
		settings:  settings,
		update:    updateState{State: "idle", Message: "لسه ما اتحققناش من التحديثات."},
		quitCh:    make(chan struct{}),
	}
	go cleanupOldExecutable()

	// Phone-facing listener: TLS on the LAN. The phone pins this PC's
	// certificate fingerprint from the QR code before sending anything.
	phoneLn, port, err := listenFirst(defaultPort)
	if err != nil {
		fatalf("تعذر فتح منفذ الشبكة: %v", err)
	}
	s.port = port

	// Dashboard listener: plain HTTP bound to loopback only, so the QR
	// code and controls never leave this PC and the browser shows no
	// certificate warning.
	dashLn, dashPort, err := listenLoopbackFirst(dashboardPort)
	if err != nil {
		fatalf("تعذر فتح لوحة التحكم: %v", err)
	}
	s.dashPort = dashPort

	dashMux := http.NewServeMux()
	dashMux.HandleFunc("/", s.handleDashboard)
	dashMux.HandleFunc("/favicon.svg", s.loopbackOnly(s.handleFavicon))
	dashMux.HandleFunc("/qr.png", s.loopbackOnly(s.handleQR))
	dashMux.HandleFunc("/v1/status", s.loopbackOnly(s.handleStatus))
	dashMux.HandleFunc("/v1/rotate-token", s.loopbackOnly(s.handleRotate))
	dashMux.HandleFunc("/v1/open-folder", s.loopbackOnly(s.handleOpenFolder))
	dashMux.HandleFunc("/v1/update/check", s.loopbackOnly(s.handleUpdateCheck))
	dashMux.HandleFunc("/v1/update/apply", s.loopbackOnly(s.handleUpdateApply))
	dashMux.HandleFunc("/v1/quit", s.loopbackOnly(s.handleQuit))
	dashMux.HandleFunc("/v1/phone/list", s.loopbackOnly(s.handlePhoneList))
	dashMux.HandleFunc("/v1/phone/download", s.loopbackOnly(s.handlePhoneDownload))
	dashMux.HandleFunc("/v1/phone/thumb", s.loopbackOnly(s.handlePhoneThumb))

	phoneMux := http.NewServeMux()
	phoneMux.HandleFunc("/v1/hello", s.tokenOnly(s.handleHello))
	phoneMux.HandleFunc("/v1/upload-state", s.tokenOnly(s.handleUploadState))
	phoneMux.HandleFunc("/v1/upload", s.tokenOnly(s.handleUpload))
	phoneMux.HandleFunc("/v1/phone/poll", s.tokenOnly(s.handlePhonePoll))
	phoneMux.HandleFunc("/v1/phone/result", s.tokenOnly(s.handlePhoneResult))
	phoneMux.HandleFunc("/v1/phone/blob", s.tokenOnly(s.handlePhoneBlob))

	go s.discoveryResponder()
	go s.checkForUpdate() // non-blocking; dashboard shows the result

	dashURL := fmt.Sprintf("http://127.0.0.1:%d/", dashPort)
	log.Printf("واصل %s يعمل الآن (اتصال مشفّر TLS)، لوحة التحكم المحلية %s، مجلد الاستقبال %s",
		appVersion, dashURL, folder)

	errs := make(chan error, 2)
	go func() {
		dashServer := &http.Server{Handler: dashMux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 64 << 10}
		errs <- dashServer.Serve(tunedListener{dashLn})
	}()
	go func() {
		phoneServer := &http.Server{Handler: phoneMux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 64 << 10, TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}}
		errs <- phoneServer.Serve(tls.NewListener(tunedListener{phoneLn}, s.tlsConfig()))
	}()
	go func() {
		if err := <-errs; err != nil {
			fatalf("توقف البرنامج بسبب خطأ: %v", err)
		}
	}()

	if headless() {
		// Local tests only: serve until quit is requested.
		<-s.quitCh
		log.Print("أُغلق واصل بطلب من الواجهة.")
		return
	}
	// The product surface: Wasel's own native app window. The dashboard
	// is served on loopback internally and shown inside this window —
	// the user is never sent to Chrome or any external browser, and
	// there is no console window (GUI subsystem build).
	if err := showAppWindow(dashURL, s.quitCh); err != nil {
		// Only reachable when the WebView2 runtime is missing (rare:
		// it ships with Windows 10/11). Keep the program usable rather
		// than dead, and say so in the log.
		log.Printf("تعذر فتح نافذة البرنامج (%v) — فتح اللوحة في المتصفح كحل احتياطي.", err)
		showErrorMessage("واصل",
			"تعذر فتح نافذة البرنامج لأن مكوّن WebView2 مش موجود على الجهاز. هنفتح لوحة واصل في المتصفح المرة دي، ويفضل تثبيت WebView2 Runtime من مايكروسوفت.")
		openBrowser(dashURL)
		<-s.quitCh
	}
	log.Print("أُغلقت نافذة واصل — إيقاف البرنامج.")
}

func newToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// tunedListener applies LAN transfer socket tuning to every accepted
// connection: TCP_NODELAY (no Nagle delay on the TLS stream) and large
// send/receive buffers so a fast Wi-Fi link is never window-limited.
type tunedListener struct{ net.Listener }

func (l tunedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
			_ = tc.SetReadBuffer(1 << 20)
			_ = tc.SetWriteBuffer(1 << 20)
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(30 * time.Second)
		}
	}
	return c, err
}

func listenFirst(preferred int) (net.Listener, int, error) {
	// After a self-update restart the old process may still hold the port
	// for a moment; wait for it so the phone pairing (host+port) stays valid.
	attempts := 1
	if os.Getenv("WASEL_RESTARTED") != "" {
		attempts = 25
	}
	var ln net.Listener
	var err error
	for i := 0; i < attempts; i++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", preferred))
		if err == nil {
			return ln, preferred, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	ln, err = net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		return nil, 0, err
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}

func listenLoopbackFirst(preferred int) (net.Listener, int, error) {
	attempts := 1
	if os.Getenv("WASEL_RESTARTED") != "" {
		attempts = 25
	}
	var ln net.Listener
	var err error
	for i := 0; i < attempts; i++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferred))
		if err == nil {
			return ln, preferred, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	ln, err = net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, 0, err
	}
	return ln, ln.Addr().(*net.TCPAddr).Port, nil
}

// lanHosts returns the PC's private IPv4 addresses, most useful first
// (192.168.43.x hotspot subnet and 192.168.x.x before 10.x / 172.16.x).
func lanHosts() []string {
	var hosts []string
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipnet.IP.To4()
			if ip == nil || !isPrivateLanIP(ip) {
				continue
			}
			hosts = append(hosts, ip.String())
		}
	}
	sort.SliceStable(hosts, func(i, j int) bool {
		return hostScore(hosts[i]) < hostScore(hosts[j])
	})
	if len(hosts) == 0 {
		hosts = []string{"127.0.0.1"}
	}
	return hosts
}

// isPrivateLanIP is the hard local-only guard on the PC side: QR codes
// and discovery only ever advertise private/link-local LAN addresses
// (10/8, 172.16/12, 192.168/16, 169.254/16), never a public address, so
// the phone can never be pointed at the internet for a transfer.
func isPrivateLanIP(ip net.IP) bool {
	ip = ip.To4()
	if ip == nil {
		return false
	}
	switch {
	case ip[0] == 10:
		return true
	case ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31:
		return true
	case ip[0] == 192 && ip[1] == 168:
		return true
	case ip[0] == 169 && ip[1] == 254:
		return true
	}
	return false
}

// filterPrivateLanHosts drops every non-LAN address from a candidate list.
func filterPrivateLanHosts(candidates []string) []string {
	var out []string
	for _, h := range candidates {
		if ip := net.ParseIP(h); ip != nil && isPrivateLanIP(ip) {
			out = append(out, h)
		}
	}
	return out
}

func hostScore(ip string) int {
	switch {
	case strings.HasPrefix(ip, "192.168.43."):
		return 0 // phone hotspot gateway subnet
	case strings.HasPrefix(ip, "192.168."):
		return 1
	case strings.HasPrefix(ip, "10."):
		return 2
	default:
		return 3
	}
}

func (s *server) pairingPayload() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"v": 2, "app": "wasel", "name": s.pcName, "port": s.port,
		"hosts": lanHosts(), "token": s.token, "issuedAt": time.Now().Unix(),
		"tls": true, "fp": s.identity.fingerprint,
	}
}

// --- middleware -----------------------------------------------------------

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *server) loopbackOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "loopback only"})
			return
		}
		next(w, r)
	}
}

func (s *server) tokenOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		supplied := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		expected := s.token
		s.mu.Unlock()
		if subtle.ConstantTimeCompare([]byte(supplied), []byte(expected)) != 1 {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "bad token"})
			return
		}
		next(w, r)
	}
}

// --- dashboard (loopback) -------------------------------------------------

func (s *server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if !isLoopback(r) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, dashboardHTML)
}

func (s *server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprint(w, faviconSVG)
}

func (s *server) handleQR(w http.ResponseWriter, r *http.Request) {
	payload, _ := json.Marshal(s.pairingPayload())
	png, err := qrcode.Encode(string(payload), qrcode.Medium, 512)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(png)
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	transfers := make([]*transferState, 0, len(s.order))
	for _, id := range s.order {
		t := *s.transfers[id]
		transfers = append(transfers, &t)
	}
	lastPhone, lastSeen := s.lastPhone, s.lastSeen
	s.mu.Unlock()

	var files []receivedFile
	entries, _ := os.ReadDir(s.folder)
	for _, e := range entries {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".part") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, receivedFile{e.Name(), info.Size(), info.ModTime().Unix()})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].At > files[j].At })
	if len(files) > 30 {
		files = files[:30]
	}
	if files == nil {
		files = []receivedFile{}
	}

	now := time.Now().Unix()
	writeJSON(w, http.StatusOK, map[string]any{
		"pcName": s.pcName, "version": appVersion, "versionCode": appVersionCode, "port": s.port,
		"tls": true, "encrypted": true, "fingerprint": s.fingerprint(),
		"hosts": lanHosts(), "folder": s.folder,
		"lastPhone": lastPhone, "lastSeen": lastSeen, "now": now,
		"phoneConnected": lastSeen > 0 && now-lastSeen < 180,
		"phoneState":     phoneStateOf(lastSeen, now),
		"update":         s.updateSnapshot(),
		"phoneBrowse":    s.browseSnapshot(),
		"transfers":      transfers, "files": files,
	})
}

func phoneStateOf(lastSeen, now int64) string {
	if lastSeen == 0 {
		return "disconnected"
	}
	switch age := now - lastSeen; {
	case age < 45:
		return "connected"
	case age < 180:
		return "waking"
	default:
		return "disconnected"
	}
}

func (s *server) handleRotate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	// A new QR code revokes the old pairing completely: new token AND a
	// new TLS identity, so a phone holding the old QR fails fingerprint
	// pinning and is guided to rescan instead of silently reconnecting.
	identity, err := rotateIdentity()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "تعذر إنشاء هوية تشفير جديدة"})
		return
	}
	s.mu.Lock()
	s.identity = identity
	s.token = newToken()
	s.settings.Token = s.token
	settings := s.settings
	s.mu.Unlock()
	_ = saveSettings(settings)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fingerprint": identity.fingerprint})
}

func (s *server) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	openFolder(s.folder)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handleQuit stops the program cleanly from the app window UI (there is
// no console to close). Closing the window itself also quits.
func (s *server) handleQuit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	s.requestQuit()
}

func (s *server) requestQuit() {
	s.quitOnce.Do(func() { close(s.quitCh) })
}

// --- phone endpoints (token) ----------------------------------------------

func (s *server) touchPhone(r *http.Request) {
	name, _ := url.QueryUnescape(r.Header.Get("X-Device-Name"))
	s.mu.Lock()
	if name != "" {
		s.lastPhone = name
	}
	s.lastSeen = time.Now().Unix()
	s.mu.Unlock()
}

func (s *server) handleHello(w http.ResponseWriter, r *http.Request) {
	s.touchPhone(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "app": "wasel", "name": s.pcName, "version": appVersion,
		"versionCode": appVersionCode, "serverTime": time.Now().Unix(),
		"tls": true, "encrypted": true, "fingerprint": s.fingerprint(),
	})
}

func partPath(folder, transferID string) (string, error) {
	if transferID == "" || len(transferID) > 80 {
		return "", fmt.Errorf("bad transfer id")
	}
	for _, c := range transferID {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
		if !ok {
			return "", fmt.Errorf("bad transfer id")
		}
	}
	return filepath.Join(folder, ".wasel-"+transferID+".part"), nil
}

func (s *server) handleUploadState(w http.ResponseWriter, r *http.Request) {
	part, err := partPath(s.folder, r.URL.Query().Get("transferId"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	var received int64
	if info, err := os.Stat(part); err == nil {
		received = info.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{"received": received})
}

func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)

	transferID := r.Header.Get("X-Transfer-Id")
	rawName, _ := url.QueryUnescape(r.Header.Get("X-File-Name"))
	device, _ := url.QueryUnescape(r.Header.Get("X-Device-Name"))
	total, err := strconv.ParseInt(r.Header.Get("X-File-Size"), 10, 64)
	if err != nil || total < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad X-File-Size"})
		return
	}
	offset, _ := strconv.ParseInt(r.Header.Get("X-Offset"), 10, 64)
	if offset < 0 || offset > total {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad X-Offset"})
		return
	}
	part, err := partPath(s.folder, transferID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	name := filepath.Base(strings.ReplaceAll(rawName, "\\", "/"))
	if name == "." || name == "/" || strings.TrimSpace(name) == "" {
		name = "ملف-بدون-اسم"
	}

	// Resume sanity: the .part must be exactly `offset` bytes.
	var existing int64
	if info, err := os.Stat(part); err == nil {
		existing = info.Size()
	}
	if existing != offset {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "offset mismatch", "received": existing,
		})
		return
	}

	now := time.Now()
	s.mu.Lock()
	t, ok := s.transfers[transferID]
	if !ok {
		t = &transferState{ID: transferID, StartedAt: now.Unix()}
		s.transfers[transferID] = t
		s.order = append([]string{transferID}, s.order...)
		if len(s.order) > 50 {
			delete(s.transfers, s.order[len(s.order)-1])
			s.order = s.order[:50]
		}
	}
	t.Name, t.Device, t.Total = name, device, total
	t.Received, t.Done, t.Failed = offset, false, ""
	t.UpdatedAt = now.Unix()
	t.bytesAtWin, t.winStart, t.SpeedBps = offset, now, 0
	s.mu.Unlock()

	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		s.failTransfer(transferID, err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	// 1 MiB streaming buffer, plain Read (never wait to fill), and
	// progress state updated at most every 200ms so bookkeeping can
	// never throttle the byte stream.
	buf := make([]byte, 1<<20)
	received := offset
	var copyErr error
	lastProgress := time.Now()
	for received < total {
		want := int64(len(buf))
		if rem := total - received; rem < want {
			want = rem
		}
		n, rerr := r.Body.Read(buf[:want])
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			received += int64(n)
			if received == total || time.Since(lastProgress) >= 200*time.Millisecond {
				s.progress(transferID, received)
				lastProgress = time.Now()
			}
		}
		if rerr != nil {
			if rerr != io.EOF || received < total {
				copyErr = rerr
			}
			break
		}
	}
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil || received != total {
		// Keep the .part so the phone can resume; report what we have.
		msg := "انقطع الاتصال قبل اكتمال الملف"
		if copyErr != nil && received == total {
			msg = copyErr.Error()
		}
		s.failTransfer(transferID, msg)
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": msg, "received": received,
		})
		return
	}

	final := uniquePath(s.folder, name)
	if err := os.Rename(part, final); err != nil {
		s.failTransfer(transferID, err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	s.mu.Lock()
	if t, ok := s.transfers[transferID]; ok {
		t.Done = true
		t.Received = total
		t.FinalName = filepath.Base(final)
		t.UpdatedAt = time.Now().Unix()
		t.SpeedBps = 0
	}
	s.mu.Unlock()
	log.Printf("وصل ملف: %s (%s)", filepath.Base(final), humanSize(total))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "name": filepath.Base(final), "size": total,
	})
}

func (s *server) progress(id string, received int64) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transfers[id]
	if !ok {
		return
	}
	t.Received = received
	t.UpdatedAt = now.Unix()
	if elapsed := now.Sub(t.winStart).Seconds(); elapsed >= 0.5 {
		t.SpeedBps = int64(float64(received-t.bytesAtWin) / elapsed)
		t.bytesAtWin = received
		t.winStart = now
	}
}

func (s *server) failTransfer(id, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.transfers[id]; ok {
		t.Failed = msg
		t.UpdatedAt = time.Now().Unix()
		t.SpeedBps = 0
	}
}

func uniquePath(folder, name string) string {
	candidate := filepath.Join(folder, name)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(folder, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

// --- discovery --------------------------------------------------------------

func (s *server) discoveryResponder() {
	conn, err := net.ListenPacket("udp", fmt.Sprintf(":%d", discoveryPort))
	if err != nil {
		log.Printf("تنبيه: تعذر تشغيل الاكتشاف التلقائي (%v) — الاتصال بـ QR يعمل كالمعتاد.", err)
		return
	}
	defer conn.Close()
	buf := make([]byte, 512)
	for {
		n, addr, err := conn.ReadFrom(buf)
		if err != nil {
			return
		}
		if strings.TrimSpace(string(buf[:n])) != discoverMagic {
			continue
		}
		// Discovery only reveals where the PC is — never the token and
		// never the fingerprint. Trust comes from the QR code alone, so
		// a LAN stranger cannot redirect the phone to a fake PC.
		reply, _ := json.Marshal(map[string]any{
			"app": "wasel", "name": s.pcName, "port": s.port, "hosts": lanHosts(),
			"tls": true,
		})
		_, _ = conn.WriteTo(reply, addr)
	}
}

// --- helpers ----------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func humanSize(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
