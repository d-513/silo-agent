# Silo Agent: the architecture and why

A token-conserving, multi-user, self-hosted agent for personal and team work.

Each **Bot** is one durable Linux container: a machine the agent works on, with a desktop the human can step into (a login, a captcha, "what is it doing?"). Bots share no state. A Workspace holds Bots and the people who use them.

This page is the shape of the system and the reasons for it. How each part works, and what must not break, is [AGENTS.md](../AGENTS.md).

## The verdict

The **Control Plane** (CP) owns policy, the agent loop, every model call and every secret. The Bot is an executor with a desktop. The container engine may be local or on another machine, and that must not change the Worker protocol: after create, the only CP ↔ Worker channel is ConnectRPC, dialed by the Worker.

## Stack

| Piece | Choice | Why |
|---|---|---|
| Control Plane | Go | one binary, the Docker API, Postgres, ConnectRPC |
| Worker (inside the Bot) | Go | the only process that talks to the CP; supervises local exec |
| Agent execution | Python inside the Bot | the model writes and runs Python; it does not own the loop |
| Frontend | pnpm + React + Tailwind + Vite | the console; an iOS client speaks the same API |
| Remote RPC | ConnectRPC + protobuf | CP ↔ UI and CP ↔ Worker (and the sidecars). Everything in a container dials out |
| Local tools bus | HTTP/JSON over a Unix socket | Python ↔ Worker, same container, never leaves the Bot |
| Database | Postgres 17 + pgvector, GORM | AutoMigrate, no repository layer |
| Operator config | Koanf: defaults → `silo.yaml` → `SILO_*` env | Admin → Settings writes `silo.yaml` |
| Product libraries | Postgres + `data/skills/` | the connector and skill libraries are rows and files, not YAML |
| Desktop | X11 (Xvfb + Openbox) | not Wayland |
| Remote desktop | x11vnc, tunnelled on the Worker session | no published VNC port, no CP dial-back |
| Supervisor in the Bot | fail-fast `start.sh` under `tini` | any desktop process dying exits the container; `unless-stopped` brings it back |

## Two hops, not one

```
Browser
  │  ConnectRPC (session) + VNC / console / call websockets (session)
  ▼
Control Plane                          Container engine (any host): create/start/stop/inspect/remove only
  │                                    injects SILO_CP_URL, SILO_BOT_TOKEN, SILO_BOT_ID
  │
  │  ConnectRPC  (Worker dials out, bot token)
  │  commands · results · GetSecret · CallTool · VNC bytes · console PTY · tunnels
  ▼
Go Worker
  │  HTTP/JSON  unix:///var/run/silo/worker.sock
  ▼
Python  (exec_python + generated tools.*)
```

There is no third path: no `exec`, no `cp`, no socket mounted into a Bot, no host-network assumption, no CP connecting to a port on the Bot. A remote engine is the same protocol with a different `SILO_CP_URL`. Volumes live where the container runs; the CP reads files by asking the Worker.

### CP ↔ Worker

```
service BotWorker {
  rpc Commands(stream CmdEvent) returns (stream Cmd);
  rpc GetSecret(SecretReq) returns (SecretRes);
  rpc CallTool(ToolReq) returns (ToolRes);
  rpc VNC(stream Frame) returns (stream Frame);
  rpc Console(stream ConsoleIO) returns (stream ConsoleIO);
  rpc Tunnel(stream TunnelFrame) returns (stream TunnelFrame);
}
```

One HTTP/2 connection carries several concurrent RPCs: `exec_python` stays open while the Python it runs calls `GetSecret`, which is a separate RPC that does not return until the rules (and perhaps a human) decide. VNC, the console and tunnels are streams the CP asks for on `Commands` and the Worker opens, so the Bot needs no inbound path.

When the Worker spawns Python or a shell it strips `SILO_BOT_TOKEN` and `SILO_CP_URL` from the child's environment. Children get the socket and `SILO_RUN_ID`.

### Python ↔ Worker

Same-container only, and it does not know the CP exists. HTTP/1.1 JSON on a Unix socket: not TCP (a published port would leak it), not ConnectRPC (connectors are dynamic, and the model reads these files). The one client is `silo_runtime`, shipped in the image, not generated:

| Method | Path | Body | Result |
|---|---|---|---|
| `POST` | `/v1/secrets/get` | `{name, run_id?}` | `{value}` or `{error}` |
| `POST` | `/v1/tools/call` | `{connector, action, args, run_id?}` | `{result}` or `{error}` |

There is no local auth: the container is the trust boundary and the CP's rules are the gate. The desktop actions from Python are a grant from the CP, then performed by the Worker, so typed text never travels to the CP.

### Why this split

ConnectRPC is the protocol for an untrusted network: auth, multiplexing, streams, a remote engine. The Unix socket keeps Python a few lines the model can read without seeing URLs, tokens or proto stubs. A Python Connect client in the box would teach every run how to speak to the CP the moment a token leaked into its environment.

## Secret masking

A stray `print` is a lesser failure than shipping a secret to the model provider on every turn, so the provider is treated like CI logs. Two maskers (`internal/masker`), one algorithm:

1. **Worker:** the values it handed to Python, applied to output and tool results before they go on the wire.
2. **Control Plane:** every secret of that Bot, connector tokens and the bot token, applied before anything is persisted or sent to a provider.

Each known value of 8 characters or more is replaced, along with its common encodings (base64, URL, JSON-escaped, hex), and registered the instant it is issued. A model can still exfiltrate a secret it holds; the network filter and surrogate secrets (AGENTS.md § Egress gateway) are the answer to that, not the masker.

## Who owns the agent loop

**The Control Plane.** The Worker is an executor and an event stream. Python is `exec_python` plus generated `tools.*`: the [code execution with MCP](https://www.anthropic.com/engineering/code-execution-with-mcp) pattern. The tool list the model sees stays short (the file tools, terminal, `exec_python`, the desktop, memory and the few that hand the human something); everything else is a `silo_runtime` function, and every call from either surface goes through the same rules, approvals and output filter (AGENTS.md § Tools are one engine).

## What Silo does not do

- Wayland.
- Run code on the host: one container per Bot, always.
- Put provider keys, OAuth tokens or connector credentials in a Bot.
- Run STDIO MCP servers in the Bot's box (each gets its own sidecar).
- `exec` / `cp` / a published VNC port as a control channel.
- Generated tools that call the CP, or a Python ConnectRPC client.
- Inline base64 images in tool text or the run log.
- Host the models.
