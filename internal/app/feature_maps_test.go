package app_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"silo.agent/internal/apptest"
	"silo.agent/internal/llm/dummy"
)

// The console asks the control plane for map tiles, never the tile host: the
// control plane reads the source, fetches each tile once and keeps it, for
// anyone signed in and nobody else.
func TestMapTilesComeThroughTheControlPlane(t *testing.T) {
	var tiles, glyphs atomic.Int32
	var host *httptest.Server
	host = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/planet":
			_, _ = w.Write([]byte(`{"tiles":["` + host.URL + `/v7/{z}/{x}/{y}.pbf"],"maxzoom":14,"attribution":"<a href=\"https://osm.org\">© OpenStreetMap</a> contributors"}`))
		case r.URL.Path == "/v7/3/4/2.pbf":
			tiles.Add(1)
			_, _ = w.Write([]byte("tile-bytes"))
		case r.URL.Path == "/v7/3/0/0.pbf":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/fonts/Noto Sans Regular/0-255.pbf":
			glyphs.Add(1)
			_, _ = w.Write([]byte("glyph-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer host.Close()
	h := apptest.New(t, apptest.WithYAML("maps:\n  tiles: "+host.URL+"/planet\n  glyphs: \""+host.URL+"/fonts/{fontstack}/{range}.pbf\"\n"))

	get := func(path string) (int, string) {
		t.Helper()
		res, err := h.HTTP.Get(h.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	code, body := get("/maps/source.json")
	var src struct {
		Enabled       bool
		Tiles, Glyphs string
		MaxZoom       int
		Attribution   string
	}
	if err := json.Unmarshal([]byte(body), &src); err != nil || code != 200 {
		t.Fatalf("source %d %s", code, body)
	}
	if !src.Enabled || !strings.HasPrefix(src.Tiles, "/maps/tiles/{z}/{x}/{y}?v=") || src.Glyphs != "/maps/glyphs/{fontstack}/{range}" || src.MaxZoom != 14 || src.Attribution != "© OpenStreetMap contributors" {
		t.Fatalf("source %+v", src)
	}
	if strings.Contains(body, host.URL) {
		t.Fatal("the console was told the tile host's address")
	}
	for i := 0; i < 2; i++ {
		if code, body := get("/maps/tiles/3/4/2"); code != 200 || body != "tile-bytes" {
			t.Fatalf("tile %d %q", code, body)
		}
		if code, body := get("/maps/glyphs/Noto%20Sans%20Regular/0-255"); code != 200 || body != "glyph-bytes" {
			t.Fatalf("glyphs %d %q", code, body)
		}
	}
	if tiles.Load() != 1 || glyphs.Load() != 1 {
		t.Fatalf("the host was asked %d and %d times, want once each", tiles.Load(), glyphs.Load())
	}
	if code, _ := get("/maps/tiles/3/0/0"); code != http.StatusNoContent {
		t.Fatalf("an empty tile answered %d", code)
	}
	for _, bad := range []string{"/maps/tiles/3/9/2", "/maps/tiles/23/0/0", "/maps/tiles/3/4/2/../x", "/maps/glyphs/..%2F..%2Fetc/0-255", "/maps/other"} {
		if code, _ := get(bad); code != http.StatusNotFound && code != http.StatusBadRequest {
			t.Errorf("%s answered %d", bad, code)
		}
	}
	res, err := http.Get(h.URL + "/maps/tiles/3/4/2")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("a stranger got %d", res.StatusCode)
	}
}

// Off, there is no basemap and no tile is fetched.
func TestMapTilesOff(t *testing.T) {
	h := apptest.New(t, apptest.WithYAML("maps:\n  tiles: off\n"))
	res, err := h.HTTP.Get(h.URL + "/maps/source.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("source %s", b)
	}
	if res, _ := h.HTTP.Get(h.URL + "/maps/tiles/0/0/0"); res.StatusCode != http.StatusNotFound {
		t.Fatalf("tile answered %d", res.StatusCode)
	}
}

// A map is a widget kind like the others, on the board and in a chat, and its
// places are checked to be on the globe; map_links makes the addresses.
func TestMapWidgetAndLinks(t *testing.T) {
	dummy.Reset()
	h := apptest.New(t)
	id := h.CreateBot("Mapper").GetId()

	route := `{"type":"route","mode":"drive","stops":[{"lat":52.2297,"lon":21.0122,"label":"Warszawa"},{"lat":50.0647,"lon":19.945,"label":"Kraków"}],"path":[[52.2297,21.0122],[51.1,20.4],[50.0647,19.945]]}`
	points := `{"type":"points","items":[{"lat":51.7592,"lon":19.456,"label":"Łódź","confidence":"probable"}]}`
	if res := pyCall(t, h, id, "", "bot", "widget_put", `{"key":"trip","kind":"map","title":"The trip","data":{"layers":[`+route+`,`+points+`]}}`); res.GetError() != "" {
		t.Fatalf("put: %+v", res)
	}
	if w := widgetNamed(t, h, id, "trip"); w.GetKind() != "map" || w.GetSize() != "l" || !strings.Contains(w.GetDataJson(), "Kraków") {
		t.Fatalf("widget %+v", w)
	}
	for _, c := range []struct{ data, want string }{
		{`{"layers":[{"type":"points","items":[{"lat":152.2297,"lon":21.0122}]}]}`, "comes first"},
		{`{"layers":[{"type":"points","items":[{"lat":121,"lon":52}]}]}`, "not on the globe"},
		{`{"layers":[{"type":"route","stops":[{"lat":1,"lon":1}]}]}`, "two or more"},
		{`{"layers":[{"type":"area","lat":1,"lon":1}]}`, "radius_m"},
		{`{"layers":[{"type":"choropleth"}]}`, "not one of"},
		{`{"points":[]}`, "layers"},
	} {
		if res := pyCall(t, h, id, "", "bot", "widget_set", `{"key":"trip","data":`+c.data+`}`); !strings.Contains(res.GetError(), c.want) {
			t.Errorf("%s: %+v", c.data, res)
		}
	}
	if w := widgetNamed(t, h, id, "trip"); !strings.Contains(w.GetDataJson(), "Kraków") {
		t.Fatal("refused data replaced the widget's")
	}

	res := pyCall(t, h, id, "", "bot", "map_links", `{"points":[{"lat":52.2297,"lon":21.0122},{"lat":50.0647,"lon":19.945}],"mode":"walk"}`)
	var got struct {
		Kind, Mode string
		Links      map[string]string
	}
	if err := json.Unmarshal([]byte(res.GetResultJson()), &got); err != nil || res.GetError() != "" {
		t.Fatalf("links: %+v", res)
	}
	if got.Kind != "route" || got.Mode != "walk" || got.Links["google_maps"] != "https://www.google.com/maps/dir/?api=1&origin=52.2297%2C21.0122&destination=50.0647%2C19.945&travelmode=walking" || got.Links["waze"] != "" {
		t.Fatalf("links %+v", got)
	}
	if res := pyCall(t, h, id, "", "bot", "map_links", `{"points":[{"lat":52.2297,"lon":221.0122}]}`); !strings.Contains(res.GetError(), "globe") {
		t.Fatalf("a place off the globe: %+v", res)
	}
}
