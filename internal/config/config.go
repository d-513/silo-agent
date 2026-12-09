package config

import (
	"net"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/knadh/koanf/v2"

	"silo.agent/internal/caddy"
	"silo.agent/internal/llm"
	"silo.agent/internal/search"
	"silo.agent/internal/version"
)

const YAMLName = "silo.yaml"

type Source string

const (
	SourceDefault Source = "default"
	SourceYAML    Source = "yaml"
	SourceEnv     Source = "env"
	// SourceMachine is a default the machine gives in a SILO_DEFAULT_*
	// variable: it stands in for the built-in default, and silo.yaml (so
	// Admin) still changes it. SiloOS names the embedder it runs this way.
	SourceMachine Source = "machine"
)

// EnvPrefix heads a variable that sets a key and wins over silo.yaml;
// MachinePrefix one that only gives the key's default on this machine.
const (
	EnvPrefix     = "SILO_"
	MachinePrefix = "SILO_DEFAULT_"
)

type Bootstrap struct {
	Email    string `koanf:"email"`
	Password string `koanf:"password"`
}

// Provider is the operator configuration for one model provider. Keys mirror
// llm.SettingDef.Key under providers.<id>.
type Provider struct {
	APIKey    string `koanf:"api_key"`
	BaseURL   string `koanf:"base_url"`
	Cache     bool   `koanf:"cache"`
	CacheTTL  string `koanf:"cache_ttl"`
	MaxTokens int    `koanf:"max_tokens"`
	// Ignore is OpenRouter's upstream skip list; nil means the engine default.
	Ignore *string `koanf:"ignore"`
	// Binary, Dir and OAuthToken are the Claude provider's: the Claude Code
	// program, where it keeps its sign-in and sessions, and a long-lived token
	// used instead of the sign-in. Dir is also where the ChatGPT plan keeps
	// its sign-in.
	Binary     string `koanf:"binary"`
	Dir        string `koanf:"dir"`
	OAuthToken string `koanf:"oauth_token"`
	// Realtime is a self-hosted (local) server's live transcription dialect.
	Realtime string `koanf:"realtime"`
}

// Settings renders a provider's config as the generic map the engine reads.
func (p Provider) Settings() llm.Settings {
	out := llm.Settings{}
	if p.APIKey != "" {
		out["api_key"] = p.APIKey
	}
	if p.BaseURL != "" {
		out["base_url"] = p.BaseURL
	}
	if p.CacheTTL != "" {
		out["cache_ttl"] = p.CacheTTL
	}
	if p.MaxTokens > 0 {
		out["max_tokens"] = strconv.Itoa(p.MaxTokens)
	}
	if p.Ignore != nil {
		out["ignore"] = *p.Ignore
	}
	if p.Binary != "" {
		out["binary"] = p.Binary
	}
	if p.Dir != "" {
		out["dir"] = p.Dir
	}
	if p.OAuthToken != "" {
		out["oauth_token"] = p.OAuthToken
	}
	if p.Realtime != "" {
		out["realtime"] = p.Realtime
	}
	out["cache"] = "false"
	if p.Cache {
		out["cache"] = "true"
	}
	return out
}

// Tools configures how the Bot's built-in tools are offered.
type Tools struct {
	// ExposeCompletion names built-in tools that are also offered to the
	// model as chat tools. Most ship reachable from Python only
	// (silo_runtime), which keeps the request small; a model that handles
	// that badly can get some, or "all", back.
	ExposeCompletion []string `koanf:"expose_completion"`
}

// Memory configures long-term (pgvector) memories.
type Memory struct {
	// InPrompt puts memories in the system prompt: every memory
	// while they are few, a summary written in the background once they are
	// many. Nothing is embedded when a message arrives; `recall` searches.
	InPrompt bool `koanf:"in_prompt"`
	// Collect runs the memory collector over chats that went idle with new
	// messages. The manual composer button works either way.
	Collect bool `koanf:"collect"`
	// Infer lets memory keep what nobody said: preferences read off how the
	// human corrects and chooses, and lessons from what failed and then
	// worked. Such a memory waits, out of the prompt, until it is seen a
	// second time. Off, only what the human said is kept.
	Infer bool `koanf:"infer"`
}

// Knowledge configures the folder index behind `search_docs` (RAG).
type Knowledge struct {
	// Enabled turns on the background sweep, adding folders, and the
	// search_docs tool. Already-indexed chunks stay in Postgres either way.
	Enabled bool `koanf:"enabled"`
	// SyncInterval is how often a folder is re-checked for changes (a Go
	// duration such as 15m or 1h). Drive folders are checked four times less
	// often: every look is a network round trip.
	SyncInterval string `koanf:"sync_interval"`
	// OCR reads scanned PDF pages and image files with tesseract. Off, they are
	// listed as not indexed. A folder of photos makes this slow: turn it off.
	OCR bool `koanf:"ocr"`
}

// DefaultKnowledgeInterval is the folder re-check cadence when unset or
// unparsable; KnowledgeMinInterval is the floor.
const (
	DefaultKnowledgeInterval = 15 * time.Minute
	KnowledgeMinInterval     = time.Minute
)

// Interval returns the re-check cadence for a local folder.
func (k Knowledge) Interval() time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(k.SyncInterval))
	if err != nil || d <= 0 {
		return DefaultKnowledgeInterval
	}
	return max(d, KnowledgeMinInterval)
}

// Context configures the model context window and automatic compaction.
type Context struct {
	// Window is the fallback context size in tokens when the provider cannot
	// report one (OpenRouter does, via /models).
	Window int `koanf:"window"`
	// Windows are per-model overrides; they win over the provider's own
	// report. A list, not a map: model ids contain dots, koanf's delimiter.
	Windows []ModelWindow `koanf:"windows"`
	// CompactAt is the fraction of the window that triggers compaction.
	CompactAt float64 `koanf:"compact_at"`
}

// DefaultContextWindow and DefaultCompactAt are the context fallbacks.
const (
	DefaultContextWindow = 128000
	DefaultCompactAt     = 0.8
)

// ModelWindow is one per-model context window override.
type ModelWindow struct {
	Model  string `koanf:"model"`
	Window int    `koanf:"window"`
}

// WindowFor returns the operator override for modelID, or 0. A model in
// fast mode takes its own entry, else its base model's.
func (c Context) WindowFor(modelID string) int {
	for _, id := range fastAndBase(modelID) {
		for _, w := range c.Windows {
			if strings.TrimSpace(w.Model) == id && w.Window > 0 {
				return w.Window
			}
		}
	}
	return 0
}

// fastAndBase is a model id, then its base model's when it is a fast one.
func fastAndBase(modelID string) []string {
	modelID = strings.TrimSpace(modelID)
	if base, fast := llm.SplitFast(modelID); fast {
		return []string{modelID, base}
	}
	return []string{modelID}
}

// Thinking configures the composer's thinking-level picker.
type Thinking struct {
	// Levels are per-model overrides of the levels a model accepts; they win
	// over the provider's own report (OpenRouter /models, the Anthropic Models
	// API, OpenAI model families). An empty list hides the picker for that
	// model. A list, not a map: model ids contain dots, koanf's delimiter.
	Levels []ModelThinking `koanf:"levels"`
}

// ModelThinking is one per-model thinking-level override.
type ModelThinking struct {
	Model  string   `koanf:"model"`
	Levels []string `koanf:"levels"`
}

// LevelsFor returns the operator override for modelID and whether one is set.
// A model in fast mode takes its own entry, else its base model's.
func (t Thinking) LevelsFor(modelID string) ([]string, bool) {
	for _, id := range fastAndBase(modelID) {
		for _, m := range t.Levels {
			if strings.TrimSpace(m.Model) == id {
				return m.Levels, true
			}
		}
	}
	return nil, false
}

// Threshold returns the valid compaction fraction.
func (c Context) Threshold() float64 {
	if c.CompactAt <= 0.1 || c.CompactAt > 0.98 {
		return DefaultCompactAt
	}
	return c.CompactAt
}

// FallbackWindow returns the valid fallback window.
func (c Context) FallbackWindow() int {
	if c.Window < 1000 {
		return DefaultContextWindow
	}
	return c.Window
}

type Search struct {
	Engine string `koanf:"engine"`
}

// Runs configures the agent loop's per-run limits.
type Runs struct {
	// MaxDuration caps one run (a Go duration such as 120m or 2h). -1 (or any
	// negative value) means no cap. A lead that sleeps while its subagents work
	// counts its sleep toward the cap.
	MaxDuration string `koanf:"max_duration"`
}

// DefaultRunMaxDuration is the run cap when unset or unparsable.
const DefaultRunMaxDuration = 120 * time.Minute

// Timeout returns the run cap; 0 means unlimited.
func (r Runs) Timeout() time.Duration {
	s := strings.TrimSpace(r.MaxDuration)
	if s == "" {
		return DefaultRunMaxDuration
	}
	if strings.HasPrefix(s, "-") {
		return 0
	}
	if n, err := strconv.Atoi(s); err == nil {
		// A bare number is minutes.
		if n <= 0 {
			return DefaultRunMaxDuration
		}
		return time.Duration(n) * time.Minute
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return DefaultRunMaxDuration
	}
	return d
}

// No model is built in. Every model Silo calls is one the operator chose:
// a kind's allowlist and its roles start empty, and a job with no model says
// so instead of calling a provider nobody set up.

// The images a default config runs are this build's own (version.Image): a
// dev build's are the local ones `make images` tags, a prod build's are in
// the registry it was released to, at its own tag. An operator who names one
// in silo.yaml pins it across upgrades.

// DefaultBotImage is a Bot's machine.
func DefaultBotImage() string { return version.Image("silo-bot") }

// DefaultMCPStdioImage runs a STDIO connector's sidecar.
func DefaultMCPStdioImage() string { return version.Image("silo-mcp-stdio") }

// TranscribeOff, as transcribe_model, turns speech-to-text off; so does
// leaving it unset. (embedding_model's vectors must be llm.EmbedDims wide:
// text-embedding-3 honours the dimensions parameter.)
const TranscribeOff = "off"

// DefaultDatabaseURL is the dev Postgres from dev/compose.yml.
const DefaultDatabaseURL = "postgres://silo:silo@localhost:5433/silo?sslmode=disable"

type Config struct {
	HTTPAddr    string `koanf:"http_addr"`
	PublicURL   string `koanf:"public_url"`
	DataDir     string `koanf:"data_dir"`
	DatabaseURL string `koanf:"database_url"`
	DockerHost  string `koanf:"docker_host"`
	CPURL       string `koanf:"cp_url"`
	// WorkerAddr is a second listener that serves only what a Bot's machine
	// and a STDIO sidecar call (the worker and bridge APIs), and is where the
	// network filter's gateway forwards them: a box behind the filter then
	// reaches none of the console. Empty: no such listener, and the gateway
	// forwards to cp_url's own port, console and all.
	WorkerAddr string `koanf:"worker_addr"`
	// CPNetwork is the engine network the control plane itself is on, when
	// it runs as a container there: what dials the control plane directly
	// (the network filter's gateway, drive sidecars, and a box or STDIO
	// sidecar while the filter is off) joins it and finds the control plane
	// by cp_url's name. Empty: they reach it through the host
	// (host.containers.internal).
	CPNetwork     string `koanf:"cp_network"`
	BotImage      string `koanf:"bot_image"`
	MCPStdioImage string `koanf:"mcp_stdio_image"`
	Model         string `koanf:"model"`
	ModelTitle    string `koanf:"model_title"`
	ModelApproval string `koanf:"model_approval"`
	// ModelFilter judges tool results for output rules set to Check; empty
	// means the auto-approval model.
	ModelFilter string `koanf:"model_filter"`
	// ModelSubagent is the default model of subagents a lead starts; empty
	// means the lead's own model. spawn_agent may still name another.
	ModelSubagent string `koanf:"model_subagent"`
	// ModelMemory is the memory collector's model; empty means the title model.
	ModelMemory string `koanf:"model_memory"`
	// ModelDecision is the default decision model: what the Bot's decide tool
	// uses when it names none. Empty means the first of DecisionModels.
	ModelDecision string    `koanf:"model_decision"`
	EmbedModel    string    `koanf:"embedding_model"`
	Transcribe    string    `koanf:"transcribe_model"`
	Memory        Memory    `koanf:"memory"`
	Knowledge     Knowledge `koanf:"knowledge"`
	Changes       Changes   `koanf:"changes"`
	Filter        Filter    `koanf:"filter"`
	Context       Context   `koanf:"context"`
	Thinking      Thinking  `koanf:"thinking"`
	Runs          Runs      `koanf:"runs"`
	// Models is the allowlist of text models: the ones a chat, a Bot and the
	// text roles above may use.
	Models []string `koanf:"models"`
	// DecisionModels is the allowlist of decision models. They answer typed
	// questions with probabilities and write no text, so they are never a
	// chat model; an id is in one list or the other.
	DecisionModels []string `koanf:"decision_models"`
	// TranscriptionModels, SpeechModels and EmbeddingModels are the
	// allowlists of the other kinds (llm.Kinds). The model a role names is
	// allowed whether or not it is listed (KindModels).
	TranscriptionModels []string `koanf:"transcription_models"`
	SpeechModels        []string `koanf:"speech_models"`
	EmbeddingModels     []string `koanf:"embedding_models"`
	// ImageModels is the allowlist of image models, and ModelImage the one
	// the Bot's generate_image uses when it names none. With no default there
	// is no image generation.
	ImageModels []string `koanf:"image_models"`
	ModelImage  string   `koanf:"model_image"`
	// ModelVoice is the talker of a voice call: a fast text model that holds
	// the conversation and hands real work to the Bot. Empty means the Bot
	// answers every turn itself (direct mode).
	ModelVoice string              `koanf:"model_voice"`
	Voice      Voice               `koanf:"voice"`
	Debug      bool                `koanf:"debug"`
	Bootstrap  Bootstrap           `koanf:"bootstrap"`
	Auth       Auth                `koanf:"auth"`
	OIDC       OIDC                `koanf:"oidc"`
	Providers  map[string]Provider `koanf:"providers"`
	Search     Search              `koanf:"search"`
	Drives     Drives              `koanf:"drives"`
	Egress     Egress              `koanf:"egress"`
	Tunnels    Tunnels             `koanf:"tunnels"`
	Content    Content             `koanf:"content"`
	Artifacts  Artifacts           `koanf:"artifacts"`
	Mail       Mail                `koanf:"mail"`
	Outbound   Outbound            `koanf:"outbound"`
	// Maps configures the basemap of map widgets.
	Maps Maps `koanf:"maps"`
	// Reader configures the page reader (web_read).
	Reader Reader `koanf:"reader"`
	Tools  Tools  `koanf:"tools"`
	// BotLimits caps each Bot's box (memory, processes).
	BotLimits BotLimits `koanf:"bot_limits"`
	// Images says when container images are pulled.
	Images Images `koanf:"images"`
	// AutoenableConnectors names library connectors (by identifier) that every
	// new Bot gets, on top of the ones flagged in the library itself.
	AutoenableConnectors []string `koanf:"autoenable_connectors"`
	// Rules is the operator's layer of the rules engine.
	Rules Rules `koanf:"rules"`
	// Onboarding is the interview a new Bot can open with.
	Onboarding Onboarding `koanf:"onboarding"`
	// Audit is how long the audit timeline and the traffic summaries are kept.
	Audit Audit `koanf:"audit"`
	// Spaces configures Workspaces.
	Spaces Spaces `koanf:"spaces"`
	// Caddy is the HTTPS proxy in front of the control plane, when the
	// control plane configures it (internal/caddy).
	Caddy Caddy `koanf:"caddy"`
	// SiloOS is the host daemon of a SiloOS machine (internal/siloosd).
	SiloOS SiloOS `koanf:"siloos"`
}

// Voice configures talking to a Bot: Read aloud and calls.
type Voice struct {
	// Enabled is the operator's switch; off hides Talk and Read aloud.
	Enabled bool `koanf:"enabled"`
	// Mode is talker (a fast model in front, the Bot behind) or direct (the
	// Bot answers every turn). Talker needs model_voice.
	Mode string `koanf:"mode"`
	// SpeechModel is the default text-to-speech model; a Bot may pick another
	// allowed one.
	SpeechModel string `koanf:"speech_model"`
	// TranscribeModel hears a call's turns; empty is transcribe_model.
	// A model that transcribes live is used live (llm.SpeechCaps).
	TranscribeModel string `koanf:"transcribe_model"`
	// MaxMinutes ends a call; IdleMinutes ends one nobody speaks in.
	MaxMinutes  int `koanf:"max_minutes"`
	IdleMinutes int `koanf:"idle_minutes"`
	// ApproveByVoice lets a spoken yes answer an approval with Allow once.
	ApproveByVoice bool `koanf:"approve_by_voice"`
	// OpusLibrary is the path of libopus when the loader cannot find it.
	OpusLibrary string      `koanf:"opus_library"`
	WebRTC      VoiceWebRTC `koanf:"webrtc"`
}

// VoiceWebRTC is how a call's audio reaches the control plane.
type VoiceWebRTC struct {
	// UDPPort carries every call's audio; TCPPort is the route for networks
	// that block UDP. 0 picks one per call (fine on one machine only).
	UDPPort int `koanf:"udp_port"`
	TCPPort int `koanf:"tcp_port"`
	// PublicIPs are the control plane's own addresses when it is behind NAT.
	PublicIPs []string `koanf:"public_ips"`
	// ICEServers are STUN/TURN URLs offered to the browser.
	ICEServers []string `koanf:"ice_servers"`
}

// The voice defaults.
const (
	VoiceModeTalker     = "talker"
	VoiceModeDirect     = "direct"
	DefaultVoiceMaxMin  = 30
	DefaultVoiceIdleMin = 3
	DefaultVoiceUDPPort = 3479
)

// VoiceMode is talker only while a talker model is set.
func (c Config) VoiceMode() string {
	if strings.TrimSpace(c.ModelVoice) == "" || strings.EqualFold(strings.TrimSpace(c.Voice.Mode), VoiceModeDirect) {
		return VoiceModeDirect
	}
	return VoiceModeTalker
}

// CallTranscribeModel is the model that hears a call: voice.transcribe_model,
// else the dictation model; "" when speech-to-text is off.
func (c Config) CallTranscribeModel() string {
	if m := strings.TrimSpace(c.Voice.TranscribeModel); m != "" && !strings.EqualFold(m, TranscribeOff) {
		return m
	}
	return c.TranscribeModel()
}

// SpeechModel is the default speech model, or "" when voice is off.
func (c Config) SpeechModel() string {
	if !c.Voice.Enabled {
		return ""
	}
	return strings.TrimSpace(c.Voice.SpeechModel)
}

// KindModels is the allowlist of a kind: the listed models, plus the model a
// role of that kind names when it is not listed (so a silo.yaml from before
// the lists keeps working).
func (c Config) KindModels(kind string) []string {
	var list, roles []string
	switch kind {
	case llm.KindText:
		return c.Models
	case llm.KindDecision:
		return c.DecisionModels
	case llm.KindTranscription:
		list, roles = c.TranscriptionModels, []string{c.TranscribeModel(), strings.TrimSpace(c.Voice.TranscribeModel)}
	case llm.KindSpeech:
		list, roles = c.SpeechModels, []string{strings.TrimSpace(c.Voice.SpeechModel)}
	case llm.KindEmbedding:
		list, roles = c.EmbeddingModels, []string{strings.TrimSpace(c.EmbedModel)}
	case llm.KindImage:
		list, roles = c.ImageModels, []string{c.ImageModel()}
	}
	out := append([]string(nil), list...)
	for _, r := range roles {
		if r != "" && !llm.Allowed(r, out) {
			out = append(out, r)
		}
	}
	return out
}

// Spaces configures Workspaces.
type Spaces struct {
	// InviteSignup lets a Workspace's invite link make an account for someone
	// who has none. Off, only the instance admin brings in new people.
	InviteSignup bool `koanf:"invite_signup"`
}

// Audit configures retention. Both tables are swept by a background tick, so a
// change needs no restart.
type Audit struct {
	// DetailDays is how long an audit line is kept, in days.
	DetailDays int `koanf:"detail_days"`
	// TrafficDays is how long the per-minute traffic summaries are kept, in
	// days.
	TrafficDays int `koanf:"traffic_days"`
}

// Rules holds the operator's policy text, read before a Bot's own by the
// auto-approval gate and the output filter. The operator's rule rows
// themselves live in the database (an admin edits them on Admin → Settings →
// Rules), so a change needs no restart.
type Rules struct {
	// ApprovalPolicy is read before the Bot's own auto-approval policy.
	ApprovalPolicy string `koanf:"approval_policy"`
	// OutputPolicy is read before the Bot's own output policy.
	OutputPolicy string `koanf:"output_policy"`
}

// Onboarding holds the operator's own interview prompt.
type Onboarding struct {
	// Prompt replaces the built-in interview (prompts/ONBOARDING.md) when set.
	Prompt string `koanf:"prompt"`
}

// DefaultDriveImage is the rclone sidecar that mounts a Bot's drives.
func DefaultDriveImage() string { return version.Image("silo-drive") }

// Drives configures rclone-backed drives.
type Drives struct {
	Image string `koanf:"image"`
	// MountRoot is where sidecar mounts live, as a path the container engine
	// sees (inside the VM on podman machine). It must be able to carry mount
	// propagation; the CP makes it a shared mount before use.
	MountRoot string `koanf:"mount_root"`
	// CacheMaxSize caps each drive's rclone VFS cache, e.g. "10G".
	CacheMaxSize string `koanf:"cache_max_size"`
	// Providers holds each template's system values (OAuth client ids and
	// secrets), keyed by template then var: drives.providers.gdrive.client_id.
	Providers map[string]map[string]string `koanf:"providers"`
}

// DriveMountRoot resolves drives.mount_root. On macOS the engine runs in a VM
// whose view of data_dir is a virtiofs share, which cannot propagate mounts,
// so the default is a VM-local directory there.
func (c Config) DriveMountRoot() string {
	if r := strings.TrimSpace(c.Drives.MountRoot); r != "" {
		return r
	}
	if runtime.GOOS == "darwin" {
		return "/var/tmp/silo-drives"
	}
	dir := c.DataDir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Join(dir, "drives-mnt")
}

// DriveImage is drives.image or the default.
func (c Config) DriveImage() string {
	if i := strings.TrimSpace(c.Drives.Image); i != "" {
		return i
	}
	return DefaultDriveImage()
}

// ProviderSettings returns the engine settings for a provider id.
func (c Config) ProviderSettings(id string) llm.Settings {
	out := llm.Settings{}
	if p, ok := c.Providers[id]; ok {
		out = p.Settings()
	}
	// Claude Code keeps its sign-in and sessions, and the ChatGPT plan its
	// sign-in, beside the rest of Silo's data unless the operator names
	// another place.
	if (id == llm.Claude || id == llm.ChatGPT) && out.Get("dir") == "" {
		out["dir"] = filepath.Join(c.DataDir, id)
	}
	return out
}

// TitleModel returns the configured title model, falling back to the main
// default model.
func (c Config) TitleModel() string {
	if m := strings.TrimSpace(c.ModelTitle); m != "" {
		return m
	}
	return strings.TrimSpace(c.Model)
}

// TranscribeModel returns the speech-to-text model id, or "" when voice is
// off.
func (c Config) TranscribeModel() string {
	m := strings.TrimSpace(c.Transcribe)
	if strings.EqualFold(m, TranscribeOff) {
		return ""
	}
	return m
}

// ApprovalModel returns the model used to decide auto-approval rules, falling
// back to the title model and then the main default model. It may be of
// either kind (ModelKind): a decision model answers a typed verdict, a text
// model is asked for one word.
func (c Config) ApprovalModel() string {
	if m := strings.TrimSpace(c.ModelApproval); m != "" {
		return m
	}
	return c.TitleModel()
}

// DecisionModel returns the default decision model: model_decision while it
// is still allowed, else "" (none chosen, or taken off the list: there is
// nothing to decide with).
func (c Config) DecisionModel() string {
	if m := strings.TrimSpace(c.ModelDecision); m != "" && llm.Allowed(m, c.DecisionModels) {
		return m
	}
	return ""
}

// ImageModel is the default image model, or "" when the operator picked none:
// the Bot then has no generate_image.
func (c Config) ImageModel() string { return strings.TrimSpace(c.ModelImage) }

// ModelKind is the kind of a provider/model id: a decision model when the
// operator allowed it as one, or when its provider has no other kind.
func (c Config) ModelKind(modelID string) string {
	return modelKind(modelID, func(kind string) []string { return c.KindModels(kind) })
}

// modelKind is the kind whose list holds modelID, else its provider's only
// kind when it has no text models, else text.
func modelKind(modelID string, list func(kind string) []string) string {
	for _, k := range llm.Kinds {
		if k.ID != llm.KindText && llm.Allowed(modelID, list(k.ID)) {
			return k.ID
		}
	}
	if provider, _, ok := llm.Split(modelID); ok {
		if d, known := llm.Lookup(provider); known && !d.Serves(llm.KindText) && len(d.Kinds) > 0 {
			return d.Kinds[0]
		}
	}
	return llm.KindText
}

// MemoryModel returns the model the memory collector reads chats with,
// falling back to the title model.
func (c Config) MemoryModel() string {
	if m := strings.TrimSpace(c.ModelMemory); m != "" {
		return m
	}
	return c.TitleModel()
}

type fieldMeta struct {
	Key     string
	Secret  bool
	Restart bool
	Type    string
}

var fieldDefs = []fieldMeta{
	{Key: "model"},
	{Key: "model_title"},
	{Key: "model_approval"},
	{Key: "model_filter"},
	{Key: "model_subagent"},
	{Key: "model_memory"},
	{Key: "model_decision"},
	{Key: "embedding_model"},
	{Key: "model_image"},
	{Key: "transcribe_model"},
	{Key: "model_voice"},
	{Key: "voice.enabled", Type: "bool"},
	{Key: "voice.speech_model"},
	{Key: "voice.transcribe_model"},
	{Key: "voice.max_minutes"},
	{Key: "voice.idle_minutes"},
	{Key: "voice.opus_library"},
	{Key: "voice.webrtc.udp_port", Restart: true},
	{Key: "voice.webrtc.tcp_port", Restart: true},
	{Key: "voice.webrtc.public_ips", Restart: true},
	{Key: "voice.webrtc.ice_servers"},
	{Key: "memory.in_prompt", Type: "bool"},
	{Key: "memory.collect", Type: "bool"},
	{Key: "memory.infer", Type: "bool"},
	{Key: "knowledge.enabled", Type: "bool"},
	{Key: "knowledge.sync_interval"},
	{Key: "knowledge.ocr", Type: "bool"},
	{Key: "changes.enabled", Type: "bool"},
	{Key: "changes.max_file_mb"},
	{Key: "changes.keep_days"},
	{Key: "artifacts.max_mb"},
	{Key: "filter.enabled", Type: "bool"},
	{Key: "filter.max_chars"},
	{Key: "rules.approval_policy", Type: "text"},
	{Key: "rules.output_policy", Type: "text"},
	{Key: "audit.detail_days"},
	{Key: "audit.traffic_days"},
	{Key: "context.window"},
	{Key: "context.compact_at"},
	{Key: "runs.max_duration"},
	{Key: "debug", Type: "bool"},
	{Key: "search.engine"},
	{Key: "reader.render", Type: "bool"},
	{Key: "reader.block_private", Type: "bool"},
	{Key: "reader.allow"},
	{Key: "reader.github_token", Secret: true},
	{Key: "http_addr", Restart: true},
	{Key: "public_url"},
	{Key: "cp_url"},
	{Key: "worker_addr", Restart: true},
	{Key: "cp_network"},
	{Key: "data_dir", Restart: true},
	{Key: "database_url", Secret: true, Restart: true},
	{Key: "docker_host", Restart: true},
	{Key: "bot_image"},
	{Key: "bot_limits.memory_mb"},
	{Key: "bot_limits.pids"},
	{Key: "mcp_stdio_image"},
	{Key: "images.pull"},
	{Key: "drives.image"},
	{Key: "drives.mount_root"},
	{Key: "drives.cache_max_size"},
	{Key: "egress.enabled", Type: "bool"},
	{Key: "egress.image"},
	{Key: "egress.subnet_pool"},
	{Key: "egress.block"},
	{Key: "egress.trust"},
	{Key: "egress.pass"},
	{Key: "egress.feeds"},
	{Key: "egress.dns"},
	{Key: "egress.block_private", Type: "bool"},
	{Key: "egress.allow"},
	{Key: "caddy.admin"},
	{Key: "caddy.upstream"},
	{Key: "caddy.mode"},
	{Key: "caddy.email"},
	{Key: "caddy.dns_provider"},
	{Key: "caddy.dns_resolvers"},
	{Key: "content.host"},
	{Key: "content.scheme"},
	{Key: "tunnels.enabled", Type: "bool"},
	{Key: "mail.enabled", Type: "bool"},
	{Key: "mail.domain"},
	{Key: "mail.addr"},
	{Key: "mail.max_size_mb"},
	{Key: "mail.tls_cert"},
	{Key: "mail.tls_key"},
	{Key: "maps.tiles"},
	{Key: "maps.glyphs"},
	{Key: "maps.cache_mb"},
	{Key: "outbound.block_private", Type: "bool"},
	{Key: "outbound.allow"},
	{Key: "auth.password", Type: "bool"},
	{Key: "auth.trusted_proxies"},
	{Key: "auth.host_cookie", Type: "bool"},
	{Key: "oidc.issuer"},
	{Key: "oidc.client_id"},
	{Key: "oidc.client_secret", Secret: true},
	{Key: "oidc.scopes"},
	{Key: "oidc.label"},
	{Key: "oidc.auto_create", Type: "bool"},
	{Key: "oidc.trust_email", Type: "bool"},
	{Key: "oidc.allowed_domains"},
	{Key: "oidc.groups_claim"},
	{Key: "oidc.admin_group"},
	{Key: "bootstrap.email", Restart: true},
	{Key: "bootstrap.password", Secret: true, Restart: true},
}

// Caddy is a Caddy server the control plane configures through its admin
// API (internal/caddy): HTTPS for public_url's name and the content host.
type Caddy struct {
	// Admin is Caddy's admin API: unix//path/to/admin.sock or
	// http://host:port. Empty leaves Caddy (if any) to the operator.
	Admin string `koanf:"admin"`
	// Upstream is the control plane's address as that Caddy reaches it
	// (host:port). Empty: http_addr's port on 127.0.0.1, a Caddy on the
	// same host.
	Upstream string `koanf:"upstream"`
	// Mode is where certificates come from: auto (Let's Encrypt for a public
	// domain, else Caddy's own authority), acme (Let's Encrypt), internal
	// (Caddy's own authority, which browsers warn about until its root is
	// trusted) or off (Caddy serves nothing).
	Mode string `koanf:"mode"`
	// Email is the Let's Encrypt account's address (expiry notices).
	Email string `koanf:"email"`
	// DNSProvider, set, answers Let's Encrypt through that DNS host instead
	// of on port 80 (caddy.DNSProviders); its settings are DNS[provider].
	DNSProvider string                       `koanf:"dns_provider"`
	DNS         map[string]map[string]string `koanf:"dns"`
	// DNSResolvers are the resolvers Caddy checks the DNS challenge's record
	// with (comma-separated IPs, each optionally with a port): for a network
	// whose own DNS answers for the domain. Empty is the system's.
	DNSResolvers string `koanf:"dns_resolvers"`
}

// The caddy.mode values.
const (
	CaddyAuto     = "auto"
	CaddyACME     = "acme"
	CaddyInternal = "internal"
	CaddyOff      = "off"
)

// CaddyMode is caddy.mode, auto when unset or unknown.
func (c Config) CaddyMode() string {
	switch m := strings.TrimSpace(c.Caddy.Mode); m {
	case CaddyACME, CaddyInternal, CaddyOff:
		return m
	}
	return CaddyAuto
}

// SiloOS is set on a SiloOS machine only.
type SiloOS struct {
	// Socket is siloosd's unix socket as the control plane sees it. Set, the
	// control plane runs on SiloOS and Admin shows the SiloOS page.
	Socket string `koanf:"socket"`
}

type Field struct {
	Key     string
	Value   string
	Source  Source
	EnvName string
	Secret  bool
	Restart bool
	Type    string
}

type Store struct {
	mu   sync.RWMutex
	path string
	yaml *koanf.Koanf
	env  *koanf.Koanf
	// machine holds the SILO_DEFAULT_* defaults (SourceMachine).
	machine *koanf.Koanf
	merged  *koanf.Koanf
	live    Config
}

func envKey(s string) string {
	s = strings.ToLower(strings.TrimPrefix(s, EnvPrefix))
	return strings.ReplaceAll(s, "__", ".")
}

// envLists are the settings that hold a list; the environment gives each as
// one comma-separated string.
var envLists = map[string]bool{
	"autoenable_connectors": true, "tools.expose_completion": true,
	"models": true, "decision_models": true, "transcription_models": true,
	"speech_models": true, "embedding_models": true, "image_models": true,
	"egress.block": true, "egress.trust": true, "egress.pass": true,
	"voice.webrtc.public_ips": true, "voice.webrtc.ice_servers": true,
}

// envValue maps one SILO_ variable to its key and value. A SILO_DEFAULT_
// variable is not one: it is a machine default (machineValue), and no key.
func envValue(name, value string) (string, any) {
	if strings.HasPrefix(name, MachinePrefix) {
		return "", nil
	}
	return keyValue(envKey(name), value)
}

// machineValue maps one SILO_DEFAULT_ variable to its key and value.
func machineValue(name, value string) (string, any) {
	return keyValue(envKey(EnvPrefix+strings.TrimPrefix(name, MachinePrefix)), value)
}

func keyValue(key, value string) (string, any) {
	if !envLists[key] {
		return key, value
	}
	list := []string{}
	for _, v := range strings.Split(value, ",") {
		if v = strings.TrimSpace(v); v != "" {
			list = append(list, v)
		}
	}
	return key, list
}

func EnvName(key string) string {
	return EnvPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "__"))
}

// MachineEnvName is the variable that gives key its default on a machine.
func MachineEnvName(key string) string {
	return MachinePrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "__"))
}

func KnownKey(key string) bool {
	for _, f := range fieldDefs {
		if f.Key == key {
			return true
		}
	}
	for _, d := range search.Descriptors() {
		for _, f := range d.Settings {
			if key == "search."+d.ID+"."+f.Key {
				return true
			}
		}
	}
	for _, d := range llm.Descriptors() {
		for _, f := range d.Settings {
			if key == "providers."+d.ID+"."+f.Key {
				return true
			}
		}
	}
	for _, d := range caddy.DNSProviders() {
		for _, f := range d.Settings {
			if key == "caddy.dns."+d.ID+"."+f.Key {
				return true
			}
		}
	}
	return driveSystemKey(key)
}

// WorkerPort is worker_addr's port, "" when there is no such listener.
func (c Config) WorkerPort() string {
	addr := strings.TrimSpace(c.WorkerAddr)
	if addr == "" {
		return ""
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}
