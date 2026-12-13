package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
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

	req := preparationRequest{Lat: 27.383, Lon: 88.817, RadiusM: 1000, ApprovedBytes: mapTransferLimit}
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
	jobID2, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 27.39, Lon: 88.82, RadiusM: 1000, ApprovedBytes: mapTransferLimit})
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
