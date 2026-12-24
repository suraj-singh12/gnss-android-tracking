package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Hold the next response until the previous commit is independently visible.
// No timing threshold or accelerated request rate can make a buffered loop pass.
func TestMapProgressivePublicationAndRecovery(t *testing.T) {
	for _, mode := range []string{"enhanced", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "progress.db")
			openDB := func() *Store {
				s, err := Open(path)
				if err != nil {
					t.Fatal(err)
				}
				s.SetEnhancedMapEnabled(true)
				s.SweepPrepJobRows()
				t.Cleanup(func() { s.Close() })
				return s
			}
			s := openDB()
			if mode == "enhanced" {
				installFakeActivePrepPack(t, s, "exit 1")
			}
			c := mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000}
			plan, err := planCircle(c)
			if err != nil || len(plan.Chunks) != 9 {
				t.Fatalf("plan: %v / %d", err, len(plan.Chunks))
			}
			id := canonicalLegacyMapID(c)
			if mode == "legacy" {
				if _, err := s.createMapJob(c, nil, true); err != nil {
					t.Fatal(err)
				}
			}
			var hits atomic.Int32
			blocked := make(chan int32, 2)
			release := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/overpass" {
					http.Error(w, "catalog outage", 500)
					return
				}
				n := hits.Add(1)
				if n == 2 || n == 3 {
					blocked <- n
					select {
					case <-release:
					case <-r.Context().Done():
						return
					case <-time.After(15 * time.Second):
						http.Error(w, "fixture stalled", 500)
						return
					}
				}
				fmt.Fprintf(w, `{"elements":[{"type":"way","id":%d,"tags":{"highway":"track"},"geometry":[{"lat":27.376,"lon":88.772},{"lat":27.377,"lon":88.773}]}]}`, n)
			}))
			defer srv.Close()
			defer close(release)
			p := newMapProvider()
			p.catalog = srv.URL + "/catalog.json"
			p.overpass = srv.URL + "/overpass"
			p.areaTestInterval = 10 * time.Millisecond
			start := func() (<-chan struct{}, context.CancelFunc, string) {
				w := httptest.NewRecorder()
				post := func(path string) *http.Request {
					return httptest.NewRequest("POST", path, strings.NewReader(`{"lat":27.37681,"lon":88.77247,"radius_m":5000,"approved_bytes":1000000000}`))
				}
				if mode == "legacy" {
					if !s.legacyAcquireHTTP(w, post("/local/maps/"+id+"/acquire"), p) || w.Code != 200 {
						t.Fatal(w.Body.String())
					}
					j := currentLegacyJob()
					return j.done, j.cancel, id
				}
				if !s.mapPrepareHTTP(w, post("/local/map-prepare"), p) || w.Code != 200 {
					t.Fatal(w.Body.String())
				}
				j := currentPrepJob()
				return j.done, j.cancel, j.snapshot().ID
			}
			done, cancel, jobID := start()
			wait := func() {
				select {
				case <-done:
				case <-time.After(10 * time.Second):
					t.Fatal("job did not finish")
				}
			}
			check := func(n int, want string) {
				t.Helper()
				var st basicProgress
				var usable string
				if mode == "enhanced" {
					state, e := s.loadPrepJobRecord(jobID)
					if e != nil || state == nil {
						t.Fatalf("missing checkpoint %v", e)
					}
					st, usable = state.basicProgress, state.UsableMapID
				} else {
					state, e := s.loadLegacyJobRecord(jobID)
					if e != nil || state == nil {
						t.Fatalf("missing checkpoint %v", e)
					}
					st, usable = state.basicProgress, state.UsableMapID
				}
				if usable != id || st.BasicChunksReady != n || st.BasicChunksTotal != 9 || st.BasicCoverage != want {
					t.Fatalf("wrong durable readiness %q %+v", usable, st)
				}
			}
			var firstKey string
			for i := 1; i <= 2; i++ {
				select {
				case <-blocked:
				case <-time.After(8 * time.Second):
					t.Fatal("next request not issued")
				}
				check(i, "partial")
				if i == 1 {
					if err := s.db.QueryRow("SELECT chunk_key FROM offline_map_chunks WHERE map_id=? AND vector IS NOT NULL", id).Scan(&firstKey); err != nil {
						t.Fatal(err)
					}
					for _, ch := range plan.Chunks {
						b := ch.Bounds
						if b[0] <= c.Lon && c.Lon <= b[2] && b[1] <= c.Lat && c.Lat <= b[3] && ch.Key != firstKey {
							t.Fatalf("first key %s misses centre %s", firstKey, ch.Key)
						}
					}
					rw := httptest.NewRecorder()
					if !s.mapJobRequest(rw, httptest.NewRequest("GET", "/local/maps/"+id+"/chunks/"+firstKey+"?layer=vector", nil), p) || rw.Code != 200 || validateMap(rw.Body.Bytes()) != nil {
						t.Fatal("first chunk cannot be opened")
					}
					for _, m := range []Message{message(t, 1, 0, 0, 0, 4), emergency(t, 2, 1)} {
						started := time.Now()
						ingest(t, s, m)
						t.Logf("durable %s while next request blocked: %v", m.Type, time.Since(started))
					}
					release <- struct{}{}
				}
			}
			before, err := s.transferState(jobID)
			if err != nil || before.Received == 0 {
				t.Fatal("missing charges", err)
			}
			if mode == "enhanced" {
				cancel()
				wait()
				if st := currentPrepJob().snapshot(); !st.Cancelled || st.Stage != prepStageCancelled {
					t.Fatalf("fallback lost cancellation: %s", st.Stage)
				}
			}
			// Stop the Legacy worker in flight through Store.Close. Reopen both modes.
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			wait()
			s = openDB()
			check(2, "partial")
			if mode == "legacy" {
				if st, e := s.loadLegacyJobRecord(jobID); e != nil || !st.PausedOnRestart {
					t.Fatalf("restart status: %+v %v", st, e)
				}
			}
			// Corrupt one complete body while leaving its evidence intact.
			if _, err = s.db.Exec("UPDATE offline_map_chunks SET vector=? WHERE map_id=? AND chunk_key=?", []byte("{}"), id, firstKey); err != nil {
				t.Fatal(err)
			}
			done, _, _ = start()
			wait()
			check(9, "complete")
			if hits.Load() != 3+8 {
				t.Fatalf("retry must request 7 missing and 1 invalid, total calls=%d", hits.Load())
			}
			after, err := s.transferState(jobID)
			if err != nil || after.Allowance != before.Allowance || after.Received <= before.Received {
				t.Fatalf("ledger before=%+v after=%+v %v", before, after, err)
			}
			done, _, _ = start()
			wait()
			check(9, "complete")
			if hits.Load() != 11 {
				t.Fatal("warm retry downloaded verified chunks")
			}
		})
	}
}

// A failed checkpoint must not expose a second vector without its matching
// durable partial count. Retry reuses the first commit and the same ledger.
func TestMapProgressiveCheckpointFailure(t *testing.T) {
	s, _, _ := open(t)
	defer s.Close()
	plan, err := planCircle(mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000})
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		fmt.Fprint(w, `{"elements":[]}`)
	}))
	defer server.Close()
	p := newMapProvider()
	p.areaTestInterval = time.Millisecond
	p.overpass = server.URL
	if _, err := s.db.Exec(`CREATE TRIGGER fail_checkpoint BEFORE UPDATE OF state ON offline_map_jobs
 WHEN json_extract(NEW.state,'$.basic_chunks_ready')=2 BEGIN SELECT RAISE(ABORT,'checkpoint full'); END`); err != nil {
		t.Fatal(err)
	}
	attempt := func(plan mapPlan) (prepJobState, error) {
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
		err = s.tryFastBasicVector(ctx, p, j, plan, true)
		return j.snapshot(), err
	}
	st, err := attempt(plan)
	if err == nil || !strings.Contains(err.Error(), "checkpoint full") || st.BasicChunksReady != 1 {
		t.Fatalf("storage failure: %+v %v", st, err)
	}
	w, err := s.basicWork(context.Background(), plan)
	if err != nil || len(w.missing) != 8 {
		t.Fatalf("checkpoint rollback: %+v %v", w, err)
	}
	saved, err := s.loadPrepJobRecord(st.ID)
	if err != nil || saved == nil || saved.BasicChunksReady != 1 {
		t.Fatalf("lost first checkpoint: %+v %v", saved, err)
	}
	if _, err = s.db.Exec("DROP TRIGGER fail_checkpoint"); err != nil {
		t.Fatal(err)
	}
	if st, err = attempt(plan); err != nil || st.BasicCoverage != "complete" || requests.Load() != 10 {
		t.Fatalf("recovery: %+v %v hits=%d", st, err, requests.Load())
	}
	wide, err := planCircle(mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 20000})
	if err != nil || len(wide.Chunks) != 49 {
		t.Fatalf("wide plan: %d %v", len(wide.Chunks), err)
	}
	if st, err = attempt(wide); err != nil || st.VectorReady || requests.Load() != 10 {
		t.Fatalf("quick-route limit bypassed: %+v %v", st, err)
	}
}

// Exercise the real preview quota without allocating a 256 MiB fixture.
// The regional endpoint is a deliberate stop just beyond the preview.
func TestEnhancedPreviewCapacity(t *testing.T) {
	for _, fatal := range []bool{false, true} {
		t.Run(fmt.Sprintf("fatal=%t", fatal), func(t *testing.T) {
			s, _, _ := open(t)
			req := preparationRequest{Lat: 27.37681, Lon: 88.77247, RadiusM: 5000, ApprovedBytes: testMapAllowance}
			plan, err := planCircle(req.circle())
			if err != nil {
				t.Fatal(err)
			}
			id, _, err := s.beginPreparationTransfer(req)
			if err != nil {
				t.Fatal(err)
			}
			setup := `CREATE TEMP VIEW offline_map_tiles AS
				WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<4095)
				SELECT zeroblob(65536) AS data FROM n`
			if fatal {
				// Same error text as the quota, but a real database write failure.
				setup = `CREATE TRIGGER fail_preview BEFORE UPDATE OF vector ON offline_map_chunks
					WHEN length(NEW.vector)>65536 BEGIN SELECT RAISE(ABORT,'chunk library storage budget exceeded (256 MiB); previous valid assets retained'); END`
			}
			if _, err := s.db.Exec(setup); err != nil {
				t.Fatal(err)
			}
			var chunks, regions atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/region.osm.pbf" {
					// The regional route now runs beside the basic route. Stop it
					// only after the second preview request has been decided.
					for i := 0; i < 500 && chunks.Load() < 2 && r.Context().Err() == nil; i++ {
						time.Sleep(10 * time.Millisecond)
					}
					time.Sleep(200 * time.Millisecond)
					if r.Context().Err() != nil {
						return
					}
					regions.Add(1)
					http.Error(w, "regional fixture stop", 404)
					return
				}
				if chunks.Add(1) == 1 {
					fmt.Fprint(w, `{"elements":[]}`)
					return
				}
				fmt.Fprintf(w, `{"elements":[{"id":9,"tags":{"name":"%s"},"geometry":[{"lat":27.37,"lon":88.77},{"lat":27.38,"lon":88.78}]}]}`, strings.Repeat("x", 65536))
			}))
			defer srv.Close()
			p := newMapProvider()
			p.overpass = srv.URL + "/overpass"
			p.areaTestInterval = time.Millisecond
			p.rememberPreparationRegions(plan.Bounds, []preparedRegion{{address: srv.URL + "/region.osm.pbf", file: filepath.Join(t.TempDir(), "region.osm.pbf")}})
			job := &prepJob{owner: s, state: prepJobState{ID: id}}
			err = s.prepPipeline(context.Background(), p, job, plan, t.TempDir(), t.TempDir())
			if err == nil || chunks.Load() != 2 || (!fatal && regions.Load() == 0) {
				t.Fatalf("preview requests=%d regional requests=%d err=%v", chunks.Load(), regions.Load(), err)
			}
			if fatal && !strings.Contains(err.Error(), "saving verified basic geography") {
				t.Fatal(err)
			}
			saved, err := s.loadPrepJobRecord(id)
			if err != nil || saved == nil || saved.UsableMapID != canonicalLegacyMapID(req.circle()) || saved.BasicChunksReady != 1 || saved.BasicCoverage != "partial" {
				t.Fatalf("lost durable preview: %+v %v", saved, err)
			}
			if fatal && saved.BasicPreviewError != "" || !fatal && !strings.Contains(saved.BasicPreviewError, "chunk library storage budget exceeded") {
				t.Fatalf("wrong preview diagnostic: %q", saved.BasicPreviewError)
			}
			t.Logf("preview requests=%d, regional requests=%d, saved=%d/%d, optional failure=%q", chunks.Load(), regions.Load(), saved.BasicChunksReady, saved.BasicChunksTotal, saved.BasicPreviewError)
			transfer, err := s.transferState(id)
			if err != nil || transfer.Received < 65536 || transfer.Allowance != testMapAllowance {
				t.Fatalf("ledger: %+v %v", transfer, err)
			}
		})
	}
}

func TestLegacyInterruptedChunkCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000}
	m, err := s.createMapJob(c, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := planCircle(c)
	if err != nil || len(plan.Chunks) != 9 {
		t.Fatalf("plan: %v / %d", err, len(plan.Chunks))
	}
	// Simulate process loss between the body commit and job snapshot.
	if err = s.saveMapJobRecord(m.ID, "legacy", legacyJobState{ID: m.ID, MapID: m.ID, Mode: "legacy", Stage: acquireStageVector}); err != nil {
		t.Fatal(err)
	}
	for _, ch := range plan.Chunks[:2] {
		b := mustJSON(map[string]any{"type": "FeatureCollection", "features": []any{}, "requested_bounds": ch.Bounds, "acquisition": "complete"})
		if err = s.writeChunk(context.Background(), m.ID, ch.Key, "vector", b, chunkEvidence{Status: "complete", Bytes: len(b)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec("UPDATE offline_map_chunks SET vector=? WHERE map_id=? AND chunk_key=?", []byte("{}"), m.ID, plan.Chunks[1].Key); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.SweepPrepJobRows()
	st, err := s.loadLegacyJobRecord(m.ID)
	if err != nil || st == nil || !st.PausedOnRestart || !st.VectorReady || st.UsableMapID != m.ID || st.basicProgress != coverage(1, 9) {
		t.Fatalf("restart: %+v %v", st, err)
	}
}

// The newest job in each mode owns that mode's recovery state. Completion
// supersedes its own older attempts, without hiding the other mode's work.
func TestMapRecoveryPrecedence(t *testing.T) {
	s, _, _ := open(t)
	s.SetEnhancedMapEnabled(true)
	save := func(t *testing.T, mode, id, stage string, order int) {
		t.Helper()
		raw := mustJSON(map[string]any{"id": id, "mode": mode, "stage": strings.TrimSuffix(stage, "-final"), "recoverable": stage == "failed"})
		if _, err := s.db.Exec(saveMapJobSQL, id, mode, string(raw), fmt.Sprintf("2026-12-14T09:00:%02dZ", order)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, want string, active bool) {
		t.Helper()
		w := httptest.NewRecorder()
		s.legacyAcquireHTTP(w, httptest.NewRequest("GET", "/local/map-acquisition-active", nil), nil)
		var result struct {
			Mode   string
			Active bool
			State  json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != 200 || result.Active != active {
			t.Fatalf("unexpected status: %s", w.Body)
		}
		var st struct{ ID string }
		if string(result.State) != `"none"` {
			if err := json.Unmarshal(result.State, &st); err != nil {
				t.Fatal(err)
			}
		}
		if result.Mode != want || st.ID != want {
			t.Fatalf("want %q, got %s", want, w.Body)
		}
	}
	check(t, "", false)
	stages := []string{"complete", "cancelled", "paused", "failed", "failed-final"}
	for _, newer := range []string{"legacy", "enhanced"} {
		older := "legacy"
		if newer == "legacy" {
			older = "enhanced"
		}
		save(t, newer, "superseded-"+newer, "paused", 0)
		for _, first := range stages {
			for _, second := range stages {
				t.Run(older+"-"+first+"/"+newer+"-"+second, func(t *testing.T) {
					save(t, older, older, first, 1)
					save(t, newer, newer, second, 2)
					want := newer
					if second == "complete" || second == "failed-final" {
						want = older
						if first == "complete" || first == "failed-final" {
							want = ""
						}
					}
					check(t, want, false)
				})
			}
		}
	}
	// A live worker beats every persisted outcome in the other mode.
	for _, mode := range []string{"legacy", "enhanced"} {
		t.Run(mode+"-active", func(t *testing.T) {
			other := "legacy"
			if mode == "legacy" {
				other = "enhanced"
				legacyJobs.Lock()
				old := legacyJobs.job
				legacyJobs.job = &legacyJob{owner: s, state: legacyJobState{ID: mode, Stage: acquireStageVector}}
				legacyJobs.Unlock()
				defer func() { legacyJobs.Lock(); legacyJobs.job = old; legacyJobs.Unlock() }()
			} else {
				prepJobs.Lock()
				old := prepJobs.job
				prepJobs.job = &prepJob{owner: s, state: prepJobState{ID: mode, Stage: prepStageDownload}}
				prepJobs.Unlock()
				defer func() { prepJobs.Lock(); prepJobs.job = old; prepJobs.Unlock() }()
			}
			for _, stage := range stages {
				t.Run(other+"-"+stage, func(t *testing.T) {
					save(t, other, other, stage, 3)
					check(t, mode, true)
				})
			}
		})
	}
	s.SetEnhancedMapEnabled(false)
	save(t, "legacy", "legacy", "paused", 1)
	save(t, "enhanced", "enhanced", "cancelled", 2)
	check(t, "legacy", false)
}

// The first verified basic area must become usable while the regional source
// is still transferring (P0 cold-acquisition critical path, #124).
func TestBasicGeographyUsableDuringRegionalTransfer(t *testing.T) {
	s, _, _ := open(t)
	req := preparationRequest{Lat: 27.3830, Lon: 88.8170, RadiusM: 1000, ApprovedBytes: testMapAllowance}
	plan, err := planCircle(req.circle())
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := s.beginPreparationTransfer(req)
	if err != nil {
		t.Fatal(err)
	}
	job := &prepJob{owner: s, state: prepJobState{ID: id}}
	var usableWhileRegionalOpen, regionalStarted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/region.osm.pbf" {
			regionalStarted.Store(true)
			for i := 0; i < 500 && job.snapshot().UsableMapID == ""; i++ {
				time.Sleep(10 * time.Millisecond)
			}
			usableWhileRegionalOpen.Store(job.snapshot().UsableMapID != "")
			http.Error(w, "regional fixture stop", 404)
			return
		}
		// A slow provider: the basic answer arrives only after the regional
		// transfer has started, which a serial pipeline can never satisfy.
		for i := 0; i < 300 && !regionalStarted.Load(); i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if !regionalStarted.Load() {
			http.Error(w, "regional route never started", 500)
			return
		}
		fmt.Fprint(w, `{"elements":[{"id":9,"tags":{"highway":"track"},"geometry":[{"lat":27.383,"lon":88.817},{"lat":27.384,"lon":88.818}]}]}`)
	}))
	defer srv.Close()
	p := newMapProvider()
	p.overpass = srv.URL + "/overpass"
	p.areaTestInterval = time.Millisecond
	p.rememberPreparationRegions(plan.Bounds, []preparedRegion{{address: srv.URL + "/region.osm.pbf", file: filepath.Join(t.TempDir(), "region.osm.pbf")}})
	if err := s.prepPipeline(context.Background(), p, job, plan, t.TempDir(), t.TempDir()); err == nil {
		t.Fatal("fixture regional stop should fail Enhanced")
	}
	if !usableWhileRegionalOpen.Load() {
		t.Fatal("basic geography was not usable before the regional transfer ended")
	}
	if st := job.snapshot(); st.UsableMapID != canonicalLegacyMapID(req.circle()) || st.EnhancedReady {
		t.Fatalf("basic readiness must stay distinct from Enhanced: %+v", st)
	}
}
