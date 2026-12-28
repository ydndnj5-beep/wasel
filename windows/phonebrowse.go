package main

// Phone file browsing (v1.4.0): the PC asks, the phone answers.
//
// The phone stays the client (it pins this PC's TLS fingerprint and
// authenticates with the pairing token), so browsing works as a command
// queue: the dashboard queues a list/download command, the phone picks
// it up on its next poll over the same pinned TLS channel, and either
// posts the folder listing back or streams the chosen file through the
// existing resumable upload endpoint. No new listening port on the
// phone, no other device on the network can browse: every phone-side
// endpoint is token-authenticated, and the phone itself refuses unless
// the user enabled «السماح للكمبيوتر بتصفح ملفاتي» in the app.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type phoneCommand struct {
	ID     string `json:"id"`
	Type   string `json:"type"` // list | download
	Path   string `json:"path,omitempty"`
	FileID string `json:"fileId,omitempty"`
	Name   string `json:"name,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

type phoneEntry struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
	Size  int64  `json:"size"`
	At    int64  `json:"at"`
	Kind  string `json:"kind"` // folder|image|video|audio|doc|file
}

type phoneListResult struct {
	OK      bool         `json:"ok"`
	Error   string       `json:"error,omitempty"`
	Path    string       `json:"path"`
	Entries []phoneEntry `json:"entries"`
}

// phoneBrowseState is guarded by server.mu.
type phoneBrowseState struct {
	enabled   bool // user consent reported by the phone
	supported bool // phone app understands browse commands
	queue     []phoneCommand
	results   map[string]chan phoneListResult
	seq       int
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

// --- dashboard side (loopback only) ---------------------------------------

// handlePhoneList queues a folder-listing command and waits for the
// phone's answer (it polls every couple of seconds while connected).
func (s *server) handlePhoneList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)
	if req.Path == "" {
		req.Path = "root"
	}
	// Paths are opaque ids minted by the phone (root, media:images,
	// saf:<docId>...), never filesystem paths; still bound them.
	if len(req.Path) > 512 || strings.Contains(req.Path, "\x00") {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad path"})
		return
	}

	s.mu.Lock()
	connected := s.lastSeen > 0 && time.Now().Unix()-s.lastSeen < 25
	if !connected {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "state": "disconnected",
			"error": "الموبايل مش متصل دلوقتي. افتح تطبيق واصل على الموبايل وخلي الجهازين على نفس الواي فاي.",
		})
		return
	}
	// Consent is enforced on the phone itself when it answers; do not
	// pre-judge from the last reported state (it may have just been
	// toggled on), or a stale "disabled" would refuse a valid request.
	s.browse.seq++
	id := fmt.Sprintf("cmd-%d", s.browse.seq)
	ch := make(chan phoneListResult, 1)
	if s.browse.results == nil {
		s.browse.results = map[string]chan phoneListResult{}
	}
	s.browse.results[id] = ch
	s.browse.queue = append(s.browse.queue, phoneCommand{ID: id, Type: "list", Path: req.Path})
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.browse.results, id)
		s.mu.Unlock()
	}()

	select {
	case res := <-ch:
		state := "ok"
		if !res.OK && res.Error == "browse_disabled" {
			state = "disabled"
			res.Error = "تصفح الملفات مقفول على الموبايل. افتح التطبيق وفعّل «السماح للكمبيوتر بتصفح ملفاتي»."
		} else if !res.OK && res.Error == "permission_needed" {
			state = "permission"
			res.Error = "الموبايل محتاج إذن الوصول للملفات. افتح التطبيق وفعّل «السماح للكمبيوتر بتصفح ملفاتي» واسمح بالإذن."
		}
		if res.Entries == nil {
			res.Entries = []phoneEntry{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": res.OK, "state": state, "error": res.Error,
			"path": res.Path, "entries": res.Entries,
		})
	case <-time.After(25 * time.Second):
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": false, "state": "timeout",
			"error": "الموبايل ما ردش. اتأكد إن تطبيق واصل مفتوح على الموبايل وإن تصفح الملفات مفعّل فيه، وبعدين جرّب تاني.",
		})
	}
}

// handlePhoneDownload queues download commands for the selected files;
// the phone streams each through the resumable upload endpoint, so
// progress and arrival show in the normal transfer lists.
func (s *server) handlePhoneDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
			Size int64  `json:"size"`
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
	s.mu.Lock()
	queued := 0
	for _, it := range req.Items {
		if it.ID == "" || len(it.ID) > 1024 || strings.Contains(it.ID, "\x00") {
			continue
		}
		s.browse.seq++
		s.browse.queue = append(s.browse.queue, phoneCommand{
			ID: fmt.Sprintf("cmd-%d", s.browse.seq), Type: "download",
			FileID: it.ID, Name: it.Name, Size: it.Size,
		})
		queued++
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "queued": queued})
}

// --- phone side (pairing token + pinned TLS) -------------------------------

// handlePhonePoll: the phone reports its consent state and picks up the
// next queued command, if any.
func (s *server) handlePhonePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	s.touchPhone(r)
	var req struct {
		BrowseEnabled bool `json:"browseEnabled"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req)

	s.mu.Lock()
	s.browse.supported = true
	s.browse.enabled = req.BrowseEnabled
	var cmd *phoneCommand
	if len(s.browse.queue) > 0 {
		c := s.browse.queue[0]
		s.browse.queue = s.browse.queue[1:]
		cmd = &c
	}
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "command": cmd})
}

// handlePhoneResult receives a folder listing (or an error) for a
// previously queued list command.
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
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "bad result"})
		return
	}
	// Bound the listing so a buggy/hostile client cannot flood the UI.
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
