package core

// Automated offline map preparation (issue #98): zero-GIS operator preparation
// of enhanced Format 2 maps through the existing Get a Map entry. The pipeline
// reuses the approved architecture exactly: bounded cache-first acquisition
// with the existing consent ledger, pack osmium crop/filter/export, the ported
// Go classifier, qualified GDAL MVT tiling (SIMPLIFICATION=4, CONF layer
// mapping, z14 clamp), gnss-mvt-repair zero-invalid gate, DEM/land-cover
// raster stages, validation and atomic Format 2 publication. Heavy stages run
// as isolated child processes outside every GNSS write lock; operator-facing
// progress uses the approved four plain-language stages.
import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- operator-facing job model ----

// prepStage is one of the four approved plain-language operator stages.
const (
	prepStageDownload  = "Downloading geographical data"
	prepStageFeatures  = "Processing map features"
	prepStageTerrain   = "Preparing terrain & elevation"
	prepStageQuality   = "Checking map quality"
	prepStageComplete  = "complete"
	prepStageFailed    = "failed"
	prepStageCancelled = "cancelled"
	prepStageConsent   = "consent" // paused awaiting additional transfer approval
)

type prepJobState struct {
	ID          string     `json:"id"`
	Stage       string     `json:"stage"`
	Detail      string     `json:"detail,omitempty"`
	Error       string     `json:"error,omitempty"`
	Consent     bool       `json:"awaiting_consent,omitempty"`
	Cancelled   bool       `json:"cancelled,omitempty"`
	MapID       string     `json:"map_id,omitempty"`
	Missing     []string   `json:"missing,omitempty"`
	Started     string     `json:"started"`
	Updated     string     `json:"updated"`
	Received    int64      `json:"received_bytes"`
	Circle      [2]float64 `json:"centre"`
	RadiusM     float64    `json:"radius_m"`
	Recoverable bool       `json:"recoverable,omitempty"`
	// Products is the per-part progress for the unified progress bar (#111):
	// network bytes received for each download part in this attempt, and the
	// state of every part. A part completed with zero network bytes was served
	// from the verified local cache.
	Products map[string]prepProduct `json:"products,omitempty"`
}

type prepProduct struct {
	State    string `json:"state"` // waiting, active, done, absent
	Received int64  `json:"received_bytes"`
	base     int64
}

// prepParts lists the job's parts; downloads first, then processing steps.
var prepParts = []string{"map_data", "terrain", "landcover", "features", "quality"}

type prepJob struct {
	mu      sync.Mutex
	state   prepJobState
	cancel  context.CancelFunc
	running bool
}

func (j *prepJob) snapshot() prepJobState {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.state
	if j.state.Products != nil {
		st.Products = map[string]prepProduct{}
		for k, v := range j.state.Products {
			if v.State == "active" {
				v.Received = max(j.state.Received-v.base, 0)
			}
			st.Products[k] = v
		}
	}
	return st
}

// part marks key active (closing any other active part as done).
func (j *prepJob) part(key string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.closeActiveLocked("done")
	p := j.state.Products[key]
	p.State, p.base = "active", j.state.Received
	j.state.Products[key] = p
}

// partAbsent records that the source has no data for key in this area.
func (j *prepJob) partAbsent(key string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	p := j.state.Products[key]
	if p.State == "active" {
		p.Received = max(j.state.Received-p.base, 0)
	}
	p.State = "absent"
	j.state.Products[key] = p
}

func (j *prepJob) closeActiveLocked(state string) {
	for k, v := range j.state.Products {
		if v.State == "active" {
			v.Received = max(j.state.Received-v.base, 0)
			v.State = state
			j.state.Products[k] = v
		}
	}
}

func (j *prepJob) set(stage, detail string) {
	j.mu.Lock()
	j.state.Stage = stage
	j.state.Detail = detail
	j.state.Updated = time.Now().UTC().Format(wireTime)
	j.mu.Unlock()
}

func (j *prepJob) fail(err error) {
	j.mu.Lock()
	j.closeActiveLocked("failed")
	j.state.Error = err.Error()
	if j.state.Stage != prepStageConsent {
		j.state.Stage = prepStageFailed
	}
	j.state.Updated = time.Now().UTC().Format(wireTime)
	j.mu.Unlock()
}

// prepJobRegistry tracks the single active preparation (the existing
// terrainPreparation mutex already serializes heavy map work process-wide).
var prepJobs = struct {
	sync.Mutex
	job *prepJob
}{}

func currentPrepJob() *prepJob {
	prepJobs.Lock()
	defer prepJobs.Unlock()
	return prepJobs.job
}

// ---- child process execution ----

// packEnv builds the isolated child environment from the pack env contract:
// absolute binary invocation, bundled GDAL/PROJ data, networking disabled, no
// operator toolchain or HOME influence.
func packEnv(packDir string) []string {
	bindir := filepath.Join(packDir, "bin")
	pathSep := string(os.PathListSeparator)
	path := bindir + pathSep + "/usr/bin" + pathSep + "/bin"
	if runtime.GOOS == "windows" {
		path = bindir + pathSep + `C:\Windows\System32` + pathSep + `C:\Windows`
	}
	return []string{
		"PATH=" + path,
		"GDAL_DATA=" + filepath.Join(packDir, "share", "gdal"),
		"PROJ_DATA=" + filepath.Join(packDir, "share", "proj"),
		"PROJ_NETWORK=OFF",
		"HOME=" + os.TempDir(),
		"GDAL_PAM_ENABLED=NO",
	}
}

// runPack executes one pack binary with bounded time, capturing output for
// honest error reporting. No shell, no user input beyond fixed arguments.
func runPack(ctx context.Context, packDir, binary string, args ...string) error {
	exe := filepath.Join(packDir, "bin", binary)
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = packEnv(packDir)
	cmd.Dir = os.TempDir()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	cmd.Stdout = nil
	if err := cmd.Run(); err != nil {
		tail := stderr.String()
		if len(tail) > 600 {
			tail = tail[len(tail)-600:]
		}
		return fmt.Errorf("%s failed: %v — %s", binary, err, strings.TrimSpace(tail))
	}
	return nil
}

func runPackOutput(ctx context.Context, packDir, binary string, args ...string) ([]byte, error) {
	exe := filepath.Join(packDir, "bin", binary)
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = packEnv(packDir)
	cmd.Dir = os.TempDir()
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		tail := stderr.String()
		if len(tail) > 600 {
			tail = tail[len(tail)-600:]
		}
		return nil, fmt.Errorf("%s failed: %v — %s", binary, err, strings.TrimSpace(tail))
	}
	return out, nil
}

// ---- OSM regional PBF file cache ----

type pbfCacheEntry struct {
	URL      string `json:"url"`
	Name     string `json:"name"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	Acquired string `json:"acquired"`
}

// acquireRegionalPBF returns the path of a verified cached regional PBF covering
// the bounds, downloading it through the consent-counted transport when missing.
// Discovery reuses the existing catalog/footprint/publisher validation exactly;
// loadRegionCatalog resolves the regional source index fresh-first, falling
// back to a hash-verified stale copy when the network is unreachable. The
// fallback is safe because every artifact the catalog names is independently
// content-verified before use. Only genuinely fresh bytes renew the cache, so
// a fallback never resets its age or pins outdated coverage after reconnection.
func loadRegionCatalog(ctx context.Context, p *mapProvider, cache, catalog string) ([]byte, error) {
	index := filepath.Join(cache, "regions.json")
	var data []byte
	if st, e := os.Stat(index); e == nil && time.Since(st.ModTime()) < 24*time.Hour && st.Size() <= mapLimit {
		data, _ = os.ReadFile(index)
		hash, _ := os.ReadFile(index + ".sha256")
		if string(hash) != shaMap(data)+"\n"+catalog {
			data = nil
		}
	}
	if data != nil {
		return data, nil
	}
	data, err := p.request(ctx, "GET", catalog, "")
	if err != nil {
		if stale, se := os.ReadFile(index); se == nil && len(stale) > 0 {
			if hash, he := os.ReadFile(index + ".sha256"); he == nil && string(hash) == shaMap(stale)+"\n"+catalog {
				return stale, nil
			}
		}
		return nil, errors.New("regional source catalog unavailable — check network connection")
	}
	var check struct {
		Features []regionFeature `json:"features"`
	}
	if json.Unmarshal(data, &check) != nil || len(check.Features) == 0 {
		return nil, errors.New("invalid regional source index")
	}
	if os.MkdirAll(cache, 0700) == nil {
		if os.WriteFile(index+".tmp", data, 0600) == nil {
			_ = os.Remove(index)
			if os.Rename(index+".tmp", index) == nil {
				_ = os.WriteFile(index+".sha256", []byte(shaMap(data)+"\n"+catalog), 0600)
			}
		}
	}
	return data, nil
}

// the difference from the legacy path is durability: the file is the enhanced
// pipeline's input, so it is retained and content-verified on reuse.
func (s *Store) acquireRegionalPBF(ctx context.Context, p *mapProvider, job *prepJob, bounds [4]float64) (string, *pbfCacheEntry, error) {
	cache := s.path + ".map-cache"
	if s.path == ":memory:" {
		return "", nil, errors.New("preparation requires a persistent Command database")
	}
	if e := os.MkdirAll(filepath.Join(cache, "pbf"), 0700); e != nil {
		return "", nil, e
	}
	catalog := p.catalog
	if catalog == "" {
		catalog = "https://download.geofabrik.de/index-v1.json"
	}
	job.set(prepStageDownload, "checking regional source catalog")
	data, cerr := loadRegionCatalog(ctx, p, cache, catalog)
	if cerr != nil {
		return "", nil, cerr
	}
	var root struct {
		Features []regionFeature `json:"features"`
	}
	if e := json.Unmarshal(data, &root); e != nil {
		return "", nil, e
	}
	candidates := []regionFeature{}
	for _, f := range root.Features {
		if footprintCovers(f.Geometry, bounds) && f.Properties.URLs["pbf"] != "" {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		return "", nil, errors.New("no regional OpenStreetMap source covers this area completely — try a smaller radius or an area away from region boundaries")
	}
	sort.Slice(candidates, func(i, j int) bool { return areaOfRegion(candidates[i]) < areaOfRegion(candidates[j]) })
	candidate := candidates[0]
	address := candidate.Properties.URLs["pbf"]
	u, e := url.Parse(address)
	testURL, _ := url.Parse(catalog)
	if e != nil || u.User != nil || !strings.HasSuffix(u.Path, ".osm.pbf") || !((u.Scheme == "https" && u.Host == "download.geofabrik.de") || (u.Host == testURL.Host && u.Scheme == testURL.Scheme && u.Hostname() == "127.0.0.1")) {
		return "", nil, errors.New("regional source URL is not an approved publisher")
	}
	// cache identity: the publisher path is stable across daily updates; the
	// snapshot is immutable for our purposes once verified.
	id := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".osm.pbf")
	id = strings.ReplaceAll(id, "/", "-")
	entryPath := filepath.Join(cache, "pbf", id+".json")
	filePath := filepath.Join(cache, "pbf", id+".osm.pbf")
	var entry pbfCacheEntry
	if raw, e := os.ReadFile(entryPath); e == nil && json.Unmarshal(raw, &entry) == nil {
		if st, se := os.Stat(filePath); se == nil && st.Size() == entry.Bytes {
			sum, he := hashFile(filePath)
			if he == nil && sum == entry.SHA256 {
				job.set(prepStageDownload, "reusing verified cached geographical data — no download needed")
				return filePath, &entry, nil
			}
		}
		_ = os.Remove(filePath)
		_ = os.Remove(entryPath)
	}
	// admission before download: the regional snapshot must fit processing disk
	if e := mapDiskReserve(s.path, uint64(3*pbfFileLimit)); e != nil {
		return "", nil, e
	}
	job.set(prepStageDownload, "downloading "+candidate.Properties.Name+" geographical data")
	// Resumable (#111): an interrupted extract keeps its received prefix and
	// Retry continues from it; nothing partial is used before full verification.
	partial := filePath + ".partial"
	cleanupPartials(filepath.Join(cache, "pbf"))
	dlCtx, cancelDl := context.WithTimeout(ctx, 30*time.Minute)
	defer cancelDl()
	client := *p.client
	client.Timeout = 30 * time.Minute
	finalURL, n, e := resumableFetch(dlCtx, mapHTTPClient(dlCtx, &client), address, partial, pbfFileLimit, regionalStallTimeout, "GNSS-Command/0.1 bounded regional preparation", regionalRedirect, nil, nil)
	if e != nil {
		if strings.Contains(e.Error(), "exceeds 1 GB") {
			return "", nil, errors.New("regional source exceeds the 1 GB preparation limit — choose a smaller area")
		}
		return "", nil, e
	}
	address = finalURL
	// structural verification: the header must parse and cover the request
	if _, e := pbfHeader(partial); e != nil {
		discardPartial(partial)
		return "", nil, fmt.Errorf("downloaded geographical data is not a valid regional extract: %v", e)
	}
	sum, e := hashFile(partial)
	if e != nil {
		return "", nil, e
	}
	if e := os.Rename(partial, filePath); e != nil {
		return "", nil, e
	}
	_ = os.Remove(partial + ".json")
	h := sum
	entry = pbfCacheEntry{URL: address, Name: candidate.Properties.Name, SHA256: h, Bytes: n, Acquired: time.Now().UTC().Format(time.RFC3339)}
	raw, _ := json.Marshal(entry)
	_ = os.WriteFile(entryPath, raw, 0600)
	return filePath, &entry, nil
}

func hashFile(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e := io.Copy(h, io.LimitReader(f, pbfFileLimit+1)); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- pipeline stages ----

// osmiumToGeoJSONSeq crops, filters and exports the regional PBF through the
// pack osmium, reproducing the qualified POC invocation exactly.
func osmiumToGeoJSONSeq(ctx context.Context, packDir, pbfPath string, bounds [4]float64, work string, emit func(string)) error {
	crop := filepath.Join(work, "crop.osm.pbf")
	halo := 0.02
	bbox := fmt.Sprintf("%g,%g,%g,%g", bounds[0]-halo, bounds[1]-halo, bounds[2]+halo, bounds[3]+halo)
	emit("cropping regional data to your area")
	if e := runPack(ctx, packDir, "osmium", "extract", "-b", bbox, "-s", "smart", "--overwrite", "-o", crop, pbfPath); e != nil {
		return errors.New("geographical data could not be prepared for this area — the regional extract may be incomplete")
	}
	filt := filepath.Join(work, "filtered.osm.pbf")
	emit("selecting map features")
	if e := runPack(ctx, packDir, "osmium", "tags-filter", "--overwrite", "-o", filt, crop,
		"nwr/highway", "wr/building", "nwr/waterway", "wr/natural", "nwr/water", "wr/landuse", "n/place", "n/natural",
		"nwr/tourism", "nwr/amenity", "nwr/historic", "nwr/leisure", "nwr/aerialway", "w/railway", "w/boundary=administrative"); e != nil {
		return e
	}
	seq := filepath.Join(work, "all.geojsonseq")
	emit("assembling map geometry")
	return runPack(ctx, packDir, "osmium", "export", "--overwrite", "-f", "geojsonseq", "-o", seq, filt)
}

// classifyBands reads the osmium geojsonseq, applies the ported classifier and
// writes one geojsonseq per (layer, minzoom) band for GDAL assembly.
func classifyBands(ctx context.Context, work string) (map[string]int, error) {
	bands := map[string]int{}
	seqPath := filepath.Join(work, "all.geojsonseq")
	f, e := os.Open(seqPath)
	if e != nil {
		return bands, e
	}
	defer f.Close()
	outDir := filepath.Join(work, "bands")
	if e := os.MkdirAll(outDir, 0700); e != nil {
		return bands, e
	}
	writers := map[string]*os.File{}
	closeAll := func() {
		for _, w := range writers {
			w.Close()
		}
	}
	reader := bufioReader(f)
	total := 0
	for {
		if ctx.Err() != nil {
			closeAll()
			return bands, ctx.Err()
		}
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && line[0] == 0x1e {
			line = line[1:] // RFC 8142 record separator prefixes each geojsonseq feature
		}
		if len(line) > 0 {
			var feat struct {
				Type       string          `json:"type"`
				Properties map[string]any  `json:"properties"`
				Geometry   json.RawMessage `json:"geometry"`
			}
			if json.Unmarshal(line, &feat) == nil && len(feat.Geometry) > 0 {
				geom, ge := parseGeom(feat.Geometry)
				var gtype string
				var head struct {
					Type string `json:"type"`
				}
				_ = json.Unmarshal(feat.Geometry, &head)
				gtype = head.Type
				if ge == nil && geom != nil {
					for _, c := range classifyOSM(feat.Properties, gtype, geom) {
						band := fmt.Sprintf("%s__z%d", c.Layer, c.Z)
						w, ok := writers[band]
						if !ok {
							var we error
							w, we = os.Create(filepath.Join(outDir, band+".geojsonseq"))
							if we != nil {
								closeAll()
								return bands, we
							}
							writers[band] = w
						}
						geomOut := feat.Geometry
						if c.Replacement != nil {
							gj, _ := json.Marshal(map[string]any{"type": "Point", "coordinates": [2]float64{(*c.Replacement)[0], (*c.Replacement)[1]}})
							geomOut = gj
						}
						rec, _ := json.Marshal(map[string]any{"type": "Feature", "properties": c.Props, "geometry": json.RawMessage(geomOut)})
						w.Write([]byte{0x1e})
						w.Write(rec)
						w.Write([]byte("\n"))
						bands[band]++
						total++
					}
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	closeAll()
	if total == 0 {
		return bands, errors.New("no map features found in this area — the map would be empty")
	}
	return bands, nil
}

func bufioReader(f *os.File) *bufio.Reader {
	return bufio.NewReaderSize(f, 1<<20)
}

// tileVector runs the qualified GDAL MVT tiling: GPKG band assembly, then
// ogr2ogr MVT DIRECTORY z6–14 with SIMPLIFICATION=4 and the CONF layer/minzoom
// mapping, then the gnss-mvt-repair zero-invalid gate.
func tileVector(ctx context.Context, packDir, work string, bands map[string]int, emit func(string)) (string, error) {
	gpkg := filepath.Join(work, "src.gpkg")
	_ = os.Remove(gpkg)
	names := make([]string, 0, len(bands))
	for n := range bands {
		names = append(names, n)
	}
	sort.Strings(names)
	emit("preparing map features for tiling")
	for i, band := range names {
		src := filepath.Join(work, "bands", band+".geojsonseq")
		args := []string{"-f", "GPKG"}
		if i > 0 {
			args = append(args, "-update", "-append")
		}
		args = append(args, gpkg, src, "-nln", band)
		if e := runPack(ctx, packDir, "ogr2ogr", args...); e != nil {
			return "", e
		}
	}
	// CONF: band name -> target layer + minzoom (z already clamped at classify time)
	conf := map[string]any{}
	for _, band := range names {
		idx := strings.LastIndex(band, "__z")
		layer := band[:idx]
		z, _ := strconv.Atoi(band[idx+3:])
		conf[band] = map[string]any{"target_name": layer, "minzoom": z}
	}
	confJSON, _ := json.Marshal(conf)
	outdir := filepath.Join(work, "mvt-raw")
	_ = os.RemoveAll(outdir)
	args := []string{"-f", "MVT", outdir, gpkg,
		"-dsco", "FORMAT=DIRECTORY", "-dsco", "MINZOOM=6", "-dsco", "MAXZOOM=14",
		"-dsco", "COMPRESS=YES", "-dsco", "SIMPLIFICATION=4",
		"-dsco", "CONF=" + string(confJSON)}
	args = append(args, names...)
	emit("tiling map features")
	if e := runPack(ctx, packDir, "ogr2ogr", args...); e != nil {
		return "", e
	}
	repaired := filepath.Join(work, "mvt")
	_ = os.RemoveAll(repaired)
	report := filepath.Join(work, "repair-report.json")
	emit("repairing map geometry")
	if e := runPack(ctx, packDir, "gnss-mvt-repair", outdir, repaired, report); e != nil {
		return "", e
	}
	// zero-invalid gate: the report must prove zero invalid geometry after encoding
	raw, e := os.ReadFile(report)
	if e != nil {
		return "", e
	}
	var rep struct {
		InvalidAfter int `json:"invalid_after"`
		Tiles        int `json:"tiles"`
	}
	if json.Unmarshal(raw, &rep) != nil || rep.InvalidAfter != 0 {
		return "", errors.New("map geometry validation failed — preparation stopped, nothing published")
	}
	if rep.Tiles == 0 {
		return "", errors.New("tiling produced no map tiles in this area")
	}
	// independent verification pass
	verifyOut, e := runPackOutput(ctx, packDir, "gnss-mvt-repair", "--verify", repaired)
	if e != nil {
		return "", errors.New("final map geometry verification failed — nothing published")
	}
	_ = verifyOut
	return repaired, nil
}

// ingestVectorDir reads repaired MVT tiles from the directory into admitted form.
func ingestVectorDir(dir string) (*admittedProduct, error) {
	ap := &admittedProduct{minzoom: 99, maxzoom: -1}
	hashRows := [][5]any{}
	count := 0
	first := true
	e := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".pbf") {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) != 3 {
			return errors.New("unexpected tile layout")
		}
		z, e1 := strconv.Atoi(parts[0])
		x, e2 := strconv.Atoi(parts[1])
		y, e3 := strconv.Atoi(strings.TrimSuffix(parts[2], ".pbf"))
		if e1 != nil || e2 != nil || e3 != nil {
			return errors.New("unexpected tile coordinate")
		}
		data, e := os.ReadFile(path)
		if e != nil {
			return e
		}
		count++
		if count > maxTilesPerProduct {
			return errors.New("tile product exceeds tile count limit")
		}
		if len(data) == 0 || len(data) > maxTileBytes {
			return errors.New("tile outside size bounds")
		}
		if z < 0 || z > 22 || x < 0 || y < 0 || x >= (1<<z) || y >= (1<<z) {
			return errors.New("tile coordinate outside valid range")
		}
		if len(data) < 2 || data[0] != 0x1f || data[1] != 0x8b {
			return errors.New("vector tile is not gzip MVT")
		}
		if e := validateVectorTile(data); e != nil {
			return fmt.Errorf("tile %d/%d/%d: %w", z, x, y, e)
		}
		sha := shaMap(data)
		ap.tiles = append(ap.tiles, admittedTile{z, x, y, data, sha})
		hashRows = append(hashRows, [5]any{z, x, y, sha, len(data)})
		ap.bytes += len(data)
		if ap.bytes > maxProductBytes {
			return errors.New("vector product exceeds byte limit — choose a smaller area")
		}
		if z < ap.minzoom {
			ap.minzoom = z
		}
		if z > ap.maxzoom {
			ap.maxzoom = z
		}
		tb := tileBoundsWGS84(z, x, y)
		if first {
			ap.bounds = tb
			first = false
		} else {
			ap.bounds = unionBounds(ap.bounds, tb)
		}
		return nil
	})
	if e != nil {
		return nil, e
	}
	if count == 0 {
		return nil, errors.New("no vector tiles produced")
	}
	ap.setHash = tileSetHash(hashRows)
	return ap, nil
}

// ---- DEM / terrarium ----

// acquireDEMTiles downloads (cache-first) the 1° Skadi tiles covering the
// bounds through the existing consent-counted machinery and returns the cache
// file paths for gdalwarp.
func (s *Store) acquireDEMTiles(ctx context.Context, p *mapProvider, bounds [4]float64, emit demObserver) ([]string, error) {
	p.demCache = ""
	if s.path != ":memory:" {
		p.demCache = s.path + ".map-cache"
	}
	if bounds[1] < -56 || bounds[3] > 60 {
		return nil, errDEMNoData // honest coverage limitation; declared missing
	}
	west, east := int(math.Floor(bounds[0])), int(math.Ceil(bounds[2]))-1
	south, north := int(math.Floor(bounds[1])), int(math.Ceil(bounds[3]))-1
	if (east-west+1)*(north-south+1) > 9 {
		return nil, errors.New("area exceeds nine terrain source tiles — choose a smaller area")
	}
	paths := []string{}
	for lat := south; lat <= north; lat++ {
		for lon := west; lon <= east; lon++ {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			name := tileName(lat, lon)
			address := p.dem + "/" + name[:3] + "/" + name + ".gz"
			if _, err := p.cachedDEMTile(ctx, name, address, nil, emit); err != nil {
				return nil, err
			}
			if p.demCache == "" {
				return nil, errors.New("terrain cache unavailable")
			}
			paths = append(paths, filepath.Join(p.demCache, name))
		}
	}
	return paths, nil
}

// writeENVI writes one Float32/Byte raster as flat binary ENVI + header.
func writeENVI(path string, data []byte, bands, width, height int, datatype int, byteOrder int, interleave string, geo string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	header := fmt.Sprintf("ENVI\nsamples = %d\nlines = %d\nbands = %d\ndata type = %d\ninterleave = %s\nbyte order = %d\n%s",
		width, height, bands, datatype, interleave, byteOrder, geo)
	hdrName := path + ".hdr"
	if ext := filepath.Ext(path); ext != "" {
		hdrName = strings.TrimSuffix(path, ext) + ".hdr"
	}
	return os.WriteFile(hdrName, []byte(header), 0600)
}

// enviGeo extracts the map info / coordinate system lines gdalwarp wrote into
// an ENVI header, so a derived raster keeps exact georeferencing.
func enviGeo(hdrPath string) string {
	raw, e := os.ReadFile(hdrPath)
	if e != nil {
		return ""
	}
	var out strings.Builder
	for _, ln := range strings.Split(string(raw), "\n") {
		low := strings.ToLower(strings.TrimSpace(ln))
		if strings.HasPrefix(low, "map info") || strings.HasPrefix(low, "coordinate system") {
			out.WriteString(ln)
			out.WriteString("\n")
		}
	}
	return out.String()
}

// readENVIFloat32 reads a gdalwarp-produced ENVI Float32 raster.
func readENVIFloat32(path string) ([]float32, int, int, error) {
	raw, e := os.ReadFile(path)
	if e != nil {
		return nil, 0, 0, e
	}
	hdrPath := path + ".hdr"
	if ext := filepath.Ext(path); ext != "" {
		hdrPath = strings.TrimSuffix(path, ext) + ".hdr"
	}
	hdr, e := os.ReadFile(hdrPath)
	if e != nil {
		return nil, 0, 0, e
	}
	var samples, lines int
	fmt.Sscanf(string(hdr), "ENVI\nsamples = %d\nlines = %d", &samples, &lines)
	// robust field scan (header field order is GDAL's, not ours)
	samples, lines = 0, 0
	for _, ln := range strings.Split(string(hdr), "\n") {
		kv := strings.SplitN(ln, "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if k == "samples" {
			samples, _ = strconv.Atoi(v)
		}
		if k == "lines" {
			lines, _ = strconv.Atoi(v)
		}
	}
	if samples < 1 || lines < 1 || len(raw) < samples*lines*4 {
		return nil, 0, 0, errors.New("terrain raster unreadable")
	}
	vals := make([]float32, samples*lines)
	for i := range vals {
		vals[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return vals, samples, lines, nil
}

// encodeTerrarium converts Float32 heights into the Terrarium RGB encoding:
// v = h + 32768; R = floor(v/256), G = floor(v) mod 256, B = floor(frac(v)*256).
// Nodata/void becomes fully transparent black (alpha handled by PNG encode —
// terrarium tiles are RGB; voids are encoded as height 0 here because the
// display product degrades cosmetically at worst, and coverage edges are
// never fabricated: GDAL masks nodata as NaN which encodes to zero).
func encodeTerrarium(vals []float32) []byte {
	out := make([]byte, len(vals)*3)
	for i, h := range vals {
		// source voids (-32768) become zero elevation: cosmetic-only display
		// degradation at coverage edges, never fabricated terrain.
		if h <= -32000 || math.IsNaN(float64(h)) {
			h = 0
		}
		v := float64(h) + 32768
		if v < 0 || v > 65536 {
			v = 32768
		}
		fl := math.Floor(v)
		frac := v - fl
		out[i*3] = byte(math.Floor(v / 256))
		out[i*3+1] = byte(int64(fl) % 256)
		out[i*3+2] = byte(math.Floor(frac * 256))
	}
	return out
}

// terrariumProduct builds the display DEM product: gdalwarp mosaic to
// EPSG:3857, Go terrarium encode, gdal_translate MBTILES, gdaladdo overviews,
// admitted through the existing bounded MBTiles path.
func terrariumProduct(ctx context.Context, packDir, work string, hgtPaths []string, bounds [4]float64, emit func(string)) (*admittedProduct, error) {
	emit("preparing elevation surface")
	enviF32 := filepath.Join(work, "dem3857.bin")
	w, s, e, n := bounds[0]-0.01, bounds[1]-0.01, bounds[2]+0.01, bounds[3]+0.01
	te := mercatorTE(w, s, e, n)
	res := 2 * math.Pi * 6378137 / (256 * math.Pow(2, 12))
	args := []string{"-overwrite", "-t_srs", "EPSG:3857", "-te", te[0], te[1], te[2], te[3],
		"-tr", strconv.FormatFloat(res, 'f', -1, 64), strconv.FormatFloat(res, 'f', -1, 64),
		"-r", "bilinear", "-ot", "Float32", "-of", "ENVI", "-wo", "NUM_THREADS=2"}
	args = append(args, hgtPaths...)
	args = append(args, enviF32)
	if err := runPack(ctx, packDir, "gdalwarp", args...); err != nil {
		return nil, err
	}
	emit("encoding elevation tiles")
	vals, width, height, err := readENVIFloat32(enviF32)
	if err != nil {
		return nil, err
	}
	rgb := encodeTerrarium(vals)
	enviRGB := filepath.Join(work, "terrarium.bin")
	if err := writeENVI(enviRGB, rgb, 3, width, height, 1, 0, "bip", enviGeo(strings.TrimSuffix(enviF32, ".bin")+".hdr")); err != nil {
		return nil, err
	}
	mb := filepath.Join(work, "dem.mbtiles")
	_ = os.Remove(mb)
	emit("assembling elevation tiles")
	if err := runPack(ctx, packDir, "gdal_translate", "-of", "MBTILES", "-co", "TILE_FORMAT=PNG",
		"-co", "ZOOM_LEVEL_STRATEGY=UPPER", "-co", "RESAMPLING=NEAREST", "-co", "NAME=Skadi composite DEM terrarium",
		enviRGB, mb); err != nil {
		return nil, err
	}
	if err := runPack(ctx, packDir, "gdaladdo", "-r", "nearest", mb, "2", "4", "8", "16", "32", "64"); err != nil {
		return nil, err
	}
	return admitMBTiles(ctx, mb, productDEM)
}

// mercatorTE converts WGS84 bounds to an EPSG:3857 target extent, clamped to
// Web Mercator latitude range, as strings ordered xmin ymin xmax ymax.
func mercatorTE(w, s, e, n float64) [4]string {
	clamp := func(lat float64) float64 {
		return math.Max(-mapMercatorLimit, math.Min(mapMercatorLimit, lat))
	}
	x := func(lon float64) float64 { return lon * 20037508.34 / 180 }
	y := func(lat float64) float64 {
		lat = clamp(lat) * math.Pi / 180
		return math.Log(math.Tan(math.Pi/4+lat/2)) * 6378137
	}
	return [4]string{
		strconv.FormatFloat(x(w), 'f', -1, 64), strconv.FormatFloat(y(s), 'f', -1, 64),
		strconv.FormatFloat(x(e), 'f', -1, 64), strconv.FormatFloat(y(n), 'f', -1, 64),
	}
}

// ---- WorldCover landcover ----

var errWorldCoverNoData = errors.New("land cover data does not cover this area")

func worldCoverTileName(lat, lon int) string {
	ns, ew := "N", "E"
	la, lo := lat, lon
	if la < 0 {
		ns = "S"
		la = -la
	}
	if lo < 0 {
		ew = "W"
		lo = -lo
	}
	return fmt.Sprintf("%s%02d%s%03d", ns, la, ew, lo)
}

// worldCoverTiles returns the 3°×3° tile names covering the bounds. Tiles are
// aligned to multiples of 3 and named by their lower-left (south-west) corner.
func worldCoverTilesFor(bounds [4]float64) [][2]int {
	base := func(v float64) int {
		return int(math.Floor(v/3)) * 3
	}
	south, west := base(bounds[1]), base(bounds[0])
	north, east := base(bounds[3]), base(bounds[2])
	out := [][2]int{}
	for lat := south; lat <= north; lat += 3 {
		for lon := west; lon <= east; lon += 3 {
			out = append(out, [2]int{lat, lon})
		}
	}
	return out
}

// acquireWorldCover downloads (cache-first) the WorldCover tiles covering the
// bounds through the consent-counted transport. Missing coverage is honest:
// tiles outside the product extent simply fail and the product is declared
// missing rather than substituted.
func (s *Store) acquireWorldCover(ctx context.Context, p *mapProvider, bounds [4]float64, emit func(string)) ([]string, error) {
	cache := s.path + ".map-cache"
	if e := os.MkdirAll(filepath.Join(cache, "worldcover"), 0700); e != nil {
		return nil, e
	}
	if bounds[1] < -60 || bounds[3] > 85 {
		return nil, errWorldCoverNoData
	}
	tiles := worldCoverTilesFor(bounds)
	if len(tiles) > 9 {
		return nil, errors.New("area exceeds nine land cover source tiles")
	}
	paths := []string{}
	for _, t := range tiles {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		name := fmt.Sprintf("ESA_WorldCover_10m_2021_v200_%s_Map.tif", worldCoverTileName(t[0], t[1]))
		path := filepath.Join(cache, "worldcover", name)
		if st, e := os.Stat(path); e == nil && st.Size() > 1000 {
			paths = append(paths, path)
			continue
		}
		emit("downloading land cover data")
		address := "https://esa-worldcover.s3.eu-central-1.amazonaws.com/v200/2021/map/" + name
		dlCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		req, e := http.NewRequestWithContext(dlCtx, "GET", address, nil)
		if e != nil {
			cancel()
			return nil, e
		}
		req.Header.Set("User-Agent", "GNSS-Command/0.1 bounded land cover acquisition")
		client := *p.client
		client.Timeout = 10 * time.Minute
		resp, e := mapHTTPClient(dlCtx, &client).Do(req)
		if e != nil {
			cancel()
			return nil, e
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			cancel()
			if resp.StatusCode == 404 {
				return nil, errWorldCoverNoData
			}
			return nil, fmt.Errorf("land cover source HTTP %d", resp.StatusCode)
		}
		tmp := path + ".tmp"
		f, e := os.Create(tmp)
		if e != nil {
			resp.Body.Close()
			cancel()
			return nil, e
		}
		_, copyErr := io.Copy(f, io.LimitReader(resp.Body, 300<<20))
		closeErr := f.Close()
		resp.Body.Close()
		cancel()
		if copyErr != nil {
			_ = os.Remove(tmp)
			return nil, copyErr
		}
		if closeErr != nil {
			_ = os.Remove(tmp)
			return nil, closeErr
		}
		if e := os.Rename(tmp, path); e != nil {
			return nil, e
		}
		paths = append(paths, path)
	}
	return paths, nil
}

var worldCoverSoft = map[int][4]byte{
	10: {198, 227, 186, 255}, 20: {214, 233, 200, 255}, 30: {226, 238, 214, 255}, 40: {236, 234, 214, 255},
	50: {236, 233, 228, 255}, 60: {236, 232, 224, 255}, 70: {250, 250, 250, 255}, 80: {170, 218, 255, 255},
	90: {205, 230, 220, 255}, 95: {190, 226, 205, 255}, 100: {229, 235, 216, 255},
}

// landcoverProduct builds the soft land-cover underlay through gdaldem
// color-relief, gdalwarp mode resampling and the MBTILES PNG8 pyramid.
func landcoverProduct(ctx context.Context, packDir, work string, tifPaths []string, bounds [4]float64, emit func(string)) (*admittedProduct, error) {
	emit("preparing land cover")
	pal := filepath.Join(work, "soft.txt")
	var b strings.Builder
	b.WriteString("0 0 0 0 0\n")
	keys := make([]int, 0, len(worldCoverSoft))
	for k := range worldCoverSoft {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		c := worldCoverSoft[k]
		fmt.Fprintf(&b, "%d %d %d %d 255\n", k, c[0], c[1], c[2])
	}
	if e := os.WriteFile(pal, []byte(b.String()), 0600); e != nil {
		return nil, e
	}
	rgba := filepath.Join(work, "wc_rgba.tif")
	args := []string{"color-relief", "-alpha", "-nearest_color_entry"}
	args = append(args, tifPaths[0])
	if len(tifPaths) > 1 {
		// mosaic through gdalwarp first: build a merged input
		merged := filepath.Join(work, "wc_merged.tif")
		wargs := append([]string{"-overwrite"}, tifPaths...)
		wargs = append(wargs, merged)
		if e := runPack(ctx, packDir, "gdalwarp", wargs...); e != nil {
			return nil, e
		}
		args = append(args[:len(args)-1], merged)
	}
	args = append(args, pal, rgba)
	if e := runPack(ctx, packDir, "gdaldem", args...); e != nil {
		return nil, e
	}
	emit("encoding land cover tiles")
	wc3857 := filepath.Join(work, "wc3857.tif")
	res12 := 2 * math.Pi * 6378137 / (256 * math.Pow(2, 12))
	res13 := res12 / 2
	w, s, e2, n := bounds[0]-0.01, bounds[1]-0.01, bounds[2]+0.01, bounds[3]+0.01
	te := mercatorTE(w, s, e2, n)
	if err := runPack(ctx, packDir, "gdalwarp", "-overwrite", "-t_srs", "EPSG:3857",
		"-te", te[0], te[1], te[2], te[3],
		"-tr", strconv.FormatFloat(res13, 'f', -1, 64), strconv.FormatFloat(res13, 'f', -1, 64),
		"-r", "mode", rgba, wc3857); err != nil {
		return nil, err
	}
	mb := filepath.Join(work, "landcover.mbtiles")
	_ = os.Remove(mb)
	emit("assembling land cover tiles")
	if err := runPack(ctx, packDir, "gdal_translate", "-of", "MBTILES", "-co", "TILE_FORMAT=PNG8",
		"-co", "ZOOM_LEVEL_STRATEGY=LOWER", "-co", "NAME=WorldCover soft", wc3857, mb); err != nil {
		return nil, err
	}
	if err := runPack(ctx, packDir, "gdaladdo", "-r", "mode", mb, "2", "4", "8", "16", "32"); err != nil {
		return nil, err
	}
	return admitMBTiles(ctx, mb, productLandcover)
}

// ---- GTERR001 numeric elevation ----

// assembleElevationGrid stitches cached 1° HGT tiles into one 1-arcsecond grid
// covering the bounds plus a one-sample halo, using global integer sample
// indices exactly like the legacy mosaic. Bounded at the format cap.
func assembleElevationGrid(ctx context.Context, hgtPaths []string, bounds [4]float64, components map[string]bool, provenance *demProvenance) (terrainGrid, error) {
	var g terrainGrid
	w := max(-180*3600, int(math.Floor(bounds[0]*3600))-1)
	e := min(180*3600, int(math.Ceil(bounds[2]*3600))+1)
	s := max(-56*3600, int(math.Floor(bounds[1]*3600))-1)
	n := min(60*3600, int(math.Ceil(bounds[3]*3600))+1)
	if e-w+1 > 2048 || n-s+1 > 2048 {
		return g, errors.New("area exceeds the numeric elevation grid limit — choose a smaller radius")
	}
	g = terrainGrid{
		Bounds:  [4]float64{float64(w) / 3600, float64(s) / 3600, float64(e) / 3600, float64(n) / 3600},
		Columns: e - w + 1, Rows: n - s + 1, ArcSeconds: 1,
		Source: "Mapzen Terrain Tiles · AWS Open Data · Skadi composite", Datum: "EGM96",
		Components: components, Provenance: provenance,
	}
	g.Samples = make([]*float64, g.Rows*g.Columns)
	for _, path := range hgtPaths {
		if ctx.Err() != nil {
			return g, ctx.Err()
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return g, err
		}
		if len(raw) != demRawSize {
			return g, errors.New("cached terrain tile corrupt — remove the map cache and retry")
		}
		// tile origin from its filename: N42E001.hgt covers lat 42..43, lon 1..2
		base := filepath.Base(path)
		lat, lon, perr := hgtTileOrigin(base)
		if perr != nil {
			return g, perr
		}
		// copy the overlapping sample window; shared seams keep valid neighbours
		for gy := 0; gy < g.Rows; gy++ {
			sampleN := n - gy // integer arcsecond index of this row (from north)
			rowLat := float64(sampleN) / 3600
			if rowLat < float64(lat) || rowLat > float64(lat+1) {
				continue
			}
			// hgt row: row 0 is the north edge (lat+1)
			hgtRow := int(math.Round((float64(lat+1)*3600 - float64(sampleN))))
			if hgtRow < 0 || hgtRow > 3600 {
				continue
			}
			for gx := 0; gx < g.Columns; gx++ {
				sampleE := w + gx
				colLon := float64(sampleE) / 3600
				if colLon < float64(lon) || colLon > float64(lon+1) {
					continue
				}
				hgtCol := int(math.Round((float64(sampleE) - float64(lon)*3600)))
				if hgtCol < 0 || hgtCol > 3600 {
					continue
				}
				v := int16(binary.BigEndian.Uint16(raw[(hgtRow*3601+hgtCol)*2:]))
				if v != -32768 {
					f := float64(v)
					g.Samples[gy*g.Columns+gx] = &f
				}
			}
		}
	}
	hasSample := false
	for _, smp := range g.Samples {
		hasSample = hasSample || smp != nil
	}
	if !hasSample {
		return g, errDEMNoData
	}
	return g, g.validate()
}

func hgtTileOrigin(name string) (int, int, error) {
	name = strings.TrimSuffix(name, ".hgt")
	if len(name) != 7 {
		return 0, 0, errors.New("invalid terrain tile name")
	}
	lat, e1 := strconv.Atoi(name[1:3])
	lon, e2 := strconv.Atoi(name[4:7])
	if e1 != nil || e2 != nil {
		return 0, 0, errors.New("invalid terrain tile name")
	}
	if name[0] == 'S' {
		lat = -lat
	}
	if name[3] == 'W' {
		lon = -lon
	}
	return lat, lon, nil
}

// ---- orchestration ----

type prepMeasurements struct {
	StartedWall   time.Time
	DownloadBytes int64
	PeakNote      string
}

// enhancedProducts gathers the staged products into the enhanced descriptor
// and publishes atomically through one transaction — mirroring the Format 2
// admission ownership exactly, without round-tripping untrusted containers.
func (s *Store) publishPreparedMap(ctx context.Context, jobRowID, source, styleID string, products map[string]*admittedProduct, gterr []byte, missing []string, provenance map[string]string, attribution string, requested json.RawMessage) (savedMap, error) {
	d := enhancedMapDoc{
		Type: "GNSS-enhanced-map", Version: 2, Style: styleID,
		Products: map[string]enhancedProduct{}, Missing: missing,
		Provenance: provenance, Attribution: attribution, Requested: requested,
	}
	for name, ap := range products {
		enc := "png"
		if name == productVector {
			enc = "mvt-gzip"
		}
		d.Products[name] = enhancedProduct{
			Encoding: enc, CRS: "EPSG:3857", Minzoom: ap.minzoom, Maxzoom: ap.maxzoom,
			Bounds: ap.bounds, Tiles: len(ap.tiles), Bytes: ap.bytes, SHA: ap.setHash,
		}
	}
	if len(gterr) > 0 {
		d.Products[productGterr] = enhancedProduct{SHA: shaMap(gterr), Bytes: len(gterr)}
	}
	d.Revision = enhancedRevision(d.Products)
	doc := mustJSON(d)
	id := "prepared-" + shaMap(doc)[:32]
	m := savedMap{ID: id, Source: source, Created: s.Now().UTC().Format(wireTime), Bytes: len(doc)}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return m, e
	}
	defer tx.Rollback()
	var exists int
	if e = tx.QueryRow(`SELECT count(*) FROM offline_maps WHERE id=?`, id).Scan(&exists); e != nil {
		return m, e
	}
	if exists > 0 {
		return m, nil // identical prepared content deduplicates naturally
	}
	var count, total int
	if e = tx.QueryRow(`SELECT count(*),coalesce(sum(length(data)),0)+(SELECT coalesce(sum(coalesce(length(vector),0)+coalesce(length(terrain),0)),0) FROM offline_map_chunks)+(SELECT coalesce(sum(length(data)),0) FROM offline_map_tiles) FROM offline_maps`).Scan(&count, &total); e != nil {
		return m, e
	}
	var incoming int64 = int64(len(doc)) + int64(len(gterr))
	for _, ap := range products {
		incoming += int64(ap.bytes)
	}
	if count >= 64 || int64(total)+incoming > mapAssetBudget {
		return m, errors.New("map library capacity exceeded — delete unused maps and retry; existing maps are unchanged")
	}
	if _, e = tx.Exec(`DELETE FROM offline_map_transfers WHERE map_id=?`, jobRowID); e != nil {
		return m, e
	}
	if _, e = tx.Exec(`DELETE FROM offline_maps WHERE id=?`, jobRowID); e != nil {
		return m, e
	}
	if _, e = tx.Exec(`INSERT INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, id, m.Source, doc, m.Created); e != nil {
		return m, e
	}
	if len(gterr) > 0 {
		if _, e = tx.Exec(`INSERT INTO offline_terrain(map_id,data) VALUES(?,?)`, id, gterr); e != nil {
			return m, e
		}
	}
	for product, ap := range products {
		for _, t := range ap.tiles {
			if _, e = tx.Exec(`INSERT INTO offline_map_tiles(map_id,product,z,x,y,data,sha) VALUES(?,?,?,?,?,?,?)`, id, product, t.z, t.x, t.y, t.data, t.sha); e != nil {
				return m, e
			}
		}
	}
	e = tx.Commit()
	return m, e
}

// sweepPrepJobRows removes preparation in-progress rows orphaned by a crash or
// restart. Jobs are in-memory; their cache survives, so a repeat preparation
// of the same area reuses everything already downloaded.
func (s *Store) SweepPrepJobRows() {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(`SELECT id FROM offline_maps WHERE id LIKE 'prep-%'`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		_, _ = s.db.Exec(`DELETE FROM offline_map_tiles WHERE map_id=?`, id)
		_, _ = s.db.Exec(`DELETE FROM offline_map_transfers WHERE map_id=?`, id)
		_, _ = s.db.Exec(`DELETE FROM offline_maps WHERE id=?`, id)
	}
}

func (s *Store) cleanupPrepJobRow(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`DELETE FROM offline_map_tiles WHERE map_id=?`, id)
	_, _ = s.db.Exec(`DELETE FROM offline_map_transfers WHERE map_id=?`, id)
	_, _ = s.db.Exec(`DELETE FROM offline_maps WHERE id=?`, id)
}

// runPrepJob executes the complete preparation. Stages are idempotent through
// durable verified caches, so a consent pause or interrupted download resumes
// by simply continuing: cached bytes are never transferred again.
func (s *Store) runPrepJob(ctx context.Context, p *mapProvider, job *prepJob, c mapCircle, packDir string) {
	plan, err := planCircle(c)
	if err != nil {
		job.fail(err)
		return
	}
	if plan.Unsupported != "" {
		job.fail(errors.New(plan.Unsupported))
		return
	}
	work := s.path + ".prep-work"
	_ = os.MkdirAll(work, 0700)
	jobWork := filepath.Join(work, job.snapshot().ID)
	_ = os.RemoveAll(jobWork) // fresh staging; partial products are never reused blindly
	if e := os.MkdirAll(jobWork, 0700); e != nil {
		job.fail(e)
		return
	}
	defer os.RemoveAll(jobWork)
	defer func() {
		if job.snapshot().Stage != prepStageComplete {
			s.cleanupPrepJobRow(job.snapshot().ID)
		}
	}()
	emit := func(detail string) {
		transfer, _ := s.transferState(job.snapshot().ID)
		job.mu.Lock()
		job.state.Received = max(job.state.Received, transfer.Received)
		job.mu.Unlock()
		job.set(job.snapshot().Stage, detail)
	}

	// consent-aware execution: run the pipeline body, and while the only
	// failure is errMapConsent, wait for the operator's additional approval and
	// retry the whole body — every completed step is cache-verified and cheap.
	attempt := func() error {
		return s.prepPipeline(ctx, p, job, plan, packDir, jobWork, emit)
	}
	for {
		err := attempt()
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			job.mu.Lock()
			job.closeActiveLocked("failed")
			job.state.Stage = prepStageCancelled
			job.state.Error = "preparation cancelled — partial data was kept in the reusable cache, nothing published"
			job.state.Updated = time.Now().UTC().Format(wireTime)
			job.mu.Unlock()
			return
		}
		if !errors.Is(err, errMapConsent) {
			job.fail(err)
			return
		}
		// paused for additional transfer approval
		job.mu.Lock()
		job.state.Stage = prepStageConsent
		job.state.Error = ""
		job.mu.Unlock()
		job.set(prepStageConsent, "additional download approval needed — approve the displayed bytes to continue")
		waiting := true
		for waiting {
			select {
			case <-ctx.Done():
				job.mu.Lock()
				job.closeActiveLocked("failed")
				job.state.Stage = prepStageCancelled
				job.state.Error = "preparation cancelled — partial data was kept in the reusable cache, nothing published"
				job.mu.Unlock()
				return
			case <-time.After(1500 * time.Millisecond):
			}
			transfer, _ := s.transferState(job.snapshot().ID)
			if transfer.Required == 0 {
				waiting = false
			}
		}
		job.set(prepStageDownload, "continuing with approved download")
	}
}

// prepPipeline is the single-attempt pipeline body.
func (s *Store) prepPipeline(ctx context.Context, p *mapProvider, job *prepJob, plan mapPlan, packDir, work string, emit func(string)) error {
	// subprocess paths must stay valid even when the daemon was launched with
	// relative -db paths: pack commands resolve against absolute locations only
	if abs, e := filepath.Abs(work); e == nil {
		work = abs
	}
	if abs, e := filepath.Abs(packDir); e == nil {
		packDir = abs
	}
	id := job.snapshot().ID
	// budget machinery: all downloads count against this job's consent ledger
	budget := &mapBudget{s: s, id: id, emit: func(ev DEMProgress) {
		if ev.Bytes > 0 {
			job.mu.Lock()
			job.state.Received = max(job.state.Received, ev.Bytes)
			job.mu.Unlock()
		}
	}}
	_ = budget
	ctx = context.WithValue(ctx, mapBudgetKey{}, budget)

	// 1. OSM acquisition (cache-first)
	job.mu.Lock()
	job.state.Products = map[string]prepProduct{}
	for _, k := range prepParts {
		job.state.Products[k] = prepProduct{State: "waiting"}
	}
	job.mu.Unlock()
	job.set(prepStageDownload, "locating geographical data for your area")
	job.part("map_data")
	pbfPath, pbfEntry, err := s.acquireRegionalPBF(ctx, p, job, plan.Bounds)
	if err != nil {
		return err
	}

	// 2. vector pipeline
	job.part("features")
	job.set(prepStageFeatures, "reading geographical features")
	if err := osmiumToGeoJSONSeq(ctx, packDir, pbfPath, plan.Bounds, work, func(d string) { job.set(prepStageFeatures, d) }); err != nil {
		return err
	}
	job.set(prepStageFeatures, "classifying map features")
	bands, err := classifyBands(ctx, work)
	if err != nil {
		return err
	}
	mvtDir, err := tileVector(ctx, packDir, work, bands, func(d string) { job.set(prepStageFeatures, d) })
	if err != nil {
		return err
	}
	job.set(prepStageQuality, "validating map tiles")
	vector, err := ingestVectorDir(mvtDir)
	if err != nil {
		return err
	}

	// 3. terrain products (display hillshade + numeric elevation)
	products := map[string]*admittedProduct{productVector: vector}
	missing := []string{}
	var gterr []byte
	job.part("terrain")
	job.set(prepStageTerrain, "acquiring elevation data")
	hgtPaths, err := s.acquireDEMTiles(ctx, p, plan.Bounds, func(ev DEMProgress) {
		// the job ledger is the single byte authority for every part
		if t, e := s.transferState(id); e == nil {
			job.mu.Lock()
			job.state.Received = max(job.state.Received, t.Received)
			job.mu.Unlock()
		}
	})
	if err != nil {
		if errors.Is(err, errDEMNoData) {
			job.partAbsent("terrain")
			missing = append(missing, productDEM, productGterr)
		} else {
			return err
		}
	} else {
		dem, derr := terrariumProduct(ctx, packDir, work, hgtPaths, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
		if derr != nil {
			return derr // processing failure of acquired data is a job failure
		}
		products[productDEM] = dem
		job.set(prepStageTerrain, "encoding numeric elevation")
		prov := &demProvenance{Provider: "AWS Open Data Terrain Tiles / Mapzen Skadi", Acquired: time.Now().UTC().Format(time.RFC3339), Attribution: demAttribution, Terms: "https://github.com/tilezen/joerd/blob/master/docs/attribution.md"}
		grid, gerr := assembleElevationGrid(ctx, hgtPaths, plan.Bounds, map[string]bool{"hillshade": true, "elevation": true}, prov)
		if gerr == nil {
			gterr, gerr = encodeTerrain(grid)
		}
		if gerr != nil {
			missing = append(missing, productGterr)
		}
	}

	// 4. land cover (honestly optional)
	job.part("landcover")
	job.set(prepStageTerrain, "acquiring land cover data")
	wcPaths, wcErr := s.acquireWorldCover(ctx, p, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
	if wcErr != nil {
		if errors.Is(wcErr, errWorldCoverNoData) {
			job.partAbsent("landcover")
			missing = append(missing, productLandcover)
		} else {
			return wcErr
		}
	} else {
		lc, lerr := landcoverProduct(ctx, packDir, work, wcPaths, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
		if lerr != nil {
			return lerr
		}
		products[productLandcover] = lc
	}

	// 5. validation + atomic publication
	job.part("quality")
	job.set(prepStageQuality, "checking map quality")
	if len(vector.tiles) == 0 {
		return errors.New("no map tiles produced — nothing published")
	}
	sort.Strings(missing)
	provenance := map[string]string{
		"osm":        pbfEntry.URL + " · acquired " + pbfEntry.Acquired,
		"osm_sha256": pbfEntry.SHA256,
		"pack":       filepath.Base(packDir),
	}
	if len(hgtPaths) > 0 {
		provenance["dem"] = "Mapzen Terrain Tiles (Skadi composite) · EGM96"
	}
	if len(wcPaths) > 0 {
		provenance["landcover"] = "ESA WorldCover 2021 v200 10m"
	}
	attribution := "© OpenStreetMap contributors · ODbL"
	if len(hgtPaths) > 0 {
		attribution += "; DEM: " + demAttribution
	}
	if len(wcPaths) > 0 {
		attribution += "; Land cover: ESA WorldCover 2021 © ESA and the WorldCover consortium, CC BY 4.0"
	}
	c := plan.Request
	source := fmt.Sprintf("Enhanced OSM %.7f, %.7f · %g m radius", c.Lat, c.Lon, c.Radius)
	requested, _ := json.Marshal(c)
	m, err := s.publishPreparedMap(ctx, id, source, enhancedStyleV1, products, gterr, missing, provenance, attribution, requested)
	if err != nil {
		return err
	}
	job.mu.Lock()
	job.closeActiveLocked("done")
	job.state.Stage = prepStageComplete
	job.state.MapID = m.ID
	job.state.Missing = missing
	job.state.Error = ""
	job.state.Updated = time.Now().UTC().Format(wireTime)
	job.mu.Unlock()
	return nil
}

// ---- HTTP surface ----

// areaOfRegion approximates a catalog footprint's rectangular span, used only
// to prefer the smallest covering extract (Luxembourg before Europe).
func areaOfRegion(f regionFeature) float64 {
	var g struct {
		Coordinates any `json:"coordinates"`
	}
	_ = json.Unmarshal(f.Geometry, &g)
	w, s, e, n := 180.0, 90.0, -180.0, -90.0
	var walk func(any)
	walk = func(v any) {
		a, ok := v.([]any)
		if !ok {
			return
		}
		if len(a) >= 2 {
			if x, ok := a[0].(float64); ok {
				if y, ok := a[1].(float64); ok {
					w = min(w, x)
					s = min(s, y)
					e = max(e, x)
					n = max(n, y)
				}
				return
			}
		}
		for _, x := range a {
			walk(x)
		}
	}
	walk(g.Coordinates)
	return (e - w) * (n - s)
}

// prepEstimate computes honest download/storage expectations before consent.
// The regional source size comes from a bounded HEAD probe against the exact
// publisher object; terrain and land cover are counted per source tile with
// conservative observed averages. Everything is an "about" number — the
// approval mechanism handles overrun exactly as the design specifies.
func (s *Store) prepEstimate(ctx context.Context, p *mapProvider, c mapCircle) (map[string]any, error) {
	plan, err := planCircle(c)
	if err != nil {
		return nil, err
	}
	if plan.Unsupported != "" {
		return nil, errors.New(plan.Unsupported)
	}
	if plan.Confirmation {
		// large areas stay supported but demand explicit consent — same rule as legacy
	}
	out := map[string]any{
		"area_m2": plan.AreaM2,
		"bounds":  plan.Bounds,
	}
	// region discovery without downloading
	catalog := p.catalog
	if catalog == "" {
		catalog = "https://download.geofabrik.de/index-v1.json"
	}
	cache := s.path + ".map-cache"
	data, cerr := loadRegionCatalog(ctx, p, cache, catalog)
	if cerr != nil {
		return nil, cerr
	}
	var root struct {
		Features []regionFeature `json:"features"`
	}
	if e := json.Unmarshal(data, &root); e != nil {
		return nil, e
	}
	candidates := []regionFeature{}
	for _, f := range root.Features {
		if footprintCovers(f.Geometry, plan.Bounds) && f.Properties.URLs["pbf"] != "" {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		return nil, errors.New("no regional OpenStreetMap source covers this area completely — try a smaller radius or move away from region boundaries")
	}
	sort.Slice(candidates, func(i, j int) bool { return areaOfRegion(candidates[i]) < areaOfRegion(candidates[j]) })
	candidate := candidates[0]
	address := candidate.Properties.URLs["pbf"]
	u, _ := url.Parse(address)
	id := strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".osm.pbf")
	id = strings.ReplaceAll(id, "/", "-")
	cached := false
	var cacheBytes int64
	if st, e := os.Stat(filepath.Join(cache, "pbf", id+".osm.pbf")); e == nil {
		cached = true
		cacheBytes = st.Size()
	}
	partialRegion := partialBytes(filepath.Join(cache, "pbf", id+".osm.pbf.partial"))
	// HEAD probe for the exact object size (skipped when the verified cache exists)
	var regionBytes int64
	if cached {
		regionBytes = 0
	} else {
		headCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		req, e := http.NewRequestWithContext(headCtx, "HEAD", address, nil)
		if e == nil {
			req.Header.Set("User-Agent", "GNSS-Command/0.1 bounded regional preparation")
			client := *p.client
			client.Timeout = 20 * time.Second
			if resp, de := client.Do(req); de == nil {
				resp.Body.Close()
				if resp.StatusCode == 200 && resp.ContentLength > 0 {
					regionBytes = resp.ContentLength
				}
			}
		}
	}
	// terrain/landcover tile counts
	west, east := int(math.Floor(plan.Bounds[0])), int(math.Ceil(plan.Bounds[2]))-1
	south, north := int(math.Floor(plan.Bounds[1])), int(math.Ceil(plan.Bounds[3]))-1
	demTiles := (east - west + 1) * (north - south + 1)
	if plan.Bounds[1] < -56 || plan.Bounds[3] > 60 {
		demTiles = 0
	}
	demCached := 0
	for lat := south; lat <= north; lat++ {
		for lon := west; lon <= east; lon++ {
			if st, e := os.Stat(filepath.Join(cache, tileName(lat, lon))); e == nil && st.Size() == demRawSize {
				demCached++
			}
		}
	}
	wcTiles := len(worldCoverTilesFor(plan.Bounds))
	wcCached := 0
	for _, t := range worldCoverTilesFor(plan.Bounds) {
		name := fmt.Sprintf("ESA_WorldCover_10m_2021_v200_%s_Map.tif", worldCoverTileName(t[0], t[1]))
		if st, e := os.Stat(filepath.Join(cache, "worldcover", name)); e == nil && st.Size() > 1000 {
			wcCached++
		}
	}
	const demTileAvg = 12 << 20       // observed compressed Skadi gzip average, conservative
	const wcTileAvg = 120 << 20       // observed WorldCover tile average, conservative
	const maxRegionBytes = 1500 << 20 // beyond this the extract is continent-scale and absurd for a local map
	if !cached && regionBytes > maxRegionBytes {
		return nil, errors.New("only a continent-scale source covers this area, which is unreasonable for a local map — choose an area away from region boundaries")
	}
	regionRemaining := max(regionBytes-partialRegion, 0)
	download := regionRemaining + int64(demTiles-demCached)*demTileAvg + int64(wcTiles-wcCached)*wcTileAvg
	// storage: compressed source retained in cache plus finished map products;
	// the products scale with density — conservative fixed class estimates
	storage := cacheBytes + regionBytes + int64(demTiles)*demRawSize + 240<<20
	if !cached {
		storage += 0 // source bytes counted once above
	}
	out["region"] = candidate.Properties.Name
	out["region_cached"] = cached
	out["estimated_download_bytes"] = download
	out["estimated_storage_bytes"] = storage
	out["dem_tiles"] = demTiles
	out["dem_cached"] = demCached
	out["landcover_tiles"] = wcTiles
	out["landcover_cached"] = wcCached
	out["estimate_note"] = "estimates are approximate — actual download depends on geographical density"
	// per-product figures for the single approval and the unified progress (#111)
	out["region_bytes"] = regionBytes
	out["region_partial_bytes"] = partialRegion
	out["region_download_bytes"] = regionRemaining
	out["dem_download_bytes"] = int64(demTiles-demCached) * demTileAvg
	out["landcover_download_bytes"] = int64(wcTiles-wcCached) * wcTileAvg
	out["transfer_limit_bytes"] = mapTransferLimit
	// one approval covers the one-time preparation tools too
	tools := int64(0)
	if s.activePrepPack() == nil {
		if rel, ok := prepPackReleases[prepPackTarget()]; ok {
			tools = rel.Bytes
			if st, e := os.Stat(filepath.Join(s.prepPackRoot(), "download", prepPackTarget()+".partial")); e == nil && st.Size() <= rel.Bytes {
				tools -= st.Size()
			}
			out["tools_version"] = rel.Version
		}
		out["tools_required"] = true
	}
	out["tools_download_bytes"] = tools
	out["estimated_download_bytes"] = download + tools
	if free, e := mapDiskFree(s.path); e == nil {
		out["free_disk_bytes"] = free
	}
	return out, nil
}

// errEnhancedMapDisabled is returned by every enhanced-only acquisition or
// admission control when Command runs in its default (legacy) map mode (#111).
// Stored enhanced maps and recordings are never modified; read-only status,
// export and deletion remain available.
var errEnhancedMapDisabled = errors.New("the enhanced offline map workflow is available only when Command is launched with -enhanced-map; nothing was changed")

// enhancedOnly rejects an enhanced-only control in default mode. It reports
// whether the request was answered.
func (s *Store) enhancedOnly(w http.ResponseWriter) bool {
	if s.enhancedMapEnabled() {
		return false
	}
	failure(w, 403, "enhanced_map_disabled", errEnhancedMapDisabled)
	return true
}

// mapPrepareHTTP wires the preparation endpoints. One job at a time process-wide,
// serialized with legacy terrain preparation through the existing mutex.
func (s *Store) mapPrepareHTTP(w http.ResponseWriter, r *http.Request, p *mapProvider) bool {
	switch r.URL.Path {
	case "/local/map-prepare-estimate":
		if s.enhancedOnly(w) {
			return true
		}
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		var in mapCircle
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); e != nil {
			failure(w, 400, "invalid_request", errors.New("expected centre and radius"))
			return true
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		est, err := s.prepEstimate(ctx, p, in)
		if err != nil {
			failure(w, 422, "estimate_unavailable", err)
			return true
		}
		respond(w, 200, est)
		return true
	case "/local/map-prepare":
		if s.enhancedOnly(w) {
			return true
		}
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		var in struct {
			Lat           float64 `json:"lat"`
			Lon           float64 `json:"lon"`
			RadiusM       float64 `json:"radius_m"`
			ApprovedBytes int64   `json:"approved_bytes"`
		}
		if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); e != nil {
			failure(w, 400, "invalid_request", errors.New("expected centre, radius and approved bytes"))
			return true
		}
		pack := s.activePrepPack()
		if pack == nil {
			failure(w, 422, "pack_required", errors.New("preparation tools are not installed — set them up first"))
			return true
		}
		packBin := filepath.Join(s.prepPackRoot(), pack.Dir, "bin")
		for _, tool := range []string{"osmium", "ogr2ogr", "gdalwarp", "gdal_translate", "gdaladdo", "gdaldem", "gnss-mvt-repair"} {
			if _, e := os.Stat(filepath.Join(packBin, tool)); e != nil {
				failure(w, 422, "pack_outdated", errors.New("installed preparation tools are incomplete for automated preparation — update them with Set up preparation tools"))
				return true
			}
		}
		if !terrainPreparation.TryLock() {
			failure(w, 409, "map_busy", errors.New("another map preparation is active"))
			return true
		}
		c := mapCircle{Lat: in.Lat, Lon: in.Lon, Radius: in.RadiusM}
		if _, err := planCircle(c); err != nil {
			terrainPreparation.Unlock()
			failure(w, 400, "invalid_request", err)
			return true
		}
		if in.ApprovedBytes < 0 || in.ApprovedBytes > mapTransferLimit {
			terrainPreparation.Unlock()
			failure(w, 400, "invalid_request", errors.New("approved bytes outside supported limit"))
			return true
		}
		canonical := c
		canonical.Lon = wrapLongitude(c.Lon)
		identity, _ := json.Marshal(canonical)
		h := sha256.Sum256(identity)
		jobID := "prep-" + hex.EncodeToString(h[:16])
		// consent ledger: the operator's initial approval rides on the action.
		// Written directly because no offline_maps row exists for the job yet —
		// the ledger is a child table keyed by job id alone.
		initial := mustJSON(mapTransfer{Allowance: in.ApprovedBytes})
		marker := mustJSON(map[string]any{"type": "GNSS-preparation-job", "lat": c.Lat, "lon": c.Lon, "radius_m": c.Radius, "note": "preparation in progress — not a usable map"})
		s.mu.Lock()
		_, err := s.db.Exec(`INSERT OR IGNORE INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, jobID, "Preparation in progress", marker, s.Now().UTC().Format(wireTime))
		if err == nil {
			_, err = s.db.Exec(`INSERT INTO offline_map_transfers(map_id,data) VALUES(?,?) ON CONFLICT(map_id) DO UPDATE SET data=excluded.data`, jobID, string(initial))
		}
		s.mu.Unlock()
		if err != nil {
			terrainPreparation.Unlock()
			failure(w, 500, "ledger_failed", err)
			return true
		}
		job := &prepJob{state: prepJobState{
			ID: jobID, Stage: prepStageDownload, Detail: "starting preparation",
			Started: time.Now().UTC().Format(wireTime), Updated: time.Now().UTC().Format(wireTime),
			Circle: [2]float64{c.Lon, c.Lat}, RadiusM: c.Radius, Recoverable: true,
		}}
		ctx, cancel := context.WithCancel(context.Background())
		job.cancel = cancel
		job.running = true
		prepJobs.Lock()
		prepJobs.job = job
		prepJobs.Unlock()
		go func() {
			defer terrainPreparation.Unlock()
			defer func() { job.running = false }()
			s.runPrepJob(ctx, p, job, c, filepath.Join(s.prepPackRoot(), pack.Dir))
		}()
		respond(w, 200, map[string]any{"started": true, "job": jobID})
		return true
	case "/local/map-prepare-status":
		if r.Method != "GET" {
			failure(w, 405, "method_not_allowed", errors.New("use GET"))
			return true
		}
		job := currentPrepJob()
		if job == nil {
			respond(w, 200, map[string]any{"state": "none"})
			return true
		}
		st := job.snapshot()
		transfer, _ := s.transferState(st.ID)
		respond(w, 200, map[string]any{
			"state": st, "transfer": transfer,
		})
		return true
	case "/local/map-prepare-cancel":
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		job := currentPrepJob()
		if job == nil {
			respond(w, 200, map[string]any{"cancelled": false, "note": "no preparation active"})
			return true
		}
		if job.cancel != nil {
			job.cancel()
		}
		respond(w, 200, map[string]any{"cancelled": true})
		return true
	}
	return false
}
