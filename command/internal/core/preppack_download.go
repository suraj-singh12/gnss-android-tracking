package core

// Command-managed preparation pack acquisition (issue #98, operator refinement
// 4 of #93). The trust anchor is compiled into the Command binary itself: the
// exact sha256 of each official pack archive. The independent digest therefore
// never travels with the archive, its manifest or its download channel — any
// mirror serving the correct bytes is acceptable, and modified bytes are
// always rejected before extraction begins. This satisfies the #97 directive
// exactly: authentication anchored independently of the artifact.
//
// The official distribution location is the project's own GitHub release
// (durable, no expiring CI artifacts, no paid infrastructure). Release
// publication is the operator's explicit one-time action — never automated.
// GNSS_PREP_PACK_MIRROR is a documented testing override for the download
// location only; because verification is digest-anchored, a wrong or malicious
// mirror can never cause acceptance — it can only fail honestly.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type prepPackRelease struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Bytes   int64  `json:"bytes"`
}

// prepPackReleases pins the official artifacts. The digests are measured from
// the exact CI-built candidate archives validated for this issue; the operator
// publishes those same verified artifacts byte-identical at the official
// location: the release tagged preparation-pack-v1.1.0 in this repository,
// with the three artifact files of preparation-pack CI run 46200618904
// attached unmodified.
var prepPackReleases = map[string]prepPackRelease{
	"linux-x64": {
		Version: "1.1.0",
		URL:     "https://github.com/suraj-singh12/gnss-android-tracking/releases/download/preparation-pack-v1.1.0/gnss-prep-pack-linux-x64.tar.gz",
		SHA256:  prepPackDigestLinuxX64,
		Bytes:   66773553,
	},
	"windows-x64": {
		Version: "1.1.0",
		URL:     "https://github.com/suraj-singh12/gnss-android-tracking/releases/download/preparation-pack-v1.1.0/gnss-prep-pack-windows-x64.zip",
		SHA256:  prepPackDigestWindowsX64,
		Bytes:   61208564,
	},
	"macos-arm64": {
		Version: "1.1.0",
		URL:     "https://github.com/suraj-singh12/gnss-android-tracking/releases/download/preparation-pack-v1.1.0/gnss-prep-pack-macos-arm64.tar.gz",
		SHA256:  prepPackDigestMacosARM64,
		Bytes:   47680381,
	},
}

type packDownloadState struct {
	Stage    string `json:"stage"` // idle | downloading | verifying | installing | complete | failed | cancelled
	Received int64  `json:"received_bytes"`
	Total    int64  `json:"total_bytes"`
	Error    string `json:"error,omitempty"`
	Updated  string `json:"updated"`
}

var packDownload = struct {
	sync.Mutex
	state  packDownloadState
	cancel context.CancelFunc
	active bool
}{state: packDownloadState{Stage: "idle"}}

func packDownloadSnapshot() packDownloadState {
	packDownload.Lock()
	defer packDownload.Unlock()
	return packDownload.state
}

func packDownloadSet(f func(*packDownloadState)) {
	packDownload.Lock()
	f(&packDownload.state)
	packDownload.state.Updated = time.Now().UTC().Format(wireTime)
	packDownload.Unlock()
}

// packDownloadURL resolves the download location: the compiled-in official
// release URL, overridable for verification through the documented mirror hook.
func packDownloadURL(rel prepPackRelease) string {
	if mirror := os.Getenv("GNSS_PREP_PACK_MIRROR"); mirror != "" {
		return mirror + "/" + filepath.Base(rel.URL)
	}
	return rel.URL
}

// runPackDownload executes the managed acquisition: resumable bounded download,
// exact-bytes digest verification before extraction, then the established
// validation/import path. Interrupted downloads resume through HTTP ranges
// against the retained partial file.
func (s *Store) runPackDownload(ctx context.Context, rel prepPackRelease) {
	target := prepPackTarget()
	staging := filepath.Join(s.prepPackRoot(), "download")
	if e := os.MkdirAll(staging, 0700); e != nil {
		packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
		return
	}
	partial := filepath.Join(staging, target+".partial")
	// The partial file is kept on failure or cancel so Retry resumes it (#111);
	// it is removed only after installation or a fingerprint mismatch.
	h := sha256.New()
	var total int64
	// resume from a retained partial download when the server supports ranges
	var existing int64
	if st, e := os.Stat(partial); e == nil {
		existing = st.Size()
		if rel.Bytes > 0 && existing > rel.Bytes {
			_ = os.Remove(partial) // larger than the official artifact: not resumable
			existing = 0
		}
	}
	writeMode := os.O_CREATE | os.O_WRONLY
	if existing > 0 {
		writeMode |= os.O_APPEND
		// the partial prefix must be re-hashed into the running digest
		f, e := os.Open(partial)
		if e == nil {
			_, _ = io.Copy(h, f)
			f.Close()
		} else {
			existing = 0
		}
	} else {
		writeMode |= os.O_TRUNC
	}
	// Disk admission before any network request (#124 audit D5): the rest of the
	// archive plus room to unpack it, and the usual reserve.
	if rel.Bytes > 0 {
		need := uint64(rel.Bytes-min(existing, rel.Bytes)) + 2*uint64(rel.Bytes)
		if e := mapDiskReserve(partial, need+prepDiskReserve); e != nil {
			packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
			return
		}
	}
	f, e := os.OpenFile(partial, writeMode, 0600)
	if e != nil {
		packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
		return
	}
	url := packDownloadURL(rel)
	total = existing
	packDownloadSet(func(st *packDownloadState) { st.Received = existing })
	for attempt := 0; attempt < 3 && !(rel.Bytes > 0 && existing == rel.Bytes); attempt++ {
		if ctx.Err() != nil {
			f.Close()
			packDownloadSet(func(st *packDownloadState) { st.Stage = "cancelled" })
			return
		}
		req, e := http.NewRequestWithContext(ctx, "GET", url, nil)
		if e != nil {
			f.Close()
			packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
			return
		}
		req.Header.Set("User-Agent", "GNSS-Command/0.1 preparation tools acquisition")
		if existing > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
		}
		client := mapHTTPClient(ctx, &http.Client{Timeout: 20 * time.Minute})
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 || req.URL.User != nil {
				return errors.New("unapproved preparation pack redirect")
			}
			original := via[0].URL
			sameOrigin := req.URL.Host == original.Host && req.URL.Scheme == original.Scheme
			githubAsset := original.Scheme == "https" && original.Host == "github.com" && req.URL.Scheme == "https" && req.URL.Host == "release-assets.githubusercontent.com"
			if !sameOrigin && !githubAsset {
				return errors.New("unapproved preparation pack redirect")
			}
			return nil
		}
		resp, e := client.Do(req)
		if e != nil {
			if attempt == 2 {
				f.Close()
				packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", "download failed: "+e.Error() })
				return
			}
			time.Sleep(2 * time.Second)
			continue
		}
		if resp.StatusCode == 200 && existing > 0 {
			// server ignored the range: restart the digest and the file
			existing = 0
			h = sha256.New()
			f.Close()
			f, e = os.OpenFile(partial, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
			if e != nil {
				resp.Body.Close()
				packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
				return
			}
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			// the retained part cannot be continued: discard it so Retry starts clean
			resp.Body.Close()
			f.Close()
			_ = os.Remove(partial)
			packDownloadSet(func(st *packDownloadState) {
				st.Stage, st.Error = "failed", "the download server could not continue the partial download (HTTP 416) — it was discarded; retry downloads it again"
			})
			return
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			resp.Body.Close()
			f.Close()
			packDownloadSet(func(st *packDownloadState) {
				st.Stage, st.Error = "failed", fmt.Sprintf("download server returned HTTP %d — the official release may not be published yet; use offline import instead", resp.StatusCode)
			})
			return
		}
		if resp.StatusCode == 206 {
			if start, _, ok := parseContentRange(resp.Header.Get("Content-Range")); !ok || start != existing {
				resp.Body.Close()
				f.Close()
				_ = os.Remove(partial)
				packDownloadSet(func(st *packDownloadState) {
					st.Stage, st.Error = "failed", "the download server returned an inconsistent resumed range — the partial download was discarded; retry downloads it again"
				})
				return
			}
		}
		expected := int64(0)
		if rel, ok := prepPackReleases[prepPackTarget()]; ok {
			expected = rel.Bytes
		}
		total = existing + resp.ContentLength
		packDownloadSet(func(st *packDownloadState) { st.Total = total })
		buf := make([]byte, 128<<10)
		failed := false
		for {
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				if expected > 0 && existing+int64(n) > expected {
					// the official archive size is compiled in alongside its digest:
					// anything larger is not the authentic artifact — stop before it
					// consumes disk, regardless of what the mirror claims.
					resp.Body.Close()
					f.Close()
					packDownloadSet(func(st *packDownloadState) {
						st.Stage, st.Error = "failed", "download exceeds the official package size — the source is not serving the authentic artifact"
					})
					return
				}
				if _, werr := f.Write(buf[:n]); werr != nil {
					resp.Body.Close()
					f.Close()
					packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", "writing download failed: "+werr.Error() })
					return
				}
				h.Write(buf[:n])
				existing += int64(n)
				packDownloadSet(func(st *packDownloadState) { st.Received = existing })
			}
			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				if ctx.Err() != nil {
					resp.Body.Close()
					f.Close()
					packDownloadSet(func(st *packDownloadState) { st.Stage = "cancelled" })
					return
				}
				failed = true
				break
			}
			if ctx.Err() != nil {
				resp.Body.Close()
				f.Close()
				packDownloadSet(func(st *packDownloadState) { st.Stage = "cancelled" })
				return
			}
		}
		resp.Body.Close()
		if !failed {
			break
		}
		// interrupted: retain the partial file for the next resume attempt
		if attempt == 2 {
			f.Close()
			packDownloadSet(func(st *packDownloadState) {
				st.Stage, st.Error = "failed", "download interrupted repeatedly — check the connection and retry; partial download is retained"
			})
			return
		}
		time.Sleep(2 * time.Second)
	}
	if e := f.Close(); e != nil {
		packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
		return
	}
	// verify the exact received bytes before any extraction begins
	packDownloadSet(func(st *packDownloadState) { st.Stage = "verifying" })
	if hex.EncodeToString(h.Sum(nil)) != rel.SHA256 {
		_ = os.Remove(partial)
		packDownloadSet(func(st *packDownloadState) {
			st.Stage, st.Error = "failed", "the downloaded tools do not match the official fingerprint — the download was discarded and nothing was installed"
		})
		return
	}
	packDownloadSet(func(st *packDownloadState) { st.Stage = "installing" })
	src, e := os.Open(partial)
	if e != nil {
		packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", e.Error() })
		return
	}
	info, err := s.importPrepPack(ctx, src, total, rel.SHA256)
	src.Close()
	if err != nil {
		packDownloadSet(func(st *packDownloadState) { st.Stage, st.Error = "failed", err.Error() })
		return
	}
	_ = os.Remove(partial)
	packDownloadSet(func(st *packDownloadState) {
		st.Stage = "complete"
		st.Error = ""
		_ = info
	})
}

func (s *Store) prepPackDownloadHTTP(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/local/preparation-pack-release":
		if r.Method != "GET" {
			failure(w, 405, "method_not_allowed", errors.New("use GET"))
			return true
		}
		target := prepPackTarget()
		rel, ok := prepPackReleases[target]
		out := map[string]any{
			"target":  target,
			"state":   packDownloadSnapshot(),
			"note":    "tool downloads are authenticated against the official fingerprint compiled into this Command — never against anything inside the download",
			"managed": ok && rel.SHA256 != "",
		}
		if ok {
			out["version"] = rel.Version
			out["bytes"] = rel.Bytes
		}
		respond(w, 200, out)
		return true
	case "/local/preparation-pack-download":
		if s.enhancedOnly(w) {
			return true
		}
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		rel, ok := prepPackReleases[prepPackTarget()]
		if !ok || rel.SHA256 == "" {
			failure(w, 422, "unsupported_target", errors.New("no official preparation tools release is compiled in for this platform — use offline import"))
			return true
		}
		packDownload.Lock()
		if packDownload.active {
			packDownload.Unlock()
			failure(w, 409, "download_active", errors.New("a tools download is already in progress"))
			return true
		}
		// Get a Map attaches the pack to its already approved logical map. The
		// existing standalone pack setup path still accepts an empty POST.
		ctx, cancel := context.WithCancel(context.Background())
		if r.ContentLength != 0 {
			var in preparationRequest
			err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
			if err == nil {
				err = in.validate()
			}
			if err != nil {
				cancel()
				packDownload.Unlock()
				failure(w, 400, "invalid_request", err)
				return true
			}
			jobID, _, err := s.beginPreparationTransfer(in)
			if err != nil {
				cancel()
				packDownload.Unlock()
				failure(w, 500, "ledger_failed", err)
				return true
			}
			ctx = context.WithValue(ctx, mapBudgetKey{}, &mapBudget{s: s, id: jobID, fixed: true})
		}
		packDownload.active = true
		packDownload.state = packDownloadState{Stage: "downloading", Updated: time.Now().UTC().Format(wireTime)}
		packDownload.Unlock()
		packDownload.Lock()
		packDownload.cancel = cancel
		packDownload.Unlock()
		go func() {
			defer cancel()
			defer func() {
				packDownload.Lock()
				packDownload.active = false
				packDownload.Unlock()
			}()
			s.runPackDownload(ctx, rel)
		}()
		respond(w, 200, map[string]any{"started": true})
		return true
	case "/local/preparation-pack-download-status":
		if r.Method != "GET" {
			failure(w, 405, "method_not_allowed", errors.New("use GET"))
			return true
		}
		respond(w, 200, packDownloadSnapshot())
		return true
	case "/local/preparation-pack-download-cancel":
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		packDownload.Lock()
		if packDownload.cancel != nil {
			packDownload.cancel()
		}
		packDownload.Unlock()
		respond(w, 200, map[string]bool{"cancelled": true})
		return true
	}
	return false
}
