package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"silo.agent/internal/caddy"
	"silo.agent/internal/llm"
	"silo.agent/internal/search"
	"silo.agent/internal/settingdef"
)

func setDefaults(k *koanf.Koanf) {
	_ = k.Set("http_addr", ":8080")
	_ = k.Set("data_dir", "./data")
	_ = k.Set("database_url", DefaultDatabaseURL)
	_ = k.Set("cp_url", "http://host.containers.internal:8080")
	_ = k.Set("worker_addr", ":8081")
	_ = k.Set("bot_image", DefaultBotImage())
	_ = k.Set("mcp_stdio_image", DefaultMCPStdioImage())
	_ = k.Set("images.pull", PullMissing)
	_ = k.Set("bot_limits.pids", DefaultBotPids)
	_ = k.Set("drives.image", DefaultDriveImage())
	_ = k.Set("drives.cache_max_size", "10G")
	_ = k.Set("egress.enabled", true)
	_ = k.Set("egress.image", DefaultEgressImage())
	_ = k.Set("egress.subnet_pool", DefaultEgressPool)
	_ = k.Set("egress.block_private", true)
	_ = k.Set("tunnels.enabled", true)
	_ = k.Set("mail.enabled", true)
	_ = k.Set("mail.addr", DefaultMailAddr)
	_ = k.Set("mail.max_size_mb", DefaultMailSizeMB)
	_ = k.Set("search.engine", search.DefaultEngine)
	_ = k.Set("caddy.mode", CaddyAuto)
	_ = k.Set("maps.tiles", DefaultMapTiles)
	_ = k.Set("maps.glyphs", DefaultMapGlyphs)
	_ = k.Set("maps.cache_mb", DefaultMapCacheMB)
	_ = k.Set("reader.block_private", true)
	_ = k.Set("reader.render", true)
	_ = k.Set("voice.enabled", true)
	_ = k.Set("voice.mode", VoiceModeTalker)
	_ = k.Set("voice.max_minutes", DefaultVoiceMaxMin)
	_ = k.Set("voice.idle_minutes", DefaultVoiceIdleMin)
	_ = k.Set("voice.approve_by_voice", true)
	_ = k.Set("voice.webrtc.udp_port", DefaultVoiceUDPPort)
	_ = k.Set("voice.webrtc.tcp_port", DefaultVoiceUDPPort)
	// Prompt caching is on unless the operator turns it off: an agent loop
	// re-sends its whole prefix every turn.
	for _, id := range []string{llm.OpenRouter, llm.OpenAI, llm.Anthropic, llm.ChatGPT} {
		_ = k.Set("providers."+id+".cache", true)
	}
	_ = k.Set("memory.in_prompt", true)
	_ = k.Set("memory.collect", true)
	_ = k.Set("memory.infer", true)
	_ = k.Set("knowledge.enabled", true)
	_ = k.Set("knowledge.sync_interval", "15m")
	_ = k.Set("knowledge.ocr", true)
	_ = k.Set("changes.enabled", true)
	_ = k.Set("changes.max_file_mb", DefaultChangesFileMB)
	_ = k.Set("changes.keep_days", DefaultChangesKeepDays)
	_ = k.Set("artifacts.max_mb", DefaultArtifactsMB)
	_ = k.Set("filter.enabled", true)
	_ = k.Set("filter.max_chars", DefaultFilterMaxChars)
	_ = k.Set("context.window", DefaultContextWindow)
	_ = k.Set("context.compact_at", DefaultCompactAt)
	_ = k.Set("runs.max_duration", "120m")
	_ = k.Set("auth.password", true)
	_ = k.Set("oidc.auto_create", true)
}

// renameSearchEngine reads an engine id from before the Built-in Scraper
// (duckduckgo_scraper) as the engine that replaced it, so an old silo.yaml
// still loads and the admin picker shows what is in use.
func renameSearchEngine(k *koanf.Koanf) {
	if id := k.String("search.engine"); id != search.ID(id) {
		_ = k.Set("search.engine", search.ID(id))
	}
}

type yamlBytes []byte

func (y yamlBytes) ReadBytes() ([]byte, error) { return []byte(y), nil }

func (y yamlBytes) Read() (map[string]any, error) {
	return nil, fmt.Errorf("bytes only")
}

func Load() (*Store, error) {
	path, err := filepath.Abs(YAMLName)
	if err != nil {
		return nil, err
	}
	return LoadPath(path)
}

// LoadPath loads a Store from an explicit YAML path. Environment overrides
// still apply (SILO_*), matching Load.
func LoadPath(path string) (*Store, error) {
	s := &Store{path: path}
	if err := s.reload(); err != nil {
		return nil, err
	}
	return s, nil
}

// FromYAML builds a Store from in-memory YAML with no file access and no
// environment overrides. Tests use it to get a deterministic config that cannot
// be perturbed by a stray SILO_* variable in the shell. Patch and WriteYAML are
// unavailable on a store with no path and return an error.
func FromYAML(raw []byte) (*Store, error) {
	s := &Store{}
	y := koanf.New(".")
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := y.Load(yamlBytes(raw), yaml.Parser()); err != nil {
			return nil, fmt.Errorf("invalid yaml: %w", err)
		}
	}
	m := koanf.New(".")
	setDefaults(m)
	if err := m.Merge(y); err != nil {
		return nil, err
	}
	renameSearchEngine(m)
	var c Config
	if err := m.Unmarshal("", &c); err != nil {
		return nil, err
	}
	if c.DockerHost == "" {
		c.DockerHost = os.Getenv("DOCKER_HOST")
	}
	c.fillImages()
	s.yaml = y
	s.env = koanf.New(".")
	s.merged = m
	s.live = c
	return s, nil
}

func (s *Store) reload() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked()
}

func (s *Store) reloadLocked() error {
	y := koanf.New(".")
	_ = y.Load(file.Provider(s.path), yaml.Parser())
	e := koanf.New(".")
	if err := e.Load(env.Provider(".", env.Opt{Prefix: EnvPrefix, TransformFunc: envValue}), nil); err != nil {
		return err
	}
	// The machine's defaults (SILO_DEFAULT_*) sit between the built-in ones
	// and the file, so the operator's own choice replaces them.
	d := koanf.New(".")
	if err := d.Load(env.Provider(".", env.Opt{Prefix: MachinePrefix, TransformFunc: machineValue}), nil); err != nil {
		return err
	}
	m := koanf.New(".")
	setDefaults(m)
	if err := m.Merge(d); err != nil {
		return err
	}
	if err := m.Merge(y); err != nil {
		return err
	}
	if err := m.Merge(e); err != nil {
		return err
	}
	renameSearchEngine(m)
	var c Config
	if err := m.Unmarshal("", &c); err != nil {
		return err
	}
	if c.DockerHost == "" {
		c.DockerHost = os.Getenv("DOCKER_HOST")
	}
	c.fillImages()
	s.yaml = y
	s.env = e
	s.machine = d
	s.merged = m
	s.live = c
	return nil
}

func (s *Store) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

func (s *Store) Config() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.live
}

func (s *Store) Get(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key == "docker_host" {
		return s.live.DockerHost
	}
	return s.merged.String(key)
}

func (s *Store) Source(key string) Source {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sourceLocked(key)
}

func (s *Store) sourceLocked(key string) Source {
	if s.env != nil && s.env.Exists(key) {
		return SourceEnv
	}
	if s.yaml != nil && s.yaml.Exists(key) {
		return SourceYAML
	}
	if s.machine != nil && s.machine.Exists(key) {
		return SourceMachine
	}
	return SourceDefault
}

// envNameLocked is the variable a reader is pointed at for key: the one
// that gave its machine default while that is in force, else the one that
// would set it.
func (s *Store) envNameLocked(key string) string {
	if s.sourceLocked(key) == SourceMachine {
		return MachineEnvName(key)
	}
	return EnvName(key)
}

func (s *Store) YAML() ([]byte, error) {
	s.mu.RLock()
	path := s.path
	s.mu.RUnlock()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return []byte{}, nil
	}
	return b, err
}

func (s *Store) Fields() []Field {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Field, 0, len(fieldDefs)+8)
	for _, m := range fieldDefs {
		val := s.merged.String(m.Key)
		if m.Key == "docker_host" {
			val = s.live.DockerHost
		}
		out = append(out, Field{
			Key: m.Key, Value: val, Source: s.sourceLocked(m.Key),
			EnvName: s.envNameLocked(m.Key), Secret: m.Secret, Restart: m.Restart, Type: m.Type,
		})
	}
	addFamily := func(prefix, id string, defs []settingdef.Def) {
		for _, f := range defs {
			key := prefix + id + "." + f.Key
			out = append(out, Field{
				Key: key, Value: s.merged.String(key), Source: s.sourceLocked(key),
				EnvName: s.envNameLocked(key), Secret: f.Secret, Type: f.Type,
			})
		}
	}
	for _, d := range search.Descriptors() {
		addFamily("search.", d.ID, d.Settings)
	}
	for _, d := range llm.Descriptors() {
		addFamily("providers.", d.ID, d.Settings)
	}
	for _, d := range caddy.DNSProviders() {
		addFamily("caddy.dns.", d.ID, d.Settings)
	}
	return out
}

// StringList reads a YAML sequence setting (the model allowlists).
func (s *Store) StringList(key string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.merged == nil {
		return nil
	}
	return s.merged.Strings(key)
}

// SetModels writes the allowlist of text models and reloads.
func (s *Store) SetModels(models []string) error {
	return s.setList("models", models)
}

// SetDecisionModels writes the allowlist of decision models and reloads.
func (s *Store) SetDecisionModels(models []string) error {
	return s.setList("decision_models", models)
}

// SetKindModels writes the allowlist of one kind of model and reloads.
func (s *Store) SetKindModels(kind string, models []string) error {
	k, ok := llm.KindOf(kind)
	if !ok {
		return fmt.Errorf("unknown model kind %q", kind)
	}
	return s.setList(k.List, models)
}

// SetAutoenableConnectors writes autoenable_connectors, the identifiers of the
// library connectors every new Bot gets, and reloads.
func (s *Store) SetAutoenableConnectors(identifiers []string) error {
	return s.setList("autoenable_connectors", identifiers)
}

// setList replaces a top-level YAML sequence and reloads.
func (s *Store) setList(key string, values []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	node, err := parseOrEmpty(raw)
	if err != nil {
		return err
	}
	if err := setNodeList(node, key, values); err != nil {
		return err
	}
	out, err := encodeNode(node)
	if err != nil {
		return err
	}
	if err := validateYAML(out); err != nil {
		return err
	}
	if err := os.WriteFile(s.path, out, 0o600); err != nil {
		return err
	}
	return s.reloadLocked()
}

func (s *Store) WriteYAML(raw []byte) error {
	if err := validateYAML(raw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.WriteFile(s.path, raw, 0o600); err != nil {
		return err
	}
	return s.reloadLocked()
}

func (s *Store) Patch(fields map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(s.path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	node, err := parseOrEmpty(raw)
	if err != nil {
		return err
	}
	for k, v := range fields {
		// Emptied, a model or an image is no choice at all and its line
		// leaves the file; but where the machine gives the key a default,
		// that would bring the default back, so None is written as empty.
		if v == "" && (isModelRole(k) || isImageKey(k)) && !(s.machine != nil && s.machine.Exists(k)) {
			deleteNodeKey(node, k)
			continue
		}
		if err := setNodeKey(node, k, v); err != nil {
			return err
		}
	}
	out, err := encodeNode(node)
	if err != nil {
		return err
	}
	if err := validateYAML(out); err != nil {
		return err
	}
	if err := os.WriteFile(s.path, out, 0o600); err != nil {
		return err
	}
	return s.reloadLocked()
}

func (s *Store) Reload() error {
	return s.reload()
}

func validateYAML(raw []byte) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	k := koanf.New(".")
	if err := k.Load(yamlBytes(raw), yaml.Parser()); err != nil {
		return fmt.Errorf("invalid yaml: %w", err)
	}
	if e := strings.TrimSpace(k.String("search.engine")); e != "" && !search.Known(e) {
		return fmt.Errorf("unknown search engine %q", e)
	}
	if err := validateContent(k.String("content.host"), k.String("content.scheme"), k.String("public_url")); err != nil {
		return err
	}
	if m := strings.TrimSpace(k.String("caddy.mode")); m != "" && m != CaddyAuto && m != CaddyACME && m != CaddyInternal && m != CaddyOff {
		return fmt.Errorf("caddy.mode is auto, acme, internal or off, not %q", m)
	}
	if p := strings.TrimSpace(k.String("caddy.dns_provider")); p != "" {
		if _, ok := caddy.DNSProviderOf(p); !ok {
			return fmt.Errorf("unknown DNS provider %q", p)
		}
	}
	if _, err := ParseDNSServers(k.String("caddy.dns_resolvers")); err != nil {
		return fmt.Errorf("caddy.dns_resolvers: %w", err)
	}
	if err := validateArtifacts(k); err != nil {
		return err
	}
	if err := validateBotLimits(k); err != nil {
		return err
	}
	if err := validateChanges(k); err != nil {
		return err
	}
	if err := validateEgress(k); err != nil {
		return err
	}
	if err := validateAudit(k); err != nil {
		return err
	}
	if err := validateFilter(k); err != nil {
		return err
	}
	if err := validateMail(k); err != nil {
		return err
	}
	if err := validateSignIn(k); err != nil {
		return err
	}
	if err := validateOutbound(k); err != nil {
		return err
	}
	if err := validateReader(k); err != nil {
		return err
	}
	if cv := k.Get("connector_vars"); cv != nil {
		m, ok := cv.(map[string]any)
		if !ok {
			return fmt.Errorf("connector_vars must be a mapping")
		}
		for name, val := range m {
			if !ValidVarName(name) {
				return fmt.Errorf("invalid connector variable name %q", name)
			}
			if _, ok := val.(string); !ok {
				return fmt.Errorf("connector variable %q must be a string", name)
			}
		}
	}
	switch k.Get("autoenable_connectors").(type) {
	case nil, []any, []string:
	default:
		return fmt.Errorf("autoenable_connectors must be a list of connector identifiers")
	}
	for _, key := range k.Keys() {
		rest, ok := strings.CutPrefix(key, "providers.")
		if !ok {
			continue
		}
		id, sub, _ := strings.Cut(rest, ".")
		d, ok := llm.Lookup(id)
		if !ok {
			return fmt.Errorf("unknown model provider %q", id)
		}
		if sub == "" {
			continue
		}
		if !providerSettingKnown(d, sub) {
			return fmt.Errorf("unknown setting %q for provider %q", sub, id)
		}
	}
	for _, key := range k.Keys() {
		if strings.HasPrefix(key, "drives.providers.") && !driveSystemKey(key) {
			return fmt.Errorf("unknown drive setting %q", key)
		}
	}
	if err := validateModels(k); err != nil {
		return err
	}
	if m := strings.TrimSpace(k.String("voice.mode")); m != "" && m != VoiceModeTalker && m != VoiceModeDirect {
		return fmt.Errorf("voice.mode: %q is neither %s nor %s", m, VoiceModeTalker, VoiceModeDirect)
	}
	return nil
}

// textRoles are the settings that name a text model: one that writes.
var textRoles = []string{"model", "model_title", "model_subagent", "model_memory", "model_voice"}

// isModelRole says whether key is a setting that picks a model for a job.
// Emptied in Admin, such a setting is no choice at all: its line leaves
// silo.yaml, so one with a built-in default (model, embedding_model) takes
// it again instead of naming an empty model.
func isModelRole(key string) bool {
	if _, ok := kindRoles[key]; ok {
		return true
	}
	switch key {
	case "model_decision", "model_approval", "model_filter":
		return true
	}
	return slices.Contains(textRoles, key)
}

// kindRoles are the settings that name a model of one other kind. A role's
// model counts as allowed (Config.KindModels), so it is checked for its kind
// here and not against the list.
var kindRoles = map[string]string{
	"transcribe_model":       llm.KindTranscription,
	"voice.transcribe_model": llm.KindTranscription,
	"voice.speech_model":     llm.KindSpeech,
	"embedding_model":        llm.KindEmbedding,
	"model_image":            llm.KindImage,
}

// kindNames word a kind in a refusal.
var kindNames = map[string]string{
	llm.KindText:          "a text model",
	llm.KindDecision:      "a decision model",
	llm.KindTranscription: "a transcription model",
	llm.KindSpeech:        "a speech model",
	llm.KindEmbedding:     "an embedding model",
	llm.KindImage:         "an image model",
}

// validateModels checks the allowlists and the roles that pick from them. A
// model is of one kind: its provider must serve that kind, and it is on one
// list only. The auto-approval model and the filter may be text or decision.
func validateModels(k *koanf.Koanf) error {
	listed := map[string]string{}
	for _, kind := range llm.Kinds {
		for _, m := range k.Strings(kind.List) {
			m = strings.TrimSpace(m)
			provider, model, err := llm.Parse(m)
			if err != nil {
				return fmt.Errorf("invalid model %q: %w", m, err)
			}
			if _, fast := llm.SplitFast(model); fast && kind.ID != llm.KindText {
				return fmt.Errorf("%s: %q: only text models have a fast mode", kind.List, m)
			}
			if d, _ := llm.Lookup(provider); !d.Serves(kind.ID) {
				if len(d.Kinds) == 1 {
					only, _ := llm.KindOf(d.Kinds[0])
					return fmt.Errorf("%s: %q: %s has %s models only; allow it under %s", kind.List, m, d.Name, only.ID, only.List)
				}
				return fmt.Errorf("%s: %q: %s has no %s models", kind.List, m, d.Name, kind.ID)
			}
			if other, dup := listed[m]; dup {
				return fmt.Errorf("model %q is in both %s and %s", m, other, kind.List)
			}
			listed[m] = kind.List
		}
	}
	list := func(kind string) []string {
		kd, _ := llm.KindOf(kind)
		return k.Strings(kd.List)
	}
	role := func(key string) (string, error) {
		v := strings.TrimSpace(k.String(key))
		if v == "" || (key == "transcribe_model" && strings.EqualFold(v, TranscribeOff)) {
			return "", nil
		}
		if _, _, err := llm.Parse(v); err != nil {
			return "", fmt.Errorf("%s: %w", key, err)
		}
		return v, nil
	}
	for _, key := range textRoles {
		v, err := role(key)
		if err != nil {
			return err
		}
		if v == "" {
			continue
		}
		if kind := modelKind(v, list); kind != llm.KindText {
			if kind == llm.KindDecision {
				return fmt.Errorf("%s: %q is a decision model; it answers typed questions and writes no text", key, v)
			}
			return fmt.Errorf("%s: %q is %s, not a text model", key, v, kindNames[kind])
		}
	}
	for key, want := range kindRoles {
		v, err := role(key)
		if err != nil {
			return err
		}
		if v == "" {
			continue
		}
		provider, _, _ := llm.Split(v)
		if d, _ := llm.Lookup(provider); !d.Serves(want) {
			return fmt.Errorf("%s: %s has no %s models", key, d.Name, want)
		}
		if other, ok := listed[v]; ok && other != func() string { kd, _ := llm.KindOf(want); return kd.List }() {
			return fmt.Errorf("%s: %q is on %s, so it is not %s", key, v, other, kindNames[want])
		}
	}
	for _, key := range []string{"model_approval", "model_filter"} {
		if _, err := role(key); err != nil {
			return err
		}
	}
	// A default that is merely no longer allowed is not an error: it falls
	// back (Config.DecisionModel), so a model can still be taken off the list.
	v, err := role("model_decision")
	if err != nil {
		return err
	}
	if provider, _, ok := llm.Split(v); ok {
		if d, _ := llm.Lookup(provider); llm.Allowed(v, k.Strings("models")) || !d.Serves(llm.KindDecision) {
			return fmt.Errorf("model_decision: %q is a text model, not a decision model", v)
		}
	}
	return nil
}

func providerSettingKnown(d llm.Descriptor, key string) bool {
	for _, s := range d.Settings {
		if s.Key == key {
			return true
		}
	}
	return false
}

// AllowedModels returns the operator's model allowlist.
func (s *Store) AllowedModels() []string {
	return s.StringList("models")
}
