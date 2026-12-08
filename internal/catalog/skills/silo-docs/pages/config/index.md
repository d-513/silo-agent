# Introduction

> Most of Silo is set up in Admin, in the browser. These pages are the reference behind it.

**You rarely need to edit a file.** Sign in as an admin and open **Admin → Settings**: every setting on these pages has a field there, in a category with a sentence about what it does, and a Save bar that covers them all. Keys, models, sign-in, mail, the network filter: all of it is set up in the browser.

![Admin → Settings → Models in the console: each job on the left, joined by a line to the provider that serves it](../../../../assets/docs/admin-models.png)

The pages in this section are the **reference** behind those forms. Reach for them to look up what a setting does or what its default is, to set Silo up from a file or the environment (a container, SiloOS's cloud-init, a deployment tool), or to fix a setting Admin cannot reach.

## Where settings come from

Silo reads its settings in this order, and a later source wins:

1. **The defaults** built into the control plane.
2. **`SILO_DEFAULT_*` environment variables**: defaults the machine gives. [Below](#defaults-from-the-machine).
3. **`silo.yaml`** in the control plane's working directory (the repository root in development, `/var/lib/silo` in the container images).
4. **`SILO_*` environment variables.**

**Admin → Settings writes `silo.yaml`**, and nothing else. It has a `silo.yaml` page that shows the whole file and edits it as text. A setting fixed by an environment variable is shown in Admin as locked, with a note saying so, because the variable would win anyway.

So pick one place per setting: Admin for what you will change, the environment for what a deployment fixes (the database, the first admin, the public address).

## Environment variables

A key's variable is `SILO_` followed by the key in capitals, with each `.` written as two underscores:

```sh
SILO_PROVIDERS__OPENROUTER__API_KEY=sk-or-…   # providers.openrouter.api_key
SILO_MAIL__DOMAIN=bots.example.com             # mail.domain
```

A setting that holds a list of names takes them comma-separated (`SILO_AUTOENABLE_CONNECTORS=lightpanda,fal_ai`). The few lists of objects (`context.windows`, `thinking.levels`, `egress.feeds`) can only be set in YAML.

## Defaults from the machine

A variable that starts `SILO_DEFAULT_` gives a setting its **default** on that machine and no more: it takes the built-in default's place, and `silo.yaml`, so Admin, still changes it. The rest of the name is the same as above.

```sh
SILO_DEFAULT_EMBEDDING_MODEL=siloembed/granite-embedding-97m-multilingual-r2
SILO_EMBEDDING_MODEL=openai/text-embedding-3-small   # this one would win, and lock the field
```

Admin marks such a setting **machine default** and leaves it editable. Emptying one that picks a model (its **None** row) is kept as an empty line in `silo.yaml`, since taking the line out would bring the default back.

It is for whoever builds the machine, where a plain `SILO_*` variable would take the choice away from the operator. SiloOS names [the embedder it runs](../../pages/config/models.md#the-silo-embedder) this way.

## What needs a restart

Almost everything applies as soon as it is saved. These do not, and Admin marks them: `http_addr`, `worker_addr`, `data_dir`, `database_url`, `docker_host`, `bootstrap.*` and the call ports (`voice.webrtc.udp_port`, `tcp_port`, `public_ips`).

## The first five

What a new installation needs before anything else. Only the database and the first admin have to be set outside Admin, because Admin needs both to open.

| Setting | What it is |
| --- | --- |
| `database_url` | Postgres 17 with pgvector. |
| `bootstrap.*` | The first admin. It acts only while no enabled admin exists. See [Sign-in](../../pages/config/sign-in.md). |
| `public_url` | The address people open. Sign-in, OAuth callbacks and cookies depend on it. |
| `providers.<id>.api_key` | A model provider's key, under **Admin → Settings → Models → Providers**. See [Models and providers](../../pages/config/models.md). |
| `models` and `model` | The text models people may pick, and the default. No model is built in. |

## Every page

- [A full example](../../pages/config/example.md): Every setting filled in, as silo.yaml and as an .env file.
- [Every setting](../../pages/config/reference.md): Every key with its default, in one table per Admin category.

| Page | What it covers |
| --- | --- |
| [Models and providers](../../pages/config/models.md) | Providers and their keys, the allowlists, which model does which job, fast mode, decision models, a Claude subscription, images |
| [Voice and calls](../../pages/config/voice.md) | Dictation, Read aloud, calls and the talker |
| [Sign-in](../../pages/config/sign-in.md) | The first admin, invites, two-factor, a reverse proxy, single sign-on |
| [Domains and HTTPS](../../pages/config/domains.md) | The content domain for tunnels, apps and shares, and certificates through Caddy |
| [Mail](../../pages/config/mail.md) | Every Bot's receive-only address |
| [Network](../../pages/config/network.md) | The network filter between Bots and the internet, and what the control plane itself may reach |
| [Containers](../../pages/config/containers.md) | Images and updates, a Bot machine's limits, and running the control plane in a container |
| [Search and reading](../../pages/config/search.md) | The web search engine and the page reader |
| [A Bot's work](../../pages/config/work.md) | Memory, Knowledge, Changes, artifacts, how long a run may grow |
| [Rules and the filter](../../pages/config/rules.md) | The operator's policies, the output filter and the audit log |
| [Connectors and drives](../../pages/config/connectors.md) | Connector variables, connectors on every new Bot, drive providers |

## What is not in the settings

- **The libraries** of connectors and skills are in Postgres and `data/skills/`, edited under Admin → Connectors Library and Admin → Skills Library.
- **People, sessions, invite links and two-factor secrets** are in Postgres, under Admin → Users.
- **Everything a Bot has**: its chats, secrets, rules, memories and its machine's id are in Postgres; its workspace, artifacts and change history under `data/bots/<id>`.
- **A chat's model**, when someone picks one other than the Bot's default, is stored with the chat.
