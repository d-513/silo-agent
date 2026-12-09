package dashboard

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"silo.agent/internal/prompts"
)

// The kinds a chat shows are one list, ShownKinds. The Bot learns them from
// LEAD.md and the Python helper's docstring, so both name every one.
func TestShownKindsAreDocumented(t *testing.T) {
	src, err := os.ReadFile("../../../images/bot/silo_runtime.py")
	if err != nil {
		t.Fatal(err)
	}
	py := string(src)
	at := strings.Index(py, "\ndef show_widget(")
	if at < 0 {
		t.Fatal("silo_runtime has no show_widget")
	}
	doc := py[at:]
	if end := strings.Index(doc[1:], "\ndef "); end > 0 {
		doc = doc[:end]
	}
	line := ""
	for _, l := range strings.Split(prompts.Lead, "\n") {
		if strings.HasPrefix(l, "- **`show_widget` draws") {
			line = l
		}
	}
	if line == "" {
		t.Fatal("LEAD.md has no show_widget paragraph")
	}
	for _, k := range shownNames() {
		if !strings.Contains(line, "`"+k+"`") {
			t.Errorf("LEAD.md's show_widget paragraph does not name `%s`", k)
		}
		if !strings.Contains(doc, k) {
			t.Errorf("silo_runtime.show_widget's docstring does not name %s", k)
		}
	}
}

func TestReadShown(t *testing.T) {
	title, w, err := ReadShown([]byte(`{"kind":"stat","title":" Mail ","data":{"value":3},"spec":{"actions":[{"id":"x"}],"unit":"new"}}`))
	if err != nil || title != "Mail" || strings.Contains(string(w), "actions") || !strings.Contains(string(w), `"unit":"new"`) {
		t.Fatalf("%q %s %v", title, w, err)
	}
	for _, bad := range []string{`nope`, `{"kind":"checklist","title":"x","data":{"items":[]}}`, `{"kind":"stat","data":{"value":1}}`, `{"kind":"stat","title":"x"}`, `{"kind":"map","title":"x","data":{"layers":[{"type":"points","items":[{"lat":152,"lon":21}]}]}}`, `{"kind":"kv","title":"x","data":{"items":[]}}`, `{"kind":"breakdown","title":"x","data":{"items":[{"label":"A","value":-1}]}}`, `{"kind":"compare","title":"x","data":{"options":[{"name":"Only one"}],"rows":[{"label":"Price","values":["$10"]}]}}`} {
		if _, _, err := ReadShown([]byte(bad)); err == nil {
			t.Errorf("%s was read as a widget", bad)
		}
	}
	for _, good := range []string{
		`{"kind":"kv","title":"Host","data":{"items":[{"label":"IP","value":"10.0.0.1","copy":true}]}}`,
		`{"kind":"kv","title":"Dossier","data":{"sections":[{"title":"Network","items":[{"label":"ASN","value":"AS13335"}]}]}}`,
		`{"kind":"breakdown","title":"Budget","data":{"unit":"USD","items":[{"label":"Infra","value":120},{"label":"API","value":80}]}}`,
		`{"kind":"compare","title":"Plans","data":{"options":[{"name":"Basic"},{"name":"Pro","highlight":true}],"rows":[{"label":"SSO","values":[false,true]}]}}`,
	} {
		if _, _, err := ReadShown([]byte(good)); err != nil {
			t.Errorf("%s failed: %v", good, err)
		}
	}
}

// The icons a place can wear are drawn by the console, so the two lists are
// one, and the Bot is told every name.
func TestMapIconsMatchTheWeb(t *testing.T) {
	src, err := os.ReadFile("../../../web/src/map/pinNames.ts")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?s)ICON_NAMES = \[(.*?)\] as const`).FindSubmatch(src)
	if list == nil {
		t.Fatal("pinNames.ts has no ICON_NAMES")
	}
	var web []string
	for _, m := range regexp.MustCompile(`"([a-z]+)"`).FindAllSubmatch(list[1], -1) {
		web = append(web, string(m[1]))
	}
	if !slices.Equal(web, mapIcons) {
		t.Fatalf("the web draws %v\nthe control plane takes %v", web, mapIcons)
	}
	for _, name := range mapIcons {
		if !strings.Contains(prompts.Lead, "`"+name+"`") {
			t.Errorf("LEAD.md does not name the icon `%s`", name)
		}
	}
	if err := checkData(MapKind, `{"layers":[{"type":"points","icon":"camera","items":[{"lat":1,"lon":2,"icon":"plane","size":"l","mark":"7"}]}]}`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"layers":[{"type":"points","items":[{"lat":1,"lon":2,"icon":"ufo"}]}]}`, `{"layers":[{"type":"points","size":"xl","items":[{"lat":1,"lon":2}]}]}`} {
		if err := checkData(MapKind, bad); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}
