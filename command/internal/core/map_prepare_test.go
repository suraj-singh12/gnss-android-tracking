package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestTerrariumRoundTrip pins the exact Terrarium encoding contract: the PNG
// RGB triple must reproduce the source elevation within the format's 1/256 m
// quantum, and source voids must become zero rather than fabricated terrain.
func TestTerrariumRoundTrip(t *testing.T) {
	vals := []float32{0, 1, -1, 250.5, 1234.75, -42.25, 8848, -500}
	out := encodeTerrarium(vals)
	if len(out) != len(vals)*3 {
		t.Fatalf("length %d", len(out))
	}
	for i, h := range vals {
		r, g, b := out[i*3], out[i*3+1], out[i*3+2]
		back := float64(r)*256 + float64(g) + float64(b)/256 - 32768
		if math.Abs(back-float64(h)) > 1.0/256+1e-3 {
			t.Fatalf("sample %d: %v round-trips to %v", i, h, back)
		}
	}
	voids := encodeTerrarium([]float32{-32768, float32(math.NaN())})
	for i := 0; i < 2; i++ {
		r, g, b := voids[i*3], voids[i*3+1], voids[i*3+2]
		back := float64(r)*256 + float64(g) + float64(b)/256 - 32768
		if math.Abs(back) > 1 {
			t.Fatalf("void %d encoded as %v, want zero elevation", i, back)
		}
	}
}

// TestENVIRoundTrip verifies the GDAL interchange container: extension-stripped
// hdr naming, little-endian float32 samples and georeferencing passthrough.
func TestENVIRoundTrip(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "grid.bin")
	vals := []float32{1.5, -2.25, 3, 4, 5, 6}
	raw := make([]byte, len(vals)*4)
	for i, v := range vals {
		bits := math.Float32bits(v)
		raw[i*4] = byte(bits)
		raw[i*4+1] = byte(bits >> 8)
		raw[i*4+2] = byte(bits >> 16)
		raw[i*4+3] = byte(bits >> 24)
	}
	if err := writeENVI(bin, raw, 1, 3, 2, 4, 0, "bsq", "map info = {test}\ncoordinate system string = {EPSG:3857}"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "grid.hdr")); err != nil {
		t.Fatalf("hdr must strip the .bin extension: %v", err)
	}
	back, w, h, err := readENVIFloat32(bin)
	if err != nil {
		t.Fatal(err)
	}
	if w != 3 || h != 2 || len(back) != 6 {
		t.Fatalf("shape %dx%d len %d", w, h, len(back))
	}
	for i := range vals {
		if back[i] != vals[i] {
			t.Fatalf("sample %d: %v != %v", i, back[i], vals[i])
		}
	}
}

// TestPublishPreparedMapAtomicReplacement proves publication replaces the
// in-progress job row atomically: the job row disappears, the prepared map
// appears with its tiles, and a repeat publication of identical content
// deduplicates instead of erroring or duplicating.
func TestPublishPreparedMapAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	jobID := "prep-test1234"
	s.mu.Lock()
	_, err = s.db.Exec(`INSERT INTO offline_maps(id,source,data,created) VALUES(?,?,?,?)`, jobID, "job", `{"type":"GNSS-preparation-job"}`, "2026-01-01T00:00:00Z")
	if err == nil {
		_, err = s.db.Exec(`INSERT INTO offline_map_transfers(map_id,data) VALUES(?,?)`, jobID, `{"received_bytes":5}`)
	}
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	ap := &admittedProduct{
		minzoom: 6, maxzoom: 14,
		bounds: [4]float64{14, 46, 15, 47},
		tiles:  []admittedTile{{z: 6, x: 35, y: 22, data: []byte{1, 2, 3}, sha: "x"}},
		bytes:  3, setHash: "set",
	}
	requested := json.RawMessage(`{"lat":46.05}`)
	m, err := s.publishPreparedMap(context.Background(), jobID, "test", enhancedStyleV1,
		map[string]*admittedProduct{"vector": ap}, []byte("GTERR001fake"), []string{"landcover"}, map[string]string{"osm": "geofabrik"}, "attr", requested)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID == "" {
		t.Fatal("no id")
	}
	var jobRows int
	s.mu.Lock()
	_ = s.db.QueryRow(`SELECT count(*) FROM offline_maps WHERE id=?`, jobID).Scan(&jobRows)
	var tiles int
	_ = s.db.QueryRow(`SELECT count(*) FROM offline_map_tiles WHERE map_id=?`, m.ID).Scan(&tiles)
	var transfers int
	_ = s.db.QueryRow(`SELECT count(*) FROM offline_map_transfers WHERE map_id=?`, jobID).Scan(&transfers)
	s.mu.Unlock()
	if jobRows != 0 {
		t.Fatalf("job row survived publication")
	}
	if tiles != 1 {
		t.Fatalf("tiles %d", tiles)
	}
	if transfers != 0 {
		t.Fatalf("job transfer ledger survived")
	}
	// dedup: identical content publishes cleanly as a no-op
	m2, err := s.publishPreparedMap(context.Background(), "prep-nonexistent", "test", enhancedStyleV1,
		map[string]*admittedProduct{"vector": ap}, []byte("GTERR001fake"), []string{"landcover"}, map[string]string{"osm": "geofabrik"}, "attr", requested)
	if err != nil {
		t.Fatal(err)
	}
	if m2.ID != m.ID {
		t.Fatalf("dedup id mismatch %q vs %q", m2.ID, m.ID)
	}
}

// TestSweepPrepJobRows removes orphaned in-progress rows without touching
// published maps — the crash-recovery contract.
func TestSweepPrepJobRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.mu.Lock()
	_, _ = s.db.Exec(`INSERT INTO offline_maps(id,source,data,created) VALUES('prep-orphan','x','{}','2026-01-01T00:00:00Z')`)
	_, _ = s.db.Exec(`INSERT INTO offline_maps(id,source,data,created) VALUES('prepared-real','x','{}','2026-01-01T00:00:00Z')`)
	s.mu.Unlock()
	s.SweepPrepJobRows()
	var orphan, real int
	s.mu.Lock()
	_ = s.db.QueryRow(`SELECT count(*) FROM offline_maps WHERE id='prep-orphan'`).Scan(&orphan)
	_ = s.db.QueryRow(`SELECT count(*) FROM offline_maps WHERE id='prepared-real'`).Scan(&real)
	s.mu.Unlock()
	if orphan != 0 || real != 1 {
		t.Fatalf("orphan %d real %d", orphan, real)
	}
}

// TestAreaOfRegionOrdering pins the smallest-covering-extract preference that
// keeps a Slovenian preparation on the 315 MB Slovenia extract rather than the
// multi-GB Europe extract.
func TestAreaOfRegionOrdering(t *testing.T) {
	poly := func(w, s, e, n float64) json.RawMessage {
		ring := [][]float64{{w, s}, {e, s}, {e, n}, {w, n}, {w, s}}
		return mustJSON(map[string]any{"type": "Polygon", "coordinates": []any{ring}})
	}
	small := regionFeature{Geometry: poly(13, 45, 17, 47)}
	large := regionFeature{Geometry: poly(-10, 35, 40, 70)}
	if areaOfRegion(small) >= areaOfRegion(large) {
		t.Fatalf("small %v large %v", areaOfRegion(small), areaOfRegion(large))
	}
}

func TestPreparationRegionUnion(t *testing.T) {
	left := json.RawMessage(`{"type":"Polygon","coordinates":[[[-2,-2],[0,-2],[0,2],[-2,2],[-2,-2]]]}`)
	right := json.RawMessage(`{"type":"MultiPolygon","coordinates":[[[[0,-2],[2,-2],[2,2],[0,2],[0,-2]]]]}`)
	hole := json.RawMessage(`{"type":"Polygon","coordinates":[[[0,-2],[2,-2],[2,2],[0,2],[0,-2]],[[0.2,-0.1],[0.2,0.1],[0.4,0.1],[0.4,-0.1],[0.2,-0.1]]]}`)
	gap := json.RawMessage(`{"type":"Polygon","coordinates":[[[0.01,-2],[2,-2],[2,2],[0.01,2],[0.01,-2]]]}`)
	b := [4]float64{-1, -1, 1, 1}
	if !footprintsCoverPair(left, right, b) {
		t.Fatal("shared border must cover the envelope")
	}
	if footprintsCoverAvailablePair(left, right, b, [2][4]float64{{-1, -1, -0.01, 1}, {0, -1, 1, 1}}) {
		t.Fatal("acquired PBF bounds cannot leave a gap through catalogue coverage")
	}
	full := json.RawMessage(`{"type":"Polygon","coordinates":[[[-2,-2],[2,-2],[2,2],[-2,2],[-2,-2]]]}`)
	diagonal := json.RawMessage(`{"type":"Polygon","coordinates":[[[-2,-1],[2,1],[2,2],[-2,2],[-2,-1]]]}`)
	if footprintsCoverAvailablePair(full, diagonal, b, [2][4]float64{{-1, -1, 1, 0}, {-1, -1, 1, 1}}) {
		t.Fatal("a diagonal crossing another source's header bounds leaves an uncovered wedge")
	}
	if footprintsCoverPair(left, hole, b) || footprintsCoverPair(left, gap, b) {
		t.Fatal("claimed complete coverage through a hole or gap")
	}
	if footprintsCoverPair(left, json.RawMessage(`{"type":"LineString","coordinates":[[0,0],[1,1]]}`), b) {
		t.Fatal("accepted unsupported geometry")
	}
	regions := []preparedRegion{{feature: regionFeature{Geometry: left}, address: "left", bytes: 8}, {feature: regionFeature{Geometry: right}, address: "right", bytes: 10}, {covers: true, address: "parent", bytes: maxRegionalBytes + 1}}
	picked, err := selectPreparationRegions(regions, b)
	if err != nil || len(picked) != 2 || picked[0].address != "left" {
		t.Fatalf("pair selection %v %v", picked, err)
	}
	regions[2].bytes = 80
	regions[2].cached = &pbfCacheEntry{Bytes: 80}
	picked, err = selectPreparationRegions(regions, b)
	if err != nil || len(picked) != 1 || picked[0].address != "parent" {
		t.Fatalf("verified parent selection %v %v", picked, err)
	}
}

func TestPreparationRegionalObjectConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, a, b string
		bad        bool
	}{
		{"same", "n1 v1 dV x1 y1\nw1 v1 dV Nn1\n", "n1 v1 dV x1 y1\nn2 v1 dV x2 y1\n", false},
		{"version", "n1 v1 dV x1 y1\n", "n1 v2 dV x1 y1\n", true},
		{"content", "n1 v1 dV x1 y1\n", "n1 v1 dV x2 y1\n", true},
		{"tombstone", "n1 v1 dV x1 y1\n", "n2 v2 dD x y\n", true},
		{"unsorted", "n2 v1 dV x1 y1\nn1 v1 dV x2 y1\n", "n3 v1 dV x2 y1\n", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			err := mergeRegionalOPL(context.Background(), strings.NewReader(tc.a), strings.NewReader(tc.b), &out)
			if (err != nil) != tc.bad {
				t.Fatalf("merge %v: %s", err, out.String())
			}
			if !tc.bad && out.String() != "n1 v1 dV x1 y1\nn2 v1 dV x2 y1\nw1 v1 dV Nn1\n" {
				t.Fatal(out.String())
			}
		})
	}
}

func issue113Pack(t *testing.T) string {
	t.Helper()
	pack := os.Getenv("GNSS_ISSUE113_PACK")
	if pack == "" {
		t.Skip("set GNSS_ISSUE113_PACK to the verified preparation pack directory")
	}
	return pack
}

func TestPreparationRegionalBoundaryPack(t *testing.T) {
	pack := issue113Pack(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	work := t.TempDir()
	left := "n1 v1 dV x-0.7 y0\nn3 v1 dV x-0.1 y-0.1\nn5 v1 dV x-0.1 y0.1\nw10 v1 dV Thighway=primary Nn1,n2\nw11 v1 dV Nn3,n4,n6\nr20 v1 dV Ttype=multipolygon,natural=water Mw11@outer,w12@outer\n"
	right := "n2 v1 dV x0.7 y0\nn4 v1 dV x0.1 y-0.1\nn6 v1 dV x0.1 y0.1\nw10 v1 dV Thighway=primary Nn1,n2\nw12 v1 dV Nn6,n5,n3\nr20 v1 dV Ttype=multipolygon,natural=water Mw11@outer,w12@outer\n"
	makePBF := func(stem, data, sequence string) preparedRegion {
		t.Helper()
		input, output := filepath.Join(work, stem+".opl"), filepath.Join(work, stem+".osm.pbf")
		if err := os.WriteFile(input, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := runPack(ctx, pack, "osmium", "cat", input, "--output-header=osmosis_replication_base_url=https://example.test/global/", "--output-header=osmosis_replication_timestamp=2026-12-09T00:00:00Z", "--output-header=osmosis_replication_sequence_number="+sequence, "-o", output); err != nil {
			t.Fatal(err)
		}
		return preparedRegion{file: output}
	}
	regions := []preparedRegion{makePBF("west", left, "42"), makePBF("east", right, "42")}
	if err := prepareRegionalPair(ctx, pack, regions, [4]float64{-0.2, -0.2, 0.2, 0.2}, work, func(string) {}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(work, "all.geojsonseq"))
	if err != nil || !bytes.Contains(b, []byte(`"LineString"`)) || !bytes.Contains(b, []byte(`"natural":"water"`)) || !bytes.Contains(b, []byte(`"Polygon"`)) {
		t.Fatalf("crossing way or seam relation lost: %s (%v)", b, err)
	}
	if !bytes.Contains(b, []byte(`[-0.22,0.0],[0.22,0.0]`)) {
		t.Fatal("boundary way did not clip at the full outer envelope")
	}
	bands, err := classifyBands(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	mvt, err := tileVector(ctx, pack, work, bands, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	product, err := ingestVectorDir(mvt)
	if err != nil || len(product.tiles) == 0 {
		t.Fatalf("boundary tile validation: %v", err)
	}
	t.Logf("complete boundary geometry, %d validated tiles: %s", len(product.tiles), b)
	regions[1] = makePBF("different", right, "43")
	if _, err := checkRegionalSnapshot(regions); err == nil {
		t.Fatal("mixed replication sequences admitted")
	}
}

func TestPreparationCoverBlockValidation(t *testing.T) {
	const size = 2 * worldCoverBlockSize
	for _, tc := range []string{"correct", "ignored", "bad-206", "416", "changed", "missing", "redirect", "truncated"} {
		t.Run(tc, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("If-Match") != `"fixture"` || r.Header.Get("Range") != "bytes=0-262143" {
					t.Errorf("unexpected request %v", r.Header)
				}
				w.Header().Set("ETag", `"fixture"`)
				w.Header().Set("Content-Length", "262144")
				w.Header().Set("Content-Range", "bytes 0-262143/524288")
				switch tc {
				case "ignored":
					w.Header().Set("Content-Length", "524288")
					w.WriteHeader(200)
					return
				case "bad-206":
					w.Header().Set("Content-Range", "bytes 1-262144/524288")
				case "416":
					w.WriteHeader(416)
					return
				case "changed":
					w.Header().Set("ETag", `"new"`)
				case "missing":
					w.Header().Del("ETag")
				case "redirect":
					w.Header().Set("Location", "https://example.invalid/other.tif")
					w.WriteHeader(302)
					return
				case "truncated":
					w.WriteHeader(206)
					_, _ = w.Write([]byte("short"))
					return
				}
				w.WriteHeader(206)
				_, _ = w.Write(make([]byte, worldCoverBlockSize))
			}))
			defer s.Close()
			ctx := context.Background()
			r := coverWindowReader{ctx: ctx, client: mapHTTPClient(ctx, s.Client()), object: coverObject{s.URL, `"fixture"`, size}, cache: t.TempDir(), blocks: map[int64]bool{}}
			b, err := r.block(0)
			if tc == "correct" {
				if err != nil || len(b) != worldCoverBlockSize {
					t.Fatalf("range %d %v", len(b), err)
				}
				s.Close()
				if _, err := r.block(0); err != nil {
					t.Fatalf("cached block could not be reused offline: %v", err)
				}
				files, _ := os.ReadDir(r.cache)
				if err := os.WriteFile(filepath.Join(r.cache, files[0].Name()), make([]byte, worldCoverBlockSize+sha256.Size), 0600); err != nil {
					t.Fatal(err)
				}
				if _, err := r.block(0); err == nil {
					t.Fatal("corrupt block admitted")
				}
			} else if err == nil || (tc == "ignored" && !errors.Is(err, errRasterRangeIgnored)) {
				t.Fatalf("bad response outcome: %v", err)
			}
		})
	}
}

func TestPreparationCoverCancellationAndDiskError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := coverWindowReader{ctx: ctx}
	if _, err := r.block(0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled read: %v", err)
	}
	dir := t.TempDir()
	invalid := filepath.Join(dir, "file")
	if err := os.WriteFile(invalid, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writePreparationCacheFile(invalid, filepath.Join(invalid, "block"), []byte("retained")); err == nil {
		t.Fatal("range accepted without writable block storage")
	}
}

// A sparse but valid WorldCover-shaped COG makes the transfer experiment
// repeatable without acquiring production data. The target uses native class
// bytes, with a nodata class and hard edges inside the retained window.
func makeWorldCoverFixture(t *testing.T, ctx context.Context, pack, dir string) string {
	return makeWorldCoverTileFixture(t, ctx, pack, dir, 87, 30, 12, 12)
}

func makeWorldCoverTileFixture(t *testing.T, ctx context.Context, pack, dir string, west, north, column, row int) string {
	t.Helper()
	rng := rand.New(rand.NewSource(113))
	p := []byte("P5\n512 512\n255\n")
	classes := []byte{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 95, 100}
	for i := 0; i < 512*512; i++ {
		p = append(p, classes[rng.Intn(len(classes))])
	}
	pgm := filepath.Join(dir, "classes.pgm")
	if err := os.WriteFile(pgm, p, 0600); err != nil {
		t.Fatal(err)
	}
	var xml strings.Builder
	fmt.Fprintf(&xml, `<VRTDataset rasterXSize="36000" rasterYSize="36000"><SRS>EPSG:4326</SRS><GeoTransform>%d,0.00008333333333333333,0,%d,0,-0.00008333333333333333</GeoTransform><VRTRasterBand dataType="Byte" band="1"><NoDataValue>0</NoDataValue>`, west, north)
	for y := row; y < row+8; y++ {
		for x := column; x < column+8; x++ {
			fmt.Fprintf(&xml, `<SimpleSource><SourceFilename relativeToVRT="1">classes.pgm</SourceFilename><SourceBand>1</SourceBand><SrcRect xOff="0" yOff="0" xSize="512" ySize="512"/><DstRect xOff="%d" yOff="%d" xSize="512" ySize="512"/></SimpleSource>`, x*512, y*512)
		}
	}
	xml.WriteString(`</VRTRasterBand></VRTDataset>`)
	vrt := filepath.Join(dir, "classes.vrt")
	if err := os.WriteFile(vrt, []byte(xml.String()), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "reference.tif")
	if err := runPack(ctx, pack, "gdal_translate", "-of", "COG", "-co", "BLOCKSIZE=512", "-co", "SPARSE_OK=YES", "-co", "OVERVIEWS=NONE", "-co", "COMPRESS=LZW", vrt, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreparationCoverWindowPack(t *testing.T) {
	pack := issue113Pack(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	full := makeWorldCoverFixture(t, ctx, pack, dir)
	body, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	var interrupt atomic.Bool
	var read atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"worldcover-fixture-v1"`)
		if r.Method == http.MethodGet && interrupt.Load() && read.Load() > 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodGet {
			start, end, ok := localCoverRange(r.Header.Get("Range"), int64(len(body)))
			if !ok {
				t.Errorf("unexpected unbounded publisher read: %v", r.Header)
				return
			}
			read.Add(end - start + 1)
		}
		http.ServeContent(w, r, "reference.tif", time.Time{}, bytes.NewReader(body))
	}))
	defer srv.Close()
	store, err := Open(filepath.Join(dir, "map.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	job, _, err := store.beginPreparationTransfer(preparationRequest{Lat: 29.3, Lon: 87.7, RadiusM: 1000, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{s: store, id: job, fixed: true})
	client := mapHTTPClient(ctx, srv.Client())
	object, err := identifyCoverObject(ctx, client, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	bounds := [4]float64{87.678, 29.305, 87.702, 29.328}
	tile := [2]int{27, 87}
	measure := func(label, cache string, bounds [4]float64, fail bool) int64 {
		t.Helper()
		if err := os.MkdirAll(cache, 0700); err != nil {
			t.Fatal(err)
		}
		before, _ := store.transferState(job)
		output := filepath.Join(dir, label+".tif")
		r := coverWindowReader{ctx: ctx, client: client, object: object, cache: cache, blocks: map[int64]bool{}}
		started := time.Now()
		err := r.crop(pack, output, bounds, tile)
		elapsed := time.Since(started)
		after, _ := store.transferState(job)
		n := after.Received - before.Received
		if fail {
			if err == nil {
				t.Fatal("simulated interrupted input was accepted")
			}
			return n
		}
		if err != nil {
			t.Fatal(err)
		}
		ref := filepath.Join(dir, label+"-full.tif")
		if err := cropWorldCover(ctx, pack, full, ref, bounds, tile); err != nil {
			t.Fatal(err)
		}
		a, _ := os.ReadFile(output)
		b, _ := os.ReadFile(ref)
		if !bytes.Equal(a, b) {
			t.Fatal("window and full-reference output differ")
		}
		t.Logf(`{"case":%q,"application_body_bytes":%d,"reused_cached_block_bytes":%d,"source_block_bytes_required":%d,"output_bytes":%d,"full_source_bytes":%d,"window_elapsed_ms":%d}`, label, n, r.reused, r.bytes, len(a), len(body), elapsed.Milliseconds())
		if label == "cold" {
			productBounds := [4]float64{bounds[0] + 0.011, bounds[1] + 0.011, bounds[2] - 0.011, bounds[3] - 0.011}
			prep := func(name, input string) (*admittedProduct, string) {
				stage := filepath.Join(dir, name)
				if err := os.MkdirAll(stage, 0700); err != nil {
					t.Fatal(err)
				}
				product, err := landcoverProduct(ctx, pack, stage, []string{input}, productBounds, func(string) {})
				if err != nil {
					t.Fatal(err)
				}
				return product, stage
			}
			window, stage := prep("window-product", output)
			reference, _ := prep("reference-product", ref)
			if window.setHash != reference.setHash || window.bounds != reference.bounds {
				t.Fatal("land-cover product differs between ranged and full source")
			}
			if dest := os.Getenv("GNSS_ISSUE113_COVER_PNG"); dest != "" {
				if err := runPack(ctx, pack, "gdal_translate", "-of", "PNG", filepath.Join(stage, "wc_rgba.tif"), dest); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("land-cover tile set %s (%d tiles)", window.setHash, len(window.tiles))
		}
		return n
	}
	cache := filepath.Join(dir, "cache")
	cold := measure("cold", cache, bounds, false)
	if cold <= 0 || cold >= int64(len(body)) {
		t.Fatalf("cold transfer %d for %d-byte source", cold, len(body))
	}
	if warm := measure("warm", cache, bounds, false); warm != 0 {
		t.Fatalf("warm read %d bytes", warm)
	}
	near := bounds
	near[0] += 0.012
	near[2] += 0.012
	if got := measure("nearby", cache, near, false); got >= cold {
		t.Fatalf("nearby transferred %d of %d cold", got, cold)
	}
	interrupt.Store(true)
	read.Store(0)
	retryCache := filepath.Join(dir, "retry-cache")
	partial := measure("interrupted", retryCache, bounds, true)
	interrupt.Store(false)
	resumed := measure("resumed", retryCache, bounds, false)
	t.Logf(`{"interrupted_body_bytes":%d,"resumed_body_bytes":%d}`, partial, resumed)
	if partial <= 0 || resumed >= cold || partial+resumed != cold {
		t.Fatalf("interruption %d resumed %d cold %d", partial, resumed, cold)
	}
}

func TestPreparationNumericNativeEnvelope(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"N59E009.hgt", "N59E010.hgt"} {
		path := filepath.Join(dir, name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		row := make([]byte, 3601*2)
		for col := 0; col < 3601; col++ {
			v := int16(-23)
			if name == "N59E010.hgt" {
				v = 1234
			}
			if col == 120 {
				v = -32768
			}
			binary.BigEndian.PutUint16(row[col*2:], uint16(v))
		}
		for y := 0; y < 3601; y++ {
			if _, err := file.Write(row); err != nil {
				t.Fatal(err)
			}
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	for _, radius := range []float64{1000, 5000, 10000, 20000} {
		plan, err := planCircle(mapCircle{Lat: 59.5, Lon: 10, Radius: radius})
		if err != nil || plan.Unsupported != "" {
			t.Fatalf("plan: %v %s", err, plan.Unsupported)
		}
		payload, err := assembleElevationGrid(ctx, paths, plan.Bounds, map[string]bool{"elevation": true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		g, data, err := decodeTerrainPayload(payload)
		if err != nil {
			t.Fatal(err)
		}
		check := func(lon float64, want int16) {
			t.Helper()
			x := int(math.Round((lon - g.Bounds[0]) * 3600))
			if x < 0 || x >= g.Columns {
				return
			}
			y := int(math.Round((g.Bounds[3] - 59.5) * 3600))
			got := int16(binary.BigEndian.Uint16(data[2*(y*g.Columns+x):]))
			if got != want {
				t.Fatalf("lon %g: got %d want %d", lon, got, want)
			}
		}
		check(10-1.0/3600, -23)
		check(10, 1234)
		check(10+120.0/3600, -32768)
		t.Logf(`{"radius_m":%g,"columns":%d,"rows":%d,"native_int16_bytes":%d,"gterr_bytes":%d,"datum":%q}`, radius, g.Columns, g.Rows, len(data), len(payload), g.Datum)
		if radius == 20000 {
			if g.Columns <= 2048 {
				t.Fatalf("former boundary not crossed: %d", g.Columns)
			}
			path, size, _ := buildV2Package(t, dir, smallV2Fixture(), func(p *mapPackageV2, entries map[string]string) {
				file := filepath.Join(dir, "terrain.gterrain")
				if err := os.WriteFile(file, payload, 0600); err != nil {
					t.Fatal(err)
				}
				entries["terrain.gterrain"] = file
				p.Enhanced.Products[productGterr] = enhancedProduct{SHA: shaMap(payload), Bytes: len(payload)}
				p.Enhanced.Revision = enhancedRevision(p.Enhanced.Products)
				p.Assets = append(p.Assets, mapPackageAssetV2{"terrain.gterrain", productGterr, shaMap(payload), len(payload)})
			})
			store := enhancedStore(t)
			m, e := importFile(t, store, path, size)
			if e != nil {
				t.Fatal(e)
			}
			export, e := os.CreateTemp(dir, "export-*.zip")
			if e != nil {
				t.Fatal(e)
			}
			defer export.Close()
			if e = store.exportMapPackage(ctx, m.ID, export); e != nil {
				t.Fatal(e)
			}
			st, e := export.Stat()
			if e != nil {
				t.Fatal(e)
			}
			restored := enhancedStore(t)
			rm, e := importFile(t, restored, export.Name(), st.Size())
			if e != nil {
				t.Fatal(e)
			}
			res := httptest.NewRecorder()
			restored.LocalHandler(nil).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/local/maps/"+rm.ID+"/terrain?format=gterrain", nil))
			if res.Code != 200 || !bytes.Equal(res.Body.Bytes(), payload) || res.Header().Get("X-Presentation-Asset") != shaMap(payload) {
				t.Fatalf("numeric round trip or pin failed: HTTP %d", res.Code)
			}
			if dest := os.Getenv("GNSS_ISSUE113_TERRAIN_OUT"); dest != "" {
				if err := os.WriteFile(dest, payload, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestPreparationApprovalPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	in := preparationRequest{Lat: 42, Lon: 1, RadiusM: 1000, ApprovedBytes: 1000}
	id, _, err := s.beginPreparationTransfer(in)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.changeTransfer(id, func(t *mapTransfer) error { t.Received = 700; t.Charged = 700; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SweepPrepJobRows()
	in.ApprovedBytes = testMapAllowance
	again, state, err := s.beginPreparationTransfer(in)
	if err != nil || again != id || state.Received != 700 || state.Charged != 700 || state.Allowance != 1000 {
		t.Fatalf("Retry replaced the ledger: %s %+v %v", again, state, err)
	}
	if maps, err := s.listMaps(); err != nil || len(maps) != 0 {
		t.Fatalf("pending map visible: %v %v", maps, err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(make([]byte, 400)) }))
	defer srv.Close()
	ctx := context.WithValue(context.Background(), mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	response, err := mapHTTPClient(ctx, srv.Client()).Get(srv.URL)
	if response != nil {
		response.Body.Close()
	}
	if err == nil || errors.Is(err, errMapConsent) {
		t.Fatalf("expected hard refusal, got %v", err)
	}
	state, err = s.transferState(id)
	if err != nil || state.Received != 700 || state.Required != 0 {
		t.Fatalf("failed transfer changed ledger: %+v %v", state, err)
	}
}

// worldCoverFixtureTransport substitutes one immutable publisher object and
// can reject all external calls after it has populated the production cache.
type worldCoverFixtureTransport struct {
	srv     *httptest.Server
	calls   int
	offline bool
}

func (r *worldCoverFixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.calls++
	if r.offline {
		return nil, errors.New("test publisher offline")
	}
	copy := req.Clone(req.Context())
	copy.URL.Scheme = "http"
	copy.URL.Host = strings.TrimPrefix(r.srv.URL, "http://")
	return r.srv.Client().Transport.RoundTrip(copy)
}

func TestPreparationCoverCacheOffline(t *testing.T) {
	pack := issue113Pack(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	full := makeWorldCoverFixture(t, ctx, pack, dir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"cover-snapshot"`)
		http.ServeFile(w, r, full)
	}))
	defer srv.Close()
	transport := &worldCoverFixtureTransport{srv: srv}
	p := &mapProvider{client: &http.Client{Transport: transport}}
	path := filepath.Join(dir, "command.sqlite")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	bounds := [4]float64{87.681, 29.311, 87.700, 29.326}
	acquire := func(s *Store) ([]byte, []string, error) {
		files, provenance, err := s.acquireWorldCover(ctx, p, pack, dir, bounds, func(string) {})
		if err != nil {
			return nil, nil, err
		}
		b, err := os.ReadFile(files[0])
		return b, provenance, err
	}
	want, wantProvenance, err := acquire(s)
	if err != nil || transport.calls == 0 {
		t.Fatalf("cold acquisition: %v", err)
	}
	s.Close()
	s, e = Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	transport.offline = true
	transport.calls = 0
	checkEstimate := func() {
		t.Helper()
		tiles, cached, n, err := s.estimateWorldCover(ctx, mapHTTPClient(ctx, p.client), pack, bounds)
		if err != nil || tiles != 1 || cached != 1 || n != 0 || transport.calls != 0 {
			t.Fatalf("offline estimate: tiles=%d cached=%d bytes=%d external=%d err=%v", tiles, cached, n, transport.calls, err)
		}
	}
	checkEstimate()
	got, provenance, err := acquire(s)
	if err != nil || !bytes.Equal(got, want) || strings.Join(wantProvenance, " ") != strings.Join(provenance, " ") || transport.calls != 0 {
		t.Fatalf("offline after restart: byte match=%t provenance=%v external=%d err=%v", bytes.Equal(got, want), provenance, transport.calls, err)
	}
	c := worldCoverCache(path+".map-cache", [2]int{27, 87})
	object, err := c.loadObject()
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(c.blocks(), shaMap([]byte(fmt.Sprintf("%s\n%s\n%d\n%d", object.address, object.etag, object.size, 0))))
	saved, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := append([]byte(nil), saved...)
	corrupt[len(corrupt)-1] ^= 1
	if err := os.WriteFile(first, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acquire(s); !errors.Is(err, errCoverBlockUnavailable) {
		t.Fatalf("corrupt block: %v", err)
	}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acquire(s); !errors.Is(err, errCoverBlockUnavailable) {
		t.Fatalf("missing block: %v", err)
	}
	if _, _, _, err := s.estimateWorldCover(ctx, mapHTTPClient(ctx, p.client), pack, bounds); err == nil {
		t.Fatal("incomplete offline cache estimated as usable")
	}

	if err := os.MkdirAll(filepath.Dir(c.legacy()), 0700); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.legacy(), body, 0600); err != nil {
		t.Fatal(err)
	}
	transport.calls = 0
	checkEstimate()
	got, provenance, err = acquire(s)
	if err != nil || !bytes.Equal(got, want) || !strings.Contains(strings.Join(provenance, " "), "publisher version unverified") || transport.calls != 0 {
		t.Fatalf("legacy offline reuse: byte match=%t provenance=%v external=%d err=%v", bytes.Equal(got, want), provenance, transport.calls, err)
	}
	body[len(body)-1] ^= 1
	if err := os.WriteFile(c.legacy(), body, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acquire(s); err == nil || !strings.Contains(err.Error(), "validated legacy land cover file has changed") {
		t.Fatalf("changed legacy file: %v", err)
	}
	if err := os.Remove(c.legacy() + ".sha256"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.legacy(), []byte(strings.Repeat("damaged", 1024)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acquire(s); err == nil {
		t.Fatal("invalid previously unverified legacy TIFF accepted")
	}
}
