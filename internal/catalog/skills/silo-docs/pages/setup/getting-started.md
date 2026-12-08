# Getting started

> What to set up in the console once Silo is running, from the first sign-in to the first Bot.

Silo is installed and answering. Everything from here is done in the browser, in **Admin**, which opens by itself at the first admin's first sign-in. No model is built in, so a new installation can do nothing until you add a provider: that is the one step you cannot skip.

1. **Sign in as the first admin.**

**SiloOS**

   The machine's console shows the address and a generated first admin. Open `https://<address>`; the browser warns once, because the certificate is Silo's own until there is a domain.
**Container**

   Open your `SILO_PUBLIC_URL` and sign in with `SILO_BOOTSTRAP__EMAIL` and `SILO_BOOTSTRAP__PASSWORD`. Those two settings act only while no admin exists, so they do nothing after this.

   Then open **Account** (your email at the foot of the sidebar), change the password, and turn on two-factor.

2. **Check the public address.** **Admin → Settings → Server → Public URL** is the address people open: sign-in, OAuth callbacks, cookies and every link Silo hands out depend on it. If it is shown locked, the environment sets it (`SILO_PUBLIC_URL`). On SiloOS, setting it to a domain whose DNS points at the machine gets that domain a certificate within seconds; see [Network](../../pages/setup/network.md).

3. **Add a model provider.** **Admin → Settings → Models → Providers** lists every provider Silo speaks to, with what each can do. Open one and paste its key, or sign in for a ChatGPT or Claude plan, then press **List models**: it asks the provider what your key can call, and **Add** allows a model.

   One key goes a long way: OpenRouter serves every kind of model Silo uses. A self-hosted server is `local`, with its address.

4. **Pick a model for each job.** **Models → Jobs** shows every job (the chat, titles, memory, the approval gate, voice, images) and the provider that serves it. Press a job to pick its model; one that is not allowed yet is allowed as you pick it. Save with **Save changes** (Ctrl+S).

   ![Admin → Settings → Models → Jobs: each job on the left, joined by a line to the provider that serves it](../../../../assets/docs/admin-models.png)

   What matters first:

   | Job | Why |
   | --- | --- |
   | **Chat** | Replies fail until it is set. |
   | **Embeddings** | Memories and Knowledge wait without it. |
   | **Titles**, **Memory** | A cheap, quick model is enough; they follow Chat until you pick one. |
   | **Auto-approval**, **Output filter** | The judges of rules set to Auto and Check. A cheap model, or a decision model. |
   | **Dictation**, **Speaks** | Without them the mic, Read aloud and calls are hidden. |

5. **Make your first Bot.** Press **+** beside **Bots** in the sidebar. Give it a name and a crest, and leave **Start with a short interview** on: the Bot asks what you want help with, offers what to connect, and how proactive to be. **Create Bot**, then say hello. The first message starts its machine, which takes a minute the first time while its image is fetched.

6. **Bring people in.** **Admin → Users → Invite someone → Make invite link**, and pass the link on: Silo sends no mail. A link works once, for 7 days. A Workspace's admins can also invite people to their Workspace from its **People** tab (the gear beside the Workspace's name).

## Then, when you need them

| To | Go to | Guide |
| --- | --- | --- |
| Give Bots your tools: GitHub, Linear, Notion, any MCP server | The Workspace's **Connectors** tab | [Integrations](https://silo-agent.org/integrations/#connectors) |
| Let a Bot answer in Slack, Teams, Telegram, WhatsApp… | The Bot's **Channels** | [Integrations](https://silo-agent.org/integrations/#channels) |
| Mount Google Drive, OneDrive, S3… | The Workspace's **Drives** tab | [Connectors and drives](../../pages/config/connectors.md) |
| Give every Bot a mail address | **Admin → Settings → Mail** | [Network](../../pages/setup/network.md#mail) |
| Tunnels, live apps and public links | **Admin → Settings → Tunnels & apps** | [Domains and HTTPS](../../pages/config/domains.md) |
| Calls with a Bot | **Admin → Settings → Voice & calls** | [Voice and calls](../../pages/config/voice.md) |
| Single sign-on | **Admin → Settings → Sign-in** | [Sign-in](../../pages/config/sign-in.md#single-sign-on) |
| Decide what Bots may do without asking | **Admin → Settings → Rules**, and each Bot's **Rules** | [Rules and approvals](../../pages/concepts/rules.md) |

Behind a reverse proxy? Read [Reverse proxy](../../pages/setup/reverse-proxy.md) before anyone else signs in: until the proxy is named, every visitor shares one sign-in limit.
