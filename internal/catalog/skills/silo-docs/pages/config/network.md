# Network

> The filter between every Bot's machine and the internet, and what the control plane itself may connect to.

Two different things reach out from a Silo installation, and each has its own guard:

- **A Bot's machine and its STDIO connectors** go out through the [network filter](#the-network-filter).
- **The control plane itself** connects to addresses people and Bots name: a connector's server, a channel's server, a page to read. That is [outbound connections](#outbound-connections).

## The network filter

Every Bot's machine, and every STDIO connector's sidecar, sits on a network of its own with a small **gateway** as its only way out. So one Bot cannot reach another, and no Bot reaches your LAN unless you [open it](#your-own-network). The gateway sees every name looked up and every connection made, decrypts HTTPS with a certificate the machines trust, and blocks, flags or passes. What it does lands on the Bot's **Audit** tab and at **Admin → Audit**. Its settings are under **Admin → Settings → Network**, which also shows the gateway, its certificate, the resolvers in use and the state of each threat list.

```yaml
egress:
  # enabled: true
  # block: [bad.example.com, "*.tracker.example.com", 203.0.113.0/24]
  # trust: [registry.npmjs.org]
  # pass: [chat.example.com]
  # dns: 1.1.1.1, 9.9.9.9
  # block_private: true
  # allow: 192.168.1.20, 10.0.5.0/24, 10.0.4.20:8080
  # feeds: []
```

- **`block`** refuses the connection, and the Bot gets a plain `403` saying the filter blocked it. It is a floor: an owner may add to it on the Bot's Rules page, never take from it.
- **`trust`** reaches the host without inspection even where an owner's rule would check it. An internal package registry is the case.
- **`pass`** forwards the connection untouched, for a service the gateway would otherwise break (unusual TLS).
- Patterns are hosts, `*.` prefixes, IPs and CIDRs, matched in any case. All three lists are shown locked on the Bot's Rules page, as from the operator. An owner may add up to 200 patterns of their own.
- **Threat lists** (`feeds`) are downloaded and refreshed by the gateway. Three are built in and need no key: Spamhaus DROP, Emerging Threats' compromised IPs, and Hagezi's threat-intelligence domains. A host on one is blocked and recorded. Naming any feed replaces the built-in set; each is an `id`, a `url` and a `format` (`hosts`, `domains`, `ips` or `cidr_json`).
- **Flags** are silent: secret-shaped strings going somewhere unexpected, random-looking domains, large uploads, beaconing, executables. The connection goes through and the line is on the Audit tab.
- **Other protocols** than HTTP and HTTPS go through a SOCKS door, off per Bot until an owner turns it on.

### Your own network

By default no Bot reaches an internal address: loopback, private (`10/8`, `172.16/12`, `192.168/16`, `fc00::/7`), link-local, carrier-grade NAT (`100.64/10`, which is also Tailscale) and reserved ranges, nor a name that resolves to one. To let Bots use a service on your network, a NAS, a printer, a local model server, open it under **Your own network** on the same page:

- **`allow`** opens the addresses it lists: IPs and CIDRs, each optionally with one port (`10.0.4.20:8080` opens that port alone). Names are not taken, since the check is made on the address being connected to.
- **`block_private: false`** opens every internal address but link-local ones, where the cloud metadata services answer (`169.254.169.254`, and Alibaba's `100.100.100.200`). Those open only when `allow` lists them.

Two things never open, whatever is set: loopback (the gateway's own) and `subnet_pool`, the Bots' own networks, so opening `10.0.0.0/8` does not let one Bot reach another's machine. It is the operator's setting alone: an owner cannot open anything from a Bot's Rules page, and `block` still wins over it. A change reaches the gateway within 30 seconds, and a Bot is told what is open in its prompt.

A name on your network resolves as the gateway's [resolvers](#dns) answer it. An address typed as an IP has no route from a Bot's machine: Chromium sends it through the gateway by itself, and the Bot is told to use the gateway's HTTP proxy (`curl -x`) or `proxychains4` for one. A device with a self-signed certificate fails the gateway's check of the origin (`502`); list it in `pass` to forward it untouched.

### DNS

`egress.dns` names the resolvers the gateway looks every outside name up with: comma-separated IPs, each optionally with a port (`10.0.0.53:5353`). Empty uses the control plane's own: systemd-resolved's upstreams where it runs, else the nameservers in the control plane's `/etc/resolv.conf` (never a loopback one). A change reaches the gateway within 30 seconds. To that server the gateway is one client, however many Bots look names up through it, and a server that limits or loses questions shows as pages that load slowly or with parts missing: the gateway goes over to one TCP connection when it is limited over UDP, and names a server that keeps failing in its log (`podman logs silo-egress`). If that shows up, name a stronger one here. With the control plane in a container on a network of its own, set it, or bind the host's `/run/systemd/resolve` into the container: see [Containers](../../pages/config/containers.md#on-a-network-of-its-own).

### Turning it off

`enabled: false` puts machines on the engine's ordinary network, unfiltered, and Admin warns that nothing is being watched. The lists are kept for when it is back on. The filter needs **Podman**: on Docker it is off.

### The settings

| Key | Default | What it does |
| --- | --- | --- |
| `egress.enabled` | `true` | The filter. |
| `egress.block` | none | Never reached by any Bot. |
| `egress.trust` | none | Reached without inspection. |
| `egress.pass` | none | Forwarded untouched. |
| `egress.feeds` | the three above | Threat lists, YAML only. |
| `egress.dns` | the system's | The gateway's resolvers. |
| `egress.block_private` | `true` | Keep Bots off internal addresses. Off opens them all but link-local and metadata ones. |
| `egress.allow` | none | Internal addresses Bots may reach: IPs or CIDRs, each with an optional port. |
| `egress.subnet_pool` | `10.213.0.0/16` | Where each client's `/24` is carved from (256 at once). Change it only if it collides with a network you use. |
| `egress.image` | this release's | The gateway's image. See [Containers](../../pages/config/containers.md#images). |

### Not covered

The drive sidecars, the control plane's own connections, TLS inside the SOCKS door, and, on a rootful engine, services on the host that listen on every address.

## Outbound connections

Some connections are made by the control plane itself, to an address someone typed: an HTTP connector's server and the sign-in addresses it names, an Email or Calendar connector's servers, the address a skill is installed from, a channel's own server (a Matrix homeserver, a Mattermost server, an Email channel's mail servers), and a drive provider's sign-in. The control plane sits on your network, so by default a person could point one at `127.0.0.1`, the database beside Silo, a cloud's metadata address (`169.254.169.254`) or any machine on the LAN, and read what answers.

```yaml
outbound:
  block_private: true
  allow: 127.0.0.1:9223, 10.0.5.0/24   # what stays reachable anyway
```

`block_private` refuses loopback, private (`10/8`, `172.16/12`, `192.168/16`, `fc00::/7`), link-local, carrier-grade NAT (`100.64/10`, which is also Tailscale), multicast and reserved addresses. The check is made on the address about to be connected to, after DNS, so a name that resolves inside is refused like the address itself, and so is a redirect that leads inside. `allow` takes IPs and CIDRs, each optionally with one port; names are not taken.

What it leaves alone:

- **A library connector you pointed inside.** A Bot's copy connects unrestricted while it still points where the library's preset does, so the Lightpanda preset on `localhost:9223` keeps working. Once someone changes the address, it is their word again.
- **What you configured yourself**: model providers (a `local` one is on your network by design), search, single sign-on.
- **What the Bots' machines and sidecars can reach.** That is the network filter's job.
- **Requests through `HTTP_PROXY`.** With a proxy in the control plane's environment, the proxy does the connecting: filter there.

## The page reader

When a Bot reads a web page, the control plane fetches it. That address comes from a model, which may be repeating what a page told it, so the page reader blocks internal addresses **by default**, unlike `outbound`. It also honours `egress.block`, for the address and every redirect.

| Key | Default | What it does |
| --- | --- | --- |
| `outbound.block_private` | `false` | Refuse internal addresses for connections made on a person's word. |
| `outbound.allow` | none | Internal addresses that stay reachable: IPs or CIDRs, each with an optional port. |
| `reader.block_private` | `true` | Refuse internal addresses for pages a Bot reads. |
| `reader.allow` | none | Internal addresses the reader may still reach, in the same form. |
