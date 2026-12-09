package basemap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"silo.agent/internal/maplinks"
)

// linksMax is how many stops one call takes.
const linksMax = 60

// LinksTool is map_links: the links that open a place (one point) or a route
// through the points, in order, in the map apps. Code makes them from the
// coordinates, so the Bot never writes such an address by hand.
func LinksTool(args map[string]any) (string, error) {
	var in struct {
		Points []maplinks.Point `json:"points"`
		Mode   string           `json:"mode"`
	}
	b, _ := json.Marshal(args)
	if err := json.Unmarshal(b, &in); err != nil {
		return "", errors.New("points is a list of {lat, lon, label?}")
	}
	if len(in.Points) == 0 {
		return "", errors.New("points required: one {lat, lon, label?} for a place, several in order for a route")
	}
	if len(in.Points) > linksMax {
		return "", fmt.Errorf("at most %d points: give the stops, not the line between them", linksMax)
	}
	for i, p := range in.Points {
		if !maplinks.Valid(p) {
			return "", fmt.Errorf("point %d is not on the globe (lat %v, lon %v): lat is -90 to 90, lon -180 to 180", i+1, p.Lat, p.Lon)
		}
	}
	out := map[string]any{}
	if len(in.Points) == 1 {
		out["kind"], out["links"] = "place", maplinks.Place(in.Points[0])
	} else {
		out["kind"], out["mode"] = "route", maplinks.Mode(in.Mode)
		out["links"] = maplinks.Route(in.Points, in.Mode, maplinks.ViaMax)
		// A phone's browser takes fewer stops: its own link when that matters.
		if len(in.Points)-2 > maplinks.ViaMaxMobile {
			out["google_maps_mobile"] = maplinks.Route(in.Points, in.Mode, maplinks.ViaMaxMobile).Google
		}
	}
	// Addresses as they are: & is not a character to escape here.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
	return strings.TrimSpace(buf.String()), nil
}
