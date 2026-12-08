package egress

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/config"
	"silo.agent/internal/db"
	"silo.agent/internal/db/dbtest"
)

func withPool(pool string) func() config.Config {
	return func() config.Config { return config.Config{Egress: config.Egress{SubnetPool: pool}} }
}

func TestCarveTakesTheLowestFreeSubnet(t *testing.T) {
	s := New(nil, nil, nil, withPool("10.213.0.0/16"))
	got, err := s.carve(map[string]bool{"10.213.0.0/24": true})
	if err != nil {
		t.Fatal(err)
	}
	if got != "10.213.1.0/24" {
		t.Fatalf("carve = %s, want 10.213.1.0/24", got)
	}
}

func TestCarveExhaustsThePool(t *testing.T) {
	s := New(nil, nil, nil, withPool("10.213.0.0/23"))
	_, err := s.carve(map[string]bool{"10.213.0.0/24": true, "10.213.1.0/24": true})
	if err == nil {
		t.Fatal("want a pool-exhausted error")
	}
}

func TestRenderApplyCarriesClientsListsAndCA(t *testing.T) {
	gdb := dbtest.New(t)
	cfg := func() config.Config {
		return config.Config{
			CPURL: "http://silo.example:8080",
			Egress: config.Egress{
				Block: []string{"evil.example"},
				Trust: []string{"internal.example"},
			},
		}
	}
	s := New(gdb, nil, nil, cfg)
	gdb.Create(&db.EgressClient{ID: "c1", Kind: "bot", BotID: "b1", Name: "One", Subnet: "10.213.0.0/24", Network: "n1"})
	gdb.Create(&db.Bot{ID: "b1", Name: "One", OtherProtocols: true})
	gdb.Create(&db.EgressPattern{ID: "p1", BotID: "b1", Kind: "block", Pattern: "ads.example"})
	gdb.Create(&db.EgressPattern{ID: "p2", BotID: "b1", Kind: "trust", Pattern: "corp.example"})
	gdb.Create(&db.EgressPattern{ID: "p3", BotID: "b1", Kind: "pass", Pattern: "bank.example"})
	gdb.Create(&db.Secret{ID: "s1", BotID: "b1", Name: "API", Value: "sekret", Mode: "plain"})
	gdb.Create(&db.Secret{
		ID: "s2", BotID: "b1", Name: "GITHUB_TOKEN", Value: "ghp_REALVALUE1111111111",
		Mode: "surrogate", Surrogate: "ghp_SURROGATE000000000", Hosts: `["api.github.com"]`, SwapBody: true,
	})
	// A channel's own secret is the CP's, never the Bot's.
	gdb.Create(&db.Secret{ID: "ch1", BotID: "b1", Name: "channel.tg.token", Value: "bot-token", Mode: "plain"})

	apply, err := s.renderApply()
	if err != nil {
		t.Fatal(err)
	}
	if len(apply.Clients) != 1 || apply.Clients[0].Subnet != "10.213.0.0/24" || apply.Clients[0].Kind != "bot" {
		t.Fatalf("clients = %+v", apply.Clients)
	}
	if len(apply.Bots) != 1 || apply.Bots[0].BotId != "b1" {
		t.Fatalf("bots = %+v", apply.Bots)
	}
	if got := apply.Bots[0].PlainSecrets; len(got) != 1 || got[0] != "sekret" {
		t.Fatalf("plain secrets = %v", got)
	}
	if got := apply.Bots[0].Surrogates; len(got) != 1 {
		t.Fatalf("surrogates = %+v", got)
	} else if got[0].GetName() != "GITHUB_TOKEN" || got[0].GetReal() != "ghp_REALVALUE1111111111" ||
		got[0].GetSurrogate() != "ghp_SURROGATE000000000" || got[0].GetHosts()[0] != "api.github.com" || !got[0].GetBody() {
		t.Fatalf("surrogate = %+v", got[0])
	}
	if apply.CpAddr != "silo.example:8080" {
		t.Fatalf("cp_addr = %q", apply.CpAddr)
	}
	bot := apply.Bots[0]
	// The Bot's own lists and its switch for anything that is not HTTP go to
	// the gateway beside the operator's, which still wins.
	if got := bot.GetLists().GetBlock(); len(got) != 1 || got[0] != "ads.example" {
		t.Fatalf("Bot block = %v", got)
	}
	if got := bot.GetLists().GetTrust(); len(got) != 1 || got[0] != "corp.example" {
		t.Fatalf("Bot trust = %v", got)
	}
	if got := bot.GetLists().GetPass(); len(got) != 1 || got[0] != "bank.example" {
		t.Fatalf("Bot pass = %v", got)
	}
	if !bot.GetOtherProtocols() {
		t.Fatal("the Bot's other-protocols switch did not reach the gateway")
	}
	if apply.Operator.GetBlock()[0] != "evil.example" {
		t.Fatalf("operator block = %v", apply.Operator.GetBlock())
	}
	if len(apply.Feeds) != len(config.DefaultEgressFeeds) {
		t.Fatalf("feeds = %d, want the defaults", len(apply.Feeds))
	}
	if len(apply.CaCert) == 0 || len(apply.CaKey) == 0 {
		t.Fatal("no CA in the apply")
	}
	// The CA is generated once and reused.
	again, err := s.renderApply()
	if err != nil {
		t.Fatal(err)
	}
	if string(again.CaCert) != string(apply.CaCert) {
		t.Fatal("the CA changed between applies")
	}
}

// What the gateway says about its threat lists is kept, so the admin's Network
// page can show what each list holds and when it last loaded, and a list that
// has never reported still appears from the config.
func TestFeedsAnswerForEveryConfiguredList(t *testing.T) {
	gdb := dbtest.New(t)
	s := New(gdb, nil, nil, func() config.Config {
		return config.Config{Egress: config.Egress{Feeds: []config.EgressFeed{
			{ID: "urlhaus", URL: "https://urlhaus.example/hostfile", Format: "hosts"},
			{ID: "spamhaus_drop", URL: "https://spamhaus.example/drop.json", Format: "cidr_json"},
		}}}
	})
	good := time.Now().Add(-time.Hour).Unix()
	s.recordFeeds([]*v1.EgressFeedState{
		{Id: "urlhaus", Entries: 1234, UpdatedAt: good},
		{Id: "spamhaus_drop", Error: "http 503"},
	})
	// A later report with no download time must not wipe the last good one.
	s.recordFeeds([]*v1.EgressFeedState{{Id: "urlhaus", Entries: 1240}})

	st := s.status()
	if len(st.GetFeeds()) != 2 {
		t.Fatalf("feeds = %+v", st.GetFeeds())
	}
	if f := st.GetFeeds()[0]; f.GetId() != "urlhaus" || f.GetEntries() != 1240 || f.GetUrl() == "" || f.GetUpdatedAt() == "" || f.GetError() != "" {
		t.Fatalf("urlhaus = %+v", f)
	}
	if f := st.GetFeeds()[1]; f.GetId() != "spamhaus_drop" || f.GetError() != "http 503" || f.GetUpdatedAt() != "" {
		t.Fatalf("spamhaus = %+v", f)
	}
}

func TestGatewayAddrIsTheSecondHost(t *testing.T) {
	for subnet, want := range map[string]string{"10.213.0.0/24": "10.213.0.2", "10.213.7.9/24": "10.213.7.2", "fd00::/64": "", "nonsense": ""} {
		if got := GatewayAddr(subnet); got != want {
			t.Errorf("GatewayAddr(%q) = %q, want %q", subnet, got, want)
		}
	}
}

// The gateway is told its resolvers: the operator's when set, else the ones
// the control plane's own resolv.conf names (a loopback stub skipped, so
// systemd-resolved's list of upstreams is read next), else none.
func TestDNSServersSettingsThenSystem(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "resolv.conf")
	upstream := filepath.Join(dir, "resolved.conf")
	if err := os.WriteFile(stub, []byte("nameserver 127.0.0.53\noptions edns0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upstream, []byte("nameserver 192.168.10.1\nnameserver 2001:db8::53\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var dns string
	s := New(nil, nil, nil, func() config.Config { return config.Config{Egress: config.Egress{DNS: dns}} })
	s.ResolvConfs = []string{stub, upstream}

	got, src := s.dnsServers()
	if src != "system" || strings.Join(got, ",") != "192.168.10.1:53,[2001:db8::53]:53" {
		t.Fatalf("system = %v %q", got, src)
	}
	dns = "1.1.1.1, 10.0.0.53:5353"
	got, src = s.dnsServers()
	if src != "settings" || strings.Join(got, ",") != "1.1.1.1:53,10.0.0.53:5353" {
		t.Fatalf("settings = %v %q", got, src)
	}
	dns = ""
	s.ResolvConfs = []string{stub, filepath.Join(dir, "missing")}
	if got, src = s.dnsServers(); len(got) != 0 || src != "" {
		t.Fatalf("none = %v %q", got, src)
	}
}

// A render that fails is tried again, and its problem goes once one works.
func TestFailedRenderIsRetriedAndItsProblemCleared(t *testing.T) {
	prev := renderRetry
	renderRetry = 10 * time.Millisecond
	t.Cleanup(func() { renderRetry = prev })

	s := New(nil, nil, nil, withPool("10.213.0.0/16"))
	calls := 0
	s.render = func() (*v1.EgressApply, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("the CA could not be read")
		}
		return &v1.EgressApply{CpAddr: "cp"}, nil
	}
	sess := &session{dirty: make(chan struct{}, 1), done: make(chan struct{})}
	sess.poke()
	sent := make(chan *v1.EgressApply, 1)
	errc := make(chan error)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = s.sendLoop(ctx, sess, errc, func(a *v1.EgressApply) error { sent <- a; return nil })
	}()
	select {
	case a := <-sent:
		if a.CpAddr != "cp" {
			t.Fatalf("sent %+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a failed render was never tried again")
	}
	deadline := time.Now().Add(time.Second)
	for s.Problem() != "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if p := s.Problem(); p != "" {
		t.Fatalf("the problem stayed: %q", p)
	}
}

// A control plane that is a container on an engine network has that
// network's DNS in its own resolv.conf, which the gateway is not on: the
// host's upstream list (bound in beside it) is read first.
func TestDNSServersPreferTheHostsUpstreams(t *testing.T) {
	if DefaultResolvConfs[0] != "/run/systemd/resolve/resolv.conf" {
		t.Fatalf("read first: %s", DefaultResolvConfs[0])
	}
	dir := t.TempDir()
	resolved := filepath.Join(dir, "resolved.conf")
	own := filepath.Join(dir, "resolv.conf")
	if err := os.WriteFile(resolved, []byte("nameserver 192.168.10.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte("search dns.podman\nnameserver 10.212.0.1\nnameserver 10.212.1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(nil, nil, nil, func() config.Config { return config.Config{} })
	s.ResolvConfs = []string{resolved, own}
	if got, src := s.dnsServers(); src != "system" || strings.Join(got, ",") != "192.168.10.1:53" {
		t.Fatalf("got %v %q", got, src)
	}
	// No resolved on the host: the control plane's own file is all there is.
	s.ResolvConfs = []string{filepath.Join(dir, "missing"), own}
	if got, _ := s.dnsServers(); strings.Join(got, ",") != "10.212.0.1:53,10.212.1.1:53" {
		t.Fatalf("fallback %v", got)
	}
}

// The gateway forwards a box to the workers' own port, where the console is
// not served; with no such listener, to cp_url's port as before.
func TestGatewayForwardsToTheWorkersPort(t *testing.T) {
	c := config.Config{CPURL: "http://silo:8080"}
	s := New(nil, nil, nil, func() config.Config { return c })
	if got := s.cpAddr(); got != "silo:8080" {
		t.Fatalf("no workers' port: %q", got)
	}
	c.WorkerAddr = ":8081"
	if got := s.cpAddr(); got != "silo:8081" {
		t.Fatalf("workers' port: %q", got)
	}
	c.CPURL, c.WorkerAddr = "http://host.containers.internal", "0.0.0.0:9000"
	if got := s.cpAddr(); got != "host.containers.internal:9000" {
		t.Fatalf("a URL with no port: %q", got)
	}
}

// The operator's egress.block_private and egress.allow reach the gateway, and
// the pool the Bots' own networks come from is always among what it never
// opens, so opening 10.0.0.0/8 does not let one Bot reach another's box.
func TestGatewayIsToldWhatOfTheOwnNetworkIsOpen(t *testing.T) {
	cfg := config.Config{Egress: config.Egress{BlockPrivate: true, SubnetPool: "10.213.0.0/16", Allow: "192.168.1.0/24, 10.0.4.20:8080, nonsense"}}
	s := New(nil, nil, nil, func() config.Config { return cfg })
	in := s.internal()
	if in.GetOpen() || !slices.Equal(in.GetAllow(), []string{"192.168.1.0/24", "10.0.4.20:8080"}) || !slices.Equal(in.GetNever(), []string{"10.213.0.0/16"}) {
		t.Fatalf("closed: %+v", in)
	}
	cfg.Egress.BlockPrivate = false
	if in := s.internal(); !in.GetOpen() || !slices.Equal(in.GetNever(), []string{"10.213.0.0/16"}) {
		t.Fatalf("open: %+v", in)
	}
}
