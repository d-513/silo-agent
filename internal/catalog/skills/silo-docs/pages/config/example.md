# A full example

> Every setting Silo reads, filled in, as silo.yaml and as an .env file.

Every setting Silo reads, filled in once, in the same groups as **Admin → Settings**. Both files below set exactly the same configuration: Silo loads each into the same settings, which is checked against its own validator.

This is a reference, not a starting point. **Set only what you need**: an unset key keeps its default, and most of this is easier to set in Admin, which writes `silo.yaml` for you. A value in the environment wins over the file and is locked in Admin, so the `.env` suits what a deployment fixes (the database, the first admin, the public address) better than what you will change.

The values are examples. Keys and secrets are shortened with `…`, and the models are only ones that fit the job. What each key does is on its page; [Every setting](../../pages/config/reference.md) has the defaults.

**silo.yaml**

```yaml title="silo.yaml"
# ── Server ───────────────────────────────────────────────────────────────
public_url: https://silo.example.com
http_addr: ":8080"
worker_addr: ":8081"
data_dir: /var/lib/silo/data
database_url: postgres://silo:change-me@db:5432/silo?sslmode=disable
docker_host: unix:///run/docker.sock
cp_url: http://silo:8080
cp_network: silo
debug: false
siloos:
  socket: ""                      # set by SiloOS only

images:
  pull: missing                   # missing | always | never
bot_image: ""                     # empty follows this release
mcp_stdio_image: ""
bot_limits:
  memory_mb: 8192                 # 0 = no cap
  pids: 4096

# ── Models ───────────────────────────────────────────────────────────────
models:
  - anthropic/claude-opus-5
  - anthropic/claude-opus-5:fast
  - openrouter/openai/gpt-5.6-luna
  - groq/openai/gpt-oss-120b
decision_models:
  - openrouter/typesafe/jev-1.13
transcription_models:
  - openai/gpt-4o-transcribe
  - deepgram/nova-3
speech_models:
  - elevenlabs/eleven_flash_v2_5
embedding_models:
  - openrouter/openai/text-embedding-3-small
image_models:
  - openrouter/google/gemini-3-pro-image
  - bfl/flux-3-image

model: anthropic/claude-opus-5
model_title: openrouter/openai/gpt-5.6-luna
model_subagent: openrouter/openai/gpt-5.6-luna
model_memory: openrouter/openai/gpt-5.6-luna
model_approval: openrouter/typesafe/jev-1.13
model_filter: openrouter/typesafe/jev-1.13
model_decision: openrouter/typesafe/jev-1.13
model_image: openrouter/google/gemini-3-pro-image
model_voice: groq/openai/gpt-oss-120b
embedding_model: openrouter/openai/text-embedding-3-small
transcribe_model: openai/gpt-4o-transcribe

context:
  window: 128000                  # when the provider reports none
  compact_at: 0.8
  windows:
    - model: anthropic/claude-opus-5
      window: 200000
thinking:
  levels:
    - model: openrouter/openai/gpt-5.6-luna
      levels: [low, medium, high]
runs:
  max_duration: 120m              # -1 = no limit

providers:
  openrouter:
    api_key: sk-or-…
    base_url: https://openrouter.ai/api/v1
    cache: true
    cache_ttl: 1h
    ignore: DeepInfra             # none = route anywhere
  openai:
    api_key: sk-…
    cache: true
  anthropic:
    api_key: sk-ant-…
    cache: true
    cache_ttl: 1h
    max_tokens: 8192
  claude:                         # a Claude subscription, for your own use only
    dir: /var/lib/silo/data/claude
    binary: ""                    # empty: the copy Admin installed
    oauth_token: ""
  chatgpt:                        # a ChatGPT plan; sign in under Admin
    dir: /var/lib/silo/data/chatgpt
  local:
    base_url: http://localhost:8000/v1
    api_key: ""
    realtime: ""                  # openai | speaches for live transcription
  siloembed:                      # Silo's own embedder (the silo-embed image); SiloOS sets it itself
    base_url: http://siloembed:8080/v1
  typesafe:
    api_key: ts-…
  groq:
    api_key: gsk_…
  cerebras:
    api_key: csk-…
  deepgram:
    api_key: dg-…
  elevenlabs:
    api_key: el-…
  cartesia:
    api_key: sk_car_…
  inworld:
    api_key: base64-key-from-the-portal
  soniox:
    api_key: sx-…
  assemblyai:
    api_key: aai-…
  fal:
    api_key: fal-…
  replicate:
    api_key: r8_…
  bfl:
    api_key: bfl-…
  stability:
    api_key: sk-…
  google:
    api_key: AIza…
  xai:
    api_key: xai-…

# ── Search ───────────────────────────────────────────────────────────────
search:
  engine: builtin                 # builtin | searxng | brave | exa
  builtin:
    sources: duckduckgo, yahoo, seznam, wikipedia, marginalia
    marginalia_key: mg-…
  searxng:
    url: http://searxng:8080
  brave:
    api_key: BSA…
  exa:
    api_key: exa-…
reader:
  render: true
  block_private: true
  allow: 10.0.4.20, 10.0.5.0/24
  github_token: github_pat_…

# ── Memory & knowledge ───────────────────────────────────────────────────
memory:
  in_prompt: true
  collect: true
  infer: true
knowledge:
  enabled: true
  sync_interval: 15m
  ocr: true

# ── Context & runs ───────────────────────────────────────────────────────
changes:
  enabled: true
  max_file_mb: 8
  keep_days: 30
artifacts:
  max_mb: 2048
maps:
  tiles: https://tiles.openfreemap.org/planet    # or your own tile server; off for none
  glyphs: "https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf"
  cache_mb: 512
tools:
  expose_completion: [web_search, decide]
onboarding:
  prompt: ""                      # empty: the built-in interview

# ── Voice & calls ────────────────────────────────────────────────────────
voice:
  enabled: true
  mode: talker                    # talker | direct
  transcribe_model: deepgram/nova-3
  speech_model: elevenlabs/eleven_flash_v2_5
  max_minutes: 30
  idle_minutes: 3
  approve_by_voice: true
  opus_library: ""
  webrtc:
    udp_port: 3479
    tcp_port: 3479
    public_ips: [203.0.113.10]
    ice_servers: ["turn:silo:a-long-password@turn.example.com:3478"]

# ── Rules ────────────────────────────────────────────────────────────────
rules:
  approval_policy: |
    Reading anything is fine. Sending anything outside the company asks a person.
  output_policy: ""               # empty: only the Bot's own, or the built-in one
filter:
  enabled: true
  max_chars: 48000
audit:
  detail_days: 7
  traffic_days: 30

# ── Connector options ────────────────────────────────────────────────────
connector_vars:
  LIGHTPANDA_URL: http://lightpanda:9223
  TENANT: acme
autoenable_connectors: [lightpanda]
outbound:
  block_private: true
  allow: 127.0.0.1:9223, 10.0.5.0/24

# ── Drives ───────────────────────────────────────────────────────────────
drives:
  image: ""
  mount_root: /var/lib/silo/data/drives-mnt
  cache_max_size: 10G
  providers:
    gdrive:
      client_id: 1234.apps.googleusercontent.com
      client_secret: GOCSPX-…
    onedrive:
      client_id: 00000000-0000-0000-0000-000000000000
      client_secret: …
    dropbox:
      client_id: …
      client_secret: …
    box:
      client_id: …
      client_secret: …
    pcloud:
      client_id: …
      client_secret: …

# ── Tunnels & apps ───────────────────────────────────────────────────────
content:
  host: silo-content.example.com
  scheme: https
tunnels:
  enabled: true

# ── Mail ─────────────────────────────────────────────────────────────────
mail:
  enabled: true
  domain: bots.example.com
  addr: ":2525"
  max_size_mb: 10
  tls_cert: /etc/silo/mail.crt
  tls_key: /etc/silo/mail.key

# ── Network ──────────────────────────────────────────────────────────────
egress:
  enabled: true
  image: ""
  subnet_pool: 10.213.0.0/16
  block: [bad.example.com, "*.tracker.example.com", 203.0.113.0/24]
  trust: [registry.internal.example.com]
  pass: [chat.example.com]
  dns: 1.1.1.1, 9.9.9.9
  block_private: true             # false opens internal addresses but link-local
  allow: 192.168.1.20, 10.0.4.20:8080   # opened even while block_private is on
  feeds:                          # naming any replaces the three built in
    - id: spamhaus_drop
      url: https://www.spamhaus.org/drop/drop_v4.json
      format: cidr_json
    - id: my_list
      url: https://lists.example.com/bad-hosts.txt
      format: domains

# ── HTTPS ────────────────────────────────────────────────────────────────
caddy:
  admin: unix//run/caddy/admin.sock
  upstream: silo:8080
  mode: auto                      # auto | acme | internal | off
  email: you@example.com
  dns_provider: cloudflare
  dns_resolvers: 1.1.1.1, 8.8.8.8   # when the local DNS answers for the domain
  dns:
    cloudflare:
      api_token: cf-…

# ── Sign-in ──────────────────────────────────────────────────────────────
bootstrap:
  email: admin@example.com
  password: change-me
auth:
  password: true
  trusted_proxies: 10.212.0.3
  host_cookie: false
spaces:
  invite_signup: false
oidc:
  issuer: https://id.example.com/application/o/silo/
  client_id: silo
  client_secret: …
  scopes: openid email profile
  label: Company login
  auto_create: true
  trust_email: false
  allowed_domains: example.com
  groups_claim: groups
  admin_group: silo-admins
```

**.env**

```sh title=".env"
# Server
SILO_PUBLIC_URL=https://silo.example.com
SILO_HTTP_ADDR=:8080
SILO_WORKER_ADDR=:8081
SILO_DATA_DIR=/var/lib/silo/data
SILO_DATABASE_URL=postgres://silo:change-me@db:5432/silo?sslmode=disable
SILO_DOCKER_HOST=unix:///run/docker.sock
SILO_CP_URL=http://silo:8080
SILO_CP_NETWORK=silo
SILO_DEBUG=false
# SILO_SILOOS__SOCKET=
SILO_IMAGES__PULL=missing
# SILO_BOT_IMAGE=
# SILO_MCP_STDIO_IMAGE=
SILO_BOT_LIMITS__MEMORY_MB=8192
SILO_BOT_LIMITS__PIDS=4096

# Models
SILO_MODELS=anthropic/claude-opus-5,anthropic/claude-opus-5:fast,openrouter/openai/gpt-5.6-luna,groq/openai/gpt-oss-120b
SILO_DECISION_MODELS=openrouter/typesafe/jev-1.13
SILO_TRANSCRIPTION_MODELS=openai/gpt-4o-transcribe,deepgram/nova-3
SILO_SPEECH_MODELS=elevenlabs/eleven_flash_v2_5
SILO_EMBEDDING_MODELS=openrouter/openai/text-embedding-3-small
SILO_IMAGE_MODELS=openrouter/google/gemini-3-pro-image,bfl/flux-3-image
SILO_MODEL=anthropic/claude-opus-5
SILO_MODEL_TITLE=openrouter/openai/gpt-5.6-luna
SILO_MODEL_SUBAGENT=openrouter/openai/gpt-5.6-luna
SILO_MODEL_MEMORY=openrouter/openai/gpt-5.6-luna
SILO_MODEL_APPROVAL=openrouter/typesafe/jev-1.13
SILO_MODEL_FILTER=openrouter/typesafe/jev-1.13
SILO_MODEL_DECISION=openrouter/typesafe/jev-1.13
SILO_MODEL_IMAGE=openrouter/google/gemini-3-pro-image
SILO_MODEL_VOICE=groq/openai/gpt-oss-120b
SILO_EMBEDDING_MODEL=openrouter/openai/text-embedding-3-small
SILO_TRANSCRIBE_MODEL=openai/gpt-4o-transcribe
SILO_CONTEXT__WINDOW=128000
SILO_CONTEXT__COMPACT_AT=0.8
SILO_RUNS__MAX_DURATION=120m
SILO_PROVIDERS__OPENROUTER__API_KEY=sk-or-…
SILO_PROVIDERS__OPENROUTER__BASE_URL=https://openrouter.ai/api/v1
SILO_PROVIDERS__OPENROUTER__CACHE=true
SILO_PROVIDERS__OPENROUTER__CACHE_TTL=1h
SILO_PROVIDERS__OPENROUTER__IGNORE=DeepInfra
SILO_PROVIDERS__OPENAI__API_KEY=sk-…
SILO_PROVIDERS__OPENAI__CACHE=true
SILO_PROVIDERS__ANTHROPIC__API_KEY=sk-ant-…
SILO_PROVIDERS__ANTHROPIC__CACHE=true
SILO_PROVIDERS__ANTHROPIC__CACHE_TTL=1h
SILO_PROVIDERS__ANTHROPIC__MAX_TOKENS=8192
SILO_PROVIDERS__CLAUDE__DIR=/var/lib/silo/data/claude
# SILO_PROVIDERS__CLAUDE__BINARY=
# SILO_PROVIDERS__CLAUDE__OAUTH_TOKEN=
SILO_PROVIDERS__LOCAL__BASE_URL=http://localhost:8000/v1
# SILO_PROVIDERS__LOCAL__API_KEY=
# SILO_PROVIDERS__LOCAL__REALTIME=
# SILO_PROVIDERS__SILOEMBED__BASE_URL=http://siloembed:8080/v1
SILO_PROVIDERS__TYPESAFE__API_KEY=ts-…
SILO_PROVIDERS__GROQ__API_KEY=gsk_…
SILO_PROVIDERS__CEREBRAS__API_KEY=csk-…
SILO_PROVIDERS__DEEPGRAM__API_KEY=dg-…
SILO_PROVIDERS__ELEVENLABS__API_KEY=el-…
SILO_PROVIDERS__CARTESIA__API_KEY=sk_car_…
SILO_PROVIDERS__INWORLD__API_KEY=base64-key-from-the-portal
SILO_PROVIDERS__SONIOX__API_KEY=sx-…
SILO_PROVIDERS__ASSEMBLYAI__API_KEY=aai-…
SILO_PROVIDERS__FAL__API_KEY=fal-…
SILO_PROVIDERS__REPLICATE__API_KEY=r8_…
SILO_PROVIDERS__BFL__API_KEY=bfl-…
SILO_PROVIDERS__STABILITY__API_KEY=sk-…
SILO_PROVIDERS__GOOGLE__API_KEY=AIza…
SILO_PROVIDERS__XAI__API_KEY=xai-…

# Search
SILO_SEARCH__ENGINE=builtin
SILO_SEARCH__BUILTIN__SOURCES='duckduckgo, yahoo, seznam, wikipedia, marginalia'
SILO_SEARCH__BUILTIN__MARGINALIA_KEY=mg-…
SILO_SEARCH__SEARXNG__URL=http://searxng:8080
SILO_SEARCH__BRAVE__API_KEY=BSA…
SILO_SEARCH__EXA__API_KEY=exa-…
SILO_READER__RENDER=true
SILO_READER__BLOCK_PRIVATE=true
SILO_READER__ALLOW='10.0.4.20, 10.0.5.0/24'
SILO_READER__GITHUB_TOKEN=github_pat_…

# Memory & knowledge
SILO_MEMORY__IN_PROMPT=true
SILO_MEMORY__COLLECT=true
SILO_MEMORY__INFER=true
SILO_KNOWLEDGE__ENABLED=true
SILO_KNOWLEDGE__SYNC_INTERVAL=15m
SILO_KNOWLEDGE__OCR=true

# Context & runs
SILO_CHANGES__ENABLED=true
SILO_CHANGES__MAX_FILE_MB=8
SILO_CHANGES__KEEP_DAYS=30
SILO_ARTIFACTS__MAX_MB=2048
SILO_TOOLS__EXPOSE_COMPLETION=web_search,decide
# SILO_ONBOARDING__PROMPT=

# Voice & calls
SILO_VOICE__ENABLED=true
SILO_VOICE__MODE=talker
SILO_VOICE__TRANSCRIBE_MODEL=deepgram/nova-3
SILO_VOICE__SPEECH_MODEL=elevenlabs/eleven_flash_v2_5
SILO_VOICE__MAX_MINUTES=30
SILO_VOICE__IDLE_MINUTES=3
SILO_VOICE__APPROVE_BY_VOICE=true
# SILO_VOICE__OPUS_LIBRARY=
SILO_VOICE__WEBRTC__UDP_PORT=3479
SILO_VOICE__WEBRTC__TCP_PORT=3479
SILO_VOICE__WEBRTC__PUBLIC_IPS=203.0.113.10
SILO_VOICE__WEBRTC__ICE_SERVERS=turn:silo:a-long-password@turn.example.com:3478

# Rules
SILO_RULES__APPROVAL_POLICY='Reading anything is fine. Sending anything outside the company asks a person.'
# SILO_RULES__OUTPUT_POLICY=
SILO_FILTER__ENABLED=true
SILO_FILTER__MAX_CHARS=48000
SILO_AUDIT__DETAIL_DAYS=7
SILO_AUDIT__TRAFFIC_DAYS=30

# Connector options
SILO_CONNECTOR_VARS__LIGHTPANDA_URL=http://lightpanda:9223
SILO_CONNECTOR_VARS__TENANT=acme
SILO_AUTOENABLE_CONNECTORS=lightpanda
SILO_OUTBOUND__BLOCK_PRIVATE=true
SILO_OUTBOUND__ALLOW='127.0.0.1:9223, 10.0.5.0/24'

# Drives
# SILO_DRIVES__IMAGE=
SILO_DRIVES__MOUNT_ROOT=/var/lib/silo/data/drives-mnt
SILO_DRIVES__CACHE_MAX_SIZE=10G
SILO_DRIVES__PROVIDERS__GDRIVE__CLIENT_ID=1234.apps.googleusercontent.com
SILO_DRIVES__PROVIDERS__GDRIVE__CLIENT_SECRET=GOCSPX-…
SILO_DRIVES__PROVIDERS__ONEDRIVE__CLIENT_ID=00000000-0000-0000-0000-000000000000
SILO_DRIVES__PROVIDERS__ONEDRIVE__CLIENT_SECRET=…
SILO_DRIVES__PROVIDERS__DROPBOX__CLIENT_ID=…
SILO_DRIVES__PROVIDERS__DROPBOX__CLIENT_SECRET=…
SILO_DRIVES__PROVIDERS__BOX__CLIENT_ID=…
SILO_DRIVES__PROVIDERS__BOX__CLIENT_SECRET=…
SILO_DRIVES__PROVIDERS__PCLOUD__CLIENT_ID=…
SILO_DRIVES__PROVIDERS__PCLOUD__CLIENT_SECRET=…

# Tunnels & apps
SILO_CONTENT__HOST=silo-content.example.com
SILO_CONTENT__SCHEME=https
SILO_TUNNELS__ENABLED=true

# Mail
SILO_MAIL__ENABLED=true
SILO_MAIL__DOMAIN=bots.example.com
SILO_MAIL__ADDR=:2525
SILO_MAIL__MAX_SIZE_MB=10
SILO_MAIL__TLS_CERT=/etc/silo/mail.crt
SILO_MAIL__TLS_KEY=/etc/silo/mail.key

# Network
SILO_EGRESS__ENABLED=true
# SILO_EGRESS__IMAGE=
SILO_EGRESS__SUBNET_POOL=10.213.0.0/16
SILO_EGRESS__BLOCK=bad.example.com,*.tracker.example.com,203.0.113.0/24
SILO_EGRESS__TRUST=registry.internal.example.com
SILO_EGRESS__PASS=chat.example.com
SILO_EGRESS__DNS='1.1.1.1, 9.9.9.9'

# HTTPS
SILO_CADDY__ADMIN=unix//run/caddy/admin.sock
SILO_CADDY__UPSTREAM=silo:8080
SILO_CADDY__MODE=auto
SILO_CADDY__EMAIL=you@example.com
SILO_CADDY__DNS_PROVIDER=cloudflare
SILO_CADDY__DNS__CLOUDFLARE__API_TOKEN=cf-…

# Sign-in
SILO_BOOTSTRAP__EMAIL=admin@example.com
SILO_BOOTSTRAP__PASSWORD=change-me
SILO_AUTH__PASSWORD=true
SILO_AUTH__TRUSTED_PROXIES=10.212.0.3
SILO_AUTH__HOST_COOKIE=false
SILO_SPACES__INVITE_SIGNUP=false
SILO_OIDC__ISSUER=https://id.example.com/application/o/silo/
SILO_OIDC__CLIENT_ID=silo
SILO_OIDC__CLIENT_SECRET=…
SILO_OIDC__SCOPES='openid email profile'
SILO_OIDC__LABEL='Company login'
SILO_OIDC__AUTO_CREATE=true
SILO_OIDC__ALLOWED_DOMAINS=example.com
SILO_OIDC__GROUPS_CLAIM=groups
SILO_OIDC__ADMIN_GROUP=silo-admins
```

A commented line is a setting whose example value is empty, which is its default. Setting it to empty in the environment would still lock it in Admin.

## What the environment cannot set

Three settings are lists of objects, and can only be set in `silo.yaml`:

- `context.windows`: a context window per model.
- `thinking.levels`: thinking levels per model.
- `egress.feeds`: the network filter's threat lists.

A multi-line value, like a policy, goes on one line in the environment.
