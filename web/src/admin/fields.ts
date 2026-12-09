import type { CaddyDNSProvider, Provider, SearchEngine } from "../gen/silo/v1/ui_pb";
import { msg, t } from "../i18n.ts";

export const LABELS: Record<string, string> = {
  "voice.enabled": msg("Voice"),
  "voice.max_minutes": msg("Longest call (minutes)"),
  "voice.idle_minutes": msg("Hang up after silence (minutes)"),
  "voice.opus_library": msg("libopus path"),
  "voice.webrtc.udp_port": msg("UDP port"),
  "voice.webrtc.tcp_port": msg("TCP port"),
  "voice.webrtc.public_ips": msg("Public addresses"),
  "voice.webrtc.ice_servers": msg("STUN/TURN servers"),
  "memory.in_prompt": msg("Memories in the prompt"),
  "memory.collect": msg("Collect from idle chats"),
  "memory.infer": msg("Keep what was only shown"),
  "knowledge.enabled": msg("Document search"),
  "knowledge.sync_interval": msg("Re-check folders every"),
  "knowledge.ocr": msg("Read scans and images (OCR)"),
  "tunnels.enabled": msg("Tunnels"),
  "content.host": msg("Domain suffix"),
  "content.scheme": msg("Link scheme"),
  "artifacts.max_mb": msg("Artifact store per Bot (MB)"),
  "maps.tiles": msg("Map tiles"),
  "maps.glyphs": msg("Map lettering"),
  "maps.cache_mb": msg("Map cache (MB)"),
  "mail.enabled": msg("Mail"),
  "mail.domain": msg("Mail domain"),
  "mail.addr": msg("SMTP listen address"),
  "mail.max_size_mb": msg("Largest message (MB)"),
  "mail.tls_cert": msg("TLS certificate file"),
  "mail.tls_key": msg("TLS key file"),
  "context.window": msg("Fallback context window"),
  "context.compact_at": msg("Compact at"),
  "runs.max_duration": msg("Max run duration"),
  "changes.enabled": msg("Track workspace changes"),
  "changes.max_file_mb": msg("Largest file kept (MB)"),
  "changes.keep_days": msg("Keep history for (days)"),
  "filter.enabled": msg("Filter tool results"),
  "filter.max_chars": msg("Longest result checked (characters)"),
  "rules.approval_policy": msg("Operator approval policy"),
  "rules.output_policy": msg("Operator output policy"),
  debug: msg("Debug logging"),
  "search.engine": msg("Engine"),
  http_addr: msg("Listen address"),
  public_url: msg("Public URL"),
  cp_url: msg("Control plane URL"),
  cp_network: msg("Control plane network"),
  worker_addr: msg("Workers' listen address"),
  "caddy.admin": msg("Caddy admin API"),
  "caddy.upstream": msg("Silo's address from Caddy"),
  "caddy.mode": msg("Certificates"),
  "caddy.email": msg("Let's Encrypt email"),
  "caddy.dns_provider": msg("DNS provider"),
  "caddy.dns_resolvers": msg("DNS check resolvers"),
  data_dir: msg("Data directory"),
  database_url: msg("Database URL"),
  docker_host: msg("Docker host"),
  bot_image: msg("Bot image"),
  mcp_stdio_image: msg("STDIO MCP image"),
  "images.pull": msg("Pull images"),
  "bot_limits.memory_mb": msg("Memory per Bot (MB)"),
  "bot_limits.pids": msg("Processes per Bot"),
  "drives.image": msg("Drive sidecar image"),
  "drives.mount_root": msg("Drive mount root"),
  "drives.cache_max_size": msg("Drive cache limit"),
  "egress.enabled": msg("Network filter"),
  "egress.image": msg("Gateway image"),
  "egress.subnet_pool": msg("Address pool"),
  "egress.block": msg("Blocked hosts"),
  "egress.trust": msg("Trusted hosts"),
  "egress.pass": msg("Hosts without inspection"),
  "egress.feeds": msg("Threat lists"),
  "egress.dns": msg("DNS servers"),
  "egress.block_private": msg("Block private addresses"),
  "egress.allow": msg("Exceptions"),
  "reader.render": msg("Render pages that need scripts"),
  "reader.block_private": msg("Block private addresses"),
  "reader.allow": msg("Exceptions"),
  "reader.github_token": msg("GitHub token"),
  "outbound.block_private": msg("Block private addresses"),
  "outbound.allow": msg("Exceptions"),
  "auth.password": msg("Password sign-in"),
  "auth.trusted_proxies": msg("Trusted proxies"),
  "auth.host_cookie": msg("Host-only session cookie"),
  "oidc.issuer": msg("Issuer"),
  "oidc.client_id": msg("Client ID"),
  "oidc.client_secret": msg("Client secret"),
  "oidc.scopes": msg("Scopes"),
  "oidc.label": msg("Button label"),
  "oidc.auto_create": msg("Create accounts on sign-in"),
  "oidc.trust_email": msg("Trust the provider's emails"),
  "oidc.allowed_domains": msg("Allowed email domains"),
  "oidc.groups_claim": msg("Groups claim"),
  "oidc.admin_group": msg("Admin group"),
  "bootstrap.email": msg("Email"),
  "bootstrap.password": msg("Password"),
};

export const HINTS: Record<string, string> = {
  "maps.tiles": msg("A TileJSON address or a tile address with {z}/{x}/{y}, of vector tiles in the OpenMapTiles layout. Set it to off to draw maps on a plain outline of the world and fetch nothing."),
  "maps.glyphs": msg("Where the lettering on a map comes from, with {fontstack} and {range}; it has to carry Noto Sans. Set it to off for maps without names."),
  "maps.cache_mb": msg("Disk the control plane may fill with map tiles it fetched, under the data folder. The oldest go first."),
  worker_addr: msg("A second port that serves only what a Bot's machine and a connector's sidecar call. The network filter forwards them here, so nothing behind the filter can open the console. It must be reachable where the Control plane URL's host is, and needs no TLS. Empty turns it off: the filter then forwards to the main port. Restart required."),
  cp_network: msg("Only when Silo itself runs as a container on a network of your container engine: its name. The network filter's gateway and the drive sidecars join it and reach Silo by the name in Control plane URL, so Silo's port need not be open on the host. Empty when Silo runs on the host. SiloOS sets it."),
  "caddy.upstream": msg("Where that Caddy reaches Silo, as host:port. Empty means this machine, on Silo's listen port. Set it when Caddy is a container of its own, and name Caddy's address in Trusted proxies. SiloOS sets it."),
  "caddy.admin": msg("A Caddy server Silo configures itself: HTTPS for the Public URL's name and the content domain. unix//path/to/admin.sock or http://host:port. SiloOS sets it."),
  "caddy.mode": msg("Automatic uses Let's Encrypt for a public domain and Silo's own certificate authority for an address or a name on the local network. Browsers warn about Silo's own until its root certificate is installed on the device."),
  "caddy.email": msg("Optional: Let's Encrypt writes here before a certificate would expire unrenewed."),
  "caddy.dns_resolvers": msg("Where Caddy checks that the DNS provider's record is up before Let's Encrypt is told to look: comma-separated IPs, each optionally with a port (1.1.1.1, 8.8.8.8). Set it when this network's own DNS answers for the domain, which hides the public record. Empty uses the system's."),
  "bot_limits.memory_mb": msg("The most memory one Bot's machine may use, Chromium included. 0 is no limit; at least 512. Applies when a machine next starts."),
  "bot_limits.pids": msg("The most processes and threads one Bot's machine may run at once, which stops a runaway build or a fork bomb. 0 is no limit. Applies when a machine next starts."),
  "context.window": msg("Tokens, used when the provider does not report one (OpenRouter does). Per-model overrides go in silo.yaml under context.windows."),
  "context.compact_at": msg("Fraction of the window (0.1–0.98) at which a run summarizes its history before the next model call."),
  "changes.max_file_mb": msg("A bigger file is recorded by its size only, never its content. 1 to 100."),
  "changes.keep_days": msg("Older snapshots are forgotten. 1 to 365."),
  "filter.max_chars": msg("A longer result is passed on marked as unchecked. 1000 to 400000."),
  "rules.approval_policy": msg("Read before a Bot's own auto-approval policy, whenever a rule is set to Auto. Says what may run without a human. Empty means the Bot's own policy stands alone."),
  "rules.output_policy": msg("Read before a Bot's own output policy, whenever a result is set to Check. Says what makes a result suspicious (flagged) or malicious (withheld). Empty means the Bot's own policy stands alone."),
  "runs.max_duration": msg("How long one run may go on (120m, 2h). -1 is unlimited. A lead waiting on its subagents counts its sleep toward this."),
  "knowledge.sync_interval": msg("A Go duration such as 15m or 1h (minimum 1m)."),
  "knowledge.ocr": msg("Reads scanned PDF pages and image files (English and Polish) with tesseract in the Bot's box. A folder of photos makes syncing slow; turn it off for those."),
  "content.host": msg("Tunnels, live apps and public links are served at <kind>-<name>.<this domain>. Needs a wildcard DNS record and TLS certificate for *.<this domain> pointing at the control plane, on a domain separate from the control plane's own. Unset, local development uses localhost and the control plane's port."),
  "content.scheme": msg("http or https. Leave empty to follow the Public URL; set it when TLS ends at a proxy and the Public URL is an internal address."),
  "artifacts.max_mb": msg("Every version of what a Bot hands over is kept on its machine; past this the oldest versions go. 1 to 102400."),
  "mail.domain":
    msg("Every Bot's address is <name>@<this domain>. Point the domain's MX record at this server; until one does, nothing arrives. Changing it moves every address at once."),
  "mail.addr":
    msg("Where the control plane listens for SMTP, as host:port or :port. Other mail servers deliver to port 25, so publish or forward 25 to this port (or set :25 if the control plane may bind it). A reverse proxy for the web UI does not carry mail."),
  "mail.max_size_mb": msg("A message over this, attachments included, is refused. 1 to 50."),
  "mail.tls_cert": msg("A PEM certificate for STARTTLS, with the key below. Empty, a self-signed one is made at start, which is all that mail servers ask for."),
  "mail.tls_key": msg("The PEM private key that goes with the certificate."),
  "drives.mount_root": msg("Where drive mounts live, as a path the container engine sees."),
  "drives.cache_max_size": msg("The most one drive may cache on disk, such as 10G."),
  "outbound.block_private":
    msg("Refuses loopback, private (10.x, 172.16-31.x, 192.168.x), link-local and other internal addresses, and names that resolve to one, for everything Silo itself connects to because a user typed it: a connector's URL and sign-in, an Email or Calendar account, a skill's download address."),
  "egress.image": msg("The image the network filter's gateway runs as. Empty follows this Silo release. A change makes the gateway again within a minute."),
  bot_image: msg("The image every Bot's machine runs as. Empty follows this Silo release; a value here stays across upgrades. A running machine moves to a new image when it next starts."),
  mcp_stdio_image: msg("The image STDIO connectors run in, unless a connector names its own. Empty follows this Silo release."),
  "drives.image": msg("The image of each Bot's drive sidecar. Empty follows this Silo release."),
  "images.pull": msg("missing (the default) fetches an image from its registry only when the engine does not have it; always asks again every hour, for a tag that moves; never leaves loading images to you. Images built here (localhost/…) are never fetched."),
  "egress.subnet_pool": msg("One /24 is carved from this pool for each Bot's own network. Enough addresses for 256 Bots without overlap."),
  "egress.block":
    msg("Hosts no Bot may reach, one per line or comma-separated: example.com, *.example.com, an IP or a CIDR. A Bot's owner can add to this list from the Bot's Rules page, but never remove it."),
  "egress.trust": msg("Hosts reached without inspection even where a rule would check them, such as an internal package registry."),
  "egress.pass": msg("Hosts forwarded without being looked at, for a service the gateway would otherwise break (websockets, unusual TLS)."),
  "egress.dns":
    msg("The resolvers the gateway looks names up with, comma-separated IPs, each optionally with a port (1.1.1.1, 9.9.9.9, 10.0.0.53:5353). Empty uses the system's, as this server's own resolv.conf names them."),
  "egress.block_private":
    msg("Keeps every Bot's machine off loopback, private (10.x, 172.16-31.x, 192.168.x), link-local, carrier-grade NAT (Tailscale) and other internal addresses, and names that resolve to one. Off, they are all reachable but link-local and cloud metadata addresses. Loopback and the Bots' own networks are never reachable."),
  "egress.allow":
    msg("Internal addresses every Bot's machine may reach, comma-separated: an IP or a CIDR, optionally with one port (192.168.1.20, 10.0.5.0/24, 10.0.4.20:8080). Names are not taken. Also opens a link-local or metadata address while the block is off."),
  "egress.feeds":
    msg("Threat lists the gateway downloads and keeps current on its own. Three are built in, none needing a key: Spamhaus DROP, Emerging Threats' compromised IPs, and Hagezi's threat-intelligence domains. A host on one is blocked and recorded on the Bot's timeline."),
  "reader.render":
    msg("A page that is empty until its scripts run is loaded in the headless browser (Lightpanda) on the Bot's own machine, never on this server. Off, such a page is reported as needing a browser."),
  "reader.block_private":
    msg("Refuses loopback, private (10.x, 172.16-31.x, 192.168.x), link-local and other internal addresses, and names or redirects that lead to one, for the pages this server fetches because a Bot named their address. Leave it on unless your Bots should read sites on your own network."),
  "reader.allow":
    msg("Internal addresses the page reader may still reach, comma-separated: an IP or a CIDR, optionally with one port (10.0.4.20, 10.0.5.0/24, 127.0.0.1:8080). Names are not taken."),
  "reader.github_token":
    msg("GitHub repositories, issues and files are read through GitHub's API, which allows 60 requests an hour without a token. Any token lifts that to 5,000; it needs no permissions for public repositories."),
  "outbound.allow":
    msg("Internal addresses that stay reachable, comma-separated: an IP or a CIDR, optionally with one port (10.0.4.20, 10.0.5.0/24, 127.0.0.1:9223). Names are not taken."),
  "auth.password": msg("Off, people sign in with OIDC only. It only takes effect while OIDC is configured, so it cannot lock everyone out."),
  "auth.trusted_proxies":
    msg("IPs or CIDRs of the reverse proxies in front of Silo, comma-separated (127.0.0.1, 10.0.0.0/8). X-Forwarded-For is believed only from them. Behind a proxy with this unset, every visitor looks like the proxy and shares one sign-in limit."),
  "auth.host_cookie":
    msg("Names the session cookie __Host-silo_session, which only this exact host can set. Turn it on when tunnels live under the same domain as Silo (silo.example.com and *.tunnels.example.com): otherwise a tunnelled app can plant a session cookie and sign a visitor into another account. It needs an https Public URL and is ignored without one. Changing it signs everyone out once."),
  "oidc.issuer": msg("The provider's issuer URL, the one that serves /.well-known/openid-configuration."),
  "oidc.scopes": msg("Space-separated. openid is always asked for; add the scope that carries groups if the admin group is used."),
  "oidc.label": msg("The text of the button on the sign-in page."),
  "oidc.auto_create": msg("Makes an account the first time someone signs in, for anyone the provider lets sign in: narrow it with the allowed email domains. Off, only people who already have an account with the same verified email get in."),
  "oidc.trust_email": msg("Takes the provider's email as proven even when it does not say the address is verified, which many self-hosted providers never do. Turn it on only when nobody can pick their own email at the provider (no self sign-up): an email is what opens an existing account."),
  "oidc.allowed_domains": msg("Comma-separated. Limits creating accounts on sign-in to these email domains. Empty allows any."),
  "oidc.groups_claim": msg("The ID token claim that lists a person's groups."),
  "oidc.admin_group": msg("Members of this group are admins, checked at each sign-in. Empty leaves roles to Admin → Users."),
  "voice.enabled": msg("Read aloud on a Bot's messages, and Talk: a spoken conversation with a Bot. Off hides both everywhere."),
  "voice.max_minutes": msg("A call ends after this long."),
  "voice.idle_minutes": msg("A call nobody speaks in ends after this long."),
  "voice.opus_library": msg("Where libopus is when the control plane cannot find it (libopus.so.0). Calls need it; Read aloud does not."),
  "voice.webrtc.udp_port": msg("The one UDP port every call's audio uses. Publish it beside the HTTP port. Restart required."),
  "voice.webrtc.tcp_port": msg("A second route for networks that block UDP. Restart required."),
  "voice.webrtc.public_ips": msg("Comma-separated. The control plane's own public address when it is behind NAT. Restart required."),
  "voice.webrtc.ice_servers": msg("Comma-separated stun: or turn: addresses offered to the browser, for networks that block the call port. A TURN server's login goes in its address: turn:user:password@host:3478. Usually empty."),
};

export const PLACEHOLDERS: Record<string, string> = {
  "maps.tiles": "https://tiles.openfreemap.org/planet",
  "maps.glyphs": "https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf",
  "caddy.admin": "unix//run/caddy/admin.sock",
  "caddy.dns_resolvers": "1.1.1.1, 8.8.8.8",
  "voice.opus_library": "libopus.so.0",
  "voice.webrtc.public_ips": "203.0.113.7",
  "voice.webrtc.ice_servers": "turn:silo:password@turn.example.com:3478",
  "content.host": "content.example.com",
  "content.scheme": msg("follows Public URL"),
  "mail.domain": "bots.example.com",
  "mail.addr": ":2525",
  "mail.tls_cert": "self-signed",
  "mail.tls_key": "self-signed",
  "oidc.issuer": "https://id.example.com",
  "oidc.scopes": "openid email profile",
  "oidc.label": msg("Single sign-on"),
  "oidc.groups_claim": "groups",
  "oidc.allowed_domains": "example.com",
};

export const CONTEXT_NOTE = msg("When a conversation nears the model's context window, it is summarized into one turn. The thread keeps everything; the model sees the summary.");

export const RUNS_NOTE = msg("A run is one reply: every model call and tool call from a message to the answer.");

export const CHANGES_NOTE =
  msg("Each Bot's machine snapshots /workspace before and after every run, and the Changes pane shows the difference as diffs. The history stays on the Bot's own disk, beside the workspace. Drives, tmp/, bot/ and dependency folders are never read, and a Bot keeps at most 300 snapshots and 1 GB. Drives get a journal instead: what was written, deleted or renamed on them, without any content. Turning this off stops both; what was recorded stays.");

export const FILTER_NOTE =
  msg("Before a Bot reads what a tool brought back from outside (a web search, a mail, a connector's answer), the filter model judges it by the Bot's output policy: clean results pass, suspicious ones are handed over marked as untrusted, malicious ones are withheld. Each Bot's owner sets which actions are checked under Rules, Results. One model call per checked result; turning this off passes everything and keeps the rules.");

export const CONTAINERS_NOTE = msg("The container engine and the images a Bot's machine and its sidecars start from. A running Bot keeps its old image until its container is reset.");

export const RULES_NOTE =
  msg("The operator's layer of the rules engine. A rule here applies to every Bot; while it is locked an owner may make it stricter but not looser. The policy text below is read before a Bot's own, by the auto-approval model and the output filter.");

export const MEMORY_NOTE =
  msg("Memories in the prompt tells the Bot its preferences and lessons every time, and its facts in full while they are few, as a summary written in the background once they are many; nothing is searched while you wait, and the Bot looks up details with recall. Collecting has each Bot's Memory automation read a chat once it has been quiet for 10 minutes and keep what the Bot missed, and tidy the memories when many have piled up. Keep what was only shown lets it also keep preferences and lessons nobody stated; each waits, unused, until a later conversation shows it again. The embedding and memory save models are under Models.");

export const KNOWLEDGE_NOTE =
  msg("Folders the owner picks on a Bot's Knowledge page are indexed with the embedding model (under Models) and searched by the Bot's search_docs tool. Drive folders are re-checked four times less often. Turning this off stops syncing and hides the tool; what is already indexed stays. OCR is CPU work inside the Bot's box, one scan at a time per folder.");

export const CONTENT_NOTE =
  msg("What Bots make is served on a domain of its own, never the console's: tunnels into a Bot's machine at tunnel-<name>, live app artifacts at app-<name>, and public links at share-<name>. Changing the suffix moves all of them at once; private tunnels and apps ask their owner to sign in again.");

export const TUNNELS_NOTE =
  msg("Tunnels give the owner addresses for services running on a Bot's machine, at tunnel-<name>.<domain suffix>.");

export const ARTIFACTS_NOTE =
  msg("Each artifact a Bot hands over is pinned as it was, on the Bot's own disk beside the workspace, so a card never changes under the human. Deleting a chat forgets its artifacts.");

export const MAPS_NOTE =
  msg("A Bot's map widgets are drawn in the browser over map tiles. The console never asks the tile host itself: the control plane fetches each tile, keeps it, and hands it on, so the host sees one server and never who is looking at what. The default is OpenFreeMap, a free public service of OpenStreetMap data; point it at your own tile server to depend on nobody.");

export const VOICE_CALL_NOTE = msg("Read aloud and calls. A call is held in a chat: what you say and what the Bot answers are written there as text, and audio is never kept.");

export const VOICE_NETWORK_NOTE = msg("A call's audio travels over WebRTC to the control plane on its own port, beside the web address. Behind a firewall, publish the UDP port; the TCP port is the fallback.");

export const MAIL_NOTE =
  msg("Gives every Bot a receive-only address. The control plane runs its own small SMTP listener and files what arrives in the Bot's inbox, where the Bot reads it with list_mail and read_mail. Nothing is ever sent, so there is no relay or sender reputation to look after. On as soon as a domain is set; changes here apply within a few seconds, without a restart.");

export const NETWORK_NOTE =
  msg("Every Bot's machine has its own network with this gateway as its only way out, so a Bot cannot reach another Bot, nor your network unless you open it below. The gateway sees the host and the bytes, never the content of a connection it lets through. Each Bot's owner may tighten these lists from that Bot's Rules page, and may ask for a host to be allowed; nothing an owner does can loosen what is set here.");

export const INSIDE_NOTE =
  msg("What of your own network the Bots may use, such as a NAS, a printer or a model server on your LAN. Nothing by default. Only you can open it: a Bot's owner cannot, and Blocked hosts still win. A change reaches the gateway within 30 seconds, and every Bot is told what is open.");

export const READER_NOTE =
  msg("silo_runtime.web_read fetches a page from this server and returns its text. The address comes from a Bot, which may be repeating what a web page told it, so internal addresses are refused unless you open them here. Hosts on the network filter's block list are refused too.");

export const OUTBOUND_NOTE =
  msg("Silo makes these connections itself, so without this a user can point a connector at 127.0.0.1 or at a machine on your network and read what answers. Turn it on when people you do not fully trust have accounts. A library connector you pointed at an internal address (the Lightpanda preset) keeps working for as long as a Bot's copy still points where yours does. This does not cover the models, search or sign-in providers you set up here, and it does not limit what a Bot's own machine can reach.");

export const AUTH_NOTE =
  msg("Wrong passwords, two-factor codes and invite links are limited per account and address: five tries, then a wait that doubles from 30 seconds to 15 minutes.");

export const OIDC_NOTE =
  msg("One OpenID Connect provider (Authentik, Keycloak, Google, Entra and the like). On when the issuer and client ID are set. An account is matched by the email the provider has verified.");

export const HTTPS_NOTE = msg("Silo configures Caddy in front of itself: Public URL's name and the content domain, from Let's Encrypt or Silo's own certificate authority. On SiloOS the machine's own name and addresses are HTTPS too, with Silo's own authority, before there is any domain.");
export const BOOTSTRAP_NOTE = msg("First admin only. Ignored after a user exists. Restart required.");

export function groupOf(key: string) {
  if (key.startsWith("caddy.")) return "https";
  if (key === "model" || key === "model_title" || key === "model_approval" || key === "model_filter" || key === "model_subagent" || key === "model_memory" || key === "model_decision" || key === "embedding_model" || key === "model_image") return "models";
  if (key === "transcribe_model" || key === "model_voice" || key === "voice.speech_model" || key === "voice.transcribe_model") return "voice_models";
  if (key.startsWith("voice.webrtc.") || key === "voice.opus_library") return "voice_network";
  if (key.startsWith("voice.")) return "voice";
  if (key.startsWith("memory.")) return "memory";
  if (key.startsWith("knowledge.")) return "knowledge";
  if (key.startsWith("tunnels.")) return "tunnels";
  if (key.startsWith("content.")) return "content";
  if (key.startsWith("artifacts.")) return "artifacts";
  if (key.startsWith("maps.")) return "maps";
  if (key.startsWith("mail.")) return "mail";
  if (key.startsWith("context.")) return "context";
  if (key.startsWith("runs.")) return "runs";
  if (key.startsWith("changes.")) return "changes";
  if (key.startsWith("filter.")) return "filter";
  if (key.startsWith("rules.")) return "rules";
  if (key.startsWith("drives.") || key.startsWith("images.") || key === "docker_host" || key === "bot_image" || key === "mcp_stdio_image" || key.startsWith("bot_limits.")) return "containers";
  if (key.startsWith("providers.")) return "providers";
  if (key.startsWith("search.")) return "search";
  if (key.startsWith("reader.")) return "reader";
  if (key.startsWith("bootstrap.")) return "bootstrap";
  if (key.startsWith("egress.")) return "network";
  if (key.startsWith("outbound.")) return "outbound";
  if (key.startsWith("auth.")) return "auth";
  if (key.startsWith("oidc.")) return "oidc";
  return "server";
}

// dnsField is the DNS provider setting a caddy.dns.<id>.<key> names.
function dnsField(key: string, dns: CaddyDNSProvider[]) {
  const d = /^caddy\.dns\.(.+)\.(.+)$/.exec(key);
  return d ? dns.find((x) => x.id === d[1])?.fields.find((x) => x.key === d[2]) : undefined;
}

export function labelOf(key: string, engines: SearchEngine[], providers: Provider[], dns: CaddyDNSProvider[] = []) {
  if (LABELS[key]) return t(LABELS[key]);
  const df = dnsField(key, dns);
  if (df) return df.label;
  const p = /^providers\.(.+)\.(.+)$/.exec(key);
  if (p) {
    const prov = providers.find((x) => x.id === p[1]);
    const f = prov?.fields.find((x) => x.key === p[2]);
    if (f?.label) return f.label;
  }
  const m = /^search\.(.+)\.(.+)$/.exec(key);
  if (m) {
    const eng = engines.find((e) => e.id === m[1]);
    const f = eng?.fields.find((x) => x.key === m[2]);
    if (f?.label) return f.label;
  }
  return key;
}

// hintOf is the sentence under a field: ours, else the one the provider or
// search engine declares for its own setting.
export function hintOf(key: string, engines: SearchEngine[], providers: Provider[], dns: CaddyDNSProvider[] = []) {
  if (HINTS[key]) return t(HINTS[key]);
  const df = dnsField(key, dns);
  if (df) return df.description || undefined;
  const p = /^providers\.(.+)\.(.+)$/.exec(key);
  if (p) return providers.find((x) => x.id === p[1])?.fields.find((x) => x.key === p[2])?.description || undefined;
  const m = /^search\.(.+)\.(.+)$/.exec(key);
  if (m) return engines.find((e) => e.id === m[1])?.fields.find((x) => x.key === m[2])?.description || undefined;
  return undefined;
}

/** The example a field shows while empty. */
export function placeholderOf(key: string): string | undefined {
  return PLACEHOLDERS[key] ? t(PLACEHOLDERS[key]) : undefined;
}
