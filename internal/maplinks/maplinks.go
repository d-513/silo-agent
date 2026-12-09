// Package maplinks builds the links that open a place or a route in the map
// apps people have: Google Maps, Apple Maps, Waze and OpenStreetMap. The links
// are made by code from coordinates, never written by a model. The web builds
// the same ones (web/src/map/mapLinks.ts); testdata/links.json holds both to
// the same answers.
package maplinks

import (
	"fmt"
	"strconv"
	"strings"
)

// Point is a place: where it is and what it is called.
type Point struct {
	Lat   float64 `json:"lat"`
	Lon   float64 `json:"lon"`
	Label string  `json:"label,omitempty"`
}

// Links are the addresses of one place or route, one per app; an app that
// cannot show it (Waze off the road, OpenStreetMap for transit) is empty.
// Note says what a link leaves out.
type Links struct {
	Google string `json:"google_maps,omitempty"`
	Apple  string `json:"apple_maps,omitempty"`
	Waze   string `json:"waze,omitempty"`
	OSM    string `json:"openstreetmap,omitempty"`
	Note   string `json:"note,omitempty"`
}

// Google's limits on the stops between a route's ends (its Maps URLs page).
const (
	ViaMax       = 9
	ViaMaxMobile = 3
)

// Modes are the ways of travelling a route link can ask for.
var Modes = []string{"drive", "walk", "cycle", "transit"}

// Mode reads a travel mode, the common other words for it included; empty or
// unknown is drive.
func Mode(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "walk", "walking", "foot":
		return "walk"
	case "cycle", "cycling", "bicycle", "bicycling", "bike":
		return "cycle"
	case "transit", "public", "public_transport":
		return "transit"
	}
	return "drive"
}

// Valid reports whether a point is on the globe.
func Valid(p Point) bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lon >= -180 && p.Lon <= 180 && (p.Lat == p.Lat) && (p.Lon == p.Lon)
}

// num writes a coordinate with at most six decimals (about 10 cm).
func num(v float64) string {
	s := strconv.FormatFloat(v, 'f', 6, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// esc percent-encodes everything but unreserved characters, so both builders
// write the same bytes.
func esc(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func pair(p Point) string { return num(p.Lat) + "%2C" + num(p.Lon) }

// Place is one place in each app.
func Place(p Point) Links {
	lat, lon := num(p.Lat), num(p.Lon)
	q := strings.TrimSpace(p.Label)
	if q == "" {
		q = lat + "," + lon
	}
	return Links{
		Google: "https://www.google.com/maps/search/?api=1&query=" + pair(p),
		Apple:  "https://maps.apple.com/?ll=" + lat + "," + lon + "&q=" + esc(q),
		Waze:   "https://waze.com/ul?ll=" + pair(p) + "&navigate=yes",
		OSM:    "https://www.openstreetmap.org/?mlat=" + lat + "&mlon=" + lon + "#map=16/" + lat + "/" + lon,
	}
}

// thin keeps at most max of the stops, spread evenly, the first and last
// among them.
func thin(via []Point, max int) []Point {
	n := len(via)
	if n <= max {
		return via
	}
	if max <= 0 {
		return nil
	}
	if max == 1 {
		return []Point{via[n/2]}
	}
	out := make([]Point, 0, max)
	for i := 0; i < max; i++ {
		out = append(out, via[i*(n-1)/(max-1)])
	}
	return out
}

// Route is a route through the stops, in order, in each app; maxVia is how
// many stops between the ends Google's link may carry (ViaMax, or
// ViaMaxMobile on a phone's browser). The apps plan their own way between
// the stops: a link carries where to go, not the line drawn.
func Route(stops []Point, mode string, maxVia int) Links {
	if len(stops) == 0 {
		return Links{}
	}
	if len(stops) == 1 {
		return Place(stops[0])
	}
	mode = Mode(mode)
	from, to, via := stops[0], stops[len(stops)-1], stops[1:len(stops)-1]
	var out Links
	var notes []string

	kept := thin(via, maxVia)
	g := "https://www.google.com/maps/dir/?api=1&origin=" + pair(from) + "&destination=" + pair(to)
	if len(kept) > 0 {
		parts := make([]string, len(kept))
		for i, p := range kept {
			parts[i] = pair(p)
		}
		g += "&waypoints=" + strings.Join(parts, "%7C")
	}
	g += "&travelmode=" + map[string]string{"drive": "driving", "walk": "walking", "cycle": "bicycling", "transit": "transit"}[mode]
	out.Google = g
	if len(kept) < len(via) {
		notes = append(notes, fmt.Sprintf("Google Maps takes %d stops between the ends here: %d of %d are left out.", maxVia, len(via)-len(kept), len(via)))
	}

	a := "https://maps.apple.com/?saddr=" + num(from.Lat) + "," + num(from.Lon) + "&daddr=" + num(to.Lat) + "," + num(to.Lon)
	if f := map[string]string{"drive": "d", "walk": "w", "transit": "r"}[mode]; f != "" {
		a += "&dirflg=" + f
	}
	out.Apple = a
	if mode == "drive" {
		out.Waze = "https://waze.com/ul?ll=" + pair(to) + "&navigate=yes"
	}
	if e := map[string]string{"drive": "fossgis_osrm_car", "walk": "fossgis_osrm_foot", "cycle": "fossgis_osrm_bike"}[mode]; e != "" {
		out.OSM = "https://www.openstreetmap.org/directions?engine=" + e + "&route=" + pair(from) + "%3B" + pair(to)
	}
	if len(via) > 0 {
		notes = append(notes, "Apple Maps, Waze and OpenStreetMap go from the start to the end only.")
	}
	out.Note = strings.Join(notes, " ")
	return out
}
