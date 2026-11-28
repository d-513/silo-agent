package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "silo.agent/gen/silo/v1"
	"silo.agent/internal/apptest"
)

// The console demo on the website (web/src/demo) shows Admin, the connector
// library and the drive providers. What it shows there is not written by
// hand: it is what this control plane answers when it runs with the demo's
// silo.yaml (web/src/demo/config.yaml), kept as JSON in web/src/demo/answers.
//
// This test fails when those files are no longer what the control plane
// answers (a new setting, connector, drive provider or skill). `make
// demo-data` writes them again.

const demoDir = "../../web/src/demo"

// demoRun is what the demo's silo.yaml says that a test cannot run with (a
// port, a folder, a database), each line beside what the test runs with
// instead. The demo is shown the file's own values (demoShown).
var demoRun = [][2]string{
	{"data_dir: /var/lib/silo/data\n", "data_dir: %DATA%\n"},
	{"worker_addr: \":8081\"\n", "worker_addr: \"\"\n"},
	{"database_url: postgres://silo:change-me@db:5432/silo?sslmode=disable\n", ""},
	{"docker_host: unix:///run/podman/podman.sock\n", ""},
	{"    udp_port: 3479\n", "    udp_port: 0\n"},
	{"    tcp_port: 3479\n", "    tcp_port: 0\n"},
	{"  addr: \":2525\"\n", "  addr: \"127.0.0.1:0\"\n"},
}

var devImage = regexp.MustCompile(`localhost/silo-([a-z-]+):dev`)

var demoShown = map[string]string{
	"data_dir":              "/var/lib/silo/data",
	"worker_addr":           ":8081",
	"database_url":          "postgres://silo:change-me@db:5432/silo?sslmode=disable",
	"docker_host":           "unix:///run/podman/podman.sock",
	"voice.webrtc.udp_port": "3479",
	"voice.webrtc.tcp_port": "3479",
	"mail.addr":             ":2525",
}

func TestDemoData(t *testing.T) {
	shown, err := os.ReadFile(filepath.Join(demoDir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	run := string(shown)
	for _, swap := range demoRun {
		if strings.Count(run, swap[0]) != 1 {
			t.Fatalf("the demo's config.yaml should have the line %q once", swap[0])
		}
		run = strings.Replace(run, swap[0], strings.ReplaceAll(swap[1], "%DATA%", data), 1)
	}
	h := apptest.New(t, apptest.WithYAML(run), apptest.WithDataDir(data))
	ctx := h.Ctx()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// One operator rule, so Admin → Settings → Rules has a row to show.
	_, err = h.Client.SetOperatorRule(ctx, rq(&v1.SetOperatorRuleRequest{Connector: "tunnels", Action: "public", Decision: "ask", Locked: true}))
	must(err)

	settings, err := h.Client.GetSettings(ctx, rq(&v1.GetSettingsRequest{}))
	must(err)
	s := settings.Msg
	s.Yaml, s.YamlPath = string(shown), "/etc/silo/silo.yaml"
	fields := s.Fields[:0]
	for _, f := range s.Fields {
		// The dummy provider exists only in tests.
		if strings.HasPrefix(f.Key, "providers.dummy.") {
			continue
		}
		if v, ok := demoShown[f.Key]; ok {
			f.Value, f.Source = v, v1.ConfigSource_CONFIG_SOURCE_YAML
		}
		fields = append(fields, f)
	}
	s.Fields = fields
	providers := s.Providers[:0]
	for _, p := range s.Providers {
		if p.Id != "dummy" {
			providers = append(providers, p)
		}
	}
	s.Providers = providers

	connectors, err := h.Client.ListConnectors(ctx, rq(&v1.ListConnectorsRequest{}))
	must(err)
	for _, c := range connectors.Msg.Connectors {
		// A preset's id is random; its identifier is not, and is unique.
		c.Id, c.CreatedAt = c.Identifier, ""
	}

	templates, err := h.Client.ListDriveTemplates(ctx, rq(&v1.ListDriveTemplatesRequest{}))
	must(err)
	for _, tpl := range templates.Msg.Templates {
		if !tpl.Available {
			t.Errorf("the demo shows every drive provider set up, and %s is not: give it its values under drives.providers in %s/config.yaml", tpl.Key, demoDir)
		}
	}
	driveSettings, err := h.Client.GetDriveSettings(ctx, rq(&v1.GetDriveSettingsRequest{}))
	must(err)
	skills, err := h.Client.ListSkills(ctx, rq(&v1.ListSkillsRequest{}))
	must(err)
	rules, err := h.Client.ListOperatorRules(ctx, rq(&v1.ListOperatorRulesRequest{}))
	must(err)
	search, err := h.Client.CheckSearch(ctx, rq(&v1.CheckSearchRequest{}))
	must(err)

	files := []struct {
		name string
		msg  proto.Message
	}{
		{"settings.json", s},
		{"connectors.json", connectors.Msg},
		{"drive-templates.json", templates.Msg},
		{"drive-settings.json", driveSettings.Msg},
		{"skills.json", skills.Msg},
		{"operator-rules.json", rules.Msg},
		{"search.json", search.Msg},
	}
	write := os.Getenv("SILO_DEMO_WRITE") != ""

	// Which file in internal/catalog/images is each preset's mark: the demo
	// has no control plane to serve /connectors/<id>/image.
	var cat struct {
		Connectors []struct{ Identifier, Image string }
	}
	rawCat, err := os.ReadFile("../catalog/connectors.json")
	must(err)
	must(json.Unmarshal(rawCat, &cat))
	marks := map[string]string{}
	for _, c := range cat.Connectors {
		if c.Image != "" {
			marks[c.Identifier] = c.Image
		}
	}
	wantMarks, err := json.MarshalIndent(marks, "", " ")
	must(err)
	wantMarks = append(wantMarks, '\n')
	marksPath := filepath.Join(demoDir, "answers", "connector-marks.json")
	if write {
		must(os.WriteFile(marksPath, wantMarks, 0o644))
	} else if kept, _ := os.ReadFile(marksPath); !bytes.Equal(kept, wantMarks) {
		t.Errorf("connector-marks.json is out of date: run `make demo-data` and commit web/src/demo/answers")
	}
	for _, f := range files {
		raw, err := protojson.Marshal(f.msg)
		must(err)
		// Nothing of the machine the test ran on: its address is the demo's
		// public address, and its folders must not show at all.
		raw = bytes.ReplaceAll(raw, []byte(h.URL), []byte("https://silo.harbor.example"))
		// A test binary is a dev build, which names images built here; the
		// demo is a release, which names the published ones.
		raw = devImage.ReplaceAll(raw, []byte("ghcr.io/d-513/silo-$1:v1.0.0"))
		for _, leak := range []string{data, os.TempDir() + "/", "localhost:5433", ":dev\""} {
			if bytes.Contains(raw, []byte(leak)) {
				t.Errorf("%s shows %q, which is this test's and not the demo's: add the setting to demoRun and demoShown", f.name, leak)
			}
		}
		path := filepath.Join(demoDir, "answers", f.name)
		if write {
			var out bytes.Buffer
			must(json.Indent(&out, raw, "", " "))
			out.WriteByte('\n')
			must(os.WriteFile(path, out.Bytes(), 0o644))
			continue
		}
		// protojson's spacing is not stable, so the two are compared as messages.
		have, want := f.msg.ProtoReflect().New().Interface(), f.msg.ProtoReflect().New().Interface()
		kept, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v (run `make demo-data`)", f.name, err)
			continue
		}
		must(protojson.Unmarshal(kept, have))
		must(protojson.Unmarshal(raw, want))
		if !proto.Equal(have, want) {
			t.Errorf("%s is no longer what the control plane answers: run `make demo-data` and commit web/src/demo/answers", f.name)
		}
	}
}
