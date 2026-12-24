package core

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	pb "github.com/qedus/osmpbf/OSMPBF"
)

const regionalHalo = 0.02
const maxRegionalCandidates = 12

// Reserve the last two counter values for unknown cost and no plan.
// Actual source admission is based on remaining disk and explicit consent.
const maxRegionalBytes int64 = math.MaxInt64 - 2
const maxRegionalClipBytes = 64 << 20
const preparationRegionFreshness = 24 * time.Hour

func regionalEnvelope(b [4]float64) [4]float64 {
	return [4]float64{b[0] - regionalHalo, b[1] - regionalHalo, b[2] + regionalHalo, b[3] + regionalHalo}
}

type preparedRegion struct {
	feature regionFeature
	address string
	file    string
	bytes   int64 // zero means unknown until a validated response
	partial int64
	cached  *pbfCacheEntry
	covers  bool
	refresh bool
}

func (r preparedRegion) remaining() int64 {
	if r.cached != nil && !r.refresh {
		return 0
	}
	return max(r.bytes-r.partial, 0)
}

func (r preparedRegion) sourcePath() string {
	if r.cached != nil && r.cached.Snapshot {
		return strings.TrimSuffix(r.file, ".osm.pbf") + ".snapshot-" + r.cached.SHA256 + ".osm.pbf"
	}
	return r.file
}

func preparationRegionAddress(address, catalog string) (*url.URL, bool) {
	u, err := url.Parse(address)
	index, indexErr := url.Parse(catalog)
	if err != nil || indexErr != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, ".osm.pbf") {
		return nil, false
	}
	approved := u.Scheme == "https" && u.Host == "download.geofabrik.de"
	fixture := u.Scheme == index.Scheme && u.Host == index.Host && index.Hostname() == "127.0.0.1"
	return u, approved || fixture
}

func verifiedRegionalCache(r preparedRegion) *pbfCacheEntry {
	if checkPreparationDir(filepath.Dir(r.file)) != nil {
		return nil
	}
	raw, err := readPreparationCacheRecord(r.file + ".json")
	var entry pbfCacheEntry
	if err != nil || len(raw) > 4096 || json.Unmarshal(raw, &entry) != nil || entry.Bytes <= 0 || entry.Bytes > maxRegionalBytes {
		return nil
	}
	if hash, err := hex.DecodeString(entry.SHA256); err != nil || len(hash) != 32 {
		return nil
	}
	if final, err := regionalRedirect(r.address, entry.URL); err != nil || final != entry.URL {
		return nil
	}
	r.cached = &entry
	path := r.sourcePath()
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() != entry.Bytes {
		return nil
	}
	if sum, err := hashFile(path); err != nil || sum != entry.SHA256 {
		return nil
	}
	return &entry
}

type preparationRegionPlan struct {
	bounds     [4]float64
	regions    []preparedRegion
	validUntil time.Time
}

func (p *mapProvider) rememberedPreparationRegions(bounds [4]float64) []preparedRegion {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.preparationRegions.bounds == bounds && time.Now().Before(p.preparationRegions.validUntil) {
		return slices.Clone(p.preparationRegions.regions)
	}
	return nil
}

func (p *mapProvider) rememberPreparationRegions(bounds [4]float64, regions []preparedRegion) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// One normal Get a Map flow is active at a time. Keep its exact selection
	// while tools install or an immediate retry reuses acquired sources.
	p.preparationRegions = preparationRegionPlan{bounds, slices.Clone(regions), time.Now().Add(30 * time.Minute)}
}

func (s *Store) planPreparationRegions(ctx context.Context, p *mapProvider, bounds [4]float64) ([]preparedRegion, error) {
	catalog := p.catalog
	if catalog == "" {
		catalog = "https://download.geofabrik.de/index-v1.json"
	}
	cache := s.path + ".map-cache"
	if err := checkPreparationDir(cache); err != nil {
		return nil, err
	}
	data, err := loadRegionCatalog(ctx, p, cache, catalog)
	if err != nil {
		return nil, err
	}
	var root struct{ Features []regionFeature }
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	envelope := regionalEnvelope(bounds)
	if envelope[0] < -180 || envelope[2] > 180 || envelope[1] < -mapMercatorLimit || envelope[3] > mapMercatorLimit {
		return nil, errors.New("regional data does not support this map and its surrounding area")
	}
	sort.Slice(root.Features, func(i, j int) bool {
		a, b := areaOfRegion(root.Features[i]), areaOfRegion(root.Features[j])
		if a != b {
			return a < b
		}
		return root.Features[i].Properties.URLs["pbf"] < root.Features[j].Properties.URLs["pbf"]
	})
	candidates := make([]preparedRegion, 0, maxRegionalCandidates)
	seen := map[string]bool{}
	for _, f := range root.Features {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		address := f.Properties.URLs["pbf"]
		u, ok := preparationRegionAddress(address, catalog)
		if !ok || seen[address] || !footprintIntersects(f.Geometry, envelope) {
			continue
		}
		seen[address] = true
		// Keep the old publisher-derived cache path so verified inputs remain reusable.
		id := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".osm.pbf"), "/", "-")
		if id == "" || strings.ContainsAny(id, `\:<>"|?*`) {
			continue
		}
		r := preparedRegion{feature: f, address: address, file: filepath.Join(cache, "pbf", id+".osm.pbf"), covers: footprintCovers(f.Geometry, envelope)}
		r.cached = verifiedRegionalCache(r)
		if r.cached != nil {
			r.bytes = r.cached.Bytes
		} else {
			rec, size := readSourcePartial(r.file + ".partial")
			if final, err := regionalRedirect(address, rec.URL); err == nil && final == rec.URL && rec.ifRange() != "" && size > 0 && rec.Total <= maxRegionalBytes {
				// A validated prefix records the size of the representation it
				// belongs to. Keep it for planning if the short HEAD probe fails.
				// If-Range and actual response limits still govern the transfer.
				r.bytes, r.partial = rec.Total, size
			}
		}
		candidates = append(candidates, r)
		if len(candidates) == maxRegionalCandidates {
			break
		}
	}
	// At most maxRegionalCandidates bounded size requests; asking together
	// keeps the estimate short enough that Download is not kept waiting.
	var sizes sync.WaitGroup
	for i := range candidates {
		r := &candidates[i]
		if r.cached == nil {
			sizes.Add(1)
			go func() {
				defer sizes.Done()
				if n := preparationRegionSize(ctx, p, r.address); n > 0 {
					if n != r.bytes {
						r.partial = 0
					}
					r.bytes = n
				}
			}()
		}
	}
	sizes.Wait()
	selected, err := selectPreparationRegions(candidates, envelope)
	if err == nil && len(selected) == 1 {
		s.revalidatePreparationRegion(ctx, p, &selected[0])
	}
	// A partially cached set can already contain incompatible dates. Recheck
	// retained members before spending the remaining consent on missing ones.
	if err == nil && len(selected) > 1 {
		var retained []preparedRegion
		for _, r := range selected {
			if r.cached != nil {
				retained = append(retained, r)
			}
		}
		if len(retained) > 1 {
			if _, mismatch := checkRegionalSnapshot(retained); mismatch != nil {
				for i := range selected {
					s.refreshPreparationRegion(ctx, p, &selected[i])
				}
				changed := false
				remaining := int64(maxRegionalBytes)
				for _, r := range selected {
					changed = changed || r.refresh
					if r.bytes > remaining {
						return nil, errors.New("updated regional sources exceed the supported processing limit — choose a smaller area or move away from region boundaries")
					}
					remaining -= r.bytes
				}
				if !changed {
					return nil, mismatch
				}
			}
		}
	}
	return selected, err
}

// A selected moving single-source archive gets one bounded, explicit-action
// revalidation. Provider failure keeps the verified offline candidate and its
// original dates. A changed publication enters the normal consent ledger.
func (s *Store) revalidatePreparationRegion(ctx context.Context, p *mapProvider, r *preparedRegion) {
	if r.cached == nil || !strings.HasSuffix(r.address, "-latest.osm.pbf") {
		return
	}
	date := r.cached.Checked
	if date == "" {
		date = r.cached.Acquired
	}
	now := s.Now().UTC()
	if at, err := time.Parse(time.RFC3339, date); err == nil && !at.After(now) && now.Sub(at) < preparationRegionFreshness {
		return
	}
	s.refreshPreparationRegion(ctx, p, r)
}

func (s *Store) refreshPreparationRegion(ctx context.Context, p *mapProvider, r *preparedRegion) {
	if r.cached == nil || !strings.HasSuffix(r.address, "-latest.osm.pbf") {
		return
	}
	now := s.Now().UTC()
	ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	client := mapHTTPClient(ctx, p.client)
	address := r.address
	for range 3 {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
		if err != nil {
			return
		}
		if address == r.cached.URL && r.cached.ETag != "" {
			req.Header.Set("If-None-Match", r.cached.ETag)
		}
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case 301, 302, 307, 308:
			address, err = regionalRedirect(address, resp.Header.Get("Location"))
			if err != nil {
				return
			}
			continue
		case http.StatusNotModified:
			if req.Header.Get("If-None-Match") == "" {
				return
			}
		case http.StatusOK:
			tag := (partialRecord{ETag: resp.Header.Get("ETag")}).ifRange()
			if address != r.cached.URL || tag == "" || tag != r.cached.ETag || resp.ContentLength != r.cached.Bytes {
				if resp.ContentLength > 0 && resp.ContentLength <= maxRegionalBytes {
					r.bytes, r.refresh = resp.ContentLength, true
				}
				return
			}
		default:
			return
		}
		entry := *r.cached
		entry.Checked = now.Format(time.RFC3339)
		if err := writePreparationCacheFile(filepath.Dir(r.file), r.file+".json", mustJSON(entry)); err == nil {
			r.cached = &entry
		}
		return
	}
}

func preparationRegionSize(ctx context.Context, p *mapProvider, address string) int64 {
	// Keep previews quick. During an approved acquisition the publisher's
	// redirect and the dated object can require separate TLS connections.
	// Share one bounded deadline across the chain, without retrying a probe.
	timeout := 2500 * time.Millisecond
	if budget, _ := ctx.Value(mapBudgetKey{}).(*mapBudget); budget != nil {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client := mapHTTPClient(ctx, p.client)
	for i := 0; i < 3; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
		if err != nil {
			return 0
		}
		req.Header.Set("User-Agent", "GNSS-Command/0.1 bounded regional preparation")
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return max(resp.ContentLength, 0)
		}
		if resp.StatusCode != 301 && resp.StatusCode != 302 && resp.StatusCode != 307 && resp.StatusCode != 308 {
			return 0
		}
		address, err = regionalRedirect(address, resp.Header.Get("Location"))
		if err != nil {
			return 0
		}
	}
	return 0
}

var errRegionalCoverage = errors.New("no bounded regional source plan covers this area and its surroundings — up to three regions must cover the entire area without gaps")

func selectPreparationRegions(candidates []preparedRegion, envelope [4]float64) ([]preparedRegion, error) {
	var best []preparedRegion
	bestCost := int64(math.MaxInt64)
	for _, r := range candidates {
		if !r.covers || r.bytes > maxRegionalBytes {
			continue
		}
		cost := r.remaining()
		if r.bytes == 0 {
			// Unknown local sources undergo bounded admission on the response.
			if areaOfRegion(r.feature) > 100 {
				continue
			}
			cost = maxRegionalBytes + 1
		}
		if cost < bestCost {
			best, bestCost = []preparedRegion{r}, cost
		}
	}
	// Compare bytes still needed, including partials. On a tie prefer fewer
	// sources. A continent-sized parent must not hide cheaper regional clips.
	consider := func(set []preparedRegion) {
		remaining := int64(maxRegionalBytes)
		var cost int64
		cached := true
		var raw []json.RawMessage
		var available [][4]float64
		for i, r := range set {
			if r.covers || r.bytes <= 0 || r.bytes > remaining {
				return
			}
			for _, other := range set[:i] {
				if r.file != "" && r.file == other.file {
					return
				}
			}
			remaining -= r.bytes
			cost += r.remaining()
			cached = cached && r.cached != nil
			raw = append(raw, r.feature.Geometry)
			available = append(available, envelope)
		}
		if cost >= bestCost || !footprintsCoverAvailable(raw, envelope, available) {
			return
		}
		if cached && len(best) > 0 {
			if _, err := checkRegionalSnapshot(set); err != nil {
				return
			}
		}
		best, bestCost = set, cost
	}
	for i, a := range candidates {
		for _, b := range candidates[i+1:] {
			consider([]preparedRegion{a, b})
		}
	}
	if bestCost > 0 {
		for i, a := range candidates {
			for j := i + 1; j < len(candidates); j++ {
				for _, c := range candidates[j+1:] {
					consider([]preparedRegion{a, candidates[j], c})
				}
			}
		}
	}
	if len(best) == 0 {
		for _, candidate := range candidates {
			if candidate.bytes <= 0 {
				return nil, errors.New("regional source size unavailable — cannot verify the boundary plan")
			}
		}
		return nil, errRegionalCoverage
	}
	return best, nil
}

func (s *Store) acquirePreparationRegion(ctx context.Context, p *mapProvider, job *prepJob, r preparedRegion, limit int64) (pbfCacheEntry, error) {
	var entry pbfCacheEntry
	if r.cached = verifiedRegionalCache(r); r.cached != nil && !r.refresh {
		job.set(prepStageDownload, "reusing verified cached geographical data")
		if r.cached.Bytes > limit {
			return entry, errors.New("cached regional source exceeds the supported processing limit")
		}
		return *r.cached, nil
	}
	if e := ownedPreparationDir(filepath.Dir(r.file)); e != nil {
		return entry, e
	}
	space, e := regionalFileSpace(s.path, r.file+".partial")
	if e != nil {
		return entry, e
	}
	limit = min(limit, space)
	if r.bytes > limit {
		return entry, errors.New("insufficient disk space for the regional source")
	}
	job.set(prepStageDownload, "downloading "+r.feature.Properties.Name+" geographical data")
	partial := r.file + ".partial"
	// No fixed total deadline: a large source on a slow link must be able to
	// finish. The stall watchdog, operator Stop and the job context bound it.
	dlCtx, cancel := context.WithCancel(context.WithValue(ctx, mapDiskFloorKey{}, func() error {
		_, e := regionalFileSpace(s.path, "")
		return e
	}))
	defer cancel()
	client := *p.client
	client.Timeout = 0
	var tag string
	address, n, err := resumableFetch(dlCtx, mapHTTPClient(dlCtx, &client), r.address, partial, limit, regionalStallTimeout, "GNSS-Command/0.1 bounded regional preparation", regionalRedirect, func(resp *http.Response) {
		tag = (partialRecord{ETag: resp.Header.Get("ETag")}).ifRange()
	}, nil)
	if err != nil {
		return entry, err
	}
	if _, err = pbfHeader(partial); err != nil {
		discardPartial(partial)
		return entry, fmt.Errorf("invalid geographical source extract: %w", err)
	}
	if err = scanPBF(dlCtx, partial, func(*pb.PrimitiveBlock) error { return nil }); err != nil {
		if dlCtx.Err() == nil {
			discardPartial(partial)
		}
		return entry, fmt.Errorf("validate geographical source blocks: %w", err)
	}
	sum, err := hashFile(partial)
	if err != nil {
		return entry, err
	}
	if tag == "" {
		if raw, err := readPreparationCacheRecord(partial + ".json"); err == nil {
			var rec partialRecord
			if json.Unmarshal(raw, &rec) == nil && rec.URL == address && rec.Total == n {
				tag = (partialRecord{ETag: rec.ETag}).ifRange()
			}
		}
	}
	if r.cached != nil && r.cached.SHA256 == sum && r.cached.URL == address {
		entry = *r.cached
		entry.ETag = tag
		entry.Checked = s.Now().UTC().Format(time.RFC3339)
		if err := writePreparationCacheFile(filepath.Dir(r.file), r.file+".json", mustJSON(entry)); err != nil {
			return entry, err
		}
		discardPartial(partial)
		return entry, nil
	}
	entry = pbfCacheEntry{URL: address, Name: r.feature.Properties.Name, SHA256: sum, Bytes: n, Acquired: s.Now().UTC().Format(time.RFC3339), ETag: tag, Snapshot: true}
	file, err := os.OpenFile(partial, os.O_RDWR, 0)
	if err != nil {
		return entry, err
	}
	if err = errors.Join(file.Sync(), file.Close()); err != nil {
		return entry, err
	}
	// Keep the complete retained partial until the pointer commits. A retry
	// can finish a publication without transferring the same bytes again.
	next := r
	next.cached = &entry
	if err := publishRegionalSnapshot(partial, next.sourcePath(), sum); err != nil {
		return entry, err
	}
	if err := writePreparationCacheFile(filepath.Dir(r.file), r.file+".json", mustJSON(entry)); err != nil {
		return entry, err
	}
	discardPartial(partial)
	if old := r.sourcePath(); old != next.sourcePath() && old != r.file {
		_ = os.Remove(old)
	}
	return entry, nil
}

func publishRegionalSnapshot(partial, target, sum string) error {
	if err := os.Link(partial, target); err == nil {
		return nil
	}
	if info, err := os.Lstat(target); err == nil && info.Mode().IsRegular() {
		if actual, err := hashFile(target); err == nil && actual == sum {
			return nil
		}
	}
	// Filesystems without hard links stage a bounded stream before replacing
	// the target. A locked file or failed pointer can never consume the partial.
	input, err := os.Open(partial)
	if err != nil {
		return err
	}
	defer input.Close()
	file, err := os.CreateTemp(filepath.Dir(target), "snapshot-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	st, err := input.Stat()
	if err != nil {
		file.Close()
		return err
	}
	if err = mapDiskReserve(target, uint64(st.Size())+128<<20); err != nil {
		file.Close()
		return err
	}
	size, copyErr := io.Copy(file, io.LimitReader(input, st.Size()))
	if err := errors.Join(copyErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if size != st.Size() {
		return io.ErrUnexpectedEOF
	}
	if actual, err := hashFile(file.Name()); err != nil || actual != sum {
		return errors.New("regional snapshot changed during local publication")
	}
	return os.Rename(file.Name(), target)
}
