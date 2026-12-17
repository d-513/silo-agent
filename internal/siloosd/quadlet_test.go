package siloosd

import (
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

const quadlets = "../../images/os/rootfs/etc/containers/systemd/users/1000"

// TestFrontNetworkAddressesAreFixed holds every container on silofront to a
// fixed address of its own, below the network's dynamic range. Podman hands
// a dynamic address out from the bottom of the subnet, so one container
// without a fixed address took Caddy's 10.212.0.3 whenever it started first
// (after an update Caddy pulls its new image), and Caddy then failed for
// good with an IPAM error.
func TestFrontNetworkAddressesAreFixed(t *testing.T) {
	net, err := os.ReadFile(filepath.Join(quadlets, "silofront.network"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^IPRange=(\S+)$`).FindSubmatch(net)
	if m == nil {
		t.Fatal("silofront.network names no IPRange for dynamic addresses")
	}
	dynamic := netip.MustParsePrefix(string(m[1]))
	subnet := netip.MustParsePrefix(string(regexp.MustCompile(`(?m)^Subnet=(\S+)$`).FindSubmatch(net)[1]))

	units, _ := filepath.Glob(filepath.Join(quadlets, "*.container"))
	if len(units) == 0 {
		t.Fatal("no Quadlets found")
	}
	line := regexp.MustCompile(`(?m)^Network=silofront\.network(.*)$`)
	ip := regexp.MustCompile(`^:ip=(\S+)$`)
	seen := map[netip.Addr]string{}
	for _, u := range units {
		raw, err := os.ReadFile(u)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range line.FindAllSubmatch(raw, -1) {
			name := filepath.Base(u)
			a := ip.FindSubmatch(l[1])
			if a == nil {
				t.Errorf("%s joins silofront without a fixed address (Network=silofront.network:ip=…)", name)
				continue
			}
			addr := netip.MustParseAddr(string(a[1]))
			switch {
			case !subnet.Contains(addr):
				t.Errorf("%s: %s is outside silofront's %s", name, addr, subnet)
			case dynamic.Contains(addr):
				t.Errorf("%s: %s is inside the dynamic range %s", name, addr, dynamic)
			case seen[addr] != "":
				t.Errorf("%s and %s both take %s", seen[addr], name, addr)
			}
			seen[addr] = name
		}
	}
}
