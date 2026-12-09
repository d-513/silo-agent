package maplinks

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type fixture struct {
	Name   string  `json:"name"`
	Stops  []Point `json:"stops"`
	Mode   string  `json:"mode"`
	MaxVia int     `json:"max_via"`
	Want   Links   `json:"want"`
}

// The fixture is the contract with the web's builder, which reads the same
// file (web/src/map/mapLinks_test.ts). SILO_UPDATE_MAPLINKS=1 rewrites the
// answers from this builder: read them before keeping them.
func TestLinksMatchTheFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/links.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []fixture
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 8 {
		t.Fatalf("%d cases: the fixture lost some", len(cases))
	}
	update := os.Getenv("SILO_UPDATE_MAPLINKS") != ""
	for i, c := range cases {
		got := Route(c.Stops, c.Mode, c.MaxVia)
		if update {
			cases[i].Want = got
			continue
		}
		if got != c.Want {
			g, _ := json.MarshalIndent(got, "", "  ")
			t.Errorf("%s:\n%s", c.Name, g)
		}
	}
	if update {
		b, _ := json.MarshalIndent(cases, "", "  ")
		if err := os.WriteFile("testdata/links.json", append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRouteLinks(t *testing.T) {
	warsaw, lodz, krakow := Point{Lat: 52.2297, Lon: 21.0122, Label: "Warszawa"}, Point{Lat: 51.7592, Lon: 19.456}, Point{Lat: 50.0647, Lon: 19.945}
	l := Route([]Point{warsaw, lodz, krakow}, "bike", ViaMax)
	if l.Google != "https://www.google.com/maps/dir/?api=1&origin=52.2297%2C21.0122&destination=50.0647%2C19.945&waypoints=51.7592%2C19.456&travelmode=bicycling" {
		t.Errorf("google: %s", l.Google)
	}
	if l.Waze != "" || !strings.Contains(l.OSM, "fossgis_osrm_bike") || strings.Contains(l.Apple, "dirflg") {
		t.Errorf("cycling: %+v", l)
	}
	// Twelve stops between the ends: a phone's browser takes three.
	stops := []Point{warsaw}
	for i := 0; i < 12; i++ {
		stops = append(stops, Point{Lat: 51 + float64(i)/100, Lon: 20})
	}
	stops = append(stops, krakow)
	l = Route(stops, "", ViaMaxMobile)
	if n := strings.Count(l.Google, "%7C"); n != 2 || !strings.Contains(l.Google, "51%2C20%7C") || !strings.Contains(l.Google, "51.11%2C20&") {
		t.Errorf("thinned to %d separators: %s", n, l.Google)
	}
	if !strings.Contains(l.Note, "9 of 12") || l.Waze == "" {
		t.Errorf("note %q waze %q", l.Note, l.Waze)
	}
	if p := Place(Point{Lat: -0.0000001, Lon: 7.1234567, Label: "Café “Miś” & co"}); p.Apple != "https://maps.apple.com/?ll=0,7.123457&q=Caf%C3%A9%20%E2%80%9CMi%C5%9B%E2%80%9D%20%26%20co" {
		t.Errorf("place: %s", p.Apple)
	}
	if Valid(Point{Lat: 91}) || Valid(Point{Lon: -181}) || !Valid(Point{Lat: -90, Lon: 180}) {
		t.Error("Valid")
	}
}
