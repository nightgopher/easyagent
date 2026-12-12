package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/nightgopher/easyagent/internal/agentdata"
)

// Zero values preserve the behavior of a host without an explicit policy.
type stewardPolicy struct {
	Mode      string `json:"mode"`
	Single    bool   `json:"single"`
	NoSummary bool   `json:"no_summary"`
	NoReview  bool   `json:"no_review"`
	Retry     bool   `json:"retry"`
	Quiet     bool   `json:"quiet"`
	Model     string `json:"model"`
	Recipient string `json:"recipient"`
}

func (s *Server) policyFile() string {
	return filepath.Join(s.app.Config().DataDir, "steward-settings.json")
}
func (s *Server) readPolicy() (stewardPolicy, error) {
	var p stewardPolicy
	b, err := os.ReadFile(s.policyFile())
	if os.IsNotExist(err) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(b, &p)
	return p, err
}
func (s *Server) stewardSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.policyMu.Lock()
	defer s.policyMu.Unlock()
	p, err := s.readPolicy()
	if err != nil {
		writeError(w, 500, "无法读取管家配置")
		return
	}
	if r.Method == http.MethodPut {
		old := p
		if !decodeAgentJSON(w, r, &p) {
			return
		}
		if (p.Mode != "" && p.Mode != "direct" && p.Mode != "delegate") || len(p.Model) > 256 || strings.ContainsAny(p.Model, "\r\n\x00") {
			writeError(w, 400, "无效的管家设置")
			return
		}
		if p.Recipient != old.Recipient && p.Recipient != "" && p.Recipient != agentdata.StewardID {
			expert, err := s.app.Agents().GetAgent(r.Context(), p.Recipient)
			if err != nil || expert.Disabled || !s.sessionVisibility(r.Context())(p.Recipient) {
				writeError(w, 400, "专家不可用")
				return
			}
		}
		b, _ := json.Marshal(p)
		if err := privateReplace(s.policyFile(), b); err != nil {
			writeError(w, 500, "无法保存管家配置")
			return
		}
	}
	jsonResponse(w, p)
}
