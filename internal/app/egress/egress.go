// Package egress is the control plane's side of the network filter: it runs the
// silo-egress gateway (one per container engine), gives every Bot box and STDIO
// sidecar its own internal network carved from a hidden pool, pushes the whole
// desired state (clients, lists, the CA, the CP link) to the gateway, and reads
// back what it blocked and flagged.
package egress

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"gorm.io/gorm"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/app/access"
	"silo.agent/internal/config"
	"silo.agent/internal/db"
	"silo.agent/internal/dockerx"
	"silo.agent/internal/egress"
	"silo.agent/internal/ids"
)

// gatewayID is the single EgressHost row.
const gatewayID = "gateway"

// caID is the single EgressCA row.
const caID = "default"

// Tick is how often the control plane reconciles the gateway and its client
// networks.
const Tick = 30 * time.Second

// cpLinkPort is where the gateway forwards a client's control-plane link.
func cpLinkPort() string {
	_, port, err := splitHostPort(egress.DefaultCPLinkAddr)
	if err != nil || port == "" {
		return "8443"
	}
	return port
}

// Service owns the gateway, every client's network, the CA and the gateway
// session.
type Service struct {
	db     *gorm.DB
	docker dockerx.Host
	store  *config.Store
	cfg    func() config.Config

	// OnEvents and OnTraffic are the ingest sinks: the audit timeline and the
	// per-minute traffic sums (wired in app.New). Nil drops the report.
	OnEvents  func(events []*v1.EgressEvent)
	OnTraffic func(rows []*v1.EgressTrafficRow)

	hub *hub
	// render builds the state sent to the gateway; nil is renderApply (a seam
	// for tests).
	render func() (*v1.EgressApply, error)

	mu      sync.Mutex
	problem string
	runtime string // the engine type, asked once (rt guards it)
	rt      sync.Mutex

	// build serializes everything that creates or removes the gateway and the
	// client networks: two clients starting at once would each create a
	// gateway, and Reconcile would drop a network another client is still
	// setting up.
	build sync.Mutex

	// ResolvConfs are where the system's resolvers are read when the
	// operator named none (egress.dns), first file with a usable one wins:
	// systemd-resolved's list of its own upstreams, then the file every
	// program reads. In that order because /etc/resolv.conf is the less
	// telling of the two wherever both exist: on a host with resolved it
	// names only the 127.0.0.53 stub, and in a control plane that is a
	// container on an engine network (cp_network, with the host's
	// /run/systemd/resolve bound in) it names that network's own DNS, which
	// the gateway is not on.
	ResolvConfs []string
}

// DefaultResolvConfs is Service.ResolvConfs on a real host.
var DefaultResolvConfs = []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"}

func New(gdb *gorm.DB, d dockerx.Host, store *config.Store, cfg func() config.Config) *Service {
	return &Service{db: gdb, docker: d, store: store, cfg: cfg, hub: &hub{}, ResolvConfs: DefaultResolvConfs}
}

// Enabled reports whether the network filter is on and usable on this engine.
// A plain Docker engine is refused until the filter has been tested against it.
func (s *Service) Enabled() bool {
	if s == nil || s.docker == nil || s.db == nil {
		return false
	}
	if !s.cfg().Egress.Enabled {
		return false
	}
	return s.engine() != "docker"
}

// engine is the container engine's type. The answer is kept once the API has
// given one: the engine behind a running CP does not change, and Enabled is
// asked on every container start. A failed ask is not kept.
func (s *Service) engine() string {
	s.rt.Lock()
	defer s.rt.Unlock()
	if s.runtime == "" {
		if rt, err := s.docker.Runtime(context.Background()); err == nil {
			s.runtime = rt
		}
	}
	return s.runtime
}

// Problem is the last gateway failure, shown to admins. Empty when healthy.
func (s *Service) Problem() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.problem
}

// clearProblem clears the problem only while it is still msg, so a later
// problem of another kind is not hidden.
func (s *Service) clearProblem(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.problem == msg {
		s.problem = ""
	}
}

func (s *Service) setProblem(e error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e == nil {
		s.problem = ""
		return
	}
	s.problem = e.Error()
}

func splitHostPort(addr string) (string, string, error) {
	host, port, err := splitHostPortRaw(addr)
	return host, port, err
}

func splitHostPortRaw(addr string) (string, string, error) {
	i := strings.LastIndexByte(addr, ':')
	if i < 0 {
		return addr, "", nil
	}
	return addr[:i], addr[i+1:], nil
}

// cpAddr is host:port the gateway forwards a client's control-plane link to:
// cp_url's host at the workers' own port (worker_addr), where only what a box
// or a sidecar calls is served, so nothing behind the filter reaches the
// console through the link. With no such listener it is cp_url's own port.
func (s *Service) cpAddr() string {
	raw := strings.TrimSpace(s.cfg().CPURL)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		if port := s.cfg().WorkerPort(); port != "" && port != "0" {
			return net.JoinHostPort(u.Hostname(), port)
		}
		if u.Port() != "" {
			return u.Host
		}
		// A URL with no port means the scheme's; the gateway dials host:port.
		port := "80"
		if u.Scheme == "https" {
			port = "443"
		}
		return net.JoinHostPort(u.Hostname(), port)
	}
	return raw
}

// Ensure brings the gateway up (when enabled) and attaches it to every client
// network. It is cheap once the gateway is connected.
func (s *Service) Ensure(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	s.build.Lock()
	_, err := s.ensureGateway(ctx)
	s.build.Unlock()
	if err != nil {
		s.setProblem(err)
		return err
	}
	s.setProblem(nil)
	s.Apply()
	return nil
}

// ensureGateway makes sure the gateway container exists and is attached to
// every client network. The caller holds build.
func (s *Service) ensureGateway(ctx context.Context) (string, error) {
	var host db.EgressHost
	s.db.Where("id = ?", gatewayID).Limit(1).Find(&host)
	id := host.ContainerID
	if id != "" {
		st, err := s.docker.Inspect(ctx, id)
		switch {
		case err == nil && s.docker.Outdated(ctx, st, "egress", s.cfg().EgressImage()) != "":
			// A new release or a rebuilt tag: the gateway is made again at
			// once, running or not. It keeps .2 on every client network
			// (GatewayAddr), so the boxes lose their way out only for the
			// seconds the new one takes to start and dial in.
			log.Printf("egress: the gateway is outdated; recreating it")
			s.docker.DropEgress(ctx, id)
			id = ""
		case err == nil && st.Running:
		case err == nil:
			if s.docker.Start(ctx, st.ID) == nil {
				id = st.ID
			} else {
				s.docker.DropEgress(ctx, id)
				id = ""
			}
		case dockerx.IsNotFound(err):
			id = ""
		default:
			return "", err
		}
	}
	if id == "" {
		// A container with no row behind it (a fresh database, a lost row)
		// holds a token nobody knows the hash of: reusing it would leave the
		// gateway refused for good. Remove it and start one with a new token.
		if old, err := s.docker.EgressID(ctx); err != nil {
			return "", err
		} else if old != "" {
			s.docker.DropEgress(ctx, old)
		}
		token := ids.New() + ids.New()
		cid, err := s.docker.EgressUp(ctx, dockerx.EgressSpec{
			Image: s.cfg().EgressImage(),
			Env: []string{
				"SILO_CP_URL=" + s.cfg().CPURL,
				"SILO_EGRESS_TOKEN=" + token,
			},
			Primary: strings.TrimSpace(s.cfg().CPNetwork),
		})
		if err != nil {
			return "", err
		}
		id = cid
		host.ID = gatewayID
		host.ContainerID = id
		host.TokenHash = ids.Hash(token)
		if err := s.db.Save(&host).Error; err != nil {
			return "", err
		}
	}
	// Attach to every client network; a network created after the gateway
	// started is joined here.
	var clients []db.EgressClient
	s.db.Find(&clients)
	for _, c := range clients {
		if err := s.docker.EnsureNetwork(ctx, c.Network, c.Subnet, c.ID); err != nil {
			return "", err
		}
		if err := s.docker.NetworkConnect(ctx, c.Network, id, GatewayAddr(c.Subnet)); err != nil {
			return "", err
		}
	}
	return id, nil
}

// GatewayAddr is the gateway's fixed address on a client subnet: the first
// after the engine's bridge (.1). A client is told it once, at create (its DNS
// and its control-plane link), so a gateway made again must come back at the
// same address or every existing client loses its way out.
func GatewayAddr(subnet string) string {
	p, err := netip.ParsePrefix(subnet)
	if err != nil || !p.Addr().Is4() {
		return ""
	}
	return p.Masked().Addr().Next().Next().String()
}

// ClientNetwork gives a client container its own internal network and the
// gateway it reaches the internet through. Nil is returned when the filter is
// off (today's unfiltered network); an error when it is on but could not be
// set up, so the caller refuses to start an unfiltered client.
func (s *Service) ClientNetwork(ctx context.Context, kind, botID, connectorID, name string) (*dockerx.ClientNet, error) {
	if !s.Enabled() {
		return nil, nil
	}
	row, addr, err := s.ensureClient(ctx, kind, botID, connectorID, name)
	if err != nil {
		s.setProblem(err)
		return nil, err
	}
	s.setProblem(nil)
	s.Apply()
	cert, _, err := s.caPEM()
	if err != nil {
		s.setProblem(err)
		return nil, err
	}
	return &dockerx.ClientNet{
		Network: row.Network,
		DNS:     addr,
		CPURL:   "http://" + addr + ":" + cpLinkPort(),
		CA:      string(cert),
	}, nil
}

// ensureClient finds or creates a client row, carves its subnet, makes its
// network and returns the gateway's address on it.
func (s *Service) ensureClient(ctx context.Context, kind, botID, connectorID, name string) (*db.EgressClient, string, error) {
	s.build.Lock()
	defer s.build.Unlock()

	var row db.EgressClient
	q := s.db.Where("kind = ? AND bot_id = ? AND connector_id = ?", kind, botID, connectorID)
	if err := q.Limit(1).Find(&row).Error; err != nil {
		return nil, "", err
	}
	if row.ID == "" {
		taken := map[string]bool{}
		for _, u := range s.clientRows() {
			taken[u.Subnet] = true
		}
		// A network left behind by a lost row still holds its subnet on the
		// engine; never hand the same one out twice.
		if nets, err := s.docker.ListClientNetworks(ctx); err == nil {
			for _, n := range nets {
				if n.Subnet != "" {
					taken[n.Subnet] = true
				}
			}
		}
		subnet, err := s.carve(taken)
		if err != nil {
			return nil, "", err
		}
		row = db.EgressClient{
			ID:          ids.New(),
			Kind:        kind,
			BotID:       botID,
			ConnectorID: connectorID,
			Name:        name,
			Subnet:      subnet,
			Network:     networkName(kind, botID, connectorID),
		}
		if err := s.db.Create(&row).Error; err != nil {
			return nil, "", err
		}
	}
	if err := s.docker.EnsureNetwork(ctx, row.Network, row.Subnet, row.ID); err != nil {
		return nil, "", err
	}
	gid, err := s.ensureGateway(ctx)
	if err != nil {
		return nil, "", err
	}
	addr, err := s.docker.NetworkAddr(ctx, gid, row.Network)
	if err != nil {
		return nil, "", err
	}
	if addr == "" {
		return nil, "", errors.New("the gateway has no address on the client network")
	}
	return &row, addr, nil
}

// Filters reports whether a Bot's box reaches the internet through the
// gateway: the filter is on and the container sits on the Bot's client
// network. A box made before the filter was turned on, or while it was off,
// does not, and a stand-in secret would reach the internet unswapped there.
func (s *Service) Filters(ctx context.Context, botID, containerID string) bool {
	if !s.Enabled() || containerID == "" {
		return false
	}
	st, err := s.docker.Inspect(ctx, containerID)
	if err != nil {
		return false
	}
	return slices.Contains(st.Networks, networkName("bot", botID, ""))
}

// StaleCA reports whether a client container sits behind the gateway but was
// created trusting a certificate the gateway no longer signs with: the CA was
// rotated (or the box predates being given one), so every HTTPS call it makes
// fails until it is made again. kind is "bot" or "stdio". A container off its
// client network is not stale here: it never went through the gateway.
func (s *Service) StaleCA(st dockerx.State, kind, botID, connectorID string) bool {
	if !s.Enabled() || !slices.Contains(st.Networks, networkName(kind, botID, connectorID)) {
		return false
	}
	var row db.EgressCA
	s.db.Where("id = ?", caID).Limit(1).Find(&row)
	if row.ID == "" {
		// No CA yet: the next ClientNetwork makes one, and this box was made
		// with none to trust.
		return true
	}
	return st.CAHash != ids.Hash(string(row.CertPEM))
}

// networkName is a client's internal network name.
func networkName(kind, botID, connectorID string) string {
	if kind == "stdio" {
		return "silo-egress-mcp-" + connectorID
	}
	return "silo-egress-bot-" + botID
}

// carve returns the lowest free /24 in the pool.
func (s *Service) carve(taken map[string]bool) (string, error) {
	pool := s.cfg().EgressPool()
	if !pool.Addr().Is4() {
		return "", errors.New("egress.subnet_pool must be IPv4")
	}
	block := uint32(1) << (32 - config.EgressSubnetBits)
	base := pool.Masked().Addr().As4()
	start := binary.BigEndian.Uint32(base[:])
	size := uint32(1) << (32 - pool.Bits())
	for off := uint32(0); off+block <= size; off += block {
		v := start + off
		p := netip.PrefixFrom(netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), config.EgressSubnetBits)
		if !taken[p.String()] {
			return p.String(), nil
		}
	}
	return "", errors.New("the egress subnet pool is exhausted")
}

// caPEM returns the installation's CA, generating one on first use.
func (s *Service) caPEM() ([]byte, []byte, error) {
	var row db.EgressCA
	s.db.Where("id = ?", caID).Limit(1).Find(&row)
	if row.ID != "" {
		return row.CertPEM, row.KeyPEM, nil
	}
	cert, key, err := egress.GenerateCA("Silo network filter", time.Now())
	if err != nil {
		return nil, nil, err
	}
	row = db.EgressCA{ID: caID, CertPEM: cert, KeyPEM: key}
	if err := s.db.Create(&row).Error; err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

// Rotate makes a new CA and pushes it to the gateway.
func (s *Service) Rotate(ctx context.Context) error {
	cert, key, err := egress.GenerateCA("Silo network filter", time.Now())
	if err != nil {
		return err
	}
	s.db.Where("id = ?", caID).Delete(&db.EgressCA{})
	if err := s.db.Create(&db.EgressCA{ID: caID, CertPEM: cert, KeyPEM: key}).Error; err != nil {
		return err
	}
	s.Apply()
	return nil
}

// clientRows returns every client the CP knows.
func (s *Service) clientRows() []db.EgressClient {
	var out []db.EgressClient
	s.db.Order("created_at").Find(&out)
	return out
}

// renderApply builds the whole desired state.
func (s *Service) renderApply() (*v1.EgressApply, error) {
	cert, key, err := s.caPEM()
	if err != nil {
		return nil, err
	}
	clients := s.clientRows()
	apply := &v1.EgressApply{
		Operator: s.operatorLists(),
		CaCert:   cert,
		CaKey:    key,
		CpAddr:   s.cpAddr(),
		Feeds:    s.feeds(),
	}
	apply.DnsServers, _ = s.dnsServers()
	apply.Internal = s.internal()
	seenBot := map[string]bool{}
	for _, c := range clients {
		apply.Clients = append(apply.Clients, &v1.EgressClient{
			Subnet:      c.Subnet,
			Kind:        c.Kind,
			BotId:       c.BotID,
			ConnectorId: c.ConnectorID,
			Name:        c.Name,
		})
		if c.BotID != "" && !seenBot[c.BotID] {
			seenBot[c.BotID] = true
			apply.Bots = append(apply.Bots, s.renderBot(c.BotID))
		}
	}
	return apply, nil
}

// internal is what of the operator's own network the clients reach. The pool
// their own networks are carved from is never among it, so opening 10.0.0.0/8
// does not let one Bot reach another's box.
func (s *Service) internal() *v1.EgressInternal {
	cfg := s.cfg()
	open, allow := cfg.EgressInternal()
	return &v1.EgressInternal{Open: open, Allow: allow, Never: []string{cfg.EgressPool().String()}}
}

// dnsServers are the resolvers the gateway is told to use, and where they came
// from: the operator's egress.dns ("settings"), else the system's ("system"),
// else none (""), when the gateway keeps to what its engine gave it.
//
// The system's are read here, on the control plane, rather than in the
// gateway: the gateway's own resolv.conf is the engine's, which lists the
// client networks' DNS and, after a restart, nothing else.
func (s *Service) dnsServers() ([]string, string) {
	if servers := s.cfg().EgressDNS(); len(servers) > 0 {
		return servers, "settings"
	}
	for _, p := range s.ResolvConfs {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if servers := egress.ResolvConfServers(string(b)); len(servers) > 0 {
			return servers, "system"
		}
	}
	return nil, ""
}

// operatorLists is the operator's floor, from silo.yaml.
func (s *Service) operatorLists() *v1.EgressHostLists {
	e := s.cfg().Egress
	return &v1.EgressHostLists{Block: e.Block, Trust: e.Trust, Pass: e.Pass}
}

func (s *Service) feeds() []*v1.EgressFeed {
	var out []*v1.EgressFeed
	for _, f := range s.cfg().EgressFeeds() {
		if strings.TrimSpace(f.ID) == "" || strings.TrimSpace(f.URL) == "" {
			continue
		}
		out = append(out, &v1.EgressFeed{Id: f.ID, Url: f.URL, Format: f.Format})
	}
	return out
}

// renderBot is what the gateway needs about one Bot: its own network lists and
// the switch for anything that is not HTTP, its surrogate secrets (the box
// holds the stand-in; the gateway swaps in the real value for the allowed hosts
// and the stand-in back in their answers) and the values of its plain secrets
// (seeing one leave is a flag). A channel's own secrets are the CP's, never the
// Bot's, so they are left out.
func (s *Service) renderBot(botID string) *v1.EgressBot {
	var row db.Bot
	s.db.Where("id = ?", botID).Limit(1).Find(&row)
	var secrets []db.Secret
	s.db.Where("bot_id = ? AND name NOT LIKE ?", botID, "channel.%").Find(&secrets)
	bot := &v1.EgressBot{
		BotId:          botID,
		Lists:          s.botLists(botID),
		OtherProtocols: row.OtherProtocols,
	}
	for _, sec := range secrets {
		if sec.Value == "" {
			continue
		}
		if sec.Mode != "plain" && sec.Surrogate != "" {
			hosts := secretHosts(sec.Hosts)
			if len(hosts) == 0 {
				continue
			}
			bot.Surrogates = append(bot.Surrogates, &v1.EgressSurrogate{
				Name: sec.Name, Surrogate: sec.Surrogate, Real: sec.Value, Hosts: hosts, Body: sec.SwapBody,
			})
			continue
		}
		bot.PlainSecrets = append(bot.PlainSecrets, sec.Value)
	}
	return bot
}

// botLists is a Bot's own entries, laid over the operator's floor by the
// gateway. The operator's lists are sent separately and always win.
func (s *Service) botLists(botID string) *v1.EgressHostLists {
	var rows []db.EgressPattern
	s.db.Where("bot_id = ?", botID).Order("created_at").Find(&rows)
	out := &v1.EgressHostLists{}
	for _, r := range rows {
		switch r.Kind {
		case "block":
			out.Block = append(out.Block, r.Pattern)
		case "trust":
			out.Trust = append(out.Trust, r.Pattern)
		case "pass":
			out.Pass = append(out.Pass, r.Pattern)
		}
	}
	return out
}

// Blocked reports whether host is one the Bot may not reach: on the
// operator's block list or the Bot's own. The gateway holds boxes to these
// lists; the control plane asks for the pages it reads on a Bot's word, which
// never pass the gateway. The threat feeds are the gateway's alone.
func (s *Service) Blocked(botID, host string) bool {
	if s == nil {
		return false
	}
	if egress.Covers(s.cfg().Egress.Block, host) {
		return true
	}
	if botID == "" {
		return false
	}
	var patterns []string
	s.db.Model(&db.EgressPattern{}).Where("bot_id = ? AND kind = ?", botID, "block").Pluck("pattern", &patterns)
	return egress.Covers(patterns, host)
}

// secretHosts reads a secret's stored JSON host list, or nil.
func secretHosts(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	if json.Unmarshal([]byte(raw), &out) != nil {
		return nil
	}
	return out
}

// Apply tells a connected gateway its state changed; a gateway that is away
// gets the whole state on its next connect. It never waits: the session's
// sender renders the state itself when it is next free, so changes made in a
// burst cost one apply, and the gateway always gets the newest state — two
// callers rendering their own could push the older one last.
func (s *Service) Apply() {
	if s == nil {
		return
	}
	if sess := s.hub.get(); sess != nil {
		sess.poke()
	}
}

// Drop removes a Bot's client network (DeleteBot). The container must be gone
// first.
func (s *Service) Drop(ctx context.Context, botID string) {
	if s == nil {
		return
	}
	s.build.Lock()
	var rows []db.EgressClient
	s.db.Where("bot_id = ?", botID).Find(&rows)
	for _, r := range rows {
		s.dropClient(ctx, &r)
	}
	s.build.Unlock()
	s.Apply()
}

// DropConnector removes a STDIO sidecar's client network.
func (s *Service) DropConnector(ctx context.Context, connectorID string) {
	if s == nil {
		return
	}
	s.build.Lock()
	var rows []db.EgressClient
	s.db.Where("connector_id = ?", connectorID).Find(&rows)
	for _, r := range rows {
		s.dropClient(ctx, &r)
	}
	s.build.Unlock()
	s.Apply()
}

// dropClient removes one client's network and row. The caller holds build.
func (s *Service) dropClient(ctx context.Context, r *db.EgressClient) {
	if s.docker != nil {
		if gid, _ := s.docker.EgressID(ctx); gid != "" {
			_ = s.docker.NetworkDisconnect(ctx, r.Network, gid)
		}
		_ = s.docker.DropNetwork(ctx, r.Network)
	}
	s.db.Where("id = ?", r.ID).Delete(&db.EgressClient{})
}

// Reconcile reclaims client rows and networks whose Bot or connector is gone,
// and makes sure the gateway is up.
func (s *Service) Reconcile(ctx context.Context) {
	if !s.Enabled() || s.db == nil {
		return
	}
	s.build.Lock()
	gateway := s.reconcile(ctx)
	s.build.Unlock()
	if gateway {
		if err := s.Ensure(ctx); err != nil {
			log.Printf("egress: %v", err)
		}
	}
}

// reconcile is Reconcile under build; it reports whether a gateway is still
// needed.
func (s *Service) reconcile(ctx context.Context) bool {
	rows := s.clientRows()
	live := map[string]bool{}
	for i := range rows {
		r := &rows[i]
		live[r.Network] = true
		gone := false
		switch r.Kind {
		case "bot":
			var n int64
			s.db.Model(&db.Bot{}).Where("id = ?", r.BotID).Count(&n)
			gone = n == 0
		case "stdio":
			var n int64
			s.db.Model(&db.BotConnector{}).Where("id = ?", r.ConnectorID).Count(&n)
			gone = n == 0
		}
		if gone {
			delete(live, r.Network)
			s.dropClient(ctx, r)
		}
	}
	gid, _ := s.docker.EgressID(ctx)
	if nets, err := s.docker.ListClientNetworks(ctx); err == nil {
		// The gateway must let go of an orphan network before it can go.
		s.detach(ctx, gid, nets, live)
	}
	// A CP with no clients needs no gateway: remove it (and any network left
	// behind by a lost row), so a fresh store never inherits a stale one.
	if len(live) == 0 {
		for _, n := range s.listNetworks(ctx) {
			_ = s.docker.DropNetwork(ctx, n.Name)
		}
		if gid != "" {
			s.docker.DropEgress(ctx, gid)
		}
		return false
	}
	return true
}

func (s *Service) listNetworks(ctx context.Context) []dockerx.NetworkInfo {
	nets, err := s.docker.ListClientNetworks(ctx)
	if err != nil {
		return nil
	}
	return nets
}

// detach lets the gateway go of every network that is no longer a live
// client's, then removes it.
func (s *Service) detach(ctx context.Context, gid string, nets []dockerx.NetworkInfo, live map[string]bool) {
	for _, n := range nets {
		if live[n.Name] {
			continue
		}
		if gid != "" {
			_ = s.docker.NetworkDisconnect(ctx, n.Name, gid)
		}
		_ = s.docker.DropNetwork(ctx, n.Name)
	}
}

// hub holds the one live gateway session.
type hub struct {
	mu sync.Mutex
	s  *session
}

func (h *hub) get() *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.s
	if s != nil {
		select {
		case <-s.done:
			h.s = nil
			return nil
		default:
		}
	}
	return s
}

func (h *hub) put(s *session) {
	h.mu.Lock()
	old := h.s
	h.s = s
	h.mu.Unlock()
	if old != nil {
		old.close()
	}
}

func (h *hub) remove(s *session) {
	h.mu.Lock()
	if h.s == s {
		h.s = nil
	}
	h.mu.Unlock()
	s.close()
}

type session struct {
	// dirty holds at most one "the state changed" for the sender.
	dirty chan struct{}
	done  chan struct{}
	once  sync.Once
}

func (s *session) close() { s.once.Do(func() { close(s.done) }) }

// poke marks the state changed; one already waiting covers this one too.
func (s *session) poke() {
	select {
	case s.dirty <- struct{}{}:
	default:
	}
}

// Session is the EgressHost endpoint the gateway dials.
func (s *Service) Session(ctx context.Context, stream *connect.BidiStream[v1.EgressUp, v1.EgressDown]) error {
	if _, ok := ctx.Value(hostKey).(*db.EgressHost); !ok {
		return connect.NewError(connect.CodeUnauthenticated, nil)
	}
	sess := &session{dirty: make(chan struct{}, 1), done: make(chan struct{})}
	h := s.hub
	h.put(sess)
	defer h.remove(sess)
	sess.poke()
	s.setProblem(nil)

	errc := make(chan error, 1)
	go func() {
		for {
			up, err := stream.Receive()
			if err != nil {
				errc <- err
				return
			}
			s.egressUp(up)
		}
	}()
	// Sends stay on this goroutine: one still sending after the handler
	// returned would panic the whole control plane.
	return s.sendLoop(ctx, sess, errc, func(apply *v1.EgressApply) error {
		return stream.Send(&v1.EgressDown{Body: &v1.EgressDown_Apply{Apply: apply}})
	})
}

// renderRetry is the first wait before a failed render is tried again; it
// doubles up to renderRetryMax.
var (
	renderRetry    = time.Second
	renderRetryMax = time.Minute
)

// sendLoop sends the state each time it changes. A render that fails is the
// session's problem and is tried again with a backoff: the change that
// prompted it has been taken, and the gateway must not keep a stale policy
// until some other change comes along.
func (s *Service) sendLoop(ctx context.Context, sess *session, errc <-chan error, send func(*v1.EgressApply) error) error {
	render := s.render
	if render == nil {
		render = s.renderApply
	}
	var retry <-chan time.Time
	wait := renderRetry
	failed := ""
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-sess.done:
			return nil
		case err := <-errc:
			return err
		case <-sess.dirty:
		case <-retry:
		}
		retry = nil
		apply, err := render()
		if err != nil {
			log.Printf("egress: render the gateway's state: %v (trying again in %s)", err, wait)
			s.setProblem(err)
			failed = err.Error()
			retry = time.After(wait)
			wait = min(wait*2, renderRetryMax)
			continue
		}
		if err := send(apply); err != nil {
			return err
		}
		wait = renderRetry
		if failed != "" {
			s.clearProblem(failed)
			failed = ""
		}
	}
}

// egressUp handles one frame from the gateway.
func (s *Service) egressUp(up *v1.EgressUp) {
	switch b := up.GetBody().(type) {
	case *v1.EgressUp_Events:
		if s.OnEvents != nil && len(b.Events.GetEvents()) > 0 {
			s.OnEvents(b.Events.GetEvents())
		}
	case *v1.EgressUp_Traffic:
		if s.OnTraffic != nil && len(b.Traffic.GetRows()) > 0 {
			s.OnTraffic(b.Traffic.GetRows())
		}
	case *v1.EgressUp_Health:
		h := b.Health
		s.db.Model(&db.EgressHost{}).Where("id = ?", gatewayID).
			Updates(map[string]any{"networks": h.GetNetworks(), "healthy_at": time.Now()})
		s.recordFeeds(h.GetFeeds())
	}
}

type hostCtxKey struct{}

var hostKey = hostCtxKey{}

// Intercept authenticates a gateway session by its token.
func (s *Service) Intercept(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		host, _, err := access.RowByToken[db.EgressHost](s.db, "token_hash", conn.RequestHeader().Get("Authorization"))
		if err != nil {
			return err
		}
		return next(context.WithValue(ctx, hostKey, host), conn)
	}
}
