package core

import (
	"bytes"
	"context"
	"encoding/binary"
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

func TestPreparationRegionalConditionalRefreshAndRecovery(t *testing.T) {
	first := realMapSample(t, "delaware-latest.osm.pbf")
	reader := bytes.NewReader(first)
	_, header, err := readPBFBlock(reader)
	if err != nil {
		t.Fatal(err)
	}
	var block pb.HeaderBlock
	if err := proto.Unmarshal(header, &block); err != nil {
		t.Fatal(err)
	}
	block.Writingprogram = proto.String("fixture-publisher-second-snapshot")
	updated, _ := proto.Marshal(&block)
	blob, _ := proto.Marshal(&pb.Blob{Data: &pb.Blob_Raw{Raw: updated}})
	frame, _ := proto.Marshal(&pb.BlobHeader{Type: proto.String("OSMHeader"), Datasize: proto.Int32(int32(len(blob)))})
	var replacement bytes.Buffer
	_ = binary.Write(&replacement, binary.BigEndian, uint32(len(frame)))
	replacement.Write(frame)
	replacement.Write(blob)
	replacement.Write(first[len(first)-reader.Len():])
	data := [2][]byte{first, replacement.Bytes()}
	var version atomic.Int32
	var broken atomic.Bool
	var conditional atomic.Int32
	var offline atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			http.Error(w, "offline", 503)
			return
		}
		v := version.Load()
		tag := `"first"`
		if v == 1 {
			tag = `"second"`
		}
		if r.Header.Get("If-None-Match") != "" {
			conditional.Add(1)
		}
		w.Header().Set("ETag", tag)
		body := data[v]
		if broken.Load() && r.Method == http.MethodGet {
			body = body[:len(body)-4]
		}
		http.ServeContent(w, r, "delaware.osm.pbf", time.Time{}, bytes.NewReader(body))
	}))
	defer server.Close()
	s := extensionStore(t)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	p := newMapProvider()
	p.client = server.Client()
	r := preparedRegion{address: server.URL + "/delaware-latest.osm.pbf", file: filepath.Join(s.path+".map-cache", "pbf", "delaware-latest.osm.pbf")}
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 39.745, Lon: -75.548, RadiusM: 10000, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	job := &prepJob{state: prepJobState{ID: id}}
	ctx := context.WithValue(context.Background(), mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	entry, err := s.acquirePreparationRegion(ctx, p, job, r, maxRegionalBytes)
	if err != nil || entry.ETag != `"first"` || entry.SHA256 != shaMap(first) {
		t.Fatalf("first verified snapshot: %+v, %v", entry, err)
	}
	initial := entry
	now = now.Add(48 * time.Hour)
	r.cached = verifiedRegionalCache(r)
	s.revalidatePreparationRegion(ctx, p, &r)
	if r.refresh || r.cached.Checked == "" || r.cached.Acquired != initial.Acquired || conditional.Load() != 1 {
		t.Fatalf("conditional freshness replaced provenance: %+v", r.cached)
	}
	now = now.Add(48 * time.Hour)
	version.Store(1)
	offline.Store(true)
	s.revalidatePreparationRegion(ctx, p, &r)
	if r.refresh || r.cached.SHA256 != initial.SHA256 {
		t.Fatal("outage displaced verified snapshot")
	}
	offline.Store(false)
	s.revalidatePreparationRegion(ctx, p, &r)
	if !r.refresh || r.remaining() != int64(len(data[1])) {
		t.Fatalf("changed source omitted from approval estimate: %+v", r)
	}
	// A recently checked extract is normally trusted for a day; the pair
	// mismatch path must still learn about a newer publication at once.
	recent := r
	recent.refresh = false
	fresh := *r.cached
	fresh.Checked = now.Format(time.RFC3339)
	recent.cached = &fresh
	if s.revalidatePreparationRegion(ctx, p, &recent); recent.refresh {
		t.Fatal("recently checked extract revalidated")
	}
	if s.refreshPreparationRegion(ctx, p, &recent); !recent.refresh {
		t.Fatal("forced publisher check missed the newer extract")
	}
	broken.Store(true)
	if _, err := s.acquirePreparationRegion(ctx, p, job, r, maxRegionalBytes); err == nil {
		t.Fatal("truncated PBF published")
	}
	if current := verifiedRegionalCache(r); current == nil || current.SHA256 != initial.SHA256 {
		t.Fatal("corrupt refresh disturbed prior verified input")
	}
	broken.Store(false)
	entry, err = s.acquirePreparationRegion(ctx, p, job, r, maxRegionalBytes)
	if err != nil || entry.SHA256 != shaMap(data[1]) || entry.Acquired == initial.Acquired {
		t.Fatalf("retry did not publish new snapshot: %+v, %v", entry, err)
	}
	ledger, err := s.transferState(id)
	if err != nil || ledger.Received != int64(len(first)+len(data[1])*2-4) {
		t.Fatalf("refresh escaped cumulative accounting: %+v, %v", ledger, err)
	}
}

func TestPreparationSourceRetentionAndPins(t *testing.T) {
	s := extensionStore(t)
	root := filepath.Join(s.path+".map-cache", "worldcover-blocks")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	owned := filepath.Join(root, strings.Repeat("a", 64))
	unrelated := filepath.Join(root, "unrelated")
	for _, path := range []string{owned, unrelated} {
		if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-partialMaxAge - time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := s.saveMap("recorded map", []byte(validOfflineMap))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO offline_map_pins(map_id,revision,kind,created) VALUES(?,?,?,?)`, saved.ID, "fixture-revision", "rec:fixture", time.Now().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 39.745, Lon: -75.548, RadiusM: 10000, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	s.prunePreparationSources()
	if _, err := os.Stat(owned); err != nil {
		t.Fatal("approved Retry lost its cache", err)
	}
	if _, err := s.db.Exec(`DELETE FROM offline_map_transfers WHERE map_id=?`, id); err != nil {
		t.Fatal(err)
	}
	s.prunePreparationSources()
	if _, err := os.Stat(owned); !os.IsNotExist(err) {
		t.Fatalf("owned old block was not retired: %v", err)
	}
	var pins int
	if err := s.db.QueryRow(`SELECT count(*) FROM offline_map_pins WHERE map_id=?`, saved.ID).Scan(&pins); err != nil || pins != 1 {
		t.Fatalf("source cleanup affected recording pin: %d, %v", pins, err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatal("unrelated file removed", err)
	}
}

func TestPreparationEquivalentPublicationAcrossRestart(t *testing.T) {
	root := t.TempDir()
	db := filepath.Join(root, "command.sqlite")
	native := filepath.Join(root, "N39W076.hgt")
	if err := os.WriteFile(native, make([]byte, demRawSize), 0600); err != nil {
		t.Fatal(err)
	}
	request := preparationRequest{Lat: 39.745, Lon: -75.548, RadiusM: 1000, ApprovedBytes: testMapAllowance}
	plan, err := planCircle(request.circle())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for i := range 3 {
		s, err := Open(db)
		if err != nil {
			t.Fatal(err)
		}
		s.Now = func() time.Time { return time.Date(2026, 12, 10+i, 0, 0, 0, 0, time.UTC) }
		t.Cleanup(func() { _ = s.Close() })
		job, _, err := s.beginPreparationTransfer(request)
		if err != nil {
			t.Fatal(err)
		}
		prov, err := preparationDEMProvenance("https://example.test/terrain", []string{native})
		if err != nil {
			t.Fatal(err)
		}
		gterr, err := assembleElevationGrid(context.Background(), []string{native}, plan.Bounds, map[string]bool{"elevation": true}, prov)
		if err != nil {
			t.Fatal(err)
		}
		product := &admittedProduct{bytes: 1, setHash: "fixture"}
		snapshot := "same-source"
		if i == 2 {
			snapshot = "different-source"
		}
		m, err := s.publishPreparedMap(context.Background(), job, "fixture", enhancedStyleV1, map[string]*admittedProduct{productVector: product}, gterr, nil, map[string]string{"osm": snapshot}, "fixture", mustJSON(request.circle()))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
		var audit, staging int
		if err := s.db.QueryRow(`SELECT count(*) FROM field_evidence WHERE json_extract(data,'$.kind')='map_preparation'`).Scan(&audit); err != nil || audit != i+1 {
			t.Fatalf("missing operation audit: %d, %v", audit, err)
		}
		if err := s.db.QueryRow(`SELECT count(*) FROM offline_maps WHERE id LIKE 'prep-%'`).Scan(&staging); err != nil || staging != 0 {
			t.Fatalf("staging survived publication: %d, %v", staging, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if ids[0] != ids[1] || ids[0] == ids[2] {
		t.Fatalf("equivalent content or meaningful provenance collapsed incorrectly: %s", ids)
	}
}
