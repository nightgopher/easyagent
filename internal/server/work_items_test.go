package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nightgopher/easyagent/internal/agentdata"
	"github.com/stretchr/testify/require"
)

func TestWorkAPITracksExplicitSessionsAndProjectsRuntime(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	sess, err := s.app.NewSession(context.Background())
	require.NoError(t, err)
	path := "/work"
	w := businessRequest(t, s, "POST", path, map[string]any{"session_id": sess.SessionID(), "title": "准备演示"}, 201)
	var item workView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &item))
	require.Equal(t, "active", item.State)
	businessRequest(t, s, "POST", path, map[string]any{"session_id": "missing", "title": "x"}, 404)
	businessRequest(t, s, "POST", path, map[string]any{"session_id": sess.SessionID(), "title": "x", "agent_id": "forged"}, 400)
	update := item.WorkUpdate
	update.State = "waiting_review"
	w = businessRequest(t, s, "PUT", path+"/"+item.ID, update, 200)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &item))
	require.Equal(t, "waiting_review", item.Attention)
	businessRequest(t, s, "PUT", path+"/"+item.ID, update, 409)
	// A turn ending does not close the work; a failed/interrupted run is surfaced.
	for _, state := range []string{"completed", "failed", "interrupted", "waiting_confirmation", "running"} {
		s.runs.mu.Lock()
		s.runs.sessionLocked(sess.SessionID()).run = &sessionRun{ID: "run-test", SessionID: sess.SessionID(), State: state, StartedAt: time.Now()}
		s.runs.mu.Unlock()
		w = businessRequest(t, s, "GET", path+"/"+item.ID, nil, 200)
		var view workView
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &view))
		require.Equal(t, "waiting_review", view.State)
		require.Equal(t, state, view.RunState)
		for _, filter := range []string{"running", "confirmation", "failed", "completed"} {
			page := businessRequest(t, s, "GET", "/work?limit=1&view="+filter, nil, 200)
			want := filter == "running" && state == "running" || filter == "confirmation" && state == "waiting_confirmation" || filter == "failed" && (state == "failed" || state == "interrupted" || state == "cancelled")
			require.Equal(t, want, strings.Contains(page.Body.String(), item.ID), "%s in %s", state, filter)
		}
		if state == "running" {
			require.Empty(t, view.Attention)
		} else {
			require.NotEmpty(t, view.Attention)
		}
	}
	// Remove the test-only running projection before server cleanup.
	s.runs.mu.Lock()
	delete(s.runs.sessions, sess.SessionID())
	s.runs.mu.Unlock()
	w = businessRequest(t, s, "GET", "/work?view=attention&limit=1", nil, 200)
	require.Contains(t, w.Body.String(), item.ID)
	businessRequest(t, s, "GET", "/work?limit=-1", nil, 400)
	businessRequest(t, s, "GET", "/work?view=unknown", nil, 400)
	_, err = s.app.Agents().UpdateWork(context.Background(), item.ID, "", agentdata.WorkUpdate{Title: item.Title, State: "completed", Version: item.Version})
	require.NoError(t, err)
	w = businessRequest(t, s, "GET", "/work?view=attention", nil, 200)
	require.NotContains(t, w.Body.String(), item.ID)
	require.Contains(t, businessRequest(t, s, "GET", "/work?view=completed", nil, 200).Body.String(), item.ID)
	require.Contains(t, businessRequest(t, s, "GET", "/work?view=history", nil, 200).Body.String(), item.ID)
	s.SetAPIKey("owner-token")
	businessRequest(t, s, "GET", "/work", nil, 401)
	businessRequest(t, s, "PUT", "/work/"+item.ID, update, 401)
}

func TestTrackedWorkFilesStayScopedAndSeparateFromAcceptance(t *testing.T) {
	s, _, _ := newRunTestServer(t)
	owner, err := s.app.NewSession(t.Context())
	require.NoError(t, err)
	other, err := s.app.NewSession(t.Context())
	require.NoError(t, err)
	// Track before an external job produces a file.
	var item workView
	res := businessRequest(t, s, "POST", "/work", map[string]any{"session_id": owner.SessionID(), "title": "周会"}, 201)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &item))
	require.Empty(t, item.RecentFiles)
	filename := filepath.Join(owner.Workspace(), "notes.md")
	require.NoError(t, os.WriteFile(filename, []byte("review only"), 0600))
	s.runs.mu.Lock()
	state := s.runs.sessionLocked(owner.SessionID())
	state.run = &sessionRun{ID: "first", SessionID: owner.SessionID(), State: "completed"}
	state.rememberFiles(owner.Workspace(), []runFileChange{{Path: "notes.md"}})
	s.runs.mu.Unlock()
	page, err := s.readWorkItems(t.Context(), "NOTES.md", "open", "", 10, 0)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, []string{"notes.md"}, page.Items[0].RecentFiles)
	require.Empty(t, page.Items[0].Artifacts)
	base := "/workspace/download?work_id=" + item.ID + "&path=notes.md&session_id="
	require.Equal(t, "review only", businessRequest(t, s, "GET", base+owner.SessionID(), nil, 200).Body.String())
	businessRequest(t, s, "GET", base+other.SessionID(), nil, 404)
	businessRequest(t, s, "GET", "/workspace/download?work_id="+item.ID+"&path=notes.md", nil, 404)
	update := item.WorkUpdate
	update.Artifacts = []agentdata.WorkArtifact{{Kind: "file", Title: "整理后的清单", Value: "notes.md"}}
	res = businessRequest(t, s, "PUT", "/work/"+item.ID, update, 200)
	var registered workView
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &registered))
	require.Equal(t, "active", registered.State)
	require.Empty(t, registered.RecentFiles)
	require.Len(t, registered.Artifacts, 1)
	require.Contains(t, businessRequest(t, s, "GET", "/work?q=notes.md", nil, 200).Body.String(), item.ID)
	require.NoError(t, os.Rename(filename, filename+".moved"))
	businessRequest(t, s, "GET", base+owner.SessionID(), nil, 404)
	require.Contains(t, businessRequest(t, s, "GET", "/work?view=open", nil, 200).Body.String(), item.ID)
	s.SetAPIKey("fixture")
	businessRequest(t, s, "GET", base+owner.SessionID(), nil, 401)
}

func TestRecentWorkFilesBoundedAndScopedToWorkspace(t *testing.T) {
	var state sessionRunState
	for i := 0; i < 20; i++ {
		state.rememberFiles("one", []runFileChange{{Path: fmt.Sprintf("report%d.md", i)}})
	}
	state.rememberFiles("one", []runFileChange{{Path: "report8.md"}, {Path: "report9.md"}})
	require.Len(t, state.recentFiles, 16)
	require.Equal(t, []string{"report8.md", "report9.md", "report19.md"}, state.recentFiles[:3])
	require.NotContains(t, state.recentFiles, "report0.md")
	state.rememberFiles("two", nil)
	require.Empty(t, state.recentFiles, "even a text-only turn invalidates files from a different workspace")
	state.rememberFiles("two", []runFileChange{{Path: "other.md"}})
	require.Equal(t, []string{"other.md"}, state.recentFiles)
}
