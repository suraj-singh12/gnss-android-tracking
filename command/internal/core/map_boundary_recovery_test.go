package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/qedus/osmpbf/OSMPBF"
	"google.golang.org/protobuf/proto"
)

func boundaryFixture(t *testing.T, i int, stamp int64) string {
	n := clipNodeBase + int64(i*2)
	x := int64(888100000 + i*100000)
	return clipFixturePBF(t, [][3]int64{{n, x, 273810000}, {n + 1, x + 100000, 273850000}}, []clipFixtureWay{{clipWayBase + int64(i), []int64{n, n + 1}, []string{"highway", "track", "name", fmt.Sprintf("Road %d", i)}}}, nil, func(h *pb.HeaderBlock) {
		h.OsmosisReplicationBaseUrl = proto.String(fmt.Sprintf("https://download.geofabrik.de/fixture/%d", i))
		h.OsmosisReplicationTimestamp = proto.Int64(stamp)
		h.OsmosisReplicationSequenceNumber = proto.Int64(77 + int64(i))
		h.Bbox = &pb.HeaderBBox{Left: proto.Int64(88e9), Bottom: proto.Int64(26e9), Right: proto.Int64(90e9), Top: proto.Int64(29e9)}
	})
}

func boundaryBox(w, s, e, n float64) json.RawMessage {
	return mustJSON(map[string]any{"type": "Polygon", "coordinates": [][][2]float64{{{w, s}, {e, s}, {e, n}, {w, n}, {w, s}}}})
}

func threeSources(t *testing.T) []preparedRegion {
	var sources []preparedRegion
	for i, g := range []json.RawMessage{boundaryBox(88, 26, 88.9, 27.4), boundaryBox(88, 27.4, 90, 29), boundaryBox(88.9, 26, 90, 27.4)} {
		sources = append(sources, preparedRegion{feature: regionFeature{Geometry: g}, file: boundaryFixture(t, i, 1797800000), bytes: 110_566_441})
	}
	return sources
}

func TestMapThreeRegionPlanningAndIntegrity(t *testing.T) {
	r := threeSources(t)
	for _, c := range []mapCircle{{27.383, 88.817, 20000}, {27.37681, 88.77247, 20000}} {
		plan, err := planCircle(c)
		if err != nil {
			t.Fatal(err)
		}
		b := regionalEnvelope(plan.Bounds)
		picked, err := selectPreparationRegions(r, b)
		if err != nil || len(picked) != 3 {
			t.Fatalf("three-region selection %v: %v", c, err)
		}
		if _, err = checkRegionalSnapshot(picked); err != nil {
			t.Fatal(err)
		}
		geometries := []json.RawMessage{r[0].feature.Geometry, r[1].feature.Geometry, r[2].feature.Geometry}
		if footprintsCoverAvailable(geometries, b, [][4]float64{b, b, {88.92, 26, 90, 29}}) {
			t.Fatal("gap in third extract ignored")
		}
		expensive := append([]preparedRegion(nil), r...)
		expensive[2].bytes = maxRegionalBytes - r[0].bytes - r[1].bytes + 1
		if _, err = selectPreparationRegions(expensive, b); err == nil {
			t.Fatal("admitted a three-source plan with overflowing byte counters")
		}
	}
	r[2].file = boundaryFixture(t, 2, 1797800001)
	if _, err := checkRegionalSnapshot(r); err == nil {
		t.Fatal("mixed third snapshot admitted")
	}
	if _, err := matchingStreams([]regionalStream{{"https://example.org/1", 9, 1}, {"https://example.org/2", 9, 2}, {"https://example.org/1", 9, 3}}); err == nil {
		t.Fatal("non-adjacent same-stream mismatch")
	}
	for _, conflict := range []bool{false, true} {
		a := "n13400000000 v1 dV x88 y27\n"
		b := "n13400000001 v1 dV x89 y27\n"
		c := a + b
		if conflict {
			c = strings.Replace(c, "v1", "v2", 1)
		}
		var out bytes.Buffer
		err := mergeRegionalStreams(context.Background(), []io.Reader{strings.NewReader(a), strings.NewReader(b), strings.NewReader(c)}, &out)
		if conflict != (err != nil) || (!conflict && out.String() != a+b) {
			t.Fatalf("third stream: %q %v", out.String(), err)
		}
	}
}

func TestMapThreeRegionNativePack(t *testing.T) {
	pack := issue113Pack(t)
	work := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	plan, err := planCircle(mapCircle{27.383, 88.817, 20000})
	if err != nil {
		t.Fatal(err)
	}
	if err = prepareRegionalPair(ctx, pack, threeSources(t), plan.Bounds, work, func(string) {}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(work, "all.geojsonseq"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if !bytes.Contains(data, []byte(fmt.Sprintf("Road %d", i))) {
			t.Fatalf("missing source %d: %s", i, data)
		}
	}
	bands, err := classifyBands(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := tileVector(ctx, pack, work, bands, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	v, err := ingestVectorDir(dir)
	if err != nil || len(v.tiles) == 0 {
		t.Fatalf("three-source native validation: %v", err)
	}
	t.Logf("%d repaired and verified vector tiles", len(v.tiles))
}

func TestMapLegacyBoundaryOfflineOverpass(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprint("mixed=", mixed), func(t *testing.T) {
			s := extensionStore(t)
			var gets atomic.Int32
			files := map[string][]byte{}
			stamp := int64(1797800000)
			for i := range 2 {
				if i == 1 && mixed {
					stamp++
				}
				b, err := os.ReadFile(boundaryFixture(t, i, stamp))
				if err != nil {
					t.Fatal(err)
				}
				files[fmt.Sprintf("/%d.osm.pbf", i)] = b
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/overpass":
					http.Error(w, "offline", 502)
				case "/2.osm.pbf":
					if r.Method != "HEAD" {
						t.Error("oversized parent requested")
					}
					w.Header().Set("Content-Length", "1000000001")
				case "/index":
					var features []regionFeature
					for i, g := range []json.RawMessage{boundaryBox(88, 26, 90, 27.41), boundaryBox(88, 27.41, 90, 29), boundaryBox(87, 25, 91, 30)} {
						f := regionFeature{Geometry: g}
						f.Properties.URLs = map[string]string{"pbf": fmt.Sprintf("http://%s/%d.osm.pbf", r.Host, i)}
						features = append(features, f)
					}
					json.NewEncoder(w).Encode(map[string]any{"features": features})
				default:
					if r.Method == "GET" {
						gets.Add(1)
					}
					http.ServeContent(w, r, "region.osm.pbf", time.Time{}, bytes.NewReader(files[r.URL.Path]))
				}
			}))
			defer server.Close()
			p := newMapProvider()
			p.client = server.Client()
			p.catalog, p.overpass = server.URL+"/index", server.URL+"/overpass"
			p.areaTestInterval = 5 * time.Millisecond
			m, err := s.createMapJob(mapCircle{27.383, 88.817, 5000}, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			if err = s.approveMapTransfer(m.ID, testMapAllowance); err != nil {
				t.Fatal(err)
			}
			run := func() legacyJobState {
				j := &legacyJob{state: legacyJobState{ID: m.ID}}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				s.runLegacyJob(ctx, p, j, m.ID)
				return j.snapshot()
			}
			st := run()
			if st.BasicChunksTotal != 6 || gets.Load() != 2 {
				t.Fatalf("unexpected requests %d: %+v", gets.Load(), st)
			}
			if mixed {
				if st.Stage != acquireStageFailed || st.BasicChunksReady != 3 || !strings.Contains(st.Error, "snapshot") {
					t.Fatalf("expected three independent areas, got %+v", st)
				}
			} else {
				if st.Stage != acquireStageComplete || st.BasicChunksReady != 6 {
					t.Fatalf("boundary coverage incomplete %+v", st)
				}
				var sources int
				if err = s.db.QueryRow("SELECT json_array_length(vector,'$.sources') FROM offline_map_chunks WHERE map_id=? AND chunk_key='1332_411'", m.ID).Scan(&sources); err != nil || sources != 2 {
					t.Fatalf("missing dual provenance: %d %v", sources, err)
				}
				if again := run(); again.Stage != acquireStageComplete || gets.Load() != 2 {
					t.Fatalf("warm repeat fetched regional inputs: %+v", again)
				}
			}
		})
	}
}

func TestMapPublicationOwnership(t *testing.T) {
	s := extensionStore(t)
	s.SetEnhancedMapEnabled(true)
	ctx := context.Background()
	req := preparationRequest{Lat: 27.383, Lon: 88.817, RadiusM: 1000, ApprovedBytes: testMapAllowance}
	legacy, err := s.createMapJob(req.circle(), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	job, _, err := s.beginPreparationTransfer(req)
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]*admittedProduct{productVector: sampleVectorProduct(t, "map")}
	publish := func(prev string, final bool) string {
		m, err := s.publishPreparedMapRevision(ctx, job, prev, "same name", enhancedStyleV1, v, nil, nil, nil, "OSM", mustJSON(req.circle()), final)
		if err != nil {
			t.Fatal(err)
		}
		return m.ID
	}
	first := publish("", false)
	if _, err = s.db.Exec("INSERT INTO offline_map_pins VALUES(?,?,?,?)", first, "pinned", "recording", "now"); err != nil {
		t.Fatal(err)
	}
	v[productDEM] = sampleDEMProduct(t)
	last := publish(first, true)
	maps, err := s.listMaps()
	if err != nil || len(maps) != 2 || maps[0].ID != last || maps[1].ID != legacy.ID {
		t.Fatalf("expected independent Legacy and one Enhanced entry: %+v %v", maps, err)
	}
	if _, err = s.readEnhanced(ctx, first); err != nil {
		t.Fatal("lost immutable revision", err)
	}
	if _, err = s.db.Exec("UPDATE offline_map_tiles SET data=zeroblob(length(data)) WHERE map_id=?", first); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err = s.loadPublishedProducts(ctx, first); err == nil {
		t.Fatal("damaged bytes accepted using stored hashes")
	}
}

func TestMapWrongDatasetCompletePartial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"current"`)
		fmt.Fprint(w, "correct")
	}))
	defer server.Close()
	file := filepath.Join(t.TempDir(), "region.partial")
	if err := os.WriteFile(file, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := partialRecord{URL: server.URL + "/other.osm.pbf", ETag: `"old"`, Total: 5}
	if err := os.WriteFile(file+".json", mustJSON(rec), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err := resumableFetch(context.Background(), server.Client(), server.URL+"/wanted.osm.pbf", file, 1024, time.Second, "test", regionalRedirect, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "correct" {
		t.Fatal("wrong region reused", err)
	}
}

func TestMapPreviewOwnershipAndLegacyAdoption(t *testing.T) {
	s := extensionStore(t)
	s.SetEnhancedMapEnabled(true)
	ctx := context.Background()
	req := preparationRequest{Lat: 27.383, Lon: 88.817, RadiusM: 1000, ApprovedBytes: testMapAllowance}
	plan, err := planCircle(req.circle())
	if err != nil {
		t.Fatal(err)
	}
	job, _, err := s.beginPreparationTransfer(req)
	if err != nil {
		t.Fatal(err)
	}
	id := canonicalLegacyMapID(req.circle())
	chunk := plan.Chunks[0]
	raw := mustJSON(map[string]any{"type": "FeatureCollection", "features": []any{}, "requested_bounds": chunk.Bounds, "acquisition": "complete"})
	if err = s.publishBasicChunk(ctx, plan, id, true, 62, chunk.Key, raw, chunkEvidence{Status: "complete", Bytes: len(raw)}, prepJobState{ID: job}); err != nil {
		t.Fatal(err)
	}
	check := func(count int, visible string) {
		t.Helper()
		maps, err := s.listMaps()
		if err != nil || len(maps) != count || count == 1 && maps[0].ID != visible {
			t.Fatalf("unexpected library %+v %v", maps, err)
		}
	}
	check(1, id)
	products := map[string]*admittedProduct{productVector: sampleVectorProduct(t, "preview")}
	vec, err := s.publishPreparedMapRevision(ctx, job, id, "test", enhancedStyleV1, products, nil, nil, nil, "OSM", mustJSON(req.circle()), false)
	if err != nil {
		t.Fatal(err)
	}
	check(1, vec.ID)
	if _, err = s.createMapJob(req.circle(), nil, true); err != nil {
		t.Fatal(err)
	}
	check(2, "")
	products[productDEM] = sampleDEMProduct(t)
	full, err := s.publishPreparedMapRevision(ctx, job, vec.ID, "test", enhancedStyleV1, products, nil, nil, nil, "OSM", mustJSON(req.circle()), true)
	if err != nil {
		t.Fatal(err)
	}
	check(2, "")
	if _, err = s.db.Exec("UPDATE offline_map_tiles SET data=zeroblob(length(data)) WHERE product='dem' AND map_id=?", full.ID); err != nil {
		t.Fatal(err)
	}
	kept, _, _, _, err := s.loadPublishedProducts(ctx, full.ID)
	if err != nil || kept[productVector] == nil || kept[productDEM] != nil {
		t.Fatalf("damaged optional product lost reusable vectors: %v", err)
	}
	restored, err := s.publishPreparedMapRevision(ctx, job, full.ID, "test", enhancedStyleV1, products, nil, nil, nil, "OSM", mustJSON(req.circle()), true)
	if err != nil || restored.ID != full.ID {
		t.Fatal("recovery changed identity", err)
	}
	kept, _, _, _, err = s.loadPublishedProducts(ctx, full.ID)
	if err != nil || kept[productDEM] == nil {
		t.Fatal("damaged product still missing after verified republication", err)
	}
}

func TestMapBoundaryPartialSizeOnRetry(t *testing.T) {
	for _, tc := range []struct {
		name, tag, object                     string
		total, probe, wantSize, wantRemaining int64
	}{
		{"retained", `"same"`, "east", 100, 0, 100, 60},
		{"matched", `"same"`, "east", 100, 100, 100, 60},
		{"changed", `"same"`, "east", 100, 120, 120, 120},
		{"weak", `W/"weak"`, "east", 100, 0, 0, 0},
		{"foreign", `"same"`, "other", 100, 0, 0, 0},
		{"large", `"same"`, "east", 1_725_209_808, 0, 1_725_209_808, 1_725_209_768},
		{"oversize", `"same"`, "east", maxRegionalBytes + 1, 0, 0, 0},
		{"overCombinedLimit", `"same"`, "east", maxRegionalBytes, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := extensionStore(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/index" {
					var features []regionFeature
					for i, name := range []string{"east", "west"} {
						f := regionFeature{Geometry: boundaryBox(88+float64(i), 26, 89+float64(i), 29)}
						f.Properties.URLs = map[string]string{"pbf": fmt.Sprintf("http://%s/%s-latest.osm.pbf", r.Host, name)}
						features = append(features, f)
					}
					json.NewEncoder(w).Encode(map[string]any{"features": features})
					return
				}
				if r.Method != "HEAD" {
					t.Error("planning transferred an archive")
					return
				}
				if r.URL.Path == "/east-latest.osm.pbf" {
					if tc.probe == 0 {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					w.Header().Set("Content-Length", fmt.Sprint(tc.probe))
				} else {
					w.Header().Set("Content-Length", "150")
				}
			}))
			defer srv.Close()
			p := newMapProvider()
			p.catalog, p.client = srv.URL+"/index", srv.Client()
			dir := filepath.Join(s.path+".map-cache", "pbf")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "east-latest.osm.pbf.partial")
			rec := partialRecord{URL: srv.URL + "/" + tc.object + "-261221.osm.pbf", ETag: tc.tag, Total: tc.total}
			if err := os.WriteFile(file, make([]byte, 40), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file+".json", mustJSON(rec), 0600); err != nil {
				t.Fatal(err)
			}
			plan, err := s.planPreparationRegions(context.Background(), p, [4]float64{88.95, 27.3, 89.05, 27.4})
			if tc.wantSize == 0 {
				if err == nil || len(plan) != 0 {
					t.Fatalf("unsafe plan admitted: %+v", plan)
				}
				return
			}
			if err != nil || len(plan) != 2 {
				t.Fatalf("expected both regions: %v %+v", err, plan)
			}
			for _, r := range plan {
				if strings.HasSuffix(r.address, "/east-latest.osm.pbf") {
					if r.bytes != tc.wantSize || r.remaining() != tc.wantRemaining {
						t.Fatalf("size %d, remaining %d", r.bytes, r.remaining())
					}
					return
				}
			}
			t.Fatal("retained region missing")
		})
	}
}

func TestMapBoundaryRedirectProbeBudget(t *testing.T) {
	for _, tc := range []struct {
		name          string
		approved      bool
		parent, limit time.Duration
	}{
		{"preview", false, time.Minute, 2500 * time.Millisecond},
		{"acquisition", true, time.Minute, 10 * time.Second},
		{"earlier cancellation", true, time.Second, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), tc.parent)
			defer cancel()
			if tc.approved {
				ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{})
			}
			var calls int
			var first time.Time
			p := newMapProvider()
			p.client = &http.Client{Transport: fixtureTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				end, ok := r.Context().Deadline()
				if !ok || r.Method != http.MethodHead {
					t.Fatal("unbounded or non-HEAD probe")
				}
				if calls == 1 {
					first = end
					if d := time.Until(end); d > tc.limit || d < tc.limit-500*time.Millisecond {
						t.Fatalf("got %s probe, want %s", d, tc.limit)
					}
					return &http.Response{StatusCode: http.StatusTemporaryRedirect, Header: http.Header{"Location": []string{"https://download.geofabrik.de/asia/bhutan/bhutan-261221.osm.pbf"}}, Body: http.NoBody}, nil
				}
				if !first.Equal(end) {
					t.Fatal("redirect renewed the probe deadline")
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: 23651552, Body: http.NoBody}, nil
			})}
			if n := preparationRegionSize(ctx, p, "https://download.geofabrik.de/asia/bhutan/bhutan-latest.osm.pbf"); n != 23651552 || calls != 2 {
				t.Fatalf("got %d bytes from %d probes", n, calls)
			}
		})
	}
}
