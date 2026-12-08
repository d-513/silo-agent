# Models and providers

> Which providers Silo talks to, the allowlists, which model does each job, and the special cases.

Silo never runs a model itself. It connects to providers, and you decide which of their models may be used and for what. **No model is built in, of any kind**: every allowlist and every model setting starts empty, so a new installation allows nothing you did not allow.

Until a chat model is chosen, a reply fails and says so. With no embedding model, memories and Knowledge wait. With no transcription or speech model, the mic, calls and Read aloud are hidden.

Everything on this page is under **Admin → Settings → Models**, which has three tabs: **Jobs**, **Providers** and **Allowed models**.

## Model ids

A model id is **`provider/model`**, split on the first `/`. So `openrouter/openai/gpt-5.6-luna` is the model `openai/gpt-5.6-luna` at the provider `openrouter`.

## Providers

Each provider's settings live under `providers.<id>`:

| Key | What it does |
| --- | --- |
| `api_key` | The provider's key. Optional for `local`. |
| `base_url` | Another API address than the provider's own. Required for `local`. |
| `cache` | Prompt caching, on by default for `openrouter`, `openai`, `anthropic` and `chatgpt`. `false` turns it off. |
| `cache_ttl` | How long Claude's cache lives on `anthropic` and `openrouter`: `5m` (default) or `1h`. An hour costs more to write and survives the pause between a person's messages. |
| `max_tokens` | Anthropic's cap on one reply, `8192` by default. |

Every model has a **kind**, and a provider serves some kinds and not others:

| Provider | Kinds | Notes |
| --- | --- | --- |
| `openrouter` | every kind | One key for most models, decision models included |
| `openai` | text, transcription, speech, embeddings, images | |
| `anthropic` | text | The native Messages API |
| `claude` | text | A Claude subscription, through Claude Code. [Below](#a-claude-subscription) |
| `chatgpt` | text | A ChatGPT plan, through Sign in with ChatGPT. [Below](#a-chatgpt-plan) |
| `local` | text, transcription, speech, embeddings, images | Any OpenAI-compatible server you host: LocalAI, Ollama, vLLM, Speaches, whisper.cpp |
| `siloembed` | embeddings | Silo's own embedding server, on the CPU. [Below](#the-silo-embedder) |
| `typesafe` | decisions | TypeSafe's System One API |
| `groq`, `cerebras` | text (and Groq transcription) | Very fast first words, for the voice talker |
| `deepgram`, `elevenlabs`, `cartesia` | transcription, speech | Live voices for calls. See [Voice and calls](../../pages/config/voice.md) |
| `inworld` | speech | |
| `soniox`, `assemblyai` | transcription | |
| `fal`, `replicate`, `bfl`, `stability`, `google`, `xai` | images | [Below](#image-models) |

**Providers** draws this as a grid. A row opens into the provider's settings and **List models**, which asks the provider what its saved key can call, a tab per kind, each model one press from its allowlist.

`providers.openrouter.ignore` (default `DeepInfra`) is a comma list of upstreams OpenRouter must not route to. DeepInfra sends a tool call's arguments in one piece at the end, so the code a Bot is writing cannot stream into the thread. `none` routes anywhere.

`providers.local.realtime` says a self-hosted server transcribes live: `openai` for LocalAI and servers that follow OpenAI's Realtime API, `speaches` for Speaches. Empty means one request per turn.

## Allowlists

Each kind has its own list, and a model is on one list only:

| Key | Kind | Who may pick from it |
| --- | --- | --- |
| `models` | text | Chats, a Bot's default, `switch_model`, every text job |
| `decision_models` | decisions | The `decide` tool, auto-approval and the output filter |
| `transcription_models` | speech-to-text | Dictation and calls |
| `speech_models` | text-to-speech | A Bot's voice |
| `embedding_models` | embeddings | Memories and Knowledge |
| `image_models` | images | `generate_image` |

**Allowed models** edits them, one kind at a time. A model a job names counts as allowed for its kind even when its list does not name it, so a `silo.yaml` written before the lists keeps working.

## Jobs

A job is a setting that names a model. **Jobs** shows every one, the model it resolves to through its fallbacks, and the provider behind it; pressing one picks its model.

| Key | Job | Empty means |
| --- | --- | --- |
| `model` | The default chat model, when a chat and its Bot name none | Replies fail until one is set |
| `model_title` | Names new chats | `model` |
| `model_subagent` | Subagents a lead starts | The lead's own model |
| `model_memory` | The memory keeper and the summary of a Bot's facts. Must call tools; a cheap model is enough | `model_title` |
| `model_approval` | Judges actions whose rule is Auto. A text or a decision model | `model_title` |
| `model_filter` | Judges tool results whose output rule is Check. A text or a decision model | `model_approval` |
| `model_decision` | The default for the `decide` tool. Must be on `decision_models` | No `decide` tool |
| `model_voice` | The talker in front of a call | The Bot answers every turn itself |
| `model_image` | The default for `generate_image` | No image generation |
| `embedding_model` | Memories and indexed documents | Memories and Knowledge wait |
| `transcribe_model` | Dictation, the `transcribe` tool, and calls | No mic, no calls. `off` also turns it off |
| `voice.transcribe_model` | Hears calls, when it should differ from dictation | `transcribe_model` |
| `voice.speech_model` | The default voice | No Read aloud, no calls |

`embedding_model` is served by an OpenAI-compatible API and its vectors are stored 1536 wide. A hosted API is asked for that width (`dimensions`); a server you host is asked for the model's own, and a narrower model's vectors are stored with zeros after them, which changes no distance between them. A model wider than 1536 cannot be used.

Vectors of two models cannot be compared, so after `embedding_model` changes Silo embeds again what the old one embedded: memories in the background, a few dozen every half minute, and each Knowledge folder at its next sync. Until a memory is done, a search finds it by its words only.

## The Silo Embedder

`siloembed` is an embedding server of Silo's own: the `silo-embed` image, [llama.cpp](https://github.com/ggml-org/llama.cpp)'s server with one small multilingual model in it (IBM's `granite-embedding-97m-multilingual-r2`, 384 dimensions, about 110 MB at 8 bits). It runs on the CPU, needs no key and reaches nothing outside, so memories and Knowledge work on a machine with no embedding API. It takes about 250 MB of memory; a short text takes milliseconds, a page of a document a fraction of a second on a few cores.

**On SiloOS it is already running** and is the machine's default (`SILO_DEFAULT_EMBEDDING_MODEL`, a [default from the machine](../../pages/config/index.md#defaults-from-the-machine)): the Embeddings job in **Admin → Settings → Models** shows it, and picking another model there, or **None**, replaces it.

Anywhere else, run the image where the control plane can reach it and say where it is:

```sh
podman run -d --name siloembed --read-only --cap-drop=all ghcr.io/d-513/silo-embed:latest   # port 8080, on a network the control plane is on
```

```yaml
providers:
  siloembed:
    base_url: http://siloembed:8080/v1
embedding_model: siloembed/granite-embedding-97m-multilingual-r2
```

| Key | What it sets |
| --- | --- |
| `providers.siloembed.base_url` | The embedder's OpenAI-compatible root. It has no key. |

It serves embeddings only. A text longer than about 7,000 characters is embedded by its beginning (Knowledge's passages and memories are far shorter). `LLAMA_ARG_THREADS` on the container bounds how many cores it uses.

The image carries llama.cpp (MIT) and the model (Apache-2.0, IBM), converted to GGUF at 8 bits when the image is built; the licences and that notice are in `/licenses` inside it.

Not covered: a GPU, a second model in the image, and a published score for Polish (it ranks Polish, German and English correctly in our own check, which is a check and not a benchmark). If its answers are not good enough for your language, pick a hosted embedding model: Silo embeds everything again.

## Per-model overrides

Two settings correct what a provider reports. Both are lists because model ids contain dots, and both are YAML only.

```yaml
context:
  windows:
    - model: anthropic/claude-opus-5
      window: 200000
thinking:
  levels:
    - model: local/qwen3-32b
      levels: [low, medium, high]
```

- **`context.windows`** sets a model's context window in tokens. Without one, Silo asks the provider (OpenRouter's `context_length`, for one), then uses `context.window` (default `128000`).
- **`thinking.levels`** sets which levels the composer's Thinking picker offers, from `off`, `minimal`, `low`, `medium`, `high`, `xhigh` and `max`. `[]` hides the picker. Without an entry, Silo asks the provider; a `local` model has no levels unless listed here.

## Fast mode

A text model id ending in **`:fast`** is that model in its provider's fast mode: faster output at a premium price. It is an allowlist entry of its own (`claude/opus` and `claude/opus:fast` side by side), so you decide where the extra cost is allowed, and any job, Bot or chat can name it.

- It works on `anthropic`, `openai`, `openrouter` (its priority tier) and `claude` (models Claude Code marks as having fast mode, such as `opus`; on a subscription it may be billed as extra usage). Any other provider, and any list but text, refuses it.
- **List models** shows a fast row under each model the provider reports as having fast mode. Only Claude Code reports it; for the others, type the id on **Allowed models**.
- A fast request the provider refuses or rate-limits **fails the turn**. Silo never answers it at standard speed instead. (OpenAI and OpenRouter may themselves serve a fast request at standard speed when traffic is high.)
- `context.windows` and `thinking.levels` entries for the base model also cover its `:fast` id, unless it has an entry of its own.

## Decision models

A **text model** writes: prose and tool calls. A **decision model** (TypeSafe's Jev, Cloudflare's Clef, and others of that family) writes nothing. It is shown a state and asked typed questions, each answered with calibrated probabilities in well under a second, for a fraction of the price:

- `noul`: yes or no.
- `choice`: one of the options you describe.
- `score`: a place on an ordered scale.

Two providers serve them: `openrouter` (`openrouter/typesafe/jev-1.13`, `openrouter/cloudflare/clef-flash`, …, with the key you already have) and `typesafe` (`typesafe/jev-latest`, with a TypeSafe key). A decision model is never a chat model.

They are used in three places:

- **The `decide` tool**, which a Bot calls from Python to judge many items in a loop. It asks `model_decision`, or another allowed one by name, and is offered only while `model_decision` is set and allowed. The rule is `model.decide`, Allow by default. Name `decide` in `tools.expose_completion` to also offer it as a chat tool.
- **Auto-approval** (`model_approval`). A decision model is asked whether the policy clearly allows the action and whether it clearly forbids it. It approves at 0.9 or more allowed with 0.1 or less forbidden, denies at 0.9 or more forbidden, and leaves everything between to a person.
- **The output filter** (`model_filter`), which sorts a result into clean, suspicious or malicious.

Whichever kind judges an approval, it is shown the same three things: the Bot's policy, the action (arguments redacted as on the approval slip), and the person's latest message in that conversation. An automation or a background process has no such message, and nothing is put in its place; the judge is told where the action came from instead.

## A Claude subscription

The `claude` provider runs Claude on a **Claude subscription** instead of an API key, by running Anthropic's Claude Code program on the server, as Anthropic's Agent SDK does. Model ids are `claude/<name>`: an alias that follows the newest release (`claude/opus`, `claude/sonnet`, `claude/haiku`, `claude/fable`) or a pinned id (`claude/claude-opus-5`). **List models** shows what the signed-in account may use.

**Caution: For your own use only.**

Anthropic does not allow a claude.ai sign-in or its limits to be offered to other people. Use this provider on an instance only you use, for work you start yourself: not with several people, and not for Bots that act unattended (automations, a Heartbeat, channels that answer by themselves). For those, use `anthropic` with an API key. Claude Code also tells the model the account's email address and the server's operating system and directory.

- **Install** it under Providers → Claude Agent. Silo does not ship Claude Code: it is Anthropic's program under Anthropic's terms. The button downloads the newest release from Anthropic's package on npm (about 190 MB), checks it against the published checksum, runs it once, and keeps it in `<providers.claude.dir>/program/claude`. **Update** does the same again. `providers.claude.binary` names a program of your own instead (then there is no button); with neither, `claude` on the server's `PATH` is used.
- **Sign in** in the same place. **Sign in** runs `claude auth login` and keeps the sign-in in `providers.claude.dir`; **Create a long-lived token** runs `claude setup-token` and saves it as `providers.claude.oauth_token`. Either way you open Anthropic's page, sign in, and paste the code it shows. Silo never uses a sign-in from someone's home directory.
- **What Claude Code may do: nothing.** Its own tools are off, it loads no settings, plugins, skills or MCP servers, and Silo's system prompt replaces its own. It is offered only the Bot's tools, and Silo runs every call under the Bot's rules, approvals and output filter, as with any provider.
- **Caching** is Claude Code's own (an hour, under a subscription). Silo keeps one Claude Code session per conversation, so a turn sends only what is new.

| Key | Default | What it does |
| --- | --- | --- |
| `providers.claude.dir` | `<data_dir>/claude` | Claude Code's sign-in, its sessions and Silo's record of them, and the installed program. Back it up with the rest of the data (`program/` need not be). |
| `providers.claude.binary` | the installed copy, else `claude` on `PATH` | A Claude Code program of your own. A relative path is read from the control plane's directory. |
| `providers.claude.oauth_token` | none | A long-lived token, used instead of the stored sign-in. |

## A ChatGPT plan

The `chatgpt` provider runs OpenAI's models on a **ChatGPT Plus or Pro plan** instead of an API key, through [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source): the flow OpenAI documents for open-source tools. Silo talks to OpenAI's public Responses API with the plan's token. No program runs on the server, and every tool call is Silo's, under the Bot's rules, approvals and output filter. Model ids are `chatgpt/<slug>`. **List models** shows the signed-in account's catalog. It is text only: the plan covers no embeddings, speech or images.

**Caution: Whose plan it is.**

OpenAI offers ChatGPT plan use to open-source and locally hosted apps. A paid or remotely hosted service needs its approval first. Silo is open source and runs on your own server, not as a service. The plan is the signed-in account's: everyone on the instance and every Bot that works unattended spends it. On Plus the five-hour limit is shared with every other app on the plan. [ChatGPT → Settings → Usage](https://chatgpt.com/settings/usage) shows Silo's share and caps it.

- **Sign in** under Providers → ChatGPT plan with **Continue with ChatGPT**. The first sign-in registers Silo with the account: OpenAI asks you to name it and to allow it to use the plan.
- **The page that does not load.** OpenAI sends the browser back to `http://127.0.0.1:1455/auth/callback`, an address on the machine with the browser, where nothing listens. That is expected. Copy the whole address from the address bar and paste it into Silo. The code in it is exchanged by the control plane, which holds the sign-in's PKCE secret, so the address alone is no use to anyone else and expires in minutes.
- **Signing in again** reuses the registration (**Sign in**). **Use another account** registers Silo with a different account or workspace, replacing the first. **Sign out** ends the session at OpenAI and keeps the registration.
- **What is kept**: `credentials.json` in `providers.chatgpt.dir`, owner-only, with this server's host id, the account, and the tokens. The access token lasts an hour and is renewed as it runs out; the refresh token is replaced each time and lasts 30 days from the last use. If it runs out, or the app is disconnected in ChatGPT, Admin says to sign in again. Back the folder up with the rest of the data.
- **Limits**: a reply that hits the plan's limit stops with an error that says so; nothing falls back to another way of paying. OpenAI takes no `max_output_tokens`, temperature or stored conversations on this route, so Silo sends the whole history every turn, with `prompt_cache_key` for caching.

| Key | Default | What it does |
| --- | --- | --- |
| `providers.chatgpt.dir` | `<data_dir>/chatgpt` | The sign-in and this server's host id. |
| `providers.chatgpt.cache` | `true` | Send `prompt_cache_key`, so a conversation's prefix is cached. |

## Image models

`model_image` is the model a Bot's `generate_image` uses, and `image_models` the others it may name. With no `model_image` the tool does not exist.

```yaml
image_models: [openrouter/google/gemini-3-pro-image, bfl/flux-3-image]
model_image: openrouter/google/gemini-3-pro-image
```

A picture is written into the Bot's workspace and shown to nobody until the Bot presents it. Every picture is billed by its provider; the rule **Generate an image** (`model.image`, Allow by default) can be set to Ask or Deny per Bot.

`openrouter`, `openai` and `local` serve images beside their other kinds. These providers serve images only; each takes `api_key` and an optional `base_url`:

| Provider | Model ids | Notes |
| --- | --- | --- |
| `fal` | the endpoint: `fal/fal-ai/flux-2-pro`, `fal/fal-ai/nano-banana-pro/edit` | An `…/edit` endpoint is the one that takes input images. |
| `replicate` | `replicate/<owner>/<name>` | The model's input schema is read to learn its shape; a large input image is uploaded to Replicate first. |
| `bfl` | `bfl/flux-3-image`, `bfl/flux-2-pro`, `bfl/flux-kontext-pro` | Black Forest Labs. One picture per request; several are made side by side. |
| `stability` | `stability/ultra`, `stability/core`, `stability/sd3.5-large` | One input image at most (`core` none); 4:3 and 3:4 become 5:4 and 4:5. |
| `google` | `google/gemini-3-pro-image`, `google/gemini-nano-banana-2.1` | The Gemini API; up to 14 input images. |
| `xai` | `xai/grok-imagine-image-2.0` | One input image for an edit. |

A request is a prompt, up to 8 input images from the workspace, an aspect (`1:1`, `3:2`, `2:3`, `4:3`, `3:4`, `16:9`, `9:16`, `21:9`) and 1 to 4 pictures. A provider without that aspect takes its nearest. One request may take 5 minutes.

## Not covered

- Masks and inpainting, image quality tiers, negative prompts and seeds.
- OpenAI's and llama.cpp's own decision APIs: decision models come through OpenRouter or TypeSafe only.
- None of the image providers, nor the speech vendors on [Voice and calls](../../pages/config/voice.md), had been called against the real service when this was written. The first real call is their real test.
