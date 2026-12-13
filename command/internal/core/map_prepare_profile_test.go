package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"testing"
	"time"
)

// TestPreparationProfileServer supplies only deterministic provider responses.
// sync-capacity.cjs drives the normal HTTP handlers, browser and SQLite store.
func TestPreparationProfileServer(t *testing.T) {
	config := os.Getenv("GNSS_PREPARATION_PROFILE_CONFIG")
	if config == "" {
		t.Skip("opt-in preparation capacity fixture")
	}
	pack := issue113Pack(t)
	root := filepath.Dir(config)
	db := filepath.Join(root, "command.sqlite")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	cover, err := os.ReadFile(makeWorldCoverTileFixture(t, ctx, pack, root, -78, 42, 54, 50))
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	pbf := realMapSample(t, "delaware-latest.osm.pbf")
	raw := make([]byte, demRawSize)
	for i := 0; i < len(raw)/2; i++ {
		binary.BigEndian.PutUint16(raw[2*i:], uint16(30+i/3601%170+i%3601/25))
	}
	dem := replayDEM(t, raw)
	etags := map[string]string{"/delaware.osm.pbf": shaMap(pbf), "/N39/N39W076.hgt.gz": shaMap(dem), "/v200/2021/map/ESA_WorldCover_10m_2021_v200_N39W078_Map.tif": shaMap(cover)}
	var address string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data []byte
		switch r.URL.Path {
		case "/index":
			fmt.Fprintf(w, `{"features":[{"properties":{"name":"Delaware fixture","urls":{"pbf":%q}},"geometry":{"type":"Polygon","coordinates":[[[-75.78974,38.45043],[-74.96121,38.45043],[-74.96121,40.03221],[-75.78974,40.03221],[-75.78974,38.45043]]]}}]}`, address+"/delaware.osm.pbf")
			return
		case "/delaware.osm.pbf":
			data = pbf
		case "/N39/N39W076.hgt.gz":
			data = dem
		case "/v200/2021/map/ESA_WorldCover_10m_2021_v200_N39W078_Map.tif":
			data = cover
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"`+etags[r.URL.Path]+`"`)
		http.ServeContent(w, r, filepath.Base(r.URL.Path), time.Unix(1760000000, 0), bytes.NewReader(data))
	}))
	defer provider.Close()
	address = provider.URL
	s, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SetEnhancedMapEnabled(true)
	p := newMapProvider()
	p.catalog = provider.URL + "/index"
	p.dem = provider.URL
	p.demClient = provider.Client()
	p.client = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		copy := req.Clone(req.Context())
		copy.URL.Scheme, copy.URL.Host = "http", provider.Listener.Addr().String()
		return provider.Client().Transport.RoundTrip(copy)
	})}
	local := httptest.NewServer(mapAcceptanceHandler(s, p))
	defer local.Close()
	ingest := httptest.NewServer(s.IngestHandler())
	defer ingest.Close()
	if err := os.WriteFile(config+".tmp", mustJSON(map[string]any{
		"phone": ingest.URL, "local": local.URL, "pbf_sha256": shaMap(pbf),
		"dem_sha256": shaMap(raw), "cover_sha256": shaMap(cover), "pack": filepath.Base(pack),
	}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(config+".tmp", config); err != nil {
		t.Fatal(err)
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt)
	defer release()
	<-stop.Done()
}
