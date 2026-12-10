package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const maxRegionalOPL = 512 << 20

func checkRegionalSnapshot(regions []preparedRegion) (string, error) {
	first, err := readPBFHeader(regions[0].sourcePath())
	if err != nil {
		return "", err
	}
	second, err := readPBFHeader(regions[1].sourcePath())
	if err != nil {
		return "", err
	}
	// Regional replication sequence numbers alone are not comparable. A
	// positive time and sequence in the exact same stream are mandatory.
	if first.GetOsmosisReplicationBaseUrl() == "" || first.GetOsmosisReplicationBaseUrl() != second.GetOsmosisReplicationBaseUrl() ||
		first.GetOsmosisReplicationTimestamp() <= 0 || first.GetOsmosisReplicationTimestamp() != second.GetOsmosisReplicationTimestamp() ||
		first.GetOsmosisReplicationSequenceNumber() <= 0 || first.GetOsmosisReplicationSequenceNumber() != second.GetOsmosisReplicationSequenceNumber() {
		return "", errors.New("regional sources do not identify the same OpenStreetMap snapshot; choose a smaller area or move away from the boundary")
	}
	return fmt.Sprintf("%s · sequence %d · timestamp %d", first.GetOsmosisReplicationBaseUrl(), first.GetOsmosisReplicationSequenceNumber(), first.GetOsmosisReplicationTimestamp()), nil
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
		return false, errors.New("regional source exceeds the bounded expanded object budget")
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
	scanner := func(r io.Reader) *regionalOPL {
		s := bufio.NewScanner(r)
		s.Buffer(make([]byte, 4096), 1<<20)
		return &regionalOPL{scan: s}
	}
	a, b := scanner(first), scanner(second)
	hasA, err := a.next()
	if err != nil {
		return err
	}
	hasB, err := b.next()
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(out, 65536)
	for hasA || hasB {
		if err := ctx.Err(); err != nil {
			return err
		}
		if a.total+b.total > maxRegionalOPL {
			return errors.New("regional sources exceed the bounded expanded object budget")
		}
		useA := hasA && (!hasB || !b.entity.before(a.entity))
		useB := hasB && (!hasA || !a.entity.before(b.entity))
		row := b.scan.Bytes()
		if useA {
			row = a.scan.Bytes()
		}
		if useA && useB && !bytes.Equal(row, b.scan.Bytes()) {
			return fmt.Errorf("conflicting OpenStreetMap object %c%d in regional snapshots", "nwr"[a.entity.kind-1], a.entity.id)
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
		if err := w.WriteByte('\n'); err != nil {
			return err
		}
		if useA {
			hasA, err = a.next()
			if err != nil {
				return err
			}
		}
		if useB {
			hasB, err = b.next()
			if err != nil {
				return err
			}
		}
	}
	return w.Flush()
}

func prepareRegionalPair(ctx context.Context, packDir string, regions []preparedRegion, bounds [4]float64, work string, emit func(string)) error {
	if _, err := checkRegionalSnapshot(regions); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	tool := filepath.Join(packDir, "bin", "osmium")
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	readers := make([]io.Reader, 0, 2)
	var children []*exec.Cmd
	defer func() {
		cancel()
		for _, cmd := range children {
			_ = cmd.Wait()
		}
	}()
	emit("combining compatible regional geographical data")
	for _, r := range regions {
		file, err := filepath.Abs(r.sourcePath())
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, tool, "cat", "-f", "opl", file)
		cmd.Env, cmd.Dir = packEnv(packDir), os.TempDir()
		pipe, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			pipe.Close()
			return err
		}
		children = append(children, cmd)
		readers = append(readers, pipe)
	}
	merged := filepath.Join(work, "regional-union.osm.pbf")
	writer := exec.CommandContext(ctx, tool, "cat", "-F", "opl", "-", "--overwrite", "-o", merged)
	writer.Env, writer.Dir = packEnv(packDir), os.TempDir()
	in, err := writer.StdinPipe()
	if err != nil {
		return err
	}
	if err := writer.Start(); err != nil {
		in.Close()
		return err
	}
	err = mergeRegionalOPL(ctx, readers[0], readers[1], in)
	if err != nil {
		cancel()
	}
	_ = in.Close()
	writeErr := writer.Wait()
	for _, cmd := range children {
		if err := cmd.Wait(); err != nil && writeErr == nil {
			writeErr = err
		}
	}
	children = nil
	if err != nil {
		return err
	}
	if writeErr != nil {
		return fmt.Errorf("regional snapshot could not be combined: %w", writeErr)
	}
	st, err := os.Stat(merged)
	if err != nil || st.Size() > maxRegionalPairBytes {
		return errors.New("combined regional sources exceed the supported processing size")
	}

	// Build complete features before spatial clipping. An endpoint-only extract
	// can drop a crossing way if both endpoints lie outside the rectangle.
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
