package config

import "strings"

// Maps configures the basemap under a map widget. The console never asks a
// tile host itself: the control plane fetches tiles and label glyphs and
// keeps them on disk, so the host sees one address and no viewer.
type Maps struct {
	// Tiles is where vector tiles come from: a TileJSON address, or a tile
	// template with {z}, {x} and {y}, in the OpenMapTiles schema. `off` draws
	// maps over the built-in outline of the world alone.
	Tiles string `koanf:"tiles"`
	// Glyphs is the template the labels' glyphs are fetched from, with
	// {fontstack} and {range}.
	Glyphs string `koanf:"glyphs"`
	// CacheMB caps the tiles and glyphs kept on disk.
	CacheMB int `koanf:"cache_mb"`
}

const (
	// DefaultMapTiles and DefaultMapGlyphs are OpenFreeMap's: free, no key.
	DefaultMapTiles  = "https://tiles.openfreemap.org/planet"
	DefaultMapGlyphs = "https://tiles.openfreemap.org/fonts/{fontstack}/{range}.pbf"
	// DefaultMapCacheMB is the disk the cache may take.
	DefaultMapCacheMB = 512
	// MapsOff is the Tiles value that turns the basemap off.
	MapsOff = "off"
)

// MapTiles is the address tiles come from, empty when the basemap is off.
func (c Config) MapTiles() string {
	v := strings.TrimSpace(c.Maps.Tiles)
	if v == "" || strings.EqualFold(v, MapsOff) {
		return ""
	}
	return v
}

// MapGlyphs is the glyph template, empty when the basemap is off.
func (c Config) MapGlyphs() string {
	if c.MapTiles() == "" {
		return ""
	}
	return strings.TrimSpace(c.Maps.Glyphs)
}

// MapCacheBytes is the cache's cap; a setting below 16 MB reads as the default.
func (c Config) MapCacheBytes() int64 {
	mb := c.Maps.CacheMB
	if mb < 16 {
		mb = DefaultMapCacheMB
	}
	return int64(mb) << 20
}
