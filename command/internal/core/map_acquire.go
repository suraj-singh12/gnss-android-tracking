package core

// Command-owned background map acquisition and durable job state (issue #124).
// Both Legacy (Format 1 chunked) and Enhanced (Format 2) acquisitions persist
// sufficient state in offline_map_jobs to survive browser close/reload and
// Command process restart, prioritize fast verified vector availability first,
// and run under the existing single heavy preparation slot (terrainPreparation).
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	acquireStageVector   = "Downloading map data"
	acquireStageTerrain  = "Downloading terrain & elevation"
	acquireStagePaused   = "paused"
	acquireStageComplete = "complete"
	acquireStageFailed   = "failed"
	acquireStageCancel   = "cancelled"
)

type prepDiagnosticAttempt struct {
	Tool      string `json:"tool,omitempty"`
	Strategy  string `json:"strategy,omitempty"`
	ExitCode  int    `json:"exit_code"`
	Reason    string `json:"reason,omitempty"`
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
	Stderr    string `json:"stderr,omitempty"`
	Error     string `json:"error,omitempty"`
}

// prepRoute names the processing route. A recorded deterministic failure
// only blocks Retry for the route that produced it, so a corrected Command
// retries a source that an earlier route could not process.
const prepRoute = "streaming-crop-1"

type prepDiagnostic struct {
	Stage         string                  `json:"stage,omitempty"`
	Tool          string                  `json:"tool,omitempty"`
	Strategy      string                  `json:"strategy,omitempty"`
	Route         string                  `json:"route,omitempty"`
	ExitCode      int                     `json:"exit_code"`
	Reason        string                  `json:"reason,omitempty"`
	ElapsedMS     int64                   `json:"elapsed_ms,omitempty"`
	PackVersion   string                  `json:"pack_version,omitempty"`
	SourceURL     string                  `json:"source_url,omitempty"`
	SourceName    string                  `json:"source_name,omitempty"`
	SourceBytes   int64                   `json:"source_bytes,omitempty"`
	SourceSHA256  string                  `json:"source_sha256,omitempty"`
	DiskFreeBytes uint64                  `json:"disk_free_bytes,omitempty"`
	Stderr        string                  `json:"stderr,omitempty"`
	Deterministic bool                    `json:"deterministic,omitempty"`
	Quarantined   bool                    `json:"quarantined,omitempty"`
	Attempts      []prepDiagnosticAttempt `json:"attempts,omitempty"`
}

// Embedded in both status documents with the existing Enhanced JSON keys.
type basicProgress struct {
	BasicCoverage    string `json:"basic_coverage,omitempty"`
	BasicChunksReady int    `json:"basic_chunks_ready,omitempty"`
	BasicChunksTotal int    `json:"basic_chunks_total,omitempty"`
}

func coverage(ready, total int) basicProgress {
	status := "partial"
	if ready == total && total > 0 {
		status = "complete"
	}
	return basicProgress{status, ready, total}
}

type legacyJobState struct {
	basicProgress
	ID              string                 `json:"id"`
	Mode            string                 `json:"mode"`
	Stage           string                 `json:"stage"`
	Detail          string                 `json:"detail,omitempty"`
	Error           string                 `json:"error,omitempty"`
	Cancelled       bool                   `json:"cancelled,omitempty"`
	MapID           string                 `json:"map_id"`
	UsableMapID     string                 `json:"usable_map_id,omitempty"`
	VectorReady     bool                   `json:"vector_ready,omitempty"`
	TerrainWanted   bool                   `json:"terrain_wanted,omitempty"`
	Missing         []string               `json:"missing,omitempty"`
	FailedParts     []string               `json:"failed_parts,omitempty"`
	PartErrors      map[string]string      `json:"part_errors,omitempty"`
	Started         string                 `json:"started"`
	Updated         string                 `json:"updated"`
	Received        int64                  `json:"received_bytes"`
	Circle          [2]float64             `json:"centre"`
	RadiusM         float64                `json:"radius_m"`
	Components      map[string]bool        `json:"components,omitempty"`
	Recoverable     bool                   `json:"recoverable,omitempty"`
	PausedOnRestart bool                   `json:"paused_on_restart,omitempty"`
	WaitingUntil    string                 `json:"waiting_until,omitempty"`
	Notes           []string               `json:"notes,omitempty"`
	Products        map[string]prepProduct `json:"products,omitempty"`
}

type legacyJob struct {
	mu     sync.Mutex
	state  legacyJobState
	cancel context.CancelFunc
	owner  *Store
	done   chan struct{}
}

func (j *legacyJob) snapshot() legacyJobState {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := j.state
	if j.state.Products != nil {
		st.Products = map[string]prepProduct{}
		for k, v := range j.state.Products {
			if v.State == "active" {
				v.Received = max(j.state.Received-v.base, 0)
			}
			st.Products[k] = v
		}
	}
	if j.state.PartErrors != nil {
		st.PartErrors = map[string]string{}
		for k, v := range j.state.PartErrors {
			st.PartErrors[k] = v
		}
	}
	if j.state.FailedParts != nil {
		st.FailedParts = append([]string(nil), j.state.FailedParts...)
	}
	if j.state.Missing != nil {
		st.Missing = append([]string(nil), j.state.Missing...)
	}
	if j.state.Notes != nil {
		st.Notes = append([]string(nil), j.state.Notes...)
	}
	return st
}

func (j *legacyJob) set(stage, detail string) {
	j.mu.Lock()
	j.state.Stage = stage
	j.state.Detail = detail
	j.state.Updated = time.Now().UTC().Format(wireTime)
	j.mu.Unlock()
}

var legacyJobs = struct {
	sync.Mutex
	job *legacyJob
}{}

func currentLegacyJob() *legacyJob {
	legacyJobs.Lock()
	defer legacyJobs.Unlock()
	return legacyJobs.job
}

func (s *Store) stopLegacyAcquisition() {
	legacyJobs.Lock()
	job := legacyJobs.job
	if job == nil || job.owner != s {
		legacyJobs.Unlock()
		return
	}
	job.cancel()
	legacyJobs.Unlock()
	<-job.done
}

// ---- durable offline_map_jobs persistence ----

const saveMapJobSQL = `INSERT INTO offline_map_jobs(id,mode,state,updated) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET mode=excluded.mode,state=excluded.state,updated=excluded.updated`

func (s *Store) saveMapJobRecord(id, mode string, payload any) error {
	if s == nil || s.db == nil || id == "" {
		return errors.New("missing map job")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	now := s.Now().UTC().Format(wireTime)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.Exec(saveMapJobSQL, id, mode, string(raw), now)
	return err
}

func (s *Store) loadPrepJobRecord(id string) (*prepJobState, error) {
	s.mu.Lock()
	var raw string
	err := s.db.QueryRow(`SELECT state FROM offline_map_jobs WHERE id=? AND mode='enhanced'`, id).Scan(&raw)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var st prepJobState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, err
	}
	return &st, nil
}

func (s *Store) loadLegacyJobRecord(id string) (*legacyJobState, error) {
	s.mu.Lock()
	var raw string
	err := s.db.QueryRow(`SELECT state FROM offline_map_jobs WHERE id=? AND mode='legacy'`, id).Scan(&raw)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var st legacyJobState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// markInterruptedMapJobsOnRestart transitions any previously-running persisted
// jobs into an explicit recoverable paused state when Command restarts, so the
// operator sees truthful recovery state and retains any already-published map.
func (s *Store) markInterruptedMapJobsOnRestart() {
	s.mu.Lock()
	rows, err := s.db.Query(`SELECT id,mode,state FROM offline_map_jobs`)
	if err != nil {
		s.mu.Unlock()
		return
	}
	type row struct{ id, mode, state string }
	var items []row
	for rows.Next() {
		var r row
		if rows.Scan(&r.id, &r.mode, &r.state) == nil {
			items = append(items, r)
		}
	}
	rows.Close()
	s.mu.Unlock()
	now := s.Now().UTC().Format(wireTime)
	for _, item := range items {
		if item.mode == "enhanced" {
			var st prepJobState
			if json.Unmarshal([]byte(item.state), &st) != nil {
				continue
			}
			if st.Stage != prepStageComplete && st.Stage != prepStageFailed && st.Stage != prepStageCancelled && st.Stage != acquireStagePaused {
				for k, v := range st.Products {
					if v.State == "active" {
						v.State = "waiting"
						st.Products[k] = v
					}
				}
				st.Stage = acquireStagePaused
				st.PausedOnRestart = true
				st.Recoverable = true
				if st.UsableMapID != "" {
					st.Detail = "Command restarted — your verified map is ready to open; resume to finish remaining layers"
				} else {
					st.Detail = "Command restarted — verified data kept; resume to continue"
				}
				st.Error = "Command restarted before all layers finished — verified data was kept"
				st.Updated = now
				_ = s.saveMapJobRecord(item.id, item.mode, st)
			}
		} else if item.mode == "legacy" {
			var st legacyJobState
			if json.Unmarshal([]byte(item.state), &st) != nil {
				continue
			}
			if st.Stage != acquireStageComplete && st.Stage != acquireStageFailed && st.Stage != acquireStageCancel && st.Stage != acquireStagePaused {
				for k, v := range st.Products {
					if v.State == "active" {
						v.State = "waiting"
						st.Products[k] = v
					}
				}
				st.Stage = acquireStagePaused
				st.PausedOnRestart = true
				st.Recoverable = true
				// A Legacy body can commit just before process loss and
				// before the following status save. Recheck actual bodies.
				st.setVectorCoverage(item.id, 0, 0)
				if j, err := s.readMapJob(item.id); err == nil {
					st.Received = j.Transfer.Received
					if chunks, err := s.acquisitionChunks(context.Background(), item.id, j); err == nil {
						st.setVectorCoverage(item.id, verifiedVectorCount(chunks), len(chunks))
					}
				}
				if st.UsableMapID != "" {
					st.Detail = "Command restarted — your verified vector map is ready to open; resume to finish remaining areas and layers"
				} else {
					st.Detail = "Command restarted — verified areas kept; resume to continue"
				}
				st.Error = "Command restarted before all areas finished — verified areas were kept"
				st.Updated = now
				_ = s.saveMapJobRecord(item.id, item.mode, st)
			}
		}
	}
}

func (s *Store) latestPersistedMapJob(modeFilter string) (string, json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mode, raw string
	var err error
	if modeFilter != "" {
		err = s.db.QueryRow(`SELECT mode,state FROM offline_map_jobs WHERE mode=? ORDER BY updated DESC,rowid DESC LIMIT 1`, modeFilter).Scan(&mode, &raw)
	} else {
		err = s.db.QueryRow(`SELECT mode,state FROM offline_map_jobs ORDER BY updated DESC,rowid DESC LIMIT 1`).Scan(&mode, &raw)
	}
	if err != nil {
		return "", nil, err
	}
	return mode, json.RawMessage(raw), nil
}

// ---- Command-owned Legacy background acquisition ----

var cooldownDurationRE = regexp.MustCompile(`cooldown ([0-9]+(?:\.[0-9]+)?(?:ms|s|m|h))`)

func parseCooldownWait(err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	if errors.Is(err, errMapCooldown) {
		return 10500 * time.Millisecond, true
	}
	msg := err.Error()
	if strings.Contains(msg, "Retry-After/cooldown ") {
		if m := cooldownDurationRE.FindStringSubmatch(msg); len(m) == 2 {
			if d, perr := time.ParseDuration(m[1]); perr == nil && d > 0 {
				if d > 120*time.Second {
					return 0, false // overly long provider backoff: surface truthfully for explicit retry
				}
				return d + 250*time.Millisecond, true
			}
		}
	}
	return 0, false
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (s *Store) isStopping() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

func verifiedVectorCount(chunks []chunkStatus) int {
	ready := 0
	for _, c := range chunks {
		if c.Vector.Status == "complete" {
			ready++
		}
	}
	return ready
}

func (st *legacyJobState) setVectorCoverage(id string, ready, total int) {
	st.basicProgress = coverage(ready, total)
	st.VectorReady = ready > 0
	st.UsableMapID = ""
	if st.VectorReady {
		st.UsableMapID = id
	}
}

func (s *Store) runLegacyJob(ctx context.Context, p *mapProvider, job *legacyJob, id string) {
	defer func() {
		s.saveMapJobRecord(id, "legacy", job.snapshot())
	}()
	j, err := s.readMapJob(id)
	if err != nil {
		job.mu.Lock()
		job.state.Stage = acquireStageFailed
		job.state.Error = err.Error()
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		return
	}
	chunks, err := s.acquisitionChunks(ctx, id, j)
	if err != nil {
		job.mu.Lock()
		job.state.Stage = acquireStageFailed
		job.state.Error = err.Error()
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		return
	}
	terrainWanted := false
	for _, v := range j.Components {
		if v {
			terrainWanted = true
			break
		}
	}
	ready := verifiedVectorCount(chunks)
	ledger := j.Transfer.Received
	job.mu.Lock()
	job.state.setVectorCoverage(id, ready, len(chunks))
	job.state.TerrainWanted = terrainWanted
	job.state.Received = ledger
	job.state.Products = map[string]prepProduct{
		"vector": {State: "waiting"},
	}
	if terrainWanted {
		job.state.Products["terrain"] = prepProduct{State: "waiting"}
	}
	job.state.PartErrors = map[string]string{}
	job.state.FailedParts = nil
	job.state.Error = ""
	job.state.PausedOnRestart = false
	job.mu.Unlock()
	s.saveMapJobRecord(id, "legacy", job.snapshot())

	layers := []string{"vector"}
	if terrainWanted {
		layers = append(layers, "terrain")
	}

	var firstErr error
	for _, layer := range layers {
		if ctx.Err() != nil {
			break
		}
		var todo []chunkStatus
		for _, c := range chunks {
			if layer == "terrain" && (c.Bounds[1] < -56 || c.Bounds[3] > 60) {
				continue
			}
			if layer == "vector" {
				if c.Vector.Status != "complete" {
					todo = append(todo, c)
				}
			} else {
				needs := c.Terrain.Status != "complete"
				if !needs {
					for k, v := range j.Components {
						if v && (c.Terrain.Metadata == nil || !c.Terrain.Metadata.Components[k]) {
							needs = true
							break
						}
					}
				}
				if needs {
					todo = append(todo, c)
				}
			}
		}
		if len(todo) == 0 {
			job.mu.Lock()
			prod := job.state.Products[layer]
			prod.State = "done"
			prod.Received = 0
			job.state.Products[layer] = prod
			if layer == "vector" {
				job.state.VectorReady = true
				job.state.UsableMapID = id
			}
			job.state.Updated = time.Now().UTC().Format(wireTime)
			job.mu.Unlock()
			s.saveMapJobRecord(id, "legacy", job.snapshot())
			continue
		}

		stageLabel := acquireStageVector
		if layer == "terrain" {
			stageLabel = acquireStageTerrain
		}
		base := ledger
		job.mu.Lock()
		prod := job.state.Products[layer]
		prod.State = "active"
		prod.base = base
		job.state.Products[layer] = prod
		job.state.Stage = stageLabel
		job.state.Detail = fmt.Sprintf("%s: area 1 of %d", stageLabel, len(todo))
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		s.saveMapJobRecord(id, "legacy", job.snapshot())

		var layerErr, areaErr error
		for i := 0; i < len(todo); i++ {
			if ctx.Err() != nil {
				layerErr = ctx.Err()
				break
			}
			c := todo[i]
			job.set(stageLabel, fmt.Sprintf("area %d of %d", i+1, len(todo)))
			cooldownRetries := 0
			for {
				var usedOverpass bool
				emit := func(ev DEMProgress) {
					if ev.Stage == "bounded Overpass request" {
						usedOverpass = true
					}
					job.mu.Lock()
					if ev.Bytes > 0 {
						ledger = max(ledger, ev.Bytes)
						job.state.Received = max(job.state.Received, ledger)
					}
					if ev.SourceRetained != nil {
						pr := job.state.Products[layer]
						pr.Retained = *ev.SourceRetained
						job.state.Products[layer] = pr
					}
					job.state.Updated = time.Now().UTC().Format(wireTime)
					job.mu.Unlock()
				}
				err = s.acquireMapChunk(ctx, p, id, c.Key, layer, emit)
				if tr, terr := s.transferState(id); terr == nil {
					ledger = max(ledger, tr.Received)
					job.mu.Lock()
					job.state.Received = max(job.state.Received, ledger)
					job.mu.Unlock()
				}
				if err == nil {
					if layer == "vector" {
						ready++
						job.mu.Lock()
						job.state.setVectorCoverage(id, ready, len(chunks))
						job.state.Updated = time.Now().UTC().Format(wireTime)
						job.mu.Unlock()
						if err := s.saveMapJobRecord(id, "legacy", job.snapshot()); err != nil {
							layerErr = err
							break
						}
					}
					if layer == "vector" && usedOverpass && i < len(todo)-1 {
						spacing := 10050 * time.Millisecond
						if p.areaTestInterval > 0 {
							spacing = p.areaTestInterval + 5*time.Millisecond
						}
						until := time.Now().UTC().Add(spacing)
						job.mu.Lock()
						job.state.Detail = fmt.Sprintf("waiting for provider request spacing before area %d of %d", i+2, len(todo))
						job.state.WaitingUntil = until.Format(wireTime)
						job.state.Updated = time.Now().UTC().Format(wireTime)
						job.mu.Unlock()
						if serr := sleepWithContext(ctx, spacing); serr != nil {
							layerErr = serr
						}
						job.mu.Lock()
						job.state.WaitingUntil = ""
						job.mu.Unlock()
					}
					break
				}
				if errors.Is(err, errDEMNoData) && layer == "terrain" {
					// Source voids are recorded on the chunk; continue remaining chunks.
					break
				}
				if waitDur, ok := parseCooldownWait(err); ok && cooldownRetries < 2 {
					if errors.Is(err, errMapCooldown) {
						// The local request spacing, not a fixed 10.5 s, decides how
						// long the next area waits.
						waitDur = p.areaCooldownRemaining()
					}
					cooldownRetries++
					until := time.Now().UTC().Add(waitDur)
					job.mu.Lock()
					job.state.Detail = fmt.Sprintf("waiting %s for provider request spacing", waitDur.Round(time.Second))
					job.state.WaitingUntil = until.Format(wireTime)
					job.state.Updated = time.Now().UTC().Format(wireTime)
					job.mu.Unlock()
					if serr := sleepWithContext(ctx, waitDur); serr != nil {
						layerErr = serr
						break
					}
					job.mu.Lock()
					job.state.WaitingUntil = ""
					job.mu.Unlock()
					continue
				}
				// A provider or coverage gap belongs to this area. Keep the
				// first cause while other areas use their own verified sources.
				var gap areaAcquisitionError
				if ctx.Err() == nil && errors.As(err, &gap) {
					if areaErr == nil {
						areaErr = fmt.Errorf("area %s: %w", c.Key, err)
					}
				} else {
					layerErr = err
				}
				break
			}
			if layerErr != nil {
				break
			}
		}
		if layerErr == nil {
			layerErr = ctx.Err()
		}
		if layerErr == nil {
			layerErr = areaErr
		}

		job.mu.Lock()
		pr := job.state.Products[layer]
		pr.Received = max(job.state.Received-pr.base, 0)
		if layerErr != nil {
			pr.State = "failed"
			job.state.Products[layer] = pr
			if job.state.PartErrors == nil {
				job.state.PartErrors = map[string]string{}
			}
			job.state.PartErrors[layer] = layerErr.Error()
			job.state.FailedParts = append(job.state.FailedParts, layer)
			if firstErr == nil {
				firstErr = layerErr
			}
		} else {
			pr.State = "done"
			job.state.Products[layer] = pr
			if layer == "vector" {
				job.state.VectorReady = true
				job.state.UsableMapID = id
			}
		}
		job.state.Updated = time.Now().UTC().Format(wireTime)
		job.mu.Unlock()
		s.saveMapJobRecord(id, "legacy", job.snapshot())
		if ctx.Err() != nil {
			break
		}
	}

	// Finalize status from authoritative chunk state in SQLite.
	finalChunks, finalErr := s.mapChunkStatuses(id, j)
	if firstErr == nil {
		firstErr = finalErr
	}
	allVectorDone := len(finalChunks) > 0
	allTerrainDone := true
	voids := 0
	unsupportedTerrain := false
	for _, c := range finalChunks {
		if c.Vector.Status != "complete" {
			allVectorDone = false
		}
		if terrainWanted {
			if c.Bounds[1] < -56 || c.Bounds[3] > 60 {
				unsupportedTerrain = true
			} else if c.Terrain.Status != "complete" {
				allTerrainDone = false
			}
			voids += c.Terrain.VoidCells
		}
	}
	var notes []string
	if voids > 0 {
		notes = append(notes, fmt.Sprintf("the elevation source has no data for %d terrain cells (source voids)", voids))
	}
	if unsupportedTerrain {
		notes = append(notes, "terrain is not available beyond 56° S – 60° N")
	}

	job.mu.Lock()
	job.state.Notes = notes
	if allVectorDone {
		job.state.VectorReady = true
		job.state.UsableMapID = id
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		if s.isStopping() {
			job.state.Stage = acquireStagePaused
			job.state.PausedOnRestart = true
			job.state.Cancelled = false
			job.state.Recoverable = true
			job.state.Error = "Command restarted while this map was in progress — verified areas were kept; press Resume to continue"
		} else {
			job.state.Stage = acquireStageCancel
			job.state.Cancelled = true
			job.state.Recoverable = true
			job.state.Error = "download stopped — verified areas were kept"
			if allVectorDone {
				job.state.Detail = "usable vector map ready; stopped before remaining layers finished"
			}
		}
	case firstErr != nil || !allVectorDone || (terrainWanted && !allTerrainDone):
		job.state.Stage = acquireStageFailed
		job.state.Recoverable = true
		if firstErr != nil {
			job.state.Error = firstErr.Error()
		} else {
			job.state.Error = "some map areas could not be acquired"
		}
		if allVectorDone && terrainWanted && !allTerrainDone {
			job.state.Detail = "usable vector map ready; terrain did not finish"
			job.state.Missing = []string{"terrain"}
		}
	default:
		job.state.Stage = acquireStageComplete
		job.state.Error = ""
		job.state.Detail = "complete"
		job.state.Missing = nil
		job.state.FailedParts = nil
	}
	job.state.Updated = time.Now().UTC().Format(wireTime)
	job.mu.Unlock()
}

func (s *Store) legacyAcquireHTTP(w http.ResponseWriter, r *http.Request, p *mapProvider) bool {
	if r.URL.Path == "/local/map-acquisition-active" {
		if r.Method != "GET" {
			failure(w, 405, "method_not_allowed", errors.New("use GET"))
			return true
		}
		w.Header().Set("Cache-Control", "no-store")
		// Prefer currently running in-memory job (Enhanced or Legacy).
		if ej := currentPrepJob(); ej != nil && ej.owner == s {
			st := ej.snapshot()
			if st.Stage != prepStageComplete && st.Stage != prepStageFailed && st.Stage != prepStageCancelled && st.Stage != acquireStagePaused {
				transfer, _ := s.transferState(st.ID)
				respond(w, 200, map[string]any{"mode": "enhanced", "state": st, "transfer": transfer, "active": true})
				return true
			}
		}
		if lj := currentLegacyJob(); lj != nil && lj.owner == s {
			st := lj.snapshot()
			if st.Stage != acquireStageComplete && st.Stage != acquireStageFailed && st.Stage != acquireStageCancel && st.Stage != acquireStagePaused {
				transfer, _ := s.transferState(st.ID)
				respond(w, 200, map[string]any{"mode": "legacy", "state": st, "transfer": transfer, "active": true})
				return true
			}
		}
		// Only the latest record per enabled mode can be restored. A
		// completion supersedes its own history, not the other mode's Retry.
		filter := ""
		if !s.enhancedMapEnabled() {
			filter = "legacy"
		}
		for {
			mode, raw, err := s.latestPersistedMapJob(filter)
			if err != nil {
				break
			}
			var meta struct {
				ID          string `json:"id"`
				Stage       string `json:"stage"`
				Recoverable bool   `json:"recoverable"`
			}
			if json.Unmarshal(raw, &meta) == nil && meta.ID != "" &&
				(meta.Stage == acquireStagePaused || meta.Stage == acquireStageCancel || (meta.Stage == acquireStageFailed && meta.Recoverable)) {
				transfer, _ := s.transferState(meta.ID)
				respond(w, 200, map[string]any{"mode": mode, "state": raw, "transfer": transfer, "active": false})
				return true
			}
			if filter != "" {
				break
			}
			filter = "legacy"
			if mode == "legacy" {
				filter = "enhanced"
			}
		}
		respond(w, 200, map[string]any{"state": "none"})
		return true
	}

	if !strings.HasPrefix(r.URL.Path, "/local/maps/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/local/maps/"), "/")
	if len(parts) != 2 {
		return false
	}
	id, action := parts[0], parts[1]
	switch action {
	case "acquire":
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		var in struct {
			ApprovedBytes  int64 `json:"approved_bytes"`
			ApproveFullMap bool  `json:"approve_full_map"`
		}
		if r.Body != nil {
			if e := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); e != nil && e != io.EOF {
				failure(w, 400, "invalid_approval", e)
				return true
			}
		}
		j, err := s.readMapJob(id)
		if err != nil {
			failure(w, 404, "map_unavailable", err)
			return true
		}
		if in.ApprovedBytes < 0 || (in.ApproveFullMap && in.ApprovedBytes != 0) {
			failure(w, 400, "invalid_approval", errors.New("choose one transfer approval"))
			return true
		}
		if !terrainPreparation.TryLock() {
			failure(w, 409, "map_busy", errors.New("another map preparation is active"))
			return true
		}
		started := false
		defer func() {
			if !started {
				terrainPreparation.Unlock()
			}
		}()
		// Approval changes the ledger only once this request owns the slot,
		// so a refused start (409) leaves the job's approval untouched (D6).
		if in.ApproveFullMap {
			if aerr := s.approveFullMap(id); aerr != nil {
				failure(w, 400, "invalid_approval", aerr)
				return true
			}
		} else if in.ApprovedBytes > 0 {
			if tr, terr := s.transferState(id); terr == nil && !tr.FullMap && tr.Allowance < in.ApprovedBytes {
				if aerr := s.approveMapTransfer(id, in.ApprovedBytes); aerr != nil {
					failure(w, 400, "invalid_approval", aerr)
					return true
				}
			}
		}
		now := time.Now().UTC().Format(wireTime)
		transfer, _ := s.transferState(id)
		job := &legacyJob{
			owner: s,
			done:  make(chan struct{}),
			state: legacyJobState{
				ID:          id,
				Mode:        "legacy",
				Stage:       acquireStageVector,
				Detail:      "starting map download",
				MapID:       id,
				Started:     now,
				Updated:     now,
				Received:    transfer.Received,
				Circle:      [2]float64{j.Plan.Request.Lon, j.Plan.Request.Lat},
				RadiusM:     j.Plan.Request.Radius,
				Components:  j.Components,
				Recoverable: true,
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), mapJobCeiling)
		job.cancel = cancel
		legacyJobs.Lock()
		select {
		case <-s.stop:
			legacyJobs.Unlock()
			cancel()
			failure(w, 503, "map_unavailable", errors.New("Command is shutting down"))
			return true
		default:
		}
		legacyJobs.job = job
		legacyJobs.Unlock()
		started = true
		go func() {
			defer close(job.done)
			defer cancel()
			defer terrainPreparation.Unlock()
			s.runLegacyJob(ctx, p, job, id)
		}()
		respond(w, 200, map[string]any{"started": true, "job": id})
		return true

	case "acquire-status":
		if r.Method != "GET" {
			failure(w, 405, "method_not_allowed", errors.New("use GET"))
			return true
		}
		w.Header().Set("Cache-Control", "no-store")
		if job := currentLegacyJob(); job != nil && job.owner == s && job.snapshot().ID == id {
			st := job.snapshot()
			transfer, _ := s.transferState(id)
			respond(w, 200, map[string]any{"state": st, "transfer": transfer})
			return true
		}
		st, err := s.loadLegacyJobRecord(id)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				respond(w, 200, map[string]any{"state": "none"})
				return true
			}
			failure(w, 503, "storage_unavailable", err)
			return true
		}
		transfer, _ := s.transferState(id)
		respond(w, 200, map[string]any{"state": st, "transfer": transfer})
		return true

	case "acquire-cancel":
		if r.Method != "POST" {
			failure(w, 405, "method_not_allowed", errors.New("use POST"))
			return true
		}
		if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host && origin != "https://"+r.Host {
			failure(w, 403, "forbidden", errors.New("same-origin controls only"))
			return true
		}
		job := currentLegacyJob()
		if job == nil || job.owner != s || job.snapshot().ID != id {
			respond(w, 200, map[string]any{"cancelled": false, "note": "no acquisition active"})
			return true
		}
		if job.cancel != nil {
			job.cancel()
		}
		respond(w, 200, map[string]any{"cancelled": true})
		return true
	}
	return false
}
