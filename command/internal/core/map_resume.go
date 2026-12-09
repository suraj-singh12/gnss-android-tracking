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

// partialMaxAge bounds how long an abandoned partial transfer is retained.
const partialMaxAge = 7 * 24 * time.Hour

type partialRecord struct {
	URL          string `json:"url"`
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	Total        int64  `json:"total"`
}

// partialBytes reports how many bytes of a retained partial transfer exist.
func partialBytes(partial string) int64 {
	var rec partialRecord
	raw, err := os.ReadFile(partial + ".json")
	if err != nil || json.Unmarshal(raw, &rec) != nil {
		return 0
	}
	st, err := os.Stat(partial)
	if err != nil || st.Size() > rec.Total {
		return 0
	}
	return st.Size()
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
	var rec partialRecord
	existing := partialBytes(partial)
	if existing > 0 {
		raw, _ := os.ReadFile(partial + ".json")
		_ = json.Unmarshal(raw, &rec)
		if rec.ETag == "" && rec.LastModified == "" {
			existing = 0 // no validator: a resumed prefix could splice two snapshots
		}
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
	var resp *http.Response
	current := address
	for hop := 0; hop < 3; hop++ {
		req, err := http.NewRequestWithContext(ctx, "GET", current, nil)
		if err != nil {
			return "", 0, err
		}
		req.Header.Set("User-Agent", userAgent)
		if existing > 0 && existing < rec.Total {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
			if rec.ETag != "" && !strings.HasPrefix(rec.ETag, "W/") {
				req.Header.Set("If-Range", rec.ETag)
			} else {
				req.Header.Set("If-Range", rec.LastModified)
			}
		}
		resp, err = client.Do(req)
		if err != nil {
			return "", 0, err
		}
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			break
		}
		next, rerr := redirect(current, resp.Header.Get("Location"))
		resp.Body.Close()
		if rerr != nil {
			return "", 0, rerr
		}
		if hop == 2 {
			return "", 0, errors.New("regional redirect limit exceeded (2)")
		}
		current = next
	}
	defer resp.Body.Close()
	if onResponse != nil {
		onResponse(resp)
	}
	if existing > 0 && existing == rec.Total && rec.URL == current {
		return current, existing, nil // already complete; caller verifies
	}
	resumed := false
	switch resp.StatusCode {
	case http.StatusPartialContent:
		start, total, ok := parseContentRange(resp.Header.Get("Content-Range"))
		if !ok || existing == 0 || start != existing || total != rec.Total || rec.URL != current {
			return "", 0, errors.New("regional source returned an inconsistent resumed range; the retained partial download was discarded — retry downloads it again")
		}
		resumed = true
	case http.StatusOK:
		existing = 0 // new or changed object: restart
	default:
		return "", 0, fmt.Errorf("regional source HTTP %d; explicit retry required", resp.StatusCode)
	}
	total := existing + resp.ContentLength
	if resp.ContentLength < 0 {
		total = -1
	}
	if total > limit {
		return "", 0, errors.New("regional source exceeds 1 GB processing limit")
	}
	if !resumed {
		rec = partialRecord{URL: current, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"), Total: total}
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if resumed {
		flags = os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(partial, flags, 0600)
	if err != nil {
		return "", 0, err
	}
	if total > 0 && (rec.ETag != "" || rec.LastModified != "") {
		raw, _ := json.Marshal(rec)
		if err := os.WriteFile(partial+".json", raw, 0600); err != nil {
			f.Close()
			return "", 0, err
		}
	}
	// stall watchdog: any received byte re-arms it
	stalled := false
	timer := time.AfterFunc(stall, func() { stalled = true; cancel() })
	defer timer.Stop()
	buf := make([]byte, 64<<10)
	received := existing
	var copyErr error
	tooLarge := errors.New("regional source exceeds 1 GB processing limit")
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(stall)
			if received+int64(n) > limit {
				copyErr = tooLarge
				break
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			received += int64(n)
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
	closeErr := f.Close()
	if copyErr == nil {
		copyErr = closeErr
	}
	if copyErr != nil {
		if copyErr == tooLarge || (rec.ETag == "" && rec.LastModified == "") {
			discardPartial(partial)
			if copyErr == tooLarge {
				return "", 0, copyErr
			}
			return "", 0, fmt.Errorf("regional source transfer interrupted after %d of %d bytes (%v); the publisher offers no resume validator, so Retry downloads it again", received, total, copyErr)
		}
		reason := copyErr.Error()
		if stalled {
			reason = fmt.Sprintf("no data for %s", stall)
		}
		return "", 0, fmt.Errorf("regional source transfer interrupted after %d of %d bytes (%s); the received part is kept and Retry continues from it", received, total, reason)
	}
	if total >= 0 && received != total {
		return "", 0, fmt.Errorf("regional source transfer incomplete: %d of %d bytes; Retry continues from the received part", received, total)
	}
	return current, received, nil
}

func parseContentRange(v string) (start, total int64, ok bool) {
	// bytes START-END/TOTAL
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "bytes ") {
		return 0, 0, false
	}
	parts := strings.SplitN(strings.TrimPrefix(v, "bytes "), "/", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	se := strings.SplitN(parts[0], "-", 2)
	if len(se) != 2 {
		return 0, 0, false
	}
	s, e1 := strconv.ParseInt(se[0], 10, 64)
	end, e2 := strconv.ParseInt(se[1], 10, 64)
	t, e3 := strconv.ParseInt(parts[1], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || s < 0 || end < s || end >= t {
		return 0, 0, false
	}
	return s, t, true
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
