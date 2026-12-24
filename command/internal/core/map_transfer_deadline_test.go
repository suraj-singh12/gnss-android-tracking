package core

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// #124 audit D4: a regional download has no total deadline. These tests fail
// if a wall-clock limit (a context deadline or http.Client.Timeout) returns on
// the transfer, or if the stall watchdog or the job ceiling is removed.

type deadlineRecorder struct {
	base     http.RoundTripper
	gets     int
	deadline bool
}

func (d *deadlineRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodGet {
		d.gets++
		if _, ok := r.Context().Deadline(); ok {
			d.deadline = true
		}
	}
	return d.base.RoundTrip(r)
}

func TestRegionalTransferHasNoTotalDeadline(t *testing.T) {
	data := realMapSample(t, "delaware-latest.osm.pbf")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "delaware.osm.pbf", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	s := extensionStore(t)
	rec := &deadlineRecorder{base: server.Client().Transport}
	p := newMapProvider()
	// A non-zero client timeout must not survive into the transfer request.
	p.client = &http.Client{Transport: rec, Timeout: 30 * time.Minute}
	r := preparedRegion{address: server.URL + "/delaware-latest.osm.pbf", file: filepath.Join(s.path+".map-cache", "pbf", "delaware-latest.osm.pbf")}
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: 39.745, Lon: -75.548, RadiusM: 10000, ApprovedBytes: testMapAllowance})
	if err != nil {
		t.Fatal(err)
	}
	job := &prepJob{state: prepJobState{ID: id}}
	ctx := context.WithValue(context.Background(), mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	if _, err := s.acquirePreparationRegion(ctx, p, job, r, maxRegionalBytes); err != nil {
		t.Fatal(err)
	}
	if rec.gets == 0 || rec.deadline {
		t.Fatalf("transfer request carried a total deadline (gets=%d)", rec.gets)
	}
}

func TestProgressingTransferOutlivesStallWindowButStallStops(t *testing.T) {
	const chunks, chunk = 12, 1000
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(200)
		for i := 0; i < chunks; i++ {
			w.Write(make([]byte, chunk))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		if r.URL.Path == "/stall" {
			<-r.Context().Done()
			return
		}
		w.Write(make([]byte, 100000-chunks*chunk))
	}))
	defer server.Close()
	dir := t.TempDir()
	// Total time (~720 ms) exceeds the 300 ms stall window: steady progress must finish.
	_, n, err := resumableFetch(context.Background(), server.Client(), server.URL+"/ok", filepath.Join(dir, "ok.partial"), 1<<30, 300*time.Millisecond, "test", noRedirect, nil, nil)
	if err != nil || n != 100000 {
		t.Fatalf("progressing transfer cut off: %d bytes, %v", n, err)
	}
	// Same pace, then silence: the stall watchdog must stop it.
	_, _, err = resumableFetch(context.Background(), server.Client(), server.URL+"/stall", filepath.Join(dir, "stall.partial"), 1<<30, 300*time.Millisecond, "test", noRedirect, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "no data for") {
		t.Fatalf("stalled transfer not stopped: %v", err)
	}
}

func TestMapJobCeilingStaysSixHours(t *testing.T) {
	if mapJobCeiling != 6*time.Hour {
		t.Fatalf("job ceiling changed to %s", mapJobCeiling)
	}
}
