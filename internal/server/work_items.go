package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/nightgopher/easyagent/internal/hosttools"
)

type workView struct {
	agentdata.WorkItem
	RecentFiles    []string `json:"recent_files,omitempty"`
	ExternalAgent  string   `json:"external_agent,omitempty"`
	CanContinue    bool     `json:"can_continue,omitempty"`
	RunID          string   `json:"run_id,omitempty"`
	Progress       string   `json:"progress,omitempty"`
	RunState       string   `json:"run_state,omitempty"`
	RunError       string   `json:"run_error,omitempty"`
	Attention      string   `json:"attention,omitempty"`
	SessionMissing bool     `json:"session_missing"`
	SessionLink    string   `json:"session_link"`
}

// Runtime facts come from the run registry (restored from durable receipts on
// startup), never from a model's free-text report. They do not end the work.
func (s *Server) workView(ctx context.Context, item agentdata.WorkItem) workView {
	v := workView{WorkItem: item, SessionMissing: !s.app.SessionManager().Exists(item.SessionID), SessionLink: hosttools.SessionLink(item.SessionID)}
	s.runs.mu.Lock()
	if state := s.runs.sessions[item.SessionID]; state != nil && state.run != nil {
		v.Progress = taskProgress(state.run)
		v.CanContinue = state.run.CanContinue
		v.ExternalAgent = state.run.Inputs.ExternalAgent
		if !v.SessionMissing && state.fileWorkspace == item.Workspace {
			v.RecentFiles = slices.Clone(state.recentFiles)
		}
		v.RunID, v.RunState, v.RunError = state.run.ID, state.run.State, state.run.Error
	}
	s.runs.mu.Unlock()
	if len(v.RecentFiles) > 0 {
		workspace, _ := s.app.SessionManager().Metadata(item.SessionID)
		if workspace != item.Workspace || s.checkPrivateSession(ctx, item.SessionID) != nil || s.app.Config().ContextScope == "project" {
			v.RecentFiles = nil
		}
		for _, artifact := range item.Artifacts {
			if artifact.Kind == "file" {
				v.RecentFiles = slices.DeleteFunc(v.RecentFiles, func(name string) bool { return name == artifact.Value })
			}
		}
	}
	if item.Closed() {
		return v
	}
	switch {
	case v.SessionMissing:
		v.Attention = "session_missing"
	case v.RunState == "waiting_confirmation":
		v.Attention = "confirmation"
	case v.RunState == "running": // Work continues even after an earlier question/report.
	case v.RunState == "failed" || v.RunState == "interrupted" || v.RunState == "cancelled":
		v.Attention = v.RunState
	case item.State == "waiting_answer" || item.State == "waiting_review" || item.State == "blocked":
		v.Attention = item.State
	}
	return v
}

func (s *Server) workItems(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	store, id := s.app.Agents(), r.PathValue("work")
	if r.Method == http.MethodGet && id == "" {
		s.listWorkItems(w, r)
		return
	}
	var item agentdata.WorkItem
	var err error
	switch r.Method {
	case http.MethodGet:
		item, err = store.GetWork(r.Context(), id)
	case http.MethodPost:
		var input struct {
			SessionID string `json:"session_id"`
			Title     string `json:"title"`
		}
		if !decodeAgentJSON(w, r, &input) {
			return
		}
		// Resolve identity from persisted host metadata, including archived sessions.
		sessions, listErr := s.app.SessionManager().List(r.Context())
		if listErr != nil {
			writeError(w, 500, "cannot read sessions")
			return
		}
		found := false
		for _, session := range sessions {
			if session.ID != input.SessionID {
				continue
			}
			found = true
			item, err = store.TrackWork(r.Context(), agentdata.WorkItem{SessionID: session.ID, AgentID: session.AgentID, Application: session.Application, Workspace: session.Workspace, WorkUpdate: agentdata.WorkUpdate{Title: input.Title}})
			break
		}
		if !found {
			writeError(w, 404, "session not found")
			return
		}
	case http.MethodPut:
		var update agentdata.WorkUpdate
		if !decodeAgentJSON(w, r, &update) {
			return
		}
		item, err = store.UpdateWork(r.Context(), id, "", update)
	}
	if err != nil {
		agentDataError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(s.workView(r.Context(), item))
}

func (s *Server) listWorkItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	view, query := q.Get("view"), strings.TrimSpace(q.Get("q"))
	limit, offset := 30, 0
	for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
		if raw := q.Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				writeError(w, 400, "invalid pagination")
				return
			}
			*target = n
		}
	}
	page, err := s.readWorkItems(r.Context(), query, view, q.Get("session_id"), limit, offset)
	if err != nil {
		agentDataError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(page)
}

type workPage struct {
	Items   []workView `json:"items"`
	HasMore bool       `json:"has_more"`
	Offset  int        `json:"offset"`
}

func workFilter(view string) (func(workView) bool, error) {
	switch view {
	case "", "all":
		return func(workView) bool { return true }, nil
	case "open":
		return func(v workView) bool { return !v.Closed() }, nil
	case "attention":
		return func(v workView) bool { return v.Attention != "" }, nil
	case "running":
		return func(v workView) bool { return !v.Closed() && !v.SessionMissing && v.RunState == "running" }, nil
	case "confirmation":
		return func(v workView) bool { return v.Attention == "confirmation" }, nil
	case "failed":
		return func(v workView) bool {
			return v.Attention == "failed" || v.Attention == "interrupted" || v.Attention == "cancelled"
		}, nil
	case "completed":
		return func(v workView) bool { return v.State == "completed" }, nil
	case "history":
		return func(v workView) bool { return v.Closed() }, nil
	default:
		return nil, fmt.Errorf("invalid work filter")
	}
}

func (v workView) matchesQuery(q string) bool {
	if q == "" {
		return true
	}
	contains := func(text string) bool { return strings.Contains(strings.ToLower(text), q) }
	if contains(v.Title) || contains(v.Progress) || contains(v.Summary) || contains(v.Question) || slices.ContainsFunc(v.RecentFiles, contains) {
		return true
	}
	return slices.ContainsFunc(v.Artifacts, func(a agentdata.WorkArtifact) bool { return contains(a.Title) || contains(a.Value) })
}

func (s *Server) readWorkItems(ctx context.Context, query, view, sessionID string, limit, offset int) (workPage, error) {
	matches, err := workFilter(view)
	if err != nil {
		return workPage{}, err
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		return workPage{}, fmt.Errorf("invalid work filter")
	}
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 256 || strings.ContainsRune(query, 0) {
		return workPage{}, fmt.Errorf("invalid work query")
	}
	query = strings.ToLower(query)
	items := []workView{}
	matched, more := 0, false
	for start := 0; start <= 100000; start += 100 {
		// Search the full projection, including live progress and unregistered
		// files. Filtering in SQLite first would discard these matches.
		batch, err := s.app.Agents().ListWork(ctx, "", sessionID, 100, start)
		if err != nil {
			return workPage{}, err
		}
		for _, item := range batch {
			v := s.workView(ctx, item)
			if !matches(v) || !v.matchesQuery(query) {
				continue
			}
			matched++
			if matched <= offset {
				continue
			}
			if len(items) == limit {
				more = true
				break
			}
			items = append(items, v)
		}
		if more || len(batch) < 100 {
			break
		}
	}
	return workPage{items, more, offset}, nil
}
