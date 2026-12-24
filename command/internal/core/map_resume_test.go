package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	if e := s.approveMapTransfer(m.ID, testMapAllowance); e != nil {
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

func TestLegacyEstimateSumsOverpassAttemptsAndRegionalFallback(t *testing.T) {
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
	// one area: an Overpass attempt (read cap 20 MiB) can be followed by the
	// regional fallback in the same acquisition, plus the uncached DEM tile
	want := int64(mapLimit) + int64(len(data)) + demTileEstimateBytes
	if est["region"] != "fixture region" || est["overpass_areas"].(int64) != 1 || est["overpass_bytes"].(int64) != mapLimit ||
		est["region_download_bytes"].(int64) != int64(len(data)) || est["terrain_bytes"].(int64) != demTileEstimateBytes ||
		est["estimated_download_bytes"].(int64) != want || est["estimate_kind"] != "estimate" || est["full_map_approval_supported"] != true || est["transfer_limit_bytes"] != nil {
		t.Fatalf("estimate %+v", est)
	}
	m, _ := s.createMapJob(c, nil, true)
	s.approveMapTransfer(m.ID, testMapAllowance)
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

func TestPartialRecordIfRangeValidator(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	lm := now.Add(-time.Hour).Format(http.TimeFormat)
	for _, c := range []struct {
		name string
		rec  partialRecord
		want string
	}{
		{"strong etag", partialRecord{ETag: `"abc"`}, `"abc"`},
		{"strong etag wins over date", partialRecord{ETag: `"abc"`, LastModified: lm, Date: now.Format(http.TimeFormat)}, `"abc"`},
		{"weak etag never sent", partialRecord{ETag: `W/"abc"`}, ""},
		{"weak etag forbids date fallback", partialRecord{ETag: `W/"abc"`, LastModified: lm, Date: now.Format(http.TimeFormat)}, ""},
		{"malformed etag", partialRecord{ETag: `abc`}, ""},
		{"strong last-modified", partialRecord{LastModified: lm, Date: now.Format(http.TimeFormat)}, lm},
		{"last-modified equal to date is weak", partialRecord{LastModified: lm, Date: lm}, ""},
		{"last-modified without date", partialRecord{LastModified: lm}, ""},
		{"unparseable date", partialRecord{LastModified: "yesterday", Date: now.Format(http.TimeFormat)}, ""},
		{"no validator", partialRecord{}, ""},
	} {
		if got := c.rec.ifRange(); got != c.want {
			t.Errorf("%s: If-Range %q, want %q", c.name, got, c.want)
		}
	}
}

// cutServer serves data, cutting the first response after half the body.
// respond handles every later request.
func cutServer(t *testing.T, data []byte, headers map[string]string, respond func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *[]http.Header) {
	t.Helper()
	var calls atomic.Int32
	var mu sync.Mutex
	seen := []http.Header{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Clone())
		mu.Unlock()
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(200)
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler)
		}
		respond(w, r)
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func fetchOnce(t *testing.T, s *httptest.Server, partial string) (int64, error) {
	t.Helper()
	_, n, err := resumableFetch(context.Background(), s.Client(), s.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	return n, err
}

// An inconsistent resumed range really invalidates the prefix: the record and
// bytes are gone and the next Retry downloads the whole object correctly.
func TestResumableFetchInconsistentRangeInvalidatesAndRetryRecovers(t *testing.T) {
	data := randomBytes(t, 400_000)
	for _, c := range []struct {
		name  string
		reply func(w http.ResponseWriter)
	}{
		{"wrong start", func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 100000-399999/400000")
			w.Header().Set("Content-Length", "300000")
			w.WriteHeader(206)
			w.Write(data[100_000:])
		}},
		{"wrong total", func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 200000-449999/450000")
			w.Header().Set("Content-Length", "250000")
			w.WriteHeader(206)
			w.Write(append(append([]byte{}, data[200_000:]...), make([]byte, 50_000)...))
		}},
		{"length disagrees with range", func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes 200000-399999/400000")
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(206)
			w.Write(data[200_000:201_000])
		}},
		{"different entity tag", func(w http.ResponseWriter) {
			w.Header().Set("ETag", `"v2"`)
			w.Header().Set("Content-Range", "bytes 200000-399999/400000")
			w.Header().Set("Content-Length", "200000")
			w.WriteHeader(206)
			w.Write(data[200_000:])
		}},
		{"malformed content-range", func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes */400000")
			w.WriteHeader(206)
		}},
		{"range not satisfiable", func(w http.ResponseWriter) {
			w.Header().Set("Content-Range", "bytes */400000")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			bad := true
			server, _ := cutServer(t, data, map[string]string{"ETag": `"v1"`}, func(w http.ResponseWriter, r *http.Request) {
				if bad && r.Header.Get("Range") != "" {
					bad = false
					c.reply(w)
					return
				}
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
			})
			partial := filepath.Join(t.TempDir(), "region.partial")
			if _, err := fetchOnce(t, server, partial); err == nil {
				t.Fatal("cut transfer accepted")
			}
			if partialBytes(partial) != 200_000 {
				t.Fatal("prefix not retained before the resume", partialBytes(partial))
			}
			_, err := fetchOnce(t, server, partial)
			if err == nil || !strings.Contains(err.Error(), "discarded") {
				t.Fatalf("inconsistent resume must fail and say the part was discarded: %v", err)
			}
			for _, f := range []string{partial, partial + ".json"} {
				if _, e := os.Stat(f); !os.IsNotExist(e) {
					t.Fatalf("%s still present after invalidation", filepath.Base(f))
				}
			}
			n, err := fetchOnce(t, server, partial)
			got, _ := os.ReadFile(partial)
			if err != nil || n != int64(len(data)) || !bytes.Equal(got, data) {
				t.Fatalf("Retry did not recover the exact object: n=%d err=%v", n, err)
			}
		})
	}
}

// A weak entity tag is never sent in If-Range, and a prefix guarded only by
// one is not kept; Last-Modified is used only when it is a strong validator.
func TestResumableFetchValidatorRules(t *testing.T) {
	data := randomBytes(t, 300_000)
	modified := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	cases := []struct {
		name    string
		headers map[string]string
		modtime time.Time
		resume  string // expected If-Range on the second request, "" = no resume
	}{
		{"weak etag", map[string]string{"ETag": `W/"v1"`}, time.Time{}, ""},
		{"weak etag with last-modified", map[string]string{"ETag": `W/"v1"`, "Last-Modified": modified.Format(http.TimeFormat)}, time.Time{}, ""},
		{"strong last-modified only", map[string]string{"Last-Modified": modified.Format(http.TimeFormat)}, modified, modified.Format(http.TimeFormat)},
		{"last-modified equals date", map[string]string{"Last-Modified": "@date"}, time.Time{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			headers := map[string]string{}
			for k, v := range c.headers {
				if v == "@date" {
					v = time.Now().UTC().Format(http.TimeFormat)
					headers["Date"] = v
				}
				headers[k] = v
			}
			server, seen := cutServer(t, data, headers, func(w http.ResponseWriter, r *http.Request) {
				http.ServeContent(w, r, "", c.modtime, bytes.NewReader(data))
			})
			partial := filepath.Join(t.TempDir(), "region.partial")
			fetchOnce(t, server, partial)
			kept := partialBytes(partial)
			if (c.resume != "") != (kept == 150_000) {
				t.Fatalf("kept %d bytes; resumable=%v", kept, c.resume != "")
			}
			n, err := fetchOnce(t, server, partial)
			got, _ := os.ReadFile(partial)
			if err != nil || n != int64(len(data)) || !bytes.Equal(got, data) {
				t.Fatalf("second attempt: n=%d err=%v", n, err)
			}
			second := (*seen)[1]
			if second.Get("If-Range") != c.resume || (c.resume == "") != (second.Get("Range") == "") {
				t.Fatalf("second request Range=%q If-Range=%q, want If-Range %q", second.Get("Range"), second.Get("If-Range"), c.resume)
			}
			for _, h := range *seen {
				if strings.HasPrefix(h.Get("If-Range"), "W/") {
					t.Fatal("weak entity tag sent in If-Range")
				}
			}
		})
	}
}

// The legacy regional fallback recovers through its caller after an
// inconsistent range: the chunk fails once, then Retry completes it.
func TestLegacyRegionalFallbackRecoversFromInconsistentRange(t *testing.T) {
	s := extensionStore(t)
	data := fixturePBF(t, false)
	var pbfCalls atomic.Int32
	var address string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/overpass":
			w.WriteHeader(502)
		case "/index":
			json.NewEncoder(w).Encode(map[string]any{"features": []any{map[string]any{"properties": map[string]any{"id": "local", "name": "fixture region", "urls": map[string]string{"pbf": address + "/region.osm.pbf"}}, "geometry": json.RawMessage(`{"type":"Polygon","coordinates":[[[0,0],[0.2,0],[0.2,0.2],[0,0.2],[0,0]]]}`)}}})
		case "/region.osm.pbf":
			w.Header().Set("ETag", `"fixture"`)
			switch pbfCalls.Add(1) {
			case 1:
				w.Header().Set("Content-Length", strconv.Itoa(len(data)))
				w.WriteHeader(200)
				w.Write(data[:len(data)/2])
				w.(http.Flusher).Flush()
				panic(http.ErrAbortHandler)
			case 2: // a mirror answers the resume with the wrong range
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
				w.WriteHeader(206)
				w.Write(data)
			default:
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
			}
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
	m, _ := s.createMapJob(mapCircle{.1, .1, 373}, nil, true)
	s.approveMapTransfer(m.ID, testMapAllowance)
	j, _ := s.readMapJob(m.ID)
	key := j.Plan.Chunks[0].Key
	for attempt := 1; attempt <= 2; attempt++ {
		if e := s.acquireMapChunk(context.Background(), p, m.ID, key, "vector", nil); e == nil {
			t.Fatalf("attempt %d accepted", attempt)
		}
		newMapProviderCooldownReset(p)
	}
	if matches, _ := filepath.Glob(filepath.Join(s.path+".map-cache", "regional-*.partial*")); len(matches) != 0 {
		t.Fatal("inconsistent range left an unusable partial", matches)
	}
	if e := s.acquireMapChunk(context.Background(), p, m.ID, key, "vector", nil); e != nil {
		t.Fatal("Retry after invalidation:", e)
	}
	if pbfCalls.Load() != 3 {
		t.Fatal("publisher calls", pbfCalls.Load())
	}
}

func TestPackDownloadRangeNotSatisfiableDiscardsPartial(t *testing.T) {
	s := openPackStore(t)
	archive := randomBytes(t, 50_000)
	sum := sha256.Sum256(archive)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Write(archive)
	}))
	defer server.Close()
	t.Setenv("GNSS_PREP_PACK_MIRROR", server.URL)
	partial := filepath.Join(s.prepPackRoot(), "download", prepPackTarget()+".partial")
	os.MkdirAll(filepath.Dir(partial), 0700)
	os.WriteFile(partial, archive[:10_000], 0600)
	rel := prepPackRelease{Version: "test", URL: "https://example.invalid/pack.tar.gz", SHA256: hex.EncodeToString(sum[:]), Bytes: int64(len(archive))}
	s.runPackDownload(context.Background(), rel)
	if st := packDownloadSnapshot(); st.Stage != "failed" || !strings.Contains(st.Error, "416") {
		t.Fatal(st)
	}
	if _, e := os.Stat(partial); !os.IsNotExist(e) {
		t.Fatal("unusable partial kept")
	}
}

// Audit D3/D4 (#124): free space is checked while a source arrives, the partial
// survives the stop, and the next call resumes. A client with no total timeout
// still completes a transfer that takes longer than a short client deadline.
func TestResumableFetchStopsAtDiskFloorAndResumes(t *testing.T) {
	data := randomBytes(t, 40<<20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		http.ServeContent(w, r, "x.osm.pbf", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	partial := filepath.Join(t.TempDir(), "x.partial")
	var checks atomic.Int32
	floorCtx := context.WithValue(context.Background(), mapDiskFloorKey{}, func() error {
		if checks.Add(1) >= 2 {
			return fmt.Errorf("insufficient disk space for regional processing")
		}
		return nil
	})
	_, _, err := resumableFetch(floorCtx, server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "insufficient disk space") {
		t.Fatalf("download must stop at the floor: %v", err)
	}
	st, statErr := os.Stat(partial)
	if statErr != nil || st.Size() < mapDiskCheckBytes || st.Size() >= int64(len(data)) {
		t.Fatalf("partial must be kept for Retry: %v %v", st, statErr)
	}
	if checks.Load() > 6 {
		t.Fatalf("floor should stop the transfer within a few intervals, checked %d times", checks.Load())
	}
	_, n, err := resumableFetch(context.Background(), server.Client(), server.URL, partial, 1<<30, time.Minute, "test", noRedirect, nil, nil)
	if err != nil || n != int64(len(data)) {
		t.Fatalf("resume after space is freed: %d %v", n, err)
	}
	if got, _ := os.ReadFile(partial); !bytes.Equal(got, data) {
		t.Fatal("resumed file differs")
	}
}
