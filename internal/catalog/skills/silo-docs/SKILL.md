---
name: silo-docs
description: Silo's own documentation for whoever runs the server - installing (SiloOS, Podman, Docker, from source), first setup, ports, DNS and reverse proxies, and every silo.yaml setting (models and providers, search, rules, the network filter, sign-in, mail, voice, connectors, containers). Use when asked how to install, configure, update or troubleshoot a Silo installation, what a setting or environment variable does, or how a part of Silo is built and kept safe.
metadata:
  silo_seed: silo-docs
---

# Silo's documentation

These are the pages of the website's docs, as they were when this release was made, so they match the server you run on. They are written for the operator: the person who installs Silo and edits silo.yaml or Admin → Settings.

Find the page below, then read it with the skill tool: `skill(name="silo-docs", path="pages/config/network.md")`. Read the page before answering; do not answer a configuration question from memory. Quote setting names exactly as the page writes them. A setting is changed in Admin → Settings or in silo.yaml by an instance admin, never by you.

The same pages are online at https://silo-agent.org/docs/.

## Start here

- `pages/index.md`: **What Silo is**. A self-hosted agent for several people, where each Bot is a durable machine and the control plane holds every key.
- `pages/a-day.md`: **A day in a Bot's life**. One Bot from morning to evening, with every part of Silo named where it shows up.

## How it works

- `pages/concepts/bots.md`: **Bots and their machines**. What a Bot's box contains, what survives a reset, and how the control plane reaches it.
- `pages/concepts/context.md`: **What a Bot remembers**. How Silo keeps a conversation cheap, what happens when it gets long, and what carries over between conversations.
- `pages/concepts/rules.md`: **Rules and approvals**. How Silo decides whether an action runs, who is asked, and what happens to what comes back.

## What happens when

- `pages/attacks/injected-page.md`: **A web page tries to steer the Bot**. An indirect prompt injection, step by step, and the layer that stops it at each point.
- `pages/attacks/stolen-key.md`: **Code in the box goes for a key**. What an attacker who runs code inside a Bot's container can and cannot take.

## Install

- `pages/install/index.md`: **Install**. The ways to run Silo. SiloOS or a Linux server with Podman is the recommended one.
- `pages/install/docker.md`: **Docker**. Run Silo and its database on Docker, by hand or with Docker Compose.
- `pages/install/podman.md`: **Podman**. Run Silo and its database on rootless Podman, by hand or with podman-compose.
- `pages/install/siloos.md`: **SiloOS**. Install the operating system that runs Silo and nothing else.
- `pages/install/source.md`: **From source**. Build Silo from the repository. For working on Silo itself, not for running it.

## Setup

- `pages/setup/getting-started.md`: **Getting started**. What to set up in the console once Silo is running, from the first sign-in to the first Bot.
- `pages/setup/network.md`: **Network**. Which ports to open, the DNS Silo wants, and what mail and calls need. A home network is enough for most of it.
- `pages/setup/reverse-proxy.md`: **Reverse proxy**. Put Silo behind a proxy that serves HTTPS, in a container or with SiloOS behind one of yours.

## Configuration reference

- `pages/config/index.md`: **Introduction**. Most of Silo is set up in Admin, in the browser. These pages are the reference behind it.
- `pages/config/connectors.md`: **Connectors and drives**. Values connectors can reuse, connectors every new Bot starts with, and the sign-in clients drive providers need.
- `pages/config/containers.md`: **Containers**. Where the control plane listens, the images it runs, a Bot machine's limits, and running the control plane in a container.
- `pages/config/domains.md`: **Domains and HTTPS**. The second domain Bot-made content is served on, and certificates through Caddy.
- `pages/config/example.md`: **A full example**. Every setting Silo reads, filled in, as silo.yaml and as an .env file.
- `pages/config/mail.md`: **Mail**. Every Bot's receive-only email address, and what it takes to receive.
- `pages/config/models.md`: **Models and providers**. Which providers Silo talks to, the allowlists, which model does each job, and the special cases.
- `pages/config/network.md`: **Network**. The filter between every Bot's machine and the internet, and what the control plane itself may connect to.
- `pages/config/reference.md`: **Every setting**. Every key Silo reads, with its default, grouped as Admin → Settings groups them.
- `pages/config/rules.md`: **Rules and the filter**. The operator's layer of the rules, the output filter that judges what tools bring back, and how long the audit log keeps.
- `pages/config/search.md`: **Search and reading**. The web search engine Bots use, and the page reader that turns an address into text.
- `pages/config/sign-in.md`: **Sign-in**. The first admin, how other people get in, two-factor, a reverse proxy in front, and single sign-on.
- `pages/config/voice.md`: **Voice and calls**. Dictation, Read aloud, calls with a Bot, and the models and network they need.
- `pages/config/work.md`: **A Bot's work**. Memories, Knowledge, workspace history, artifacts, and how long a conversation and a run may grow.
