package core

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Download-size estimate for the legacy (Format 1) Get a Map (#111). The
// operator approves one total before anything is transferred, so the estimate
// is the honest upper figure for this acquisition:
//
//   - vector data normally comes from bounded Overpass requests (each capped at
//     20 MB by the request itself, usually far less); when Overpass is
//     unavailable the regional OpenStreetMap extract is downloaded once instead,
//     so the figure includes that extract unless it is already cached;
//   - terrain is the Skadi DEM tiles not yet in the local cache.
//
// Nothing is downloaded here: the catalog is read from its 24-hour cache when
// possible and the extract size comes from one HEAD request.

const demTileEstimateBytes = 12 << 20 // observed compressed Skadi average, conservative

type regionGuess struct {
	Name    string
	Address string
	ID      string
	Bytes   int64 // announced size, 0 when unknown
}

// regionFor finds the smallest publisher region covering bounds and its size.
func (s *Store) regionFor(ctx context.Context, p *mapProvider, bounds [4]float64) (regionGuess, error) {
	var g regionGuess
	catalog := p.catalog
	if catalog == "" {
		catalog = "https://download.geofabrik.de/index-v1.json"
	}
	data, err := loadRegionCatalog(ctx, p, s.path+".map-cache", catalog)
	if err != nil {
		return g, err
	}
	var root struct {
		Features []regionFeature `json:"features"`
	}
	if err := json.Unmarshal(data, &root); err != nil {
		return g, err
	}
	var candidates []regionFeature
	for _, f := range root.Features {
		if footprintCovers(f.Geometry, bounds) && f.Properties.URLs["pbf"] != "" {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		return g, errors.New("no regional OpenStreetMap source covers this area completely")
	}
	sort.Slice(candidates, func(i, j int) bool { return areaOfRegion(candidates[i]) < areaOfRegion(candidates[j]) })
	g.Name = candidates[0].Properties.Name
	g.Address = candidates[0].Properties.URLs["pbf"]
	u, err := url.Parse(g.Address)
	if err != nil {
		return g, err
	}
	g.ID = strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".osm.pbf"), "/", "-")
	headCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if req, e := http.NewRequestWithContext(headCtx, "HEAD", g.Address, nil); e == nil {
		req.Header.Set("User-Agent", "GNSS-Command/0.1 bounded regional preparation")
		client := *p.client
		client.Timeout = 20 * time.Second
		if resp, de := client.Do(req); de == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 && resp.ContentLength > 0 {
				g.Bytes = resp.ContentLength
			}
		}
	}
	return g, nil
}

// demTilesFor counts the Skadi tiles under bounds and how many are cached.
func (s *Store) demTilesFor(p *mapProvider, bounds [4]float64) (tiles, cached int) {
	if bounds[1] < -56 || bounds[3] > 60 {
		return 0, 0
	}
	cache := p.demCache
	if cache == "" {
		cache = s.path + ".map-cache"
	}
	west, east := int(math.Floor(bounds[0])), int(math.Ceil(bounds[2]))-1
	south, north := int(math.Floor(bounds[1])), int(math.Ceil(bounds[3]))-1
	for lat := south; lat <= north; lat++ {
		for lon := west; lon <= east; lon++ {
			tiles++
			if st, e := os.Stat(filepath.Join(cache, tileName(lat, lon))); e == nil && st.Size() == demRawSize {
				cached++
			}
		}
	}
	return tiles, cached
}

func (s *Store) legacyEstimate(ctx context.Context, p *mapProvider, c mapCircle, components map[string]bool) (map[string]any, error) {
	plan, err := planCircle(c)
	if err != nil {
		return nil, err
	}
	if plan.Unsupported != "" {
		return nil, errors.New(plan.Unsupported)
	}
	sources, _ := s.osmSources()
	covered := 0
	for _, ch := range plan.Chunks {
		for _, src := range sources {
			if sourceCovers(src, ch.Bounds) {
				covered++
				break
			}
		}
	}
	out := map[string]any{
		"chunks":                len(plan.Chunks),
		"chunks_cached":         covered,
		"overpass_cap_bytes":    int64(len(plan.Chunks)-covered) * 20_000_000,
		"transfer_limit_bytes":  mapTransferLimit,
		"estimate_note":         "the figure is the most this map can need: Overpass usually transfers far less, and the regional extract is only downloaded when Overpass is unavailable",
		"approval_covers_bytes": mapTransferLimit,
	}
	vector := int64(0)
	if covered < len(plan.Chunks) {
		vector = int64(len(plan.Chunks)-covered) * 20_000_000
		if g, e := s.regionFor(ctx, p, plan.Bounds); e == nil {
			partial := partialBytes(filepath.Join(s.path+".map-cache", "regional-"+g.ID+".partial"))
			out["region"] = g.Name
			out["region_bytes"] = g.Bytes
			out["region_partial_bytes"] = partial
			if g.Bytes > 0 {
				// Overpass is tried first, so the upper figure is the larger of
				// the Overpass request caps and the extract still to download
				vector = max(g.Bytes-partial, vector)
			}
		} else {
			out["region_error"] = e.Error()
		}
	}
	out["vector_bytes"] = vector
	terrain := int64(0)
	if components["hillshade"] || components["contours"] || components["elevation"] {
		tiles, cached := s.demTilesFor(p, plan.Bounds)
		out["dem_tiles"] = tiles
		out["dem_cached"] = cached
		terrain = int64(tiles-cached) * demTileEstimateBytes
	}
	out["terrain_bytes"] = terrain
	out["estimated_download_bytes"] = vector + terrain
	if free, e := mapDiskFree(s.path); e == nil {
		out["free_disk_bytes"] = free
	}
	return out, nil
}

// mapEstimateRequest serves POST /local/map-estimate in both launch modes.
func (s *Store) mapEstimateRequest(w http.ResponseWriter, r *http.Request, p *mapProvider) bool {
	if r.URL.Path != "/local/map-estimate" {
		return false
	}
	if r.Method != "POST" {
		failure(w, 405, "method_not_allowed", errors.New("use POST"))
		return true
	}
	var in struct {
		mapCircle
		Components map[string]bool `json:"components"`
	}
	if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); e != nil {
		failure(w, 400, "invalid_request", errors.New("expected centre, radius and components"))
		return true
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	est, err := s.legacyEstimate(ctx, p, in.mapCircle, in.Components)
	if err != nil {
		failure(w, 422, "estimate_unavailable", err)
		return true
	}
	respond(w, 200, est)
	return true
}
