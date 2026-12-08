# Voice and calls

> Dictation, Read aloud, calls with a Bot, and the models and network they need.

Three things in Silo use voice:

- **Dictation**: the mic in the composer turns speech into text at the cursor. It never sends by itself.
- **Read aloud**: a speaker button on every reply.
- **Calls**: Talk in the composer, or Call on a Bot in the sidebar. A spoken conversation with a Bot, held in a chat, whose transcript is the record.

The switch, the limits and the call network are under **Admin → Settings → Voice & calls**. The models (what hears, what speaks, the talker) are jobs under **Admin → Settings → Models**.

## The models

| Key | Default | What it does |
| --- | --- | --- |
| `transcribe_model` | none | Hears dictation, the Bot's `transcribe` tool and voice messages on channels, and calls unless the next one is set. `off` turns voice input off. |
| `voice.transcribe_model` | empty | What hears a call, when it should differ from dictation. |
| `voice.speech_model` | none | The default voice. A Bot may pick another from `speech_models`, and a voice and speed of it, in Bot → Settings → Voice. |
| `model_voice` | empty | The **talker**: a fast text model that hears each turn of a call first. Must be on `models`. |
| `voice.mode` | `talker` | `talker` puts `model_voice` in front of the Bot; `direct` has the Bot answer every turn itself. |

Any OpenAI-compatible `/audio/transcriptions` model can hear (OpenRouter's Whisper models, OpenAI's `gpt-4o-transcribe`, a `local` server), up to 25 MB a recording. Through OpenRouter, a voice is one request per sentence.

### Live models

A **live** model, marked Live in Admin, makes calls feel like calls:

- **A live transcription model** hears you as you speak and has the words ready when you stop. Some also judge when you have finished. Choices: Deepgram (`nova-3`, `flux-general-en` and `-multi`, which judge the end of a turn), Soniox (`stt-rt-v5`, strong in Polish, also judges), AssemblyAI (`universal-3-6-pro`, also judges), ElevenLabs (`scribe_v2_realtime`), Cartesia (`ink-whisper`), OpenAI (`gpt-live-transcribe`, `gpt-4o-transcribe`), or a `local` server with `providers.local.realtime` set. Any other model is asked once per turn.
- **A live voice** stays connected for the whole call and says when each word is spoken, so an interruption knows exactly what you heard: ElevenLabs (`eleven_flash_v2_5`, Polish included), Cartesia (`sonic-3.6`), Inworld (`inworld-tts-2-flash`; its key is the Base64 one the Inworld Portal shows) and Deepgram Aura (`aura-2-thalia-en`; the voice is the model, no Polish).

### The talker

With a talker, each turn is heard first by a fast model that answers small talk itself and hands real work to the Bot, so an answer starts in under a second. Without one, the Bot answers every turn: smarter, slower. Pick it for time to the first word and for not guessing. Groq (`openai/gpt-oss-120b`, `llama-3.3-70b-versatile`) and Cerebras (`gpt-oss-120b`, `qwen-3.8-27b`) are built for that.

The talker cannot act. It has three tools: hand the turn to the Bot, stop the Bot's task, end the call. Everything that does something goes through the Bot, under its rules and approvals.

## Limits and the network

| Key | Default | What it does |
| --- | --- | --- |
| `voice.enabled` | `true` | Off hides Read aloud and Talk everywhere. |
| `voice.max_minutes` | `30` | A call ends after this long. |
| `voice.idle_minutes` | `3` | A call nobody speaks in ends after this long. |
| `voice.approve_by_voice` | `true` | Reserved. Today a call says an approval is waiting, and it is answered on screen. |
| `voice.opus_library` | empty | Where libopus is, when the loader cannot find `libopus.so.0`. |
| `voice.webrtc.udp_port` | `3479` | The one UDP port every call's audio uses. Restart required. |
| `voice.webrtc.tcp_port` | `3479` | The route for networks that block UDP. Restart required. |
| `voice.webrtc.public_ips` | empty | The control plane's public addresses when it is behind NAT, or in a container on a network of its own. Restart required. |
| `voice.webrtc.ice_servers` | empty | TURN relays offered to the browser, for callers whose network blocks 3479: `turn:user:password@host:3478`. See [Network](../../pages/setup/network.md#when-a-callers-network-blocks-the-port). |

**Publish port 3479**, UDP and TCP, beside the HTTP port. A reverse proxy cannot carry it. Calls also need a control plane built with cgo and libopus present (the release images have both); Read aloud needs neither.

## What is kept

Audio is never kept. What is said on a call is written into its chat as text, and the timings of each turn (end of turn, speech-to-text, first sound back) are kept for the call's statistics.

## Not covered

- Approving by voice.
- Calls on the Apple Watch.
- The speech vendors' wire formats are pinned by tests against fakes; none had been run against the real service when this was written.
