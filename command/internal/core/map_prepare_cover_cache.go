package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

var errCoverBlockUnavailable = errors.New("verified land cover cache does not contain all requested blocks")

// coverCache keeps the last successfully read version per publisher tile. The
// existing block keys bind each checksummed block to this exact identity.
type coverCache struct {
	root string
	name string
}

type cachedCoverObject struct {
	Address string `json:"address"`
	ETag    string `json:"etag"`
	Size    int64  `json:"size"`
}

func worldCoverCache(root string, tile [2]int) coverCache {
	return coverCache{root, "ESA_WorldCover_10m_2021_v200_" + worldCoverTileName(tile[0], tile[1]) + "_Map.tif"}
}

func (c coverCache) address() string  { return worldCoverPublisher + c.name }
func (c coverCache) blocks() string   { return filepath.Join(c.root, "worldcover-blocks") }
func (c coverCache) identity() string { return filepath.Join(c.blocks(), c.name+".json") }
func (c coverCache) legacy() string   { return filepath.Join(c.root, "worldcover", c.name) }

func readCoverRecord(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 4097))
}

func (c coverCache) saveObject(object coverObject) error {
	data, err := json.Marshal(cachedCoverObject{object.address, object.etag, object.size})
	if err != nil {
		return err
	}
	return storeCoverBlock(c.blocks(), c.identity(), data)
}

func (c coverCache) loadObject() (coverObject, error) {
	var record cachedCoverObject
	data, err := readCoverRecord(c.identity())
	if err != nil {
		return coverObject{}, err
	}
	if len(data) > 4096 || json.Unmarshal(data, &record) != nil || record.Address != c.address() ||
		record.Size <= 0 || record.Size > worldCoverObjectLimit || (partialRecord{ETag: record.ETag}).ifRange() == "" {
		return coverObject{}, errors.New("invalid cached land cover source identity")
	}
	return coverObject{record.Address, record.ETag, record.Size}, nil
}

func (c coverCache) crop(ctx context.Context, pack, output string, bounds [4]float64, tile [2]int) (string, error) {
	object, rangeErr := c.loadObject()
	if rangeErr == nil {
		reader := coverWindowReader{ctx: ctx, object: object, cache: c.blocks(), blocks: map[int64]bool{}}
		rangeErr = reader.crop(pack, output, bounds, tile)
		if rangeErr == nil {
			return coverObjectDescription(object), nil
		}
		_ = os.Remove(output)
	}
	legacy, legacyErr := c.cropLegacy(ctx, pack, output, bounds, tile)
	if legacyErr == nil {
		return legacy, nil
	}
	if errors.Is(rangeErr, os.ErrNotExist) {
		return "", legacyErr
	}
	if errors.Is(legacyErr, os.ErrNotExist) {
		return "", rangeErr
	}
	return "", errors.Join(rangeErr, legacyErr)
}

func (c coverCache) cropLegacy(ctx context.Context, pack, output string, bounds [4]float64, tile [2]int) (string, error) {
	path := c.legacy()
	st, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > worldCoverObjectLimit {
		return "", errors.New("legacy land cover file exceeds the supported size or is not a regular file")
	}
	sum, err := hashFile(path)
	if err != nil {
		return "", err
	}
	checksumPath := path + ".sha256"
	previous, err := readCoverRecord(checksumPath)
	if err == nil && string(previous) != sum {
		return "", errors.New("previously validated legacy land cover file has changed")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := cropWorldCover(ctx, pack, path, output, bounds, tile); err != nil {
		return "", err
	}
	if previous == nil {
		// Previous Command versions saved TIFFs with no digest. After checking
		// the exact world grid, decode the whole band once to detect damaged or
		// truncated TIFF blocks before committing its local digest.
		b, err := runPackOutput(ctx, pack, "gdalinfo", "--config", "GDAL_CACHEMAX", "32", "-json", "-checksum", "-nomd", "-noct", "-if", "GTiff", path)
		if err != nil {
			return "", err
		}
		var info struct{ Bands []struct{ Checksum *int } }
		if json.Unmarshal(b, &info) != nil || len(info.Bands) != 1 || info.Bands[0].Checksum == nil || *info.Bands[0].Checksum < 0 {
			return "", errors.New("legacy land cover band failed full decode")
		}
		if err := storeCoverBlock(filepath.Dir(path), checksumPath, []byte(sum)); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%s · legacy local file, publisher version unverified · source SHA-256 %s", c.address(), sum), nil
}

func coverObjectDescription(o coverObject) string {
	if o.etag == "" {
		return fmt.Sprintf("%s · full publisher response, version unavailable (%d bytes)", o.address, o.size)
	}
	return fmt.Sprintf("%s · object %s (%d bytes)", o.address, o.etag, o.size)
}

func (s *Store) estimateWorldCover(ctx context.Context, client *http.Client, pack string, bounds [4]float64) (tiles, cached int, total int64, err error) {
	if bounds[1] < -60 || bounds[3] > 85 {
		return 0, 0, 0, nil
	}
	bounds = worldCoverEnvelope(bounds)
	tileList := worldCoverTilesFor(bounds)
	if len(tileList) > 9 {
		return 0, 0, 0, errors.New("area exceeds nine land cover source tiles")
	}
	root, err := filepath.Abs(s.path + ".map-cache")
	if err != nil {
		return 0, 0, 0, err
	}
	var scratch string
	for _, tile := range tileList {
		c := worldCoverCache(root, tile)
		var cacheErr error
		if pack != "" {
			_, idErr := os.Stat(c.identity())
			_, legacyErr := os.Stat(c.legacy())
			if idErr == nil || legacyErr == nil {
				if scratch == "" {
					scratch, err = os.MkdirTemp("", "gnss-cover-estimate-")
					if err != nil {
						return 0, 0, 0, err
					}
					defer os.RemoveAll(scratch)
				}
				output := filepath.Join(scratch, c.name)
				_, cacheErr = c.crop(ctx, pack, output, bounds, tile)
				_ = os.Remove(output)
				if cacheErr == nil {
					tiles++
					cached++
					continue
				}
			}
		}
		object, err := identifyCoverObject(ctx, client, c.address())
		if errors.Is(err, errWorldCoverNoData) && (cacheErr == nil || errors.Is(cacheErr, os.ErrNotExist)) {
			return 0, 0, 0, nil
		}
		if err != nil {
			return 0, 0, 0, fmt.Errorf("land cover transfer size is unknown: %w", errors.Join(cacheErr, err))
		}
		total += object.size
		if object.etag != "" {
			total += min(object.size, int64(worldCoverWindowLimit))
		}
		tiles++
	}
	return tiles, cached, total, nil
}
