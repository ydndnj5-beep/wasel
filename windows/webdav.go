package main

// Windows Explorer integration (v1.6.0): phone files inside File
// Explorer itself, not only inside the app window.
//
// A read-only WebDAV server bound to LOOPBACK ONLY, under a random
// per-run token path (/dav-<token>/…), proxies directory listings and
// file reads to the phone over the existing authenticated, TLS-pinned
// channel (list + fetch commands). The «فتح في مستكشف ويندوز» button
// opens the UNC WebDAV form (\\127.0.0.1@47824\dav-<token>\) in
// Explorer; copying a file out of Explorer streams it from the phone
// with byte-range support. Nothing is exposed to the LAN: the listener
// is 127.0.0.1, the token path is unguessable, browsing consent is
// still enforced on the phone (OFF = refused), and paths resolve by
// name lookup inside the virtual tree, so traversal is impossible.
//
// Honest limits: read-only (copy FROM the phone; sending still happens
// in the apps), and Windows' WebDAV redirector has a default 50 MB
// per-file download limit (FileSizeLimitInBytes) — bigger files should
// be downloaded from inside Wasel, which has no such limit.

import (
	"crypto/subtle"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// fetchSession relays one phone fetch stream to a waiting WebDAV GET.
type fetchSession struct {
	w       http.ResponseWriter
	release chan struct{} // closed by davGet after WriteHeader
	started chan struct{} // closed on first byte or error
	done    chan error
	wrote   bool
	err     string
}

type davDirEntry struct {
	at      time.Time
	entries []phoneEntry
}

// explorerInfo is shown on the loopback dashboard only.
func (s *server) explorerInfo() map[string]any {
	if s.davPort == 0 {
		return map[string]any{"available": false}
	}
	return map[string]any{
		"available": true,
		"url":       fmt.Sprintf("http://127.0.0.1:%d/dav-%s/", s.davPort, s.davToken),
		"unc":       fmt.Sprintf(`\\127.0.0.1@%d\dav-%s\`, s.davPort, s.davToken),
	}
}

// handleExplorerOpen (dashboard, loopback) opens Explorer at the
// WebDAV root. On non-Windows it just returns the URL (tests/dev).
func (s *server) handleExplorerOpen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	info := s.explorerInfo()
	if info["available"] != true {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ok": false, "error": "عرض الملفات في مستكشف ويندوز مش متاح دلوقتي."})
		return
	}
	unc := info["unc"].(string)
	if err := openExplorerWebDAV(unc, info["url"].(string)); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "url": info["url"], "unc": unc,
			"error": "تعذر فتح مستكشف ويندوز تلقائيًا. انسخ العنوان ده والصقه في شريط عنوان مستكشف ويندوز: " + unc,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": info["url"], "unc": unc})
}

// --- phone side: fetch stream relay ---------------------------------------

// handlePhoneFetchStream receives raw file bytes for a fetch command
// and pipes them straight to the waiting Explorer GET response — no
// whole-file buffering on either side.
func (s *server) handlePhoneFetchStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	id := r.URL.Query().Get("id")
	s.fetchMu.Lock()
	sess := s.fetches[id]
	s.fetchMu.Unlock()
	if sess == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown fetch"})
		return
	}
	if errText := r.Header.Get("X-Wasel-Error"); errText != "" {
		sess.err = errText
		close(sess.started)
		sess.done <- fmt.Errorf("%s", errText)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	buf := make([]byte, 256<<10)
	var copyErr error
	for {
		n, rerr := r.Body.Read(buf)
		if n > 0 {
			if !sess.wrote {
				sess.wrote = true
				close(sess.started)
			}
			// Wait until davGet has sent the status line (200/206),
			// otherwise this Write would implicitly send 200.
			<-sess.release
			if _, werr := sess.w.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			if fl, ok := sess.w.(http.Flusher); ok {
				fl.Flush()
			}
		}
		if rerr != nil {
			if rerr != io.EOF {
				copyErr = rerr
			}
			break
		}
	}
	if !sess.wrote {
		sess.wrote = true
		close(sess.started)
	}
	sess.done <- copyErr
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- WebDAV server ----------------------------------------------------------

func (s *server) handleWebDAV(w http.ResponseWriter, r *http.Request) {
	if !isLoopback(r) {
		http.NotFound(w, r)
		return
	}
	prefix := "/dav-" + s.davToken
	if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
		// Wrong/absent token: indistinguishable from nothing here.
		http.NotFound(w, r)
		return
	}
	// Constant-time token check on the first segment.
	seg := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)[0]
	if subtle.ConstantTimeCompare([]byte(seg), []byte("dav-"+s.davToken)) != 1 {
		http.NotFound(w, r)
		return
	}
	rel := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
	var segments []string
	if rel != "" {
		for _, seg := range strings.Split(rel, "/") {
			dec, err := url.PathUnescape(seg)
			if err != nil || dec == "" || dec == "." || dec == ".." ||
				strings.Contains(dec, "/") || strings.Contains(dec, "\\") ||
				strings.Contains(dec, "\x00") {
				http.Error(w, "bad path", http.StatusBadRequest)
				return
			}
			segments = append(segments, dec)
		}
	}

	w.Header().Set("DAV", "1, 2")
	w.Header().Set("MS-Author-Via", "DAV")
	w.Header().Set("Allow", "OPTIONS, PROPFIND, GET, HEAD")

	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		s.davPropfind(w, r, prefix, segments)
	case http.MethodGet, http.MethodHead:
		s.davGet(w, r, segments)
	default:
		// Read-only v1: copy FROM the phone. Writes are refused.
		http.Error(w, "واصل في مستكشف ويندوز للقراءة والنسخ من الموبايل بس. للإرسال للموبايل استخدم تطبيق واصل.",
			http.StatusMethodNotAllowed)
	}
}

// davResolve walks the virtual tree by display name, listing each
// parent from the phone (short-cached). Returns the phone path id for
// a directory, or the file entry for a file.
func (s *server) davResolve(segments []string) (dirID string, file *phoneEntry, err error) {
	dirID = "root"
	for i, seg := range segments {
		entries, err := s.davList(dirID)
		if err != nil {
			return "", nil, err
		}
		var found *phoneEntry
		for j := range entries {
			if davDisplayName(entries, j) == seg {
				found = &entries[j]
				break
			}
		}
		if found == nil {
			return "", nil, errDavNotFound
		}
		if i == len(segments)-1 {
			if found.IsDir {
				return found.ID, nil, nil
			}
			return dirID, found, nil
		}
		if !found.IsDir {
			return "", nil, errDavNotFound
		}
		dirID = found.ID
	}
	return dirID, nil, nil
}

var errDavNotFound = fmt.Errorf("not found")
var errDavConsent = fmt.Errorf("browse_disabled")

// davList lists one phone directory fully (all pages), with a short
// cache so Explorer's repeated PROPFINDs stay snappy.
func (s *server) davList(dirID string) ([]phoneEntry, error) {
	s.mu.Lock()
	if s.browse.supported && !s.browse.enabled {
		// Consent OFF refuses even cached listings.
		s.mu.Unlock()
		return nil, errDavConsent
	}
	if s.davDirCache == nil {
		s.davDirCache = map[string]davDirEntry{}
	}
	if c, ok := s.davDirCache[dirID]; ok && time.Since(c.at) < 15*time.Second {
		entries := c.entries
		s.mu.Unlock()
		return entries, nil
	}
	s.mu.Unlock()

	var all []phoneEntry
	offset := 0
	for {
		res, state, _ := s.requestPhoneList(listRequest{
			Path: dirID, Offset: offset, Limit: 300,
		})
		if state != "" {
			return nil, fmt.Errorf("phone %s", state)
		}
		if !res.OK {
			if res.Error == "browse_disabled" {
				return nil, errDavConsent
			}
			return nil, fmt.Errorf("%s", res.Error)
		}
		all = append(all, res.Entries...)
		offset += len(res.Entries)
		if len(res.Entries) == 0 || offset >= res.Total || len(all) >= 5000 {
			break
		}
	}
	if all == nil {
		all = []phoneEntry{}
	}
	s.mu.Lock()
	if len(s.davDirCache) > 64 {
		s.davDirCache = map[string]davDirEntry{}
	}
	s.davDirCache[dirID] = davDirEntry{at: time.Now(), entries: all}
	s.mu.Unlock()
	return all, nil
}

// davDisplayName disambiguates duplicate names in one folder the way
// Explorer users expect: name, name (2), name (3)…
func davDisplayName(entries []phoneEntry, idx int) string {
	name := entries[idx].Name
	count := 0
	for j := 0; j <= idx; j++ {
		if entries[j].Name == name {
			count++
		}
	}
	if count <= 1 {
		return name
	}
	ext := filepath.Ext(name)
	return fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), count, ext)
}

type davMultistatus struct {
	XMLName   xml.Name      `xml:"D:multistatus"`
	XmlnsD    string        `xml:"xmlns:D,attr"`
	Responses []davResponse `xml:"D:response"`
}

type davResponse struct {
	Href     string      `xml:"D:href"`
	Propstat davPropstat `xml:"D:propstat"`
}

type davPropstat struct {
	Prop   davProp `xml:"D:prop"`
	Status string  `xml:"D:status"`
}

type davProp struct {
	DisplayName   string     `xml:"D:displayname"`
	ResourceType  davResType `xml:"D:resourcetype"`
	ContentLength *int64     `xml:"D:getcontentlength,omitempty"`
	ContentType   string     `xml:"D:getcontenttype,omitempty"`
	LastModified  string     `xml:"D:getlastmodified,omitempty"`
}

type davResType struct {
	Collection *struct{} `xml:"D:collection,omitempty"`
}

func davHref(prefix string, segments []string, isDir bool) string {
	parts := []string{prefix}
	for _, seg := range segments {
		parts = append(parts, url.PathEscape(seg))
	}
	href := strings.Join(parts, "/")
	if isDir && !strings.HasSuffix(href, "/") {
		href += "/"
	}
	return href
}

func davPropFor(name string, e *phoneEntry) davProp {
	p := davProp{DisplayName: name}
	if e == nil || e.IsDir {
		p.ResourceType.Collection = &struct{}{}
		return p
	}
	size := e.Size
	p.ContentLength = &size
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(e.Name))); ct != "" {
		p.ContentType = ct
	} else {
		p.ContentType = "application/octet-stream"
	}
	if e.At > 0 {
		p.LastModified = time.Unix(e.At, 0).UTC().Format(http.TimeFormat)
	}
	return p
}

func (s *server) davPropfind(w http.ResponseWriter, r *http.Request, prefix string, segments []string) {
	depth := r.Header.Get("Depth")
	dirID, file, err := s.davResolve(segments)
	if err == errDavConsent {
		http.Error(w, "تصفح الملفات مقفول على الموبايل. فعّل «السماح للكمبيوتر بتصفح ملفاتي» من تطبيق واصل على الموبايل.",
			http.StatusForbidden)
		return
	}
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	name := "ملفات الموبايل"
	if len(segments) > 0 {
		name = segments[len(segments)-1]
	}
	ms := davMultistatus{XmlnsD: "DAV:"}
	self := davResponse{
		Href: davHref(prefix, segments, file == nil),
		Propstat: davPropstat{Prop: davPropFor(name, file),
			Status: "HTTP/1.1 200 OK"},
	}
	ms.Responses = append(ms.Responses, self)

	if file == nil && depth != "0" {
		entries, err := s.davList(dirID)
		if err == errDavConsent {
			http.Error(w, "تصفح الملفات مقفول على الموبايل. فعّل «السماح للكمبيوتر بتصفح ملفاتي» من تطبيق واصل على الموبايل.",
				http.StatusForbidden)
			return
		}
		if err != nil {
			http.Error(w, "phone unavailable", http.StatusServiceUnavailable)
			return
		}
		for i := range entries {
			e := entries[i]
			disp := davDisplayName(entries, i)
			childSegs := append(append([]string{}, segments...), disp)
			ms.Responses = append(ms.Responses, davResponse{
				Href: davHref(prefix, childSegs, e.IsDir),
				Propstat: davPropstat{Prop: davPropFor(disp, &e),
					Status: "HTTP/1.1 200 OK"},
			})
		}
	}
	body, _ := xml.Marshal(ms)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(207) // Multi-Status
	_, _ = w.Write([]byte(xml.Header))
	_, _ = w.Write(body)
}

// davGet streams one file (or byte range) from the phone to Explorer.
func (s *server) davGet(w http.ResponseWriter, r *http.Request, segments []string) {
	if len(segments) == 0 {
		http.Error(w, "دي ملفات موبايلك من واصل. افتح المجلدات وانسخ اللي عايزه على الكمبيوتر.",
			http.StatusOK)
		return
	}
	_, file, err := s.davResolve(segments)
	if err == errDavConsent {
		http.Error(w, "تصفح الملفات مقفول على الموبايل.", http.StatusForbidden)
		return
	}
	if err != nil || file == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	total := file.Size
	start, length := int64(0), total
	status := http.StatusOK
	if rangeHdr := r.Header.Get("Range"); rangeHdr != "" && r.Method == http.MethodGet {
		if s0, e0, ok := parseRange(rangeHdr, total); ok {
			start, length = s0, e0-s0+1
			status = http.StatusPartialContent
			w.Header().Set("Content-Range",
				fmt.Sprintf("bytes %d-%d/%d", s0, e0, total))
		}
	}
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(file.Name)))
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Accept-Ranges", "bytes")
	if file.At > 0 {
		w.Header().Set("Last-Modified", time.Unix(file.At, 0).UTC().Format(http.TimeFormat))
	}
	if r.Method == http.MethodHead || length == 0 {
		w.WriteHeader(status)
		return
	}

	fetchID := "fetch-" + newToken()[:16]
	sess := &fetchSession{w: w, release: make(chan struct{}),
		started: make(chan struct{}), done: make(chan error, 1)}
	s.fetchMu.Lock()
	s.fetches[fetchID] = sess
	s.fetchMu.Unlock()
	defer func() {
		s.fetchMu.Lock()
		delete(s.fetches, fetchID)
		s.fetchMu.Unlock()
	}()

	s.mu.Lock()
	s.browse.seq++
	s.enqueueLocked(phoneCommand{
		ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "fetch",
		FileID: file.ID, Name: file.Name, Size: total,
		FetchID: fetchID, FetchOffset: start, FetchLength: length,
	})
	s.mu.Unlock()

	// Wait for the first byte (or a phone refusal) before committing
	// to the success status, so consent-off reads as a clear error.
	select {
	case <-sess.started:
		if sess.err != "" {
			if sess.err == "browse_disabled" {
				http.Error(w, "تصفح الملفات مقفول على الموبايل. فعّل «السماح للكمبيوتر بتصفح ملفاتي» من تطبيق واصل.",
					http.StatusForbidden)
			} else {
				http.Error(w, "تعذر قراءة الملف من الموبايل: "+sess.err,
					http.StatusServiceUnavailable)
			}
			return
		}
		w.WriteHeader(status)
		close(sess.release)
		<-sess.done
	case <-time.After(60 * time.Second):
		http.Error(w, "الموبايل ما ردش. اتأكد إنه متصل وفعّل تصفح الملفات من التطبيق.",
			http.StatusGatewayTimeout)
	case <-r.Context().Done():
		return
	}
}

// parseRange parses a single "bytes=start-end" range.
func parseRange(hdr string, total int64) (int64, int64, bool) {
	if !strings.HasPrefix(hdr, "bytes=") || total <= 0 {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(hdr, "bytes="))
	if strings.Contains(spec, ",") {
		return 0, 0, false // multi-range: serve whole file instead
	}
	parts := strings.SplitN(spec, "-", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	var start, end int64
	var err error
	if parts[0] == "" {
		// Suffix range: last N bytes.
		n, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true
	}
	start, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false
	}
	if parts[1] == "" {
		end = total - 1
	} else {
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || end < start {
			return 0, 0, false
		}
		if end >= total {
			end = total - 1
		}
	}
	return start, end, true
}
