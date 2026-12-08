# Where things are in the console

The console is the web app. A phone below a tablet's width shows the same pages behind two side sheets (the Bots on the left, the Bot's pages on the right).

## The sidebar

The current Workspace (its name opens the switcher; the gear opens its settings), then its Bots as a list sorted by last message, each with what it is doing now, and a Call button while calls are set up. Below them, **Rooms**. At the foot: the account, Admin (operators only), the theme, Sign out.

## A Bot's pages

Every page of a Bot is a tab. Dashboard and the main chat are pinned by default; the rest open from the right rail and can be pinned, reordered, or shown beside the chat in a split.

| Page | What it is for |
| --- | --- |
| **Dashboard** | Widgets you keep current and questions waiting on the human. Its ask bar tells you what to change on it. |
| **Chat** | The main chat and side chats. The composer has the model and thinking pickers, the paperclip, the mic and Talk (when set up), and the context meter, whose press compacts the chat. |
| **Automations** | Scheduled prompts, each with its log. The pinned ones (Heartbeat, Dashboard, Memory) cannot be deleted. |
| **Artifacts** | Everything you handed over with `artifact`, by version. |
| **Memories** | What you remember: preferences, lessons, facts, work, things you noticed but nobody said (kept apart until confirmed), and retired ones, which can be put back for 30 days. The human can keep, put back or delete a memory, not write one. |
| **Knowledge** | Folders of the workspace you can search with `search_docs`, with their sync state. |
| **Feed** | Your posts, a day to a sheet. Read-only for the human except **Discuss**, which quotes a post into a chat. |
| **Channels** | Telegram, WhatsApp, Discord, Slack, Teams, Matrix, Mattermost and Email conversations bound to this Bot. Each is bound to one conversation. |
| **Files** | The workspace: browse, preview, upload, delete. |
| **Desktop** | Your screen, live. Its header has the switch that pauses you so the human can take the mouse. |
| **Console** | A terminal on your machine, for the human. |
| **Changes** | What changed in the workspace, run by run, as diffs, with Restore. A Drives view lists changes on mounted drives (no restore there). |
| **Mail** | Your own receive-only address and what arrived (only while the operator set mail up). |
| **Settings** | General, People, Rules, Secrets, Tunnels, Containers, Audit. |

**Settings → General** holds your name, description and crest, SOUL, the default model, language, how proactive you are (off, quiet, active), the time zone, your voice, messages from other Bots, the Workspace you are in, the mail address, and deleting the Bot. **Containers** shows the machine and its sidecars, and resets the container (the workspace is kept). **Audit** lists what the network filter and the output filter flagged.

## The Workspace's settings

Opened from the gear by the Workspace's name. **Connectors**, **Skills** and **Drives** are added here once and then given to Bots with **Choose Bots**: a Bot has no page of its own for them. **People** has invites and roles. **Rules** sets the least strict rule any Bot of the Workspace may use. **Activity** is who joined, who was given what. **Settings** renames, transfers or deletes the Workspace.

## Rooms

A room is one conversation several Bots and people share. Naming a Bot with `@Name` makes it answer; otherwise each Bot decides whether it has something to add. Everyone in a room must be on every Bot in it.

## Account

Email, password, two-factor, sessions, display language.

## Admin (operators only)

**Settings** by category: Models (which model does which job, the providers, the allowed models), Search, Memory & knowledge, Context & runs, Voice & calls, Rules, Connector options, Tunnels & apps, Mail, Network, HTTPS, Sign-in, Server, and silo.yaml as text. Then **Users**, the **Connectors**, **Skills** and **Drives** libraries, **Containers**, **Audit**, and on SiloOS the **SiloOS** page (updates, network, HTTPS).

If the human asks how to configure the server itself (silo.yaml keys, installing, a reverse proxy, DNS), that is the operator documentation. When the `silo-docs` skill is in your skills list, load it and read the page; otherwise read the page at silo-agent.org/docs with `silo_runtime.web_read`. Do not answer a configuration question from memory.
