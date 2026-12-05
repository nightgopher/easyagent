package main

import (
	"path/filepath"
	"sync"
)

// Reserve on the UI thread; an older worker cannot overwrite a newer snapshot,
// including the final synchronous save during shutdown.
type nativeStore struct {
	mu       sync.Mutex
	versions map[string]uint64
	dir      string
}

func (s *nativeStore) reserve(name string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.versions == nil {
		s.versions = map[string]uint64{}
	}
	s.versions[name]++
	return s.versions[name]
}
func (s *nativeStore) save(name string, version uint64, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version != s.versions[name] {
		return nil
	}
	return atomicJSON(filepath.Join(s.dir, name), value)
}
func (l *liveState) configBusy() bool {
	return l.configMutating() || l.Loading["easycode-login"]
}
func (l *liveState) configMutating() bool {
	return l.Loading["account-apply"] || l.Loading["business-save"] || l.Loading["model-save"] || l.Loading["host-save"] || l.Loading["configuration"] || l.Loading["easycode-apply"] || l.Loading["easycode-logout"] || l.Loading["codex-apply"] || l.Loading[directAccessLoading]
}
func cloneConfig(cfg clientConfig) clientConfig {
	cfg.Hosts = append([]hostConfig{}, cfg.Hosts...)
	cfg.HostHistory = append([]hostConfig(nil), cfg.HostHistory...)
	if cfg.ModelProfiles != nil {
		profiles := make(map[string]modelConfig, len(cfg.ModelProfiles))
		for id, profile := range cfg.ModelProfiles {
			profiles[id] = profile
		}
		cfg.ModelProfiles = profiles
	}
	if cfg.PreviousModel != nil {
		previous := *cfg.PreviousModel
		cfg.PreviousModel = &previous
	}
	if cfg.DirectAccess != nil {
		direct := *cfg.DirectAccess
		cfg.DirectAccess = &direct
	}
	return cfg
}
