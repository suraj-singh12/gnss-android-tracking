package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const maxRegionalOPL = 512 << 20

var errRegionalOPLBudget = errors.New("regional sources exceed the bounded expanded object budget")

// regionalClipPads are the margins, in degrees, added around the requested
// envelope when each regional source is reduced before combination. A way is
// kept whole when any of its nodes lies inside the padded box, so only a single
// segment longer than the margin can be lost; the wide margin is tried first
// and the narrow one only when the combined clip exceeds its bounded size.
var regionalClipPads = []float64{0.5, 0.1}

var errRegionalClipBudget = errors.New("combined regional sources exceed the supported processing size")

func checkRegionalSnapshot(regions []preparedRegion) (string, error) {
	if len(regions) < 2 || len(regions) > 3 {
		return "", errors.New("expected two or three regional sources")
	}
	var streams []regionalStream
	for _, r := range regions {
		h, err := readPBFHeader(r.sourcePath())
		if err != nil {
			return "", err
		}
		streams = append(streams, regionalStream{h.GetOsmosisReplicationBaseUrl(), h.GetOsmosisReplicationTimestamp(), h.GetOsmosisReplicationSequenceNumber()})
	}
	return matchingStreams(streams)
}

type regionalStream struct {
	Base     string `json:"base"`
	Stamp    int64  `json:"timestamp"`
	Sequence int64  `json:"sequence"`
}

func matchingStreams(publications []regionalStream) (string, error) {
	mismatch := errors.New("regional sources do not identify the same OpenStreetMap snapshot; retry after the publisher finishes its daily update, choose a smaller area or move away from the boundary")
	// Distinct regional streams use independent sequence counters. Compare
	// every timestamp and check repeated streams even when non-adjacent.
	var stamp int64
	var host string
	var streams []string
	sequences := map[string]int64{}
	for _, publication := range publications {
		base, ts, seq := publication.Base, publication.Stamp, publication.Sequence
		u, err := url.Parse(base)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || ts <= 0 || (stamp != 0 && (ts != stamp || u.Host != host)) {
			return "", mismatch
		}
		host, stamp = u.Host, ts
		if prev, ok := sequences[base]; ok {
			if seq <= 0 || prev != seq {
				return "", mismatch
			}
		} else {
			streams = append(streams, base)
			sequences[base] = seq
		}
	}
	if len(streams) == 1 {
		return fmt.Sprintf("%s · sequence %d · timestamp %d", streams[0], sequences[streams[0]], stamp), nil
	}
	return fmt.Sprintf("%s · timestamp %d", strings.Join(streams, " + "), stamp), nil
}

type oplEntity struct {
	kind byte
	id   int64
}

func (a oplEntity) before(b oplEntity) bool {
	return a.kind < b.kind || (a.kind == b.kind && a.id < b.id)
}

type regionalOPL struct {
	scan   *bufio.Scanner
	entity oplEntity
	total  int
}

func (s *regionalOPL) next() (bool, error) {
	if !s.scan.Scan() {
		return false, s.scan.Err()
	}
	line := s.scan.Bytes()
	s.total += len(line) + 1
	if s.total > maxRegionalOPL {
		return false, errRegionalOPLBudget
	}
	end := bytes.IndexByte(line, ' ')
	if end < 2 || !strings.ContainsRune("nwr", rune(line[0])) {
		return false, errors.New("invalid OpenStreetMap entity in regional source")
	}
	id, err := strconv.ParseInt(string(line[1:end]), 10, 64)
	order := byte(strings.IndexByte("nwr", line[0]) + 1)
	entity := oplEntity{order, id}
	if err != nil || id <= 0 || !s.entity.before(entity) || bytes.Contains(line[end:], []byte(" dD ")) {
		return false, errors.New("regional extract is not a sorted, live-only OpenStreetMap snapshot")
	}
	s.entity = entity
	return true, nil
}

// Identical duplicates are emitted once. Incompatible versions or content,
// tombstones and repeated/out-of-order IDs stop preparation before publication.
// Missing IDs are never interpreted as deletions.
func mergeRegionalOPL(ctx context.Context, first, second io.Reader, out io.Writer) error {
	return mergeRegionalStreams(ctx, []io.Reader{first, second}, out)
}

func mergeRegionalStreams(ctx context.Context, inputs []io.Reader, out io.Writer) error {
	if len(inputs) < 2 || len(inputs) > 3 {
		return errors.New("invalid regional stream count")
	}
	var active []*regionalOPL
	for _, r := range inputs {
		scan := bufio.NewScanner(r)
		scan.Buffer(make([]byte, 4096), 1<<20)
		s := &regionalOPL{scan: scan}
		if ok, err := s.next(); err != nil {
			return err
		} else if ok {
			active = append(active, s)
		}
	}
	w := bufio.NewWriterSize(out, 65536)
	total := 0
	for len(active) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		first := active[0]
		for _, s := range active[1:] {
			if s.entity.before(first.entity) {
				first = s
			}
		}
		entity, row := first.entity, first.scan.Bytes()
		// Compare every copy before advancing any scanner (Scan reuses its buffer).
		for _, s := range active {
			if s.entity != entity {
				continue
			}
			total += len(s.scan.Bytes()) + 1
			if total > maxRegionalOPL {
				return errRegionalOPLBudget
			}
			if !bytes.Equal(row, s.scan.Bytes()) {
				return fmt.Errorf("conflicting OpenStreetMap object %c%d in regional snapshots", "nwr"[entity.kind-1], entity.id)
			}
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
		next := active[:0]
		for _, s := range active {
			if s.entity == entity {
				ok, err := s.next()
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			next = append(next, s)
		}
		active = next
	}
	return w.Flush()
}

func prepareRegionalPair(ctx context.Context, packDir string, regions []preparedRegion, bounds [4]float64, work string, emit func(string)) error {
	if _, err := checkRegionalSnapshot(regions); err != nil {
		return err
	}
	var err error
	for _, pad := range regionalClipPads {
		if err = combineRegionalClips(ctx, packDir, regions, bounds, pad, work, emit); !errors.Is(err, errRegionalClipBudget) {
			break
		}
	}
	if err != nil {
		return err
	}
	merged := filepath.Join(work, "regional-union.osm.pbf")
	if err := exportPreparationFeatures(ctx, packDir, merged, work, true, emit); err != nil {
		return err
	}
	e := regionalEnvelope(bounds)
	seq := filepath.Join(work, "all.geojsonseq")
	cropped := filepath.Join(work, "cropped.geojsonseq")
	box := []string{fmt.Sprint(e[0]), fmt.Sprint(e[1]), fmt.Sprint(e[2]), fmt.Sprint(e[3])}
	args := []string{"-f", "GeoJSONSeq", "-lco", "RS=YES", "-clipsrc"}
	args = append(args, box...)
	args = append(args, cropped, seq)
	if err := runPack(ctx, packDir, "ogr2ogr", args...); err != nil {
		return err
	}
	if err := os.Remove(seq); err != nil {
		return err
	}
	return os.Rename(cropped, seq)
}

// combineRegionalClips reduces each verified regional source to the padded
// request box in a streaming pass, then merges the small clips object by
// object. Whole-region archives are never expanded, so memory and scratch use
// follow the requested area rather than the size of the regions.
func combineRegionalClips(ctx context.Context, packDir string, regions []preparedRegion, bounds [4]float64, pad float64, work string, emit func(string)) error {
	e := regionalEnvelope(bounds)
	box := [4]float64{math.Max(e[0]-pad, -180), math.Max(e[1]-pad, -90), math.Min(e[2]+pad, 180), math.Min(e[3]+pad, 90)}
	inputs := make([]io.Reader, len(regions))
	for i, r := range regions {
		clip := filepath.Join(work, fmt.Sprintf("regional-clip-%d.opl", i+1))
		defer os.Remove(clip)
		emit("cropping regional data to your area")
		if err := clipRegionalPBF(ctx, r.sourcePath(), box, clip, maxRegionalOPL); err != nil {
			if errors.Is(err, errRegionalOPLBudget) || errors.Is(err, errClipBudget) {
				return errRegionalClipBudget
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("regional source %d could not be cropped: %w", i+1, err)
		}
		f, err := os.Open(clip)
		if err != nil {
			return err
		}
		defer f.Close()
		inputs[i] = f
	}
	emit("combining compatible regional geographical data")
	union := filepath.Join(work, "regional-union.opl")
	defer os.Remove(union)
	out, err := os.OpenFile(union, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = mergeRegionalStreams(ctx, inputs, out)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if errors.Is(err, errRegionalOPLBudget) {
		return errRegionalClipBudget
	}
	if err != nil {
		return err
	}
	compact := filepath.Join(work, "regional-union-compact.opl")
	defer os.Remove(compact)
	if err := renumberOPL(ctx, union, compact); err != nil {
		return err
	}
	merged := filepath.Join(work, "regional-union.osm.pbf")
	if err := runPack(ctx, packDir, "osmium", "cat", "--overwrite", "-o", merged, compact); err != nil {
		return fmt.Errorf("regional snapshot could not be combined: %w", err)
	}
	if st, err := os.Stat(merged); err != nil || st.Size() > maxRegionalClipBytes {
		return errRegionalClipBudget
	}
	return nil
}
