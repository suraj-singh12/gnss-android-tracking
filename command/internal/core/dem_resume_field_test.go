package core

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDEMReportedFieldAreaSlowTransfer(t *testing.T) {
	plan, err := planCircle(mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000})
	if err != nil || len(plan.Chunks) != 9 || strings.Join(plan.SourceTiles, ",") != "N27E088.hgt" {
		t.Fatalf("reported plan: %d chunks, %v source tiles, error %v", len(plan.Chunks), plan.SourceTiles, err)
	}
	data := compressedDEM(t, 27, 88)
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests = append(requests, r.URL.Path+" "+r.Header.Get("Range"))
		mu.Unlock()
		w.Header().Set("ETag", `"field-fixture-v1"`)
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		for start := 0; start < len(data); {
			end := min(start+len(data)/8, len(data))
			if _, err := w.Write(data[start:end]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			start = end
			select {
			case <-r.Context().Done():
				return
			case <-time.After(45 * time.Millisecond):
			}
		}
	}))
	defer server.Close()
	p := newMapProvider()
	p.dem = server.URL
	p.demCache = t.TempDir()
	p.demTestStallTimeout = 250 * time.Millisecond
	p.demTestBackoff = time.Millisecond
	report := DEMReport{}
	started := time.Now()
	for _, chunk := range plan.Chunks {
		if _, err = p.acquireDEMReport(context.Background(), chunk.Bounds, map[string]bool{"elevation": true}, &report, nil); err != nil {
			break
		}
	}
	mu.Lock()
	initialRequests := append([]string(nil), requests...)
	mu.Unlock()
	t.Logf("bounds=%v areas=%d gzip_bytes=%d elapsed=%s requests=%v", plan.Bounds, len(plan.Chunks), len(data), time.Since(started), initialRequests)
	for _, attempt := range report.Attempts {
		if attempt.CompressedBytes != nil {
			t.Logf("attempt=%d bytes=%d stage=%s outcome=%s error=%s", attempt.Number, *attempt.CompressedBytes, attempt.Stage, attempt.Outcome, attempt.Error)
		}
	}
	if err != nil || len(initialRequests) != 1 || len(report.CachedTiles) != 8 {
		t.Fatalf("want one steadily progressing source and eight verified reuses: %v, %d requests, %d cache hits", err, len(initialRequests), len(report.CachedTiles))
	}
	for _, request := range []mapCircle{
		{Lat: 27.37681, Lon: 88.77247, Radius: 10000},
		{Lat: 27.37681, Lon: 88.78447, Radius: 5000},
	} {
		larger, err := planCircle(request)
		if err != nil || strings.Join(larger.SourceTiles, ",") != "N27E088.hgt" {
			t.Fatalf("overlap plan: %v %v", larger.SourceTiles, err)
		}
		cached, remaining, retained := demTransferEstimate(p, p.demCache, larger.SourceTiles)
		if cached != 1 || remaining != 0 || retained != 0 {
			t.Fatalf("overlap did not find the verified source: %d %d %d", cached, remaining, retained)
		}
		for _, chunk := range larger.Chunks {
			if _, err = p.acquireDEM(context.Background(), chunk.Bounds, map[string]bool{"elevation": true}); err != nil {
				t.Fatal(err)
			}
		}
	}
	mu.Lock()
	newRequests := len(requests)
	mu.Unlock()
	if newRequests != 1 {
		t.Fatalf("overlap repeated source requests: %d", newRequests)
	}
}

func TestDEMReportedFieldAreaResumeAcrossModesAndRestart(t *testing.T) {
	data := compressedDEM(t, 27, 88)
	const prefix = 49152
	for _, mode := range []string{"legacy", "enhanced"} {
		t.Run(mode, func(t *testing.T) {
			var mu sync.Mutex
			var requests []string
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests = append(requests, r.Header.Get("Range"))
				mu.Unlock()
				if r.URL.Path != "/N27/N27E088.hgt.gz" {
					t.Errorf("unexpected tile: %s", r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("ETag", `"field-source"`)
				if r.Header.Get("Range") == "" {
					w.Header().Set("Content-Length", fmt.Sprint(len(data)))
					w.Write(data[:prefix])
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", prefix) || r.Header.Get("If-Range") != `"field-source"` {
					t.Errorf("bad resume request: %s %s", r.Header.Get("Range"), r.Header.Get("If-Range"))
					http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(data)-prefix))
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", prefix, len(data)-1, len(data)))
				w.WriteHeader(http.StatusPartialContent)
				w.Write(data[prefix:])
			}))
			defer provider.Close()
			dir := t.TempDir()
			db := filepath.Join(dir, "command.sqlite")
			work := filepath.Join(dir, "staged")
			if err := os.Mkdir(work, 0700); err != nil {
				t.Fatal(err)
			}
			open := func() *Store {
				s, err := Open(db)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			makeProvider := func() *mapProvider {
				p := newMapProvider()
				p.dem = provider.URL
				return p
			}
			s := open()
			c := mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000}
			plan, err := planCircle(c)
			if err != nil {
				t.Fatal(err)
			}
			components := map[string]bool{"hillshade": true, "contours": true, "elevation": true}
			var id string
			if mode == "legacy" {
				m, err := s.createMapJob(c, components, true)
				if err != nil {
					t.Fatal(err)
				}
				id = m.ID
				if err := s.approveMapTransfer(id, mapTransferLimit); err != nil {
					t.Fatal(err)
				}
			} else {
				id, _, err = s.beginPreparationTransfer(preparationRequest{Lat: c.Lat, Lon: c.Lon, RadiusM: c.Radius, ApprovedBytes: mapTransferLimit})
				if err != nil {
					t.Fatal(err)
				}
			}
			acquire := func(ctx context.Context, p *mapProvider, emit demObserver, all bool) error {
				if mode == "enhanced" {
					ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
					paths, err := s.acquireDEMTiles(ctx, p, work, plan.Bounds, emit)
					if err == nil && len(paths) != 1 {
						t.Fatalf("want one enhanced source, got %v", paths)
					}
					return err
				}
				for _, chunk := range plan.Chunks {
					if err := s.acquireMapChunk(ctx, p, id, chunk.Key, "terrain", emit); err != nil || !all {
						return err
					}
				}
				return nil
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// Stop after the exact prefix was written. This mirrors closing the
			// browser request or stopping the enhanced background job.
			stopAfterPrefix := func(event DEMProgress) {
				if event.SourceRetained != nil && *event.SourceRetained == prefix {
					cancel()
				}
			}
			// Throttled source progress can miss the exact last write, so arm a
			// short idle watchdog that leaves the source prefix on disk as well.
			p := makeProvider()
			p.demTestStallTimeout = 500 * time.Millisecond
			p.demTestBackoff = time.Second
			err = acquire(ctx, p, stopAfterPrefix, false)
			if err == nil {
				t.Fatal("interruption reported as success")
			}
			s.Close()
			s = open()
			defer s.Close()
			p = makeProvider()
			cache := db + ".map-cache"
			cached, remaining, retained := demTransferEstimate(p, cache, plan.SourceTiles)
			if cached != 0 || remaining != int64(len(data)-prefix) || retained != prefix {
				t.Fatalf("retained prefix estimate=%d/%d/%d", cached, remaining, retained)
			}
			before, err := s.transferState(id)
			if err != nil || before.Received != prefix || before.Allowance != mapTransferLimit {
				t.Fatalf("lost original ledger: %+v %v", before, err)
			}
			if err := acquire(context.Background(), p, nil, true); err != nil {
				t.Fatal(err)
			}
			after, err := s.transferState(id)
			if err != nil || after.Received != int64(len(data)) || after.Charged != after.Received || after.Allowance != before.Allowance {
				t.Fatalf("resume charged duplicate or lost bytes: %+v %v", after, err)
			}
			cached, remaining, retained = demTransferEstimate(p, cache, plan.SourceTiles)
			if cached != 1 || remaining != 0 || retained != 0 {
				t.Fatalf("completed source estimate=%d/%d/%d", cached, remaining, retained)
			}
			if mode == "enhanced" {
				stagedPath := filepath.Join(work, "N27E088.hgt")
				staged, err := os.ReadFile(stagedPath)
				if err != nil || len(staged) != demRawSize {
					t.Fatal("native HGT shape", len(staged), err)
				}
				verified, err := os.ReadFile(filepath.Join(cache, "N27E088.hgt"))
				if err != nil || !bytes.Equal(verified, staged) {
					t.Fatal("staged source differs from verified cache", err)
				}
				numeric, err := assembleElevationGrid(context.Background(), []string{stagedPath}, plan.Bounds, components, nil)
				if err != nil {
					t.Fatal(err)
				}
				grid, err := decodeTerrain(numeric)
				if err != nil || grid.Datum != "EGM96" || grid.ArcSeconds != 1 || grid.Columns < 300 || grid.Rows < 300 {
					t.Fatalf("native 5 km numeric grid: %dx%d %v %v", grid.Columns, grid.Rows, grid.Datum, err)
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if len(requests) != 2 || requests[0] != "" || requests[1] != fmt.Sprintf("bytes=%d-", prefix) {
				t.Fatal("request history", requests)
			}
			t.Logf("%s area=%v initial=%d retained=%d resumed=%d total=%d requests=%v", mode, c, before.Received, prefix, after.Received-before.Received, after.Received, requests)
		})
	}
}

func TestDEMResumeRejectsUnprovedRepresentation(t *testing.T) {
	old := compressedDEM(t, 27, 88)
	changed := compressedDEM(t, 28, 88)
	const offset = 4096
	for _, tc := range []struct {
		name, tag, encoding, expectedError string
		status                             int
		wrongEnd                           bool
	}{
		{name: "changed object restarts", status: 200, tag: `"v2"`, encoding: "gzip"},
		{name: "ignored range restarts", status: 200, tag: `"v1"`},
		{name: "wrong end", status: 206, tag: `"v1"`, wrongEnd: true, expectedError: "inconsistent resumed range"},
		{name: "wrong validator", status: 206, tag: `"v2"`, expectedError: "inconsistent resumed range"},
		{name: "weak validator", status: 206, tag: `W/"v1"`, expectedError: "inconsistent resumed range"},
		{name: "missing validator", status: 206, expectedError: "inconsistent resumed range"},
		{name: "changed content encoding", status: 206, tag: `"v1"`, encoding: "gzip", expectedError: "inconsistent resumed range"},
		{name: "unsatisfied range", status: 416, expectedError: "HTTP 416"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "bytes=4096-" || r.Header.Get("If-Range") != `"v1"` {
					t.Errorf("request did not bind prior bytes: %s %s", r.Header.Get("Range"), r.Header.Get("If-Range"))
				}
				w.Header().Set("ETag", tc.tag)
				w.Header().Set("Content-Encoding", tc.encoding)
				var payload []byte
				switch tc.status {
				case 200:
					payload = changed
				case 206:
					payload = old[offset:]
					end := len(old) - 1
					if tc.wrongEnd {
						end--
					}
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, end, len(old)))
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
				w.WriteHeader(tc.status)
				w.Write(payload)
			}))
			defer server.Close()
			p := newMapProvider()
			p.demCache = t.TempDir()
			const name = "N27E088.hgt"
			partial, _, err := p.openDEMPartial(name, server.URL)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(partial, old[:offset], 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(partial+".json", mustJSON(partialRecord{URL: server.URL, ETag: `"v1"`, Total: int64(len(old))}), 0600); err != nil {
				t.Fatal(err)
			}
			report := DEMReport{}
			var discarded bool
			raw, err := p.cachedDEMTile(context.Background(), name, server.URL, &report, func(ev DEMProgress) {
				discarded = discarded || strings.Contains(ev.Stage, "previous partial discarded")
			})
			if tc.expectedError == "" {
				if err != nil || len(raw) != demRawSize || !discarded || *report.Attempts[0].CompressedBytes != int64(len(changed)) {
					t.Fatalf("full fresh response was not accounted and verified: %v %d %v %+v", err, len(raw), discarded, report.Attempts)
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), tc.expectedError) || len(raw) != 0 {
					t.Fatalf("unsafe response accepted: %v %d", err, len(raw))
				}
				if len(report.Attempts) != 1 || report.Attempts[0].CompressedBytes != nil && *report.Attempts[0].CompressedBytes != 0 {
					t.Fatalf("invalid range body was read: %+v", report.Attempts)
				}
			}
			if _, err := os.Stat(partial); !os.IsNotExist(err) {
				t.Fatalf("unsafe or already committed partial was kept: %v", err)
			}
		})
	}
}
