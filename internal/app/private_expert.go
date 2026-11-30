package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/nightgopher/easyagent/internal/easycode"
	"github.com/nightgopher/easyagent/sdk/config"
	"github.com/nightgopher/easyagent/sdk/expertmarket"
	"github.com/nightgopher/easyagent/sdk/util"
	"gopkg.in/yaml.v3"
)

var privateExpertID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// PrivateExpertProfile is an operator-provisioned local policy, never a path
// supplied by the market or an agent. Missing policy is a hard failure.
func (a *App) PrivateExpertProfile(id string) (config.Config, error) {
	var profile config.Config
	if !privateExpertID.MatchString(id) {
		return profile, fmt.Errorf("invalid private expert id")
	}
	path := filepath.Join(config.HomeDir(), "private-expert-profiles", id+".yaml")
	if !config.StrictConfigFile(path) {
		return profile, fmt.Errorf("private expert profile must use strict configuration")
	}
	data, err := os.ReadFile(path) // #nosec G304 -- id is restricted to a single validated filename under the operator's profile directory.
	if err != nil {
		return profile, err
	}
	var required struct {
		Workspace string `yaml:"workspace"`
	}
	if err := yaml.Unmarshal(data, &required); err != nil || required.Workspace == "" {
		return profile, fmt.Errorf("private expert workspace must be explicitly configured")
	}
	profile = config.Default()
	if err := profile.LoadFromYAML(path); err != nil {
		return profile, err
	}
	if profile.ContextScope != "project" || profile.FilePolicy == nil || len(profile.FilePolicy.WriteAllow) == 0 || profile.AllowOutsideWorkspace || profile.EnableBash {
		return profile, fmt.Errorf("private expert profile requires project scope and a write policy, without shell or outside access")
	}
	if profile.Workspace == "" || !filepath.IsAbs(profile.Workspace) {
		return profile, fmt.Errorf("private expert workspace is required")
	}
	if profile.Submit != nil {
		if profile.Submit.PushEnabled() || profile.Submit.MR != nil || len(profile.Submit.Gate) == 0 || len(profile.Submit.Include) == 0 {
			return profile, fmt.Errorf("private expert submission must have a gate and explicit paths and must not push")
		}
		for _, path := range profile.Submit.Include {
			if !slices.Contains(profile.FilePolicy.WriteAllow, path) {
				return profile, fmt.Errorf("submission paths must match write policy")
			}
		}
	}
	info, err := os.Stat(profile.Workspace)
	if err != nil || !info.IsDir() {
		return profile, fmt.Errorf("private expert workspace is unavailable")
	}
	return profile, nil
}

// PrivateExperts always consults the current account; no user-specific catalog
// is stored in the process-wide public catalog cache.
func (a *App) PrivateExperts(ctx context.Context) ([]expertmarket.Template, error) {
	market := a.ExpertMarket()
	if market == nil {
		return nil, fmt.Errorf("private expert service unavailable")
	}
	// Public mirrors must not even open the account store or trigger a refresh.
	if !market.SupportsPrivateTemplates() {
		return nil, nil
	}
	if base := os.Getenv("EA_EASYCODE_BASE_URL"); base != "" && !util.MatchesHTTPSOrigin(base, easycode.DefaultBaseURL) {
		return nil, nil // A custom login service is not the official market's issuer.
	}
	manager, err := easycode.NewManager(config.HomeDir(), easycode.DefaultBaseURL)
	if err != nil {
		return nil, err
	}
	token, err := manager.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := market.PrivateTemplates(ctx, token)
	if errors.Is(err, expertmarket.ErrPrivateUnauthorized) {
		token, err = manager.RefreshAfterRejection(ctx, token)
		if err != nil {
			return nil, err
		}
		catalog, err = market.PrivateTemplates(ctx, token)
	}
	if err != nil {
		return nil, err
	}
	return catalog.Items, nil
}

func (a *App) authorizePrivateExpert(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	items, err := a.PrivateExperts(ctx)
	if err != nil {
		return fmt.Errorf("private expert authorization unavailable")
	}
	for _, item := range items {
		if item.ID == id && item.Kind == expertmarket.KindExpert {
			return nil
		}
	}
	return fmt.Errorf("private expert access denied")
}
