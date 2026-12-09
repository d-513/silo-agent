# Every setting

> Every key Silo reads, with its default, grouped as Admin → Settings groups them.

Every key, its default, and the page that explains it. A key's environment variable is `SILO_` plus the key in capitals with `.` as `__` (`mail.max_size_mb` is `SILO_MAIL__MAX_SIZE_MB`); see [Configuration](../../pages/config/index.md). **R** marks a key that needs a restart.

## Models

[Models and providers](../../pages/config/models.md)

| Key | Default | |
| --- | --- | --- |
| `models` | none | Allowed text models |
| `decision_models` | none | Allowed decision models |
| `transcription_models` | none | Allowed speech-to-text models |
| `speech_models` | none | Allowed voices |
| `embedding_models` | none | Allowed embedding models |
| `image_models` | none | Allowed image models |
| `model` | none | The default chat model |
| `model_title` | `model` | Names new chats |
| `model_subagent` | the lead's model | Subagents |
| `model_memory` | `model_title` | The memory keeper |
| `model_approval` | `model_title` | Auto-approval |
| `model_filter` | `model_approval` | The output filter |
| `model_decision` | none | The `decide` tool |
| `model_image` | none | `generate_image` |
| `model_voice` | none | The call talker |
| `embedding_model` | none | Memories and Knowledge |
| `transcribe_model` | none | Dictation, `transcribe`, calls; `off` turns it off |
| `context.windows` | none | Context window per model, YAML only |
| `thinking.levels` | none | Thinking levels per model, YAML only |
| `providers.<id>.api_key` | none | A provider's key |
| `providers.<id>.base_url` | the provider's | Its API address |
| `providers.<id>.cache` | `true` on `openrouter`, `openai`, `anthropic` | Prompt caching |
| `providers.<id>.cache_ttl` | `5m` | Claude's cache lifetime, `5m` or `1h` |
| `providers.anthropic.max_tokens` | `8192` | Anthropic's cap on a reply |
| `providers.openrouter.ignore` | `DeepInfra` | Upstreams OpenRouter must not use; `none` for any |
| `providers.local.realtime` | empty | `openai` or `speaches` for live transcription |
| `providers.siloembed.base_url` | none (SiloOS: its own embedder, as a machine default) | The Silo Embedder's address |
| `providers.claude.binary` | the installed copy, else `PATH` | A Claude Code program of your own |
| `providers.claude.dir` | `<data_dir>/claude` | Claude Code's sign-in and sessions |
| `providers.claude.oauth_token` | none | A long-lived Claude token |

## Search

[Search and reading](../../pages/config/search.md)

| Key | Default | |
| --- | --- | --- |
| `search.engine` | `builtin` | `builtin`, `searxng`, `brave` or `exa` |
| `search.builtin.sources` | the defaults | Sources the Built-in Scraper asks |
| `search.builtin.marginalia_key` | none | Marginalia's key |
| `search.searxng.url` | none | Your SearXNG instance |
| `search.brave.api_key` | none | Brave Search API |
| `search.exa.api_key` | none | Exa |
| `reader.render` | `true` | Render pages that need scripts |
| `reader.github_token` | none | GitHub reads |
| `reader.block_private` | `true` | No internal addresses |
| `reader.allow` | none | Internal addresses it may reach |

## Memory and knowledge

[A Bot's work](../../pages/config/work.md)

| Key | Default | |
| --- | --- | --- |
| `memory.in_prompt` | `true` | Memories in the system prompt |
| `memory.collect` | `true` | Read quiet chats and tidy |
| `memory.infer` | `true` | Keep what was only shown |
| `knowledge.enabled` | `true` | Folder search |
| `knowledge.sync_interval` | `15m` | How often folders are checked, at least `1m` |
| `knowledge.ocr` | `true` | Read scans and images |

## Context and runs

[A Bot's work](../../pages/config/work.md)

| Key | Default | |
| --- | --- | --- |
| `context.window` | `128000` | Fallback context window |
| `context.compact_at` | `0.8` | When a history is summarized |
| `runs.max_duration` | `120m` | The longest run; `-1` for none |
| `changes.enabled` | `true` | Workspace history and the drive journal |
| `changes.max_file_mb` | `8` | Largest file kept by content |
| `changes.keep_days` | `30` | How long snapshots are kept |
| `artifacts.max_mb` | `2048` | Artifact store per Bot |
| `maps.tiles` | `https://tiles.openfreemap.org/planet` | Where map tiles come from; `off` for none |
| `maps.glyphs` | OpenFreeMap's fonts | Where a map's lettering comes from; `off` for none |
| `maps.cache_mb` | `512` | Disk for fetched map tiles |
| `tools.expose_completion` | none | Python tools also offered as chat tools |
| `onboarding.prompt` | the built-in one | A new Bot's interview |

## Voice and calls

[Voice and calls](../../pages/config/voice.md)

| Key | Default | |
| --- | --- | --- |
| `voice.enabled` | `true` | Read aloud and calls |
| `voice.mode` | `talker` | `talker` or `direct` |
| `voice.transcribe_model` | `transcribe_model` | What hears a call |
| `voice.speech_model` | none | The default voice |
| `voice.max_minutes` | `30` | Longest call |
| `voice.idle_minutes` | `3` | Hang up after silence |
| `voice.approve_by_voice` | `true` | Reserved |
| `voice.opus_library` | empty | Where libopus is |
| `voice.webrtc.udp_port` | `3479` | Calls' UDP port. **R** |
| `voice.webrtc.tcp_port` | `3479` | Calls' TCP port. **R** |
| `voice.webrtc.public_ips` | empty | Public addresses behind NAT. **R** |
| `voice.webrtc.ice_servers` | empty | TURN relays, `turn:user:password@host:port` |

## Rules

[Rules and the filter](../../pages/config/rules.md)

| Key | Default | |
| --- | --- | --- |
| `rules.approval_policy` | none | The operator's auto-approval policy |
| `rules.output_policy` | none | The operator's output policy |
| `filter.enabled` | `true` | Judge tool results |
| `filter.max_chars` | `48000` | Longest result judged |
| `audit.detail_days` | `7` | How long audit lines are kept |
| `audit.traffic_days` | `30` | How long traffic sums are kept |

## Connector options

[Connectors and drives](../../pages/config/connectors.md), [Network](../../pages/config/network.md#outbound-connections)

| Key | Default | |
| --- | --- | --- |
| `connector_vars.<name>` | none | A value connectors use as `${NAME}` |
| `autoenable_connectors` | none | Presets every new Bot gets |
| `outbound.block_private` | `false` | No internal addresses for what people name |
| `outbound.allow` | none | Internal addresses that stay reachable |
| `drives.providers.<provider>.<field>` | none | A drive provider's OAuth client (Admin → Drives) |

## Tunnels and apps

[Domains and HTTPS](../../pages/config/domains.md)

| Key | Default | |
| --- | --- | --- |
| `content.host` | derived in development | The content domain |
| `content.scheme` | `public_url`'s | The links' scheme |
| `tunnels.enabled` | `true` | Tunnels |

## Mail

[Mail](../../pages/config/mail.md)

| Key | Default | |
| --- | --- | --- |
| `mail.enabled` | `true` | Bot mailboxes |
| `mail.domain` | none | The addresses' domain |
| `mail.addr` | `:2525` | The listener |
| `mail.max_size_mb` | `10` | Largest message |
| `mail.tls_cert`, `mail.tls_key` | self-signed | STARTTLS certificate |

## Network

[Network](../../pages/config/network.md)

| Key | Default | |
| --- | --- | --- |
| `egress.enabled` | `true` | The network filter |
| `egress.block` | none | Never reached |
| `egress.trust` | none | Reached without inspection |
| `egress.pass` | none | Forwarded untouched |
| `egress.feeds` | three built in | Threat lists, YAML only |
| `egress.dns` | the system's | The gateway's resolvers |
| `egress.block_private` | `true` | Keep Bots off internal addresses |
| `egress.allow` | none | Internal addresses Bots may reach |
| `egress.subnet_pool` | `10.213.0.0/16` | Client networks |
| `egress.image` | this build's | The gateway's image |

## HTTPS

[Domains and HTTPS](../../pages/config/domains.md#https-through-caddy)

| Key | Default | |
| --- | --- | --- |
| `caddy.admin` | none | Caddy's admin API |
| `caddy.upstream` | `127.0.0.1:<http_addr port>` | The control plane from Caddy |
| `caddy.mode` | `auto` | `auto`, `acme`, `internal` or `off` |
| `caddy.email` | none | Let's Encrypt account |
| `caddy.dns_provider` | none | DNS host for certificates |
| `caddy.dns.<provider>.<field>` | none | Its credentials |
| `caddy.dns_resolvers` | the system's | Where the DNS challenge is checked |

## Sign-in

[Sign-in](../../pages/config/sign-in.md)

| Key | Default | |
| --- | --- | --- |
| `bootstrap.email` | none | The first admin. **R** |
| `bootstrap.password` | none | Their password. **R** |
| `auth.password` | `true` | Password sign-in |
| `auth.trusted_proxies` | none | Proxies whose `X-Forwarded-For` is believed |
| `auth.host_cookie` | `false` | `__Host-` cookies |
| `spaces.invite_signup` | `false` | Workspace invites make accounts |
| `oidc.issuer` | none | Single sign-on provider |
| `oidc.client_id` | none | Its client |
| `oidc.client_secret` | none | Its secret |
| `oidc.scopes` | `openid email profile` | Scopes |
| `oidc.label` | `Single sign-on` | The button |
| `oidc.auto_create` | `true` | Make accounts at first sign-in |
| `oidc.trust_email` | `false` | Take emails as verified without `email_verified` |
| `oidc.allowed_domains` | none | Domains `auto_create` allows |
| `oidc.groups_claim` | `groups` | The groups claim |
| `oidc.admin_group` | none | Who is an admin |

## Server

[Containers](../../pages/config/containers.md)

| Key | Default | |
| --- | --- | --- |
| `public_url` | the request's origin | The console's address |
| `http_addr` | `:8080` | Listen address. **R** |
| `worker_addr` | `:8081` | The machines' listener. **R** |
| `data_dir` | `./data` | Data. **R** |
| `database_url` | `postgres://silo:silo@localhost:5433/silo?sslmode=disable` | Postgres. **R** |
| `docker_host` | `$DOCKER_HOST` | The engine's socket. **R** |
| `cp_url` | `http://host.containers.internal:8080` | Where containers dial the control plane |
| `cp_network` | none | The control plane's engine network |
| `images.pull` | `missing` | `missing`, `always` or `never` |
| `bot_image` | this build's | A Bot's machine |
| `mcp_stdio_image` | this build's | STDIO sidecars |
| `drives.image` | this build's | The drive sidecar |
| `drives.mount_root` | `<data_dir>/drives-mnt` | Where drives mount |
| `drives.cache_max_size` | `10G` | Cache per drive |
| `bot_limits.memory_mb` | `0` (none) | Memory per machine |
| `bot_limits.pids` | `4096` | Processes per machine |
| `debug` | `false` | Log every model call (Admin → Debug) |
| `siloos.socket` | none | siloosd's socket; SiloOS sets it |
