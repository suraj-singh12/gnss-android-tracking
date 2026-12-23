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
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	pb "github.com/qedus/osmpbf/OSMPBF"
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
)

type prepJobState struct {
	ID          string `json:"id"`
	Mode        string `json:"mode,omitempty"`
	Stage       string `json:"stage"`
	Detail      string `json:"detail,omitempty"`
	Error       string `json:"error,omitempty"`
	Consent     bool   `json:"awaiting_consent,omitempty"`
	Cancelled   bool   `json:"cancelled,omitempty"`
	MapID       string `json:"map_id,omitempty"`
	UsableMapID string `json:"usable_map_id,omitempty"`
	BasicMapID  string `json:"basic_map_id,omitempty"`
	basicProgress
	BasicPreviewError    string            `json:"basic_preview_error,omitempty"`
	VectorReady          bool              `json:"vector_ready,omitempty"`
	EnhancedReady        bool              `json:"enhanced_ready,omitempty"`
	Missing              []string          `json:"missing,omitempty"`
	FailedParts          []string          `json:"failed_parts,omitempty"`
	PartErrors           map[string]string `json:"part_errors,omitempty"`
	Diagnostic           *prepDiagnostic   `json:"diagnostic,omitempty"`
	DeterministicFailure bool              `json:"deterministic_failure,omitempty"`
	FailedSourceSHA      string            `json:"failed_source_sha,omitempty"`
	PausedOnRestart      bool              `json:"paused_on_restart,omitempty"`
	Started              string            `json:"started"`
	Updated              string            `json:"updated"`
	Received             int64             `json:"received_bytes"`
	Circle               [2]float64        `json:"centre"`
	RadiusM              float64           `json:"radius_m"`
	Recoverable          bool              `json:"recoverable,omitempty"`
	// Products is the per-part progress for the unified progress bar (#111):
	// network bytes received for each download part in this attempt, and the
	// state of every part. A part completed with zero network bytes was served
	// from the verified local cache.
	Products map[string]prepProduct `json:"products,omitempty"`
}

type prepProduct struct {
	State    string `json:"state"` // waiting, active, done, absent
	Received int64  `json:"received_bytes"`
	Retained int64  `json:"retained_bytes,omitempty"` // incomplete and still subject to validation
	base     int64
}

// prepParts lists the job's parts; downloads first, then processing steps.
var prepParts = []string{"map_data", "terrain", "landcover", "features", "quality"}

type prepJob struct {
	basic  *basicVectorWork // private to the preparation worker, rebuilt on Retry
	mu     sync.Mutex
	state  prepJobState
	cancel context.CancelFunc
	owner  *Store
	done   chan struct{}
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
	if j.state.PartErrors != nil {
		st.PartErrors = map[string]string{}
		for k, v := range j.state.PartErrors {
			st.PartErrors[k] = v
		}
	}
	if j.state.FailedParts != nil {
		st.FailedParts = append([]string(nil), j.state.FailedParts...)
	}
	if j.state.Missing != nil {
		st.Missing = append([]string(nil), j.state.Missing...)
	}
	if j.state.Diagnostic != nil {
		d := *j.state.Diagnostic
		if d.Attempts != nil {
			d.Attempts = append([]prepDiagnosticAttempt(nil), d.Attempts...)
		}
		st.Diagnostic = &d
	}
	return st
}

func (j *prepJob) persist() {
	if j.owner != nil {
		st := j.snapshot()
		if st.ID != "" {
			j.owner.saveMapJobRecord(st.ID, "enhanced", st)
		}
	}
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

// repeatsDeterministicFailure reports whether Retry would repeat a failure
// already proven deterministic for this exact source, pack and processing route.
func (st prepJobState) repeatsDeterministicFailure(sourceSHA, pack string) bool {
	return st.DeterministicFailure && st.FailedSourceSHA != "" && st.FailedSourceSHA == sourceSHA && st.Diagnostic != nil && st.Diagnostic.Route == prepRoute && st.Diagnostic.PackVersion == pack
}

func (j *prepJob) fail(err error) {
	j.mu.Lock()
	j.closeActiveLocked("failed")
	j.state.Error = err.Error()
	j.state.Stage = prepStageFailed
	j.state.Updated = time.Now().UTC().Format(wireTime)
	var extErr *prepExtractionError
	if errors.As(err, &extErr) {
		d := extErr.Diagnostic
		d.Route = prepRoute
		j.state.Diagnostic = &d
		j.state.DeterministicFailure = d.Deterministic
		if d.SourceSHA256 != "" {
			j.state.FailedSourceSHA = d.SourceSHA256
		}
	} else {
		var toolErr *prepToolError
		if errors.As(err, &toolErr) {
			j.state.Diagnostic = &prepDiagnostic{
				Stage:         j.state.Stage,
				Tool:          toolErr.Tool,
				ExitCode:      toolErr.ExitCode,
				Reason:        toolErr.Reason,
				ElapsedMS:     toolErr.ElapsedMS,
				DiskFreeBytes: toolErr.DiskFree,
				Stderr:        toolErr.Stderr,
			}
		}
	}
	j.mu.Unlock()
	j.persist()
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

func (s *Store) stopPreparation() {
	prepJobs.Lock()
	job := prepJobs.job
	if job == nil || job.owner != s {
		prepJobs.Unlock()
		return
	}
	job.cancel()
	prepJobs.Unlock()
	<-job.done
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
		"GDAL_HTTP_MULTIRANGE=SERIAL",
		"GDAL_HTTP_MAX_RETRY=0",
		"GDAL_CACHEMAX=64",
		"GDAL_NUM_THREADS=2",
		"OGR_SQLITE_CACHE=32",
		"OSMIUM_POOL_THREADS=2",
		"OMP_NUM_THREADS=2",
		"HOME=" + os.TempDir(),
		"GDAL_PAM_ENABLED=NO",
	}
}

// runPack executes one pack binary with bounded time, capturing output for
// honest error reporting. No shell, no user input beyond fixed arguments.
func runPack(ctx context.Context, packDir, binary string, args ...string) error {
	_, err := runPreparationTool(ctx, packDir, binary, false, args...)
	return err
}

func runPackOutput(ctx context.Context, packDir, binary string, args ...string) ([]byte, error) {
	return runPreparationTool(ctx, packDir, binary, true, args...)
}

// ---- OSM regional PBF file cache ----

type pbfCacheEntry struct {
	URL      string `json:"url"`
	Name     string `json:"name"`
	SHA256   string `json:"sha256"`
	Bytes    int64  `json:"bytes"`
	Acquired string `json:"acquired"`
	ETag     string `json:"etag,omitempty"`
	Checked  string `json:"revalidated,omitempty"`
	Snapshot bool   `json:"snapshot_file,omitempty"`
}

// acquireRegionalPBF returns the path of a verified cached regional PBF covering
// the bounds, downloading it through the consent-counted transport when missing.
// Discovery reuses the existing catalog/footprint/publisher validation exactly;
// loadRegionCatalog resolves the regional source index fresh-first, falling
// back to a hash-verified stale copy when the network is unreachable. The
// fallback is safe because every artifact the catalog names is independently
// content-verified before use. Only genuinely fresh bytes renew the cache, so
// a fallback never resets its age or pins outdated coverage after reconnection.
type preparationCatalog struct {
	URL     string    `json:"url"`
	Checked time.Time `json:"revalidated"`
	SHA256  string    `json:"sha256"`
	Data    []byte    `json:"data"`
}

func loadRegionCatalog(ctx context.Context, p *mapProvider, cache, catalog string) ([]byte, error) {
	index := filepath.Join(cache, "regions.json")
	verified := filepath.Join(cache, "regions.verified.json")
	var stale []byte
	if st, err := os.Lstat(verified); err == nil && st.Mode().IsRegular() && st.Size() <= mapLimit*4/3+4096 {
		if raw, err := os.ReadFile(verified); err == nil {
			var record preparationCatalog
			if json.Unmarshal(raw, &record) == nil && record.URL == catalog && record.SHA256 == shaMap(record.Data) {
				stale = record.Data
				if age := time.Since(record.Checked); age >= 0 && age < preparationRegionFreshness {
					return stale, nil
				}
			}
		}
	}
	if stale == nil {
		if st, err := os.Lstat(index); err == nil && st.Mode().IsRegular() && st.Size() <= mapLimit {
			if data, err := os.ReadFile(index); err == nil {
				if hash, err := readPreparationCacheRecord(index + ".sha256"); err == nil && string(hash) == shaMap(data)+"\n"+catalog {
					stale = data
					if age := time.Since(st.ModTime()); age >= 0 && age < preparationRegionFreshness {
						return stale, nil
					}
				}
			}
		}
	}
	data, err := p.request(ctx, "GET", catalog, "")
	var check struct {
		Features []regionFeature `json:"features"`
	}
	if err != nil || json.Unmarshal(data, &check) != nil || len(check.Features) == 0 {
		if stale != nil {
			return stale, nil
		}
		return nil, errors.New("regional source catalog unavailable or invalid — check network connection")
	}
	if ownedPreparationDir(cache) == nil {
		record := preparationCatalog{catalog, time.Now().UTC(), shaMap(data), data}
		_ = writePreparationCacheFile(cache, verified, mustJSON(record))
	}
	return data, nil
}

func hashFile(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	h := sha256.New()
	if _, e := io.Copy(h, f); e != nil {
		return "", e
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ---- pipeline stages ----

type prepExtractionError struct {
	Message    string
	Diagnostic prepDiagnostic
	Err        error
}

func (e *prepExtractionError) Error() string { return e.Message }
func (e *prepExtractionError) Unwrap() error { return e.Err }

func toolErrAttempt(strategy string, err error) prepDiagnosticAttempt {
	a := prepDiagnosticAttempt{Tool: "osmium", Strategy: strategy, ExitCode: -1, Reason: "exit_error", Error: err.Error()}
	var te *prepToolError
	if errors.As(err, &te) {
		a.Tool = te.Tool
		a.ExitCode = te.ExitCode
		a.Reason = te.Reason
		a.ElapsedMS = te.ElapsedMS
		a.Stderr = te.Stderr
	}
	return a
}

// quarantineRegionalCache removes ONLY the verified cache pointer for a single
// corrupt regional PBF while preserving the evidence file and leaving all
// healthy cached regions untouched.
func quarantineRegionalCache(r preparedRegion) bool {
	meta := r.file + ".json"
	if _, err := os.Lstat(meta); err != nil {
		return false
	}
	_ = os.Rename(meta, r.file+".quarantined.json")
	return true
}

// osmiumToGeoJSONSeq crops, filters and exports the regional PBF through the
// pack osmium. It preserves actual native diagnostics, attempts the bounded
// complete_ways fallback when smart extraction fails on non-disk/non-cancel
// causes, and validates source integrity before blaming the regional extract.
func osmiumToGeoJSONSeq(ctx context.Context, packDir, pbfPath string, bounds [4]float64, work string, emit func(string)) error {
	crop := filepath.Join(work, "crop.osm.pbf")
	envelope := regionalEnvelope(bounds)
	bbox := fmt.Sprintf("%g,%g,%g,%g", envelope[0], envelope[1], envelope[2], envelope[3])
	emit("cropping regional data to your area")
	// The streaming crop is the normal route: its memory follows the requested
	// area. The native extract below remains as the fallback for an archive
	// the streaming crop cannot read, and keeps its full diagnostics.
	started := time.Now()
	opl, compact := filepath.Join(work, "crop.opl"), filepath.Join(work, "crop-compact.opl")
	clipErr := clipRegionalPBF(ctx, pbfPath, envelope, opl, maxRegionalOPL)
	if clipErr == nil {
		if clipErr = renumberOPL(ctx, opl, compact); clipErr == nil {
			clipErr = runPack(ctx, packDir, "osmium", "cat", "--overwrite", "-o", crop, compact)
		}
	}
	_, _ = os.Remove(opl), os.Remove(compact)
	if clipErr == nil {
		return exportPreparationFeatures(ctx, packDir, crop, work, false, emit)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(clipErr, errClipBudget) || errors.Is(clipErr, errRegionalOPLBudget) {
		diag := prepDiagnostic{Stage: prepStageFeatures, Tool: "command-crop", Strategy: "streaming", ExitCode: -1, Reason: "area_budget", ElapsedMS: time.Since(started).Milliseconds(), PackVersion: filepath.Base(packDir), Stderr: clipErr.Error()}
		return &prepExtractionError{Message: "this area holds more geographical detail than one map supports — choose a smaller radius", Diagnostic: diag, Err: clipErr}
	}
	e := runPack(ctx, packDir, "osmium", "extract", "-b", bbox, "-s", "smart", "--overwrite", "-o", crop, pbfPath)
	if e != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(e, context.Canceled) {
			return ctx.Err()
		}
		first := toolErrAttempt("smart", e)
		attempts := []prepDiagnosticAttempt{first}
		lastErr := e
		lastAttempt := first
		if first.Reason != "disk_space" && first.Reason != "cancelled" {
			emit("retrying area crop with lower-memory strategy")
			e2 := runPack(ctx, packDir, "osmium", "extract", "-b", bbox, "-s", "complete_ways", "--overwrite", "-o", crop, pbfPath)
			if e2 == nil {
				return exportPreparationFeatures(ctx, packDir, crop, work, false, emit)
			}
			if errors.Is(ctx.Err(), context.Canceled) || errors.Is(e2, context.Canceled) {
				return ctx.Err()
			}
			second := toolErrAttempt("complete_ways", e2)
			attempts = append(attempts, second)
			lastErr = e2
			lastAttempt = second
		}
		// Distinguish actual source corruption from memory/timeout/disk/tool defects.
		sourceCorrupt := false
		if _, herr := pbfHeader(pbfPath); herr != nil {
			sourceCorrupt = true
		} else if serr := scanPBF(ctx, pbfPath, func(*pb.PrimitiveBlock) error { return nil }); serr != nil && ctx.Err() == nil {
			sourceCorrupt = true
		}
		var diskFree uint64
		var te *prepToolError
		if errors.As(lastErr, &te) {
			diskFree = te.DiskFree
		}
		diag := prepDiagnostic{
			Stage:         prepStageFeatures,
			Tool:          lastAttempt.Tool,
			Strategy:      lastAttempt.Strategy,
			ExitCode:      lastAttempt.ExitCode,
			Reason:        lastAttempt.Reason,
			ElapsedMS:     lastAttempt.ElapsedMS,
			PackVersion:   filepath.Base(packDir),
			DiskFreeBytes: diskFree,
			Stderr:        lastAttempt.Stderr,
			Attempts:      attempts,
		}
		lowerStderr := strings.ToLower(lastAttempt.Stderr)
		isOOM := diag.Reason == "memory_budget" ||
			diag.ExitCode == 137 || diag.ExitCode < 0 ||
			strings.Contains(lowerStderr, "bad_alloc") ||
			strings.Contains(lowerStderr, "out of memory") ||
			strings.Contains(lowerStderr, "cannot allocate") ||
			strings.Contains(lowerStderr, "killed")
		isDisk := diag.Reason == "disk_space" ||
			strings.Contains(lowerStderr, "no space left") ||
			strings.Contains(lowerStderr, "disk full")
		var msg string
		switch {
		case sourceCorrupt:
			diag.Reason = "source_corrupt"
			msg = fmt.Sprintf("cached regional extract failed integrity validation during extraction (%s)", lastErr.Error())
		case isOOM:
			diag.Reason = "memory_budget"
			msg = fmt.Sprintf("geographical extraction exceeded the available memory budget (%s)", lastErr.Error())
		case diag.Reason == "timeout":
			msg = fmt.Sprintf("geographical extraction timed out after %s (%s)", prepToolTimeout, lastErr.Error())
		case isDisk:
			diag.Reason = "disk_space"
			msg = fmt.Sprintf("geographical extraction stopped due to disk space limits (%s)", lastErr.Error())
		default:
			if diag.ExitCode > 0 && diag.ExitCode < 128 && diag.Reason == "exit_error" {
				diag.Deterministic = true
			}
			msg = fmt.Sprintf("geographical extraction failed on verified regional source (%s)", lastErr.Error())
		}
		return &prepExtractionError{Message: msg, Diagnostic: diag, Err: lastErr}
	}
	return exportPreparationFeatures(ctx, packDir, crop, work, false, emit)
}

func exportPreparationFeatures(ctx context.Context, packDir, pbf string, work string, verifyRefs bool, emit func(string)) error {
	filt := filepath.Join(work, "filtered.osm.pbf")
	emit("selecting map features")
	if e := runPack(ctx, packDir, "osmium", "tags-filter", "--overwrite", "-o", filt, pbf,
		"nwr/highway", "wr/building", "nwr/waterway", "wr/natural", "nwr/water", "wr/landuse", "n/place", "n/natural",
		"nwr/tourism", "nwr/amenity", "nwr/historic", "nwr/leisure", "nwr/aerialway", "w/railway", "w/boundary=administrative"); e != nil {
		return e
	}
	if verifyRefs {
		// Every way kept from a combined boundary crop must have all its nodes.
		// Relations legitimately reference members outside the cropped area.
		if err := runPack(ctx, packDir, "osmium", "check-refs", filt); err != nil {
			return fmt.Errorf("regional sources have incomplete geographical references; choose a smaller area or move away from the boundary: %w", err)
		}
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
	closeAll := func() error {
		var err error
		for _, w := range writers {
			err = errors.Join(err, w.Close())
		}
		return err
	}
	defer func() { _ = closeAll() }()
	reader := bufio.NewScanner(f)
	reader.Buffer(make([]byte, 64<<10), 16<<20)
	total := 0
	for reader.Scan() {
		if ctx.Err() != nil {
			return bands, ctx.Err()
		}
		line := reader.Bytes()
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
						if _, err := w.Write(slices.Concat([]byte{0x1e}, rec, []byte{'\n'})); err != nil {
							return bands, fmt.Errorf("write classified map features: %w", err)
						}
						bands[band]++
						total++
					}
				}
			}
		}
	}
	if err := reader.Err(); err != nil {
		return bands, fmt.Errorf("read classified map features: %w", err)
	}
	if err := closeAll(); err != nil {
		writers = nil
		return bands, err
	}
	writers = nil
	if total == 0 {
		return bands, errors.New("no map features found in this area — the map would be empty")
	}
	return bands, nil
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
	type virtualLayer struct {
		Name   string `xml:"name,attr"`
		Source struct {
			Relative string `xml:"relativeToVRT,attr"`
			Path     string `xml:",chardata"`
		} `xml:"SrcDataSource"`
		Layer string `xml:"SrcLayer"`
	}
	virtual := struct {
		XMLName xml.Name       `xml:"OGRVRTDataSource"`
		Layers  []virtualLayer `xml:"OGRVRTLayer"`
	}{}
	for _, band := range names {
		layer := virtualLayer{Name: band, Layer: band}
		layer.Source.Relative, layer.Source.Path = "1", "bands/"+band+".geojsonseq"
		virtual.Layers = append(virtual.Layers, layer)
	}
	vrt, err := xml.Marshal(virtual)
	if err != nil {
		return "", err
	}
	virtualPath := filepath.Join(work, "bands.vrt")
	if err := os.WriteFile(virtualPath, vrt, 0600); err != nil {
		return "", err
	}
	if err := runPack(ctx, packDir, "ogr2ogr", "-f", "GPKG", gpkg, virtualPath); err != nil {
		return "", err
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

func preparationDEMBounds(b [4]float64) [4]float64 {
	const halo = 0.01
	return [4]float64{max(-180, b[0]-halo), max(-56, b[1]-halo), min(180, b[2]+halo), min(60, b[3]+halo)}
}

func preparationDEMSourceNames(bounds [4]float64) []string {
	if bounds[1] < -56 || bounds[3] > 60 {
		return nil
	}
	bounds = preparationDEMBounds(bounds)
	west, east := int(math.Floor(bounds[0])), int(math.Ceil(bounds[2]))-1
	south, north := int(math.Floor(bounds[1])), int(math.Ceil(bounds[3]))-1
	var names []string
	for lat := south; lat <= north; lat++ {
		for lon := west; lon <= east; lon++ {
			names = append(names, tileName(lat, lon))
		}
	}
	return names
}

// acquireDEMTiles downloads the 1° Skadi tiles through the existing
// consent-counted machinery and stages verified source files for gdalwarp.
func (s *Store) acquireDEMTiles(ctx context.Context, p *mapProvider, work string, bounds [4]float64, emit demObserver) ([]string, error) {
	p.demCache = ""
	if s.path != ":memory:" {
		p.demCache = s.path + ".map-cache"
	}
	if bounds[1] < -56 || bounds[3] > 60 {
		return nil, errDEMNoData // honest coverage limitation; declared missing
	}
	names := preparationDEMSourceNames(bounds)
	tileCount := len(names)
	if tileCount > 9 {
		return nil, errors.New("area exceeds nine terrain source tiles — choose a smaller area")
	}
	if err := mapDiskReserve(s.path, uint64(tileCount*demRawSize)); err != nil {
		return nil, err
	}
	paths := []string{}
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		address := p.dem + "/" + name[:3] + "/" + name + ".gz"
		path := filepath.Join(work, name)
		if p.demCache != "" && stageVerifiedDEMTile(filepath.Join(p.demCache, name), path, address) {
			emitDEM(emit, DEMProgress{Stage: "verified cached source", Tile: name, SourceVerified: true})
			paths = append(paths, path)
			continue
		}
		raw, err := p.cachedDEMTile(ctx, name, address, nil, emit)
		if err != nil {
			return nil, err
		}
		// Stage the verified bytes. A later source can evict this tile
		// from the shared four-tile cache before the raster stages run.
		if p.demCache != "" && stageVerifiedDEMTile(filepath.Join(p.demCache, name), path, address) {
			paths = append(paths, path)
			continue
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// Link the verified immutable local inode into job staging. The old four-tile
// eviction policy can unlink the cache name without invalidating this job's
// input. Filesystems without hard links use the existing staged-copy path.
func stageVerifiedDEMTile(source, staged, address string) bool {
	st, err := os.Lstat(source)
	if err != nil || !st.Mode().IsRegular() || st.Size() != demRawSize {
		return false
	}
	commitment, err := readPreparationCacheRecord(source + ".sha256")
	if err != nil || os.Link(source, staged) != nil {
		return false
	}
	linked, err := os.Lstat(staged)
	if err == nil && os.SameFile(st, linked) {
		if digest, err := hashFile(staged); err == nil && string(commitment) == digest+"\n"+address {
			return true
		}
	}
	_ = os.Remove(staged)
	return false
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
	north := (int(math.Ceil(bounds[3]/3)) - 1) * 3
	east := (int(math.Ceil(bounds[2]/3)) - 1) * 3
	out := [][2]int{}
	for lat := south; lat <= north; lat += 3 {
		for lon := west; lon <= east; lon += 3 {
			out = append(out, [2]int{lat, lon})
		}
	}
	return out
}

// acquireWorldCover materializes local, native-resolution class windows.
func (s *Store) acquireWorldCover(ctx context.Context, p *mapProvider, pack, work string, bounds [4]float64, emit func(string)) ([]string, []string, error) {
	if bounds[1] < -60 || bounds[3] > 85 {
		return nil, nil, errWorldCoverNoData
	}
	bounds = worldCoverEnvelope(bounds)
	tiles := worldCoverTilesFor(bounds)
	if len(tiles) > 9 {
		return nil, nil, errors.New("area exceeds nine land cover source tiles")
	}
	root, err := filepath.Abs(s.path + ".map-cache")
	if err != nil {
		return nil, nil, err
	}
	if err := mapDiskReserve(s.path, worldCoverObjectLimit+2*worldCoverWindowLimit); err != nil {
		return nil, nil, err
	}
	client := mapHTTPClient(ctx, p.client)
	client.Timeout = 30 * time.Second
	var paths, identities []string
	for _, tile := range tiles {
		c := worldCoverCache(root, tile)
		window := filepath.Join(work, "window-"+c.name)
		_ = os.Remove(window)
		identity, cacheErr := c.crop(ctx, pack, window, bounds, tile)
		if cacheErr != nil {
			_ = os.Remove(window)
			identity, err = c.download(ctx, client, pack, window, bounds, tile, emit)
			if err != nil {
				if !errors.Is(cacheErr, os.ErrNotExist) {
					return nil, nil, fmt.Errorf("local land cover could not be used (%w); publisher acquisition failed: %v", cacheErr, err)
				}
				return nil, nil, err
			}
		}
		sum, err := hashFile(window)
		if err != nil {
			return nil, nil, err
		}
		paths = append(paths, window)
		identities = append(identities, identity+" · window SHA-256 "+sum)
	}
	return paths, identities, nil
}

func (c coverCache) download(ctx context.Context, client *http.Client, pack, window string, bounds [4]float64, tile [2]int, emit func(string)) (string, error) {
	object, err := identifyCoverObject(ctx, client, c.address())
	if err != nil {
		return "", err
	}
	emit("downloading land cover for your area")
	if object.etag != "" {
		if err := ownedPreparationDir(c.blocks()); err != nil {
			return "", err
		}
		reader := coverWindowReader{ctx: ctx, client: client, object: object, cache: c.blocks(), blocks: map[int64]bool{}}
		err = reader.crop(pack, window, bounds, tile)
		if err == nil {
			err = c.saveWindow(&reader, pack, bounds)
		}
	} else {
		err = errRasterRangeIgnored
	}
	if errors.Is(err, errRasterRangeIgnored) {
		emit("downloading the bounded land cover source")
		_ = os.Remove(window)
		full := filepath.Join(filepath.Dir(window), "full-"+c.name)
		defer os.Remove(full)
		if err := downloadFullWorldCover(ctx, client, object, full); err != nil {
			return "", err
		}
		err = cropWorldCover(ctx, pack, full, window, bounds, tile)
	}
	return coverObjectDescription(object), err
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
	// Resample class IDs while they are still a single categorical band.
	// Post-palette resampling uses nearest-neighbour to preserve class colours.
	classes := filepath.Join(work, "wc3857-classes.tif")
	res13 := 2 * math.Pi * 6378137 / (256 * math.Pow(2, 13))
	w, s, e, n := bounds[0]-0.01, bounds[1]-0.01, bounds[2]+0.01, bounds[3]+0.01
	te := mercatorTE(w, s, e, n)
	res := strconv.FormatFloat(res13, 'f', -1, 64)
	args := []string{"-overwrite", "-t_srs", "EPSG:3857", "-te", te[0], te[1], te[2], te[3],
		"-tr", res, res, "-r", "mode", "-srcnodata", "0", "-dstnodata", "0"}
	args = append(args, tifPaths...)
	args = append(args, classes)
	if err := runPack(ctx, packDir, "gdalwarp", args...); err != nil {
		return nil, err
	}
	rgba := filepath.Join(work, "wc_rgba.tif")
	if err := runPack(ctx, packDir, "gdaldem", "color-relief", "-alpha", "-nearest_color_entry", classes, pal, rgba); err != nil {
		return nil, err
	}
	mb := filepath.Join(work, "landcover.mbtiles")
	_ = os.Remove(mb)
	emit("assembling land cover tiles")
	if err := runPack(ctx, packDir, "gdal_translate", "-of", "MBTILES", "-co", "TILE_FORMAT=PNG8",
		"-co", "ZOOM_LEVEL_STRATEGY=LOWER", "-co", "RESAMPLING=NEAREST", "-co", "NAME=WorldCover soft", rgba, mb); err != nil {
		return nil, err
	}
	if err := runPack(ctx, packDir, "gdaladdo", "-r", "nearest", mb, "2", "4", "8", "16", "32"); err != nil {
		return nil, err
	}
	return admitMBTiles(ctx, mb, productLandcover)
}

// ---- GTERR001 numeric elevation ----

// elevationGeometry retains the native integer arcsecond lattice and one
// sample of halo. Rectangular grids may exceed the former axis limit within
// the same total sample and encoded byte budgets.
func elevationGeometry(bounds [4]float64, components map[string]bool, provenance *demProvenance) (terrainGrid, [4]int) {
	w := max(-180*3600, int(math.Floor(bounds[0]*3600))-1)
	e := min(180*3600, int(math.Ceil(bounds[2]*3600))+1)
	s := max(-56*3600, int(math.Floor(bounds[1]*3600))-1)
	n := min(60*3600, int(math.Ceil(bounds[3]*3600))+1)
	return terrainGrid{
		Bounds:  [4]float64{float64(w) / 3600, float64(s) / 3600, float64(e) / 3600, float64(n) / 3600},
		Columns: e - w + 1, Rows: n - s + 1, ArcSeconds: 1,
		Source: "Mapzen Terrain Tiles · AWS Open Data · Skadi composite", Datum: "EGM96",
		Components: components, Provenance: provenance,
	}, [4]int{w, s, e, n}
}

// Materialize the existing GTERR001 frame directly from bounded HGT row
// windows. Exactly one compact output payload and one HGT row are in memory.
func assembleElevationGrid(ctx context.Context, hgtPaths []string, bounds [4]float64, components map[string]bool, provenance *demProvenance) ([]byte, error) {
	grid, b := elevationGeometry(bounds, components, provenance)
	if !validTerrainDimensions(grid.Columns, grid.Rows) {
		return nil, errors.New("area exceeds the total native elevation sample budget — choose a smaller radius")
	}
	frame, samples, err := terrainFrame(grid)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(samples); i += 2 {
		samples[i] = 0x80
	} // -32768, big-endian
	row := make([]byte, 3601*2)
	for _, path := range hgtPaths {
		if err := mergeElevationTile(ctx, path, grid, b, samples, row); err != nil {
			return nil, err
		}
	}
	if _, _, err := decodeTerrainPayload(frame); err != nil {
		return nil, err
	}
	return frame, nil
}

func mergeElevationTile(ctx context.Context, path string, grid terrainGrid, b [4]int, samples, row []byte) error {
	lat, lon, err := hgtTileOrigin(filepath.Base(path))
	if err != nil {
		return err
	}
	west, south := lon*3600, lat*3600
	east, north := west+3600, south+3600
	lo, hi := max(west, b[0]), min(east, b[2])
	if lo > hi || north < b[1] || south > b[3] {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || st.Size() != demRawSize {
		return errors.New("cached terrain tile has an unexpected size")
	}
	row = row[:(hi-lo+1)*2]
	for y := min(north, b[3]); y >= max(south, b[1]); y-- {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := file.ReadAt(row, int64(2*((north-y)*3601+lo-west))); err != nil {
			return err
		}
		start := 2 * ((b[3]-y)*grid.Columns + lo - b[0])
		dest := samples[start : start+len(row)]
		for x := 0; x < len(row); x += 2 {
			// Match GDAL's ordered mosaic: the later valid tile wins on a
			// shared node, and a void never overwrites a valid neighbour.
			if row[x] != 0x80 || row[x+1] != 0 {
				copy(dest[x:x+2], row[x:x+2])
			}
		}
	}
	return nil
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

type mapPreparationReceipt struct {
	MapID         string `json:"map_id"`
	Revision      string `json:"revision"`
	Reused        bool   `json:"reused_immutable_map"`
	ReceivedBytes int64  `json:"received_bytes"`
}

// enhancedProducts gathers the staged products into the enhanced descriptor
// and publishes atomically through one transaction — mirroring the Format 2
// admission ownership exactly, without round-tripping untrusted containers.
func (s *Store) publishPreparedMap(ctx context.Context, jobRowID, source, styleID string, products map[string]*admittedProduct, gterr []byte, missing []string, provenance map[string]string, attribution string, requested json.RawMessage) (savedMap, error) {
	return s.publishPreparedMapRevision(ctx, jobRowID, "", source, styleID, products, gterr, missing, provenance, attribution, requested, true)
}

// publishPreparedMapRevision atomically publishes a compatible immutable Format 2
// revision. When finalize is false (intermediate vector-first or partial
// enrichment publication), the job's transfer ledger and hidden prep-* marker
// remain intact so remaining layers or Retry share the same cumulative
// ledger. Previously published revisions remain immutable so an active map
// opened via Open map or pinned by a recording is never deleted out from under
// the operator.
func (s *Store) publishPreparedMapRevision(ctx context.Context, jobRowID, _, source, styleID string, products map[string]*admittedProduct, gterr []byte, missing []string, provenance map[string]string, attribution string, requested json.RawMessage, finalize bool) (savedMap, error) {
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
	var ledger mapTransfer
	var transfer []byte
	if err := tx.QueryRow(`SELECT data FROM offline_map_transfers WHERE map_id=?`, jobRowID).Scan(&transfer); err == nil {
		if err := json.Unmarshal(transfer, &ledger); err != nil {
			return m, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return m, err
	}
	if e = writeEvidence(tx, Evidence{At: m.Created, Kind: "map_preparation", Preparation: &mapPreparationReceipt{MapID: id, Revision: d.Revision, Reused: exists > 0, ReceivedBytes: ledger.Received}}); e != nil {
		return m, e
	}
	if finalize {
		if _, e = tx.Exec(`DELETE FROM offline_map_transfers WHERE map_id=?`, jobRowID); e != nil {
			return m, e
		}
		if _, e = tx.Exec(`DELETE FROM offline_maps WHERE id=?`, jobRowID); e != nil {
			return m, e
		}
	}
	if exists > 0 {
		// Deduplication must not turn a corrupt retained tile into a
		// successful Retry. Only restore the exact bytes committed by this
		// content-addressed descriptor. Never replace a different revision.
		if e = restorePreparedBytes(ctx, tx, id, doc, products, gterr); e != nil {
			return m, e
		}
		if e = tx.QueryRow(`SELECT source,created FROM offline_maps WHERE id=?`, id).Scan(&m.Source, &m.Created); e != nil {
			return m, e
		}
		return m, tx.Commit() // finish the job even when content deduplicates
	}
	var count, total int
	if e = tx.QueryRow(`SELECT count(*),coalesce(sum(length(data)),0)+(SELECT coalesce(sum(coalesce(length(vector),0)+coalesce(length(terrain),0)),0) FROM offline_map_chunks)+(SELECT coalesce(sum(length(data)),0) FROM offline_map_tiles) FROM offline_maps WHERE id NOT LIKE 'prep-%'`).Scan(&count, &total); e != nil {
		return m, e
	}
	var incoming int64 = int64(len(doc)) + int64(len(gterr))
	for _, ap := range products {
		incoming += int64(ap.bytes)
	}
	if count >= 64 || int64(total)+incoming > mapAssetBudget {
		return m, errors.New("map library capacity exceeded — delete unused maps and retry; existing maps are unchanged")
	}
	if _, e = tx.Exec(`INSERT INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, id, m.Source, doc, m.Created); e != nil {
		return m, e
	}
	if _, e = tx.Exec(`INSERT INTO offline_map_publications(map_id,job_id) VALUES(?,?)`, id, jobRowID); e != nil {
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

func restorePreparedBytes(ctx context.Context, tx *sql.Tx, id string, doc []byte, products map[string]*admittedProduct, gterr []byte) error {
	var actual []byte
	if err := tx.QueryRowContext(ctx, "SELECT data FROM offline_maps WHERE id=?", id).Scan(&actual); err != nil {
		return err
	}
	if !bytes.Equal(actual, doc) {
		return errors.New("saved map descriptor differs from the prepared revision")
	}
	// Compare in SQLite so the healthy path never copies a second tile set into Go.
	for name, product := range products {
		for _, t := range product.tiles {
			var identical bool
			err := tx.QueryRowContext(ctx, "SELECT data=? AND sha=? FROM offline_map_tiles WHERE map_id=? AND product=? AND z=? AND x=? AND y=?", t.data, t.sha, id, name, t.z, t.x, t.y).Scan(&identical)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if identical {
				continue
			}
			if shaMap(t.data) != t.sha {
				return errors.New("replacement tile failed verification")
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO offline_map_tiles(map_id,product,z,x,y,data,sha) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(map_id,product,z,x,y) DO UPDATE SET data=excluded.data,sha=excluded.sha`, id, name, t.z, t.x, t.y, t.data, t.sha); err != nil {
				return err
			}
		}
	}
	if len(gterr) > 0 {
		_, err := tx.ExecContext(ctx, `INSERT INTO offline_terrain(map_id,data) VALUES(?,?)
 ON CONFLICT(map_id) DO UPDATE SET data=excluded.data WHERE data<>excluded.data`, id, gterr)
		return err
	}
	return nil
}

// loadPublishedProducts reloads verified immutable products from an already
// published Format 2 revision so stage-aware Retry/Resume skips finished work.
func (s *Store) loadPublishedProducts(ctx context.Context, mapID string) (map[string]*admittedProduct, []byte, map[string]string, string, error) {
	if mapID == "" || !strings.HasPrefix(mapID, "prepared-") {
		return nil, nil, nil, "", errors.New("not a prepared map")
	}
	doc, err := s.readEnhanced(ctx, mapID)
	if err != nil || doc == nil {
		return nil, nil, nil, "", errors.New("published revision unavailable")
	}
	products := map[string]*admittedProduct{}
	db := s.viewDB
	if db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		db = s.db
	}
	for name, meta := range doc.Products {
		if name == productGterr {
			continue
		}
		rows, err := db.QueryContext(ctx, `SELECT z,x,y,data,sha FROM offline_map_tiles WHERE map_id=? AND product=?`, mapID, name)
		if err != nil {
			return nil, nil, nil, "", err
		}
		ap := &admittedProduct{minzoom: meta.Minzoom, maxzoom: meta.Maxzoom, bounds: meta.Bounds, setHash: meta.SHA}
		var hashRows [][5]any
		damaged := false
		for rows.Next() {
			var t admittedTile
			if err := rows.Scan(&t.z, &t.x, &t.y, &t.data, &t.sha); err != nil {
				rows.Close()
				return nil, nil, nil, "", err
			}
			if shaMap(t.data) != t.sha {
				damaged = true
				break
			}
			ap.tiles = append(ap.tiles, t)
			ap.bytes += len(t.data)
			hashRows = append(hashRows, [5]any{t.z, t.x, t.y, t.sha, len(t.data)})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, nil, "", err
		}
		if damaged || ap.bytes != meta.Bytes || len(ap.tiles) != meta.Tiles || tileSetHash(hashRows) != meta.SHA {
			if name != productVector {
				continue
			}
			return nil, nil, nil, "", errors.New("published product integrity mismatch")
		}
		products[name] = ap
	}
	var gterr []byte
	if _, ok := doc.Products[productGterr]; ok && products[productDEM] != nil {
		if err := db.QueryRowContext(ctx, `SELECT data FROM offline_terrain WHERE map_id=?`, mapID).Scan(&gterr); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, nil, "", err
		}
		if meta := doc.Products[productGterr]; len(gterr) != meta.Bytes || shaMap(gterr) != meta.SHA {
			gterr = nil
			delete(products, productDEM)
		}
	}
	prov := map[string]string{}
	for k, v := range doc.Provenance {
		prov[k] = v
	}
	return products, gterr, prov, doc.Attribution, nil
}

const (
	basicVectorMaxChunks       = 25 // covers representative 1, 5 and 10 km circles
	basicVectorPerChunkTimeout = 25 * time.Second
	basicVectorMaxTotalBudget  = 6 * time.Minute
	basicVectorSpacing         = 10050 * time.Millisecond // respects Overpass's mandatory 10-second request interval
)

type basicVectorWork struct {
	id        string
	exists    bool
	attempted bool
	missing   []chunkStatus
}

func canonicalLegacyMapID(c mapCircle) string {
	canonical := c
	canonical.Lon = wrapLongitude(c.Lon)
	if canonical.Lon == 0 {
		canonical.Lon = 0
	}
	if canonical.Lat == 0 {
		canonical.Lat = 0
	}
	identity, _ := json.Marshal(canonical)
	h := sha256.Sum256(identity)
	return "radius-" + hex.EncodeToString(h[:16])
}

// The radius manifest, not the previous job snapshot, owns coverage. Never
// append to an imported source or to a different plan with a colliding ID.
func (s *Store) basicWork(ctx context.Context, plan mapPlan) (*basicVectorWork, error) {
	id := canonicalLegacyMapID(plan.Request)
	j, err := s.readMapJob(id)
	exists := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		j = mapJob{Plan: plan}
	} else if err != nil {
		return nil, err
	}
	if j.SourceID != "" || j.Plan.FullExtent || !slices.Equal(j.Plan.Chunks, plan.Chunks) {
		return nil, errors.New("saved basic map does not match the requested acquisition")
	}
	chunks, err := s.acquisitionChunks(ctx, id, j)
	if err != nil {
		return nil, err
	}
	w := &basicVectorWork{id: id, exists: exists}
	for _, c := range chunks {
		if c.Vector.Status != "complete" {
			w.missing = append(w.missing, c)
		}
	}
	return w, nil
}

func (st *prepJobState) basicReady(id string, ready, total int) {
	if st.EnhancedReady {
		// A verified Enhanced revision already owns the usable map.
		return
	}
	st.BasicMapID = id
	st.basicProgress = coverage(ready, total)
	st.UsableMapID = id
	st.VectorReady = true
	st.Updated = time.Now().UTC().Format(wireTime)
}

var errPreviewSlot = errors.New("map library capacity reserved for Enhanced publication")

// tryFastBasicVector runs in the existing Enhanced job under its original
// transfer ledger. Provider gaps leave Enhanced free to proceed. Never issue
// the same request twice through both preview and recovery in one attempt.
func (s *Store) tryFastBasicVector(ctx context.Context, p *mapProvider, job *prepJob, plan mapPlan, reserveForEnhancedPreview bool) error {
	w := job.basic
	if w == nil || w.attempted || len(w.missing) == 0 || len(plan.Chunks) > basicVectorMaxChunks || p == nil || p.overpass == "" {
		return nil
	}
	maxExisting := 63
	if reserveForEnhancedPreview {
		maxExisting = 62
	}
	if !w.exists {
		s.mu.Lock()
		var count int
		err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM offline_maps WHERE id NOT LIKE 'prep-%'`).Scan(&count)
		s.mu.Unlock()
		if err != nil {
			return err
		}
		if count >= maxExisting {
			return errPreviewSlot
		}
	}
	w.attempted = true
	spacing := basicVectorSpacing
	if p.areaTestInterval > 0 {
		spacing = p.areaTestInterval + 5*time.Millisecond
	}
	fastCtx, cancel := context.WithTimeout(ctx, basicVectorMaxTotalBudget)
	defer cancel()
	// Completed chunks leave w.missing so a later attempt in the same job
	// (for example the failure fallback) never fetches them again.
	ready := len(plan.Chunks) - len(w.missing)
	for i := 0; len(w.missing) > 0; i++ {
		ch := w.missing[0]
		if i > 0 && sleepWithContext(fastCtx, spacing) != nil {
			break
		}
		if fastCtx.Err() != nil {
			break
		}
		if err := mapDiskReserve(s.path, prepDiskReserve); err != nil {
			return err
		}
		fetch := func() ([]byte, error) {
			req, stop := context.WithTimeout(fastCtx, basicVectorPerChunkTimeout)
			defer stop()
			return p.areaBounds(req, ch.Bounds)
		}
		b, err := fetch()
		if errors.Is(err, errMapCooldown) && sleepWithContext(fastCtx, spacing) == nil {
			b, err = fetch()
		}
		if err != nil {
			// A provider gap leaves Enhanced free to proceed, but the operator
			// must be able to see why no basic map arrived.
			if ctx.Err() == nil {
				job.mu.Lock()
				job.state.BasicPreviewError = "basic vector provider unavailable: " + err.Error()
				job.mu.Unlock()
			}
			break
		}
		var src struct {
			Bytes int64 `json:"source_bytes"`
		}
		if err := json.Unmarshal(b, &src); err != nil {
			return err
		}
		ev := chunkEvidence{Status: "complete", Attempts: ch.Vector.Attempts + 1, Bytes: len(b), At: s.Now().UTC().Format(wireTime), SourceURL: p.overpass, SourceBytes: src.Bytes}
		ready++
		// The Enhanced pipeline updates other fields of the same state while
		// this runs, so only the basic fields change under the lock.
		next := job.snapshot()
		next.basicReady(w.id, ready, len(plan.Chunks))
		if err := s.publishBasicChunk(ctx, plan, w.id, !w.exists, maxExisting, ch.Key, b, ev, next); err != nil {
			return fmt.Errorf("saving verified basic geography: %w", err)
		}
		w.exists = true
		w.missing = w.missing[1:]
		job.mu.Lock()
		job.state.basicReady(w.id, ready, len(plan.Chunks))
		job.mu.Unlock()
	}
	return ctx.Err()
}

// startBasicVector runs the basic Overpass route beside regional download and
// processing. The returned function stops it and waits. It reports a failure
// that must stop the job; capacity gaps and provider gaps are recorded for the
// operator and leave Enhanced free to continue. An attempt that this function
// interrupted stays retryable so the failure fallback can finish the areas.
func (s *Store) startBasicVector(parent, ctx context.Context, abort context.CancelCauseFunc, p *mapProvider, job *prepJob, plan mapPlan) func(bool) error {
	bctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var result error
	go func() {
		defer close(done)
		result = s.tryFastBasicVector(bctx, p, job, plan, true)
		if result != nil && !errors.Is(result, context.Canceled) && !errors.Is(result, errChunkCapacity) && !errors.Is(result, errPreviewSlot) {
			abort(result)
		}
	}()
	var once sync.Once
	var out error
	return func(interrupt bool) error {
		once.Do(func() {
			if interrupt {
				cancel()
			}
			<-done
			cancel()
			switch {
			case result == nil || parent.Err() != nil:
			case errors.Is(result, context.Canceled):
				job.basic.attempted = false
			case errors.Is(result, errChunkCapacity) || errors.Is(result, errPreviewSlot):
				// A GeoJSON preview can exceed the library quota even when
				// the indexed Enhanced revision fits. Never suppress I/O,
				// integrity or cancellation errors as optional capacity.
				job.mu.Lock()
				job.state.BasicPreviewError = result.Error()
				job.mu.Unlock()
				out = s.saveMapJobRecord(job.snapshot().ID, "enhanced", job.snapshot())
			default:
				out = result
			}
		})
		return out
	}
}

// For a new radius, the first verified body creates the library entry.
// Commit each chunk and the recoverable Open map checkpoint together before
// making that state visible to polling clients.
func (s *Store) publishBasicChunk(ctx context.Context, plan mapPlan, id string, create bool, maxExisting int, key string, data []byte, evidence chunkEvidence, next prepJobState) error {
	var doc []byte
	var err error
	if create {
		doc, err = radiusMapDocument(plan, map[string]bool{})
		if err != nil {
			return err
		}
	}
	evidence.VectorSHA = shaMap(data)
	checkpoint, err := json.Marshal(next)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if create {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM offline_maps WHERE id NOT LIKE 'prep-%'`).Scan(&count); err != nil {
			return err
		}
		if count >= maxExisting {
			return errPreviewSlot
		}
		m := s.radiusMapRecord(plan, id, len(doc))
		if _, err := tx.ExecContext(ctx, `INSERT INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, m.ID, m.Source, doc, m.Created); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO offline_map_publications(map_id,job_id) VALUES(?,?)`, id, next.ID); err != nil {
			return err
		}
	}
	if err := writeMapChunk(ctx, tx, id, key, "vector", data, evidence); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, saveMapJobSQL, next.ID, "enhanced", string(checkpoint), next.Updated); err != nil {
		return err
	}
	return tx.Commit()
}

// SweepPrepJobRows drops old staging markers without a ledger. An interrupted
// approved acquisition keeps its hidden marker and cumulative ledger on restart.
func (s *Store) SweepPrepJobRows() {
	if terrainPreparation.TryLock() {
		s.sweepAbandonedPreparationWork()
		terrainPreparation.Unlock()
	}
	s.markInterruptedMapJobsOnRestart()
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.Exec(`DELETE FROM offline_map_tiles WHERE map_id LIKE 'prep-%'`)
	_, _ = s.db.Exec(`DELETE FROM offline_maps WHERE id LIKE 'prep-%' AND id NOT IN (SELECT map_id FROM offline_map_transfers)`)
}

type preparationRequest struct {
	Lat            float64 `json:"lat"`
	Lon            float64 `json:"lon"`
	RadiusM        float64 `json:"radius_m"`
	ApprovedBytes  int64   `json:"approved_bytes"`
	ApproveFullMap bool    `json:"approve_full_map,omitempty"`
}

func (in preparationRequest) circle() mapCircle {
	return mapCircle{Lat: in.Lat, Lon: wrapLongitude(in.Lon), Radius: in.RadiusM}
}

func (in preparationRequest) validate() error {
	if in.ApprovedBytes < 0 || (in.ApprovedBytes == 0) != in.ApproveFullMap {
		return errors.New("approve the full map or specify a positive transfer allowance")
	}
	p, err := planCircle(mapCircle{Lat: in.Lat, Lon: in.Lon, Radius: in.RadiusM})
	if err != nil {
		return err
	}
	if p.Unsupported != "" {
		return errors.New(p.Unsupported)
	}
	return nil
}

func prepJobID(c mapCircle) string {
	identity, _ := json.Marshal(c)
	h := sha256.Sum256(identity)
	return "prep-" + hex.EncodeToString(h[:16])
}

func (s *Store) beginPreparationTransfer(in preparationRequest) (string, mapTransfer, error) {
	jobID := prepJobID(in.circle())
	c := in.circle()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return jobID, mapTransfer{}, err
	}
	defer tx.Rollback()
	marker := mustJSON(map[string]any{"type": "GNSS-preparation-job", "lat": c.Lat, "lon": c.Lon, "radius_m": c.Radius})
	if _, err = tx.Exec(`INSERT OR IGNORE INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, jobID, "Preparation in progress", marker, s.Now().UTC().Format(wireTime)); err != nil {
		return jobID, mapTransfer{}, err
	}
	initial := mustJSON(mapTransfer{Allowance: in.ApprovedBytes})
	if _, err = tx.Exec(`INSERT OR IGNORE INTO offline_map_transfers(map_id,data) VALUES(?,?)`, jobID, string(initial)); err != nil {
		return jobID, mapTransfer{}, err
	}
	// A new explicit full-map approval can upgrade a paused numeric job.
	// Keep its counters and source across pack installation, retries and restarts.
	if in.ApproveFullMap {
		var raw string
		if err = tx.QueryRow("SELECT data FROM offline_map_transfers WHERE map_id=?", jobID).Scan(&raw); err != nil {
			return jobID, mapTransfer{}, err
		}
		var tr mapTransfer
		if err = json.Unmarshal([]byte(raw), &tr); err != nil {
			return jobID, mapTransfer{}, err
		}
		shown, _ := mapEstimates.Load(s.path + "|" + jobID)
		n, _ := shown.(int64)
		tr.approveFullMap(n)
		if _, err = tx.Exec("UPDATE offline_map_transfers SET data=? WHERE map_id=?", string(mustJSON(tr)), jobID); err != nil {
			return jobID, mapTransfer{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return jobID, mapTransfer{}, err
	}
	transfer, err := s.readTransferLocked(jobID)
	return jobID, transfer, err
}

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
	if e := ownedPreparationDir(work); e != nil {
		job.fail(e)
		return
	}
	jobWork := filepath.Join(work, job.snapshot().ID)
	// Clear only the deterministic staging name for this request. The source
	// cache, partial transfer and approval live under separate owners.
	if e := os.RemoveAll(jobWork); e != nil {
		job.fail(e)
		return
	}
	if e := os.Mkdir(jobWork, 0700); e != nil {
		job.fail(e)
		return
	}
	defer os.RemoveAll(jobWork)
	err = s.prepPipeline(ctx, p, job, plan, packDir, jobWork)
	if err == nil {
		return
	}
	// Independent basic-vector recovery: if Enhanced planning, cached-source
	// extraction, or preparation failed before a usable verified vector map was
	// available, acquire or reuse bounded basic vector geography under the same
	// cumulative transfer ledger while preserving the Enhanced failure diagnostic.
	snap := job.snapshot()
	if ctx.Err() == nil && !snap.EnhancedReady && job.basic != nil && !job.basic.attempted && len(job.basic.missing) > 0 {
		budget := &mapBudget{s: s, id: snap.ID, fixed: true, emit: func(ev DEMProgress) {
			if ev.Bytes > 0 {
				job.mu.Lock()
				job.state.Received = max(job.state.Received, ev.Bytes)
				job.mu.Unlock()
			}
		}}
		fallbackCtx := context.WithValue(ctx, mapBudgetKey{}, budget)
		job.set(prepStageDownload, "Enhanced preparation failed — acquiring independent basic vector map")
		if saveErr := s.tryFastBasicVector(fallbackCtx, p, job, plan, false); saveErr != nil {
			err = errors.Join(err, saveErr)
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		shuttingDown := s.isStopping()
		job.mu.Lock()
		job.closeActiveLocked("failed")
		if shuttingDown {
			job.state.Stage = acquireStagePaused
			job.state.PausedOnRestart = true
			job.state.Cancelled = false
			job.state.Recoverable = true
			job.state.Error = "Command restarted while this map was in progress — verified data was kept; press Resume to continue"
		} else {
			job.state.Stage = prepStageCancelled
			job.state.Cancelled = true
			if job.state.UsableMapID != "" {
				job.state.Error = "preparation stopped — your verified map and reusable data were kept"
			} else {
				job.state.Error = "preparation cancelled — reusable verified data was kept"
			}
		}
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		job.persist()
		return
	}
	job.fail(err)
}

func ownedPreparationDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	return checkPreparationDir(path)
}

func checkPreparationDir(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("preparation scratch path is not an owned directory")
	}
	return nil
}

// prepPipeline is the single-attempt pipeline body.
func (s *Store) prepPipeline(ctx context.Context, p *mapProvider, job *prepJob, plan mapPlan, packDir, work string) (retErr error) {
	// subprocess paths must stay valid even when the daemon was launched with
	// relative -db paths: pack commands resolve against absolute locations only
	if abs, e := filepath.Abs(work); e == nil {
		work = abs
	}
	if abs, e := filepath.Abs(packDir); e == nil {
		packDir = abs
	}
	if err := checkPrepDisk(work); err != nil {
		return err
	}
	if err := ownedPreparationDir(s.path + ".map-cache"); err != nil {
		return err
	}
	ctx = context.WithValue(ctx, prepWorkKey{}, work)
	id := job.snapshot().ID
	// budget machinery: all downloads count against this job's consent ledger
	budget := &mapBudget{s: s, id: id, fixed: true, emit: func(ev DEMProgress) {
		if ev.Bytes > 0 {
			job.mu.Lock()
			job.state.Received = max(job.state.Received, ev.Bytes)
			job.mu.Unlock()
		}
	}}
	ctx = context.WithValue(ctx, mapBudgetKey{}, budget)
	// A failure of the concurrent basic route that must stop the job (I/O or
	// integrity) aborts the regional route through this context.
	parent := ctx
	ctx, abort := context.WithCancelCause(ctx)
	defer abort(nil)

	// Check if this job is resuming a previously published vector-first or
	// partially enriched revision so completed stages are never redone.
	prevSnap := job.snapshot()
	prevMapID := prevSnap.UsableMapID

	// 1. OSM acquisition & vector pipeline (skip if verified vector revision exists)
	job.mu.Lock()
	job.state.Mode = "enhanced"
	job.state.PausedOnRestart = false
	job.state.Products = map[string]prepProduct{}
	for _, k := range prepParts {
		job.state.Products[k] = prepProduct{State: "waiting"}
	}
	job.mu.Unlock()
	job.persist()

	products := map[string]*admittedProduct{}
	var gterr []byte
	provenance := map[string]string{"pack": filepath.Base(packDir)}
	attribution := "© OpenStreetMap contributors · ODbL"
	missing := []string{}
	c := plan.Request
	source := fmt.Sprintf("Enhanced OSM %.7f, %.7f · %g m radius", c.Lat, c.Lon, c.Radius)
	requested, _ := json.Marshal(c)

	havePublishedVector := false
	if prevMapID != "" && strings.HasPrefix(prevMapID, "prepared-") {
		if loadedProducts, loadedGterr, loadedProv, loadedAttr, lerr := s.loadPublishedProducts(ctx, prevMapID); lerr == nil && loadedProducts[productVector] != nil {
			products = loadedProducts
			gterr = loadedGterr
			for k, v := range loadedProv {
				provenance[k] = v
			}
			if loadedAttr != "" {
				attribution = loadedAttr
			}
			havePublishedVector = true
			job.mu.Lock()
			job.state.Products["map_data"] = prepProduct{State: "done"}
			job.state.Products["features"] = prepProduct{State: "done"}
			if products[productDEM] != nil && len(gterr) > 0 {
				job.state.Products["terrain"] = prepProduct{State: "done"}
			}
			if products[productLandcover] != nil {
				job.state.Products["landcover"] = prepProduct{State: "done"}
			}
			job.state.VectorReady = true
			job.state.EnhancedReady = true
			job.state.MapID = prevMapID
			job.state.UsableMapID = prevMapID
			job.mu.Unlock()
			job.persist()
		} else {
			// The checkpoint alone is not proof of usable data.
			job.mu.Lock()
			job.state.VectorReady, job.state.EnhancedReady = false, false
			job.state.MapID, job.state.UsableMapID = "", ""
			job.mu.Unlock()
			job.persist()
		}
	}

	var regions []preparedRegion
	var entries []pbfCacheEntry
	var err error
	// stopBasic cancels and joins the concurrent basic route, if one started.
	stopBasic := func(bool) error { return nil }
	defer func() {
		if berr := stopBasic(true); berr != nil && (retErr == nil || errors.Is(retErr, context.Canceled)) {
			retErr = berr
		}
	}()
	if !havePublishedVector {
		// Prioritize immediate reuse of existing valid basic geography for this
		// area before regional catalog/planning, download, or extraction.
		basic, workErr := s.basicWork(ctx, plan)
		if workErr != nil {
			return workErr
		}
		job.basic = basic
		if ready := len(plan.Chunks) - len(basic.missing); ready > 0 {
			job.mu.Lock()
			job.state.basicReady(basic.id, ready, len(plan.Chunks))
			job.mu.Unlock()
			job.persist()
		}
		job.set(prepStageDownload, "locating geographical data for your area")
		job.part("map_data")
		regions = p.rememberedPreparationRegions(plan.Bounds)
		if len(regions) > 1 {
			// A remembered set that cannot be combined is planned again so
			// the publisher check there can replace the outdated extract.
			if _, mismatch := checkRegionalSnapshot(regions); mismatch != nil {
				regions = nil
			} else {
				for _, r := range regions {
					if r.refresh {
						regions = nil
						break
					}
				}
			}
		}
		if regions == nil {
			regions, err = s.planPreparationRegions(ctx, p, plan.Bounds)
			if err != nil {
				return err
			}
			p.rememberPreparationRegions(plan.Bounds, regions)
		}

		// Resume a partial radius even when the regional source is cached.
		// Otherwise retain the existing preview-before-download policy.
		needsRegionalDownload := false
		for _, r := range regions {
			if r.cached == nil || r.refresh {
				needsRegionalDownload = true
				break
			}
		}
		// Basic geography is fetched from Overpass while the regional source
		// downloads and processes, so a slow regional transfer never delays the
		// first usable map. Both routes keep drawing on this job's one ledger.
		if (needsRegionalDownload || basic.exists) && len(basic.missing) > 0 {
			stopBasic = s.startBasicVector(parent, ctx, abort, p, job, plan)
		}

		// Account for earlier attempts and preview traffic before fetching
		// the first of several sources. The transport enforces the actual
		// byte limit even if validators or sizes change after planning.
		if len(regions) > 1 {
			tr, err := s.transferState(id)
			if err != nil {
				return err
			}
			var need int64
			for _, r := range regions {
				need += r.remaining()
			}
			if need > tr.remaining() {
				return fmt.Errorf("regional sources need %d more bytes but only %d remain under the approved map transfer limit", need, tr.remaining())
			}
		}
		entries = make([]pbfCacheEntry, 0, len(regions))
		regionalRemaining := int64(maxRegionalBytes)
		for i, r := range regions {
			if r.bytes > regionalRemaining && r.cached == nil {
				return errors.New("regional sources exceed the supported processing limit")
			}
			entry, err := s.acquirePreparationRegion(ctx, p, job, r, regionalRemaining)
			if err != nil {
				return err
			}
			regionalRemaining -= entry.Bytes
			entries = append(entries, entry)
			regions[i].cached = &entries[len(entries)-1]
		}

		// Refuse blind deterministic re-extraction of the exact same failing
		// regional source SHA unless the source or pack changed.
		var hashes []string
		for _, entry := range entries {
			hashes = append(hashes, entry.SHA256)
		}
		sourceSHA := strings.Join(hashes, "+")
		if prevSnap.repeatsDeterministicFailure(sourceSHA, filepath.Base(packDir)) {
			diag := *prevSnap.Diagnostic
			return &prepExtractionError{
				Message:    "same verified regional extract previously failed extraction deterministically — refusing blind retry; inspect diagnostics or change area/pack",
				Diagnostic: diag,
				Err:        errors.New("deterministic extraction failure"),
			}
		}

		if len(regions) > 1 {
			if err := mapDiskReserve(s.path, uint64(len(regions)+2)*maxRegionalOPL+4*maxRegionalClipBytes); err != nil {
				return err
			}
			available := make([][4]float64, len(regions))
			var geometries []json.RawMessage
			for i, r := range regions {
				material, err := pbfHeader(r.sourcePath())
				if err != nil {
					return err
				}
				available[i] = material.Bounds
				geometries = append(geometries, r.feature.Geometry)
			}
			if !footprintsCoverAvailable(geometries, regionalEnvelope(plan.Bounds), available) {
				return errors.New("local regional extracts do not cover the requested area and its surroundings")
			}
		}
		// 2. vector pipeline
		job.part("features")
		job.set(prepStageFeatures, "reading geographical features")
		featureProgress := func(d string) { job.set(prepStageFeatures, d) }
		if len(regions) == 1 {
			err = osmiumToGeoJSONSeq(ctx, packDir, regions[0].sourcePath(), plan.Bounds, work, featureProgress)
		} else {
			err = prepareRegionalPair(ctx, packDir, regions, plan.Bounds, work, featureProgress)
		}
		if err != nil {
			var ee *prepExtractionError
			if errors.As(err, &ee) && len(entries) > 0 {
				ee.Diagnostic.SourceURL = entries[0].URL
				ee.Diagnostic.SourceName = regions[0].feature.Properties.Name
				ee.Diagnostic.SourceBytes = entries[0].Bytes
				ee.Diagnostic.SourceSHA256 = sourceSHA
				if ee.Diagnostic.Reason == "source_corrupt" && len(regions) == 1 {
					ee.Diagnostic.Quarantined = quarantineRegionalCache(regions[0])
				}
			}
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
		if len(vector.tiles) == 0 {
			return errors.New("no map tiles produced — nothing published")
		}
		products[productVector] = vector
		for i, entry := range entries {
			suffix := ""
			if i > 0 {
				suffix = fmt.Sprintf("_%d", i+1)
			}
			provenance["osm"+suffix] = entry.URL + " · acquired " + entry.Acquired
			provenance["osm_sha256"+suffix] = entry.SHA256
		}
		if len(regions) > 1 {
			provenance["osm_snapshot"], err = checkRegionalSnapshot(regions)
			if err != nil {
				return err
			}
		}

		// Vector-first atomic publication: publish the verified Enhanced vector
		// map immediately before optional terrain and land-cover enrichment so
		// the operator can open and use it right away. When only one library
		// slot remains (63/64), reserve that final slot for the end-of-pipeline
		// publication so enrichment or partial-failure publication still succeeds.
		if err := stopBasic(true); err != nil {
			return err
		}
		s.mu.Lock()
		var libCount int
		_ = s.db.QueryRow(`SELECT count(*) FROM offline_maps WHERE id NOT LIKE 'prep-%'`).Scan(&libCount)
		s.mu.Unlock()
		if libCount != 63 {
			vecMissing := []string{productDEM, productGterr, productLandcover}
			sort.Strings(vecMissing)
			mVec, err := s.publishPreparedMapRevision(ctx, id, prevMapID, source, enhancedStyleV1, products, nil, vecMissing, provenance, attribution, requested, false)
			if err != nil {
				return err
			}
			prevMapID = mVec.ID
			job.mu.Lock()
			job.state.MapID = mVec.ID
			job.state.UsableMapID = mVec.ID
			job.state.VectorReady = true
			job.state.EnhancedReady = true
			job.state.Missing = vecMissing
			job.state.DeterministicFailure = false
			job.state.FailedSourceSHA = ""
			job.state.Updated = time.Now().UTC().Format(wireTime)
			job.mu.Unlock()
			job.persist()
		}
	}

	// 3. terrain products (display hillshade + numeric elevation — optional enrichment)
	failedParts := []string{}
	partErrors := map[string]string{}
	var terrainSources *demProvenance
	var hgtPaths []string
	if products[productDEM] == nil || (len(gterr) == 0 && slices.Contains(prevSnap.FailedParts, "terrain")) {
		job.part("terrain")
		job.set(prepStageTerrain, "acquiring elevation data")
		hgtPaths, err = s.acquireDEMTiles(ctx, p, work, plan.Bounds, func(ev DEMProgress) {
			if ev.SourceRetained != nil {
				job.mu.Lock()
				terrain := job.state.Products["terrain"]
				terrain.Retained = *ev.SourceRetained
				job.state.Products["terrain"] = terrain
				job.mu.Unlock()
			}
		})
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			if errors.Is(err, errDEMNoData) {
				job.partAbsent("terrain")
				missing = append(missing, productDEM, productGterr)
			} else {
				failedParts = append(failedParts, "terrain")
				partErrors["terrain"] = err.Error()
				missing = append(missing, productDEM, productGterr)
				job.mu.Lock()
				t := job.state.Products["terrain"]
				t.State = "failed"
				job.state.Products["terrain"] = t
				job.mu.Unlock()
				job.persist()
			}
		} else {
			dem, derr := terrariumProduct(ctx, packDir, work, hgtPaths, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
			if derr != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					return ctx.Err()
				}
				failedParts = append(failedParts, "terrain")
				partErrors["terrain"] = derr.Error()
				missing = append(missing, productDEM, productGterr)
			} else {
				products[productDEM] = dem
				job.set(prepStageTerrain, "encoding numeric elevation")
				terrainSources, err = preparationDEMProvenance(p.dem, hgtPaths)
				if err != nil {
					failedParts = append(failedParts, "terrain")
					partErrors["terrain"] = err.Error()
					delete(products, productDEM)
					missing = append(missing, productDEM, productGterr)
				} else {
					gterr, err = assembleElevationGrid(ctx, hgtPaths, plan.Bounds, map[string]bool{"hillshade": true, "elevation": true}, terrainSources)
					if errors.Is(err, errDEMNoData) {
						missing = append(missing, productGterr)
					} else if err != nil {
						if errors.Is(ctx.Err(), context.Canceled) {
							return ctx.Err()
						}
						failedParts = append(failedParts, "terrain")
						partErrors["terrain"] = err.Error()
						missing = append(missing, productGterr)
					}
				}
			}
		}
		if terrainSources != nil {
			provenance["dem"] = "Mapzen Terrain Tiles (Skadi composite) · EGM96"
			var identities []string
			for i, tile := range terrainSources.Tiles {
				identities = append(identities, filepath.Base(hgtPaths[i])+" SHA-256 "+tile.SHA256)
			}
			provenance["dem_sources"] = strings.Join(identities, " | ")
			if !strings.Contains(attribution, demAttribution) {
				attribution += "; DEM: " + demAttribution
			}
		}
	}

	if products[productDEM] != nil && len(gterr) == 0 && !slices.Contains(missing, productGterr) {
		missing = append(missing, productGterr)
	}
	// 4. land cover (optional enrichment)
	var wcPaths []string
	var wcIdentities []string
	if products[productLandcover] == nil {
		job.part("landcover")
		job.set(prepStageTerrain, "acquiring land cover data")
		var wcErr error
		wcPaths, wcIdentities, wcErr = s.acquireWorldCover(ctx, p, packDir, work, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
		if wcErr != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				return ctx.Err()
			}
			if errors.Is(wcErr, errWorldCoverNoData) {
				job.partAbsent("landcover")
				missing = append(missing, productLandcover)
			} else {
				failedParts = append(failedParts, "landcover")
				partErrors["landcover"] = wcErr.Error()
				missing = append(missing, productLandcover)
				job.mu.Lock()
				lc := job.state.Products["landcover"]
				lc.State = "failed"
				job.state.Products["landcover"] = lc
				job.mu.Unlock()
				job.persist()
			}
		} else {
			lc, lerr := landcoverProduct(ctx, packDir, work, wcPaths, plan.Bounds, func(d string) { job.set(prepStageTerrain, d) })
			if lerr != nil {
				if errors.Is(ctx.Err(), context.Canceled) {
					return ctx.Err()
				}
				failedParts = append(failedParts, "landcover")
				partErrors["landcover"] = lerr.Error()
				missing = append(missing, productLandcover)
			} else {
				products[productLandcover] = lc
			}
		}
		if len(wcPaths) > 0 && products[productLandcover] != nil {
			provenance["landcover"] = "ESA WorldCover 2021 v200 10m"
			provenance["landcover_sources"] = strings.Join(wcIdentities, " | ")
			if !strings.Contains(attribution, "ESA WorldCover") {
				attribution += "; Land cover: ESA WorldCover 2021 © ESA and the WorldCover consortium, CC BY 4.0"
			}
		}
	}

	// Native encoding errors can occur after a successful download. Do
	// not let part("quality") turn a failed layer into a completed one.
	job.mu.Lock()
	for _, key := range failedParts {
		part := job.state.Products[key]
		if part.State == "active" {
			part.Received = max(job.state.Received-part.base, 0)
		}
		part.State = "failed"
		job.state.Products[key] = part
	}
	job.mu.Unlock()

	// 5. validation + atomic publication
	job.part("quality")
	job.set(prepStageQuality, "checking map quality")
	if err := checkPrepDisk(work); err != nil {
		return err
	}
	if products[productVector] == nil || len(products[productVector].tiles) == 0 {
		return errors.New("no map tiles produced — nothing published")
	}
	sort.Strings(missing)
	finalize := len(failedParts) == 0
	m, err := s.publishPreparedMapRevision(ctx, id, prevMapID, source, enhancedStyleV1, products, gterr, missing, provenance, attribution, requested, finalize)
	if err != nil {
		return err
	}
	if finalize {
		s.prunePreparationSources()
		job.mu.Lock()
		job.closeActiveLocked("done")
		job.state.Stage = prepStageComplete
		job.state.MapID = m.ID
		job.state.UsableMapID = m.ID
		job.state.VectorReady = true
		job.state.EnhancedReady = true
		job.state.Missing = missing
		job.state.FailedParts = nil
		job.state.PartErrors = nil
		job.state.Error = ""
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		job.persist()
		return nil
	}
	// Optional enrichment failed, but the verified vector map (and any
	// succeeded enrichment) is published and usable. Keep the job recoverable
	// so Retry only finishes the missing optional parts under the same ledger.
	job.mu.Lock()
	job.closeActiveLocked("done") // validation passed; only failedParts are incomplete
	job.state.Stage = prepStageFailed
	job.state.MapID = m.ID
	job.state.UsableMapID = m.ID
	job.state.VectorReady = true
	job.state.EnhancedReady = true
	job.state.Missing = missing
	job.state.FailedParts = failedParts
	job.state.PartErrors = partErrors
	job.state.Recoverable = true
	job.state.Error = fmt.Sprintf("map is ready for offline use; optional layers could not be prepared (%s) — retry will only finish missing layers", strings.Join(failedParts, ", "))
	job.state.Updated = time.Now().UTC().Format(wireTime)
	job.mu.Unlock()
	job.persist()
	return nil
}

func preparationDEMProvenance(publisher string, paths []string) (*demProvenance, error) {
	prov := &demProvenance{Provider: "AWS Open Data Terrain Tiles / Mapzen Skadi", Attribution: demAttribution, Terms: "https://github.com/tilezen/joerd/blob/master/docs/attribution.md"}
	for _, path := range paths {
		name := filepath.Base(path)
		sum, err := hashFile(path)
		if err != nil {
			return nil, err
		}
		prov.Tiles = append(prov.Tiles, demTileEvidence{URL: publisher + "/" + name[:3] + "/" + name + ".gz", SHA256: sum, DecodedBytes: demRawSize, Columns: 3601, Rows: 3601})
	}
	return prov, nil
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
// publisher object and includes the potential bounded full-raster fallback.
// The compressed Skadi sizes are estimates. An unknown source size is
// disclosed through the existing unknown-estimate flow.
func (s *Store) prepEstimate(ctx context.Context, p *mapProvider, c mapCircle) (map[string]any, error) {
	plan, err := planCircle(c)
	if err != nil {
		return nil, err
	}
	if plan.Unsupported != "" {
		return nil, errors.New(plan.Unsupported)
	}
	out := map[string]any{
		"area_m2": plan.AreaM2,
		"bounds":  plan.Bounds,
	}
	cache := s.path + ".map-cache"
	regions, err := s.planPreparationRegions(ctx, p, plan.Bounds)
	if err != nil {
		return nil, err
	}
	p.rememberPreparationRegions(plan.Bounds, regions)
	var cacheBytes, regionBytes, partialRegion, regionRemaining int64
	var names []string
	for _, r := range regions {
		if r.bytes == 0 {
			return nil, errors.New("regional source size is unknown")
		}
		names = append(names, r.feature.Properties.Name)
		if r.cached != nil && !r.refresh {
			cacheBytes += r.bytes
		} else {
			regionBytes += r.bytes
			partialRegion += min(r.partial, r.bytes)
			regionRemaining += r.remaining()
		}
	}
	cached := regionBytes == 0
	demNames := preparationDEMSourceNames(plan.Bounds)
	demTiles := len(demNames)
	demCached, demRemaining, demRetained := demTransferEstimate(p, cache, demNames)
	pack := s.activePrepPack()
	packDir := ""
	if pack != nil {
		packDir, err = filepath.Abs(filepath.Join(s.prepPackRoot(), pack.Dir))
		if err != nil {
			return nil, err
		}
	}
	wcTiles, wcCached, landcoverBytes, err := s.estimateWorldCover(ctx, mapHTTPClient(ctx, p.client), packDir, plan.Bounds)
	if err != nil {
		return nil, err
	}
	download := addMapBytes(regionRemaining, demRemaining+landcoverBytes)
	// storage: compressed source retained in cache plus finished map products;
	// the products scale with density — conservative fixed class estimates
	storage := addMapBytes(cacheBytes+regionBytes, int64(demTiles)*demRawSize+240<<20)
	out["region"] = strings.Join(names, " / ")
	out["region_cached"] = cached
	out["estimated_download_bytes"] = download
	out["estimated_storage_bytes"] = storage
	out["dem_tiles"] = demTiles
	out["dem_cached"] = demCached
	out["landcover_tiles"] = wcTiles
	out["landcover_cached"] = wcCached
	out["estimate_note"] = "estimates are approximate and include a possible full land-cover source; cached windows can reduce the download"
	// per-product figures for the single approval and the unified progress (#111)
	out["region_bytes"] = regionBytes
	out["region_partial_bytes"] = partialRegion
	out["region_download_bytes"] = regionRemaining
	out["dem_download_bytes"] = demRemaining
	out["dem_retained_bytes"] = demRetained
	out["landcover_download_bytes"] = landcoverBytes
	out["full_map_approval_supported"] = true
	// one approval covers the one-time preparation tools too
	tools := int64(0)
	if pack == nil {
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
	out["estimated_download_bytes"] = addMapBytes(download, tools)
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
		estimateSlot.Lock()
		defer estimateSlot.Unlock()
		if !terrainPreparation.TryLock() {
			failure(w, 409, "map_busy", errors.New("another map preparation is active"))
			return true
		}
		est, err := s.prepEstimate(ctx, p, in)
		terrainPreparation.Unlock()
		if errors.Is(err, errRegionalCoverage) {
			respond(w, 200, map[string]any{"unsupported": err.Error()})
			return true
		}
		if err != nil {
			failure(w, 422, "estimate_unavailable", err)
			return true
		}
		if n, ok := est["estimated_download_bytes"].(int64); ok {
			s.rememberMapEstimate(prepJobID(mapCircle{Lat: in.Lat, Lon: wrapLongitude(in.Lon), Radius: in.Radius}), n)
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
		var in preparationRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
			failure(w, 400, "invalid_request", errors.New("expected centre, radius and approved bytes"))
			return true
		}
		if err := in.validate(); err != nil {
			failure(w, 400, "invalid_request", err)
			return true
		}
		if !lockAfterEstimates() {
			failure(w, 409, "map_busy", errors.New("another map preparation is active"))
			return true
		}
		started := false
		defer func() {
			if !started {
				terrainPreparation.Unlock()
			}
		}()
		if r.Context().Err() != nil {
			// Stopped while waiting for an estimate: start nothing.
			return true
		}
		pack := s.activePrepPack()
		if pack == nil {
			failure(w, 422, "pack_required", errors.New("preparation tools are not installed — set them up first"))
			return true
		}
		packBin := filepath.Join(s.prepPackRoot(), pack.Dir, "bin")
		for _, tool := range []string{"osmium", "ogr2ogr", "gdalwarp", "gdal_translate", "gdalinfo", "gdaladdo", "gdaldem", "gnss-mvt-repair"} {
			if runtime.GOOS == "windows" {
				tool += ".exe"
			}
			if _, e := os.Stat(filepath.Join(packBin, tool)); e != nil {
				failure(w, 422, "pack_outdated", errors.New("installed preparation tools are incomplete for automated preparation — update them with Set up preparation tools"))
				return true
			}
		}
		c := in.circle()
		jobID, transfer, err := s.beginPreparationTransfer(in)
		if err != nil {
			failure(w, 500, "ledger_failed", err)
			return true
		}
		initState := prepJobState{
			ID: jobID, Mode: "enhanced", Stage: prepStageDownload, Detail: "starting preparation",
			Started: time.Now().UTC().Format(wireTime), Updated: time.Now().UTC().Format(wireTime),
			Circle: [2]float64{c.Lon, c.Lat}, RadiusM: c.Radius, Recoverable: true, Received: transfer.Received,
		}
		if prev, err := s.loadPrepJobRecord(jobID); err == nil && prev != nil && prev.Stage != prepStageComplete {
			// An operator can delete a map between a failed attempt and Retry.
			// Restore readiness only for a saved map that can still be opened.
			// Basic readiness is reconciled against actual chunks by the worker.
			if prev.EnhancedReady && strings.HasPrefix(prev.UsableMapID, "prepared-") {
				s.mu.Lock()
				var exists bool
				_ = s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM offline_maps WHERE id=?)", prev.UsableMapID).Scan(&exists)
				s.mu.Unlock()
				if exists {
					initState.UsableMapID = prev.UsableMapID
					initState.MapID = prev.UsableMapID
					initState.VectorReady = true
					initState.EnhancedReady = true
				}
			}
			initState.FailedParts = append([]string(nil), prev.FailedParts...)
			initState.DeterministicFailure = prev.DeterministicFailure
			initState.FailedSourceSHA = prev.FailedSourceSHA
			initState.Diagnostic = prev.Diagnostic
		}
		job := &prepJob{owner: s, done: make(chan struct{}), state: initState}
		job.persist()
		ctx, cancel := context.WithTimeout(context.Background(), mapJobCeiling)
		job.cancel = cancel
		prepJobs.Lock()
		select {
		case <-s.stop:
			prepJobs.Unlock()
			cancel()
			failure(w, 503, "map_unavailable", errors.New("Command is shutting down"))
			return true
		default:
		}
		prepJobs.job = job
		prepJobs.Unlock()
		started = true
		go func() {
			defer close(job.done)
			defer cancel()
			defer terrainPreparation.Unlock()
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
		if job == nil || job.owner != s {
			if _, raw, err := s.latestPersistedMapJob("enhanced"); err == nil && len(raw) > 0 {
				var st prepJobState
				if json.Unmarshal(raw, &st) == nil && st.ID != "" {
					transfer, _ := s.transferState(st.ID)
					respond(w, 200, map[string]any{"state": st, "transfer": transfer})
					return true
				}
			}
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
		if job == nil || job.owner != s {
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

// estimateSlot serializes size estimates. The dashboard estimates on every
// edit of the form and an estimate holds the preparation slot for a bounded
// time, so a request that meets one waits for it instead of reporting that a
// map download is running. Real preparation work is still refused at once.
var estimateSlot sync.Mutex

func lockAfterEstimates() bool {
	estimateSlot.Lock()
	defer estimateSlot.Unlock()
	return terrainPreparation.TryLock()
}
