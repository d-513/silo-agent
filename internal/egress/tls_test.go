package egress

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	utls "github.com/refraction-networking/utls"
)

func TestReadClientHelloSNI(t *testing.T) {
	cli, srv := net.Pipe()
	defer cli.Close()
	defer srv.Close()

	go func() {
		cfg := &utls.Config{ServerName: "example.com", InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}}
		u := utls.UClient(cli, cfg, utls.HelloChrome_Auto)
		_ = u.Handshake()
	}()

	_ = srv.SetReadDeadline(time.Now().Add(5 * time.Second))
	raw, sni, err := readClientHello(srv)
	if err != nil {
		t.Fatal(err)
	}
	if sni != "example.com" {
		t.Fatalf("sni = %q", sni)
	}
	if got := alpnFromClientHello(helloBody(raw)); len(got) != 2 || got[0] != "h2" || got[1] != "http/1.1" {
		t.Fatalf("ALPN read from the hello = %v", got)
	}
	// The client's hello goes upstream as it came: its ALPN offers what it
	// offered, and its ALPS stays beside it.
	spec := mirrorSpec(raw, "")
	if spec == nil {
		t.Fatal("no mirrored spec")
	}
	alpn, alps := 0, 0
	for _, e := range spec.Extensions {
		switch e := e.(type) {
		case *utls.ALPNExtension:
			alpn++
			if len(e.AlpnProtocols) != 2 || e.AlpnProtocols[0] != "h2" {
				t.Fatalf("ALPN offers %v, want the client's [h2 http/1.1]", e.AlpnProtocols)
			}
		case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
			alps++
		}
	}
	if alpn != 1 || alps != 1 {
		t.Fatalf("%d ALPN and %d ALPS extensions, want the client's one of each", alpn, alps)
	}
	// Narrowed to HTTP/1.1 (a later connection of a box that settled on
	// it), ALPN says only that, in its own place, and ALPS goes with h2.
	narrow := mirrorSpec(raw, "http/1.1")
	for _, e := range narrow.Extensions {
		switch e := e.(type) {
		case *utls.ALPNExtension:
			if len(e.AlpnProtocols) != 1 || e.AlpnProtocols[0] != "http/1.1" {
				t.Fatalf("narrowed ALPN offers %v", e.AlpnProtocols)
			}
		case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
			t.Fatal("ALPS was kept without the h2 it settles")
		}
	}
	if a, b := extOrder(spec), extOrder(narrow); a != b {
		t.Fatalf("narrowing moved extensions:\n%s\n%s", a, b)
	}
	// What utls cannot read is not passed off as a browser's.
	if mirrorSpec([]byte{0x16, 3, 1, 0, 4, 1, 0, 0, 0}, "") != nil {
		t.Fatal("a broken hello was given a spec")
	}
}

func TestSNIFromChromeHello(t *testing.T) {
	if got := sniFromClientHello(nil); got != "" {
		t.Fatalf("empty body = %q", got)
	}
	if got := sniFromClientHello([]byte{3, 3}); got != "" {
		t.Fatalf("truncated body = %q", got)
	}
}

// extOrder is a spec's extension types in order, ALPS left out.
func extOrder(spec *utls.ClientHelloSpec) string {
	var b strings.Builder
	for _, e := range spec.Extensions {
		switch e.(type) {
		case *utls.ApplicationSettingsExtension, *utls.ApplicationSettingsExtensionNew:
			continue
		}
		fmt.Fprintf(&b, "%T ", e)
	}
	return b.String()
}
