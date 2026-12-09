package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// countingWriter counts body bytes a test server actually sent.
type countingWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (c countingWriter) Write(b []byte) (int, error) {
	n, err := c.ResponseWriter.Write(b)
	c.n.Add(int64(n))
	return n, err
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

func noRedirect(string, string) (string, error) { return "", nil }

func TestResumableFetchContinuesInterruptedTransfer(t *testing.T) {
	data := randomBytes(t, 600_000)
	var calls atomic.Int32
	var sent atomic.Int64
	var ranges []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range")+" "+r.Header.Get("If-Range"))
		mu.Unlock()
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", "600000")
			w.WriteHeader(200)
			w.Write(data[:200_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // connection lost mid-transfer
		}
		http.ServeContent(countingWriter{w, &sent}, r, "", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	partial := filepath.Join(t.TempDir(), "region.partial")
	if _, _, err := resumableFetch(context.Background(), server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil); err == nil || !strings.Contains(err.Error(), "Retry continues") {
		t.Fatalf("interruption must keep the prefix and say so: %v", err)
	}
	if got := partialBytes(partial); got != 200_000 {
		t.Fatalf("retained prefix %d, want 200000", got)
	}
	_, n, err := resumableFetch(context.Background(), server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	if err != nil || n != int64(len(data)) {
		t.Fatal("resume failed", n, err)
	}
	if sent.Load() != 400_000 {
		t.Fatalf("retry transferred %d bytes, want only the missing 400000", sent.Load())
	}
	if ranges[1] != `bytes=200000- "v1"` {
		t.Fatalf("retry must ask for the missing range guarded by the validator, got %q", ranges[1])
	}
	got, _ := os.ReadFile(partial)
	if !bytes.Equal(got, data) {
		t.Fatal("resumed file differs from the publisher object")
	}
}

func TestResumableFetchRestartsWhenPublisherObjectChanged(t *testing.T) {
	v1, v2 := randomBytes(t, 300_000), randomBytes(t, 280_000)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Content-Length", "300000")
			w.WriteHeader(200)
			w.Write(v1[:100_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("ETag", `"v2"`) // a new daily snapshot: If-Range must not match
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(v2))
	}))
	defer server.Close()
	partial := filepath.Join(t.TempDir(), "region.partial")
	resumableFetch(context.Background(), server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	if _, _, err := resumableFetch(context.Background(), server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(partial)
	if !bytes.Equal(got, v2) {
		t.Fatal("two snapshots were spliced instead of restarting")
	}
}

func TestResumableFetchStallKeepsPrefixAndNoValidatorDiscards(t *testing.T) {
	data := randomBytes(t, 200_000)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/plain" {
			w.Header().Set("Content-Length", "200000")
			w.WriteHeader(200)
			w.Write(data[:50_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Length", "200000")
		w.WriteHeader(200)
		w.Write(data[:80_000])
		w.(http.Flusher).Flush()
		<-release
	}))
	defer server.Close()
	defer close(release)
	dir := t.TempDir()
	partial := filepath.Join(dir, "stall.partial")
	_, _, err := resumableFetch(context.Background(), server.Client(), server.URL+"/stall", partial, 1<<30, 200*time.Millisecond, "test", noRedirect, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "no data for") {
		t.Fatalf("stall must stop the transfer with its reason: %v", err)
	}
	if partialBytes(partial) != 80_000 {
		t.Fatal("stalled prefix not retained", partialBytes(partial))
	}
	plain := filepath.Join(dir, "plain.partial")
	_, _, err = resumableFetch(context.Background(), server.Client(), server.URL+"/plain", plain, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	if err == nil {
		t.Fatal("interruption accepted")
	}
	if _, e := os.Stat(plain); !os.IsNotExist(e) {
		t.Fatal("a prefix without a publisher validator must not be kept for splicing")
	}
}

// The legacy regional fallback no longer discards an interrupted extract: the
// next chunk request continues it and only the missing bytes are transferred.
func TestLegacyRegionalFallbackResumesInterruptedExtract(t *testing.T) {
	s := extensionStore(t)
	data := fixturePBF(t, false)
	var pbfCalls atomic.Int32
	var sent atomic.Int64
	var address string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/overpass":
			w.WriteHeader(502)
		case "/index":
			json.NewEncoder(w).Encode(map[string]any{"features": []any{map[string]any{"properties": map[string]any{"id": "local", "name": "fixture region", "urls": map[string]string{"pbf": address + "/region.osm.pbf"}}, "geometry": json.RawMessage(`{"type":"Polygon","coordinates":[[[0,0],[0.2,0],[0.2,0.2],[0,0.2],[0,0]]]}`)}}})
		case "/region.osm.pbf":
			w.Header().Set("ETag", `"fixture"`)
			if pbfCalls.Add(1) == 1 {
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.WriteHeader(200)
				w.Write(data[:len(data)/2])
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			}
			http.ServeContent(countingWriter{w, &sent}, r, "", time.Time{}, bytes.NewReader(data))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	address = server.URL
	p := newMapProvider()
	p.overpass = address + "/overpass"
	p.catalog = address + "/index"
	p.client = server.Client()
	m, e := s.createMapJob(mapCircle{.1, .1, 373}, nil, true)
	if e != nil {
		t.Fatal(e)
	}
	if e := s.approveMapTransfer(m.ID, mapTransferLimit); e != nil {
		t.Fatal(e)
	}
	j, _ := s.readMapJob(m.ID)
	if e = s.acquireMapChunk(context.Background(), p, m.ID, j.Plan.Chunks[0].Key, "vector", nil); e == nil {
		t.Fatal("interrupted extract accepted")
	}
	newMapProviderCooldownReset(p)
	if e = s.acquireMapChunk(context.Background(), p, m.ID, j.Plan.Chunks[0].Key, "vector", nil); e != nil {
		t.Fatal("retry after interruption:", e)
	}
	if want := int64(len(data) - len(data)/2); sent.Load() != want {
		t.Fatalf("retry transferred %d bytes, want the missing %d", sent.Load(), want)
	}
	matches, _ := filepath.Glob(filepath.Join(s.path+".map-cache", "*.partial*"))
	if len(matches) != 0 {
		t.Fatal("completed extract left a partial file", matches)
	}
}

func newMapProviderCooldownReset(p *mapProvider) {
	p.mu.Lock()
	p.nextRegion = time.Time{}
	p.nextArea = time.Time{}
	p.mu.Unlock()
}

func TestLegacyEstimateReportsUpperFigureAndReuse(t *testing.T) {
	s := extensionStore(t)
	data := fixturePBF(t, false)
	var address string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/overpass":
			w.WriteHeader(502)
		case "/index":
			json.NewEncoder(w).Encode(map[string]any{"features": []any{map[string]any{"properties": map[string]any{"id": "local", "name": "fixture region", "urls": map[string]string{"pbf": address + "/region.osm.pbf"}}, "geometry": json.RawMessage(`{"type":"Polygon","coordinates":[[[0,0],[0.2,0],[0.2,0.2],[0,0.2],[0,0]]]}`)}}})
		case "/region.osm.pbf":
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	address = server.URL
	p := newMapProvider()
	p.overpass = address + "/overpass"
	p.catalog = address + "/index"
	p.client = server.Client()
	c := mapCircle{.1, .1, 373}
	est, err := s.legacyEstimate(context.Background(), p, c, map[string]bool{"elevation": true})
	if err != nil {
		t.Fatal(err)
	}
	// Overpass is tried first: the upper figure is the larger of its 20 MB
	// request cap and the (tiny) fixture extract
	if est["region"] != "fixture region" || est["region_bytes"].(int64) != int64(len(data)) || est["vector_bytes"].(int64) != 20_000_000 || est["dem_tiles"].(int) != 1 || est["terrain_bytes"].(int64) != demTileEstimateBytes {
		t.Fatalf("estimate %+v", est)
	}
	if est["estimated_download_bytes"].(int64) != 20_000_000+demTileEstimateBytes {
		t.Fatal("total is not the sum of its parts", est)
	}
	m, _ := s.createMapJob(c, nil, true)
	s.approveMapTransfer(m.ID, mapTransferLimit)
	j, _ := s.readMapJob(m.ID)
	if e := s.acquireMapChunk(context.Background(), p, m.ID, j.Plan.Chunks[0].Key, "vector", nil); e != nil {
		t.Fatal(e)
	}
	again, err := s.legacyEstimate(context.Background(), p, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again["chunks_cached"].(int) != again["chunks"].(int) || again["estimated_download_bytes"].(int64) != 0 {
		t.Fatalf("cached regional source must estimate no download: %+v", again)
	}
	// the HTTP surface is available in the default launch
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/local/map-estimate", strings.NewReader(`{"lat":0.1,"lon":0.1,"radius_m":373}`))
	if !s.mapEstimateRequest(rec, req, p) || rec.Code != 200 {
		t.Fatal("map-estimate", rec.Code, rec.Body.String())
	}
}

func TestPreviewTilesConfigurationAndPolicy(t *testing.T) {
	s := extensionStore(t)
	if strings.Contains(s.dashboardCSP(), "tile.openstreetmap.org") {
		t.Fatal("no preview origin may be allowed before it is configured")
	}
	if err := s.SetPreviewTiles(DefaultPreviewTiles); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.dashboardCSP(), "img-src 'self' https://tile.openstreetmap.org;") || !strings.Contains(s.dashboardCSP(), "script-src 'self'") {
		t.Fatal("CSP", s.dashboardCSP())
	}
	for _, bad := range []string{"http://tile.example.org/{z}/{x}/{y}.png", "https://tiles.example.org/{z}/{x}.png", "https://user:pw@tile.example.org/{z}/{x}/{y}.png", "javascript:alert(1)"} {
		if s.SetPreviewTiles(bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
	if err := s.SetPreviewTiles(""); err != nil || s.previewConfig()["tile_url"] != "" || strings.Contains(s.dashboardCSP(), "https://") {
		t.Fatal("empty value must disable the online preview")
	}
	rec := httptest.NewRecorder()
	s.LocalHandler(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest("GET", "/local/map-preview-config", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "OpenStreetMap contributors") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}

func TestPrepPartProgressAttributesLedgerBytes(t *testing.T) {
	j := &prepJob{}
	j.state.Products = map[string]prepProduct{}
	for _, k := range prepParts {
		j.state.Products[k] = prepProduct{State: "waiting"}
	}
	j.part("map_data")
	j.state.Received = 5_000
	if p := j.snapshot().Products["map_data"]; p.State != "active" || p.Received != 5_000 {
		t.Fatal(p)
	}
	j.part("features")
	j.part("terrain")
	j.state.Received = 7_500
	j.partAbsent("terrain")
	j.part("landcover")
	st := j.snapshot().Products
	if st["map_data"].State != "done" || st["map_data"].Received != 5_000 || st["features"].Received != 0 || st["terrain"].State != "absent" || st["terrain"].Received != 2_500 || st["landcover"].State != "active" {
		t.Fatal(st)
	}
	j.fail(errMapConsent)
	if j.snapshot().Products["landcover"].State != "failed" {
		t.Fatal("failure must close the active part")
	}
}

func TestPackDownloadKeepsPartialForRetry(t *testing.T) {
	s := openPackStore(t)
	archive := randomBytes(t, 300_000)
	sum := sha256.Sum256(archive)
	var calls atomic.Int32
	var sent atomic.Int64
	var resumedFrom string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 3 { // every attempt of the first run is cut off
			w.Header().Set("Content-Length", "300000")
			w.WriteHeader(200)
			w.Write(archive[:120_000])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		resumedFrom = r.Header.Get("Range")
		http.ServeContent(countingWriter{w, &sent}, r, "", time.Time{}, bytes.NewReader(archive))
	}))
	defer server.Close()
	t.Setenv("GNSS_PREP_PACK_MIRROR", server.URL)
	rel := prepPackRelease{Version: "test", URL: "https://example.invalid/pack.tar.gz", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(archive))}
	s.runPackDownload(context.Background(), rel)
	if st := packDownloadSnapshot(); st.Stage != "failed" {
		t.Fatal("first run", st)
	}
	partial := filepath.Join(s.prepPackRoot(), "download", prepPackTarget()+".partial")
	if st, e := os.Stat(partial); e != nil || st.Size() == 0 {
		t.Fatal("failed tool download discarded its received part", e)
	}
	retained, _ := os.Stat(partial)
	s.runPackDownload(context.Background(), rel)
	if resumedFrom == "" || sent.Load() != int64(len(archive))-retained.Size() {
		t.Fatalf("retry must resume (range %q) and transfer only the missing %d bytes, sent %d", resumedFrom, int64(len(archive))-retained.Size(), sent.Load())
	}
	// the archive is random bytes, so installation is refused after the
	// fingerprint matched — proving the resumed file was verified whole
	if st := packDownloadSnapshot(); st.Stage != "failed" || strings.Contains(st.Error, "fingerprint") {
		t.Fatal("resumed download must pass the fingerprint check before install", st)
	}
}
