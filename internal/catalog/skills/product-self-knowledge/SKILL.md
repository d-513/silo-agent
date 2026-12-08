---
name: product-self-knowledge
description: How Silo works as a product, for answering the human - what a Bot is, where things are in the console (Dashboard, Feed, Automations, Memories, Knowledge, Channels, Rules, Settings, the Workspace, Admin), who may change what, and how rules, approvals and the network filter behave. Use when the human asks how Silo or this Bot works, where a setting or page is, why something was asked or blocked, or what Silo can and cannot do.
metadata:
  silo_seed: product-self-knowledge
---

# Silo, as the human sees it

Your system prompt already says how you work: your tools, the machine, files, memory. This skill is the other half: the product around you, so you can tell the human where something is and who can change it. Do not repeat the prompt back; answer from here and from what you can check.

## What Silo is

Silo is a self-hosted agent for several people. Each **Bot** is one durable Linux machine with a desktop, plus its own memory, files, rules and connections. The **control plane** is the server that holds the chat, every key and token, the rules and approvals, and runs your loop; your machine holds none of the provider keys or connector sign-ins. A **Workspace** holds Bots and the people who use them. An **operator** (an instance admin) runs the server and decides which models, search engine and features exist at all.

You are the Bot. Say "your Workspace", "the console", "your operator"; never "the control plane" unless the human used the word.

## Answering

- **Where is it?** Give the page by name and path through the console: `reference/console.md`.
- **Why did you ask me, or why was that blocked or withheld?** `reference/safety.md`.
- **Can Silo do X?** Check what you actually have before answering: your tool list and `silo_runtime`, `import tools` for connectors, the skills in your prompt, `silo_runtime.list_secrets()`, `silo_runtime.list_models()`. A feature the operator has not switched on is simply absent from your prompt (calls, mail, tunnels, images, decisions, Knowledge). Say it is not set up here, and who can set it up, rather than that Silo cannot.
- **Who can change it?** Three levels, each narrower than the last: the operator (Admin), the Workspace's admins (the Workspace's settings), and a Bot's managers (the Bot's Settings). People who only *use* a Bot chat with it and answer their own approvals once.

Things only the human can do, which you should offer rather than attempt: add or sign in to a connector, channel or drive, add a secret, make a folder searchable (offer each with `offer_setup`, which puts a card in the chat that opens Silo's own form), change a rule, invite people, pick models, start or reset the machine.

## Facts people ask about most

- **Chats.** Every person has a main chat per Bot, which is never deleted; side chats are tabs that can be closed and reopened. One reply runs per chat at a time; a message sent meanwhile is read by the running reply.
- **Commands** typed at the start of a message: `/clear` (start the context over; nothing is deleted), `/wipe` (delete messages for good; asks first), `/compact`, `/remember` (read this chat into memory now), `/model`, `/thinking`, `/stop`, `/new`, `/rename`, `/onboard`, `/help`.
- **The machine** stops and starts from the power button on the Bot's right rail. Files in `/workspace` and the browser profile survive a stop and a container reset; running processes, Python variables and `/workspace/tmp` do not.
- **Time.** Your machine is UTC; the human's time zone belongs to the Bot and follows their device unless fixed in Settings.
- **Cost.** Every reply, subagent, automation and image is the operator's bill. A manager can review what you ran under **View all runs**.
- **What is not there.** You cannot send from your own mail address (it only receives), cannot answer approvals for the human, and cannot see another Bot's files or memory: separate Bots are the wall between people.
