package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const worldCoverPublisher = "https://esa-worldcover.s3.eu-central-1.amazonaws.com/v200/2021/map/"
const worldCoverObjectLimit = 300 << 20
const worldCoverBlockSize = 256 << 10
const worldCoverWindowLimit = 64 << 20
const worldCoverReadLimit = 16 << 20

var errRasterRangeIgnored = errors.New("land cover publisher did not support byte ranges")

// WorldCover's colour-relief/warp uses a 0.01° halo. Also retain two source
// pixels for the projected warp's edge sampling (the source is 1/12000°).
func worldCoverEnvelope(b [4]float64) [4]float64 {
	const halo = 0.01 + 2.0/12000
	return [4]float64{max(-180, b[0]-halo), max(-60, b[1]-halo), min(180, b[2]+halo), min(90, b[3]+halo)}
}

type coverObject struct {
	address string
	etag    string
	size    int64
}

func coverRequest(ctx context.Context, client *http.Client, method string, object coverObject, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, object.address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GNSS-Command/0.1 bounded land cover acquisition")
	req.Header.Set("Accept-Encoding", "identity")
	if object.etag != "" {
		req.Header.Set("If-Match", object.etag)
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	return client.Do(req)
}

func identifyCoverObject(ctx context.Context, client *http.Client, address string) (coverObject, error) {
	o := coverObject{address: address}
	resp, err := coverRequest(ctx, client, http.MethodHead, o, "")
	if err != nil {
		return o, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return o, errWorldCoverNoData
	}
	if resp.StatusCode != 200 || resp.ContentLength <= 0 || resp.ContentLength > worldCoverObjectLimit {
		return o, fmt.Errorf("land cover object has unsupported status or size (HTTP %d, %d bytes)", resp.StatusCode, resp.ContentLength)
	}
	o.size = resp.ContentLength
	o.etag = (partialRecord{ETag: resp.Header.Get("ETag")}).ifRange()
	return o, nil
}

// The native tools receive one private loopback URL. This object is the only
// route to publisher bytes, with strict per-response validation, durable
// transfer accounting, checksummed local blocks and a bounded working set.
// An error is retained even if a native read driver tries to recover from it.
type coverWindowReader struct {
	ctx      context.Context
	client   *http.Client
	object   coverObject
	cache    string
	mu       sync.Mutex
	failure  error
	blocks   map[int64]bool
	bytes    int64
	reused   int64
	requests int
}

func (r *coverWindowReader) block(start int64) ([]byte, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	length := min(int64(worldCoverBlockSize), r.object.size-start)
	first := !r.blocks[start]
	if first {
		if r.bytes+length > worldCoverWindowLimit {
			return nil, errors.New("land cover window exceeds the supported read budget")
		}
		r.bytes += length
		r.blocks[start] = true
	}
	key := shaMap([]byte(fmt.Sprintf("%s\n%s\n%d\n%d", r.object.address, r.object.etag, r.object.size, start)))
	path := filepath.Join(r.cache, key)
	if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() && st.Size() == sha256.Size+length {
		if data, err := readCoverBlockFile(path, st, sha256.Size+length); err == nil && int64(len(data)) == sha256.Size+length {
			sum := sha256.Sum256(data[sha256.Size:])
			if subtle.ConstantTimeCompare(sum[:], data[:sha256.Size]) == 1 {
				if first {
					r.reused += length
				}
				return data[sha256.Size:], nil
			}
		}
	}
	if r.client == nil {
		return nil, errCoverBlockUnavailable
	}
	end := start + length - 1
	resp, err := coverRequest(r.ctx, r.client, http.MethodGet, r.object, fmt.Sprintf("bytes=%d-%d", start, end))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	encoding := resp.Header.Get("Content-Encoding")
	if resp.Header.Get("ETag") != r.object.etag || (encoding != "" && encoding != "identity") {
		return nil, errors.New("land cover object changed or has no matching validator; retry with a fresh object")
	}
	if resp.StatusCode == http.StatusOK {
		if resp.ContentLength == r.object.size {
			return nil, errRasterRangeIgnored
		}
		return nil, errors.New("land cover publisher returned an unexpected full-object size")
	}
	if resp.StatusCode != http.StatusPartialContent || resp.ContentLength != length ||
		resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, end, r.object.size) {
		return nil, fmt.Errorf("land cover publisher returned an invalid byte range (HTTP %d)", resp.StatusCode)
	}
	data := make([]byte, sha256.Size+length)
	if _, err := io.ReadFull(resp.Body, data[sha256.Size:]); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data[sha256.Size:])
	copy(data, sum[:])
	if err := writePreparationCacheFile(r.cache, path, data); err != nil {
		return nil, err
	}
	return data[sha256.Size:], nil
}

func readCoverBlockFile(path string, expected os.FileInfo, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(expected, actual) {
		return nil, errCoverBlockUnavailable
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func writePreparationCacheFile(dir, path string, data []byte) error {
	f, err := os.CreateTemp(dir, "block-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (r *coverWindowReader) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", "image/tiff")
	if req.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.FormatInt(r.object.size, 10))
		return
	}
	start, end, ok := localCoverRange(req.Header.Get("Range"), r.object.size)
	if req.Method != http.MethodGet || !ok {
		// libcurl can make an unconditional GET as part of probing. Returning
		// no body prevents it from turning a probe into a whole-source read.
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	if r.failure != nil || req.Context().Err() != nil {
		w.WriteHeader(502)
		return
	}
	r.requests++
	if r.requests > 4096 {
		r.failure = errors.New("land cover window exceeds the supported range request count")
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	data := make([]byte, 0, end-start+1)
	for offset := start; offset <= end; {
		blockStart := offset / worldCoverBlockSize * worldCoverBlockSize
		block, err := r.block(blockStart)
		if err != nil {
			r.failure = err
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		n := min(int64(len(block))-(offset-blockStart), end-offset+1)
		data = append(data, block[offset-blockStart:offset-blockStart+n]...)
		offset += n
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, r.object.size))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(data)
}

func localCoverRange(header string, size int64) (int64, int64, bool) {
	a, b, ok := strings.Cut(strings.TrimPrefix(header, "bytes="), "-")
	if !strings.HasPrefix(header, "bytes=") || !ok {
		return 0, 0, false
	}
	start, e1 := strconv.ParseInt(a, 10, 64)
	end, e2 := strconv.ParseInt(b, 10, 64)
	end = min(end, size-1)
	return start, end, e1 == nil && e2 == nil && start >= 0 && end >= start && end-start < worldCoverReadLimit
}

func (r *coverWindowReader) crop(pack, output string, bounds [4]float64, tile [2]int) error {
	return r.withSource(func(input string) error { return cropWorldCover(r.ctx, pack, input, output, bounds, tile) })
}

func (r *coverWindowReader) withSource(use func(string) error) error {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		l.Close()
		return err
	}
	path := "/" + hex.EncodeToString(token[:]) + ".tif"
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 2 * time.Minute, MaxHeaderBytes: 8192}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != path || req.URL.RawQuery != "" || req.Host != l.Addr().String() {
			http.NotFound(w, req)
			return
		}
		r.serve(w, req)
	})
	go func() { _ = server.Serve(l) }()
	defer server.Close()
	// The URL is generated above, never obtained from a dataset or request.
	input := "/vsicurl?list_dir=no&empty_dir=yes&url=http://" + l.Addr().String() + path
	err = use(input)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failure != nil {
		return r.failure
	}
	return err
}

func cropWorldCover(ctx context.Context, pack, input, output string, bounds [4]float64, tile [2]int) error {
	b, err := runPackOutput(ctx, pack, "gdalinfo", "-json", "-nomd", "-noct", "-if", "GTiff", input)
	if err != nil {
		return err
	}
	var info struct {
		Size             [2]int
		GeoTransform     [6]float64
		CoordinateSystem struct{ WKT string }
		Bands            []struct {
			Type        string
			NoDataValue *float64
		}
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return err
	}
	g := info.GeoTransform
	if info.Size != [2]int{36000, 36000} || math.Abs(g[0]-float64(tile[1])) > 1e-8 || math.Abs(g[3]-float64(tile[0]+3)) > 1e-8 ||
		math.Abs(g[1]-1.0/12000) > 1e-12 || math.Abs(g[5]+1.0/12000) > 1e-12 || g[2] != 0 || g[4] != 0 ||
		!strings.Contains(info.CoordinateSystem.WKT, `ID["EPSG",4326]`) || len(info.Bands) != 1 || info.Bands[0].Type != "Byte" ||
		info.Bands[0].NoDataValue == nil || *info.Bands[0].NoDataValue != 0 {
		return errors.New("land cover raster does not match the WorldCover v200 grid, class and nodata metadata")
	}
	// Snap outwards to complete native source pixels, then clamp to the tile.
	west := max(0, int(math.Floor((bounds[0]-g[0])/g[1])))
	east := min(info.Size[0], int(math.Ceil((bounds[2]-g[0])/g[1])))
	north := max(0, int(math.Floor((bounds[3]-g[3])/g[5])))
	south := min(info.Size[1], int(math.Ceil((bounds[1]-g[3])/g[5])))
	width, height := east-west, south-north
	if width <= 0 || height <= 0 || int64(width)*int64(height) > worldCoverWindowLimit {
		return errors.New("land cover raster window exceeds the supported processing size")
	}
	return runPack(ctx, pack, "gdal_translate", "-if", "GTiff", "-ovr", "NONE", "-of", "GTiff", "-co", "COMPRESS=LZW", "-srcwin",
		strconv.Itoa(west), strconv.Itoa(north), strconv.Itoa(width), strconv.Itoa(height), input, output)
}

func downloadFullWorldCover(ctx context.Context, client *http.Client, object coverObject, path string) error {
	resp, err := coverRequest(ctx, client, http.MethodGet, object, "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength != object.size || (object.etag != "" && resp.Header.Get("ETag") != object.etag) ||
		(resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return errors.New("land cover publisher returned an unexpected full object")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.CopyN(f, resp.Body, object.size)
	return errors.Join(copyErr, f.Close())
}
