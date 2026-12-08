# From source

> Build Silo from the repository. For working on Silo itself, not for running it.

**Caution: Development only.**

A build from source is for working on Silo. It is not a recommended way to run it: it is a dev build that runs images you built yourself, nothing updates it, and it carries none of the defaults a release ships with. To run Silo, use [SiloOS](../../pages/install/siloos.md) or [Podman](../../pages/install/podman.md).

## What you need

- Go 1.26 or newer and a C toolchain. The control plane builds with cgo.
- pnpm and Node 22 or newer, for the console.
- Podman with your user's socket on, and `podman compose`.
- `make`.
- `libopus`, if you want voice calls. Without it everything else runs.

## Build and run

1. **Get the code and its dependencies.** This also writes `silo.yaml` from the example.

   ```sh
   git clone https://github.com/d-513/silo-agent
   cd silo-agent
   make install
   ```

2. **Edit `silo.yaml`.** Name the first admin with `bootstrap.email` and `bootstrap.password`. The example's `public_url` is the dev server's address; to run the built binary as in step 5, set it to `http://localhost:8080`. Models and providers are added in the console afterwards.

3. **Start Postgres and the dev services.**

   ```sh
   make db-up
   ```

4. **Build the images**: the Bot's machine and the sidecars. A source build runs these, tagged `localhost/silo-*:dev`, and never pulls a published one.

   ```sh
   make images
   ```

5. **Build the control plane with the console inside**, then run it.

   ```sh
   make build-cp-ui
   ./build/bin/silo
   ```

   The console is at `http://localhost:8080`.

## Working on it

To change Silo, run the control plane and the console's dev server side by side instead of step 5:

```sh
make dev
```

That opens a tmux session with both, rebuilding as files change, and the console at `http://localhost:5173`. `make help` lists every target, and [`docs/DEVELOPMENT.md`](https://github.com/d-513/silo-agent/blob/master/docs/DEVELOPMENT.md) in the repository has the rest: the dev loop, the tests, and what to rebuild after each kind of change.

## After it starts

[Getting started](../../pages/setup/getting-started.md) walks through the first sign-in, a model provider and the first Bot.
