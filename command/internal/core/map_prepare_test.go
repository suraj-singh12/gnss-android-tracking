package core

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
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
