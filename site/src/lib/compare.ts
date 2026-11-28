// The comparison page's facts: Silo beside five other agents, row by row.
// Silo's numbers are read from the repository like the Integrations page's;
// what is said of the others was read off each one's own pages on CHECKED
// (the links in SOURCES). A cell says what a product does by default, and a
// row we could not find documented says so instead of guessing. When one of
// them changes, change its cell and the date.
import { channels, connectors, drives } from "./integrations.ts";
import { providers } from "./providers.ts";

export const CHECKED = "28 November 2026";

/** yes: there by default. part: optional, narrower, or on some plans.
 *  no: not there. unknown: its pages do not say. */
export type Mark = "yes" | "part" | "no" | "unknown";
export type Cell = [Mark, string];

export const PRODUCTS = [
  { id: "silo", name: "Silo", by: "Self-hosted, open source" },
  { id: "hermes", name: "Hermes Agent", by: "Nous Research" },
  { id: "openclaw", name: "OpenClaw", by: "OpenClaw Foundation" },
  { id: "grokbot", name: "Grok Bot", by: "SpaceXAI" },
  { id: "muse", name: "Muse", by: "Meta" },
  { id: "openbot", name: "OpenBot", by: "Synthetify Labs" },
] as const;

export interface Row {
  what: string;
  /** One line under the row's name: what the question is. */
  why?: string;
  /** In the order of PRODUCTS. */
  cells: [Cell, Cell, Cell, Cell, Cell, Cell];
}

export const GROUPS: { id: string; title: string; text: string; rows: Row[] }[] = [
  {
    id: "lives",
    title: "Hosting and cost",
    text: "Whose computer the agent runs on, and what you pay for it.",
    rows: [
      {
        what: "Hosting",
        cells: [
          ["yes", "Your server. Linux with Podman or Docker, or SiloOS: a bootable image that runs Silo and updates itself."],
          ["yes", "Your machine, a small VPS, or cloud sandboxes that sleep when idle."],
          ["yes", "Your machine or server: macOS, Linux, Windows."],
          ["no", "SpaceXAI's cloud. It cannot be self-hosted."],
          ["no", "Meta's cloud. It cannot be self-hosted."],
          ["yes", "Your computer, a server of yours, or one they host."],
        ],
      },
      {
        what: "Licence",
        cells: [
          ["yes", "Open source, MIT."],
          ["yes", "Open source, MIT."],
          ["yes", "Open source, MIT, held by a non-profit foundation."],
          ["no", "Closed."],
          ["no", "Closed."],
          ["part", "Source available. Its licence forbids commercial use without a paid one."],
        ],
      },
      {
        what: "Price",
        why: "Besides what the models cost.",
        cells: [
          ["yes", "Free, for any use."],
          ["yes", "Free, for any use."],
          ["yes", "Free, for any use."],
          ["part", "$30, $100 or $200 a month, usage included. Teams by quote."],
          ["yes", "A free tier, then $20 or $100 a month, usage included."],
          ["part", "Free for personal use. A business pays from €10 a person a month."],
        ],
      },
      {
        what: "Models",
        cells: [
          ["yes", `${providers.length} providers and your own server's models, with a model for each job: chat, titles, memory, the filter, voice, images.`],
          ["yes", "Nearly any provider, local models, and Nous Portal's catalogue behind one login."],
          ["yes", "Nearly any provider and local models."],
          ["no", "Chosen for you. You do not pick a model."],
          ["no", "Meta's own Muse Spark."],
          ["yes", "It drives other agents (Codex, Claude Code, Gemini and more), and local models."],
        ],
      },
      {
        what: "Subscription sign-in",
        why: "ChatGPT or Claude, in place of a key.",
        cells: [
          ["yes", "ChatGPT through the sign-in OpenAI documents for it. Claude through the Claude Code program, which Silo starts with every tool of its own off. For your own use."],
          ["part", "ChatGPT sign-in. Claude only on a Max plan with extra usage credits bought."],
          ["yes", "A Claude Code login on the same host, and ChatGPT or Codex sign-in."],
          ["no", "Its own usage only."],
          ["no", "Its own usage only."],
          ["yes", "Its purpose: it runs the agents your plans come with."],
        ],
      },
    ],
  },
  {
    id: "wrong",
    title: "Security",
    text: "An agent that reads the web will be told to do something it should not. What stands in the way.",
    rows: [
      {
        what: "Isolation",
        why: "Where commands run.",
        cells: [
          ["yes", "Every Bot in its own container, always. There is no mode that runs on the host."],
          ["part", "On your machine, as your user, by default. The Docker option moves commands into one shared container that runs as root with the network open; the agent stays on the host."],
          ["part", "On the host by default, with no prompts. A sandbox means installing Docker, setting a mode and building an image, and its docs call it not a perfect boundary."],
          ["part", "A cloud computer, one shared by all your Bots. Its docs say Bots are not a security boundary."],
          ["yes", "A virtual machine for each person, in Meta's cloud. Meta can open it when it sees the need."],
          ["no", "Under your own user account, with full access and no prompts after a first consent. One mode limits where files are written, not what is read."],
        ],
      },
      {
        what: "Separation between agents",
        why: "Two agents, one owner.",
        cells: [
          ["yes", "Each Bot has its own container, files, memory, secrets, rules and network. One cannot read another."],
          ["part", "Profiles split config, memory and skills. They share one user, one gateway and, by its docs, the host's files and network."],
          ["part", "Agents get separate workspaces inside one trust boundary. Its docs send mixed trust to separate gateways or hosts."],
          ["no", "One computer for all your Bots. Its docs: do not use separate Bots as a security boundary."],
          ["no", "One agent for each person."],
          ["no", "Every agent runs as the same user, with access to the others' files."],
        ],
      },
      {
        what: "Credentials",
        why: "Model keys, sign-ins, tokens.",
        cells: [
          ["yes", "None in the container: they stay on the control plane. A secret has a rule of its own, and can be a stand-in the gateway swaps for the real value only toward the hosts you list."],
          ["part", "Keys sit in a file its shell can read. An optional proxy keeps them out of a Docker sandbox, for traffic that goes through it."],
          ["no", "Setup saves keys as plain text under its home folder, where its commands also run."],
          ["part", "A vault hides your passwords. Browser sessions and command-line logins sit on the computer every Bot shares."],
          ["yes", "A credentials store. The model does not see passwords."],
          ["part", "The system keychain. Agents run as the same user, and vault API keys are readable by every agent."],
        ],
      },
      {
        what: "Permissions",
        cells: [
          ["yes", "Allow, Auto, Ask or Deny for each action of each tool and connector, with floors the operator and the workspace set. Auto asks a judge model, and falls back to asking you."],
          ["part", "Risky shell commands are rated by a model and asked about. No rule per tool, and inside a container the checks are skipped."],
          ["part", "Allow and deny lists per tool. As installed, commands run without asking."],
          ["yes", "A review model checks risky actions, with up to 40 rules you write in words. You can switch it off."],
          ["yes", "A second agent, Sentinel, must grant every action. Purchases always ask."],
          ["part", "Three modes for a whole agent: workspace only, ask first, full access."],
        ],
      },
      {
        what: "Prompt-injection defence",
        why: "What it reads, judged.",
        cells: [
          ["yes", "A filter model reads tool results before the Bot does: passed, framed as untrusted, or withheld. A rule per action says which, and code cannot hide the warning."],
          ["part", "Pattern scans on context files, memory writes and skills. Not on tool results in general."],
          ["part", "Outside content is wrapped and marked. Its docs call the problem unsolved and advise the strongest model."],
          ["part", "The reviewer does not count text from a page or a mail as your request."],
          ["yes", "Outside data is labelled untrusted and classifiers look for injection. Meta calls the problem open."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Network filtering",
        cells: [
          ["yes", "One gateway for every Bot and every local MCP server: TLS opened, threat lists, your LAN refused, leaks and odd traffic flagged, all of it in an audit."],
          ["part", "Off by default. An optional proxy for the Docker backend, which its docs say raw sockets get around."],
          ["part", "Nothing as installed. A sandbox starts with no network at all, which also stops package installs."],
          ["part", "Enterprise only. Every other plan allows all destinations."],
          ["yes", "Sentinel governs every network request."],
          ["no", "None documented."],
        ],
      },
      {
        what: "MCP server isolation",
        why: "Where a local server runs.",
        cells: [
          ["yes", "Each one in a container of its own, per Bot, behind the network filter. Never in the Bot's machine or on your host."],
          ["no", "A process on your host, started with a filtered environment."],
          ["no", "On the host. Plugins run inside the gateway and are to be treated as trusted code."],
          ["unknown", "Not documented."],
          ["no", "You cannot add one of your own."],
          ["unknown", "Not documented."],
        ],
      },
      {
        what: "Change tracking",
        cells: [
          ["yes", "Every change in the workspace as a diff, whoever made it (a tool, a script, you), tied to its run, with restore from the console. Writes to drives are journaled."],
          ["part", "Checkpoints with diff and rollback, from slash commands. Off by default, and not with the container backends."],
          ["part", "A diff of each session's changes in the web UI. No restore."],
          ["no", "Reset or recover the whole computer."],
          ["part", "The VM is backed up and can be restored. No diffs."],
          ["no", "Its advice is to keep backups."],
        ],
      },
      {
        what: "Audit and run history",
        cells: [
          ["yes", "Every run with its tool calls, approvals, filter verdicts and tokens, and an audit of what the network filter blocked and flagged."],
          ["part", "Sessions with tool calls and tokens in the dashboard, and logs. Nothing of the network."],
          ["yes", "An audit ledger of runs and tool actions, and a usage page. Nothing of the network."],
          ["part", "The last 20 runs of each routine. Audit logs on Enterprise."],
          ["yes", "An audit trail of what it did and what it plans to do."],
          ["no", "None documented."],
        ],
      },
    ],
  },
  {
    id: "works",
    title: "Capabilities",
    text: "What the agent has to work with before you connect anything.",
    rows: [
      {
        what: "Code-first tool calls",
        why: "Tools called from Python.",
        cells: [
          ["yes", "The default. The Bot writes Python that calls its tools and every MCP connector, loops over the results and prints only what matters. Each call still passes its rule and the filter."],
          ["part", "A code tool runs Python over seven built-in tools. MCP tools are excluded, and function calls stay the norm."],
          ["part", "Code Mode runs tools from JavaScript, as an option. Function calls are the norm."],
          ["unknown", "Not documented."],
          ["part", "Tools are called through command lines and skills."],
          ["no", "Whatever the agent it drives does."],
        ],
      },
      {
        what: "Web search",
        cells: [
          ["yes", "A keyless search across several engines, built in and working from the first run. Or your SearXNG, Brave Search or Exa."],
          ["yes", "Keyless out of the box through free tiers and DuckDuckGo, with ten backends to choose from."],
          ["part", "Fifteen backends. With none set up there is no search tool, and the key-free ones must be picked by hand."],
          ["part", "A search of X, and its browser. No general search tool documented."],
          ["part", "Its browser."],
          ["no", "The driven agent's own tools, and a browser."],
        ],
      },
      {
        what: "Page reader",
        cells: [
          ["yes", "A page as clean markdown, its scripts rendered inside the Bot's own machine. YouTube captions, GitHub, arXiv and PDFs by address, cut to the passages that answer the question."],
          ["part", "Pages as markdown through its search backends. No YouTube transcripts; documents only from local files."],
          ["part", "Pages through a readability pass, no scripts run. No YouTube transcripts."],
          ["part", "Through its browser. PDFs as attachments."],
          ["part", "Through its browser."],
          ["part", "Through its browser."],
        ],
      },
      {
        what: "Audio and images",
        cells: [
          ["yes", "Transcription with timestamps and subtitle files, speech into a file, and images made and edited, each from the provider you pick."],
          ["yes", "Images, speech into a file, and voice notes transcribed on arrival. No tool to transcribe a file."],
          ["yes", "Audio understood through many providers or local Whisper, images and speech."],
          ["part", "Pictures and short video clips. Transcription not documented."],
          ["part", "Documents and images, by a third-party report."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Memory",
        cells: [
          ["yes", "Facts, preferences, lessons and work, gathered by a background keeper once a chat goes quiet. A guess waits until it is seen twice, and nothing is rewritten: you can put any of it back."],
          ["yes", "Notes it edits itself, search over past sessions, and skills it writes after hard tasks and keeps improving."],
          ["yes", "Memories with their source, which you can purge, and search over its memory files."],
          ["yes", "Remembers conversations and how you like things done."],
          ["yes", "Memory you can read, edit and delete."],
          ["part", "Each agent keeps its workspace and history. No memory feature beyond that."],
        ],
      },
      {
        what: "Knowledge base",
        cells: [
          ["yes", "Pick folders, cloud drives included. PDFs, Office files and scans (read by OCR) are indexed, kept in sync and searched by meaning and by keyword."],
          ["no", "Documents are read one at a time. OCR is a separate skill of several gigabytes."],
          ["part", "Search over its memory files and extra paths. Nothing for PDFs or Office files found."],
          ["no", "None documented."],
          ["no", "None documented."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Cloud drives",
        cells: [
          ["yes", `${drives.length} providers mounted as plain folders in the Bot's files. The credentials stay in a sidecar the Bot cannot reach.`],
          ["no", "Google Workspace through an API skill. No mounts."],
          ["no", "None documented."],
          ["part", "Moves files to and from Google Drive, OneDrive and SharePoint."],
          ["part", "Box and Dropbox connectors, by a third-party report."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Browser and desktop",
        why: "Its own, not yours.",
        cells: [
          ["yes", "A desktop in each Bot's container with a full, visible Chromium, worked by looking and clicking. Watch it from the console, or take the mouse."],
          ["part", "A headless Chromium driven over the DevTools protocol, on your machine. Computer use drives your own screen; on a server, a screen per bot is a separate install, Linux only."],
          ["part", "A Chrome you install, headless, driven over the DevTools protocol. Computer use drives your real desktop with no confirmation per action; on a headless Linux server it is an experimental plugin."],
          ["yes", "A browser, files and a terminal in the cloud. You can take over."],
          ["yes", "A browser you can watch, and your Mac's apps with the Mac app."],
          ["part", "A built-in browser whose sign-ins agents share by default. Computer use drives your whole desktop."],
        ],
      },
      {
        what: "Connectors and MCP",
        cells: [
          ["yes", `${connectors.length} ready connectors and any MCP server, over HTTP or as a local program. One sign-in serves every Bot you grant it to.`],
          ["yes", "Any MCP server, with a reviewed catalogue."],
          ["yes", "Any MCP server, and a large public skill registry."],
          ["part", "Its own connectors. MCP is mentioned, not documented."],
          ["part", "Dozens of partner connectors. No way to add an MCP server of yours."],
          ["part", "Plugins for a handful of apps. MCP is not documented."],
        ],
      },
    ],
  },
  {
    id: "back",
    title: "Outputs",
    text: "Chat is one place for an agent's work to land. These are the others.",
    rows: [
      {
        what: "Feed",
        cells: [
          ["yes", "A journal for each Bot where it posts what happened, apart from the chats, with Discuss on any post."],
          ["no", "Reports are delivered into a chat."],
          ["part", "A Team Reports plugin and board reports."],
          ["no", "Briefings arrive in chat."],
          ["no", "None documented."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Dashboard",
        cells: [
          ["yes", "Widgets the Bot writes once and code keeps fresh with no model in the loop: numbers, charts, tables, checklists, small apps, with buttons that act."],
          ["no", "Its dashboard is for admin and chat. No widgets the agent builds."],
          ["part", "Widgets inline in chat and a workboard plugin."],
          ["part", "Pages with tables, charts and controls that a routine can update. Rolling out."],
          ["no", "None documented."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Questions and setup",
        cells: [
          ["yes", "Questions as forms that also wait on the Dashboard, urgent ones raised. It can offer a connector, channel or drive, and you finish in Silo's own form."],
          ["yes", "A clarify tool, and cards that set up an MCP server from chat."],
          ["yes", "Questions with choices, and setup by asking."],
          ["yes", "Approval cards, questions and forms."],
          ["part", "Approvals."],
          ["part", "An approval step in a workflow."],
        ],
      },
      {
        what: "Artifacts",
        cells: [
          ["yes", "Files as versioned cards with previews, small web apps served on a sandboxed address of their own, and public share links."],
          ["part", "Files delivered into chats as attachments."],
          ["part", "Session files, HTML widgets inline, read-only session sharing."],
          ["yes", "Result cards, and pages with a public link."],
          ["no", "None documented."],
          ["no", "A shared folder."],
        ],
      },
      {
        what: "Tunnels",
        why: "A port on its machine, at a link.",
        cells: [
          ["yes", "A port on the Bot's machine at a link of its own: private behind your Silo sign-in, or public once a manager approves."],
          ["no", "None documented."],
          ["no", "Tailscale for the gateway itself. Nothing for what the agent runs."],
          ["no", "None documented."],
          ["no", "None documented."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Mail address",
        cells: [
          ["yes", "Every Bot can receive mail at an address of its own, through a listener built in, and wake on verified mail from senders you list."],
          ["part", "It polls a mailbox you give it."],
          ["part", "It watches a Gmail or IMAP mailbox you give it."],
          ["yes", "One address at its mail domain."],
          ["part", "Announced."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Automations",
        cells: [
          ["yes", "Automations on a schedule, each run from a clean start, and a heartbeat at the level of initiative you pick: off, quiet or active."],
          ["yes", "Cron in plain words, delivered to any chat."],
          ["yes", "Scheduled jobs, hooks and webhooks, and a proactive check you can switch on."],
          ["yes", "Routines on a schedule or an event, which you can teach by showing the task once."],
          ["yes", "Recurring tasks, and it speaks up on its own."],
          ["yes", "Routines and webhooks, while the computer is on."],
        ],
      },
    ],
  },
  {
    id: "reach",
    title: "Interfaces",
    text: "Where you meet the agent, and where it meets other people.",
    rows: [
      {
        what: "Voice",
        cells: [
          ["yes", "A live call from the browser over WebRTC. It hears you while you speak, stops when you talk over it, and a fast model keeps the conversation going while the Bot works. Dictation and read-aloud as well."],
          ["yes", "Voice with barge-in in the terminal and in Discord voice channels, and a full-duplex mode in the desktop app. Not from a browser."],
          ["yes", "Talk mode in its apps and the web UI, realtime modes, and phone calls through a plugin."],
          ["yes", "A live voice chat with one Bot, on desktop and phone. It also joins your meetings."],
          ["yes", "Voice mode in the app and in WhatsApp."],
          ["no", "None documented."],
        ],
      },
      {
        what: "Chat channels",
        cells: [
          ["yes", `${channels.length}: ${channels.map((c) => c.name).join(", ")}. Files and voice notes come through, and each channel has a list of who it answers.`],
          ["yes", "More than 20, the widest list here, down to SMS, LINE and WeCom."],
          ["yes", "More than 20, iMessage and Signal among them."],
          ["part", "Slack and Microsoft Teams, on team plans."],
          ["part", "WhatsApp."],
          ["part", "Slack, Discord and Telegram, on a hosted server."],
        ],
      },
      {
        what: "Clients",
        cells: [
          ["yes", "A full console in any browser, a phone's included: chats, the Bot's desktop, files, calls, admin. No app to install."],
          ["part", "The terminal first. A desktop app, and a web dashboard whose chat is that terminal in a browser tab. No phone app."],
          ["yes", "Terminal, web, macOS, iOS and Android."],
          ["yes", "Desktop app and iOS."],
          ["yes", "iOS, Android, web, Mac."],
          ["yes", "Desktop for three systems, iOS and Android."],
        ],
      },
      {
        what: "Multi-agent",
        cells: [
          ["yes", "Subagents with a shared task board, Bots that hand each other work under the asking person's access, and rooms where Bots and people talk."],
          ["yes", "Subagents, a task board, and group chats of Bots in the desktop app."],
          ["yes", "Subagents, and messages between agents."],
          ["yes", "Group chats of two to six Bots under a chief of staff."],
          ["part", "Swarms of subagents. One agent to talk to."],
          ["yes", "A team in shared channels, with a coordinator."],
        ],
      },
    ],
  },
  {
    id: "people",
    title: "Teams",
    text: "An agent for you is one thing. An agent a team shares needs to know who is asking.",
    rows: [
      {
        what: "Accounts and roles",
        cells: [
          ["yes", "Workspaces with four roles, invites, single sign-on and two-factor. Each person's chats are their own."],
          ["no", "One operator. Chats are held to allowlists."],
          ["part", "One trust boundary per gateway: fine for a team whose members trust each other."],
          ["yes", "Team and Enterprise plans, with admin rules and shared Bots."],
          ["no", "Personal. One account, one agent."],
          ["yes", "Teammates invited to one computer or server."],
        ],
      },
      {
        what: "Approval routing",
        cells: [
          ["yes", "You answer for your own chats. Anything that widens what a Bot may do waits for its managers."],
          ["part", "A list of approvers per chat."],
          ["unknown", "Not found in its docs."],
          ["part", "Admins set team rules. A team Bot's apps and secrets are shared with every teammate."],
          ["no", "One person."],
          ["unknown", "Owner and admin exist. The rest is not documented."],
        ],
      },
      {
        what: "Shared credentials",
        cells: [
          ["yes", "A connector or drive carries the identity of whoever signed it in, and stays personal until they share it."],
          ["no", "One operator's credentials."],
          ["no", "One set per gateway."],
          ["part", "A team Bot's apps are shared with the whole team."],
          ["no", "One person."],
          ["unknown", "Not documented."],
        ],
      },
    ],
  },
];

/** The two differences in kind, before any row: what the unit is, and what
 *  computer the product was made for. Each "elsewhere" line is its docs'. */
export const IDEAS = [
  {
    title: "Built around walls",
    text: "In Silo the unit is the Bot, and a Bot is a boundary: its own container, files, memory, secrets, rules and way out to the network. Workspaces sit above that for people. It pays off with one person too. Work, studies and one narrow job can each be a Bot that cannot see the others.",
    elsewhere: [
      ["Hermes Agent", "Profiles separate config, memory and skills. They run as one user under one gateway, and its docs say bots share the host's account, files and network."],
      ["OpenClaw", "One trust boundary per gateway. For mixed trust its docs say to run separate gateways, OS users or hosts."],
      ["Grok Bot", "All your Bots share one cloud computer. Its docs: do not use separate Bots as a security boundary."],
      ["OpenBot", "Agents run as one user, with full access to its files and to each other's."],
      ["Muse", "One agent for each person."],
    ],
  },
  {
    title: "Made for a server",
    text: "Silo runs on a server, and every Bot brings its own desktop inside its container: a screen, a full Chromium with an ad blocker, a file manager, a terminal. The Bot works a page the way you would, by looking and clicking in a visible browser, and you take the mouse from the console when a login wants a person.",
    elsewhere: [
      ["Hermes Agent", "At its best on your own PC, where computer use drives your screen. Its browser is a headless Chromium, and its docs list CAPTCHA solving under paid cloud browsers. On a headless server a screen per bot is a separate install: Linux only, off by default, over 1 GB each."],
      ["OpenClaw", "Computer use controls the gateway's own desktop or a paired device. Its browser is headless by default, and on a headless Linux host desktop control is an experimental plugin."],
      ["OpenBot", "A desktop app first. Computer use drives your whole desktop; on a server it gets one virtual display, which its docs list as not tested."],
      ["Grok Bot and Muse", "Hosted. The computer is in their cloud, with a browser you can take over. Nothing to run, and nothing you own."],
    ],
  },
];

/** Under the table: what turning on the optional sandbox takes in the two
 *  self-hosted agents, in their own docs' terms. */
export const OPTIONAL = [
  {
    name: "Hermes Agent",
    href: "https://hermes-agent.nousresearch.com/docs/user-guide/configuration",
    points: [
      "One setting moves commands and file tools into a container. The agent itself, its keys and its memory stay on the host.",
      "The container runs as root, keeps the network, and is shared by every chat of a profile.",
      "Inside it the dangerous-command checks are skipped, because the container is taken as the boundary.",
    ],
  },
  {
    name: "OpenClaw",
    href: "https://docs.openclaw.ai/gateway/sandboxing",
    points: [
      "Install Docker, set the sandbox mode, then build the image with a script or its doctor. Runs fail until it exists.",
      "The default image has no Node and no network, so installing a package means building another.",
      "The gateway and its credentials stay on the host, and an elevated mode runs commands outside the sandbox.",
    ],
  },
];

/** What each of the others does better than Silo, and who should pick it. */
export const AHEAD = [
  {
    id: "hermes",
    name: "Hermes Agent",
    href: "https://hermes-agent.nousresearch.com/docs/",
    points: [
      "Writes its own skills after a hard task and keeps them current. Silo's Bots learn lessons, not whole skills.",
      "The most chat platforms of anyone here, a terminal interface for people who live in one, and voice with barge-in right in it.",
      "Runs anywhere, from a $5 VPS to serverless sandboxes that cost nothing while idle.",
    ],
    pick: "Pick it for an agent of your own that you run from the terminal and that grows with you.",
  },
  {
    id: "openclaw",
    name: "OpenClaw",
    href: "https://docs.openclaw.ai/",
    points: [
      "By far the largest community: about 395,000 stars on GitHub, and a public registry of skills.",
      "Apps for every system, which lend the agent your phone's camera, screen and voice, and your own signed-in Chrome if you let it.",
      "iMessage, Signal and other channels Silo does not have.",
    ],
    pick: "Pick it for a personal assistant across your own devices, and read its sandboxing page first.",
  },
  {
    id: "grokbot",
    name: "Grok Bot",
    href: "https://x.ai/bot",
    points: [
      "Nothing to install or keep running. The computer is theirs.",
      "You teach a task by doing it once while the Bot watches.",
      "It joins Zoom, Meet and Teams calls and takes the follow-ups.",
    ],
    pick: "Pick it when you want a teammate today and are content for the work to live in someone else's cloud.",
  },
  {
    id: "muse",
    name: "Muse",
    href: "https://muse.ai/",
    points: [
      "The cheapest start: a free tier, and $20 a month with the model included.",
      "Shopping is built in: partner stores, and a one-time card number for each purchase.",
      "On your phone and in WhatsApp from the first minute.",
    ],
    pick: "Pick it for errands, mail and bookings, if a Meta account holding them suits you.",
  },
  {
    id: "openbot",
    name: "OpenBot",
    href: "https://openbot.run/",
    points: [
      "A desktop app. No server, no database, no container engine.",
      "It runs the coding agents you already pay for, and an agent keeps its name and files when you switch.",
      "Phone apps for iOS and Android.",
    ],
    pick: "Pick it to run a team of coding agents on your own computer.",
  },
];

/** Where Silo is behind, said plainly. */
export const BEHIND = [
  { title: "It needs a server", text: "Linux, a container engine and Postgres. There is no hosted Silo and no desktop app to double-click." },
  { title: "It is young", text: "Hermes and OpenClaw have communities in the hundreds of thousands. Silo's is small, and fewer people have tried to break it." },
  { title: "Fewer chat apps and no phone calls", text: `${channels.length} channels against more than 20. No iMessage, and Signal is not switched on yet.` },
  { title: "No native apps yet", text: "The console is the web, on a phone too. There is no desktop or Android app, and the iOS app is behind the web." },
];

export const SOURCES = [
  { name: "Hermes Agent", links: [["Docs", "https://hermes-agent.nousresearch.com/docs/"], ["Security", "https://hermes-agent.nousresearch.com/docs/user-guide/security"], ["Docker backend", "https://hermes-agent.nousresearch.com/docs/user-guide/configuration"], ["Browser", "https://hermes-agent.nousresearch.com/docs/user-guide/features/browser"], ["Code execution", "https://hermes-agent.nousresearch.com/docs/user-guide/features/code-execution"], ["Web search", "https://hermes-agent.nousresearch.com/docs/user-guide/features/web-search"], ["Voice", "https://hermes-agent.nousresearch.com/docs/user-guide/features/voice-mode"], ["Checkpoints", "https://hermes-agent.nousresearch.com/docs/user-guide/checkpoints-and-rollback"], ["Dashboard", "https://hermes-agent.nousresearch.com/docs/user-guide/features/web-dashboard"], ["Bot Screen", "https://hermes-agent.nousresearch.com/docs/user-guide/features/bot-screen"], ["Source", "https://github.com/NousResearch/hermes-agent"]] },
  { name: "OpenClaw", links: [["Docs", "https://docs.openclaw.ai/"], ["Sandboxing", "https://docs.openclaw.ai/gateway/sandboxing"], ["Secrets", "https://docs.openclaw.ai/gateway/security/secrets-and-storage"], ["Browser", "https://docs.openclaw.ai/tools/browser"], ["Web search", "https://docs.openclaw.ai/tools/web"], ["Talk", "https://docs.openclaw.ai/nodes/talk"], ["Control UI", "https://docs.openclaw.ai/web/control-ui"], ["Audit", "https://docs.openclaw.ai/gateway/audit"], ["Trust model", "https://docs.openclaw.ai/gateway/security/trust-model"], ["Computer use", "https://docs.openclaw.ai/nodes/computer-use"], ["Source", "https://github.com/openclaw/openclaw"]] },
  { name: "Grok Bot", links: [["Product page", "https://x.ai/bot"], ["Docs", "https://docs.x.ai/grok-bot"], ["Approvals, security and privacy", "https://docs.x.ai/grok-bot/approvals-security-and-privacy"], ["1.0 announcement", "https://x.ai/news/grok-bot-1-0"]] },
  { name: "Muse", links: [["Product page", "https://muse.ai/"], ["Security and privacy", "https://muse.ai/security-and-privacy"], ["Its security approach", "https://muse.ai/blog/security-and-safety-for-ai-agents-our-approach-with-muse"], ["Wikipedia", "https://en.wikipedia.org/wiki/Muse_(AI_agent)"]] },
  { name: "OpenBot", links: [["Product page", "https://openbot.run/"], ["Pricing", "https://openbot.run/pricing"], ["Its licence", "https://openbot.run/guides/is-openbot-open-source"], ["Source", "https://github.com/nightly-labs/openbot"]] },
] as const;
