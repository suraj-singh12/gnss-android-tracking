package core

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Only the focused hosted provider lane runs this test. It reads one approved
// Skadi object and leaves the vector and land-cover providers untouched.
func TestDEMReportedFieldLiveSkadi(t *testing.T) {
	if os.Getenv("GNSS_ISSUE118_LIVE") != "1" {
		t.Skip("requires the bounded live Skadi lane")
	}
	request := mapCircle{Lat: 27.37681, Lon: 88.77247, Radius: 5000}
	plan, err := planCircle(request)
	if err != nil || len(plan.SourceTiles) != 1 || plan.SourceTiles[0] != "N27E088.hgt" || len(plan.Chunks) != 9 {
		t.Fatalf("unexpected exact field plan: %v %d %v", plan.SourceTiles, len(plan.Chunks), err)
	}
	p := newMapProvider()
	db := filepath.Join(t.TempDir(), "command.sqlite")
	s, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p.demCache = db + ".map-cache"
	id, _, err := s.beginPreparationTransfer(preparationRequest{Lat: request.Lat, Lon: request.Lon, RadiusM: request.Radius, ApprovedBytes: demCompressedLimit})
	if err != nil {
		t.Fatal(err)
	}
	name := plan.SourceTiles[0]
	address := p.dem + "/" + name[:3] + "/" + name + ".gz"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{s: s, id: id, fixed: true})
	stop, stopTransfer := context.WithCancel(ctx)
	defer stopTransfer()
	report := DEMReport{}
	started := time.Now()
	_, err = p.cachedDEMTile(stop, name, address, &report, func(event DEMProgress) {
		if event.SourceRetained != nil && *event.SourceRetained > 0 && event.Stage == "downloading" {
			stopTransfer()
		}
	})
	if !errors.Is(err, context.Canceled) || len(report.Attempts) != 1 || report.Attempts[0].RetainedBytes <= 0 {
		t.Fatalf("live source did not leave a resumable prefix: %v %+v", err, report.Attempts)
	}
	first := report.Attempts[0]
	if first.HTTPStatus == nil || *first.HTTPStatus != 200 || first.CompressedBytes == nil || *first.CompressedBytes != first.RetainedBytes {
		t.Fatalf("live interruption accounting differs from saved prefix: %+v", first)
	}
	partial := demPartialPath(filepath.Join(p.demCache, "dem-partials"), name, address)
	identity, _ := readSourcePartial(partial)
	resumed := newMapProvider()
	resumed.demCache = p.demCache
	raw, err := resumed.cachedDEMTile(ctx, name, address, &report, nil)
	if err != nil || len(raw) != demRawSize || len(report.Attempts) != 2 {
		t.Fatalf("live resume failed: %v %d %+v", err, len(raw), report.Attempts)
	}
	second := report.Attempts[1]
	if second.HTTPStatus == nil || *second.HTTPStatus != 206 || second.CompressedBytes == nil || second.ResumedFrom != first.RetainedBytes || *first.CompressedBytes+*second.CompressedBytes != identity.Total {
		t.Fatalf("live transfer differed from one full representation: %+v %+v", first, second)
	}
	for _, chunk := range plan.Chunks {
		if _, err := resumed.acquireDEMReport(ctx, chunk.Bounds, map[string]bool{"elevation": true}, &report, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(report.Attempts) != 2 || len(report.CachedTiles) != len(plan.Chunks) {
		t.Fatalf("field chunks fetched the live source again: %d attempts, %d cached", len(report.Attempts), len(report.CachedTiles))
	}
	if paths, err := s.acquireDEMTiles(ctx, resumed, t.TempDir(), plan.Bounds, nil); err != nil || len(paths) != 1 {
		t.Fatalf("enhanced mode could not stage the same source: %v %v", paths, err)
	}
	if state, err := s.transferState(id); err != nil || state.Received != identity.Total || state.Charged != state.Received {
		t.Fatalf("unexpected live ledger accounting: %+v %v", state, err)
	}
	t.Logf("source=%s validator=%q initial_http=%d range_http=%d retained=%d resumed=%d total=%d decoded_sha256=%x legacy_chunks=%d enhanced_sources=1 elapsed=%s", address, identity.ifRange(), *first.HTTPStatus, *second.HTTPStatus, first.RetainedBytes, *second.CompressedBytes, identity.Total, sha256.Sum256(raw), len(plan.Chunks), time.Since(started))
}
