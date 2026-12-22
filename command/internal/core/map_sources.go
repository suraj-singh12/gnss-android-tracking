package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type regionFeature struct {
	Geometry   json.RawMessage `json:"geometry"`
	Properties struct {
		ID   string            `json:"id"`
		Name string            `json:"name"`
		URLs map[string]string `json:"urls"`
	} `json:"properties"`
}

// Full rectangle coverage, including holes/concave coastlines: never bbox-overlap
// reuse. A rectangle touching a publisher boundary is conservatively refused.
func footprintCovers(raw json.RawMessage, b [4]float64) bool {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(raw, &g) != nil {
		return false
	}
	var polygons [][][][2]float64
	if g.Type == "Polygon" {
		var p [][][2]float64
		if json.Unmarshal(g.Coordinates, &p) != nil {
			return false
		}
		polygons = append(polygons, p)
	} else if g.Type == "MultiPolygon" {
		if json.Unmarshal(g.Coordinates, &polygons) != nil {
			return false
		}
	} else {
		return false
	}
	inside := func(p [2]float64, ring [][2]float64) bool {
		in := false
		if len(ring) < 4 {
			return false
		}
		for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
			a, c := ring[i], ring[j]
			if (a[1] > p[1]) != (c[1] > p[1]) && p[0] < (c[0]-a[0])*(p[1]-a[1])/(c[1]-a[1])+a[0] {
				in = !in
			}
		}
		return in
	}
	corners := [][2]float64{{b[0], b[1]}, {b[2], b[1]}, {b[2], b[3]}, {b[0], b[3]}}
	for _, poly := range polygons {
		if len(poly) == 0 {
			continue
		}
		covers := true
		for _, p := range corners {
			if !inside(p, poly[0]) {
				covers = false
			}
			for _, hole := range poly[1:] {
				if inside(p, hole) {
					covers = false
				}
			}
		}
		if !covers {
			continue
		}
		// A polygon edge or hole inside/crossing this rectangle invalidates full coverage.
		for _, ring := range poly {
			for i := 1; i < len(ring); i++ {
				a, c := ring[i-1], ring[i]
				if segmentIntersectsBox(a, c, b) {
					covers = false
				}
			}
		}
		if covers {
			return true
		}
	}
	return false
}
func segmentIntersectsBox(a, c [2]float64, b [4]float64) bool {
	lo, hi := 0.0, 1.0
	for axis := 0; axis < 2; axis++ {
		d := c[axis] - a[axis]
		if d == 0 {
			if a[axis] < b[axis] || a[axis] > b[axis+2] {
				return false
			}
			continue
		}
		x, y := (b[axis]-a[axis])/d, (b[axis+2]-a[axis])/d
		if x > y {
			x, y = y, x
		}
		lo = max(lo, x)
		hi = min(hi, y)
		if lo > hi {
			return false
		}
	}
	return true
}
func sourceCovers(src osmSource, b [4]float64) bool {
	if b[0] < src.Bounds[0] || b[1] < src.Bounds[1] || b[2] > src.Bounds[2] || b[3] > src.Bounds[3] {
		return false
	}
	return len(src.Footprint) == 0 || footprintCovers(src.Footprint, b)
}
func (s *Store) acquireVector(ctx context.Context, p *mapProvider, id string, c mapChunk, emit demObserver) ([]byte, error) {
	j, e := s.readMapJob(id)
	if e != nil {
		return nil, e
	}
	// Imported maps bind one immutable source revision. Automatic sources record
	// each chunk's revision; neither mixing snapshots nor overlap implies coherence.
	sources, e := s.osmSources()
	if e != nil {
		return nil, e
	}
	for _, src := range sources {
		if (j.SourceID == "" || j.SourceID == src.ID) && sourceCovers(src, c.Bounds) {
			emitDEM(emit, DEMProgress{Stage: "extracting verified cached regional source"})
			return s.sourceVectors(ctx, src, c.Bounds)
		}
	}
	if j.SourceID != "" {
		return nil, errors.New("imported source does not cover this chunk")
	}
	if pair, ok := cachedLegacyPair(sources, c.Bounds); ok {
		return s.sourceVectors(ctx, pair, c.Bounds)
	}
	if b, e := s.reuseVector(ctx, id, c); e != nil || b != nil {
		return b, e
	}
	// A durable approved regional transfer is resumed without another Overpass
	// attempt (or its local cooldown). The catalog still verifies the publisher;
	// a ledger URL is never used as an arbitrary download address.
	transfer, _ := s.transferState(id)
	previousURL, _ := url.Parse(transfer.Source)
	// When the kept regional extract was complete but refused by this engine's
	// resource budget, Retry tries Overpass again first (#111): a provider
	// recovery is used instead of repeating a fallback that cannot complete.
	resumeRegional := transfer.Allowance > mapConsentBytes && previousURL != nil && strings.HasSuffix(previousURL.Path, ".osm.pbf") && !refusedRegionalKept(s.path+".map-cache")
	// An indexed sibling has already finished transferring. A failed
	// combination must not suppress a recovered Overpass on Retry.
	for _, source := range sources {
		if source.URL == transfer.Source {
			resumeRegional = false
			break
		}
	}
	var b []byte
	var overpassErr error
	if resumeRegional {
		overpassErr = errors.New("resuming previously approved regional fallback")
	} else {
		emitDEM(emit, DEMProgress{Stage: "bounded Overpass request"})
		b, overpassErr = p.areaBounds(ctx, c.Bounds)
		if budget, ok := ctx.Value(mapBudgetKey{}).(*mapBudget); ok {
			message := ""
			if overpassErr != nil {
				message = overpassErr.Error()
			}
			budget.attempts = append(budget.attempts, mapSourceAttempt{p.overpass, "Overpass ways", message, time.Now().UTC().Format(wireTime)})
		}
	}
	if overpassErr == nil {
		return b, nil
	}
	if errors.Is(overpassErr, errMapConsent) || errors.Is(overpassErr, errMapCooldown) || ctx.Err() != nil {
		return nil, overpassErr
	}
	emitDEM(emit, DEMProgress{Stage: "Overpass unavailable; discovering covering regional source", Error: overpassErr.Error()})
	src, e := s.discoverRegion(ctx, p, c.Bounds, emit, j.Plan.Bounds)
	if budget, ok := ctx.Value(mapBudgetKey{}).(*mapBudget); ok {
		message := ""
		if e != nil {
			message = e.Error()
		}
		attemptSource := src.URL
		if attemptSource == "" {
			attemptSource = p.catalog
			if state, err := s.transferState(id); err == nil && state.Source != "" && state.Source != p.overpass {
				attemptSource = state.Source
			}
		}
		budget.attempts = append(budget.attempts, mapSourceAttempt{attemptSource, "regional catalog / PBF", message, time.Now().UTC().Format(wireTime)})
	}
	if e != nil {
		return nil, fmt.Errorf("Overpass: %v; regional fallback: %w", overpassErr, e)
	}
	if src.partner != nil {
		if budget, ok := ctx.Value(mapBudgetKey{}).(*mapBudget); ok {
			budget.attempts = append(budget.attempts, mapSourceAttempt{src.partner.URL, "boundary sibling PBF", "", time.Now().UTC().Format(wireTime)})
		}
	}
	if src.partner == nil && !sourceCovers(src, c.Bounds) {
		return nil, errors.New("regional source boundary does not cover complete chunk; geographic gap retained")
	}
	return s.sourceVectors(ctx, src, c.Bounds)
}
func (s *Store) reuseVector(ctx context.Context, id string, c mapChunk) ([]byte, error) {
	// Only exact, validated coverage envelopes. Never infer completeness from overlap.
	db := s.viewDB
	if db == nil {
		db = s.db
	}
	rows, e := db.QueryContext(ctx, `SELECT vector,vector_evidence FROM offline_map_chunks WHERE map_id<>? AND vector IS NOT NULL AND json_valid(vector_evidence) AND json_extract(vector_evidence,'$.status')='complete' LIMIT 2048`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		var raw string
		if e = rows.Scan(&b, &raw); e != nil {
			return nil, e
		}
		var ev chunkEvidence
		if json.Unmarshal([]byte(raw), &ev) == nil && ev.validVector(b, c.Bounds) {
			return b, nil
		}
	}
	return nil, rows.Err()
}
func (s *Store) discoverRegion(ctx context.Context, p *mapProvider, b [4]float64, emit demObserver, desired ...[4]float64) (osmSource, error) {
	catalog := p.catalog
	if catalog == "" {
		catalog = "https://download.geofabrik.de/index-v1.json"
	}
	cache := s.path + ".map-cache"
	if s.path == ":memory:" {
		return osmSource{}, errors.New("regional source caching requires a persistent Command database")
	}
	cleanupMapWork(cache)
	// Admission precedes catalog/download requests: the budget transport may
	// otherwise solicit consent for a source we cannot store or process.
	if e := mapDiskReserve(s.path, uint64(3*pbfFileLimit)); e != nil {
		return osmSource{}, e
	}
	if e := os.MkdirAll(cache, 0700); e != nil {
		return osmSource{}, e
	}
	index := filepath.Join(cache, "regions.json")
	var data []byte
	if st, e := os.Stat(index); e == nil && time.Since(st.ModTime()) < 24*time.Hour && st.Size() <= mapLimit {
		data, _ = os.ReadFile(index)
		hash, _ := os.ReadFile(index + ".sha256")
		if string(hash) != shaMap(data)+"\n"+catalog {
			data = nil
		}
	}
	if data == nil {
		var e error
		data, e = p.request(ctx, "GET", catalog, "")
		if e != nil {
			return osmSource{}, e
		}
		var check struct {
			Features []regionFeature `json:"features"`
		}
		if json.Unmarshal(data, &check) != nil || len(check.Features) == 0 {
			return osmSource{}, errors.New("invalid regional source index")
		}
		if e = os.WriteFile(index+".tmp", data, 0600); e == nil {
			_ = os.Remove(index) // disposable cache replacement also works on Windows
			if os.Rename(index+".tmp", index) == nil {
				_ = os.WriteFile(index+".sha256", []byte(shaMap(data)+"\n"+catalog), 0600)
			}
		}
	}
	var root struct {
		Features []regionFeature `json:"features"`
	}
	if e := json.Unmarshal(data, &root); e != nil {
		return osmSource{}, e
	}
	candidates, err := legacyRegions(ctx, p, root.Features, b, catalog)
	if err != nil {
		return osmSource{}, err
	}
	if len(candidates) == 2 {
		return s.acquireLegacyPair(ctx, p, [2]regionFeature(candidates), b, emit, desired...)
	}
	return s.indexLegacyRegion(ctx, p, candidates[0], b, emit, desired...)
}

func (s *Store) indexLegacyRegion(ctx context.Context, p *mapProvider, candidate regionFeature, b [4]float64, emit demObserver, desired ...[4]float64) (osmSource, error) {
	cache := s.path + ".map-cache"
	catalog := p.catalog
	address := candidate.Properties.URLs["pbf"]
	u, e := url.Parse(address)
	testURL, _ := url.Parse(catalog)
	if e != nil || u.User != nil || u.RawQuery != "" || !strings.HasSuffix(u.Path, ".osm.pbf") || !((u.Scheme == "https" && u.Host == "download.geofabrik.de") || (u.Host == testURL.Host && u.Scheme == testURL.Scheme && u.Hostname() == "127.0.0.1")) {
		return osmSource{}, errors.New("regional source URL is not an approved publisher")
	}
	p.mu.Lock()
	cooling := time.Now().Before(p.nextRegion)
	p.mu.Unlock()
	if cooling {
		return osmSource{}, errors.New("regional publisher cooldown active; retry missing later")
	}
	sources, err := s.osmSources()
	if err != nil {
		return osmSource{}, err
	}
	if len(sources) >= 8 {
		return osmSource{}, errors.New("source cache full (8 datasets); existing maps retained")
	}
	var cached int64
	for _, src := range sources {
		cached += src.Bytes
	}
	// Announced source bytes must fit both transfer and storage admission before
	// a cumulative approval is offered; unknown lengths retain the bounded gate.
	ctx = context.WithValue(ctx, mapAdmissionKey{}, func(resp *http.Response) error {
		if resp.ContentLength > pbfFileLimit-cached {
			return errors.New("regional source exceeds remaining 1 GB source-cache processing budget")
		}
		return mapDiskReserve(s.path, uint64(3*pbfFileLimit))
	})
	// Resumable transfer (#111): an interrupted extract keeps its verified-size
	// prefix, so Retry continues instead of downloading the region again. The
	// whole transfer stays bounded by the caller's request context, a stall
	// watchdog and a 55-minute ceiling.
	downloadCtx, cancelDownload := context.WithTimeout(ctx, 55*time.Minute)
	defer cancelDownload()
	client := *p.client
	client.Timeout = 55 * time.Minute
	pu, _ := url.Parse(address)
	partialID := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(pu.Path, "/"), ".osm.pbf"), "/", "-")
	partial := filepath.Join(cache, "regional-"+partialID+".partial")
	cleanupPartials(cache)
	if e = mapDiskReserve(s.path, uint64(3*pbfFileLimit)); e != nil {
		return osmSource{}, e
	}
	emitDEM(emit, DEMProgress{Stage: "receiving regional PBF; cumulative consent enforced"})
	finalURL, n, e := resumableFetch(downloadCtx, mapHTTPClient(downloadCtx, &client), address, partial, pbfFileLimit, regionalStallTimeout, "GNSS-Command/0.1 bounded regional preparation", regionalRedirect, func(resp *http.Response) {
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return
		}
		pause := time.Minute
		if value := resp.Header.Get("Retry-After"); value != "" {
			if duration, e := time.ParseDuration(value + "s"); e == nil {
				pause = max(pause, duration)
			} else if at, e := http.ParseTime(value); e == nil {
				pause = max(pause, time.Until(at))
			} else {
				pause = 24 * time.Hour
			}
		}
		p.mu.Lock()
		p.nextRegion = time.Now().Add(pause)
		p.mu.Unlock()
	}, nil)
	if e != nil {
		return osmSource{}, e
	}
	if n > pbfFileLimit {
		discardPartial(partial)
		return osmSource{}, errors.New("PBF exceeds 1 GB")
	}
	address = finalURL
	path := partial
	// The complete file is discarded once indexed or proven invalid; an
	// interruption while indexing keeps it so Retry needs no new transfer.
	var indexErr error
	defer func() {
		// keep a complete, valid extract this engine refused on a resource
		// budget: Retry then needs no new transfer (removed after 7 days)
		budget := indexErr != nil && regexpBudget.MatchString(indexErr.Error())
		if ctx.Err() == nil && !budget {
			discardPartial(partial)
		}
	}()
	crop := b
	if len(desired) > 0 {
		crop = desired[0]
	}
	// Cache the enclosing native chunk cells when genuinely covered, so nearby
	// small requests can reuse this verified crop without another regional transfer.
	header, headerErr := pbfHeader(path)
	if headerErr != nil {
		return osmSource{}, headerErr
	}
	// Retain the selected area once per regional source. A second chunk
	// across the seam can reuse exactly the same validated index.
	crop = [4]float64{max(header.Bounds[0], crop[0]), max(header.Bounds[1], crop[1]), min(header.Bounds[2], crop[2]), min(header.Bounds[3], crop[3])}
	if crop[0] >= crop[2] || crop[1] >= crop[3] {
		return osmSource{}, errors.New("regional extract misses the requested area")
	}
	expanded := [4]float64{math.Max(header.Bounds[0], math.Floor(crop[0]/mapChunkStep)*mapChunkStep), math.Max(header.Bounds[1], math.Floor(crop[1]/mapChunkStep)*mapChunkStep), math.Min(header.Bounds[2], math.Ceil(crop[2]/mapChunkStep)*mapChunkStep), math.Min(header.Bounds[3], math.Ceil(crop[3]/mapChunkStep)*mapChunkStep)}
	if sourceCovers(header, expanded) && footprintCovers(candidate.Geometry, expanded) {
		crop = expanded
	}
	src, e := s.indexPBF(ctx, path, osmSource{Name: candidate.Properties.Name, URL: address, Footprint: candidate.Geometry}, emit, crop)
	indexErr = e
	return src, e
}
func admitPBFPlan(src osmSource, mode string, c mapCircle) (mapPlan, error) {
	var plan mapPlan
	var err error
	switch mode {
	case "full":
		plan, err = planExtent(src.Bounds)
	case "crop":
		plan, err = planCircle(c)
		if err == nil && plan.Unsupported != "" {
			err = errors.New(plan.Unsupported)
		}
	default:
		err = errors.New("choose crop or full")
	}
	if err != nil {
		return plan, err
	}
	for _, chunk := range plan.Chunks {
		if !sourceCovers(src, chunk.Bounds) {
			return plan, errors.New("requested area extends beyond declared PBF coverage; choose an entirely covered crop")
		}
	}
	return plan, nil
}

func planExtent(b [4]float64) (mapPlan, error) {
	if b[0] < -180 || b[2] > 180 || b[1] < -mapMercatorLimit || b[3] > mapMercatorLimit || b[0] >= b[2] || b[1] >= b[3] {
		return mapPlan{}, errors.New("unsupported full source extent")
	}
	p := mapPlan{Bounds: b, Chunks: []mapChunk{}, SourceTiles: []string{}, FullExtent: true}
	p.Request = mapCircle{Lat: (b[1] + b[3]) / 2, Lon: (b[0] + b[2]) / 2}
	w, e := int(math.Floor(b[0]/mapChunkStep)), int(math.Ceil(b[2]/mapChunkStep))
	s, n := int(math.Floor(b[1]/mapChunkStep)), int(math.Ceil(b[3]/mapChunkStep))
	if int64(e-w)*int64(n-s) > maxMapChunks {
		return p, errors.New("full declared source extent exceeds 2048 viewport-chunk budget; choose Selected area (centre + radius)")
	}
	for y := s; y < n; y++ {
		for x := w; x < e; x++ {
			p.Chunks = append(p.Chunks, mapChunk{fmt.Sprintf("%d_%d", x, y), [4]float64{max(b[0], float64(x)*mapChunkStep), max(b[1], float64(y)*mapChunkStep), min(b[2], float64(x+1)*mapChunkStep), min(b[3], float64(y+1)*mapChunkStep)}})
		}
	}
	return p, nil
}
func (s *Store) mapSourceRequest(w http.ResponseWriter, r *http.Request, p *mapProvider) bool {
	path := r.URL.Path
	products := strings.HasPrefix(path, "/local/maps/") && strings.HasSuffix(path, "/products")
	approve := strings.HasPrefix(path, "/local/maps/") && strings.HasSuffix(path, "/approve-transfer")
	if path != "/local/map-import" && !approve && !products {
		return false
	}
	if r.Method != "POST" {
		failure(w, 405, "method_not_allowed", errors.New("use POST"))
		return true
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
		failure(w, 403, "forbidden", errors.New("same-origin controls only"))
		return true
	}
	if products {
		var in struct {
			Components map[string]bool `json:"components"`
		}
		e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/local/maps/"), "/products")
		for k := range in.Components {
			if k != "hillshade" && k != "contours" && k != "elevation" {
				e = errors.New("unsupported terrain component")
			}
		}
		if e == nil {
			s.mu.Lock()
			var raw []byte
			e = s.db.QueryRow(`SELECT data FROM offline_maps WHERE id=?`, id).Scan(&raw)
			var j mapJob
			if e == nil {
				e = json.Unmarshal(raw, &j)
			}
			if e == nil && len(j.Plan.Chunks) == 0 {
				e = errors.New("use legacy terrain preparation")
			}
			if e == nil {
				if j.Components == nil {
					j.Components = map[string]bool{}
				}
				for k, v := range in.Components {
					if v {
						j.Components[k] = true
					}
				}
				_, e = s.db.Exec(`UPDATE offline_maps SET data=? WHERE id=?`, mustJSON(j), id)
			}
			s.mu.Unlock()
		}
		if e != nil {
			failure(w, 400, "invalid_products", e)
		} else {
			respond(w, 200, map[string]bool{"updated": true})
		}
		return true
	}
	if approve {
		var in struct {
			Allowance int64 `json:"approved_bytes"`
		}
		e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/local/maps/"), "/approve-transfer")
		if e == nil {
			e = s.approveMapTransfer(id, in.Allowance)
		}
		if e != nil {
			failure(w, 400, "invalid_approval", e)
		} else {
			respond(w, 200, map[string]bool{"approved": true})
		}
		return true
	}
	if !terrainPreparation.TryLock() {
		failure(w, 409, "map_busy", errors.New("another map preparation is active"))
		return true
	}
	defer terrainPreparation.Unlock()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(10 * time.Minute))
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	mode := r.URL.Query().Get("mode")
	if mode != "full" && mode != "crop" {
		failure(w, 400, "invalid_import", errors.New("choose crop or full"))
		return true
	}
	var c mapCircle
	if mode == "crop" {
		_, e := fmt.Sscan(r.URL.Query().Get("lat"), &c.Lat)
		if e == nil {
			_, e = fmt.Sscan(r.URL.Query().Get("lon"), &c.Lon)
		}
		if e == nil {
			_, e = fmt.Sscan(r.URL.Query().Get("radius_m"), &c.Radius)
		}
		if e != nil {
			failure(w, 400, "invalid_area", e)
			return true
		}
	}
	if s.path != ":memory:" {
		cleanupMapWork(s.path + ".map-cache")
	}
	if e := mapDiskReserve(s.path, uint64(3*pbfFileLimit)); e != nil {
		failure(w, 400, "resource_limit", e)
		return true
	}
	cache := s.path + ".map-cache"
	if s.path == ":memory:" {
		cache = os.TempDir()
	}
	if e := os.MkdirAll(cache, 0700); e != nil {
		failure(w, 503, "storage_unavailable", e)
		return true
	}
	f, e := os.CreateTemp(cache, "gnss-source-*.osm.pbf")
	if e != nil {
		failure(w, 503, "storage_unavailable", e)
		return true
	}
	defer os.Remove(f.Name())
	_, e = io.Copy(f, http.MaxBytesReader(w, r.Body, pbfFileLimit))
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		failure(w, 400, "invalid_import", e)
		return true
	}
	// Validate requested coverage before building a disposable source index.
	// In particular, an infeasible full extent must not consume the crop's
	// node/index budget before we can suggest selected-area extraction.
	header, e := pbfHeader(f.Name())
	if e != nil {
		failure(w, 400, "invalid_pbf", e)
		return true
	}
	plan, e := admitPBFPlan(header, mode, c)
	if e != nil {
		failure(w, 400, "unsupported_coverage", e)
		return true
	}
	var src osmSource
	if mode == "crop" {
		src, e = s.indexPBF(ctx, f.Name(), osmSource{Name: "Local OSM PBF"}, nil, plan.Bounds)
	} else {
		src, e = s.indexPBF(ctx, f.Name(), osmSource{Name: "Local OSM PBF"}, nil)
	}
	if e != nil {
		failure(w, 400, "invalid_pbf", e)
		return true
	}
	j := mapJob{Type: "FeatureCollection", Features: []any{}, Plan: plan, Components: map[string]bool{}, Attribution: "© OpenStreetMap contributors · ODbL", SourceID: src.ID}
	raw, _ := json.Marshal(j)
	sum := shaMap(raw)
	id := "import-" + sum[:32]
	m, e := s.publishJob(id, src.Name, raw)
	if e != nil {
		failure(w, 503, "storage_unavailable", e)
	} else {
		respond(w, 200, m)
	}
	return true
}

// Reuse an independently validated native grid only for the same planned envelope,
// never for a bbox overlap. Product selection changes metadata, not source samples.
func (s *Store) reuseTerrain(ctx context.Context, id string, c mapChunk, components map[string]bool) ([]byte, chunkEvidence, error) {
	db := s.viewDB
	if db == nil {
		db = s.db
	}
	rows, err := db.QueryContext(ctx, `SELECT c.terrain,c.terrain_evidence,m.data FROM offline_map_chunks c JOIN offline_maps m ON m.id=c.map_id WHERE c.map_id<>? AND c.chunk_key=? AND c.terrain IS NOT NULL AND json_extract(c.terrain_evidence,'$.status')='complete' LIMIT 64`, id, c.Key)
	if err != nil {
		return nil, chunkEvidence{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var b, raw []byte
		var text string
		if err = rows.Scan(&b, &text, &raw); err != nil {
			return nil, chunkEvidence{}, err
		}
		var j mapJob
		if json.Unmarshal(raw, &j) != nil {
			continue
		}
		matched := false
		for _, v := range j.Plan.Chunks {
			if v == c {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		g, e := decodeTerrain(b)
		if e != nil {
			continue
		}
		var evidence chunkEvidence
		if json.Unmarshal([]byte(text), &evidence) != nil || (evidence.TerrainSHA != "" && evidence.TerrainSHA != shaMap(b)) {
			continue
		}
		g.Components = components
		b, e = encodeTerrain(g)
		if e != nil {
			return nil, evidence, e
		}
		g.Samples = nil
		evidence.Metadata = &g
		evidence.Bytes = len(b)
		evidence.SourceBytes = 0
		evidence.Reused = true
		return b, evidence, nil
	}
	return nil, chunkEvidence{}, rows.Err()
}

// Authenticated publisher redirects may select a dated snapshot or its download
// mirror, not a different region, arbitrary host, query credential or local service.
func regionalRedirect(from, location string) (string, error) {
	old, e := url.Parse(from)
	if e != nil {
		return "", errors.New("invalid regional redirect origin")
	}
	target, e := url.Parse(location)
	if e != nil {
		return "", errors.New("invalid regional redirect")
	}
	target = old.ResolveReference(target)
	approved := target.Scheme == "https" && target.Port() == "" && (target.Hostname() == "download.geofabrik.de" || strings.HasPrefix(target.Hostname(), "download-") && strings.HasSuffix(target.Hostname(), ".geofabrik.de"))
	if old.Hostname() == "127.0.0.1" {
		approved = target.Host == old.Host && target.Scheme == old.Scheme
	}
	if !approved || target.User != nil || target.RawQuery != "" || target.Fragment != "" || path.Dir(target.Path) != path.Dir(old.Path) {
		return "", errors.New("regional redirect outside approved publisher/dataset path")
	}
	before, after := path.Base(old.Path), path.Base(target.Path)
	if before != after {
		stem := strings.TrimSuffix(before, "-latest.osm.pbf")
		date := strings.TrimSuffix(strings.TrimPrefix(after, stem+"-"), ".osm.pbf")
		digits := len(date) == 6 || len(date) == 8
		for _, c := range date {
			digits = digits && c >= '0' && c <= '9'
		}
		if stem == before || !strings.HasPrefix(after, stem+"-") || !strings.HasSuffix(after, ".osm.pbf") || !digits {
			return "", errors.New("regional redirect changes dataset identity")
		}
	}
	return target.String(), nil
}
