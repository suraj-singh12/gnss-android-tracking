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
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Resumable regional source transfer (#111). A large regional extract that is
// interrupted (cancel, connection loss, slow link) keeps its received prefix
// on disk next to a small validator record. Retry continues with an HTTP Range
// request guarded by If-Range, so bytes are never downloaded twice for the
// same publisher object, and a changed object restarts from zero instead of
// splicing two snapshots. Nothing in a partial file is ever used before the
// complete object is received and verified by the caller.

const regionalStallTimeout = 90 * time.Second

// mapJobCeiling only guards against a job that never ends. Transfer progress is
// governed by the stall watchdog, not by total time, so a source larger than 1 GB
// on a slow link is not cut off (#124 audit D4). shortcut: not progress-aware;
// make it reset on received bytes if a transfer ever needs more than six hours.
const mapJobCeiling = 6 * time.Hour

// partialMaxAge bounds how long an abandoned partial transfer is retained.
const partialMaxAge = 7 * 24 * time.Hour

type partialRecord struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	// Date is the response Date header; it decides whether Last-Modified is
	// a strong validator (RFC 9110 §8.8.2.2).
	Date     string `json:"date,omitempty"`
	Total    int64  `json:"total"`
	Encoding string `json:"encoding,omitempty"`
}

// ifRange returns the validator a resumed request may send in If-Range, or ""
// when the publisher gave none that RFC 9110 §13.1.5 allows:
//   - a strong entity tag is used as is;
//   - a weak entity tag (W/"...") must never be sent, and because the client
//     then has an entity tag it must not fall back to a date either;
//   - without any entity tag, Last-Modified is usable only when it is strong:
//     the response Date is at least one second later.
//
// No usable validator means the received prefix cannot be proven to belong to
// the object a later request returns, so it is never resumed.
func (r partialRecord) ifRange() string {
	if r.ETag != "" {
		if strings.HasPrefix(r.ETag, "W/") || !strings.HasPrefix(r.ETag, `"`) || !strings.HasSuffix(r.ETag, `"`) || len(r.ETag) < 2 {
			return ""
		}
		return r.ETag
	}
	if r.LastModified == "" || r.Date == "" {
		return ""
	}
	lm, e1 := http.ParseTime(r.LastModified)
	date, e2 := http.ParseTime(r.Date)
	if e1 != nil || e2 != nil || date.Sub(lm) < time.Second {
		return ""
	}
	return r.LastModified
}

// partialBytes reports how many bytes of a retained partial transfer exist.
func partialBytes(partial string) int64 {
	_, size := readSourcePartial(partial)
	return size
}

func readSourcePartial(partial string) (partialRecord, int64) {
	var rec partialRecord
	raw, err := readPreparationCacheRecord(partial + ".json")
	if err != nil || json.Unmarshal(raw, &rec) != nil {
		return partialRecord{}, 0
	}
	st, err := os.Lstat(partial)
	if err != nil || !st.Mode().IsRegular() || st.Size() > rec.Total {
		return partialRecord{}, 0
	}
	return rec, st.Size()
}

func discardPartial(partial string) {
	_ = os.Remove(partial)
	_ = os.Remove(partial + ".json")
}

// cleanupPartials removes abandoned partial transfers beyond partialMaxAge.
func cleanupPartials(dir string) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*.partial"))
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > partialMaxAge {
			discardPartial(p)
		}
	}
}

// resumableFetch downloads address (following at most two approved publisher
// redirects) into partial, resuming a retained prefix when the publisher still
// serves the same object. It returns the final URL and the complete size. The
// caller verifies the complete file, then renames or discards it. stall cancels
// a transfer that receives nothing for that long; the caller's context still
// bounds the whole operation and carries operator cancellation.
func resumableFetch(ctx context.Context, client *http.Client, address, partial string, limit int64, stall time.Duration, userAgent string, redirect func(from, location string) (string, error), onResponse func(*http.Response), progress func(received, total int64)) (string, int64, error) {
	// Reject an announced file that cannot fit before requesting any
	// additional client consent. The streaming check also covers chunked bodies.
	ctx = context.WithValue(ctx, mapAdmissionKey{}, func(resp *http.Response) error {
		if resp.ContentLength > limit {
			return errors.New("insufficient disk space for the regional source")
		}
		return nil
	})
	return fetchSourcePartial(ctx, client, address, partial, sourceTransfer{limit: limit, stall: stall, headers: stall, userAgent: userAgent, redirect: redirect, name: "regional source", sizeLimit: "available disk space"}, onResponse, nil, progress)
}

// mapDiskFloorKey carries an optional free-space check for a source download.
type mapDiskFloorKey struct{}

const mapDiskCheckBytes int64 = 8 << 20

type sourceTransfer struct {
	limit           int64
	stall           time.Duration
	headers         time.Duration
	userAgent       string
	redirect        func(from, location string) (string, error) // nil refuses redirects and requires exact publisher metadata
	name, sizeLimit string
}

func fetchSourcePartial(ctx context.Context, client *http.Client, address, partial string, policy sourceTransfer, onResponse func(*http.Response), onRead func(int), progress func(received, total int64)) (string, int64, error) {
	rec, existing := readSourcePartial(partial)
	// A full retained file can return without an HTTP request. Apply the
	// same publisher/dataset binding here as on a network redirect.
	if existing > 0 && rec.URL != address && policy.redirect != nil {
		if final, err := policy.redirect(address, rec.URL); err != nil || final != rec.URL {
			existing = 0
		}
	}
	if policy.redirect != nil && existing > 0 && rec.ifRange() != "" && rec.Total > policy.limit {
		return "", 0, errors.New("insufficient disk space for the retained regional source")
	}
	if rec.ifRange() == "" || rec.Total > policy.limit || (policy.redirect == nil && rec.URL != address) {
		existing = 0
	}
	if existing == 0 {
		discardPartial(partial)
		rec = partialRecord{}
	}
	if existing > 0 && existing == rec.Total && rec.URL != "" {
		return rec.URL, existing, nil // complete and verified-size: no new transfer
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var headersExpired atomic.Bool
	var headerTimer *time.Timer
	if policy.headers > 0 {
		headerTimer = time.AfterFunc(policy.headers, func() { headersExpired.Store(true); cancel() })
		defer headerTimer.Stop()
	}
	var resp *http.Response
	current := address
	for hop := 0; hop < 3; hop++ {
		req, err := http.NewRequestWithContext(ctx, "GET", current, nil)
		if err != nil {
			return "", 0, err
		}
		req.Header.Set("User-Agent", policy.userAgent)
		req.Header.Set("Accept-Encoding", "identity")
		if existing > 0 && existing < rec.Total {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
			req.Header.Set("If-Range", rec.ifRange())
		}
		resp, err = client.Do(req)
		if err != nil {
			if headersExpired.Load() {
				return "", 0, context.DeadlineExceeded
			}
			return "", 0, err
		}
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			break
		}
		location := resp.Header.Get("Location")
		resp.Body.Close()
		if policy.redirect == nil {
			return "", 0, fmt.Errorf("%s publisher redirect refused (HTTP %d)", policy.name, resp.StatusCode)
		}
		next, rerr := policy.redirect(current, location)
		if rerr != nil {
			return "", 0, rerr
		}
		if hop == 2 {
			return "", 0, errors.New("regional redirect limit exceeded (2)")
		}
		current = next
	}
	if headerTimer != nil {
		headerTimer.Stop()
	}
	defer resp.Body.Close()
	if onResponse != nil {
		onResponse(resp)
	}
	responseRecord := partialRecord{URL: current, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"), Date: resp.Header.Get("Date")}
	if encoding := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))); encoding != "identity" {
		responseRecord.Encoding = encoding
	}
	if policy.redirect == nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent) && (resp.Uncompressed || responseRecord.Encoding != "" && responseRecord.Encoding != "gzip") {
		return "", 0, fmt.Errorf("%s publisher returned an unsupported content encoding", policy.name)
	}
	if existing > 0 && existing == rec.Total && rec.URL == current {
		return current, existing, nil // already complete; caller verifies
	}
	resumed := false
	switch resp.StatusCode {
	case http.StatusPartialContent:
		// The range must continue exactly the retained prefix of the same
		// object: same final URL, start, total and length, and (when the
		// publisher repeats it) the same strong entity tag. Anything else
		// cannot be appended, so the prefix is invalidated and the next
		// Retry downloads the object from the start.
		start, end, total, ok := contentRangeBounds(resp.Header.Get("Content-Range"))
		tag := resp.Header.Get("ETag")
		if !ok || existing == 0 || start != existing || end != total-1 || total != rec.Total || rec.URL != current ||
			(resp.ContentLength >= 0 && resp.ContentLength != total-start) ||
			(rec.ETag != "" && tag != "" && tag != rec.ETag) ||
			(policy.redirect == nil && (responseRecord.ifRange() != rec.ifRange() || responseRecord.Encoding != rec.Encoding)) {
			discardPartial(partial)
			return "", 0, fmt.Errorf("%s returned an inconsistent resumed range; the retained partial download was discarded — Retry downloads it again", policy.name)
		}
		resumed = true
	case http.StatusOK:
		if policy.redirect == nil && existing > 0 {
			discardPartial(partial)
			if progress != nil {
				progress(0, resp.ContentLength)
			}
		}
		existing = 0 // new or changed object: restart
	case http.StatusRequestedRangeNotSatisfiable:
		// the publisher no longer has the bytes the prefix expects
		discardPartial(partial)
		return "", 0, fmt.Errorf("%s could not continue the retained partial download (HTTP 416); it was discarded — Retry downloads it again", policy.name)
	default:
		return "", 0, fmt.Errorf("%s returned HTTP %d", policy.name, resp.StatusCode)
	}
	total := existing + resp.ContentLength
	if resp.ContentLength < 0 {
		total = -1
	}
	if resumed {
		total = rec.Total
	}
	tooLarge := fmt.Errorf("%s exceeds %s processing limit", policy.name, policy.sizeLimit)
	if total > policy.limit {
		return "", 0, tooLarge
	}
	if !resumed {
		rec = responseRecord
		rec.Total = total
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if resumed {
		flags = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(partial, flags, 0600)
	if err != nil {
		return "", 0, err
	}
	resumable := total > 0 && rec.ifRange() != ""
	if !resumable {
		_ = os.Remove(partial + ".json") // a stale record must not vouch for new bytes
	}
	if resumable && !resumed {
		raw, _ := json.Marshal(rec)
		if err := writePreparationCacheFile(filepath.Dir(partial), partial+".json", raw); err != nil {
			f.Close()
			discardPartial(partial)
			return "", 0, err
		}
	}
	// stall watchdog: any received byte re-arms it
	var stalled atomic.Bool
	timer := time.AfterFunc(policy.stall, func() { stalled.Store(true); cancel() })
	defer timer.Stop()
	buf := make([]byte, 64<<10)
	received := existing
	// Free space is checked again while the source arrives, so a download never
	// consumes the scratch reserve that SQLite and processing depend on (#124 D3).
	floor, _ := ctx.Value(mapDiskFloorKey{}).(func() error)
	checked := existing
	var copyErr error
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(policy.stall)
			if onRead != nil {
				onRead(n)
			}
			if int64(n) > policy.limit-received || (total >= 0 && int64(n) > total-received) {
				copyErr = tooLarge
				break
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			received += int64(n)
			if floor != nil && received-checked >= mapDiskCheckBytes {
				checked = received
				if ferr := floor(); ferr != nil {
					copyErr = ferr
					break
				}
			}
			if progress != nil {
				progress(received, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			copyErr = readErr
			break
		}
	}
	if policy.redirect == nil && resumable {
		if syncErr := f.Sync(); syncErr != nil {
			f.Close()
			discardPartial(partial)
			return "", 0, fmt.Errorf("%s could not save the partial to disk: %w", policy.name, syncErr)
		}
	}
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr == nil && total >= 0 && received != total {
		copyErr = io.ErrUnexpectedEOF
	}
	if copyErr != nil {
		if stalled.Load() {
			copyErr = fmt.Errorf("no data for %s: %w", policy.stall, context.DeadlineExceeded)
		}
		if copyErr == tooLarge || !resumable {
			discardPartial(partial)
			if copyErr == tooLarge {
				return "", 0, copyErr
			}
			return "", 0, fmt.Errorf("%s transfer interrupted after %d of %d bytes (%w); the publisher offers no strong validator to resume safely, so Retry downloads it again", policy.name, received, total, copyErr)
		}
		return "", 0, fmt.Errorf("%s transfer interrupted after %d of %d bytes (%w); the received part is kept and Retry continues from it", policy.name, received, total, copyErr)
	}
	return current, received, nil
}

func parseContentRange(v string) (start, total int64, ok bool) {
	start, _, total, ok = contentRangeBounds(v)
	return
}

func contentRangeBounds(v string) (start, end, total int64, ok bool) {
	// bytes START-END/TOTAL
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "bytes ") {
		return 0, 0, 0, false
	}
	parts := strings.SplitN(strings.TrimPrefix(v, "bytes "), "/", 2)
	if len(parts) != 2 {
		return 0, 0, 0, false
	}
	se := strings.SplitN(parts[0], "-", 2)
	if len(se) != 2 {
		return 0, 0, 0, false
	}
	s, e1 := strconv.ParseInt(se[0], 10, 64)
	end, e2 := strconv.ParseInt(se[1], 10, 64)
	t, e3 := strconv.ParseInt(parts[1], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || s < 0 || end < s || end >= t {
		return 0, 0, 0, false
	}
	return s, end, t, true
}

// regexpBudget recognises the legacy engine's resource-budget refusals.
var regexpBudget = regexp.MustCompile(`budget|exceeds|cache full`)

// refusedRegionalKept reports whether cache holds a complete regional extract
// kept after the engine refused it on a resource budget.
func refusedRegionalKept(cache string) bool {
	paths, _ := filepath.Glob(filepath.Join(cache, "regional-*.partial"))
	for _, p := range paths {
		var rec partialRecord
		raw, err := os.ReadFile(p + ".json")
		if err != nil || json.Unmarshal(raw, &rec) != nil {
			continue
		}
		if st, err := os.Stat(p); err == nil && rec.Total > 0 && st.Size() == rec.Total {
			return true
		}
	}
	return false
}
