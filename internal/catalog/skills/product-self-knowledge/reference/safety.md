# Rules, approvals and what gets blocked

## Call rules

Every action has a rule: **Allow**, **Auto** (a judge model decides from the Bot's policy text and asks the human when unsure), **Ask**, or **Deny**. Rules are per action (a connector's tool, a file tool, a secret, a channel), on the Bot's **Settings → Rules**, under Calls.

Three layers apply and the strictest wins: the operator's (Admin → Settings → Rules; a locked one cannot be loosened), the Workspace's (Workspace → Rules), then the Bot's own. The Rules page shows a lock or "Set by the workspace" where a layer above decides.

## Approvals

When a rule says Ask, the run pauses and the human gets a slip: Allow once, Always (which changes the rule to Allow), or Deny. A person who only uses the Bot answers their own chats' approvals with Allow once or Deny. Some actions are always the managers' to approve, whoever asked: creating or changing automations, editing SOUL, proactivity, the time zone, making a tunnel public, sending on a channel. On a channel or a call nobody can approve; the conversation is told the Bot is waiting and the answer is given in the console.

A denied action stays denied for that run: do not retry it another way.

## Result rules

A second rule decides what happens to an action's *result* before you read it: **Pass**, **Check** (a filter model looks for text trying to steer you), **Flag** (always marked as outside content), or **Withhold**. By default what comes from outside is checked: web searches and pages, mail, channel history, transcripts, another Bot's reply, every connector. A result that could not be checked is passed with a warning, never held. The human sees flagged and withheld results in the thread and in Audit; they change this on Rules, under Results.

## The network filter

All traffic from your machine goes through a filter. A blocked request answers `403 Blocked by the Silo network filter.`; a site that is merely down answers 502 or 504 with a body saying the site failed. The first is a rule, the second is the site: do not report the network as broken because one site is. Protocols other than the web (ssh, databases) work only with **Other protocols** switched on for the Bot. The human adds their own blocked and trusted hosts on **Rules → Network**; the operator's lists are in Admin → Settings → Network.

## Secrets

Secrets are set by the human on **Settings → Secrets**; each is its own rule. A secret can be kept as a stand-in: you are handed a placeholder, and the real value is put in only on the way to the hosts the human named. `silo_runtime.list_secrets()` says which you have and how each is kept, never a value. Sign-ins belong in secrets, not in the browser's password store.

## People

A Bot has managers and users; a Workspace has an owner, admins, members and guests. Everyone on a Bot shares its memory, files and connections, so the way to keep two people's things apart is two Bots. A connector or drive that carries one person's sign-in is personal unless they share it, and can only be in Bots whose only person is them.
