package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Download-size estimate for the legacy (Format 1) Get a Map (#111). The
// operator approves one figure before anything is transferred, so it must
// describe what the legacy engine can actually do on one Download or Retry:
//
//   - each map area not yet on this Command first tries Overpass, and Command
//     reads at most mapLimit (20 MiB) of each Overpass response;
//   - when Overpass fails for an area, the regional OpenStreetMap extract is
//     downloaded once (a retained partial extract only needs its remainder);
//   - terrain is the Skadi DEM tiles not yet cached, at an observed average.
//
// The figure is the sum of these parts, because a failing Overpass attempt can
// be followed by the regional fallback in the same acquisition. It is an
// estimate, not a bound: Overpass usually sends far less, DEM tile sizes vary
// and a Retry tries Overpass again. The hard limits stay where they are: the
// 1 GB per-map ledger (across all retries), the 1 GB source limit and disk
// admission. Nothing is downloaded here except the publisher catalog, which is
// cached for 24 hours; the extract size comes from bounded HEAD requests.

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
	candidates, err := legacyRegions(ctx, p, root.Features, bounds, catalog)
	if err != nil {
		return g, err
	}
	if len(candidates) == 2 {
		g.Name = candidates[0].Properties.Name + " / " + candidates[1].Properties.Name
		for _, f := range candidates {
			size := preparationRegionSize(ctx, p, f.Properties.URLs["pbf"])
			if size == 0 {
				g.Bytes = 0
				return g, nil
			}
			g.Bytes += min(size, pbfFileLimit+1)
		}
		return g, nil
	}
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

// demTransferEstimate distinguishes a verified decoded source from a retained
// compressed prefix. Only successful If-Range retry can reuse that prefix.
func demTransferEstimate(p *mapProvider, cache string, names []string) (cached int, remaining, retained int64) {
	if checkPreparationDir(cache) != nil {
		return 0, int64(len(names)) * demTileEstimateBytes, 0
	}
	partialDir := filepath.Join(cache, "dem-partials")
	canReadPartial := checkPreparationDir(partialDir) == nil
	for _, name := range names {
		address := p.dem + "/" + name[:3] + "/" + name + ".gz"
		path := filepath.Join(cache, name)
		if st, e := os.Lstat(path); e == nil && st.Mode().IsRegular() && st.Size() == demRawSize {
			if commitment, e := readPreparationCacheRecord(path + ".sha256"); e == nil {
				if sum, e := hashFile(path); e == nil && string(commitment) == sum+"\n"+address {
					cached++
					continue
				}
			}
		}
		if canReadPartial {
			if have, total := demPartialSize(demPartialPath(partialDir, name, address), address); have > 0 {
				retained += have
				remaining += total - have
				continue
			}
		}
		remaining += demTileEstimateBytes
	}
	return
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
		if _, ok := cachedLegacyPair(sources, ch.Bounds); ok {
			covered++
			continue
		}
		for _, src := range sources {
			if sourceCovers(src, ch.Bounds) {
				covered++
				break
			}
		}
	}
	uncached := int64(len(plan.Chunks) - covered)
	out := map[string]any{
		"chunks":               len(plan.Chunks),
		"chunks_cached":        covered,
		"transfer_limit_bytes": mapTransferLimit,
		"estimate_kind":        "estimate",
		"estimate_note":        "estimate, not a limit: Overpass usually sends far less, the regional extract is only downloaded if Overpass fails, and a Retry tries Overpass again",
	}
	overpass, region := int64(0), int64(0)
	if uncached > 0 {
		overpass = uncached * mapLimit
		if g, e := s.regionFor(ctx, p, plan.Bounds); e == nil {
			var partial int64
			if g.ID != "" {
				partial = partialBytes(filepath.Join(s.path+".map-cache", "regional-"+g.ID+".partial"))
			}
			out["region"] = g.Name
			out["region_bytes"] = g.Bytes
			out["region_partial_bytes"] = partial
			if g.Bytes > 0 {
				region = max(g.Bytes-partial, 0)
			} else {
				out["region_size_unknown"] = true
			}
			if g.Bytes > pbfFileLimit {
				out["region_exceeds_source_limit"] = true
			}
		} else {
			out["region_error"] = e.Error()
		}
	}
	out["overpass_areas"] = uncached
	out["overpass_bytes"] = overpass
	out["region_download_bytes"] = region
	out["vector_bytes"] = overpass + region
	terrain := int64(0)
	if components["hillshade"] || components["contours"] || components["elevation"] {
		cached, remaining, retained := demTransferEstimate(p, s.path+".map-cache", plan.SourceTiles)
		out["dem_tiles"] = len(plan.SourceTiles)
		out["dem_cached"] = cached
		out["dem_retained_bytes"] = retained
		terrain = remaining
	}
	out["terrain_bytes"] = terrain
	total := overpass + region + terrain
	out["estimated_download_bytes"] = total
	// an estimate above the ledger limit is not refused (Overpass usually needs
	// far less); the dashboard says the download would stop at the limit
	out["may_exceed_limit"] = total > mapTransferLimit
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
