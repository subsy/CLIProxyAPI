package registry

import (
	"slices"
	"testing"
)

func TestClaude56CatalogRefresh(t *testing.T) {
	original := getModels()
	t.Cleanup(func() {
		modelsCatalogStore.mu.Lock()
		modelsCatalogStore.data = original
		modelsCatalogStore.mu.Unlock()
	})

	const stale = `{"claude":[{"id":"claude-opus-5-5"}]}`
	if err := loadModelsFromBytes([]byte(stale), embeddedCatalogSource); err != nil {
		t.Fatal(err)
	}
	checkModels := func() {
		t.Helper()
		models := GetClaudeModels()
		if len(models) != 3 || findStaticModel(models, "claude-opus-5-5") == nil {
			t.Fatalf("expected the original and two launch models, got %v", models)
		}
		for _, id := range []string{"claude-opus-5-6", "claude-sonnet-5-6"} {
			model := findStaticModel(models, id)
			if model == nil || model.Type != "claude" || model.OwnedBy != "anthropic" ||
				model.ContextLength != 1000000 || model.MaxCompletionTokens != 128000 ||
				model.Thinking == nil || model.Thinking.ZeroAllowed || !model.Thinking.DynamicAllowed ||
				!slices.Equal(model.Thinking.Levels, []string{"low", "medium", "high", "xhigh", "max"}) {
				t.Fatalf("wrong definition for %s: %+v", id, model)
			}
			if info := LookupStaticModelInfo(id + "[1m]"); info == nil || info.ID != id {
				t.Fatalf("wrong context variant for %s: %+v", id, info)
			}
		}
	}
	checkModels()
	changed, err := publishCatalogBytes([]byte(stale), "")
	if err != nil || slices.Contains(changed, "claude") {
		t.Fatalf("unchanged refresh: %v, %v", changed, err)
	}
	checkModels()

	partial := []byte(`{"claude":[{"id":"claude-sonnet-5-6","display_name":"Upstream"}]}`)
	changed, err = publishCatalogBytes(partial, "")
	if err != nil || !slices.Contains(changed, "claude") {
		t.Fatalf("upstream refresh: %v, %v", changed, err)
	}
	models := GetClaudeModels()
	if len(models) != 2 || models[0].DisplayName != "Upstream" || models[1].ID != "claude-opus-5-6" {
		t.Fatalf("upstream should win without duplicates: %+v", models)
	}
	if _, err = publishCatalogBytes(partial, "/custom.json"); err != nil || len(GetClaudeModels()) != 1 {
		t.Fatalf("custom catalog should be authoritative: %v, %v", GetClaudeModels(), err)
	}
}
