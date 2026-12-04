package agentdata

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

//go:embed presets/*.json
var builtinPresetFS embed.FS

// BuiltinPreset describes an expert template embedded directly in the
// EasyAgent binary so it can be enabled offline on any host.
type BuiltinPreset struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	PresetVersion         int64    `json:"preset_version"`
	RecommendedCompanions []string `json:"recommended_companions"`
	MemoryEnabled         bool     `json:"memory_enabled"`
	Tools                 []string `json:"tools"`
	Skills                []string `json:"skills"`
	Instructions          string   `json:"instructions"`
}

// BuiltinPresetStatus combines a bundled preset with its installation state in
// the local store.
type BuiltinPresetStatus struct {
	BuiltinPreset
	Installed        bool  `json:"installed"`
	Disabled         bool  `json:"disabled,omitempty"`
	InstalledVersion int64 `json:"installed_version,omitempty"`
	UpdateAvailable  bool  `json:"update_available,omitempty"`
}

var loadedBuiltinPresets = mustLoadBuiltinPresets()

func mustLoadBuiltinPresets() []BuiltinPreset {
	entries, err := fs.ReadDir(builtinPresetFS, "presets")
	if err != nil {
		panic("agentdata: read embedded presets: " + err.Error())
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	presets := make([]BuiltinPreset, 0, len(entries))
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := builtinPresetFS.ReadFile("presets/" + entry.Name())
		if err != nil {
			panic("agentdata: read preset " + entry.Name() + ": " + err.Error())
		}
		var preset BuiltinPreset
		if err := json.Unmarshal(raw, &preset); err != nil {
			panic("agentdata: parse preset " + entry.Name() + ": " + err.Error())
		}
		if preset.ID == "" || preset.Name == "" || preset.Instructions == "" || preset.PresetVersion < 1 {
			panic("agentdata: invalid embedded preset " + entry.Name())
		}
		if seen[preset.ID] {
			panic("agentdata: duplicate embedded preset id " + preset.ID)
		}
		seen[preset.ID] = true
		if preset.RecommendedCompanions == nil {
			preset.RecommendedCompanions = []string{}
		}
		if preset.Tools == nil {
			preset.Tools = DefaultTools()
		}
		if preset.Skills == nil {
			preset.Skills = []string{}
		}
		presets = append(presets, preset)
	}
	return presets
}

// BuiltinPresets returns a deep-cloned slice of all bundled expert presets.
func BuiltinPresets() []BuiltinPreset {
	out := make([]BuiltinPreset, len(loadedBuiltinPresets))
	for i, p := range loadedBuiltinPresets {
		p.RecommendedCompanions = slices.Clone(p.RecommendedCompanions)
		p.Tools = slices.Clone(p.Tools)
		p.Skills = slices.Clone(p.Skills)
		out[i] = p
	}
	return out
}

func findBuiltinPreset(id string) (BuiltinPreset, bool) {
	for _, p := range loadedBuiltinPresets {
		if p.ID == id {
			p.RecommendedCompanions = slices.Clone(p.RecommendedCompanions)
			p.Tools = slices.Clone(p.Tools)
			p.Skills = slices.Clone(p.Skills)
			return p, true
		}
	}
	return BuiltinPreset{}, false
}

// ListBuiltinPresetStatuses returns all bundled presets annotated with their
// local installation state.
func (s *Store) ListBuiltinPresetStatuses(ctx context.Context) ([]BuiltinPresetStatus, error) {
	existing, err := s.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Agent, len(existing))
	for _, a := range existing {
		byID[a.ID] = a
	}
	presets := BuiltinPresets()
	out := make([]BuiltinPresetStatus, 0, len(presets))
	for _, p := range presets {
		st := BuiltinPresetStatus{BuiltinPreset: p}
		if a, ok := byID[p.ID]; ok {
			st.Installed = true
			st.Disabled = a.Disabled
			st.InstalledVersion = a.PresetVersion
			st.UpdateAvailable = a.PresetVersion < p.PresetVersion
		}
		out = append(out, st)
	}
	return out, nil
}

// InstallBuiltinPresetOptions carries optional user-confirmed initial bindings
// when enabling a bundled preset for the first time.
type InstallBuiltinPresetOptions struct {
	Workspace          string   `json:"workspace,omitempty"`
	KnowledgeSourceIDs []string `json:"knowledge_source_ids,omitempty"`
}

// InstallBuiltinPreset creates a bundled expert in the local store if absent.
// If the expert is already installed, it returns the stored definition without
// overwriting user customizations or disabled state.
func (s *Store) InstallBuiltinPreset(ctx context.Context, presetID string, opts ...InstallBuiltinPresetOptions) (Agent, error) {
	preset, ok := findBuiltinPreset(presetID)
	if !ok {
		return Agent{}, fmt.Errorf("%w: unknown builtin preset %q", ErrNotFound, presetID)
	}
	var opt InstallBuiltinPresetOptions
	if len(opts) > 0 {
		opt = opts[0]
	}
	workspace := strings.TrimSpace(opt.Workspace)
	if workspace != "" {
		if !filepath.IsAbs(workspace) {
			return Agent{}, fmt.Errorf("workspace must be an absolute path")
		}
		workspace = filepath.Clean(workspace)
	}
	knowledge := []KnowledgeBinding{}
	seenSources := map[string]bool{}
	for _, rawID := range opt.KnowledgeSourceIDs {
		sourceID := strings.TrimSpace(rawID)
		if sourceID == "" || seenSources[sourceID] {
			continue
		}
		source, err := s.GetSource(ctx, sourceID)
		if err != nil {
			return Agent{}, err
		}
		if source.Disabled {
			return Agent{}, fmt.Errorf("knowledge source %q is disabled", sourceID)
		}
		knowledge = append(knowledge, KnowledgeBinding{SourceID: sourceID, Access: "read"})
		seenSources[sourceID] = true
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	agent := Agent{
		ID:            preset.ID,
		Name:          preset.Name,
		Instructions:  preset.Instructions,
		Workspace:     workspace,
		MemoryEnabled: preset.MemoryEnabled,
		Tools:         slices.Clone(preset.Tools),
		Skills:        slices.Clone(preset.Skills),
		Knowledge:     knowledge,
		Version:       1,
		PresetVersion: preset.PresetVersion,
		UpdatedAt:     now,
	}
	data, err := json.Marshal(agent)
	if err != nil {
		return Agent{}, err
	}
	db, err := s.open(ctx)
	if err != nil {
		return Agent{}, err
	}
	defer func() { _ = db.Close() }()
	if _, err = db.ExecContext(ctx, "INSERT INTO business_agents(id,definition,version) VALUES(?,?,?) ON CONFLICT(id) DO NOTHING", agent.ID, string(data), 1); err != nil {
		return Agent{}, err
	}
	var saved string
	if err = db.QueryRowContext(ctx, "SELECT definition FROM business_agents WHERE id=?", agent.ID).Scan(&saved); err != nil {
		return Agent{}, err
	}
	var stored Agent
	if err = json.Unmarshal([]byte(saved), &stored); err != nil {
		return Agent{}, err
	}
	return stored, nil
}
