package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMachineDefaultsSitUnderTheFile: SILO_DEFAULT_* is a default the machine
// gives (SiloOS names its own embedder so), which silo.yaml and the form
// still change, while SILO_* stays what wins over both.
func TestMachineDefaultsSitUnderTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "silo.yaml")
	t.Setenv("SILO_DEFAULT_EMBEDDING_MODEL", "siloembed/granite")
	t.Setenv("SILO_DEFAULT_PROVIDERS__SILOEMBED__BASE_URL", "http://siloembed:8080/v1")
	t.Setenv("SILO_DEFAULT_EMBEDDING_MODELS", "siloembed/granite, openai/text-embedding-3-small")
	t.Setenv("SILO_DEFAULT_SEARCH__ENGINE", "brave")
	t.Setenv("SILO_SEARCH__ENGINE", "exa")

	s, err := LoadPath(path)
	if err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if c.EmbedModel != "siloembed/granite" || s.Source("embedding_model") != SourceMachine {
		t.Fatalf("embedding_model %q from %v", c.EmbedModel, s.Source("embedding_model"))
	}
	if got := c.ProviderSettings("siloembed").Get("base_url"); got != "http://siloembed:8080/v1" {
		t.Fatalf("base_url %q", got)
	}
	if got := c.EmbeddingModels; len(got) != 2 || got[1] != "openai/text-embedding-3-small" {
		t.Fatalf("embedding_models %v", got)
	}
	// The environment proper still wins, and is still what locks a field.
	if c.Search.Engine != "exa" || s.Source("search.engine") != SourceEnv {
		t.Fatalf("search.engine %q from %v", c.Search.Engine, s.Source("search.engine"))
	}
	// A machine default is no setting of its own name.
	if s.Source("default_embedding_model") != SourceDefault {
		t.Fatal("SILO_DEFAULT_EMBEDDING_MODEL was also read as default_embedding_model")
	}
	for _, f := range s.Fields() {
		if f.Key == "embedding_model" && (f.Source != SourceMachine || f.EnvName != "SILO_DEFAULT_EMBEDDING_MODEL") {
			t.Fatalf("field %+v", f)
		}
	}

	// The operator's own choice replaces it.
	if err := s.Patch(map[string]string{"embedding_model": "openai/text-embedding-3-small"}); err != nil {
		t.Fatal(err)
	}
	if c := s.Config(); c.EmbedModel != "openai/text-embedding-3-small" || s.Source("embedding_model") != SourceYAML {
		t.Fatalf("embedding_model %q from %v", c.EmbedModel, s.Source("embedding_model"))
	}

	// None is a choice too: emptied, the setting is written empty, since
	// taking its line out would only bring the machine's default back.
	if err := s.Patch(map[string]string{"embedding_model": ""}); err != nil {
		t.Fatal(err)
	}
	if c := s.Config(); c.EmbedModel != "" || s.Source("embedding_model") != SourceYAML {
		t.Fatalf("emptied: embedding_model %q from %v", c.EmbedModel, s.Source("embedding_model"))
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "embedding_model:") {
		t.Fatalf("the empty choice was not written:\n%s", raw)
	}
}
