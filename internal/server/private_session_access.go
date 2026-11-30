package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/nightgopher/easyagent/sdk/config"
)

func (s *Server) sessionWriteConfig(ctx context.Context, id string) (config.Config, error) {
	cfg := s.app.Config()
	if id == "" {
		return cfg, nil
	}
	agentID, err := s.app.SessionManager().AgentID(id)
	if err != nil || agentID == "" {
		return cfg, err
	}
	definition, err := s.app.Agents().GetAgent(ctx, agentID)
	if err != nil {
		return cfg, err
	}
	if definition.PrivateTemplateID == "" {
		return cfg, nil
	}
	if err := s.checkPrivateSession(ctx, id); err != nil {
		return cfg, err
	}
	profile, err := s.app.PrivateExpertProfile(definition.PrivateTemplateID)
	if err != nil {
		return cfg, err
	}
	cfg.FilePolicy = profile.FilePolicy
	return cfg, nil
}

func (s *Server) checkPrivateSession(ctx context.Context, id string) error {
	agentID, err := s.app.SessionManager().AgentID(id)
	if err != nil {
		return err
	}
	if agentID == "" {
		return nil
	}
	definition, err := s.app.Agents().GetAgent(ctx, agentID)
	if err != nil {
		return err
	}
	if definition.PrivateTemplateID == "" {
		return nil
	}
	visible := s.sessionVisibility(ctx)
	if !visible(agentID) {
		return errors.New("private session unavailable")
	}
	return nil
}

// All session-specific REST endpoints, including run snapshots and queued
// messages, must honor revocation, not only the chat endpoint.
func (s *Server) privateSessionsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A revoked user must still be able to stop an in-flight run. This
		// endpoint returns only the cancellation result, not session content.
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/run/cancel") {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/sessions/") {
			id := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/sessions/"), "/", 2)[0]
			if id != "" && id != "search" && s.app.SessionManager().Exists(id) {
				if err := s.checkPrivateSession(r.Context(), id); err != nil {
					var syntax *json.SyntaxError
					if errors.As(err, &syntax) {
						writeError(w, http.StatusBadRequest, "invalid session metadata")
						return
					}
					writeError(w, http.StatusNotFound, "session not found or unavailable")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sessionVisibility scopes discovery to experts the current account can use.
// It deliberately does not persist the user-specific authorization result.
func (s *Server) sessionVisibility(ctx context.Context) func(string) bool {
	permitted := map[string]bool{}
	fetched := false
	return func(agentID string) bool {
		if agentID == "" {
			return true
		}
		definition, err := s.app.Agents().GetAgent(ctx, agentID)
		if err != nil {
			return false
		}
		if definition.PrivateTemplateID == "" {
			return true
		}
		if !fetched {
			fetched = true
			items, err := s.privateExpertTemplates(ctx)
			if err == nil {
				for _, item := range items {
					permitted[item.ID] = true
				}
			}
		}
		return permitted[definition.PrivateTemplateID]
	}
}
