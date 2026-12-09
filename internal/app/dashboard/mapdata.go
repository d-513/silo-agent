package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MapKind is the widget that draws places, routes, areas and arcs on a map.
const MapKind = "map"

const mapLayersMax = 12

// mapLayers are the layer types a map draws (web/src/map/mapData.ts reads
// the same shapes).
var mapLayers = []string{"points", "route", "area", "arcs"}

// mapIcons are the marks a place can wear: a closed set the console draws,
// the same list as web/src/map/pinNames.ts (TestMapIconsMatchTheWeb).
var mapIcons = []string{
	"pin", "flag", "home", "building", "factory", "warehouse", "landmark", "church", "school", "hospital",
	"shop", "hotel", "tent", "plane", "ship", "anchor", "train", "car", "truck", "fuel",
	"person", "people", "camera", "eye", "target", "phone", "antenna", "wifi", "server", "satellite",
	"alert", "fire", "blast", "shield", "lock", "key", "money", "document", "mail", "globe",
	"star", "question", "check", "cross", "mountain", "tree", "water", "power", "package",
}

// checkPin holds what a place wears to what the console can draw.
func checkPin(icon, size string, what string) error {
	if icon != "" && !slices.Contains(mapIcons, icon) {
		return fmt.Errorf("%s: no icon %q; the icons are %s", what, icon, strings.Join(mapIcons, ", "))
	}
	if size != "" && size != "s" && size != "m" && size != "l" {
		return fmt.Errorf("%s: size is s, m or l", what)
	}
	return nil
}

type mapPoint struct {
	Lat *float64 `json:"lat"`
	Lon *float64 `json:"lon"`
}

func (p mapPoint) check(what string) error {
	if p.Lat == nil || p.Lon == nil {
		return fmt.Errorf("%s needs lat and lon", what)
	}
	return onGlobe(*p.Lat, *p.Lon, what)
}

func onGlobe(lat, lon float64, what string) error {
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		return fmt.Errorf("%s is not on the globe (lat %v, lon %v): lat is -90 to 90 and comes first, lon -180 to 180", what, lat, lon)
	}
	return nil
}

func checkPath(path [][]float64, what string) error {
	for i, p := range path {
		if len(p) != 2 {
			return fmt.Errorf("%s point %d: each is [lat, lon]", what, i+1)
		}
		if err := onGlobe(p[0], p[1], fmt.Sprintf("%s point %d", what, i+1)); err != nil {
			return err
		}
	}
	return nil
}

// checkData refuses data a kind cannot draw, in words the Bot can act on.
// Only a map is checked: a place at the wrong end of the world looks right
// until someone follows it, and lat and lon are easy to swap.
func checkData(kind, data string) error {
	if kind != MapKind {
		return nil
	}
	var m struct {
		Layers []json.RawMessage `json:"layers"`
	}
	if err := json.Unmarshal([]byte(data), &m); err != nil || len(m.Layers) == 0 {
		return errors.New("a map's data is {layers: [...]}, each layer a type of " + strings.Join(mapLayers, ", "))
	}
	if len(m.Layers) > mapLayersMax {
		return fmt.Errorf("a map has at most %d layers", mapLayersMax)
	}
	for i, raw := range m.Layers {
		var l struct {
			Type  string `json:"type"`
			Icon  string `json:"icon"`
			Size  string `json:"size"`
			Items []struct {
				mapPoint
				From *mapPoint `json:"from"`
				To   *mapPoint `json:"to"`
				Icon string    `json:"icon"`
				Size string    `json:"size"`
			} `json:"items"`
			Stops    []mapPoint  `json:"stops"`
			Path     [][]float64 `json:"path"`
			Polyline string      `json:"polyline"`
			Polygon  [][]float64 `json:"polygon"`
			RadiusM  float64     `json:"radius_m"`
			mapPoint
		}
		if err := json.Unmarshal(raw, &l); err != nil {
			return fmt.Errorf("layer %d is not in a layer's shape: %v", i+1, err)
		}
		at := fmt.Sprintf("layer %d (%s)", i+1, l.Type)
		switch l.Type {
		case "points":
			if len(l.Items) == 0 {
				return fmt.Errorf("%s needs items: [{lat, lon, label?}]", at)
			}
			if err := checkPin(l.Icon, l.Size, at); err != nil {
				return err
			}
			for j, it := range l.Items {
				if err := it.check(fmt.Sprintf("%s item %d", at, j+1)); err != nil {
					return err
				}
				if err := checkPin(it.Icon, it.Size, fmt.Sprintf("%s item %d", at, j+1)); err != nil {
					return err
				}
			}
		case "route":
			if len(l.Stops) < 2 && len(l.Path) < 2 && l.Polyline == "" {
				return fmt.Errorf("%s needs stops: [{lat, lon, label?}] (two or more), and may carry the line as path: [[lat, lon], ...] or an encoded polyline", at)
			}
			for j, st := range l.Stops {
				if err := st.check(fmt.Sprintf("%s stop %d", at, j+1)); err != nil {
					return err
				}
			}
			if err := checkPath(l.Path, at+" path"); err != nil {
				return err
			}
		case "area":
			switch {
			case len(l.Polygon) >= 3:
				if err := checkPath(l.Polygon, at+" polygon"); err != nil {
					return err
				}
			case l.RadiusM > 0:
				if err := l.mapPoint.check(at); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s needs polygon: [[lat, lon], ...] (three or more), or lat, lon and radius_m", at)
			}
		case "arcs":
			if len(l.Items) == 0 {
				return fmt.Errorf("%s needs items: [{from: {lat, lon}, to: {lat, lon}}]", at)
			}
			for j, it := range l.Items {
				if it.From == nil || it.To == nil {
					return fmt.Errorf("%s item %d needs from and to", at, j+1)
				}
				if err := it.From.check(fmt.Sprintf("%s item %d from", at, j+1)); err != nil {
					return err
				}
				if err := it.To.check(fmt.Sprintf("%s item %d to", at, j+1)); err != nil {
					return err
				}
			}
		default:
			return fmt.Errorf("layer %d: type %q is not one of %s", i+1, l.Type, strings.Join(mapLayers, ", "))
		}
	}
	return nil
}
