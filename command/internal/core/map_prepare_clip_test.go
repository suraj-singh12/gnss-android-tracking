package core

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	pb "github.com/qedus/osmpbf/OSMPBF"
	"google.golang.org/protobuf/proto"
)

// Present-day OpenStreetMap identifiers. Fixtures with single-digit
// identifiers hid #124: the native tools size memory by the largest identifier.
const (
	clipNodeBase = int64(13_400_000_000)
	clipWayBase  = int64(1_460_000_000)
)

type clipFixtureWay struct {
	id   int64
	refs []int64
	tags []string
}

type clipFixtureRelation struct {
	id      int64
	members []string // "w123@outer"
	tags    []string
}

// clipFixturePBF writes a sorted snapshot at 1e-7 degree resolution.
func clipFixturePBF(t *testing.T, nodes [][3]int64, ways []clipFixtureWay, relations []clipFixtureRelation, header ...func(*pb.HeaderBlock)) string {
	t.Helper()
	var out bytes.Buffer
	block := func(typ string, m proto.Message) {
		raw, err := proto.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := proto.Marshal(&pb.Blob{Data: &pb.Blob_Raw{Raw: raw}})
		h, _ := proto.Marshal(&pb.BlobHeader{Type: proto.String(typ), Datasize: proto.Int32(int32(len(b)))})
		binary.Write(&out, binary.BigEndian, uint32(len(h)))
		out.Write(h)
		out.Write(b)
	}
	head := &pb.HeaderBlock{RequiredFeatures: []string{"OsmSchema-V0.6", "DenseNodes"}, OptionalFeatures: []string{"Sort.Type_then_ID"}, Writingprogram: proto.String("clip fixture")}
	for _, f := range header {
		f(head)
	}
	block("OSMHeader", head)
	table := []string{""}
	sid := func(s string) uint32 {
		for i, v := range table {
			if v == s && i > 0 {
				return uint32(i)
			}
		}
		table = append(table, s)
		return uint32(len(table) - 1)
	}
	dense := &pb.DenseNodes{}
	var prev [3]int64
	for _, n := range nodes {
		dense.Id = append(dense.Id, n[0]-prev[0])
		dense.Lon = append(dense.Lon, n[1]-prev[1])
		dense.Lat = append(dense.Lat, n[2]-prev[2])
		prev = n
	}
	var pbWays []*pb.Way
	for _, w := range ways {
		way := &pb.Way{Id: proto.Int64(w.id)}
		var last int64
		for _, r := range w.refs {
			way.Refs = append(way.Refs, r-last)
			last = r
		}
		for i := 0; i+1 < len(w.tags); i += 2 {
			way.Keys, way.Vals = append(way.Keys, sid(w.tags[i])), append(way.Vals, sid(w.tags[i+1]))
		}
		pbWays = append(pbWays, way)
	}
	var pbRelations []*pb.Relation
	for _, r := range relations {
		rel := &pb.Relation{Id: proto.Int64(r.id)}
		var last int64
		for _, m := range r.members {
			ref, role, _ := strings.Cut(m[1:], "@")
			var id int64
			for _, c := range ref {
				id = id*10 + int64(c-'0')
			}
			rel.Memids = append(rel.Memids, id-last)
			last = id
			rel.Types = append(rel.Types, pb.Relation_MemberType(strings.IndexByte("nwr", m[0])))
			rel.RolesSid = append(rel.RolesSid, int32(sid(role)))
		}
		for i := 0; i+1 < len(r.tags); i += 2 {
			rel.Keys, rel.Vals = append(rel.Keys, sid(r.tags[i])), append(rel.Vals, sid(r.tags[i+1]))
		}
		pbRelations = append(pbRelations, rel)
	}
	groups := []*pb.PrimitiveGroup{{Dense: dense}}
	if len(pbWays) > 0 {
		groups = append(groups, &pb.PrimitiveGroup{Ways: pbWays})
	}
	if len(pbRelations) > 0 {
		groups = append(groups, &pb.PrimitiveGroup{Relations: pbRelations})
	}
	block("OSMData", &pb.PrimitiveBlock{Stringtable: &pb.StringTable{S: table}, Primitivegroup: groups})
	path := filepath.Join(t.TempDir(), "region.osm.pbf")
	if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func sikkimClipFixture(t *testing.T) string {
	n, w := clipNodeBase, clipWayBase
	return clipFixturePBF(t,
		[][3]int64{
			{n + 1, 888170000, 273830000}, // inside the request
			{n + 2, 888180000, 273840000}, // inside
			{n + 3, 889500000, 274500000}, // outside, completes the crossing road
			{n + 4, 889600000, 274600000}, // outside, lake shore held by a member way
			{n + 5, 889700000, 274700000}, // outside, lake shore
			{n + 6, 895000000, 280000000}, // far away
			{n + 7, 895100000, 280100000}, // far away
		},
		[]clipFixtureWay{
			{w + 1, []int64{n + 1, n + 2, n + 3}, []string{"highway", "track", "name", "Nathu La Rd"}},
			{w + 2, []int64{n + 2, n + 4}, []string{"natural", "water"}},
			{w + 3, []int64{n + 4, n + 5, n + 2}, nil}, // touches the box at n+2
			{w + 4, []int64{n + 4, n + 5}, nil},        // wholly outside, lake member
			{w + 5, []int64{n + 6, n + 7}, []string{"highway", "primary"}},
		},
		[]clipFixtureRelation{
			{21, []string{"w" + itoa(w+2) + "@outer", "w" + itoa(w+4) + "@outer"}, []string{"type", "multipolygon", "natural", "water"}},
			{22, []string{"r21@"}, []string{"type", "site"}},
			{23, []string{"w" + itoa(w+5) + "@"}, []string{"type", "route"}},
		})
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

var sikkimClipBox = [4]float64{88.80, 27.37, 88.83, 27.40}

func TestStreamingCropKeepsWholeGeographyAtRealIdentifiers(t *testing.T) {
	src := sikkimClipFixture(t)
	out := filepath.Join(t.TempDir(), "crop.opl")
	if err := clipRegionalPBF(context.Background(), src, sikkimClipBox, out, maxRegionalOPL); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	got := string(b)
	n, w := clipNodeBase, clipWayBase
	for _, want := range []string{
		"n" + itoa(n+1) + " v0 dV T x88.817 y27.383\n",
		"n" + itoa(n+3) + " ", // outside node completing the crossing road
		"n" + itoa(n+5) + " ", // node of a multipolygon member wholly outside
		"w" + itoa(w+1) + " v0 dV Thighway=track,name=Nathu%20%La%20%Rd Nn" + itoa(n+1) + ",n" + itoa(n+2) + ",n" + itoa(n+3) + "\n",
		"w" + itoa(w+4) + " ",
		"r21 v0 dV Ttype=multipolygon,natural=water Mw" + itoa(w+2) + "@outer,w" + itoa(w+4) + "@outer\n",
		"r22 ", // parent of a selected relation
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("crop lost %q:\n%s", want, got)
		}
	}
	for _, absent := range []string{"n" + itoa(n+6) + " ", "w" + itoa(w+5) + " ", "r23 "} {
		if strings.Contains(got, absent) {
			t.Fatalf("crop kept distant object %q:\n%s", absent, got)
		}
	}

	compact := filepath.Join(t.TempDir(), "compact.opl")
	if err := renumberOPL(context.Background(), out, compact); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(compact)
	want := "n1 v0 dV T x88.817 y27.383\n" +
		"n2 v0 dV T x88.818 y27.384\n" +
		"n3 v0 dV T x88.95 y27.45\n" +
		"n4 v0 dV T x88.96 y27.46\n" +
		"n5 v0 dV T x88.97 y27.47\n" +
		"w1 v0 dV Thighway=track,name=Nathu%20%La%20%Rd Nn1,n2,n3\n" +
		"w2 v0 dV Tnatural=water Nn2,n4\n" +
		"w3 v0 dV T Nn4,n5,n2\n" +
		"w4 v0 dV T Nn4,n5\n" +
		"r1 v0 dV Ttype=multipolygon,natural=water Mw2@outer,w4@outer\n" +
		"r2 v0 dV Ttype=site Mr1@\n"
	if string(b) != want {
		t.Fatalf("compact crop:\n%s\nwant:\n%s", b, want)
	}
}

func TestStreamingCropRejectsWhatItCannotBound(t *testing.T) {
	ctx := context.Background()
	out := filepath.Join(t.TempDir(), "crop.opl")
	n := clipNodeBase
	unsorted := clipFixturePBF(t, [][3]int64{{n + 2, 888170000, 273830000}, {n + 1, 888180000, 273840000}}, nil, nil)
	if err := clipRegionalPBF(ctx, unsorted, sikkimClipBox, out, maxRegionalOPL); !errors.Is(err, errClipUnsupported) {
		t.Fatalf("unsorted snapshot: %v", err)
	}
	if err := clipRegionalPBF(ctx, sikkimClipFixture(t), sikkimClipBox, out, 64); !errors.Is(err, errRegionalOPLBudget) {
		t.Fatalf("output budget: %v", err)
	}
	truncated, _ := os.ReadFile(sikkimClipFixture(t))
	bad := filepath.Join(t.TempDir(), "bad.osm.pbf")
	_ = os.WriteFile(bad, truncated[:len(truncated)-20], 0600)
	if err := clipRegionalPBF(ctx, bad, sikkimClipBox, out, maxRegionalOPL); err == nil {
		t.Fatal("truncated snapshot admitted")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := clipRegionalPBF(cancelled, sikkimClipFixture(t), sikkimClipBox, out, maxRegionalOPL); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	// A member the crop does not hold must stay absent, never alias a kept object.
	in := filepath.Join(t.TempDir(), "in.opl")
	_ = os.WriteFile(in, []byte("n50 v1 dV T x1 y1\nw70 v1 dV T Nn50,n60\nr90 v1 dV T Mw70@,w80@outer,n60@\n"), 0600)
	if err := renumberOPL(ctx, in, out); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "n1 v1 dV T x1 y1\nw1 v1 dV T Nn1,n2\nr1 v1 dV T Mw1@,w2@outer,n2@\n" {
		t.Fatalf("absent members: %s", b)
	}
}

// The area crop must not depend on the native extract at all: a pack whose
// osmium extract always dies on memory (as it does on real identifiers) still
// yields features.
func TestAreaCropDoesNotUseNativeExtract(t *testing.T) {
	pack, work := t.TempDir(), t.TempDir()
	log := filepath.Join(t.TempDir(), "calls")
	writeFakeToolScript(t, pack, "osmium", `
echo "$1" >> "`+log+`"
case "$1" in
  extract) echo "std::bad_alloc" >&2; exit 137 ;;
esac
out=""; prev=""
for a in "$@"; do if [ "$prev" = "-o" ]; then out="$a"; fi; prev="$a"; done
[ -n "$out" ] && printf "{}\n" > "$out"
exit 0
`)
	if err := osmiumToGeoJSONSeq(context.Background(), pack, sikkimClipFixture(t), [4]float64{88.81, 27.38, 88.82, 27.39}, work, func(string) {}); err != nil {
		t.Fatal(err)
	}
	calls, _ := os.ReadFile(log)
	if strings.Contains(string(calls), "extract") || !strings.HasPrefix(string(calls), "cat\n") {
		t.Fatalf("native calls: %q", calls)
	}
}

// Command is normally started as `-db ./command.sqlite`. Native tools run in
// another directory, so every derived cache path must already be absolute.
func TestRelativeDatabasePathIsResolvedForNativeTools(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	s, err := Open("./command.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !filepath.IsAbs(s.path) {
		t.Fatalf("store path %q is relative", s.path)
	}
	resolved, _ := filepath.EvalSymlinks(dir)
	if got, _ := filepath.EvalSymlinks(filepath.Dir(s.path)); got != resolved {
		t.Fatalf("store directory %q, want %q", got, resolved)
	}
	if _, err := os.Stat(filepath.Join(dir, "command.sqlite")); err != nil {
		t.Fatal(err)
	}
}

// The live Sikkim boundary: North-Eastern Zone (110 MB) and Tibet (51 MB)
// together cover the request; the larger parent would waste bandwidth.
func TestBoundaryPairOfRealisticRegionsIsPlanned(t *testing.T) {
	south := []byte(`{"type":"Polygon","coordinates":[[[88,26],[90,26],[90,27.4],[88,27.4],[88,26]]]}`)
	north := []byte(`{"type":"Polygon","coordinates":[[[88,27.4],[90,27.4],[90,29],[88,29],[88,27.4]]]}`)
	envelope := [4]float64{88.70, 27.31, 88.85, 27.45}
	regions := []preparedRegion{
		{feature: regionFeature{Geometry: south}, address: "north-eastern-zone", bytes: 110_566_441},
		{feature: regionFeature{Geometry: north}, address: "tibet", bytes: 51_284_762},
		{covers: true, address: "india", bytes: 1_725_003_244},
	}
	picked, err := selectPreparationRegions(regions, envelope)
	if err != nil || len(picked) != 2 {
		t.Fatalf("realistic boundary pair rejected: %v %v", picked, err)
	}
	regions[0].bytes = 1_100_000_000
	if picked, err := selectPreparationRegions(regions, envelope); err != nil || len(picked) != 2 {
		t.Fatal("valid pair over 1 GB rejected", err)
	}
	regions[0].bytes = maxRegionalBytes
	if picked, err := selectPreparationRegions(regions, envelope); err != nil || len(picked) != 1 || picked[0].address != "india" {
		t.Fatal("overflowing pair displaced the covering parent", err)
	}
}

// A publisher gives each region its own replication stream; siblings are
// comparable by the shared planet timestamp.
func TestRegionalSnapshotAcrossPublisherStreams(t *testing.T) {
	make := func(base string, stamp, sequence int64) preparedRegion {
		return preparedRegion{file: clipFixturePBF(t, [][3]int64{{1, 0, 0}}, nil, nil, func(h *pb.HeaderBlock) {
			h.OsmosisReplicationBaseUrl, h.OsmosisReplicationTimestamp, h.OsmosisReplicationSequenceNumber = proto.String(base), proto.Int64(stamp), proto.Int64(sequence)
		})}
	}
	a := make("https://download.geofabrik.de/asia/india/north-eastern-zone-updates", 1797800000, 4711)
	if _, err := checkRegionalSnapshot([]preparedRegion{a, make("https://download.geofabrik.de/asia/china/tibet-updates", 1797800000, 4650)}); err != nil {
		t.Fatalf("sibling streams of one snapshot rejected: %v", err)
	}
	for name, other := range map[string]preparedRegion{
		"different day":               make("https://download.geofabrik.de/asia/china/tibet-updates", 1797886400, 4651),
		"different publisher":         make("https://mirror.example/asia/china/tibet-updates", 1797800000, 4650),
		"plain http":                  make("http://download.geofabrik.de/asia/china/tibet-updates", 1797800000, 4650),
		"same stream, other sequence": make("https://download.geofabrik.de/asia/india/north-eastern-zone-updates", 1797800000, 4712),
		"no stream":                   make("", 1797800000, 4650),
	} {
		if _, err := checkRegionalSnapshot([]preparedRegion{a, other}); err == nil {
			t.Fatalf("%s admitted", name)
		}
	}
}

// A deterministic failure recorded by an earlier processing route (before the
// streaming crop) must not block Retry forever on an operator's database.
func TestRetryIsNotPoisonedByEarlierRouteFailure(t *testing.T) {
	st := prepJobState{DeterministicFailure: true, FailedSourceSHA: "abc", Diagnostic: &prepDiagnostic{PackVersion: "pack-1", Tool: "osmium", Reason: "exit_error"}}
	if st.repeatsDeterministicFailure("abc", "pack-1") {
		t.Fatal("failure of an earlier route blocks retry")
	}
	j := &prepJob{state: prepJobState{ID: "prep-x"}}
	j.fail(&prepExtractionError{Message: "x", Diagnostic: prepDiagnostic{PackVersion: "pack-1", Deterministic: true, SourceSHA256: "abc"}, Err: errors.New("x")})
	st = j.snapshot()
	if !st.repeatsDeterministicFailure("abc", "pack-1") {
		t.Fatalf("current-route deterministic failure must not be retried blindly: %+v", st.Diagnostic)
	}
	if st.repeatsDeterministicFailure("other", "pack-1") || st.repeatsDeterministicFailure("abc", "pack-2") {
		t.Fatal("a new source or pack must be retried")
	}
}

// With the real pack, the streaming route must produce exactly the features
// the native smart extract produces from the same snapshot.
func TestStreamingCropMatchesNativeSmartExtractPack(t *testing.T) {
	pack := issue113Pack(t)
	ctx := context.Background()
	src := sikkimClipFixture(t)
	bounds := [4]float64{88.81, 27.38, 88.82, 27.39}
	work := t.TempDir()
	if err := osmiumToGeoJSONSeq(ctx, pack, src, bounds, work, func(string) {}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(work, "all.geojsonseq"))
	native := t.TempDir()
	e := regionalEnvelope(bounds)
	crop := filepath.Join(native, "crop.osm.pbf")
	if err := runPack(ctx, pack, "osmium", "extract", "-b", strings.Join([]string{ftoa(e[0]), ftoa(e[1]), ftoa(e[2]), ftoa(e[3])}, ","), "-s", "smart", "-o", crop, src); err != nil {
		t.Fatal(err)
	}
	if err := exportPreparationFeatures(ctx, pack, crop, native, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(filepath.Join(native, "all.geojsonseq"))
	if len(want) == 0 || !bytes.Contains(want, []byte("Nathu La Rd")) || !bytes.Contains(want, []byte(`"natural":"water"`)) {
		t.Fatalf("native reference lost geography: %s", want)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("streaming route:\n%s\nnative route:\n%s", got, want)
	}
}

func ftoa(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// When the basic vector provider refuses, the operator must see why no basic
// map arrived instead of a silently skipped fallback.
func TestBasicVectorProviderFailureIsReported(t *testing.T) {
	s, _, _ := open(t)
	defer s.Close()
	plan, err := planCircle(mapCircle{Lat: 27.3830, Lon: 88.8170, Radius: 1000})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	p := newMapProvider()
	p.areaTestInterval = time.Millisecond
	p.overpass = server.URL
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: plan.Request.Lat, Lon: plan.Request.Lon, RadiusM: plan.Request.Radius, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	work, err := s.basicWork(context.Background(), plan)
	if err != nil {
		t.Fatal(err)
	}
	j := &prepJob{basic: work, owner: s, state: prepJobState{ID: id}}
	ctx := context.WithValue(context.Background(), mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	if err := s.tryFastBasicVector(ctx, p, j, plan, false); err != nil {
		t.Fatalf("a provider gap must leave Enhanced free to proceed: %v", err)
	}
	st := j.snapshot()
	if st.UsableMapID != "" || !strings.Contains(st.BasicPreviewError, "basic vector provider unavailable") {
		t.Fatalf("provider failure hidden: %+v", st)
	}
}

// The dashboard estimates on every edit, and an estimate holds the preparation
// slot. Download approved meanwhile must wait for it, not report a running job.
func TestDownloadWaitsForEstimateButNotForPreparation(t *testing.T) {
	terrainPreparation.Lock()
	if lockAfterEstimates() {
		t.Fatal("real preparation work was not refused")
	}
	estimateSlot.Lock()
	done := make(chan bool)
	go func() { done <- lockAfterEstimates() }()
	select {
	case <-done:
		t.Fatal("did not wait for the estimate")
	case <-time.After(150 * time.Millisecond):
	}
	terrainPreparation.Unlock()
	estimateSlot.Unlock()
	if !<-done {
		t.Fatal("slot not taken after the estimate finished")
	}
	terrainPreparation.Unlock()
}
