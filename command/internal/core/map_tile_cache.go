package core

// Disposable verified source cache beside the existing database. Saved products
// remain authoritative in SQLite. Cache I/O does not hold the receiver mutex.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const mapSourceCacheBudget = 4 * demRawSize
const demPartialCount = 4

func (p *mapProvider) openDEMPartial(name, address string) (string, func(), error) {
	if !hgtName.MatchString(name) {
		return "", nil, errors.New("invalid DEM source tile name")
	}
	if p.demCache == "" {
		dir, err := os.MkdirTemp("", "gnss-dem-")
		if err != nil {
			return "", nil, err
		}
		return demPartialPath(dir, name, address), func() { _ = os.RemoveAll(dir) }, nil
	}
	if err := ownedPreparationDir(p.demCache); err != nil {
		return "", nil, err
	}
	dir := filepath.Join(p.demCache, "dem-partials")
	if err := ownedPreparationDir(dir); err != nil {
		return "", nil, err
	}
	path := demPartialPath(dir, name, address)
	cleanupPartials(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", nil, err
	}
	var other []os.FileInfo
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".partial") || entry.Name() == filepath.Base(path) {
			continue
		}
		if info, err := entry.Info(); err == nil {
			other = append(other, info)
		}
	}
	sort.Slice(other, func(i, j int) bool { return other[i].ModTime().Before(other[j].ModTime()) })
	for len(other) >= demPartialCount {
		old := filepath.Join(dir, other[0].Name())
		if err := os.Remove(old); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", nil, err
		}
		_ = os.Remove(old + ".json")
		other = other[1:]
	}
	return path, func() {}, nil
}

func (p *mapProvider) cachedDEMTile(ctx context.Context, name, address string, report *DEMReport, emit demObserver) ([]byte, error) {
	path := filepath.Join(p.demCache, name)
	cacheWritable := true
	if p.demCache != "" {
		if err := checkPreparationDir(p.demCache); err != nil {
			return nil, err
		}
		entries, _ := os.ReadDir(p.demCache)
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tmp") && hgtName.MatchString(strings.TrimSuffix(entry.Name(), ".tmp")) {
				if os.Remove(filepath.Join(p.demCache, entry.Name())) != nil {
					cacheWritable = false
				}
			}
		}
	}
	if p.demCache != "" {
		var raw []byte
		stat, e := os.Lstat(path)
		if e == nil && stat.Mode().IsRegular() && stat.Size() == demRawSize {
			raw, e = os.ReadFile(path)
		}
		hash, he := readPreparationCacheRecord(path + ".sha256")
		sum := sha256.Sum256(raw)
		if e == nil && he == nil && len(raw) == demRawSize && hex.EncodeToString(sum[:])+"\n"+address == string(hash) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if report != nil {
				report.CachedTiles = append(report.CachedTiles, name)
			}
			// no Bytes here: nothing was transferred. Emitting the raw tile size
			// would charge the job's download accounting for bytes the cache
			// already held — cache reuse must read as zero download.
			emitDEM(emit, DEMProgress{Stage: "verified cached source", Tile: name, SourceVerified: true})
			return raw, nil
		}
		// Discard invalid disposable entries before replacement (also works on Windows).
		_ = os.Remove(path)
		_ = os.Remove(path + ".sha256")
	}
	raw, err := p.downloadDEMTile(ctx, name, address, report, emit)
	if err != nil || p.demCache == "" || !cacheWritable {
		return raw, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if os.MkdirAll(p.demCache, 0700) != nil {
		return raw, nil
	}
	entries, _ := os.ReadDir(p.demCache)
	type item struct {
		name string
		at   time.Time
		size int64
	}
	var files []item
	var total int64
	for _, entry := range entries {
		if hgtName.MatchString(entry.Name()) {
			if stat, e := entry.Info(); e == nil && stat.Mode().IsRegular() {
				total += stat.Size()
				files = append(files, item{entry.Name(), stat.ModTime(), stat.Size()})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
	for _, f := range files {
		if total+int64(len(raw)) <= mapSourceCacheBudget {
			break
		}
		if os.Remove(filepath.Join(p.demCache, f.name)) != nil {
			return raw, nil
		}
		_ = os.Remove(filepath.Join(p.demCache, f.name+".sha256"))
		total -= f.size
	}
	sum := sha256.Sum256(raw)
	if err := writePreparationCacheFile(p.demCache, path, raw); err != nil {
		return nil, err
	}
	if err := writePreparationCacheFile(p.demCache, path+".sha256", []byte(hex.EncodeToString(sum[:])+"\n"+address)); err != nil {
		return nil, err
	}
	discardPartial(demPartialPath(filepath.Join(p.demCache, "dem-partials"), name, address))
	return raw, nil
}
