package server

import "net/http"

// Task cards need the latest public reply and queue state, without replaying
// the entire transcript (including tool arguments) on every refresh.
type taskStatusResponse struct {
	Progress string `json:"progress,omitempty"`
	State    string `json:"state"`
	Reply    string `json:"reply,omitempty"`
	Error    string `json:"error,omitempty"`
	Queued   int    `json:"queued"`
	Paused   bool   `json:"paused"`
}

func (s *Server) taskStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.app.SessionManager().Exists(id) {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	queue, err := s.readQueue(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "cannot read task queue")
		return
	}
	status := taskStatusResponse{State: "idle", Queued: len(queue.Items), Paused: queue.Paused}
	s.runs.mu.Lock()
	if state := s.runs.sessions[id]; state != nil && state.run != nil {
		run := state.run
		status.Progress = taskProgress(run)
		status.State, status.Error = run.State, run.Error
		if run.State == "completed" {
			status.Reply = run.last.Text
		}
	}
	s.runs.mu.Unlock()
	if reply := []rune(status.Reply); len(reply) > 600 {
		status.Reply = string(reply[:600]) + "…"
	}
	jsonResponse(w, status)
}
