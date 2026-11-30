package app

import (
	"github.com/nightgopher/easyagent/internal/agents/coding"
	"github.com/nightgopher/easyagent/sdk/ai"
	"github.com/nightgopher/easyagent/sdk/config"
)

// ResolveModel exposes application catalog metadata without coupling the SDK
// runtime to the internal model registry.
func (a *App) ResolveModel(model ai.Model) ai.Model {
	if resolver, ok := a.ResolveApplication("").(interface{ ResolveModel(ai.Model) ai.Model }); ok {
		return resolver.ResolveModel(model)
	}
	return model
}

// Pin the catalog to the session connection, not the process's default model.
// Normally the boot catalog is reusable. The same model ID at a different
// endpoint (or with a different account) need not accept the same inputs.
func (a *App) sessionModelResolver(cfg config.Config) func(ai.Model) ai.Model {
	if catalog, ok := a.ResolveApplication("coding").(coding.CodingApplication); ok {
		boot := catalog.Cfg
		if boot.Provider == cfg.Provider && boot.DataDir == cfg.DataDir && boot.OpenAIBaseURL == cfg.OpenAIBaseURL && boot.OpenAIAPIKey == cfg.OpenAIAPIKey {
			return catalog.ResolveModel
		}
	}
	return coding.NewCodingApplication(cfg).ResolveModel
}
