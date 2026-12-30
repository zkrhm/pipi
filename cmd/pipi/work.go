package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/metrics"
	"github.com/zkrhm/pipi/internal/ws"
)

// workMaxBody bounds the JSON of a work POST; it holds five short fields.
const workMaxBody = 4 << 10

// workServer answers the card work log: POST /_pipi/work starts and stops a span,
// GET /_pipi/metrics reads a card's totals, and the pages draw their work lines from
// the same log. The transcripts are read only from the roots given at start-up; a
// request names a session and never a path.
type workServer struct {
	mu          sync.Mutex // one writer at a time, so spans and logs never interleave
	root, only  string
	transcripts []string
	publicHosts []string
}

// workBody is the POST /_pipi/work request.
type workBody struct {
	Workspace string `json:"workspace"`
	Site      string `json:"site"`
	ID        string `json:"id"`
	Action    string `json:"action"`
	Session   string `json:"session"`
}

// locate finds the workspace, project and card a request names. The status is set on error.
func (s *workServer) locate(workspace, site, id string) (dir string, project *ws.Site, status int, err error) {
	dir = servedDir(s.root, s.only, workspace)
	if dir == "" {
		return "", nil, http.StatusNotFound, fmt.Errorf("no workspace %q is served here", workspace)
	}
	wsp, _ := ws.Load(dir)
	for _, st := range wsp.Sites {
		if st.Alias != site {
			continue
		}
		for _, p := range st.Pages {
			for _, c := range p.Cards {
				if c.ID == id {
					return dir, st, 0, nil
				}
			}
		}
		return "", nil, http.StatusNotFound, fmt.Errorf("no card %q in site %q", id, site)
	}
	return "", nil, http.StatusNotFound, fmt.Errorf("no site %q in workspace %q", site, workspace)
}

// post takes {workspace, site, id, action, session}. A start opens the card's span and
// closes the session's span on another card first; a stop closes the span on this card.
func (s *workServer) post(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		feedbackErr(w, http.StatusMethodNotAllowed, "work takes POST")
		return
	}
	if !jsonPostOK(w, r, s.publicHosts, "work") {
		return
	}
	var req workBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, workMaxBody)).Decode(&req); err != nil {
		feedbackErr(w, http.StatusBadRequest, "body must be JSON with workspace, site, id, action and session")
		return
	}
	if req.Workspace == "" || req.Site == "" || req.ID == "" {
		feedbackErr(w, http.StatusBadRequest, "workspace, site and id are required")
		return
	}
	if req.Action != "start" && req.Action != "stop" {
		feedbackErr(w, http.StatusBadRequest, "action must be start or stop")
		return
	}
	if !metrics.ValidSession(req.Session) {
		feedbackErr(w, http.StatusBadRequest, "session must be a UUID, the agent's CLAUDE_CODE_SESSION_ID")
		return
	}
	_, project, status, err := s.locate(req.Workspace, req.Site, req.ID)
	if err != nil {
		feedbackErr(w, status, err.Error())
		return
	}
	files, err := metrics.Locate(s.transcripts, req.Session)
	if errors.Is(err, metrics.ErrNoTranscript) {
		feedbackErr(w, http.StatusNotFound, "no transcript for this session under the --transcripts folders")
		return
	}
	if err != nil {
		feedbackErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	var out map[string]any
	switch req.Action {
	case "start":
		open, closed, err := metrics.Begin(s.projectDirs(), project.Dir, req.Session, req.ID, files, now)
		if closed == nil {
			closed = []metrics.Record{}
		}
		if err != nil {
			feedbackErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = map[string]any{"action": "start", "card": req.ID, "start": open.Start, "closed": closed}
	case "stop":
		rec, err := metrics.Stop(project.Dir, req.Session, req.ID, files, now)
		if errors.Is(err, metrics.ErrNoSpan) {
			feedbackErr(w, http.StatusConflict, "no open span for this session on card "+req.ID)
			return
		}
		if err != nil {
			feedbackErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		out = map[string]any{"action": "stop", "card": req.ID, "record": rec}
	}
	out["ok"] = true
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// projectDirs is the folder of every project of every served workspace: the places a
// session's span can be open, since a session may work in more than one workspace.
func (s *workServer) projectDirs() []string {
	var dirs []string
	for _, d := range workspaces(s.root, s.only) {
		wsp, _ := ws.Load(d)
		for _, st := range wsp.Sites {
			dirs = append(dirs, st.Dir)
		}
	}
	return dirs
}

// get answers GET /_pipi/metrics?workspace=&site=&id= with one card's totals.
func (s *workServer) get(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		feedbackErr(w, http.StatusMethodNotAllowed, "metrics takes GET")
		return
	}
	if !allowedHost(r.Host, s.publicHosts) {
		feedbackErr(w, http.StatusForbidden, "metrics is accepted only under this server's host names")
		return
	}
	q := r.URL.Query()
	name, site, id := q.Get("workspace"), q.Get("site"), q.Get("id")
	if name == "" || site == "" || id == "" {
		feedbackErr(w, http.StatusBadRequest, "workspace, site and id are required")
		return
	}
	_, project, status, err := s.locate(name, site, id)
	if err != nil {
		feedbackErr(w, status, err.Error())
		return
	}
	s.mu.Lock()
	all, err := projectWork(project)
	s.mu.Unlock()
	if err != nil {
		feedbackErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(all[id])
}

// pageWork is the work data a page draws: only the cards with a closed span or an open
// one. A project with no log gives none, so its page renders as it always did.
func (s *workServer) pageWork(project *ws.Site) (map[string]metrics.Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := projectWork(project)
	for id, sum := range all {
		if sum.Spans == 0 && !sum.Open {
			delete(all, id)
		}
	}
	return all, err
}

// projectWork summarizes every card of a project from its log and its open spans.
// The caller holds the lock.
func projectWork(project *ws.Site) (map[string]metrics.Summary, error) {
	recs, err := metrics.ReadLog(filepath.Join(project.Dir, metrics.LogFile))
	if err != nil {
		return nil, err
	}
	open, err := metrics.ReadOpen(filepath.Join(project.Dir, metrics.StateFile))
	if err != nil {
		return nil, err
	}
	out := map[string]metrics.Summary{}
	for _, p := range project.Pages {
		for _, c := range p.Cards {
			if _, ok := out[c.ID]; ok {
				continue
			}
			isOpen := false
			for _, o := range open {
				isOpen = isOpen || o.Card == c.ID
			}
			out[c.ID] = metrics.Summarize(c.ID, recs, isOpen)
		}
	}
	return out, nil
}

// hasCode reports whether diags carry a diagnostic with code.
func hasCode(diags diag.List, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}
