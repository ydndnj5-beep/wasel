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
	appVersion     = "1.6.1"
	appVersionCode = 15
	defaultPort    = 47821 // phone-facing TLS port (in the QR code)
	dashboardPort  = 47823 // loopback-only dashboard port
	discoveryPort  = 47822
	webdavPort     = 47824 // loopback-only WebDAV for Windows Explorer
	discoverMagic  = "WASEL_DISCOVER_V1"
)

type transferState struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Device    string `json:"device"`
	Total     int64  `json:"total"`
	Received  int64  `json:"received"`
	Done      bool   `json:"done"`
	Failed    string `json:"failed,omitempty"`
	StartedAt int64  `json:"startedAt"`
	UpdatedAt int64  `json:"updatedAt"`
	FinalName string `json:"finalName,omitempty"`
	// State: active | paused | cancelled | done | failed | preparing.
	State string `json:"state"`
	// Kind: file | group (a whole folder, children carry GroupID).
	Kind       string `json:"kind,omitempty"`
	GroupID    string `json:"groupId,omitempty"`
	RelPath    string `json:"relPath,omitempty"`
	FilesTotal int    `json:"filesTotal,omitempty"`
	FilesDone  int    `json:"filesDone,omitempty"`
	bytesAtWin int64
	winStart   time.Time
	SpeedBps   int64 `json:"speedBps"`
	// Internal bookkeeping (never serialized).
	control string // "" | pause | cancel — checked by upload streams
	fileID  string // phone file id for pull downloads (resume re-queue)
	source  string // phone | pull
	ranges  [][2]int64
	fileMu  *sync.Mutex
}

type receivedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	At   int64  `json:"at"`
}

// wifiInfo is what the phone reports about its Wi-Fi link (frequency,
// negotiated link speed, signal) for the speed diagnostic. -1/0 means
// the phone could not read it (permission/OEM differences).
type wifiInfo struct {
	FreqMHz  int   `json:"freqMHz"`
	LinkMbps int   `json:"linkMbps"`
	RSSI     int   `json:"rssi"`
	At       int64 `json:"at"`
}

// linkInfo is what the phone reports about its current link: USB
// cable tethering active or not, and whether mobile data is on
// (warning state — the PC must never draw on the phone plan).
type linkInfo struct {
	Cable        bool  `json:"cable"`
	MobileDataOn bool  `json:"mobileDataOn"`
	At           int64 `json:"at"`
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
	// v1.6.0: speed diagnostic, folder groups, Explorer WebDAV.
	wifi      wifiInfo
	lastSpeed int64
	// v1.6.1: USB cable mode.
	phoneLink   string // "cable" | "wifi" | "" — from the phone's source IP
	phoneAddr   string
	link        linkInfo
	groupRoots  map[string]string
	davToken    string
	davPort     int
	fetchMu     sync.Mutex
	fetches     map[string]*fetchSession
	davDirCache map[string]davDirEntry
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
		token:      settings.Token,
		identity:   identity,
		pcName:     pcName,
		folder:     folder,
		transfers:  map[string]*transferState{},
		settings:   settings,
		update:     updateState{State: "idle", Message: "لسه ما اتحققناش من التحديثات."},
		quitCh:     make(chan struct{}),
		groupRoots: map[string]string{},
		davToken:   newToken(),
		fetches:    map[string]*fetchSession{},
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
	dashMux.HandleFunc("/v1/transfer/control", s.loopbackOnly(s.handleTransferControl))
	dashMux.HandleFunc("/v1/explorer/open", s.loopbackOnly(s.handleExplorerOpen))

	phoneMux := http.NewServeMux()
	phoneMux.HandleFunc("/v1/hello", s.tokenOnly(s.handleHello))
	phoneMux.HandleFunc("/v1/upload-state", s.tokenOnly(s.handleUploadState))
	phoneMux.HandleFunc("/v1/upload", s.tokenOnly(s.handleUpload))
	phoneMux.HandleFunc("/v1/transfer-state", s.tokenOnly(s.handlePhoneTransferState))
	phoneMux.HandleFunc("/v1/phone/poll", s.tokenOnly(s.handlePhonePoll))
	phoneMux.HandleFunc("/v1/phone/result", s.tokenOnly(s.handlePhoneResult))
	phoneMux.HandleFunc("/v1/phone/blob", s.tokenOnly(s.handlePhoneBlob))
	phoneMux.HandleFunc("/v1/phone/fetch-stream", s.tokenOnly(s.handlePhoneFetchStream))

	// Explorer WebDAV: loopback ONLY, random token in the path, read-only.
	// It proxies to the phone over the existing authenticated channel;
	// nothing is exposed to the LAN.
	if davLn, davPort, err := listenLoopbackFirst(webdavPort); err == nil {
		s.davPort = davPort
		go func() {
			davServer := &http.Server{Handler: http.HandlerFunc(s.handleWebDAV),
				ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 300 * time.Second,
				MaxHeaderBytes: 64 << 10}
			_ = davServer.Serve(tunedListener{davLn})
		}()
	} else {
		log.Printf("تنبيه: تعذر تشغيل عرض ملفات الموبايل في مستكشف ويندوز (%v)", err)
	}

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
			_ = tc.SetReadBuffer(4 << 20)
			_ = tc.SetWriteBuffer(4 << 20)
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

// --- USB cable (tethering) link detection (v1.6.1) -------------------
// Android USB tethering gives the PC a RNDIS/NCM adapter, typically on
// 192.168.42.0/24 with the phone as gateway (.129). The cable path is
// the fastest link the user has (his router is 2.4GHz-only), so it is
// advertised first in QR/discovery and preferred by the phone.

func isCableSubnetIP(ip net.IP) bool {
	ip = ip.To4()
	return ip != nil && ip[0] == 192 && ip[1] == 168 && ip[2] == 42
}

func isCableIfaceName(name string) bool {
	n := strings.ToLower(name)
	for _, k := range []string{"rndis", "remote ndis", "usb", "ncm", "tether"} {
		if strings.Contains(n, k) {
			return true
		}
	}
	return false
}

type lanAddr struct {
	ip    string
	cable bool
}

// lanAddrs lists the PC's private IPv4 addresses, cable (USB
// tethering) addresses first, then hotspot subnet, then the rest.
func lanAddrs() []lanAddr {
	var out []lanAddr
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
			out = append(out, lanAddr{ip.String(),
				isCableSubnetIP(ip) || isCableIfaceName(iface.Name)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].cable != out[j].cable {
			return out[i].cable
		}
		return hostScore(out[i].ip) < hostScore(out[j].ip)
	})
	if len(out) == 0 {
		out = []lanAddr{{"127.0.0.1", false}}
	}
	return out
}

// lanHosts returns the PC's private IPv4 addresses, cable first.
func lanHosts() []string {
	var hosts []string
	for _, a := range lanAddrs() {
		hosts = append(hosts, a.ip)
	}
	return hosts
}

// cableHosts returns only the USB-tethering addresses (may be empty).
func cableHosts() []string {
	hosts := []string{}
	for _, a := range lanAddrs() {
		if a.cable {
			hosts = append(hosts, a.ip)
		}
	}
	return hosts
}

// classifyPhoneLink decides whether the phone reached us over the USB
// cable: its source IP is on the tethering subnet, or shares a /24
// with one of our cable-interface addresses.
func classifyPhoneLink(remoteIP string) string {
	ip := net.ParseIP(remoteIP)
	if ip == nil {
		return ""
	}
	if isCableSubnetIP(ip) {
		return "cable"
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return "wifi"
	}
	for _, a := range lanAddrs() {
		if !a.cable {
			continue
		}
		ours := net.ParseIP(a.ip).To4()
		if ours != nil && ours[0] == ip4[0] && ours[1] == ip4[1] && ours[2] == ip4[2] {
			return "cable"
		}
	}
	return "wifi"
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
	case strings.HasPrefix(ip, "192.168.42."):
		return -1 // USB cable tethering subnet — fastest path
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
		"hosts": lanHosts(), "cableHosts": cableHosts(),
		"token": s.token, "issuedAt": time.Now().Unix(),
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
	wifi, lastSpeed := s.wifi, s.lastSpeed
	phoneLink, link := s.phoneLink, s.link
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
		"wifi":  wifi,
		"speed": speedDiag(wifi, lastSpeed, phoneLink),
		"cable": map[string]any{
			"present":      len(cableHosts()) > 0,
			"hosts":        cableHosts(),
			"phoneLink":    phoneLink,
			"phoneCable":   link.Cable,
			"mobileDataOn": link.MobileDataOn,
		},
		"explorer": s.explorerInfo(),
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
	remoteIP, _, _ := net.SplitHostPort(r.RemoteAddr)
	link := classifyPhoneLink(remoteIP)
	s.mu.Lock()
	if name != "" {
		s.lastPhone = name
	}
	s.lastSeen = time.Now().Unix()
	if link != "" {
		s.phoneLink = link
		s.phoneAddr = remoteIP
	}
	s.mu.Unlock()
}

func (s *server) handleHello(w http.ResponseWriter, r *http.Request) {
	s.touchPhone(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "app": "wasel", "name": s.pcName, "version": appVersion,
		"versionCode": appVersionCode, "serverTime": time.Now().Unix(),
		"tls": true, "encrypted": true, "fingerprint": s.fingerprint(),
		"hosts": lanHosts(), "cableHosts": cableHosts(),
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
	transferID := r.URL.Query().Get("transferId")
	part, err := partPath(s.folder, transferID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	s.mu.Lock()
	t := s.transfers[transferID]
	var received int64
	var ranges [][2]int64
	state := ""
	complete := false
	if t != nil {
		received = t.Received
		ranges = append(ranges, t.ranges...)
		state = t.State
		complete = t.Done
	}
	s.mu.Unlock()
	if len(ranges) == 0 {
		// Sequential-mode resume: the .part size is the offset (the
		// in-memory progress counter only ticks every 200ms, so an
		// interruption can leave it behind the real bytes on disk).
		// In parallel mode the file is preallocated to full size, so
		// only trust the size when it is below the total.
		if info, err := os.Stat(part); err == nil {
			if t == nil || t.Total == 0 || info.Size() < t.Total {
				if info.Size() > received {
					received = info.Size()
				}
			}
		}
	}
	if ranges == nil {
		ranges = [][2]int64{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"received": received, "ranges": ranges, "state": state,
		"complete": complete,
	})
}

// getOrCreateTransferLocked returns the transfer row, creating it at the
// top of the list. Caller holds s.mu.
func (s *server) getOrCreateTransferLocked(id string) *transferState {
	t, ok := s.transfers[id]
	if !ok {
		t = &transferState{ID: id, State: "active", Kind: "file",
			StartedAt: time.Now().Unix(), fileMu: &sync.Mutex{}}
		s.transfers[id] = t
		s.order = append([]string{id}, s.order...)
		if len(s.order) > 200 {
			// Drop oldest finished rows only; never an active one.
			for i := len(s.order) - 1; i >= 0 && len(s.order) > 200; i-- {
				old := s.transfers[s.order[i]]
				if old != nil && (old.Done || old.State == "cancelled" || old.State == "failed") {
					delete(s.transfers, s.order[i])
					s.order = append(s.order[:i], s.order[i+1:]...)
				}
			}
		}
	}
	if t.fileMu == nil {
		t.fileMu = &sync.Mutex{}
	}
	return t
}

// sanitizeRelPath validates a folder-relative destination path from the
// phone/PC queue: forward slashes, no drive, no "." or ".." segments,
// no Windows-illegal characters. Returns "" when invalid.
func sanitizeRelPath(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	if strings.HasPrefix(rel, "/") {
		return "" // absolute paths are never a relative destination
	}
	rel = strings.Trim(rel, "/")
	if rel == "" || len(rel) > 900 {
		return ""
	}
	parts := strings.Split(rel, "/")
	if len(parts) > 32 {
		return ""
	}
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || p == "." || p == ".." || len(p) > 180 {
			return ""
		}
		for _, c := range p {
			if c < 0x20 || strings.ContainsRune(`<>:"|?*`, c) {
				return ""
			}
		}
		parts[i] = p
	}
	return strings.Join(parts, "/")
}

// groupRootLocked picks (once) the destination folder for a folder
// transfer, numbering it if a folder with that name already exists.
// Caller holds s.mu.
func (s *server) groupRootLocked(groupID, rootName string) string {
	if root, ok := s.groupRoots[groupID]; ok {
		return root
	}
	root := uniquePath(s.folder, rootName)
	s.groupRoots[groupID] = root
	return root
}

// destinationFor resolves where a finished file lands: plain receive
// folder, a relative path, or inside its folder-transfer root.
func (s *server) destinationFor(t *transferState, name string) string {
	rel := sanitizeRelPath(t.RelPath)
	if rel == "" {
		return uniquePath(s.folder, name)
	}
	parts := strings.Split(rel, "/")
	if t.GroupID != "" {
		s.mu.Lock()
		root := s.groupRootLocked(t.GroupID, parts[0])
		s.mu.Unlock()
		dest := filepath.Join(append([]string{root}, parts[1:]...)...)
		_ = os.MkdirAll(filepath.Dir(dest), 0o755)
		if _, err := os.Stat(dest); err == nil {
			dest = uniquePath(filepath.Dir(dest), filepath.Base(dest))
		}
		return dest
	}
	dest := filepath.Join(append([]string{s.folder}, parts...)...)
	_ = os.MkdirAll(filepath.Dir(dest), 0o755)
	if _, err := os.Stat(dest); err == nil {
		dest = uniquePath(filepath.Dir(dest), filepath.Base(dest))
	}
	return dest
}

// finalizeTransfer renames a complete .part to its destination and
// marks the row done. Caller must NOT hold s.mu.
func (s *server) finalizeTransfer(t *transferState, part, name string, total int64) (string, error) {
	final := s.destinationFor(t, name)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(part, final); err != nil {
		return "", err
	}
	s.mu.Lock()
	t.Done = true
	t.State = "done"
	t.Received = total
	t.FinalName = filepath.Base(final)
	t.UpdatedAt = time.Now().Unix()
	t.SpeedBps = 0
	s.updateGroupLocked(t.GroupID)
	s.mu.Unlock()
	log.Printf("وصل ملف: %s (%s)", final, humanSize(total))
	return filepath.Base(final), nil
}

// updateGroupLocked recomputes a folder group's aggregate row from its
// children. Caller holds s.mu.
func (s *server) updateGroupLocked(groupID string) {
	if groupID == "" {
		return
	}
	g := s.transfers[groupID]
	if g == nil {
		return
	}
	var total, received int64
	filesTotal, filesDone := 0, 0
	anyActive, anyPaused, anyFailed := false, false, false
	for _, t := range s.transfers {
		if t.GroupID != groupID || t.ID == groupID {
			continue
		}
		total += t.Total
		received += t.Received
		filesTotal++
		switch {
		case t.Done:
			filesDone++
		case t.State == "paused":
			anyPaused = true
		case t.State == "failed":
			anyFailed = true
		case t.State == "cancelled":
		default:
			anyActive = true
		}
	}
	if g.State != "preparing" || filesTotal > 0 {
		g.Total = total
	}
	g.Received = received
	g.FilesTotal = filesTotal
	g.FilesDone = filesDone
	g.UpdatedAt = time.Now().Unix()
	switch {
	case g.control == "cancel" || g.State == "cancelled":
		g.State = "cancelled"
	case filesTotal > 0 && filesDone == filesTotal:
		g.Done = true
		g.State = "done"
		g.SpeedBps = 0
	case anyActive:
		if g.State != "preparing" {
			g.State = "active"
		}
	case anyPaused:
		g.State = "paused"
		g.SpeedBps = 0
	case anyFailed:
		g.State = "failed"
		g.SpeedBps = 0
	}
}

// mergeRange adds [start,end) to the covered set; returns covered bytes.
func mergeRange(ranges [][2]int64, start, end int64) ([][2]int64, int64) {
	if end <= start {
		var covered int64
		for _, r := range ranges {
			covered += r[1] - r[0]
		}
		return ranges, covered
	}
	ranges = append(ranges, [2]int64{start, end})
	sort.Slice(ranges, func(i, j int) bool { return ranges[i][0] < ranges[j][0] })
	merged := ranges[:0]
	for _, r := range ranges {
		if len(merged) > 0 && r[0] <= merged[len(merged)-1][1] {
			if r[1] > merged[len(merged)-1][1] {
				merged[len(merged)-1][1] = r[1]
			}
		} else {
			merged = append(merged, r)
		}
	}
	var covered int64
	for _, r := range merged {
		covered += r[1] - r[0]
	}
	return merged, covered
}

// controlOf reports the pause/cancel flag for a transfer (or its group).
func (s *server) controlOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.transfers[id]
	if t == nil {
		return ""
	}
	if t.control != "" {
		return t.control
	}
	if t.GroupID != "" {
		if g := s.transfers[t.GroupID]; g != nil {
			return g.control
		}
	}
	return ""
}

// handleUpload receives one file stream. Two modes:
//   - Sequential (legacy/small files): X-Offset resume, append to .part.
//   - Parallel ranges (large files, v1.6.0): X-Range-Start/End chunks
//     written at their offsets into a preallocated .part, several
//     streams at once; the range map tracks coverage for resume and
//     completion. This is what lets one big file use the whole Wi-Fi
//     link instead of one connection's window/RTT limit.
//
// Pause/cancel: the control flag is checked while streaming; a paused
// transfer keeps its .part for resume, a cancelled one deletes it.
func (s *server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)

	transferID := r.Header.Get("X-Transfer-Id")
	rawName, _ := url.QueryUnescape(r.Header.Get("X-File-Name"))
	device, _ := url.QueryUnescape(r.Header.Get("X-Device-Name"))
	relPath, _ := url.QueryUnescape(r.Header.Get("X-Rel-Path"))
	groupID := r.Header.Get("X-Group-Id")
	total, err := strconv.ParseInt(r.Header.Get("X-File-Size"), 10, 64)
	if err != nil || total < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad X-File-Size"})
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
	if relPath != "" && sanitizeRelPath(relPath) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad X-Rel-Path"})
		return
	}

	rangeStart, rangeErr1 := strconv.ParseInt(r.Header.Get("X-Range-Start"), 10, 64)
	rangeEnd, rangeErr2 := strconv.ParseInt(r.Header.Get("X-Range-End"), 10, 64)
	parallel := r.Header.Get("X-Range-Start") != "" && rangeErr1 == nil && rangeErr2 == nil
	if parallel && (rangeStart < 0 || rangeEnd < rangeStart || rangeEnd > total) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad range"})
		return
	}

	now := time.Now()
	s.mu.Lock()
	t := s.getOrCreateTransferLocked(transferID)
	if t.State == "cancelled" || t.control == "cancel" {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{"error": "cancelled"})
		return
	}
	if t.control == "pause" {
		received := t.Received
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "paused", "received": received})
		return
	}
	if t.Done {
		finalName := t.FinalName
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "name": finalName, "size": total,
			"received": total, "complete": true,
		})
		return
	}
	t.Name, t.Device, t.Total = name, device, total
	if relPath != "" {
		t.RelPath = relPath
	}
	if groupID != "" {
		t.GroupID = groupID
	}
	if t.source == "" {
		t.source = "phone"
	}
	t.State = "active"
	t.Failed = ""
	t.UpdatedAt = now.Unix()
	if t.winStart.IsZero() {
		t.bytesAtWin, t.winStart = t.Received, now
	}
	s.mu.Unlock()

	if parallel {
		s.handleUploadChunk(w, r, t, part, name, total, rangeStart, rangeEnd)
		return
	}

	offset, _ := strconv.ParseInt(r.Header.Get("X-Offset"), 10, 64)
	if offset < 0 || offset > total {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad X-Offset"})
		return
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
	s.mu.Lock()
	t.Received = offset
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
	control := ""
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
				if c := s.controlOf(transferID); c != "" && received < total {
					control = c
					break
				}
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
	if control != "" {
		s.applyControlStop(t, part, control)
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": control + "d", "received": received,
		})
		return
	}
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
	finalName, err := s.finalizeTransfer(t, part, name, total)
	if err != nil {
		s.failTransfer(transferID, err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "name": finalName, "size": total,
		"received": total, "complete": true,
	})
}

// handleUploadChunk writes one parallel range into the preallocated
// .part at its offset. Chunks are idempotent (retries rewrite the same
// bytes; coverage is a merged range set), so resume after pause, doze
// or a dropped stream only re-sends the missing ranges.
func (s *server) handleUploadChunk(w http.ResponseWriter, r *http.Request,
	t *transferState, part, name string, total, start, end int64) {
	t.fileMu.Lock()
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		// Preallocate once: sparse truncate, no sync writes later, and
		// parallel WriteAt never has to extend the file mid-transfer.
		if info, serr := f.Stat(); serr == nil && info.Size() != total {
			err = f.Truncate(total)
		}
	}
	t.fileMu.Unlock()
	if err != nil {
		s.failTransfer(t.ID, err.Error())
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	defer f.Close()

	buf := make([]byte, 1<<20)
	pos := start
	var copyErr error
	control := ""
	lastProgress := time.Now()
	for pos < end {
		want := int64(len(buf))
		if rem := end - pos; rem < want {
			want = rem
		}
		n, rerr := r.Body.Read(buf[:want])
		if n > 0 {
			if _, werr := f.WriteAt(buf[:n], pos); werr != nil {
				copyErr = werr
				break
			}
			pos += int64(n)
			if time.Since(lastProgress) >= 200*time.Millisecond {
				// Live progress: covered ranges + this in-flight chunk.
				s.mu.Lock()
				_, covered := mergeRange(append([][2]int64{}, t.ranges...), start, pos)
				s.mu.Unlock()
				s.progress(t.ID, covered)
				lastProgress = time.Now()
				if c := s.controlOf(t.ID); c != "" {
					control = c
					break
				}
			}
		}
		if rerr != nil {
			if rerr != io.EOF || pos < end {
				copyErr = rerr
			}
			break
		}
	}
	if control != "" {
		// Record the partial chunk coverage so resume is exact, then
		// stop. Pause keeps the .part; cancel deletes it.
		s.mu.Lock()
		t.ranges, t.Received = mergeRange(t.ranges, start, pos)
		received := t.Received
		s.mu.Unlock()
		s.applyControlStop(t, part, control)
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": control + "d", "received": received,
		})
		return
	}
	if copyErr != nil || pos != end {
		s.mu.Lock()
		t.ranges, t.Received = mergeRange(t.ranges, start, pos)
		received := t.Received
		s.mu.Unlock()
		s.progress(t.ID, received)
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"error": "انقطع الاتصال قبل اكتمال الجزء", "received": received,
		})
		return
	}

	s.mu.Lock()
	t.ranges, t.Received = mergeRange(t.ranges, start, end)
	covered := t.Received
	complete := covered >= total && !t.Done
	if complete {
		// Claim completion under the lock so parallel chunk handlers
		// cannot finalize twice.
		t.Done = true
	}
	s.mu.Unlock()
	s.progress(t.ID, covered)

	if complete {
		_ = f.Close()
		finalName, err := s.finalizeTransfer(t, part, name, total)
		if err != nil {
			s.mu.Lock()
			t.Done = false
			s.mu.Unlock()
			s.failTransfer(t.ID, err.Error())
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "name": finalName, "size": total,
			"received": total, "complete": true,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "received": covered, "complete": false,
	})
}

// applyControlStop settles a transfer after pause/cancel interrupted a
// stream: pause keeps the .part (resume from ranges/offset), cancel
// removes it. The row stays visible with its clear state.
func (s *server) applyControlStop(t *transferState, part, control string) {
	s.mu.Lock()
	if control == "cancel" {
		t.State = "cancelled"
		t.SpeedBps = 0
		t.ranges = nil
	} else {
		t.State = "paused"
		t.SpeedBps = 0
	}
	t.UpdatedAt = time.Now().Unix()
	s.updateGroupLocked(t.GroupID)
	s.mu.Unlock()
	if control == "cancel" {
		_ = os.Remove(part)
	}
}

func (s *server) progress(id string, received int64) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.transfers[id]
	if !ok {
		return
	}
	if received > t.Received || t.Done {
		t.Received = received
	}
	t.UpdatedAt = now.Unix()
	if elapsed := now.Sub(t.winStart).Seconds(); elapsed >= 0.5 {
		t.SpeedBps = int64(float64(t.Received-t.bytesAtWin) / elapsed)
		if t.SpeedBps > 0 {
			s.lastSpeed = t.SpeedBps
		}
		t.bytesAtWin = t.Received
		t.winStart = now
	}
	if t.GroupID != "" {
		s.updateGroupLocked(t.GroupID)
		if g := s.transfers[t.GroupID]; g != nil && g.State == "active" {
			// Group speed = sum of active children.
			var sum int64
			for _, c := range s.transfers {
				if c.GroupID == t.GroupID && c.ID != t.GroupID && c.State == "active" {
					sum += c.SpeedBps
				}
			}
			g.SpeedBps = sum
		}
	}
}

func (s *server) failTransfer(id, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.transfers[id]; ok {
		if t.Done || t.State == "paused" || t.State == "cancelled" {
			return // a deliberate stop is not a failure
		}
		t.Failed = msg
		t.State = "failed"
		t.UpdatedAt = time.Now().Unix()
		t.SpeedBps = 0
		s.updateGroupLocked(t.GroupID)
	}
}

// activeTransferLocked reports whether any file is mid-transfer, so
// thumbnail traffic can yield instead of contending for the link.
// Caller holds s.mu.
func (s *server) activeTransferLocked() bool {
	now := time.Now().Unix()
	for _, t := range s.transfers {
		// Fresh progress only: a stale "active" row (phone vanished)
		// must not block thumbnails forever.
		if t.Kind != "group" && t.State == "active" && !t.Done &&
			now-t.UpdatedAt < 30 {
			return true
		}
	}
	return false
}

// speedDiag turns the phone's Wi-Fi report + last measured rate into
// plain Arabic guidance. Honest ceiling: software can use the whole
// link (parallel streams), but the link itself is physics — band,
// distance and the router decide the maximum.
func speedDiag(w wifiInfo, lastSpeed int64, phoneLink string) map[string]any {
	band := "غير معروف"
	advice := "لأسرع نقل: وصّل التلفون بالكمبيوتر بكابل USB من خانة «النقل بالكابل»، أو خلي الجهازين على واي فاي 5GHz وقريبين من الراوتر."
	switch {
	case phoneLink == "cable":
		band = "كابل USB ⚡"
		advice = "أنت متصل بالكابل، دي أسرع حاجة ممكنة. خلي بيانات الهاتف مقفولة عشان الكمبيوتر ما يسحبش من باقتك في أي حاجة تانية."
		return map[string]any{
			"band": band, "freqMHz": w.FreqMHz, "linkMbps": w.LinkMbps,
			"rssi": w.RSSI, "lastSpeedBps": lastSpeed, "advice": advice,
			"link": "cable",
		}
	case w.FreqMHz >= 4900:
		band = "5GHz"
		advice = "أنت على 5GHz، دي أسرع حاجة. لو السرعة لسه قليلة قرّب من الراوتر وابعد عن الحيطان."
	case w.FreqMHz >= 2400 && w.FreqMHz < 3000:
		band = "2.4GHz"
		advice = "التلفون متصل على 2.4GHz، ودي سرعتها القصوى قليلة (غالبًا 3–6 ميجا/ثانية). أسرع حل: خانة «النقل بالكابل» تحت — وصّل كابل USB وهتلاحظ فرق كبير، أو وصّل التلفون على شبكة 5GHz لو الراوتر بيدعمها."
	}
	if w.RSSI != 0 && w.RSSI < -75 {
		advice += " إشارة الواي فاي ضعيفة دلوقتي، قرّب من الراوتر."
	}
	return map[string]any{
		"band": band, "freqMHz": w.FreqMHz, "linkMbps": w.LinkMbps,
		"rssi": w.RSSI, "lastSpeedBps": lastSpeed, "advice": advice,
		"link": phoneLink,
	}
}

// handleTransferControl is the dashboard pause/resume/cancel. It sets
// the control flag (upload streams stop within ~200ms), purges queued
// download commands on cancel, tells the phone via a control command,
// and on resume re-queues pull downloads / asks the phone to resume
// its uploads — always from the offset/ranges already received.
func (s *server) handleTransferControl(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"` // pause | resume | cancel
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil ||
		req.ID == "" || (req.Action != "pause" && req.Action != "resume" && req.Action != "cancel") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad control request"})
		return
	}
	s.mu.Lock()
	t := s.transfers[req.ID]
	if t == nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown transfer"})
		return
	}
	// Targets: the row itself plus, for a folder group, every child.
	targets := []*transferState{t}
	if t.Kind == "group" {
		for _, c := range s.transfers {
			if c.GroupID == t.ID && c.ID != t.ID {
				targets = append(targets, c)
			}
		}
	}
	var partsToDelete []string
	for _, x := range targets {
		switch req.Action {
		case "pause":
			if !x.Done && x.State != "cancelled" {
				x.control = "pause"
				x.State = "paused"
				x.SpeedBps = 0
			}
		case "resume":
			if !x.Done && x.State != "cancelled" {
				x.control = ""
				x.State = "active"
				x.Failed = ""
			}
		case "cancel":
			if !x.Done {
				x.control = "cancel"
				x.State = "cancelled"
				x.SpeedBps = 0
				x.ranges = nil
				if x.Kind != "group" {
					if part, err := partPath(s.folder, x.ID); err == nil {
						partsToDelete = append(partsToDelete, part)
					}
				}
			}
		}
		x.UpdatedAt = time.Now().Unix()
	}
	if req.Action == "cancel" {
		// Drop not-yet-delivered download commands for these transfers.
		ids := map[string]bool{}
		for _, x := range targets {
			ids[x.ID] = true
		}
		kept := s.browse.queue[:0]
		for _, cmd := range s.browse.queue {
			if cmd.Type == "download" && ids[cmd.TransferID] {
				continue
			}
			kept = append(kept, cmd)
		}
		s.browse.queue = kept
	}
	// Tell the phone (its upload queue / pull registry) and, on resume
	// of a pull download, re-queue the download with the same id so it
	// continues from the received ranges.
	for _, x := range targets {
		if x.Kind == "group" {
			continue
		}
		s.browse.seq++
		s.enqueueLocked(phoneCommand{
			ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "control",
			TransferID: x.ID, Action: req.Action,
		})
		if req.Action == "resume" && x.source == "pull" && x.fileID != "" && !x.Done {
			s.browse.seq++
			s.enqueueLocked(phoneCommand{
				ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "download",
				FileID: x.fileID, Name: x.Name, Size: x.Total,
				TransferID: x.ID, RelPath: x.RelPath, GroupID: x.GroupID,
			})
		}
	}
	if t.Kind == "group" {
		s.updateGroupLocked(t.ID)
		if req.Action == "pause" {
			t.State = "paused"
		}
		if req.Action == "cancel" {
			t.State = "cancelled"
		}
	}
	s.mu.Unlock()
	for _, part := range partsToDelete {
		_ = os.Remove(part)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handlePhoneTransferState lets the phone report pause/cancel/resume
// it initiated, so the PC row shows the same clear state and a cancel
// cleans the partial file here too.
func (s *server) handlePhoneTransferState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	var req struct {
		ID      string `json:"id"`
		State   string `json:"state"` // paused | cancelled | active
		Name    string `json:"name"`
		Total   int64  `json:"total"`
		GroupID string `json:"groupId"`
		RelPath string `json:"relPath"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil || req.ID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad state"})
		return
	}
	part, err := partPath(s.folder, req.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad id"})
		return
	}
	s.mu.Lock()
	t := s.getOrCreateTransferLocked(req.ID)
	if req.Name != "" {
		t.Name = req.Name
	}
	if req.Total > 0 {
		t.Total = req.Total
	}
	if req.GroupID != "" {
		t.GroupID = req.GroupID
	}
	if req.RelPath != "" {
		t.RelPath = req.RelPath
	}
	switch req.State {
	case "paused":
		if !t.Done {
			t.control = "pause"
			t.State = "paused"
			t.SpeedBps = 0
		}
	case "cancelled":
		if !t.Done {
			t.control = "cancel"
			t.State = "cancelled"
			t.SpeedBps = 0
			t.ranges = nil
		}
	case "active":
		if !t.Done && t.State != "cancelled" {
			t.control = ""
			t.State = "active"
		}
	}
	t.UpdatedAt = time.Now().Unix()
	s.updateGroupLocked(t.GroupID)
	s.mu.Unlock()
	if req.State == "cancelled" {
		_ = os.Remove(part)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
			"cableHosts": cableHosts(), "tls": true,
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
