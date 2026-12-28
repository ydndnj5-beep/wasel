package main

// Phone file browsing (v1.5.0): the PC asks, the phone answers — fast.
//
// The phone stays the client (it pins this PC's TLS fingerprint and
// authenticates with the pairing token), so browsing is a command
// queue over that one pinned channel. v1.5 makes it feel instant:
//   - Long-poll: the phone holds /v1/phone/poll open, so a queued
//     command is delivered the moment the dashboard asks — no more
//     waiting for the next poll tick.
//   - Batch delivery: one poll can carry up to 24 commands, so a grid
//     of thumbnails is fetched in parallel by the phone instead of one
//     round-trip per image.
//   - Pagination + phone-side search: listings return one page at a
//     time with a total, and search runs on the phone across every
//     category instead of filtering one folder in the browser.
//   - Thumbnails/previews: small JPEGs generated and cached on the
//     phone, served here with an in-memory cache, lazy-loaded by UI.
//   - Short-lived listing cache: reopening a folder is instant;
//     the refresh button bypasses it.
//
// Consent is still enforced on the phone itself: with the toggle OFF
// every list/search/thumb/download is refused. No new listening port
// on the phone; no other device on the network can browse.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// mkdirAllJoin creates root/parts... (parts already sanitized).
func mkdirAllJoin(root string, parts []string) error {
	return os.MkdirAll(filepath.Join(append([]string{root}, parts...)...), 0o755)
}

type phoneCommand struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // list | search | thumb | download | control | fetch
	Path    string `json:"path,omitempty"`
	FileID  string `json:"fileId,omitempty"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size,omitempty"`
	Offset  int    `json:"offset,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Query   string `json:"query,omitempty"`
	Variant string `json:"variant,omitempty"` // thumb | preview
	Refresh bool   `json:"refresh,omitempty"`
	// v1.6.0: stable transfer identity for pull downloads (pause /
	// resume / cancel + folder structure), control actions, and
	// Explorer fetch streaming with byte ranges.
	TransferID  string `json:"transferId,omitempty"`
	RelPath     string `json:"relPath,omitempty"`
	GroupID     string `json:"groupId,omitempty"`
	Action      string `json:"action,omitempty"` // pause | resume | cancel
	FetchID     string `json:"fetchId,omitempty"`
	FetchOffset int64  `json:"fetchOffset,omitempty"`
	FetchLength int64  `json:"fetchLength,omitempty"`
}

type phoneEntry struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
	At    int64  `json:"at"`
	Kind  string `json:"kind"` // folder|image|video|audio|doc|file
	Thumb bool   `json:"thumb,omitempty"`
}

type phoneListResult struct {
	OK      bool         `json:"ok"`
	Error   string       `json:"error,omitempty"`
	Path    string       `json:"path"`
	Entries []phoneEntry `json:"entries"`
	Total   int          `json:"total,omitempty"`
	Offset  int          `json:"offset,omitempty"`
	Hint    string       `json:"hint,omitempty"`
}

type blobResult struct {
	data []byte
	err  string
}

type cachedList struct {
	at  time.Time
	res phoneListResult
}

// phoneBrowseState is guarded by server.mu.
type phoneBrowseState struct {
	enabled   bool
	supported bool
	queue     []phoneCommand
	results   map[string]chan phoneListResult
	blobs     map[string]chan blobResult
	seq       int
	notify    chan struct{} // closed/replaced to wake long-pollers
	thumbMu   sync.Mutex
	thumbs    map[string][]byte
	thumbKeys []string
	listCache map[string]cachedList
}

func (s *server) browseSnapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"supported": s.browse.supported,
		"enabled":   s.browse.enabled,
		"queued":    len(s.browse.queue),
	}
}

// enqueueLocked appends a command and wakes any long-polling phone.
// Caller holds s.mu.
func (s *server) enqueueLocked(cmd phoneCommand) {
	s.browse.queue = append(s.browse.queue, cmd)
	if s.browse.notify != nil {
		close(s.browse.notify)
		s.browse.notify = nil
	}
}

// phoneStateLocked distinguishes a live phone from one that is
// probably asleep/dozing (screen off, service waking) and from a
// truly gone phone. A single missed poll must not flap the UI to
// "disconnected" — the v1.5.1 screen-off complaint.
func (s *server) phoneStateLocked() string {
	if s.lastSeen == 0 {
		return "disconnected"
	}
	age := time.Now().Unix() - s.lastSeen
	switch {
	case age < 45:
		return "connected"
	case age < 180:
		return "waking"
	default:
		return "disconnected"
	}
}

func (s *server) phoneConnectedLocked() bool {
	return s.phoneStateLocked() != "disconnected"
}

var browseErrorText = map[string][2]string{
	"browse_disabled":   {"disabled", "تصفح الملفات مقفول على الموبايل. افتح التطبيق وفعّل «السماح للكمبيوتر بتصفح ملفاتي»."},
	"permission_needed": {"permission", "الموبايل محتاج إذن الوصول للملفات. افتح التطبيق وفعّل «السماح للكمبيوتر بتصفح ملفاتي» واسمح بالإذن."},
	"all_files_needed":  {"all_files_needed", "عشان تشوف كل مجلدات التلفون، افتح تطبيق واصل على الموبايل ودوس «إظهار كل مجلدات التلفون» واسمح بالوصول لكل الملفات، وبعدين دوس تحديث هنا."},
	"downloads_folder":  {"downloads_folder", "أندرويد بيحجب ملفات مجلد التنزيلات عن التطبيقات. افتح تطبيق واصل على الموبايل ودوس «اختيار مجلد التنزيلات» واختار مجلد Download مرة واحدة، وبعدها هيفتح هنا على طول."},
}

// --- dashboard side (loopback only) ---------------------------------------

type listRequest struct {
	Path    string `json:"path"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
	Query   string `json:"query"`
	Refresh bool   `json:"refresh"`
}

// handlePhoneList serves both folder listing and phone-side search
// (query non-empty = search across all categories).
func (s *server) handlePhoneList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req listRequest
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	res, state, errText := s.requestPhoneList(req)
	if state != "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "state": state, "error": errText,
		})
		return
	}
	writeListResult(w, res)
}

// requestPhoneList is the shared list/search core used by the
// dashboard, folder-transfer expansion and the Explorer WebDAV proxy.
// It returns (result, "", "") on a phone answer (which may itself be
// an ok:false consent/permission result), or ("", state, arabicError)
// when the phone is unreachable/waking.
func (s *server) requestPhoneList(req listRequest) (phoneListResult, string, string) {
	if req.Path == "" {
		req.Path = "root"
	}
	if len(req.Path) > 512 || strings.Contains(req.Path, "\x00") || len(req.Query) > 200 {
		return phoneListResult{}, "error", "bad path"
	}
	if req.Limit <= 0 || req.Limit > 300 {
		req.Limit = 120
	}
	if req.Offset < 0 {
		req.Offset = 0
	}
	cacheKey := fmt.Sprintf("%s|%d|%d|%s", req.Path, req.Offset, req.Limit, req.Query)

	s.mu.Lock()
	if !req.Refresh {
		if c, ok := s.browse.listCache[cacheKey]; ok && time.Since(c.at) < 20*time.Second {
			res := c.res
			s.mu.Unlock()
			return res, "", ""
		}
	}
	if !s.phoneConnectedLocked() {
		s.mu.Unlock()
		return phoneListResult{}, "disconnected",
			"الموبايل مش متصل دلوقتي. افتح تطبيق واصل على الموبايل وخلي الجهازين على نفس الواي فاي، وفعّل «إبقاء الاتصال» عشان يفضل متصل حتى والشاشة مقفولة."
	}
	s.browse.seq++
	id := fmt.Sprintf("cmd-%d", s.browse.seq)
	ch := make(chan phoneListResult, 1)
	if s.browse.results == nil {
		s.browse.results = map[string]chan phoneListResult{}
	}
	s.browse.results[id] = ch
	cmdType := "list"
	if strings.TrimSpace(req.Query) != "" {
		cmdType = "search"
	}
	s.enqueueLocked(phoneCommand{ID: id, Type: cmdType, Path: req.Path,
		Offset: req.Offset, Limit: req.Limit, Query: req.Query, Refresh: req.Refresh})
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.browse.results, id)
		s.mu.Unlock()
	}()

	select {
	case res := <-ch:
		if res.OK {
			s.mu.Lock()
			if s.browse.listCache == nil {
				s.browse.listCache = map[string]cachedList{}
			}
			if len(s.browse.listCache) > 64 {
				s.browse.listCache = map[string]cachedList{}
			}
			s.browse.listCache[cacheKey] = cachedList{at: time.Now(), res: res}
			s.mu.Unlock()
		}
		return res, "", ""
	case <-time.After(40 * time.Second):
		return phoneListResult{}, "waking",
			"التلفون نايم أو بيصحى دلوقتي (الشاشة مقفولة). سيبه ثواني ودوس «تحديث» — الاتصال بيرجع لوحده من غير ما تفتح التطبيق، بشرط «إبقاء الاتصال» وإذن الإشعارات والبطارية بدون قيود مفعّلين على الموبايل."
	}
}

func writeListResult(w http.ResponseWriter, res phoneListResult) {
	state := "ok"
	if !res.OK {
		if t, ok := browseErrorText[res.Error]; ok {
			state, res.Error = t[0], t[1]
		} else {
			state = "error"
		}
	}
	if res.Entries == nil {
		res.Entries = []phoneEntry{}
	}
	if res.Total < len(res.Entries) {
		res.Total = len(res.Entries)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": res.OK, "state": state, "error": res.Error, "hint": res.Hint,
		"path": res.Path, "entries": res.Entries, "total": res.Total,
		"offset": res.Offset,
	})
}

// handlePhoneThumb serves a thumbnail/preview JPEG for one phone file,
// queueing a thumb command to the phone on cache miss. The dashboard
// lazy-loads these as the user scrolls.
func (s *server) handlePhoneThumb(w http.ResponseWriter, r *http.Request) {
	fileID := r.URL.Query().Get("id")
	variant := r.URL.Query().Get("v")
	if variant != "preview" {
		variant = "thumb"
	}
	at := r.URL.Query().Get("at")
	if fileID == "" || len(fileID) > 1024 || strings.Contains(fileID, "\x00") {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	cacheKey := variant + "|" + fileID + "|" + at

	s.browse.thumbMu.Lock()
	if data, ok := s.browse.thumbs[cacheKey]; ok {
		s.browse.thumbMu.Unlock()
		serveJPEG(w, data)
		return
	}
	s.browse.thumbMu.Unlock()

	s.mu.Lock()
	if !s.phoneConnectedLocked() {
		s.mu.Unlock()
		http.Error(w, "phone disconnected", http.StatusServiceUnavailable)
		return
	}
	if s.activeTransferLocked() {
		// Thumbnails yield while a file is transferring so browse
		// traffic never steals bandwidth from the transfer (the UI
		// retries with backoff and the tile fills in after).
		s.mu.Unlock()
		http.Error(w, "transfer in progress", http.StatusServiceUnavailable)
		return
	}
	s.browse.seq++
	id := fmt.Sprintf("cmd-%d", s.browse.seq)
	ch := make(chan blobResult, 1)
	if s.browse.blobs == nil {
		s.browse.blobs = map[string]chan blobResult{}
	}
	s.browse.blobs[id] = ch
	s.enqueueLocked(phoneCommand{ID: id, Type: "thumb", FileID: fileID, Variant: variant})
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.browse.blobs, id)
		s.mu.Unlock()
	}()

	select {
	case res := <-ch:
		if res.err != "" || len(res.data) == 0 {
			http.Error(w, "no thumbnail", http.StatusNotFound)
			return
		}
		s.browse.thumbMu.Lock()
		if s.browse.thumbs == nil {
			s.browse.thumbs = map[string][]byte{}
		}
		// Bound the in-memory cache (~600 thumbs ≈ tens of MB worst case).
		if len(s.browse.thumbKeys) >= 600 {
			for _, k := range s.browse.thumbKeys[:200] {
				delete(s.browse.thumbs, k)
			}
			s.browse.thumbKeys = append([]string{}, s.browse.thumbKeys[200:]...)
		}
		if _, exists := s.browse.thumbs[cacheKey]; !exists {
			s.browse.thumbKeys = append(s.browse.thumbKeys, cacheKey)
		}
		s.browse.thumbs[cacheKey] = res.data
		s.browse.thumbMu.Unlock()
		serveJPEG(w, res.data)
	case <-time.After(35 * time.Second):
		http.Error(w, "thumbnail timeout", http.StatusGatewayTimeout)
	}
}

func serveJPEG(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(data)
}

// handlePhoneDownload queues downloads for the selected files AND
// folders. A transfer row is created immediately for every item (so
// the UI shows a stable row with pause/cancel from the first moment),
// then the phone streams each file through the upload endpoint.
// Folders expand recursively in the background, preserving structure.
func (s *server) handlePhoneDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Items []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Size  int64  `json:"size"`
			IsDir bool   `json:"isDir"`
		} `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256<<10)).Decode(&req); err != nil || len(req.Items) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "no items"})
		return
	}
	if len(req.Items) > 200 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "too many items"})
		return
	}
	queued := 0
	type folderJob struct{ groupID, pathID, name string }
	var folders []folderJob
	s.mu.Lock()
	for _, it := range req.Items {
		if it.ID == "" || len(it.ID) > 1024 || strings.Contains(it.ID, "\x00") {
			continue
		}
		name := it.Name
		if name == "" {
			name = "ملف"
		}
		if it.IsDir {
			groupID := "group-" + newToken()[:16]
			g := s.getOrCreateTransferLocked(groupID)
			g.Name = name
			g.Kind = "group"
			g.State = "preparing"
			g.Device = s.lastPhone
			g.UpdatedAt = time.Now().Unix()
			folders = append(folders, folderJob{groupID, it.ID, name})
			queued++
			continue
		}
		transferID := "pull-" + newToken()[:16]
		t := s.getOrCreateTransferLocked(transferID)
		t.Name = name
		t.Total = it.Size
		t.Device = s.lastPhone
		t.State = "active"
		t.source = "pull"
		t.fileID = it.ID
		t.UpdatedAt = time.Now().Unix()
		s.browse.seq++
		s.enqueueLocked(phoneCommand{
			ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "download",
			FileID: it.ID, Name: name, Size: it.Size, TransferID: transferID,
		})
		queued++
	}
	s.mu.Unlock()
	for _, job := range folders {
		go s.expandFolder(job.groupID, job.pathID, job.name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": queued})
}

// expandFolder walks a phone folder recursively (breadth-first, every
// page), creating a child transfer + download command per file with
// its relative path, so the folder arrives with its structure intact.
// Empty folders are created too. Pause/cancel of the group stops the
// walk and the queued children.
func (s *server) expandFolder(groupID, rootPathID, rootName string) {
	type dirJob struct {
		pathID string
		rel    string
		depth  int
	}
	queue := []dirJob{{rootPathID, rootName, 0}}
	visited := map[string]bool{}
	files := 0
	for len(queue) > 0 {
		if s.controlOf(groupID) != "" {
			return
		}
		job := queue[0]
		queue = queue[1:]
		if visited[job.pathID] || job.depth > 32 {
			continue
		}
		visited[job.pathID] = true
		// Create the directory itself (covers empty folders).
		if rel := sanitizeRelPath(job.rel); rel != "" {
			parts := strings.Split(rel, "/")
			s.mu.Lock()
			root := s.groupRootLocked(groupID, parts[0])
			s.mu.Unlock()
			_ = mkdirAllJoin(root, parts[1:])
		}
		offset := 0
		for {
			if s.controlOf(groupID) != "" {
				return
			}
			res, state, errText := s.requestPhoneList(listRequest{
				Path: job.pathID, Offset: offset, Limit: 300,
			})
			if state != "" || !res.OK {
				msg := errText
				if msg == "" {
					if t, ok := browseErrorText[res.Error]; ok {
						msg = t[1]
					} else {
						msg = "تعذر قراءة المجلد من الموبايل"
					}
				}
				s.failTransfer(groupID, msg)
				return
			}
			s.mu.Lock()
			for _, e := range res.Entries {
				rel := job.rel + "/" + e.Name
				if e.IsDir {
					queue = append(queue, dirJob{e.ID, rel, job.depth + 1})
					continue
				}
				if files >= 10000 {
					continue
				}
				files++
				transferID := "pull-" + newToken()[:16]
				t := s.getOrCreateTransferLocked(transferID)
				t.Name = e.Name
				t.Total = e.Size
				t.Device = s.lastPhone
				t.State = "active"
				t.source = "pull"
				t.fileID = e.ID
				t.GroupID = groupID
				t.RelPath = rel
				t.UpdatedAt = time.Now().Unix()
				s.browse.seq++
				s.enqueueLocked(phoneCommand{
					ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "download",
					FileID: e.ID, Name: e.Name, Size: e.Size,
					TransferID: transferID, RelPath: rel, GroupID: groupID,
				})
			}
			if g := s.transfers[groupID]; g != nil && g.State == "preparing" && len(queue) == 0 {
				g.State = "active"
			}
			s.updateGroupLocked(groupID)
			s.mu.Unlock()
			offset += len(res.Entries)
			if len(res.Entries) == 0 || offset >= res.Total {
				break
			}
		}
	}
	s.mu.Lock()
	if g := s.transfers[groupID]; g != nil {
		if g.State == "preparing" {
			// Empty folder: structure created, nothing to transfer.
			g.Done = true
			g.State = "done"
		}
		s.updateGroupLocked(groupID)
	}
	s.mu.Unlock()
}

// --- phone side (pairing token + pinned TLS) -------------------------------

// handlePhonePoll long-polls: it answers immediately when commands are
// queued, otherwise holds the request up to 20s so the next command is
// delivered instantly. One poll can carry a batch of commands. The
// phone reports its consent state with every poll.
func (s *server) handlePhonePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	var req struct {
		BrowseEnabled bool `json:"browseEnabled"`
		Wifi          *struct {
			FreqMHz  int `json:"freqMHz"`
			LinkMbps int `json:"linkMbps"`
			RSSI     int `json:"rssi"`
		} `json:"wifi"`
		Link *struct {
			Cable        bool `json:"cable"`
			MobileDataOn bool `json:"mobileDataOn"`
		} `json:"link"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	if req.Link != nil {
		s.mu.Lock()
		s.link = linkInfo{Cable: req.Link.Cable,
			MobileDataOn: req.Link.MobileDataOn, At: time.Now().Unix()}
		s.mu.Unlock()
	}
	if req.Wifi != nil {
		s.mu.Lock()
		s.wifi = wifiInfo{FreqMHz: req.Wifi.FreqMHz, LinkMbps: req.Wifi.LinkMbps,
			RSSI: req.Wifi.RSSI, At: time.Now().Unix()}
		s.mu.Unlock()
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		s.mu.Lock()
		s.browse.supported = true
		s.browse.enabled = req.BrowseEnabled
		if len(s.browse.queue) > 0 {
			n := len(s.browse.queue)
			if n > 24 {
				n = 24
			}
			cmds := append([]phoneCommand{}, s.browse.queue[:n]...)
			s.browse.queue = s.browse.queue[n:]
			s.mu.Unlock()
			s.touchPhone(r)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok": true, "command": cmds[0], "commands": cmds,
			})
			return
		}
		if s.browse.notify == nil {
			s.browse.notify = make(chan struct{})
		}
		notify := s.browse.notify
		s.mu.Unlock()

		remaining := time.Until(deadline)
		if remaining > 5*time.Second {
			remaining = 5 * time.Second // wake to refresh lastSeen
		}
		if time.Until(deadline) <= 0 {
			s.touchPhone(r)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": nil, "commands": []phoneCommand{}})
			return
		}
		select {
		case <-notify:
			// A command was queued; loop to collect the batch.
		case <-time.After(remaining):
			s.touchPhone(r) // phone is holding this poll: it is alive
		case <-r.Context().Done():
			return
		}
	}
}

// handlePhoneResult receives a folder listing/search page (or error).
func (s *server) handlePhoneResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	var req struct {
		ID string `json:"id"`
		phoneListResult
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad result"})
		return
	}
	if len(req.Entries) > 2000 {
		req.Entries = req.Entries[:2000]
	}
	s.mu.Lock()
	ch := s.browse.results[req.ID]
	s.mu.Unlock()
	if ch != nil {
		select {
		case ch <- req.phoneListResult:
		default:
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// handlePhoneBlob receives thumbnail/preview JPEG bytes for a thumb
// command (raw body, command id in the query string).
func (s *server) handlePhoneBlob(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	id := r.URL.Query().Get("id")
	data, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad blob"})
		return
	}
	s.mu.Lock()
	ch := s.browse.blobs[id]
	s.mu.Unlock()
	if ch != nil {
		res := blobResult{data: data}
		if r.Header.Get("X-Wasel-Error") != "" {
			res = blobResult{err: r.Header.Get("X-Wasel-Error")}
		}
		select {
		case ch <- res:
		default:
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
