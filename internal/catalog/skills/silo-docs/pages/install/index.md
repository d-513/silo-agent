# Install

> The ways to run Silo. SiloOS or a Linux server with Podman is the recommended one.

Silo is one control plane, a Postgres database, and a container engine it makes the Bots' machines on.

**Tip: Recommended.**

Run Silo on **[SiloOS](../../pages/install/siloos.md)**, or on a **Linux server with [Podman](../../pages/install/podman.md)**. Both come with the network filter on and are updated from published images.

| | What you run | Use it when |
| --- | --- | --- |
| [SiloOS](../../pages/install/siloos.md) · recommended | A bootable image: the control plane, its database and HTTPS, updated as one piece | You can give Silo a VM or a machine of its own |
| [Podman](../../pages/install/podman.md) · recommended | The `silo` image and Postgres on rootless Podman | You have a Linux server and want Silo beside other things |
| [Docker](../../pages/install/docker.md) | The same on Docker, without the network filter | Docker is what the host already runs and you cannot add Podman |
| [From source](../../pages/install/source.md) · not recommended | A dev build from the repository, running images you build yourself | You are working on Silo itself. Development only |

**Caution.**

The network filter needs Podman. On Docker, Bots run without it.

## After it starts

The rest is done in the browser. [Getting started](../../pages/setup/getting-started.md) walks through it: the first sign-in, a model provider, the first Bot and the first people. [Network](../../pages/setup/network.md) lists the ports and DNS records Silo needs, and [Reverse proxy](../../pages/setup/reverse-proxy.md) puts HTTPS in front of a container.
