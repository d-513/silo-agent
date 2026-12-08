# Network

> Which ports to open, the DNS Silo wants, and what mail and calls need. A home network is enough for most of it.

Silo runs well on a LAN. Nothing has to face the internet except [mail](#mail), and a few things that by nature come from outside, like a Microsoft Teams channel. Open only what you use, and only to the people who use it.

## Ports

**SiloOS**

| Port | For | Open to |
| --- | --- | --- |
| 443 TCP, UDP | The console, tunnels and apps | Your users |
| 80 TCP | Redirect to HTTPS, and Let's Encrypt's check | Your users; the internet only for Let's Encrypt over HTTP |
| 3479 UDP, TCP | Call audio | Your users |
| 25 TCP | Mail | The internet, if you use mail |

Nothing else listens: the control plane's own port is on no interface.

**Container**

| Port | For | Open to |
| --- | --- | --- |
| 8080 TCP | The console, plain HTTP | Your [reverse proxy](../../pages/setup/reverse-proxy.md) and this host's containers |
| 8081 TCP | The Bots' machines, through the network filter | This host's containers |
| 3479 UDP, TCP | Call audio | Your users |
| 25 → 2525 TCP | Mail | The internet, if you use mail |

Keep 8080 and 8081 behind a firewall. Rootless Podman cannot publish 25, so forward it:

```sh
sudo firewall-cmd --permanent --add-forward-port=port=25:proto=tcp:toport=2525 && sudo firewall-cmd --reload
```

Calls and mail never go through an HTTP proxy: forward them straight to the machine.

**Going out**, Silo needs the model providers you use, `ghcr.io` for its images, and, if you use them, Let's Encrypt and the network filter's threat lists.

## Names and certificates

Silo wants two names: one for the console and a wildcard for what Bots publish (tunnels, apps, shared links). Use a separate domain for the second, not a subdomain of the first.

| Record | For |
| --- | --- |
| `silo.example.com` | The console: **Admin → Settings → Server → Public URL** |
| `*.silo-content.example.com` | Bots' tunnels and apps: **Tunnels & apps → Domain suffix** |

Where the names live and where certificates come from depends on who must reach Silo:

- **On a LAN**, the names can be in your router's or local DNS. SiloOS's own certificate authority signs them; install its **Root certificate** (Admin → Settings → HTTPS) on your devices once and the warnings stop. Or use a real domain that points at a private address, with Let's Encrypt through a **DNS provider**, which needs no inbound connection.
- **On the internet**, public records and Let's Encrypt, over port 80 or a DNS provider.

SiloOS answers on its bare address and host name too, so a LAN install works before any name exists. Tunnels and apps wait for the content domain.

## Mail

The one part that needs the internet. Each Bot can have its own address, `<name>@bots.example.com`. Silo never sends mail, so there is no SPF, DKIM or reverse DNS of yours to look after, only a way in:

1. **An MX record**, `bots.example.com. MX 10 silo.example.com.`, whose target resolves to the machine publicly.
2. **Port 25 open** from the internet, straight to that machine. HTTP proxies and Cloudflare's proxy do not carry mail, and many home connections block 25; a VPS normally does not.
3. **Admin → Settings → Mail → Mail domain**: `bots.example.com`.

Test with `nc -v silo.example.com 25` from outside (expect `220 … ESMTP`), then send something to a Bot's address from its **Mail** pane. More on [Mail](../../pages/config/mail.md).

## Calls

Call audio goes straight between the browser and port 3479, over UDP, or TCP where UDP is blocked.

- **On a LAN**, there is nothing to do.
- **Through a NAT router**, forward 3479 (UDP and TCP) and put the public address in **Admin → Settings → Voice & calls → Public addresses**: the machine cannot see it from inside.

### When a caller's network blocks the port

Some networks (offices, hotels, phones on strict carriers) let out only web traffic. A call from there needs a **TURN server**: a relay on a port the network allows, that both sides connect to.

TURN servers carry the audio, so nobody runs them for free at scale. Two ways:

- **Run your own** with coturn on any machine with a public address. A small VPS is plenty:

  ```ini title="/etc/turnserver.conf"
  listening-port=3478
  realm=turn.example.com
  lt-cred-mech
  user=silo:a-long-password
  ```

- **A hosted one** that gives you a fixed username and password, such as Metered's free tier. Services that hand out short-lived credentials (Twilio, Cloudflare) do not fit: Silo cannot renew them.

Then add it under **Admin → Settings → Voice & calls → STUN/TURN servers**, with the login in the address:

```txt
turn:silo:a-long-password@turn.example.com:3478
```

For the strictest networks, a `turns:` address on port 443 looks like ordinary HTTPS. The browser uses the relay only when the direct way fails.
