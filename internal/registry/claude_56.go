package registry

// The official catalog can lag a launch. Fill gaps before comparing snapshots
// so a refresh can replace each fallback independently. Explicit catalogs are
// operator-managed and may deliberately omit models.
// https://platform.claude.com/docs/en/about-claude/models/overview
func (catalog *staticModelsJSON) addClaude56Defaults(source string) {
	if source != "" && source != embeddedCatalogSource {
		return
	}
	for _, model := range []struct{ id, name string }{
		{"claude-opus-5-6", "Claude Opus 5.6"},
		{"claude-sonnet-5-6", "Claude Sonnet 5.6"},
	} {
		if findStaticModel(catalog.Claude, model.id) != nil {
			continue
		}
		catalog.Claude = append(catalog.Claude, &ModelInfo{
			ID: model.id, DisplayName: model.name, Object: "model",
			OwnedBy: "anthropic", Type: "claude", Created: 1797811200,
			ContextLength: 1000000, MaxCompletionTokens: 128000,
			SupportedInputModalities:  []string{"text", "image"},
			SupportedOutputModalities: []string{"text"},
			NativeCapabilities:        &NativeCapabilities{WebSearch: new(true)},
			Thinking: &ThinkingSupport{
				DynamicAllowed: true,
				Levels:         []string{"low", "medium", "high", "xhigh", "max"},
			},
		})
	}
}
