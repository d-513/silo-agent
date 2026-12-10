# Testing

Three tiers, one rule: the default suite is deterministic and self-cleaning, and
it tests **features through public seams**, not private helpers. Live model
calls, real channels, and MCP providers only ever run in the opt-in integration
tier.

## Commands

```sh
make test            # everything: unit, feature, and the real-container tier
make test-fast       # same but skips Podman (SILO_SKIP_CONTAINERS=1)
make test-containers # only the real Bot-image tests; fails if Podman is missing
make test-integration # Go client against a running CP (SILO_INTEGRATION=1)
make e2e             # Playwright against a running `make dev` stack
```

`make test` does not use `go test ./...` — that walks `data/`, where a
container-owned Chromium profile can be unreadable from the host.

**Speed.** `make test`/`test-fast` run `scripts/gotest.sh`: `internal/app`
(~400 feature tests, each a whole control plane) is split across `SHARDS`
(default 8) `go test` processes beside the other packages. Its tests share
package globals (the dummy provider's scripts), so they never use
`t.Parallel`; separate processes do not share them. A shard skips
`TestMain`'s container sweep (`SILO_TEST_SHARD`); the script sweeps once
before and after. `dbtest.New` pools migrated schemas per process and empties
one (TRUNCATE, run-time tables dropped) for the next test instead of migrating
again; a schema whose columns or indexes a test changed is dropped, and pooled
schemas older than an hour are dropped by the next run. The harness lowers the
scrypt cost (`auth.UseTestHashing`, from `apptest`'s `init`). A plain
`go test ./internal/app` still works, serially.

## Tiers

### 1. Unit tests (pure packages)
No network, Docker, display, or model. They cover parsing, authorization
decisions, path validation, masking, archive safety, prompt/section splitting,
provider request encoding, and the worker's own filesystem logic. Each package
is expected to test behaviour and boundaries, not one method per file.

### 2. Feature tests (`internal/app`, deterministic)
The control plane is driven through its real ConnectRPC API on an in-process
h2c listener, with its own throwaway Postgres schema (`internal/db/dbtest`, needs `make db-up`), a temp data dir, and a **DummyLLM**
provider. No tokens are spent.

- `internal/llm/dummy` is a scripted model. A prompt containing `Test_NN_Input`
  yields `Test_NN_Output`; register multi-turn tool flows with
  `dummy.Script("Test_NN", dummy.Turn{...})`. The provider is stateless: it
  derives the current turn from the assistant messages already in the request,
  so a tool call followed by its result replays exactly.
- `internal/apptest` is the harness: `apptest.New(t)` gives you `H.Client`
  (signed-in UI client), `H.DB`, `H.Fake` (fake Docker host), and helpers like
  `CreateBot`, `FirstChat`, `Send`, `WaitRun`, `WaitApproval`.
- `H.StartWorker(botID)` launches the **real `cmd/silo-worker` subprocess**
  against the harness CP over h2c. File/terminal/Python tools exercise the real
  worker without a container and tear down completely with the test.
- `H.WorkerClient(botID)` is a BotWorker RPC client authenticated as the Bot, so
  `CallTool`, `GetSecret`, and the approval gates are tested through the exact
  RPC the container worker uses.
- Connectors are real too: HTTP MCP connectors point at an in-process
  streamable-HTTP MCP server, and `apptest.WithStdioBridge()` runs the actual
  `cmd/silo-mcp-bridge` process with the env the CP put on the sidecar spec.
  The bridge spawns this test binary as its MCP child (`SILO_MCP_HELPER=echo`),
  so the full attach → authorize → `CallTool` → detach path is covered without
  Docker.
- `config.FromYAML` loads a deterministic config that ignores `SILO_*` env, so
  a stray shell variable cannot perturb a test.

### 3. Container tests (`internal/app`, real Podman)
Same API path, but with a real `dockerx.Engine`, the real `localhost/silo-bot:dev`
image, and a worker inside the box dialing the CP through
`host.containers.internal`. They boot a bot, wait for its heartbeat, round-trip
a tool, and assert lifecycle semantics.

Residue is engineered away:

- Bot ids are prefixed `zztest-`; cleanup only ever touches `silo-zztest-*` and
  `silo-mcp-zztest-*`. A developer's real Bots are never candidates.
- Each test uses a temp `data_dir`; cleanup removes it with
  `podman unshare rm -rf` so root-owned files (the Chromium profile start.sh
  chowns) disappear too.
- `TestMain` sweeps leftover `zztest` containers before and after the run, so an
  interrupted test cannot leak a box.

Container tests skip when Podman or the image is missing. Set
`SILO_REQUIRE_CONTAINERS=1` (what `make test-containers` does) to fail instead.
Run `make images` first.

### 4. Integration tests (real tokens, opt-in)
These use the developer's own `silo.yaml` — real provider keys, real tools,
channels, and MCP — so they cost money. They never gate `make test`.

- **Go client**: `test/integration/client_test.go` signs in over ConnectRPC,
  creates a Bot, sends a message, and streams the reply. Requires a running CP:
  `SILO_INTEGRATION=1 SILO_CP_URL=http://localhost:8080 make test-integration`.
- **Playwright**: `web/e2e/` drives the real UI. It assumes the stack is already
  running (`make dev`) and does not start servers itself. Credentials come from
  `SILO_BOOTSTRAP_EMAIL` / `SILO_BOOTSTRAP_PASSWORD` (defaults match
  `silo.yaml.example`); the base URL is `SILO_E2E_URL` (default
  `http://localhost:5173`). First run: `pnpm --dir web run e2e:install`.

## Writing a test

- Reach for a **feature test** first: drive `H.Client` (or call a handler
  through the same API the UI uses). If a test needs a private helper to pass,
  that is usually a missing seam, not a reason to white-box.
- Use `dummy.Script` to describe the model's turns (text, reasoning, tool
  calls). Reset with `dummy.Reset()` when a test registers scenarios.
- Reserve real network/MCP expectations for the integration tier.
- Keep every test hermetic: temp dirs, in-memory DB, no shared global state.

#### On macOS (podman machine)

The default socket is the Linux path `/run/user/1000/podman/podman.sock`. On a
Mac, point `DOCKER_HOST` at the machine's socket or the container tests fail
with "Cannot connect to the Docker daemon":

```sh
export DOCKER_HOST=unix://$(podman machine inspect --format '{{.ConnectionInfo.PodmanSocket.Path}}')
go test ./internal/app/ -run 'TestContainer'
```

#### Worker tests in the bot image

Some worker tests need the image's tools (pdftotext, pandoc, tesseract, python3
with PIL/reportlab) and skip on a host without them: the PDF, Word and OCR
extraction tests in `cmd/silo-worker`. Run them for real inside the image by
cross-compiling the test binary and mounting it (use `GOARCH=amd64` on an Intel
machine):

```sh
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go test -c -o /tmp/worker.test ./cmd/silo-worker
podman run --rm -v /tmp/worker.test:/worker.test:ro localhost/silo-bot:dev \
  /worker.test -test.run 'Extract|Walk|OCR' -test.v
```

`TestContainerKnowledgeAllFormats` (container tier) covers the same tools end
to end: markdown, docx, a text PDF, a scanned PDF and a PNG are indexed in a
real box and found through `SearchKnowledge`.

## iOS

| Command | Does |
| --- | --- |
| `swift test --package-path ios/SiloClient` | `Logic/`: the ports of the web's pure code |
| `xcodebuild -project ios/silo-agent.xcodeproj -scheme MyApp -destination 'platform=iOS Simulator,id=<iOS 27 sim>' build` | The app and both extensions |
| `xcodebuild -project ios/silo-agent.xcodeproj -scheme MyApp -destination 'generic/platform=iOS' -configuration Release CODE_SIGNING_ALLOWED=NO build` | The device build, the only one that compiles CallKit (`CallSystem` is behind `targetEnvironment(simulator)`) |

**On a phone:** pick it in Xcode and Run. Every bundle ID and the App Group hang off one project setting, `SILO_ID_PREFIX` (`org.siloagent`; the group is `group.$(SILO_ID_PREFIX).silo`), signed automatically by the project's team. Another Apple account cannot register those IDs: it sets its own team and its own prefix (Xcode's build settings, or `SILO_ID_PREFIX=… DEVELOPMENT_TEAM=…` on `xcodebuild` with `-allowProvisioningUpdates`). Apple refuses any ID under Xcode's `devplaceholder.` prefix. From a Nix shell, run `xcodebuild` as `env -u LIBRARY_PATH xcodebuild …`.

DEBUG builds sign in and open a screen from the environment, so a build can be checked without tapping. Set these as `SIMCTL_CHILD_<name>` on `xcrun simctl launch`, then `xcrun simctl io <sim> screenshot x.png`:

| Variable | Effect |
| --- | --- |
| `SILO_DEV_EMAIL`, `SILO_DEV_PASSWORD`, `SILO_DEV_SERVER` | Sign in (the login is `bootstrap.*` in `silo.yaml`); notifications are not asked for |
| `SILO_DEV_BOT=<index>` | Select that Bot. Without it `SILO_DEV_PATH` does nothing |
| `SILO_DEV_PATH=<steps>` | Comma-separated: any `BotTab`, `chat:<n>`, `new`, `sidebar`, `rail` (the right sheet; `machine` is the old name), `workspace`, `space:<tab>`, `settings-list`, `call`, `bar`, `gallery` (every widget and Live Activity view, in the app), `link:<silo url>` (a link in a running app), `call-test` (a real call in a throwaway chat, which it deletes: it stops the engine behind the call's back, fakes an interruption with and without a mute, then the Bot says one line, a few cents; each step logs under `silo-test`) |
| `SILO_DEV_LINK=<silo url>` | A link at a cold start, before the session is back |
| `SILO_DEV_MIC=1` | Use the microphone in the simulator. Off by default because voice I/O aborts the app when the Mac has not given the Simulator its microphone, and that cannot be caught; the Bot is heard either way |

A `call` step leaves its chat behind; `call-test` does not.

**What a simulator cannot show:** CallKit, the proximity sensor, the route picker on real hardware, and the echo canceller. `simctl openurl` stops at a system "Open in Silo?" prompt, so links are tested with `link:` and `SILO_DEV_LINK`. `simctl io screenshot` does not draw the Dynamic Island: a Live Activity is confirmed from SpringBoard's log (`SystemAperture:activity:<id>`), and its views in `gallery`.

## Environment knobs

| Variable | Effect |
| --- | --- |
| `SILO_SKIP_CONTAINERS=1` | Skip the container tier |
| `SILO_REQUIRE_CONTAINERS=1` | Fail (not skip) when Podman/image is missing |
| `SILO_BOT_IMAGE` | Bot image the container tier boots |
| `SILO_INTEGRATION=1` | Enable the Go client integration tests |
| `SILO_CP_URL` | Control plane URL for integration tests |
| `SILO_BOOTSTRAP_EMAIL` / `SILO_BOOTSTRAP_PASSWORD` | Integration sign-in |
| `SILO_E2E_URL` | Playwright base URL |
| `SILO_LIVE_OPENROUTER_KEY` | With `-tags live`, runs `TestLiveOpenRouterCachesClaude` (`internal/llm`): three real requests that must hit Claude's prompt cache through OpenRouter. Run it after changing how requests are built or marked; `SILO_LIVE_MODEL` picks the model |
| `SILO_SEARCH_LIVE` | `SILO_SEARCH_LIVE=1 go test ./internal/search -run 'TestLive$' -v` runs two real searches through the Built-in Scraper and fails when one is not answered; `-run TestLiveSources` asks every default source once on its own and fails for each that brings nothing (a whole search hides a dead source behind the others); `-run TestFingerprint` checks the client still looks like the Chrome it claims to be. `SILO_SEARCH_ONLY=yahoo,brave` asks named sources, `SILO_SEARCH_DUMP=<dir>` saves the pages. They leave from this address and spend the same sites' patience as the running control plane: by hand, after touching a source or when search seems thin, never in a loop |
| `SILO_EMBED_URL` | `SILO_EMBED_URL=http://127.0.0.1:18089/v1 go test ./internal/llm -run TestSiloEmbedderLive -v` asks a running Silo Embedder (`make embed-image`, then `podman run --rm -d -p 127.0.0.1:18089:8080 localhost/silo-embed:dev`) for real embeddings through the `siloembed` provider: its one model, vectors padded to the stored width, Polish, German and English questions each finding their sentence, and a text longer than the server's context. Run it after moving a pin in `images/embed/Containerfile` |
| `SILO_READER_LIVE` | `SILO_READER_LIVE=1 go test ./internal/reader -run 'TestLive$' -v` reads six real pages with the page reader (an article, a docs page, a GitHub repository, a YouTube video with captions, an arXiv abstract, a listing) and prints what came back. `SILO_READER_URLS` (comma-separated) reads other addresses, `SILO_READER_QUERY` asks them a question. It leaves from this address: run it by hand after touching extraction or a site handler, never in a loop |
| (none) | With `-tags live`, `go test -tags live ./internal/llm -run TestLiveClaudeInstall -v` downloads the real Claude Code from npm (about 190 MB) and runs its `--version`. Run it after touching the installer (`internal/llm/claude_install.go`), by hand |
| `SILO_CLAUDE_DIR` | With `-tags live`, runs `TestLiveClaude` (`internal/llm`) against the real Claude Code binary: a tool loop, a run that ends on its tools, a resumed session and a re-seeded one, on Haiku. The value is a signed-in provider directory (`data/claude` once you have signed in under Admin); `SILO_CLAUDE_BIN` names the binary (`build/claude/package/claude` after `make claude-bin`), `SILO_CLAUDE_MODEL` the model. Run it after touching the launch flags or the wire, and on a new Claude Code release. The same variables run `TestLiveCompact` (`internal/app`: the compaction prompt on a real model; `SILO_LIVE_MODEL` + `SILO_LIVE_KEY` pick another provider) and `TestLiveClaudeKnowsItsMachine` |
