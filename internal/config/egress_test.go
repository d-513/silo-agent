package config

import (
	"strings"
	"testing"
)

func TestValidateYAMLChecksEgressDNS(t *testing.T) {
	for yaml, want := range map[string]string{
		"egress:\n  dns: \"1.1.1.1, 9.9.9.9\"\n":                "",
		"egress:\n  dns: \"10.0.0.53:5353,[2001:db8::1]:53\"\n": "",
		"egress:\n  dns: \"2001:db8::53\"\n":                    "",
		"egress:\n  dns: \"\"\n":                                "",
		"egress:\n  dns: dns.google\n":                          "egress.dns",
		"egress:\n  dns: \"0.0.0.0\"\n":                         "egress.dns",
		"egress:\n  dns: \"1.1.1.1:0\"\n":                       "egress.dns",
		"egress:\n  dns: [1.1.1.1]\n":                           "egress.dns",
	} {
		err := validateYAML([]byte(yaml))
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", yaml, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: error %v, want one naming %q", yaml, err, want)
		}
	}
	if !KnownKey("egress.dns") {
		t.Error("egress.dns is not a known setting: the admin form could not save it")
	}
	got := Config{Egress: Egress{DNS: "1.1.1.1, nonsense, [2001:db8::1]:5353"}}.EgressDNS()
	if strings.Join(got, ",") != "1.1.1.1:53,[2001:db8::1]:5353" {
		t.Errorf("EgressDNS = %v", got)
	}
}

// The boxes stay off the operator's own network unless the operator says
// otherwise, and what they say is checked before it is written.
func TestEgressPrivateSettings(t *testing.T) {
	for yaml, want := range map[string]string{
		"egress:\n  block_private: false\n":                                    "",
		"egress:\n  allow: \"192.168.1.0/24, 10.0.4.20:8080, [fd12::1]:80\"\n": "",
		"egress:\n  block_private: maybe\n":                                    "egress.block_private",
		"egress:\n  allow: nas.lan\n":                                          "egress.allow",
		"egress:\n  allow: [10.0.0.0/8]\n":                                     "egress.allow",
	} {
		err := validateYAML([]byte(yaml))
		switch {
		case want == "" && err != nil:
			t.Errorf("%q: %v", yaml, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: error %v, want one naming %q", yaml, err, want)
		}
	}
	for _, key := range []string{"egress.block_private", "egress.allow"} {
		if !KnownKey(key) {
			t.Errorf("%s is not a known setting: the admin form could not save it", key)
		}
	}
	st, err := LoadPath(t.TempDir() + "/silo.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if open, _ := st.Config().EgressInternal(); open {
		t.Error("the boxes reach the operator's network by default")
	}
	open, allow := Config{Egress: Egress{Allow: "10.0.4.20, nas.lan"}}.EgressInternal()
	if !open || strings.Join(allow, ",") != "10.0.4.20" {
		t.Errorf("EgressInternal = %v %v", open, allow)
	}
}
