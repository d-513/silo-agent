// Package basemap serves the basemap under a map widget and makes the links
// that open a place or a route in a map app. The console never asks a tile
// host itself: tiles and label glyphs are fetched here and kept on disk, so
// the host sees the control plane's address and no viewer.
package basemap

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"silo.agent/internal/app/access"
	siloauth "silo.agent/internal/auth"
	"silo.agent/internal/config"
	"silo.agent/internal/db"
)

// Path is the prefix of the basemap's routes.
const Path = "/maps/"

// Tick is how often the cache is brought back under its cap.
const Tick = time.Hour

const (
	sourceTTL  = time.Hour
	sourceRest = time.Minute // after a failed look at the source
	fetchWait  = 20 * time.Second
	tileMax    = 4 << 20
	zoomMax    = 22
	fetchers   = 8
)

// Service is the basemap proxy and its cache.
type Service struct {
	db   *gorm.DB
	cfg  func() config.Config
	http *http.Client

	mu      sync.Mutex
	src     *source
	flights map[string]*flight
	slots   chan struct{}
}

// source is what the tile address resolved to.
type source struct {
	from        string // the setting it was read from
	template    string
	minZoom     int
	maxZoom     int
	attribution string
	at          time.Time
	err         error
}

type flight struct {
	done chan struct{}
	data []byte
	err  error
}

// New makes the service. gdb is only for telling who asks.
func New(gdb *gorm.DB, cfg func() config.Config) *Service {
	return &Service{db: gdb, cfg: cfg, http: &http.Client{Timeout: fetchWait}, flights: map[string]*flight{}, slots: make(chan struct{}, fetchers)}
}

func (s *Service) dir() string { return filepath.Join(s.cfg().DataDir, "maps") }

func short(v string) string {
	h := sha256.Sum256([]byte(v))
	return hex.EncodeToString(h[:6])
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// resolve reads the tile setting: a template as it is, a TileJSON document
// for its first template, zooms and attribution. The answer is kept an hour;
// a failure keeps the last good one.
func (s *Service) resolve(ctx context.Context) (*source, error) {
	from := s.cfg().MapTiles()
	if from == "" {
		return nil, nil
	}
	s.mu.Lock()
	cur := s.src
	s.mu.Unlock()
	if cur != nil && cur.from == from {
		if cur.err == nil && time.Since(cur.at) < sourceTTL {
			return cur, nil
		}
		if cur.err != nil && time.Since(cur.at) < sourceRest {
			return nil, cur.err
		}
	}
	next := &source{from: from, maxZoom: 14, at: time.Now()}
	if strings.Contains(from, "{z}") {
		next.template = from
	} else {
		var doc struct {
			Tiles       []string `json:"tiles"`
			MinZoom     int      `json:"minzoom"`
			MaxZoom     int      `json:"maxzoom"`
			Attribution string   `json:"attribution"`
		}
		body, err := s.get(ctx, from, 4<<20)
		if err == nil {
			err = json.Unmarshal(body, &doc)
		}
		if err == nil && (len(doc.Tiles) == 0 || !strings.Contains(doc.Tiles[0], "{z}")) {
			err = errors.New("the tile source names no tile template")
		}
		if err != nil {
			// What was read before still serves; the look is tried again later.
			if cur != nil && cur.from == from && cur.template != "" {
				kept := *cur
				kept.at = time.Now().Add(sourceRest - sourceTTL)
				s.mu.Lock()
				s.src = &kept
				s.mu.Unlock()
				return &kept, nil
			}
			next.err = fmt.Errorf("map tiles: %w", err)
			s.mu.Lock()
			s.src = next
			s.mu.Unlock()
			return nil, next.err
		}
		next.template, next.minZoom = doc.Tiles[0], doc.MinZoom
		if doc.MaxZoom > 0 {
			next.maxZoom = doc.MaxZoom
		}
		next.attribution = strings.TrimSpace(tagRe.ReplaceAllString(doc.Attribution, ""))
	}
	s.mu.Lock()
	s.src = next
	s.mu.Unlock()
	return next, nil
}

// get fetches one address, at most max bytes. A tile host that keeps its
// tiles gzipped without saying so is read too.
func (s *Service) get(ctx context.Context, addr string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Silo")
	res, err := s.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, ue.Err // without the address: it may carry a key
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent || res.StatusCode == http.StatusNotFound {
		return nil, errEmpty
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the tile host answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, errors.New("the tile host's answer is too large")
	}
	if len(body) > 2 && body[0] == 0x1f && body[1] == 0x8b {
		if zr, err := gzip.NewReader(bytes.NewReader(body)); err == nil {
			if raw, err := io.ReadAll(io.LimitReader(zr, 4*max)); err == nil {
				body = raw
			}
		}
	}
	return body, nil
}

// errEmpty is a tile the host has nothing for: open sea, past the data.
var errEmpty = errors.New("empty")

// cached answers from disk, else fetches once however many ask, and keeps it.
func (s *Service) cached(ctx context.Context, file, addr string) ([]byte, error) {
	if b, err := os.ReadFile(file); err == nil {
		return b, nil
	}
	s.mu.Lock()
	if f, ok := s.flights[file]; ok {
		s.mu.Unlock()
		select {
		case <-f.done:
			return f.data, f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	s.flights[file] = f
	s.mu.Unlock()

	// On its own context: a viewer who scrolls away does not cost the others
	// waiting on the same tile.
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.flights, file)
			s.mu.Unlock()
			close(f.done)
		}()
		s.slots <- struct{}{}
		defer func() { <-s.slots }()
		fctx, cancel := context.WithTimeout(context.Background(), fetchWait)
		defer cancel()
		f.data, f.err = s.get(fctx, addr, tileMax)
		if f.err != nil {
			return
		}
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
			tmp := file + ".tmp" + strconv.FormatInt(time.Now().UnixNano(), 36)
			if os.WriteFile(tmp, f.data, 0o644) == nil {
				_ = os.Rename(tmp, file)
			}
		}
	}()
	select {
	case <-f.done:
		return f.data, f.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Source is what the console is told about the basemap.
type Source struct {
	Enabled     bool   `json:"enabled"`
	Tiles       string `json:"tiles,omitempty"`
	Glyphs      string `json:"glyphs,omitempty"`
	MinZoom     int    `json:"minzoom"`
	MaxZoom     int    `json:"maxzoom"`
	Attribution string `json:"attribution,omitempty"`
	// Problem says why there is no basemap although one is set.
	Problem string `json:"problem,omitempty"`
}

var (
	tileRe  = regexp.MustCompile(`^tiles/(\d{1,2})/(\d{1,8})/(\d{1,8})$`)
	glyphRe = regexp.MustCompile(`^glyphs/([A-Za-z0-9 ,_-]{1,200})/(\d{1,6}-\d{1,6})$`)
)

// ServeHTTP answers /maps/source.json, /maps/tiles/z/x/y and
// /maps/glyphs/<fontstack>/<range> for anyone signed in, or anyone holding a
// live shared widget link (?share=<label>).
func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	share := strings.TrimSpace(r.URL.Query().Get("share"))
	if _, err := siloauth.UserFromRequest(s.db, r, s.cfg().HostCookies()); err != nil {
		if !s.validShare(share) {
			access.HTTPSessionError(w, err)
			return
		}
	}
	name := strings.TrimPrefix(r.URL.Path, Path)
	switch {
	case name == "source.json":
		s.serveSource(w, r, share)
	case tileRe.MatchString(name):
		m := tileRe.FindStringSubmatch(name)
		z, _ := strconv.Atoi(m[1])
		x, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		s.serveTile(w, r, z, x, y)
	case glyphRe.MatchString(name):
		m := glyphRe.FindStringSubmatch(name)
		s.serveGlyphs(w, r, m[1], m[2])
	default:
		http.NotFound(w, r)
	}
}

func (s *Service) validShare(label string) bool {
	if label == "" || s.db == nil {
		return false
	}
	var sh db.ArtifactShare
	if res := s.db.Select("bot_id").Where("label = ? AND type = ?", label, "widget").Limit(1).Find(&sh); res.Error != nil || res.RowsAffected == 0 {
		return false
	}
	return !access.Suspended(s.db, sh.BotID)
}

func (s *Service) serveSource(w http.ResponseWriter, r *http.Request, share string) {
	out := Source{}
	src, err := s.resolve(r.Context())
	switch {
	case err != nil:
		log.Printf("%v", err)
		out.Problem = "The map tile source could not be read."
	case src != nil:
		v := short(src.template)
		tiles := Path + "tiles/{z}/{x}/{y}?v=" + v
		if share != "" {
			tiles += "&share=" + url.QueryEscape(share)
		}
		out = Source{Enabled: true, Tiles: tiles, MinZoom: src.minZoom, MaxZoom: src.maxZoom, Attribution: src.attribution}
		if s.cfg().MapGlyphs() != "" {
			glyphs := Path + "glyphs/{fontstack}/{range}"
			if share != "" {
				glyphs += "?share=" + url.QueryEscape(share)
			}
			out.Glyphs = glyphs
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Service) serveTile(w http.ResponseWriter, r *http.Request, z, x, y int) {
	src, err := s.resolve(r.Context())
	if err != nil || src == nil || z > zoomMax || x >= 1<<z || y >= 1<<z {
		http.NotFound(w, r)
		return
	}
	addr := strings.NewReplacer("{z}", strconv.Itoa(z), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y)).Replace(src.template)
	file := filepath.Join(s.dir(), "tiles", short(src.template), strconv.Itoa(z), strconv.Itoa(x), strconv.Itoa(y))
	s.answer(w, r, file, addr, "application/x-protobuf")
}

func (s *Service) serveGlyphs(w http.ResponseWriter, r *http.Request, stack, rng string) {
	tpl := s.cfg().MapGlyphs()
	if tpl == "" {
		http.NotFound(w, r)
		return
	}
	addr := strings.NewReplacer("{fontstack}", url.PathEscape(stack), "{range}", rng).Replace(tpl)
	file := filepath.Join(s.dir(), "glyphs", short(tpl), short(stack), rng)
	s.answer(w, r, file, addr, "application/x-protobuf")
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, file, addr, typ string) {
	data, err := s.cached(r.Context(), file, addr)
	switch {
	case errors.Is(err, errEmpty):
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusNoContent)
		return
	case err != nil:
		if r.Context().Err() == nil {
			log.Printf("map tile: %v", err)
		}
		http.Error(w, "the map tile host did not answer", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=604800")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

// Sweep brings the cache back under its cap, the files touched longest ago
// first, down to nine tenths of it.
func (s *Service) Sweep() {
	type entry struct {
		path string
		size int64
		at   time.Time
	}
	var all []entry
	var total int64
	_ = filepath.WalkDir(s.dir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			all = append(all, entry{p, info.Size(), info.ModTime()})
			total += info.Size()
		}
		return nil
	})
	limit := s.cfg().MapCacheBytes()
	if total <= limit {
		return
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	for _, e := range all {
		if total <= limit/10*9 {
			break
		}
		if os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}
