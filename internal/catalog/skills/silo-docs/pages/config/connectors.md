# Connectors and drives

> Values connectors can reuse, connectors every new Bot starts with, and the sign-in clients drive providers need.

The libraries of connectors and skills are in the database, under **Admin → Connectors** and **Admin → Skills**. What is configuration is under **Admin → Settings → Connector options** and **Admin → Drives**.

## Connector variables

`connector_vars` is a map of values a connector can reuse as **`${NAME}`** in its address, extra headers, OAuth client id and secret, STDIO command, arguments, image and environment, and its prompt. Names match `[A-Za-z_][A-Za-z0-9_]*`, in any case.

```yaml
connector_vars:
  TENANT: acme
  MCP_HOST: mcp.internal.example.com
```

A connector can then use `https://${MCP_HOST}/${TENANT}/mcp`.

The **Lightpanda** preset uses `${LIGHTPANDA_URL}/mcp`, so define `LIGHTPANDA_URL` here to use it. Until then it fails to connect.

**Caution.**

These are **variables, not secrets**. They are kept in `silo.yaml` in plain text and anyone who can read the settings can read them. Use a Bot's Secrets for credentials, as `${secrets.NAME}`.

A variable is read when a connector connects, so a change takes effect at the next reconnect (Refresh on the Connectors tab).

## Connectors on every new Bot

Every library preset has an **identifier**: lowercase letters, digits and underscores (fal.ai is `fal_ai`, Google Drive is `google_drive`). `autoenable_connectors` lists the presets every **new** Bot gets:

```yaml
autoenable_connectors: [lightpanda, fal_ai]
```

```sh
SILO_AUTOENABLE_CONNECTORS=lightpanda,fal_ai
```

It does what a preset's own **Add to new bots by default** switch does, from the settings instead of the database, and the two add up: a preset named in both is added once. An identifier with no preset is logged and skipped, so the list can name one before it exists. It applies when a Bot is made: existing Bots do not change, and a connector removed from a Bot is not added back.

## Drive providers

Drives mount a provider's storage into a Bot at `/workspace/drives/<name>`. Providers that sign in with OAuth (Google Drive, OneDrive, Dropbox, Box, pCloud) need a client registered once at the provider, with the redirect address `<public_url>/oauth/callback`. Set it in **Admin → Drives**, or here:

```yaml
drives:
  providers:
    gdrive:
      client_id: 1234.apps.googleusercontent.com
      client_secret: GOCSPX-…
```

Keys are `drives.providers.<provider>.<field>` (`SILO_DRIVES__PROVIDERS__GDRIVE__CLIENT_SECRET`). An unknown provider or field is refused. Providers people fill in themselves (S3, WebDAV, Nextcloud, SFTP, …) need nothing here.

## The settings

| Key | Default | What it does |
| --- | --- | --- |
| `connector_vars.<name>` | none | A connector variable. Plain text. |
| `autoenable_connectors` | none | Preset identifiers every new Bot gets. |
| `drives.providers.<provider>.<field>` | none | A drive provider's OAuth client. |
