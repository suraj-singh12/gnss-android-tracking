package core

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestLiveUIFixtureServers is an opt-in operator-evidence harness for #124. It
// serves two real Command dashboards backed by controlled local providers so
// the running Get a Map UI can be exercised without real provider downloads:
//
//   - Enhanced: 27.3830, 88.8170 (1 km) with a verified cached regional PBF,
//     a preparation pack whose osmium deliberately fails, and a bounded
//     Overpass basic-vector fixture.
//   - Legacy: 27.37681, 88.77247 (5 km) with a DEM outage that is cleared via
//     GET <legacy fixture>/toggle-dem-ok for targeted terrain recovery.
//
// Run: GNSS_LIVE_UI_FIXTURE=<file> go test -run TestLiveUIFixtureServers -timeout 0 ./internal/core/
// The URLs are written to <file>; delete <file> to stop the servers.
func TestLiveUIFixtureServers(t *testing.T) {
	urlsFile := os.Getenv("GNSS_LIVE_UI_FIXTURE")
	if urlsFile == "" {
		t.Skip("opt-in operator evidence harness; set GNSS_LIVE_UI_FIXTURE")
	}

	s1, err := Open(filepath.Join(t.TempDir(), "enhanced.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s1.Close()
	s1.SetEnhancedMapEnabled(true)
	installFakeActivePrepPack(t, s1, `
sleep 1
echo "osmium error: controlled cached-source extraction failure on sikkim-latest.osm.pbf" >&2
exit 1
`)
	var enhancedOverpass, pbfDownloads atomic.Int32
	var srv1 *httptest.Server
	srv1 = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"features": []any{map[string]any{
				"properties": map[string]any{
					"id":   "sikkim-fixture",
					"name": "Sikkim Regional Fixture (cached)",
					"urls": map[string]string{"pbf": srv1.URL + "/sikkim-latest.osm.pbf"},
				},
				"geometry": json.RawMessage(`{"type":"Polygon","coordinates":[[[88.0,27.0],[89.5,27.0],[89.5,28.0],[88.0,28.0],[88.0,27.0]]]}`),
			}}})
		case "/sikkim-latest.osm.pbf":
			if r.Method == http.MethodHead {
				w.Header().Set("Content-Length", "2040")
				w.Header().Set("ETag", `"sikkim-cached-v1"`)
				return
			}
			pbfDownloads.Add(1)
			http.Error(w, "cached fixture should not be redownloaded", 500)
		case "/overpass":
			enhancedOverpass.Add(1)
			time.Sleep(600 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[
				{"type":"way","id":12401,"tags":{"highway":"primary","name":"Nathula Road"},"geometry":[{"lat":27.379,"lon":88.812},{"lat":27.383,"lon":88.817},{"lat":27.387,"lon":88.822}]},
				{"type":"way","id":12402,"tags":{"highway":"secondary","name":"East Ridge Track"},"geometry":[{"lat":27.381,"lon":88.820},{"lat":27.383,"lon":88.817},{"lat":27.385,"lon":88.814}]},
				{"type":"way","id":12403,"tags":{"waterway":"stream","name":"Alpine Stream"},"geometry":[{"lat":27.386,"lon":88.813},{"lat":27.382,"lon":88.816},{"lat":27.380,"lon":88.819}]}
			]}`))
		case "/stats":
			_ = json.NewEncoder(w).Encode(map[string]int32{"overpass": enhancedOverpass.Load(), "pbf_downloads": pbfDownloads.Load()})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv1.Close()

	cacheDir := filepath.Join(s1.path+".map-cache", "pbf")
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
	if err := os.WriteFile(pbfFile+".json", mustJSON(pbfCacheEntry{
		URL:      srv1.URL + "/sikkim-latest.osm.pbf",
		ETag:     `"sikkim-cached-v1"`,
		SHA256:   pbfSum,
		Bytes:    int64(len(pbfBytes)),
		Acquired: time.Now().UTC().Format(wireTime),
	}), 0600); err != nil {
		t.Fatal(err)
	}
	p1 := newMapProvider()
	p1.catalog = srv1.URL + "/catalog.json"
	p1.overpass = srv1.URL + "/overpass"
	p1.dem = srv1.URL + "/dem"
	p1.areaTestInterval = 15 * time.Millisecond

	s2, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var hgtGz bytes.Buffer
	gzw := gzip.NewWriter(&hgtGz)
	row := make([]byte, 3601*2)
	for i := 0; i < 3601; i++ {
		row[i*2], row[i*2+1] = 0x05, 0xdc
	}
	for r := 0; r < 3601; r++ {
		_, _ = gzw.Write(row)
	}
	_ = gzw.Close()
	var legacyOverpass, demHits atomic.Int32
	var demOK atomic.Bool
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/overpass":
			legacyOverpass.Add(1)
			time.Sleep(250 * time.Millisecond)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"elements":[{"type":"way","id":30124,"tags":{"highway":"secondary","name":"Historical 5km Rd"},"geometry":[{"lat":27.37681,"lon":88.77247},{"lat":27.378,"lon":88.774}]}]}`))
		case strings.HasPrefix(r.URL.Path, "/dem/"):
			demHits.Add(1)
			if !demOK.Load() {
				// Slow outage so the UI can observe vector readiness before terrain fails.
				time.Sleep(2 * time.Second)
				http.Error(w, "simulated DEM outage", 503)
				return
			}
			w.Header().Set("Content-Type", "application/gzip")
			_, _ = w.Write(hgtGz.Bytes())
		case r.URL.Path == "/toggle-dem-ok":
			demOK.Store(true)
			_, _ = w.Write([]byte("ok"))
		case r.URL.Path == "/stats":
			_ = json.NewEncoder(w).Encode(map[string]any{"overpass": legacyOverpass.Load(), "dem": demHits.Load(), "dem_ok": demOK.Load()})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv2.Close()
	p2 := newMapProvider()
	p2.catalog = srv1.URL + "/catalog.json"
	p2.overpass = srv2.URL + "/overpass"
	p2.dem = srv2.URL + "/dem"
	p2.areaTestInterval = 15 * time.Millisecond
	p2.demTestBackoff = 15 * time.Millisecond

	assets := http.FileServer(http.Dir("../../web"))
	serve := func(s *Store, p *mapProvider) string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{Handler: s.localHandlerWithProvider(assets, p)}
		go func() { _ = hs.Serve(ln) }()
		t.Cleanup(func() { _ = hs.Close() })
		return "http://" + ln.Addr().String()
	}
	enhancedURL, legacyURL := serve(s1, p1), serve(s2, p2)
	urls := fmt.Sprintf("ENHANCED_COMMAND=%s\nENHANCED_FIXTURE=%s\nLEGACY_COMMAND=%s\nLEGACY_FIXTURE=%s\n", enhancedURL, srv1.URL, legacyURL, srv2.URL)
	if err := os.WriteFile(urlsFile, []byte(urls), 0600); err != nil {
		t.Fatal(err)
	}
	t.Log(urls)
	for {
		if _, err := os.Stat(urlsFile); err != nil {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
