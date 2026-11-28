package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"silo.agent/internal/llm"
)

func TestEnvKeyNesting(t *testing.T) {
	if got := envKey("SILO_OPENROUTER__API_KEY"); got != "openrouter.api_key" {
		t.Fatalf("got %q", got)
	}
	if got := envKey("SILO_HTTP_ADDR"); got != "http_addr" {
		t.Fatalf("got %q", got)
	}
	if got := envKey("SILO_SEARCH__ENGINE"); got != "search.engine" {
		t.Fatalf("got %q", got)
	}
	if got := EnvName("openrouter.api_key"); got != "SILO_OPENROUTER__API_KEY" {
		t.Fatalf("got %q", got)
	}
}

func TestLoadEnvOverridesYAML(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("providers:\n  openrouter:\n    api_key: from-yaml\nhttp_addr: \":9\"\nsearch:\n  engine: from-yaml\n")
	if err := os.WriteFile(filepath.Join(dir, "silo.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("SILO_PROVIDERS__OPENROUTER__API_KEY", "from-env")
	t.Setenv("SILO_SEARCH__ENGINE", "from-env")
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if c.Providers["openrouter"].APIKey != "from-env" {
		t.Fatalf("key %q", c.Providers["openrouter"].APIKey)
	}
	if c.HTTPAddr != ":9" {
		t.Fatalf("http_addr %q", c.HTTPAddr)
	}
	if c.Search.Engine != "from-env" {
		t.Fatalf("search.engine %q", c.Search.Engine)
	}
	if s.Source("providers.openrouter.api_key") != SourceEnv {
		t.Fatalf("source %s", s.Source("providers.openrouter.api_key"))
	}
	if s.Source("http_addr") != SourceYAML {
		t.Fatalf("source %s", s.Source("http_addr"))
	}
	if s.Source("model") != SourceDefault {
		t.Fatalf("source %s", s.Source("model"))
	}
}

func TestLoadSearchEngineDefault(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if c.Search.Engine != "builtin" {
		t.Fatalf("search.engine %q", c.Search.Engine)
	}
	if c.MCPStdioImage != DefaultMCPStdioImage() {
		t.Fatalf("mcp_stdio_image %q", c.MCPStdioImage)
	}
	// No model is built in: every one is the operator's choice.
	if c.Model != "" || c.EmbedModel != "" || c.TranscribeModel() != "" || c.Voice.SpeechModel != "" {
		t.Fatalf("a model nobody chose: model %q embedding %q transcribe %q speech %q", c.Model, c.EmbedModel, c.TranscribeModel(), c.Voice.SpeechModel)
	}
	for _, kind := range llm.Kinds {
		if got := c.KindModels(kind.ID); len(got) != 0 {
			t.Fatalf("%s models allowed by default: %q", kind.ID, got)
		}
	}
	if c.Runs.Timeout() != 120*time.Minute {
		t.Fatalf("runs.max_duration default %v", c.Runs.Timeout())
	}
}

func TestPatchPreservesCommentsAndDoesNotBakeEnv(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("# keep me\nproviders:\n  openrouter:\n    api_key: from-yaml # secret\nhttp_addr: \":9\"\n")
	if err := os.WriteFile(filepath.Join(dir, "silo.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("SILO_PROVIDERS__OPENROUTER__API_KEY", "from-env")
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Patch(map[string]string{"model": "openrouter/openai/gpt-test"}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "silo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(got)
	if !strings.Contains(body, "keep me") || !strings.Contains(body, "from-yaml") {
		t.Fatalf("lost yaml:\n%s", body)
	}
	if strings.Contains(body, "from-env") {
		t.Fatalf("baked env:\n%s", body)
	}
	if !strings.Contains(body, "openrouter/openai/gpt-test") {
		t.Fatalf("missing model:\n%s", body)
	}
	if s.Config().Providers["openrouter"].APIKey != "from-env" {
		t.Fatalf("env should still win %q", s.Config().Providers["openrouter"].APIKey)
	}
	if s.Config().Model != "openrouter/openai/gpt-test" {
		t.Fatalf("model %q", s.Config().Model)
	}
}

func TestWriteYAMLRejectsUnknownEngine(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteYAML([]byte("search:\n  engine: nope\n")); err == nil {
		t.Fatal("expected unknown engine")
	}
	if err := s.WriteYAML([]byte("search:\n  engine: duckduckgo_scraper\nmodel: openai/gpt-test\n")); err != nil {
		t.Fatal(err)
	}
	// The engine from before the Built-in Scraper reads as the built-in.
	if got := s.Config().Search.Engine; got != "builtin" || s.Get("search.engine") != "builtin" {
		t.Fatalf("old engine id read as %q", got)
	}
	if !KnownKey("search.builtin.sources") {
		t.Fatal("the built-in engine's setting should be a known key")
	}
	if s.Config().Model != "openai/gpt-test" {
		t.Fatalf("model %q", s.Config().Model)
	}
	if s.Source("model") != SourceYAML {
		t.Fatalf("source %s", s.Source("model"))
	}
}

func TestKnownKey(t *testing.T) {
	if !KnownKey("model") || !KnownKey("search.engine") || !KnownKey("mcp_stdio_image") || KnownKey("nope") {
		t.Fatal("catalog")
	}
	if !KnownKey("providers.openai.api_key") || !KnownKey("providers.anthropic.cache") {
		t.Fatal("provider settings should be known")
	}
	if KnownKey("providers.nope.api_key") {
		t.Fatal("unknown provider should not be known")
	}
}

func TestSetAndReadModels(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	models := []string{"openrouter/openai/gpt-5.6-luna", "anthropic/claude-opus-5"}
	if err := s.SetModels(models); err != nil {
		t.Fatal(err)
	}
	got := s.AllowedModels()
	if len(got) != 2 || got[0] != models[0] || got[1] != models[1] {
		t.Fatalf("allowed models %v", got)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "silo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "models:") {
		t.Fatalf("yaml missing models:\n%s", raw)
	}
}

func TestProviderSettingsParse(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("providers:\n  openai:\n    api_key: k\n    cache: true\n  anthropic:\n    api_key: a\n    cache: true\n    cache_ttl: 1h\n    max_tokens: 1234\n")
	if err := os.WriteFile(filepath.Join(dir, "silo.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if !c.Providers["openai"].Cache {
		t.Fatal("openai cache should be true")
	}
	an := c.Providers["anthropic"]
	if an.MaxTokens != 1234 || an.CacheTTL != "1h" {
		t.Fatalf("anthropic provider %+v", an)
	}
	settings := c.ProviderSettings("anthropic")
	if settings.Get("cache_ttl") != "1h" || settings.Get("max_tokens") != "1234" {
		t.Fatalf("settings %+v", settings)
	}
}

func TestProviderIgnoreSetting(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("providers:\n  openrouter:\n    api_key: k\n    ignore: none\n  openai:\n    api_key: k\n")
	if err := os.WriteFile(filepath.Join(dir, "silo.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c := s.Config()
	if v, ok := c.ProviderSettings("openrouter")["ignore"]; !ok || v != "none" {
		t.Fatalf("openrouter ignore = %q, %v", v, ok)
	}
	// Unset stays absent so the engine applies its default.
	if _, ok := c.ProviderSettings("openai")["ignore"]; ok {
		t.Fatal("openai should carry no ignore setting")
	}
}

func TestValidateRejectsBadProviderAndModel(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.WriteYAML([]byte("providers:\n  nope:\n    api_key: x\n")); err == nil {
		t.Fatal("expected unknown provider rejection")
	}
	if err := s.WriteYAML([]byte("models:\n  - notamodel\n")); err == nil {
		t.Fatal("expected invalid model rejection")
	}
	if err := s.WriteYAML([]byte("providers:\n  openai:\n    api_key: x\nmodels:\n  - openai/gpt-x\n")); err != nil {
		t.Fatal(err)
	}
}

func TestTranscribeModel(t *testing.T) {
	if got := (Config{}).TranscribeModel(); got != "" {
		t.Fatalf("unset = %q", got)
	}
	if got := (Config{Transcribe: " OFF "}).TranscribeModel(); got != "" {
		t.Fatalf("off = %q", got)
	}
	if got := (Config{Transcribe: "local/whisper"}).TranscribeModel(); got != "local/whisper" {
		t.Fatalf("set = %q", got)
	}
	if !KnownKey("transcribe_model") || !KnownKey("providers.local.base_url") {
		t.Fatal("transcribe_model and the local provider should be known keys")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Config().TranscribeModel() != "" {
		t.Fatal("a transcription model nobody chose")
	}
	if err := s.WriteYAML([]byte("transcribe_model: whisper\n")); err == nil {
		t.Fatal("a bare model id must be rejected")
	}
	if err := s.WriteYAML([]byte("transcribe_model: off\n")); err != nil {
		t.Fatal(err)
	}
	if s.Config().TranscribeModel() != "" {
		t.Fatal("off should disable voice")
	}
}

func TestRunsTimeout(t *testing.T) {
	cases := map[string]time.Duration{
		"":      DefaultRunMaxDuration,
		"120m":  120 * time.Minute,
		"2h":    2 * time.Hour,
		"45":    45 * time.Minute,
		"-1":    0,
		"-5m":   0,
		"bogus": DefaultRunMaxDuration,
		"0":     DefaultRunMaxDuration,
	}
	for in, want := range cases {
		if got := (Runs{MaxDuration: in}).Timeout(); got != want {
			t.Errorf("Timeout(%q) = %v, want %v", in, got, want)
		}
	}
}

// A model setting emptied in Admin goes back to no choice: its line leaves
// silo.yaml, so a setting with a built-in default (model, embedding_model)
// takes that default again instead of an empty model.
func TestPatchEmptyModelRoleUnsets(t *testing.T) {
	dir := t.TempDir()
	raw := []byte("model: openrouter/openai/gpt-test\nembedding_model: openai/text-embedding-3-large\nmodel_title: openrouter/title\nmodel_decision: openrouter/x\nproviders:\n  openrouter:\n    ignore: DeepInfra\n")
	if err := os.WriteFile(filepath.Join(dir, "silo.yaml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Patch(map[string]string{"model": "", "embedding_model": "", "model_title": "", "model_decision": "", "providers.openrouter.ignore": ""}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "silo.yaml"))
	for _, key := range []string{"model:", "embedding_model:", "model_title:", "model_decision:"} {
		if strings.Contains(string(got), "\n"+key) || strings.HasPrefix(string(got), key) {
			t.Fatalf("%s still in silo.yaml:\n%s", key, got)
		}
	}
	c := s.Config()
	if c.Model != "" || c.EmbedModel != "" || c.ModelTitle != "" {
		t.Fatalf("model %q embedding %q title %q", c.Model, c.EmbedModel, c.ModelTitle)
	}
	if s.Source("model") != SourceDefault {
		t.Fatalf("model source %v", s.Source("model"))
	}
	// Any other setting emptied is still written empty: an empty ignore list
	// means "ignore nobody", not the default.
	if !strings.Contains(string(got), "ignore:") {
		t.Fatalf("ignore was removed:\n%s", got)
	}
}

// TestProviderSettingsCarryEveryDeclaredKey fails when a provider declares a
// setting (Admin draws a field for it) that Provider does not carry to the
// engine: the operator's value would be dropped without a word.
func TestProviderSettingsCarryEveryDeclaredKey(t *testing.T) {
	for _, d := range llm.Descriptors() {
		for _, def := range d.Settings {
			value := "x"
			switch {
			case def.Type == "bool":
				value = "true"
			case def.Key == "max_tokens":
				value = "7"
			}
			raw := []byte("providers:\n  " + d.ID + ":\n    " + def.Key + ": " + value + "\n")
			s, err := FromYAML(raw)
			if err != nil {
				t.Fatalf("%s.%s: %v", d.ID, def.Key, err)
			}
			if got := s.Config().ProviderSettings(d.ID).Get(def.Key); got == "" {
				t.Errorf("providers.%s.%s is declared but not passed to the provider", d.ID, def.Key)
			}
		}
	}
}

// TestEveryListIsCommaSeparatedInTheEnvironment fails when a setting that
// holds a list of strings is missing from envLists: SILO_MODELS=a,b would
// otherwise be one model named "a,b".
func TestEveryListIsCommaSeparatedInTheEnvironment(t *testing.T) {
	var walk func(prefix string, typ reflect.Type)
	walk = func(prefix string, typ reflect.Type) {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			tag := f.Tag.Get("koanf")
			if tag == "" {
				continue
			}
			key := tag
			if prefix != "" {
				key = prefix + "." + tag
			}
			switch {
			case f.Type.Kind() == reflect.Struct:
				walk(key, f.Type)
			case f.Type.Kind() == reflect.Slice && f.Type.Elem().Kind() == reflect.String:
				if !envLists[key] {
					t.Errorf("%s holds a list but is not in envLists", key)
				}
			}
		}
	}
	walk("", reflect.TypeOf(Config{}))

	t.Setenv("SILO_MODELS", "openrouter/a/b, anthropic/c")
	s, err := LoadPath(filepath.Join(t.TempDir(), "silo.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Config().Models; len(got) != 2 || got[0] != "openrouter/a/b" || got[1] != "anthropic/c" {
		t.Fatalf("models = %q", got)
	}
}
