package core

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const demOverallBudget = 30 * time.Minute
const demStallTimeout = 90 * time.Second
const demHeaderBudget = 45 * time.Second
const demProcessingBudget = 10 * time.Second
const demCompressedLimit = 26 * 1024 * 1024
const demRawSize = 3601 * 3601 * 2

type DEMAttempt struct {
	Tile            string   `json:"tile"`
	Number          int      `json:"attempt"`
	ConnectionMS    *float64 `json:"connection_ms"`
	FirstByteMS     *float64 `json:"first_response_byte_ms"`
	HTTPStatus      *int     `json:"http_status"`
	CompressedBytes *int64   `json:"compressed_bytes_received"`
	ResumedFrom     int64    `json:"resumed_from_bytes,omitempty"`
	RetainedBytes   int64    `json:"retained_unverified_bytes,omitempty"`
	TransferMS      *float64 `json:"transfer_ms"`
	DecompressionMS *float64 `json:"decompression_ms"`
	ElapsedMS       float64  `json:"elapsed_ms"`
	Stage           string   `json:"stage"`
	Outcome         string   `json:"outcome"`
	Error           string   `json:"error,omitempty"`
}
type DEMReport struct {
	CachedTiles  []string        `json:"verified_cached_source_tiles,omitempty"`
	Revision     Revision        `json:"source_revision"`
	Provider     string          `json:"provider"`
	Dataset      string          `json:"dataset"`
	MapID        string          `json:"map_id"`
	Started      string          `json:"started_at"`
	Bounds       [4]float64      `json:"bounds_west_south_east_north"`
	Centre       [2]float64      `json:"centre_longitude_latitude"`
	AreaMetres   [2]float64      `json:"area_width_height_metres"`
	Components   map[string]bool `json:"components"`
	Attempts     []DEMAttempt    `json:"attempts"`
	ProcessingMS *float64        `json:"terrain_processing_ms"`
	SaveMS       *float64        `json:"sqlite_save_ms"`
	ElapsedMS    float64         `json:"total_elapsed_ms"`
	Reused       bool            `json:"reused_completed_acquisition"`
	Outcome      string          `json:"outcome"`
	Stage        string          `json:"stage"`
	Error        string          `json:"error,omitempty"`
	Policy       string          `json:"timeout_and_retry_policy"`
}
type DEMProgress struct {
	Stage          string     `json:"stage"`
	Tile           string     `json:"tile,omitempty"`
	Attempt        int        `json:"attempt,omitempty"`
	Bytes          int64      `json:"received_bytes,omitempty"` // cumulative map ledger only
	SourceBytes    int64      `json:"source_received_bytes,omitempty"`
	SourceRetained *int64     `json:"source_retained_bytes,omitempty"`
	SourceVerified bool       `json:"source_verified,omitempty"`
	ElapsedMS      float64    `json:"elapsed_ms"`
	Report         *DEMReport `json:"report,omitempty"`
	Error          string     `json:"error,omitempty"`
}
type demObserver func(DEMProgress)

func milliseconds(d time.Duration) *float64 { v := float64(d) / float64(time.Millisecond); return &v }
func emitDEM(emit demObserver, event DEMProgress) {
	if emit != nil {
		emit(event)
	}
}

// Transfer compressed bytes into a bounded staging file. Only a complete
// gzip with the exact native HGT shape may reach a terrain product.
func (p *mapProvider) downloadDEMTile(ctx context.Context, name, address string, report *DEMReport, emit demObserver) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, demOverallBudget)
	defer cancel()
	partial, cleanup, err := p.openDEMPartial(name, address)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	client := p.demClient
	if client == nil {
		client = p.client
	}
	stall, headers, backoff := demStallTimeout, demHeaderBudget, time.Second
	if p.demTestStallTimeout > 0 {
		stall = p.demTestStallTimeout
	}
	if p.demTestBackoff > 0 {
		backoff = p.demTestBackoff
	}
	if p.demTestHeaderTimeout > 0 {
		headers = p.demTestHeaderTimeout
	}
	policy := sourceTransfer{
		name: "DEM provider", sizeLimit: "26 MiB", limit: demCompressedLimit, stall: stall, headers: headers,
		userAgent: "GNSS-Command/0.1 (bounded DEM acquisition; https://github.com/suraj-singh12/gnss-android-tracking)",
	}
	for number := 1; number <= 3; number++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := mapDiskReserve(partial, 128<<20+demRawSize+demCompressedLimit); err != nil {
			return nil, err
		}
		started := time.Now()
		a := DEMAttempt{Tile: name, Number: number, Stage: "connecting"}
		a.ResumedFrom, _ = demPartialSize(partial, address)
		retained := a.ResumedFrom
		emitDEM(emit, DEMProgress{Stage: a.Stage, Tile: name, Attempt: number, SourceRetained: &retained})

		var traceMu sync.Mutex
		var connectionStart time.Time
		var connectionMS, firstByteMS *float64
		trace := &httptrace.ClientTrace{
			GetConn: func(string) { traceMu.Lock(); connectionStart = time.Now(); traceMu.Unlock() },
			GotConn: func(httptrace.GotConnInfo) {
				traceMu.Lock()
				connectionMS = milliseconds(time.Since(connectionStart))
				traceMu.Unlock()
			},
			GotFirstResponseByte: func() { traceMu.Lock(); firstByteMS = milliseconds(time.Since(started)); traceMu.Unlock() },
		}
		attemptCtx := httptrace.WithClientTrace(ctx, trace)
		var transferStart, lastUpdate time.Time
		var retryAfter string
		var read int64
		_, _, err = fetchSourcePartial(attemptCtx, mapHTTPClient(ctx, client), address, partial, policy, func(resp *http.Response) {
			a.HTTPStatus = &resp.StatusCode
			retryAfter = resp.Header.Get("Retry-After")
			if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
				a.Stage = "downloading"
				transferStart = time.Now()
			} else {
				a.Stage = "provider response"
			}
		}, func(n int) {
			read += int64(n)
		}, func(received, _ int64) {
			reset := received == 0 && a.ResumedFrom > 0
			if reset || time.Since(lastUpdate) >= 100*time.Millisecond {
				lastUpdate = time.Now()
				stage := a.Stage
				if reset {
					stage = "DEM publisher restarted the source; previous partial discarded"
				}
				retained, _ := demPartialSize(partial, address)
				emitDEM(emit, DEMProgress{Stage: stage, Tile: name, Attempt: number, SourceBytes: read, SourceRetained: &retained, ElapsedMS: *milliseconds(time.Since(transferStart))})
			}
		})
		if !transferStart.IsZero() {
			a.CompressedBytes = &read
			a.TransferMS = milliseconds(time.Since(transferStart))
		}
		traceMu.Lock()
		a.ConnectionMS, a.FirstByteMS = connectionMS, firstByteMS
		traceMu.Unlock()
		if a.Stage == "connecting" && a.ConnectionMS != nil && a.FirstByteMS == nil {
			a.Stage = "awaiting response headers"
		}
		retry, pause := false, backoff*time.Duration(1<<(number-1))
		if err != nil {
			var ne net.Error
			var operation *net.OpError
			retry = errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &operation) ||
				(errors.As(err, &ne) && (ne.Timeout() || ne.Temporary()))
			if a.HTTPStatus != nil && a.Stage == "provider response" {
				switch *a.HTTPStatus {
				case 429, 408, 500, 502, 503, 504:
					retry = true
					if retryAfter != "" {
						wait, ok := demRetryAfter(retryAfter)
						if !ok || wait > 30*time.Second {
							retry = false
							err = fmt.Errorf("%w; provider cooldown exceeds automatic retry limit; retry later", err)
						} else {
							pause = max(pause, wait)
						}
					}
				}
			}
			switch {
			case errors.Is(err, errMapConsent):
				a.Stage = "waiting for transfer approval"
			case errors.Is(err, context.DeadlineExceeded) || (ne != nil && ne.Timeout()):
				err = fmt.Errorf("DEM %s timed out: %w", a.Stage, err)
			case errors.Is(err, context.Canceled):
				err = fmt.Errorf("DEM download cancelled: %w", err)
			}
		}
		var raw []byte
		if err == nil {
			a.Stage = "decompressing"
			decodeStart := time.Now()
			emitDEM(emit, DEMProgress{Stage: "processing terrain", Tile: name, Attempt: number})
			raw, err = decodeDEMPartial(ctx, partial)
			a.DecompressionMS = milliseconds(time.Since(decodeStart))
			if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				discardPartial(partial)
			}
		}
		if err != nil {
			a.RetainedBytes, _ = demPartialSize(partial, address)
		}
		a.ElapsedMS = *milliseconds(time.Since(started))
		a.Outcome = "success"
		if err != nil {
			a.Outcome = "failed"
			a.Error = err.Error()
		}
		if report != nil {
			report.Attempts = append(report.Attempts, a)
		}
		emitDEM(emit, DEMProgress{Stage: a.Stage, Tile: name, Attempt: number, SourceBytes: read, SourceRetained: &a.RetainedBytes, SourceVerified: err == nil})
		if err == nil {
			return raw, nil
		}
		if !retry || number == 3 || ctx.Err() != nil {
			return nil, err
		}
		emitDEM(emit, DEMProgress{Stage: "retry backoff", Tile: name, Attempt: number, Error: err.Error()})
		timer := time.NewTimer(pause)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return nil, errors.New("DEM attempts exhausted")
}

func demRetryAfter(value string) (time.Duration, bool) {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		return time.Duration(min(seconds, 31)) * time.Second, true
	}
	if at, err := http.ParseTime(value); err == nil {
		return time.Until(at), true
	}
	return 0, false
}

func decodeDEMPartial(ctx context.Context, partial string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, demProcessingBudget)
	defer cancel()
	f, err := os.Open(partial)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(&demContextReader{Reader: f, ctx: ctx})
	if err != nil {
		return nil, fmt.Errorf("invalid compressed DEM: %w", err)
	}
	defer zr.Close()
	raw, err := io.ReadAll(io.LimitReader(zr, demRawSize+1))
	if ctx.Err() != nil {
		return nil, fmt.Errorf("DEM processing interrupted: %w", ctx.Err())
	}
	if err != nil {
		return nil, fmt.Errorf("invalid compressed DEM: %w", err)
	}
	if len(raw) != demRawSize {
		return nil, errors.New("decoded elevation data invalid: expected 3601×3601 HGT tile")
	}
	return raw, nil
}

func demPartialPath(dir, name, address string) string {
	return filepath.Join(dir, fmt.Sprintf("%s-%x.partial", name, sha256.Sum256([]byte(address))))
}

func demPartialSize(path, address string) (retained, total int64) {
	rec, n := readSourcePartial(path)
	if n == 0 || rec.URL != address || rec.ifRange() == "" || rec.Total > demCompressedLimit {
		return 0, 0
	}
	if st, err := os.Lstat(path); err != nil || time.Since(st.ModTime()) > partialMaxAge {
		return 0, 0
	}
	return n, rec.Total
}

type demContextReader struct {
	io.Reader
	ctx context.Context
}

func (r *demContextReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.Reader.Read(b)
}
