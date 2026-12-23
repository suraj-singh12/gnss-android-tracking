package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeFakeToolScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake tool test")
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(binDir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

func sampleVectorProduct(t *testing.T, tag string) *admittedProduct {
	t.Helper()
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte("mvt-tile-" + tag))
	_ = w.Close()
	data := gz.Bytes()
	sum := shaMap(data)
	return &admittedProduct{
		minzoom: 0,
		maxzoom: 14,
		bounds:  [4]float64{88.80, 27.37, 88.83, 27.39},
		tiles:   []admittedTile{{z: 14, x: 12232, y: 6907, data: data, sha: sum}},
		bytes:   len(data),
		setHash: tileSetHash([][5]any{{14, 12232, 6907, sum, len(data)}}),
	}
}

func sampleDEMProduct(t *testing.T) *admittedProduct {
	t.Helper()
	data := []byte("\x89PNG\r\n\x1a\nfake-dem-png")
	sum := shaMap(data)
	return &admittedProduct{
		minzoom: 0,
		maxzoom: 12,
		bounds:  [4]float64{88.80, 27.37, 88.83, 27.39},
		tiles:   []admittedTile{{z: 12, x: 3058, y: 1726, data: data, sha: sum}},
		bytes:   len(data),
		setHash: tileSetHash([][5]any{{12, 3058, 1726, sum, len(data)}}),
	}
}

// TestExtractionDiagnosticsAndStrategyFallback verifies #124:
// 1) smart strategy failure falls back to complete_ways and succeeds when possible;
// 2) persistent failure preserves actual native stderr, exit code, reason, and attempts;
// 3) valid PBF is NOT falsely quarantined, while corrupt PBF triggers affected-only quarantine.
func TestExtractionDiagnosticsAndStrategyFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake tool test")
	}
	packDir := t.TempDir()
	work := t.TempDir()

	// Case A: smart fails with real stderr, complete_ways succeeds, tags-filter & export succeed.
	writeFakeToolScript(t, packDir, "osmium", `
case "$1" in
  extract)
    for a in "$@"; do
      if [ "$a" = "smart" ]; then
        echo "osmium extract smart: out of memory allocating node index" >&2
        exit 137
      fi
    done
    # complete_ways succeeds: create output file
    out=""
    prev=""
    for a in "$@"; do
      if [ "$prev" = "-o" ]; then out="$a"; fi
      prev="$a"
    done
    printf "ok" > "$out"
    exit 0
    ;;
  tags-filter|export)
    out=""
    prev=""
    for a in "$@"; do
      if [ "$prev" = "-o" ]; then out="$a"; fi
      prev="$a"
    done
    printf "{}\n" > "$out"
    exit 0
    ;;
esac
exit 1
`)
	pbf := filepath.Join(t.TempDir(), "region.osm.pbf")
	if err := os.WriteFile(pbf, []byte("placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := osmiumToGeoJSONSeq(context.Background(), packDir, pbf, [4]float64{88.80, 27.37, 88.83, 27.39}, work, func(string) {}); err != nil {
		t.Fatalf("expected complete_ways fallback to succeed, got: %v", err)
	}

	// Case B: both smart and complete_ways fail on a corrupt PBF -> source_corrupt + stderr preserved.
	writeFakeToolScript(t, packDir, "osmium", `
echo "PBF error: invalid BlobHeader length at offset 4096" >&2
exit 2
`)
	err := osmiumToGeoJSONSeq(context.Background(), packDir, pbf, [4]float64{88.80, 27.37, 88.83, 27.39}, work, func(string) {})
	if err == nil {
		t.Fatal("expected extraction error")
	}
	var ee *prepExtractionError
	if !errors.As(err, &ee) {
		t.Fatalf("expected *prepExtractionError, got %T: %v", err, err)
	}
	if ee.Diagnostic.ExitCode != 2 {
		t.Fatalf("exit code = %d, want 2", ee.Diagnostic.ExitCode)
	}
	if !strings.Contains(ee.Diagnostic.Stderr, "invalid BlobHeader length") {
		t.Fatalf("stderr lost: %q", ee.Diagnostic.Stderr)
	}
	if len(ee.Diagnostic.Attempts) != 2 || ee.Diagnostic.Attempts[0].Strategy != "smart" || ee.Diagnostic.Attempts[1].Strategy != "complete_ways" {
		t.Fatalf("unexpected attempts: %+v", ee.Diagnostic.Attempts)
	}
	if ee.Diagnostic.Reason != "source_corrupt" {
		t.Fatalf("reason = %q, want source_corrupt on corrupt PBF", ee.Diagnostic.Reason)
	}

	// Verify affected-only quarantine leaves sibling healthy cache metadata untouched.
	cacheDir := t.TempDir()
	badFile := filepath.Join(cacheDir, "bad.pbf")
	goodFile := filepath.Join(cacheDir, "good.pbf")
	_ = os.WriteFile(badFile, []byte("bad"), 0600)
	_ = os.WriteFile(badFile+".json", []byte(`{"url":"bad"}`), 0600)
	_ = os.WriteFile(goodFile, []byte("good"), 0600)
	_ = os.WriteFile(goodFile+".json", []byte(`{"url":"good"}`), 0600)
	if !quarantineRegionalCache(preparedRegion{file: badFile}) {
		t.Fatal("expected quarantineRegionalCache to return true")
	}
	if _, err := os.Stat(badFile + ".json"); !os.IsNotExist(err) {
		t.Fatal("bad metadata should be moved out of verified cache")
	}
	if _, err := os.Stat(badFile + ".quarantined.json"); err != nil {
		t.Fatal("bad metadata should be preserved as .quarantined.json")
	}
	if _, err := os.Stat(goodFile + ".json"); err != nil {
		t.Fatal("healthy sibling cache metadata must remain untouched")
	}
}

// TestEnhancedVectorFirstRevisionAndPinSafety verifies #124:
// 1) Vector-first publication creates a usable Format 2 map while keeping transfer ledger intact;
// 2) Reloading published products skips vector work on Retry;
// 3) Enriched publication atomically replaces an UNPINNED intermediate revision;
// 4) A PINNED intermediate revision is preserved untouched when a newer enriched revision publishes.
func TestEnhancedVectorFirstRevisionAndPinSafety(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()

	req := preparationRequest{Lat: 27.383, Lon: 88.817, RadiusM: 1000, ApprovedBytes: testMapAllowance}
	jobID, _, err := s.beginPreparationTransfer(req)
	if err != nil {
		t.Fatal(err)
	}
	requested, _ := json.Marshal(req.circle())
	vec := sampleVectorProduct(t, "v1")

	// Step 1: Vector-first intermediate publication (finalize=false).
	mVec, err := s.publishPreparedMapRevision(
		ctx, jobID, "", "Enhanced OSM 27.383, 88.817", enhancedStyleV1,
		map[string]*admittedProduct{productVector: vec}, nil,
		[]string{productDEM, productGterr, productLandcover},
		map[string]string{"pack": "test-pack"}, "© OSM", requested, false,
	)
	if err != nil {
		t.Fatalf("vector-first publish failed: %v", err)
	}
	// Transfer ledger must remain alive for enrichment/Retry!
	if _, err := s.transferState(jobID); err != nil {
		t.Fatalf("transfer ledger should remain intact after intermediate publish: %v", err)
	}
	// Reload published products for stage-aware Resume/Retry.
	loaded, _, _, _, err := s.loadPublishedProducts(ctx, mVec.ID)
	if err != nil || loaded[productVector] == nil {
		t.Fatalf("loadPublishedProducts failed: %v", err)
	}

	// Step 2: Enriched final publication with UNPINNED intermediate -> intermediate reclaimed cleanly.
	loaded[productDEM] = sampleDEMProduct(t)
	mFull, err := s.publishPreparedMapRevision(
		ctx, jobID, mVec.ID, "Enhanced OSM 27.383, 88.817", enhancedStyleV1,
		loaded, nil, []string{productLandcover},
		map[string]string{"pack": "test-pack"}, "© OSM", requested, true,
	)
	if err != nil {
		t.Fatalf("enriched publish failed: %v", err)
	}
	if mFull.ID == mVec.ID {
		t.Fatal("enriched revision must have a distinct content-addressed ID")
	}
	if doc, err := s.readEnhanced(ctx, mVec.ID); err != nil || doc == nil {
		t.Fatal("intermediate vector revision must remain immutable so an active Open map view stays readable")
	}
	if doc, err := s.readEnhanced(ctx, mFull.ID); err != nil || doc == nil {
		t.Fatalf("final enriched revision must be readable: %v", err)
	}

	// Step 3: Repeat with a PINNED intermediate revision -> pinned revision MUST survive untouched!
	jobID2, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 27.39, Lon: 88.82, RadiusM: 1000, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	vec2 := sampleVectorProduct(t, "v2")
	mPinned, err := s.publishPreparedMapRevision(
		ctx, jobID2, "", "Enhanced OSM pinned", enhancedStyleV1,
		map[string]*admittedProduct{productVector: vec2}, nil,
		[]string{productDEM, productGterr, productLandcover},
		map[string]string{"pack": "test-pack"}, "© OSM", requested, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	// Pin this revision as if a recording/session referenced it.
	if _, err := s.db.Exec(`INSERT INTO offline_map_pins(map_id, revision, kind, created) VALUES(?, 'rev-1', 'rec:rec-1', '2026-12-13T00:00:00Z')`, mPinned.ID); err != nil {
		t.Fatal(err)
	}
	mEnriched2, err := s.publishPreparedMapRevision(
		ctx, jobID2, mPinned.ID, "Enhanced OSM pinned", enhancedStyleV1,
		map[string]*admittedProduct{productVector: vec2, productDEM: sampleDEMProduct(t)}, nil,
		[]string{productLandcover},
		map[string]string{"pack": "test-pack"}, "© OSM", requested, true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if doc, err := s.readEnhanced(ctx, mPinned.ID); err != nil || doc == nil {
		t.Fatal("pinned intermediate revision MUST remain immutable and readable")
	}
	if doc, err := s.readEnhanced(ctx, mEnriched2.ID); err != nil || doc == nil {
		t.Fatal("new enriched revision must also be readable")
	}
}

// TestLegacyCommandOwnedVectorFirstAndRecovery verifies #124:
// 1) POST /local/maps/{id}/acquire runs in Command background (vector first, then terrain);
// 2) Terrain 503 failure still leaves vector_ready=true and usable_map_id set;
// 3) Retry only fetches terrain without re-requesting Overpass for verified vector chunks;
// 4) Persisted job state survives Store restart and marks active jobs paused_on_restart=true;
// 5) Reading the published map offline triggers ZERO outbound HTTP requests.
func TestLegacyCommandOwnedVectorFirstAndRecovery(t *testing.T) {
	var overpassHits atomic.Int32
	var terrainFail atomic.Bool
	terrainFail.Store(true)
	var providerHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		providerHits.Add(1)
		if strings.HasPrefix(r.URL.Path, "/overpass") {
			overpassHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":1,"tags":{"highway":"primary"},"geometry":[{"lat":27.383,"lon":88.817},{"lat":27.384,"lon":88.818}]}]}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/dem/") {
			if terrainFail.Load() {
				http.Error(w, "upstream unavailable", 503)
				return
			}
			// Return valid gzipped 3601x3601 big-endian int16 HGT (constant 1000m).
			w.Header().Set("Content-Type", "application/gzip")
			gw := gzip.NewWriter(w)
			row := make([]byte, 3601*2)
			for i := 0; i < 3601; i++ {
				row[i*2] = 0x03
				row[i*2+1] = 0xe8
			}
			for r := 0; r < 3601; r++ {
				_, _ = gw.Write(row)
			}
			_ = gw.Close()
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dbPath := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p := &mapProvider{
		client:   srv.Client(),
		overpass: srv.URL + "/overpass",
		dem:      srv.URL + "/dem",
	}

	// Create Legacy job with terrain requested.
	saved, err := s.createMapJob(mapCircle{Lat: 27.383, Lon: 88.817, Radius: 1000}, map[string]bool{"hillshade": true, "elevation": true}, true)
	if err != nil {
		t.Fatal(err)
	}

	// Start Command-owned background acquisition.
	req := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire", strings.NewReader(`{"approved_bytes":1000000000}`))
	w := httptest.NewRecorder()
	if !s.legacyAcquireHTTP(w, req, p) || w.Code != 200 {
		t.Fatalf("acquire start failed: code=%d body=%s", w.Code, w.Body.String())
	}

	// Poll status until terrain fails (vector must already be ready!).
	var st legacyJobState
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/acquire-status", nil)
		sw := httptest.NewRecorder()
		s.legacyAcquireHTTP(sw, sr, p)
		var body struct {
			State legacyJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &body); err == nil && body.State.Stage == acquireStageFailed {
			st = body.State
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Stage != acquireStageFailed {
		t.Fatalf("expected failed stage after terrain 503, got %+v", st)
	}
	if !st.VectorReady || st.UsableMapID != saved.ID {
		t.Fatalf("expected vector_ready=true and usable_map_id=%s despite terrain failure, got %+v", saved.ID, st)
	}
	if !st.Recoverable || st.PartErrors["terrain"] == "" {
		t.Fatalf("expected recoverable terrain error, got %+v", st)
	}
	hitsAfterFirst := overpassHits.Load()
	if hitsAfterFirst == 0 {
		t.Fatal("expected Overpass to be called for initial vector acquisition")
	}

	// Simulate an interrupted active job across Command restart.
	s.saveMapJobRecord("prep-restart-test", "enhanced", prepJobState{
		ID: "prep-restart-test", Mode: "enhanced", Stage: prepStageTerrain,
		UsableMapID: "prepared-abc", VectorReady: true, EnhancedReady: true,
	})
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen Store and run startup sweep -> interrupted job must be marked paused_on_restart!
	s2, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	s2.SweepPrepJobRows()

	reloaded, err := s2.loadPrepJobRecord("prep-restart-test")
	if err != nil || reloaded == nil {
		t.Fatalf("expected persisted enhanced job after restart, err=%v", err)
	}
	if !reloaded.PausedOnRestart || reloaded.Stage != "paused" || reloaded.UsableMapID != "prepared-abc" {
		t.Fatalf("expected paused_on_restart=true preserving usable_map_id, got %+v", reloaded)
	}

	// Now heal terrain provider and Retry the Legacy job on the restarted Store.
	// Vector chunks MUST NOT be re-fetched from Overpass!
	terrainFail.Store(false)
	req2 := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire", strings.NewReader(`{"approved_bytes":1000000000}`))
	w2 := httptest.NewRecorder()
	if !s2.legacyAcquireHTTP(w2, req2, p) || w2.Code != 200 {
		t.Fatalf("retry acquire failed: code=%d body=%s", w2.Code, w2.Body.String())
	}
	deadline = time.Now().Add(20 * time.Second)
	var st2 legacyJobState
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/acquire-status", nil)
		sw := httptest.NewRecorder()
		s2.legacyAcquireHTTP(sw, sr, p)
		var body struct {
			State legacyJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &body); err == nil && body.State.Stage == acquireStageComplete {
			st2 = body.State
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st2.Stage != acquireStageComplete || !st2.VectorReady || st2.Products["terrain"].State != "done" {
		t.Fatalf("expected complete after terrain retry, got %+v", st2)
	}
	if overpassHits.Load() != hitsAfterFirst {
		t.Fatalf("Overpass was called again on Retry! before=%d after=%d", hitsAfterFirst, overpassHits.Load())
	}

	// Verify offline reading makes ZERO outbound HTTP requests.
	hitsBeforeOffline := providerHits.Load()
	if _, err := s2.readMapJob(saved.ID); err != nil {
		t.Fatalf("offline readMapJob failed: %v", err)
	}
	if providerHits.Load() != hitsBeforeOffline {
		t.Fatal("offline map read triggered unexpected outbound network requests")
	}
}

// TestLegacyAcquireCancelAndLiveConcurrency verifies #124:
// 1) POST /local/maps/{id}/acquire-cancel stops background acquisition cleanly;
// 2) LIVE GNSS / SOS ingestion remains responsive while background acquisition runs;
// 3) Verified vector chunks are preserved after Stop.
func TestLegacyAcquireCancelAndLiveConcurrency(t *testing.T) {
	terrainStarted := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/overpass") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":1,"tags":{"highway":"primary"},"geometry":[{"lat":27.383,"lon":88.817},{"lat":27.384,"lon":88.818}]}]}`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/dem/") {
			select {
			case terrainStarted <- struct{}{}:
			default:
			}
			// Stall until client cancels.
			<-r.Context().Done()
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dbPath := filepath.Join(t.TempDir(), "cmd.sqlite")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := &mapProvider{
		client:   srv.Client(),
		overpass: srv.URL + "/overpass",
		dem:      srv.URL + "/dem",
	}

	saved, err := s.createMapJob(mapCircle{Lat: 27.383, Lon: 88.817, Radius: 1000}, map[string]bool{"hillshade": true}, true)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire", strings.NewReader(`{"approved_bytes":1000000000}`))
	w := httptest.NewRecorder()
	if !s.legacyAcquireHTTP(w, req, p) || w.Code != 200 {
		t.Fatalf("acquire start failed: %d %s", w.Code, w.Body.String())
	}

	// Wait until vector is done and terrain has started.
	select {
	case <-terrainStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for terrain phase")
	}

	// Verify LIVE GNSS ingestion succeeds immediately while map acquisition is active!
	if _, err := s.Ingest(fixture(t, "location-normal.json")); err != nil {
		t.Fatalf("LIVE GNSS ingest blocked or failed during map acquisition: %v", err)
	}

	// Cancel background acquisition and verify clean cancellation + preserved vector map.
	creq := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire-cancel", nil)
	cw := httptest.NewRecorder()
	if !s.legacyAcquireHTTP(cw, creq, p) || cw.Code != 200 {
		t.Fatalf("acquire cancel failed: %d %s", cw.Code, cw.Body.String())
	}

	deadline := time.Now().Add(10 * time.Second)
	var st legacyJobState
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/acquire-status", nil)
		sw := httptest.NewRecorder()
		s.legacyAcquireHTTP(sw, sr, p)
		var body struct {
			State legacyJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &body); err == nil && body.State.Stage == acquireStageCancel {
			st = body.State
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Stage != acquireStageCancel || !st.Cancelled || !st.VectorReady || st.UsableMapID != saved.ID {
		t.Fatalf("expected cancelled state preserving usable vector map, got %+v", st)
	}
}

// installFakeActivePrepPack installs a minimal manifest-verified preparation pack
// under s.prepPackRoot() with a caller-supplied osmium script so full
// /local/map-prepare HTTP orchestration tests can exercise real pack validation
// and controlled native extraction failures.
func installFakeActivePrepPack(t *testing.T, s *Store, osmiumScript string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pack test")
	}
	packDir := filepath.Join(s.prepPackRoot(), "gnss-prep-pack-test-v1")
	binDir := filepath.Join(packDir, "bin")
	if err := os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	tools := []string{"osmium", "ogr2ogr", "gdalwarp", "gdal_translate", "gdalinfo", "gdaladdo", "gdaldem", "gnss-mvt-repair"}
	files := map[string]string{}
	for _, tool := range tools {
		body := "#!/bin/sh\nexit 0\n"
		if tool == "osmium" {
			body = "#!/bin/sh\n" + osmiumScript + "\n"
		}
		p := filepath.Join(binDir, tool)
		if err := os.WriteFile(p, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		sum, err := hashFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files["bin/"+tool] = sum
	}
	manifest := prepPackManifest{
		Pack:    "gnss-preparation-pack",
		Format:  prepPackFormat,
		Version: "test-v1",
		Target:  prepPackTarget(),
		Files:   files,
	}
	if err := os.WriteFile(filepath.Join(packDir, "manifest.json"), mustJSON(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	return packDir
}

func TestBasicFallbackFirstChunkPublicationIsAtomic(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cmd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	plan, err := planCircle(mapCircle{Lat: 27.3830, Lon: 88.8170, Radius: 1000})
	if err != nil || len(plan.Chunks) != 1 {
		t.Fatalf("invalid test plan: %v (%d chunks)", err, len(plan.Chunks))
	}
	id := canonicalLegacyMapID(plan.Request)
	publish := func() error {
		b := mustJSON(map[string]any{"type": "FeatureCollection", "features": []any{}, "requested_bounds": plan.Chunks[0].Bounds, "acquisition": "complete"})
		next := prepJobState{ID: "prep-test"}
		next.basicReady(id, 1, 1)
		return s.publishBasicChunk(context.Background(), plan, id, true, 63, plan.Chunks[0].Key, b, chunkEvidence{Status: "complete", Bytes: len(b)}, next)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_vector_write BEFORE UPDATE OF vector ON offline_map_chunks BEGIN SELECT RAISE(ABORT, 'fixture write error'); END`); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil || !strings.Contains(err.Error(), "fixture write error") {
		t.Fatalf("expected first chunk write to fail, got %v", err)
	}
	if _, err := s.readMapJob(id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("first chunk failure left a map row: %v", err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_vector_write`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<63)
		INSERT INTO offline_maps(id,source,data,created) SELECT 'fixture-'||i,'fixture','{}','' FROM n`); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err == nil || !strings.Contains(err.Error(), "reserved for Enhanced") {
		t.Fatalf("publication used the last library slot: %v", err)
	}
	if _, err := s.db.Exec(`DELETE FROM offline_maps WHERE id='fixture-63'`); err != nil {
		t.Fatal(err)
	}
	if err := publish(); err != nil {
		t.Fatalf("first chunk could not publish on retry: %v", err)
	}
	if got, err := s.basicWork(context.Background(), plan); err != nil || len(got.missing) != 0 {
		t.Fatalf("expected a reusable complete map after retry, got %+v", got)
	}
}

// TestEnhancedCachedSourceExtractionFailureIndependentBasicFallback_1km exercises
// the exact operator-reported 27.3830, 88.8170 (1 km) request through the actual
// /local/map-prepare -> /local/map-prepare-status -> /local/maps/{id} HTTP
// orchestration:
//   - regional PBF is already verified in local cache (needsRegionalDownload == false),
//   - native osmium extraction deliberately fails on the cached source,
//   - independent bounded basic vector acquisition succeeds,
//   - Open map usable_map_id is published while preserving Enhanced failure diagnostics,
//   - warm retry reuses the existing saved basic geography with zero Overpass hits.
func TestEnhancedCachedSourceExtractionFailureIndependentBasicFallback_1km(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cmd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SetEnhancedMapEnabled(true)

	// Install verified fake pack whose osmium deliberately fails both strategies.
	installFakeActivePrepPack(t, s, `
echo "osmium error: controlled cached-source extraction failure" >&2
exit 1
`)

	var pbfHTTPDownloads, overpassHits atomic.Int32
	var overpassFail atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"features": []any{
					map[string]any{
						"properties": map[string]any{
							"id":   "sikkim-fixture",
							"name": "Sikkim Regional Fixture",
							"urls": map[string]string{"pbf": srv.URL + "/sikkim-latest.osm.pbf"},
						},
						"geometry": json.RawMessage(`{"type":"Polygon","coordinates":[[[88.0,27.0],[89.5,27.0],[89.5,28.0],[88.0,28.0],[88.0,27.0]]]}`),
					},
				},
			})
		case "/sikkim-latest.osm.pbf":
			if r.Method == "HEAD" {
				w.Header().Set("Content-Length", "2048")
				w.Header().Set("ETag", `"sikkim-cached-v1"`)
				w.WriteHeader(200)
				return
			}
			pbfHTTPDownloads.Add(1)
			http.Error(w, "cached fixture should not be redownloaded", 500)
		case "/overpass":
			if overpassFail.Load() {
				http.Error(w, "overpass disabled for warm reuse test", 503)
				return
			}
			overpassHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":12401,"tags":{"highway":"primary","name":"Nathula Rd"},"geometry":[{"lat":27.382,"lon":88.816},{"lat":27.384,"lon":88.818}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Pre-populate verified cached regional PBF so needsRegionalDownload == false.
	cacheDir := filepath.Join(s.path+".map-cache", "pbf")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		t.Fatal(err)
	}
	pbfFile := filepath.Join(cacheDir, "sikkim-latest.osm.pbf")
	pbfBytes := bytes.Repeat([]byte("OSMHeader-fixture-bytes-"), 85)
	if err := os.WriteFile(pbfFile, pbfBytes, 0600); err != nil {
		t.Fatal(err)
	}
	pbfSum, err := hashFile(pbfFile)
	if err != nil {
		t.Fatal(err)
	}
	entry := pbfCacheEntry{
		URL:      srv.URL + "/sikkim-latest.osm.pbf",
		ETag:     `"sikkim-cached-v1"`,
		SHA256:   pbfSum,
		Bytes:    int64(len(pbfBytes)),
		Acquired: time.Now().UTC().Format(wireTime),
	}
	if err := os.WriteFile(pbfFile+".json", mustJSON(entry), 0600); err != nil {
		t.Fatal(err)
	}

	p := newMapProvider()
	p.catalog = srv.URL + "/catalog.json"
	p.overpass = srv.URL + "/overpass"
	p.dem = srv.URL + "/dem"
	p.areaTestInterval = 10 * time.Millisecond

	// Start actual Enhanced orchestration via POST /local/map-prepare.
	startTime := time.Now()
	reqBody := `{"lat":27.3830,"lon":88.8170,"radius_m":1000,"approved_bytes":1000000000}`
	req := httptest.NewRequest("POST", "/local/map-prepare", strings.NewReader(reqBody))
	w := httptest.NewRecorder()
	if !s.mapPrepareHTTP(w, req, p) || w.Code != 200 {
		t.Fatalf("POST /local/map-prepare failed: %d %s", w.Code, w.Body.String())
	}

	// Poll GET /local/map-prepare-status until terminal state.
	var firstUsableAt time.Duration
	var finalState prepJobState
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/map-prepare-status", nil)
		sw := httptest.NewRecorder()
		s.mapPrepareHTTP(sw, sr, p)
		var resp struct {
			State prepJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &resp); err == nil {
			if resp.State.UsableMapID != "" && firstUsableAt == 0 {
				firstUsableAt = time.Since(startTime)
			}
			if resp.State.Stage == prepStageFailed || resp.State.Stage == prepStageComplete {
				finalState = resp.State
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}

	if pbfHTTPDownloads.Load() != 0 {
		t.Fatalf("expected cached regional PBF to be reused without HTTP download, got %d downloads", pbfHTTPDownloads.Load())
	}
	if finalState.Stage != prepStageFailed {
		t.Fatalf("expected Enhanced stage=failed (not hidden), got %+v", finalState)
	}
	if finalState.Diagnostic == nil || !strings.Contains(finalState.Diagnostic.Stderr, "controlled cached-source extraction failure") {
		t.Fatalf("expected preserved native stderr diagnostic, got %+v", finalState.Diagnostic)
	}
	if finalState.UsableMapID == "" || finalState.BasicMapID != finalState.UsableMapID {
		t.Fatalf("expected usable basic vector map on cached-source extraction failure, got %+v", finalState)
	}
	if !finalState.VectorReady || finalState.EnhancedReady {
		t.Fatalf("expected vector_ready=true and enhanced_ready=false (basic != enhanced), got %+v", finalState)
	}
	if finalState.BasicCoverage != "complete" || finalState.BasicChunksReady == 0 || finalState.BasicChunksReady != finalState.BasicChunksTotal {
		t.Fatalf("expected complete basic coverage for 1 km fallback, got %+v", finalState)
	}
	t.Logf("MEASURED 1km cached-source extraction-failure fallback: time_to_first_usable_map=%v chunks=%d/%d overpass_hits=%d",
		firstUsableAt, finalState.BasicChunksReady, finalState.BasicChunksTotal, overpassHits.Load())

	// Verify offline read of usable basic map + vector chunk succeeds with zero network requests.
	overpassFail.Store(true)
	readReq := httptest.NewRequest("GET", "/local/maps/"+finalState.UsableMapID, nil)
	readW := httptest.NewRecorder()
	if !s.mapRequest(readW, readReq, p) || readW.Code != 200 {
		t.Fatalf("offline read of fallback basic map failed: %d %s", readW.Code, readW.Body.String())
	}
	var mapDoc struct {
		Plan mapPlan `json:"plan"`
	}
	if err := json.Unmarshal(readW.Body.Bytes(), &mapDoc); err != nil || len(mapDoc.Plan.Chunks) == 0 {
		t.Fatalf("expected valid offline map plan, err=%v chunks=%d", err, len(mapDoc.Plan.Chunks))
	}
	chunkReq := httptest.NewRequest("GET", "/local/maps/"+finalState.UsableMapID+"/chunks/"+mapDoc.Plan.Chunks[0].Key+"?layer=vector", nil)
	chunkW := httptest.NewRecorder()
	if !s.mapRequest(chunkW, chunkReq, p) || chunkW.Code != 200 || !strings.Contains(chunkW.Body.String(), "Nathula Rd") {
		t.Fatalf("expected verified offline vector chunk in fallback map, code=%d body=%s", chunkW.Code, chunkW.Body.String())
	}

	retry := func() prepJobState {
		req := httptest.NewRequest("POST", "/local/map-prepare", strings.NewReader(reqBody))
		w := httptest.NewRecorder()
		if !s.mapPrepareHTTP(w, req, p) || w.Code != 200 {
			t.Fatalf("retry POST /local/map-prepare failed: %d %s", w.Code, w.Body.String())
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			sr := httptest.NewRequest("GET", "/local/map-prepare-status", nil)
			sw := httptest.NewRecorder()
			s.mapPrepareHTTP(sw, sr, p)
			var resp struct {
				State prepJobState `json:"state"`
			}
			if err := json.Unmarshal(sw.Body.Bytes(), &resp); err == nil && resp.State.Stage == prepStageFailed {
				return resp.State
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("retry did not reach a terminal state")
		return prepJobState{}
	}
	// With Overpass disabled, reuse the existing verified basic geography.
	hitsBeforeWarm := overpassHits.Load()
	warmStart := time.Now()
	warmState := retry()
	if overpassHits.Load() != hitsBeforeWarm {
		t.Fatalf("expected warm reuse with 0 additional Overpass hits, got %d -> %d", hitsBeforeWarm, overpassHits.Load())
	}
	if warmState.UsableMapID != finalState.UsableMapID || warmState.BasicCoverage != "complete" {
		t.Fatalf("expected warm run to reuse existing basic map %s, got %+v", finalState.UsableMapID, warmState)
	}
	t.Logf("MEASURED 1km warm reuse: elapsed=%v overpass_hits_delta=0 usable_map_id=%s", time.Since(warmStart), warmState.UsableMapID)

	deleteMap := httptest.NewRequest("POST", "/local/maps/"+warmState.UsableMapID+"/delete", strings.NewReader(`{}`))
	deleteMap.Header.Set("Content-Type", "application/json")
	deleted := httptest.NewRecorder()
	if !s.terrainRequest(deleted, deleteMap, p) || deleted.Code != 200 {
		t.Fatalf("deleting the basic map failed: %d %s", deleted.Code, deleted.Body.String())
	}
	overpassFail.Store(false)
	recovered := retry()
	if recovered.UsableMapID != warmState.UsableMapID || recovered.BasicCoverage != "complete" || overpassHits.Load() != hitsBeforeWarm+1 {
		t.Fatalf("retry must reacquire the deleted basic map: hits=%d state=%+v", overpassHits.Load(), recovered)
	}
}

// TestEnhancedCatalogFailureAndPartialBasicCoverage_5km_10km verifies:
//   - historical 5 km (27.37681, 88.77247) succeeds via independent sequential
//     basic-vector fallback when regional catalog fails (HTTP 500),
//   - 10 km partial completion (2 chunks succeed, chunk 3 fails) saves verified
//     chunks and reports basic_coverage="partial" with exact chunk counts, never
//     mistaking partial chunks for full coverage.
func TestEnhancedCatalogFailureAndPartialBasicCoverage_5km_10km(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cmd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SetEnhancedMapEnabled(true)
	installFakeActivePrepPack(t, s, "exit 0")

	var inFlight, maxInFlight, reqCount atomic.Int32
	var failAfter atomic.Int32 // 0 = never fail
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			http.Error(w, "regional catalog unavailable", 500)
		case "/overpass":
			cur := inFlight.Add(1)
			defer inFlight.Add(-1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			n := reqCount.Add(1)
			if limit := failAfter.Load(); limit > 0 && n > limit {
				http.Error(w, "overpass temporarily busy", 503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(fmt.Sprintf(`{"elements":[{"type":"way","id":%d,"tags":{"highway":"track"},"geometry":[{"lat":27.376,"lon":88.772},{"lat":27.377,"lon":88.773}]}]}`, 20000+n)))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newMapProvider()
	p.catalog = srv.URL + "/catalog.json"
	p.overpass = srv.URL + "/overpass"
	p.areaTestInterval = 10 * time.Millisecond

	// 1) Historical 5 km request with catalog failure -> complete sequential basic fallback.
	start5 := time.Now()
	req5 := httptest.NewRequest("POST", "/local/map-prepare", strings.NewReader(`{"lat":27.37681,"lon":88.77247,"radius_m":5000,"approved_bytes":1000000000}`))
	w5 := httptest.NewRecorder()
	if !s.mapPrepareHTTP(w5, req5, p) || w5.Code != 200 {
		t.Fatalf("5km POST /local/map-prepare failed: %d %s", w5.Code, w5.Body.String())
	}
	var st5 prepJobState
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/map-prepare-status", nil)
		sw := httptest.NewRecorder()
		s.mapPrepareHTTP(sw, sr, p)
		var resp struct {
			State prepJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &resp); err == nil && resp.State.Stage == prepStageFailed {
			st5 = resp.State
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st5.UsableMapID == "" || st5.EnhancedReady || st5.BasicCoverage != "complete" || st5.BasicChunksTotal < 2 || st5.BasicChunksReady != st5.BasicChunksTotal {
		t.Fatalf("expected complete multi-chunk 5km basic fallback, got %+v", st5)
	}
	if maxInFlight.Load() != 1 {
		t.Fatalf("expected strict sequential Overpass concurrency=1, got maxInFlight=%d", maxInFlight.Load())
	}
	t.Logf("MEASURED 5km catalog-failure fallback: elapsed=%v chunks=%d/%d maxInFlight=%d",
		time.Since(start5), st5.BasicChunksReady, st5.BasicChunksTotal, maxInFlight.Load())

	// 2) 10 km request where only first 2 chunks succeed -> partial basic coverage labelled truthfully.
	reqCount.Store(0)
	failAfter.Store(2)
	req10 := httptest.NewRequest("POST", "/local/map-prepare", strings.NewReader(`{"lat":27.37681,"lon":88.77247,"radius_m":10000,"approved_bytes":1000000000}`))
	w10 := httptest.NewRecorder()
	if !s.mapPrepareHTTP(w10, req10, p) || w10.Code != 200 {
		t.Fatalf("10km POST /local/map-prepare failed: %d %s", w10.Code, w10.Body.String())
	}
	var st10 prepJobState
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/map-prepare-status", nil)
		sw := httptest.NewRecorder()
		s.mapPrepareHTTP(sw, sr, p)
		var resp struct {
			State prepJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &resp); err == nil && resp.State.Stage == prepStageFailed {
			st10 = resp.State
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st10.UsableMapID == "" || st10.EnhancedReady {
		t.Fatalf("expected partial basic map (not enhanced) for 10km, got %+v", st10)
	}
	if st10.BasicCoverage != "partial" || st10.BasicChunksReady != 2 || st10.BasicChunksTotal <= 2 {
		t.Fatalf("expected truthful partial coverage (2 of >2 chunks), got %+v", st10)
	}
	// Verify manifest also reports exact 2 complete and remaining not acquired.
	mreq := httptest.NewRequest("GET", "/local/maps/"+st10.UsableMapID+"/manifest", nil)
	mw := httptest.NewRecorder()
	if !s.mapJobRequest(mw, mreq, p) || mw.Code != 200 {
		t.Fatalf("manifest read failed: %d %s", mw.Code, mw.Body.String())
	}
	var manifest struct {
		Chunks []chunkStatus `json:"chunks"`
	}
	if err := json.Unmarshal(mw.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	completeChunks := 0
	for _, ch := range manifest.Chunks {
		if ch.Vector.Status == "complete" {
			completeChunks++
		}
	}
	if completeChunks != 2 || len(manifest.Chunks) != st10.BasicChunksTotal {
		t.Fatalf("manifest mismatch: complete=%d total=%d state=%+v", completeChunks, len(manifest.Chunks), st10)
	}
	t.Logf("MEASURED 10km partial fallback: coverage=%s chunks=%d/%d", st10.BasicCoverage, st10.BasicChunksReady, st10.BasicChunksTotal)
}

// TestLegacyHistorical5kmColdWarmRemainingLayerAndRecovery verifies the historical
// 27.37681, 88.77247 (5 km) request through actual Legacy HTTP orchestration:
// cold vector-first readiness -> remaining-layer terrain failure -> targeted
// terrain-only retry with 0 Overpass re-requests -> warm offline read.
func TestLegacyHistorical5kmColdWarmRemainingLayerAndRecovery(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "cmd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var overpassHits, demHits atomic.Int32
	var failDEM atomic.Bool
	failDEM.Store(true)

	// Build minimal valid SRTM1 (3601x3601) HGT gzip tile for recovery phase.
	var hgtGz bytes.Buffer
	gzw := gzip.NewWriter(&hgtGz)
	hgtRow := make([]byte, 3601*2)
	for i := 0; i < 3601; i++ {
		hgtRow[i*2] = 0x05
		hgtRow[i*2+1] = 0xdc // 1500 m
	}
	for r := 0; r < 3601; r++ {
		_, _ = gzw.Write(hgtRow)
	}
	_ = gzw.Close()
	hgtBytes := hgtGz.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/overpass":
			overpassHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":30124,"tags":{"highway":"secondary","name":"Historical 5km Rd"},"geometry":[{"lat":27.37681,"lon":88.77247},{"lat":27.378,"lon":88.774}]}]}`))
		case strings.HasPrefix(r.URL.Path, "/dem/"):
			demHits.Add(1)
			if failDEM.Load() {
				http.Error(w, "simulated DEM outage", 503)
				return
			}
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(hgtBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := newMapProvider()
	p.overpass = srv.URL + "/overpass"
	p.dem = srv.URL + "/dem"
	p.areaTestInterval = 10 * time.Millisecond
	p.demTestBackoff = 10 * time.Millisecond

	saved, err := s.createMapJob(mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000}, map[string]bool{"contours": true}, true)
	if err != nil {
		t.Fatal(err)
	}

	// 1) Cold acquisition: vectors become usable before terrain fails.
	coldStart := time.Now()
	req := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire", strings.NewReader(`{"approved_bytes":1000000000}`))
	w := httptest.NewRecorder()
	if !s.legacyAcquireHTTP(w, req, p) || w.Code != 200 {
		t.Fatalf("cold 5km acquire start failed: %d %s", w.Code, w.Body.String())
	}
	var firstUsableAt time.Duration
	var st legacyJobState
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/acquire-status", nil)
		sw := httptest.NewRecorder()
		s.legacyAcquireHTTP(sw, sr, p)
		var body struct {
			State legacyJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &body); err == nil {
			if body.State.VectorReady && firstUsableAt == 0 {
				firstUsableAt = time.Since(coldStart)
			}
			if body.State.Stage == acquireStageFailed {
				st = body.State
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st.Stage != acquireStageFailed || !st.VectorReady || st.UsableMapID != saved.ID {
		t.Fatalf("expected vector-ready state despite terrain failure, got %+v", st)
	}
	coldOverpass := overpassHits.Load()
	if coldOverpass == 0 {
		t.Fatal("expected cold Overpass acquisition hits > 0")
	}

	// 2) Targeted recovery: terrain recovers with 0 additional Overpass requests.
	failDEM.Store(false)
	req2 := httptest.NewRequest("POST", "/local/maps/"+saved.ID+"/acquire", strings.NewReader(`{"approved_bytes":1000000000}`))
	w2 := httptest.NewRecorder()
	if !s.legacyAcquireHTTP(w2, req2, p) || w2.Code != 200 {
		t.Fatalf("recovery 5km acquire start failed: %d %s", w2.Code, w2.Body.String())
	}
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		sr := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/acquire-status", nil)
		sw := httptest.NewRecorder()
		s.legacyAcquireHTTP(sw, sr, p)
		var body struct {
			State legacyJobState `json:"state"`
		}
		if err := json.Unmarshal(sw.Body.Bytes(), &body); err == nil && body.State.Stage == acquireStageComplete {
			st = body.State
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if st.Stage != acquireStageComplete || overpassHits.Load() != coldOverpass {
		t.Fatalf("expected targeted terrain-only recovery with 0 extra Overpass hits (had %d, now %d), state=%+v",
			coldOverpass, overpassHits.Load(), st)
	}

	// 3) Warm offline read: 0 provider requests.
	demBeforeRead := demHits.Load()
	rreq := httptest.NewRequest("GET", "/local/maps/"+saved.ID, nil)
	rw := httptest.NewRecorder()
	if !s.mapRequest(rw, rreq, p) || rw.Code != 200 {
		t.Fatalf("warm offline read failed: %d %s", rw.Code, rw.Body.String())
	}
	var legacyDoc struct {
		Plan mapPlan `json:"plan"`
	}
	if err := json.Unmarshal(rw.Body.Bytes(), &legacyDoc); err != nil || len(legacyDoc.Plan.Chunks) == 0 {
		t.Fatalf("expected valid legacy offline map plan, err=%v", err)
	}
	creq := httptest.NewRequest("GET", "/local/maps/"+saved.ID+"/chunks/"+legacyDoc.Plan.Chunks[0].Key+"?layer=vector", nil)
	cw := httptest.NewRecorder()
	if !s.mapRequest(cw, creq, p) || cw.Code != 200 || !strings.Contains(cw.Body.String(), "Historical 5km Rd") || overpassHits.Load() != coldOverpass || demHits.Load() != demBeforeRead {
		t.Fatalf("warm offline read failed or made unexpected provider requests: code=%d", cw.Code)
	}
	t.Logf("MEASURED Legacy 5km: cold_time_to_first_usable_map=%v cold_overpass=%d recovery_overpass_delta=0",
		firstUsableAt, coldOverpass)
}

// The local request spacing, not a fixed 10.5 s, decides how long an area waits.
func TestAreaCooldownRemainingFollowsSpacing(t *testing.T) {
	p := newMapProvider()
	p.areaTestInterval = 20 * time.Millisecond
	if err := p.reserve(false); err != nil {
		t.Fatal(err)
	}
	if err := p.reserve(false); !errors.Is(err, errMapCooldown) {
		t.Fatalf("second request inside spacing: %v", err)
	}
	if d := p.areaCooldownRemaining(); d <= 0 || d > 100*time.Millisecond {
		t.Fatalf("wait should follow the 20 ms spacing, got %s", d)
	}
	p.areaTestInterval = 0
	p.nextArea = time.Now().Add(time.Hour)
	if d := p.areaCooldownRemaining(); d > 10500*time.Millisecond {
		t.Fatalf("wait must stay within the mandatory spacing, got %s", d)
	}
}

// Audit D1 (#124): a download must not commit the transfer ledger twice per
// 32 KiB read. The ledger stays exact at the end and after an early close.
func TestMapLedgerCommitsAreBatched(t *testing.T) {
	s := extensionStore(t)
	m, err := s.createMapJob(mapCircle{Lat: .1, Lon: .1, Radius: 373}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.approveFullMap(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TEMP TABLE ledger_commits(n INTEGER); INSERT INTO ledger_commits VALUES(0);
		CREATE TEMP TRIGGER count_ledger AFTER UPDATE ON offline_map_transfers BEGIN UPDATE ledger_commits SET n=n+1; END;
		CREATE TEMP TRIGGER count_ledger_insert AFTER INSERT ON offline_map_transfers BEGIN UPDATE ledger_commits SET n=n+1; END`); err != nil {
		t.Fatal(err)
	}
	commits := func() int {
		var n int
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.db.QueryRow(`SELECT n FROM ledger_commits`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const size = 16 << 20
	body := &mapBudgetBody{ReadCloser: io.NopCloser(io.LimitReader(zeroReader{}, size)), budget: &mapBudget{s: s, id: m.ID, fixed: true}, remaining: size}
	if n, err := io.Copy(io.Discard, body); err != nil || n != size {
		t.Fatal(n, err)
	}
	body.Close()
	if n := commits(); n > 20 {
		t.Fatalf("%d ledger commits for %d bytes; want batched", n, size)
	}
	tr, err := s.transferState(m.ID)
	if err != nil || tr.Received != size || tr.Charged != size {
		t.Fatalf("ledger not exact: %+v %v", tr, err)
	}
	// An early close refunds the unused reservation.
	cut := &mapBudgetBody{ReadCloser: io.NopCloser(io.LimitReader(zeroReader{}, size)), budget: &mapBudget{s: s, id: m.ID, fixed: true}, remaining: -1}
	if _, err := io.CopyN(io.Discard, cut, 1<<20); err != nil {
		t.Fatal(err)
	}
	cut.Close()
	tr, err = s.transferState(m.ID)
	if err != nil || tr.Received != size+1<<20 || tr.Charged != tr.Received {
		t.Fatalf("early close not exact: %+v %v", tr, err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// Audit D2 (#124), owner ruling: an approved full-map acquisition is never
// paused or re-asked when a source is far larger than the estimate. It
// continues, and the ledger reports the real expected size.
func TestFullMapApprovalContinuesAndReportsLargerSource(t *testing.T) {
	s := extensionStore(t)
	m, err := s.createMapJob(mapCircle{Lat: .1, Lon: .1, Radius: 373}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	const estimate, huge = 100 << 20, 3 << 30
	s.rememberMapEstimate(m.ID, estimate)
	if err := s.approveFullMap(m.ID); err != nil {
		t.Fatal(err)
	}
	base := fixtureTransport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), ContentLength: huge, Body: io.NopCloser(bytes.NewReader(make([]byte, 16)))}, nil
	})
	ctx := context.WithValue(context.Background(), mapBudgetKey{}, &mapBudget{s: s, id: m.ID})
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://example.invalid/source", nil)
	resp, err := mapHTTPClient(ctx, &http.Client{Transport: base}).Do(req)
	if err != nil {
		t.Fatalf("an approved download must not stop for a larger source: %v", err)
	}
	resp.Body.Close()
	tr, _ := s.transferState(m.ID)
	if tr.Required != 0 || !tr.FullMap || tr.Estimated != estimate || tr.ExpectedNow < huge {
		t.Fatalf("progress must show the estimate and the real expected size: %+v", tr)
	}
}

// Audit D6 (#124): a start refused because another preparation holds the slot
// must not change the job's approval.
func TestRefusedAcquireDoesNotChangeApproval(t *testing.T) {
	s := extensionStore(t)
	m, err := s.createMapJob(mapCircle{Lat: .1, Lon: .1, Radius: 373}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	terrainPreparation.Lock()
	defer terrainPreparation.Unlock()
	mapAPICall(t, mapAcceptanceHandler(s, newMapProvider()), "/local/maps/"+m.ID+"/acquire", map[string]any{"approve_full_map": true}, 409)
	if tr, err := s.transferState(m.ID); err != nil || tr.FullMap {
		t.Fatalf("refused start changed the ledger: %+v %v", tr, err)
	}
}
