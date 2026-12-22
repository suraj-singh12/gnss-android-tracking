package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/embed"
)

type ReportedSession struct {
	ID       string `json:"tracking_session_id"`
	Start    string `json:"session_started_at"`
	Reported string `json:"reported_at"`
	Envelope int64  `json:"report_sequence"`
}
type Device struct {
	NonSOSReports       int64                    `json:"non_sos_reports"`
	DurableObservations int64                    `json:"durably_received_observations"`
	Reconstruction      *ReconstructionState     `json:"reconstruction"`
	Session             *ReportedSession         `json:"reported_tracking_session,omitempty"`
	CurrentPosition     bool                     `json:"current_position"`
	LiveX               *float64                 `json:"live_x_m"`
	LiveY               *float64                 `json:"live_y_m"`
	LocationReceived    string                   `json:"location_received_at"`
	LocationReason      string                   `json:"location_reason"`
	Color               string                   `json:"track_color"`
	Dash                string                   `json:"track_dash"`
	ID                  string                   `json:"device_id"`
	Snapshot            Message                  `json:"snapshot"`
	Location            *Message                 `json:"location"`
	Contact             string                   `json:"last_contact"`
	Desired             Config                   `json:"desired_config"`
	Converged           bool                     `json:"config_converged"`
	ContactCondition    string                   `json:"contact_condition"`
	GNSSCondition       string                   `json:"gnss_condition"`
	LocationAge         *float64                 `json:"location_age_s"`
	UsefulPoints        int                      `json:"useful_points"`
	Total               float64                  `json:"total_m"`
	PhoneQueue          *QueueProgress           `json:"last_reported_phone_queue"`
	HistorySessions     map[string]*HistoryState `json:"history_sessions"`
	History             *HistoryState            `json:"history"`
	Evidence            *Counters                `json:"field_evidence,omitempty"`
}
type Window struct {
	AllHistory bool              `json:"all_retained_history,omitempty"`
	ID         string            `json:"segment_id"`
	Start      time.Time         `json:"start"`
	Stop       *time.Time        `json:"stop"`
	Policy     Policy            `json:"policy"`
	Reason     string            `json:"reason"`
	Sessions   map[string]string `json:"sessions,omitempty"`
}
type Recording struct {
	ID      string     `json:"recording_id"`
	Status  string     `json:"status"`
	Started time.Time  `json:"started_at"`
	Stopped *time.Time `json:"stopped_at,omitempty"`
	Active  bool       `json:"active"`
	Windows []Window   `json:"windows"`
	Mode    string     `json:"mode"`
}
type SOSAlert struct {
	Device       string  `json:"device_id"`
	Event        string  `json:"event_id"`
	Party        Party   `json:"party"`
	Triggered    string  `json:"triggered_at"`
	Captured     string  `json:"captured_at"`
	Received     string  `json:"received_at"`
	Fix          *Fix    `json:"fix"`
	GNSS         string  `json:"gnss_status"`
	Freshness    string  `json:"location_freshness"`
	Acknowledged *string `json:"operator_acknowledged_at"`
	// PhoneNotice records whether the #87 acknowledgement notice was queued for
	// the phone (queued, phone_not_enrolled or phone_control_storage_full).
	PhoneNotice string `json:"operator_ack_phone_notice,omitempty"`
}

func alertFrom(m Message, received string) SOSAlert {
	freshness := "missing"
	if m.Fix != nil {
		freshness = "last_known"
		if m.Health.GNSS == "fix" && m.Fix.Age <= 30000 {
			freshness = "fresh_at_capture"
		}
		if absClock(m) > 120 {
			freshness = "clock_anomaly"
		}
	}
	return SOSAlert{Device: m.Device, Event: m.SOS.EventID, Party: m.Party,
		Triggered: m.SOS.Triggered, Captured: m.Captured, Received: received,
		Fix: m.Fix, GNSS: m.Health.GNSS, Freshness: freshness}
}
func absClock(m Message) float64 {
	if m.Fix == nil {
		return 0
	}
	d := instant(m.Captured).Sub(instant(m.Fix.Observed)).Seconds() - float64(m.Fix.Age)/1000
	if d < 0 {
		return -d
	}
	return d
}

type State struct {
	ReceiptCountsVersion         int                `json:"receipt_counts_version"`
	HistoryReconstructionVersion int                `json:"history_reconstruction_version"`
	Alerts                       []SOSAlert         `json:"sos_alerts"`
	Authority                    string             `json:"authority_id"`
	Policy                       Policy             `json:"policy"`
	Devices                      map[string]*Device `json:"devices"`
	Recording                    *Recording         `json:"recording"`
	Points                       []Point            `json:"points"`
	Decisions                    []Decision         `json:"decisions"`
	ReceiptVersion               int64              `json:"receipt_version"`
	RawVersion                   int64              `json:"raw_version"`
	ProjectionVersion            int64              `json:"projection_version"`
	ProjectionPending            bool               `json:"projection_pending"`
	ProjectionError              string             `json:"projection_error,omitempty"`
	RawPoints                    []Point            `json:"raw_points,omitempty"`
	Provisional                  []Point            `json:"provisional_points,omitempty"`
}
type Store struct {
	pairing              pairRuntime
	saveMu               sync.Mutex
	presentationDone     chan struct{}
	walBudget            int64
	path                 string
	historyGate          sync.Mutex
	historyAdmission     sync.Mutex
	historyDevices       map[string]bool
	historySlots         chan struct{}
	streamThreshold      int
	viewMu               sync.Mutex
	viewDB               *sql.DB
	projectionDB         *sql.DB
	liveDB               *sql.DB
	viewRaw              rawCursor
	dashboardCounters    map[string]*Counters
	dashboardEvidenceRow int64
	dashboardReceipts    map[string][]Receipt
	db                   *sql.DB
	historyBatchBytes    int
	historyBatchRecords  int
	runtime              runtimeDiagnostics
	mu                   sync.Mutex
	Now                  func() time.Time
	wake                 chan struct{}
	stop                 chan struct{}
	done                 chan struct{}
	closeOnce            sync.Once
	closeError           error
	projectionMu         sync.Mutex
	projectionRaw        map[string]*rawCursor
	projectionByteBudget int
	projections          map[string]*ProjectionCache
	enhancedMap          bool
	// previewTiles is read on every dashboard response (CSP), so it must
	// never wait on the ingestion mutex.
	previewTiles atomic.Value // string
}

// SetEnhancedMapEnabled records the operator's launch-time opt-in to enhanced
// (Format 2 / MapLibre) LIVE rendering. Default off: without the flag every
// behaviour is exactly the legacy experience. Set once at startup before
// serving; read-only afterwards.
func (s *Store) SetEnhancedMapEnabled(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enhancedMap = enabled
}

func (s *Store) enhancedMapEnabled() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enhancedMap
}

var ErrConflict = errors.New("identity conflict")
var ErrAction = errors.New("invalid recording action")

// Larger transport ceilings are opt-in and bounded. The default remains 64 KiB
// because measured fleet results did not justify its increased priority latency.
func OpenWithBatchLimit(path string, bytes int) (*Store, error) {
	switch bytes {
	case 65536, 131072, 262144, 524288, 1048576, 2097152:
	default:
		return nil, fmt.Errorf("history batch bytes must be a supported 64 KiB..2 MiB candidate")
	}
	s, err := Open(path)
	if err != nil {
		return nil, err
	}
	s.historyBatchBytes, s.historyBatchRecords = bytes, max(128, min(4096, bytes/512))
	return s, nil
}

func Open(path string) (*Store, error) {
	if path != ":memory:" {
		// Map caches, scratch space and native preparation tools derive their
		// locations from this path. Tools run in another working directory, so
		// a relative -db path must be resolved once, here.
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		path = absolute
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		// Restrict existing credential storage before opening SQLite. The private
		// VFS also protects newly created database/journal/SHM companions.
		if err := privateFile(path); err != nil {
			return nil, err
		}
		for _, private := range []string{path, path + "-wal", path + "-shm"} {
			if err := os.Chmod(private, 0600); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	// SQLite is compiled into embedded WASM and executed by Go's wazero runtime.
	dsn, err := privateDSN(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{path: path, historyDevices: map[string]bool{}, historySlots: make(chan struct{}, 2), streamThreshold: 20000, projectionByteBudget: 64 * 1024 * 1024, db: db, historyBatchBytes: 65536, historyBatchRecords: 128, Now: time.Now, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), projections: map[string]*ProjectionCache{}, projectionRaw: map[string]*rawCursor{}}
	fail := func(e error) (*Store, error) { db.Close(); return nil, e }
	for _, q := range []string{"PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA journal_size_limit=67108864", "PRAGMA busy_timeout=5000", `CREATE TABLE IF NOT EXISTS raw (device TEXT NOT NULL, message TEXT NOT NULL, sequence INTEGER NOT NULL, known TEXT NOT NULL, wire BLOB NOT NULL, received TEXT NOT NULL, PRIMARY KEY(device,message), UNIQUE(device,sequence))`, `CREATE TABLE IF NOT EXISTS state (id INTEGER PRIMARY KEY CHECK(id=1), data TEXT NOT NULL)`, `CREATE TABLE IF NOT EXISTS retired (recording TEXT PRIMARY KEY, data TEXT NOT NULL)`, `CREATE TABLE IF NOT EXISTS field_evidence (ordinal INTEGER PRIMARY KEY AUTOINCREMENT, data TEXT NOT NULL)`} {
		if _, err = db.Exec(q); err != nil {
			return fail(err)
		}
	}
	if err = s.initControl(); err != nil {
		return fail(err)
	}
	if err = s.initPairing(); err != nil {
		return fail(err)
	}
	state := State{Authority: id(), Policy: DefaultPolicy(), Devices: map[string]*Device{}, Points: []Point{}, Decisions: []Decision{}}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_maps (id TEXT PRIMARY KEY, source TEXT NOT NULL, data BLOB NOT NULL, created TEXT NOT NULL)`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_terrain (map_id TEXT PRIMARY KEY REFERENCES offline_maps(id), data BLOB NOT NULL)`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_chunks (
 map_id TEXT NOT NULL REFERENCES offline_maps(id), chunk_key TEXT NOT NULL,
 vector BLOB, terrain BLOB, vector_evidence TEXT NOT NULL DEFAULT '{}', terrain_evidence TEXT NOT NULL DEFAULT '{}',
 PRIMARY KEY(map_id,chunk_key))`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_transfers(map_id TEXT PRIMARY KEY REFERENCES offline_maps(id),data TEXT NOT NULL)`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_tiles (
 map_id TEXT NOT NULL REFERENCES offline_maps(id), product TEXT NOT NULL,
 z INTEGER NOT NULL, x INTEGER NOT NULL, y INTEGER NOT NULL,
 data BLOB NOT NULL, sha TEXT NOT NULL,
 PRIMARY KEY(map_id,product,z,x,y)) WITHOUT ROWID`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_pins (
 map_id TEXT NOT NULL, revision TEXT NOT NULL, kind TEXT NOT NULL, created TEXT NOT NULL,
 PRIMARY KEY(map_id,revision,kind))`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_jobs (
 id TEXT PRIMARY KEY, mode TEXT NOT NULL, state TEXT NOT NULL, updated TEXT NOT NULL)`); err != nil {
		return fail(err)
	}
	// Ownership is recorded only by new publications. Existing maps cannot
	// safely be grouped by their name, source, location or creation time.
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS offline_map_publications(
 ordinal INTEGER PRIMARY KEY, map_id TEXT UNIQUE NOT NULL, job_id TEXT NOT NULL)`); err != nil {
		return fail(err)
	}
	if err = sourceSchema(&Store{db: db}); err != nil {
		return fail(err)
	}
	b, _ := json.Marshal(state)
	if _, err = db.Exec("INSERT OR IGNORE INTO state(id,data) VALUES(1,?)", string(b)); err != nil {
		return fail(err)
	}
	// Backfill the first receipt of the existing latest observation in older DBs.
	tx, err := db.Begin()
	if err != nil {
		return fail(err)
	}
	// Additive migration: derived arrays leave the frequently updated receipt state.
	// They remain the one authoritative cached projection, not another raw store.
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS projection_state(id INTEGER PRIMARY KEY CHECK(id=1),data TEXT NOT NULL)`); err != nil {
		tx.Rollback()
		return fail(err)
	}
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS projection_chunks(ordinal INTEGER PRIMARY KEY,data TEXT NOT NULL)`); err != nil {
		tx.Rollback()
		return fail(err)
	}
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS projection_device_chunks(device TEXT NOT NULL,generation TEXT NOT NULL,ordinal INTEGER NOT NULL,data TEXT NOT NULL,PRIMARY KEY(device,generation,ordinal))`); err != nil {
		tx.Rollback()
		return fail(err)
	}
	if _, err = tx.Exec(`INSERT OR IGNORE INTO projection_state SELECT 1,json_object('points',json_extract(data,'$.points'),'decisions',json_extract(data,'$.decisions')) FROM state WHERE id=1`); err != nil {
		tx.Rollback()
		return fail(err)
	}
	existing, err := loadReceiptState(tx)
	if err == nil && existing.ReceiptCountsVersion < 1 {
		rows, e := tx.Query("SELECT device,SUM(CASE WHEN json_extract(known,'$.type')='location' THEN 1 ELSE 0 END),SUM(CASE WHEN json_extract(known,'$.type')!='sos' THEN 1 ELSE 0 END) FROM raw GROUP BY device")
		if e != nil {
			err = e
		} else {
			for rows.Next() {
				var device string
				var count, nonSOS int64
				if e = rows.Scan(&device, &count, &nonSOS); e != nil {
					break
				}
				if d := existing.Devices[device]; d != nil {
					d.DurableObservations = count
					d.NonSOSReports = nonSOS
				}
			}
			if e == nil {
				e = rows.Err()
			}
			rows.Close()
			err = e
		}
		existing.ReceiptCountsVersion = 1
	}
	if err == nil {
		for _, d := range existing.Devices {
			if d.Location != nil && d.LocationReceived == "" {
				err = tx.QueryRow("SELECT received FROM raw WHERE device=? AND message=?", d.ID, d.Location.ID).Scan(&d.LocationReceived)
				if err != nil {
					break
				}
			}
		}
	}
	if err == nil {
		err = saveReceiptState(tx, existing)
	}
	if err == nil {
		for _, a := range existing.Alerts {
			err = writeEvidence(tx, Evidence{At: s.Now().UTC().Format(wireTime), Kind: "sos_restored", Device: a.Device,
				SOSRef: sosRef(a.Event), SOSAcknowledged: a.Acknowledged, FirstReceived: a.Received})
			if err != nil {
				break
			}
		}
	}
	if err == nil {
		err = tx.Commit()
	} else {
		tx.Rollback()
	}
	if err != nil {
		return fail(err)
	}
	revision := BuildRevision()
	event, _ := json.Marshal(Evidence{At: s.Now().UTC().Format(wireTime), Kind: "command_open", Revision: &revision})
	if _, err = db.Exec("INSERT INTO field_evidence(data) VALUES(?)", string(event)); err != nil {
		return fail(err)
	}
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS observation_identity(device TEXT NOT NULL, session TEXT NOT NULL, sequence INTEGER NOT NULL, observation TEXT NOT NULL, message TEXT NOT NULL, PRIMARY KEY(device,session,sequence), UNIQUE(device,observation))`,
		`CREATE INDEX IF NOT EXISTS raw_history_progress ON raw(device,json_extract(known,'$.history_progress.tracking_session_id'),json_extract(known,'$.history_progress.measured_at')) WHERE json_extract(known,'$.history_progress') IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS receipt_roles(device TEXT NOT NULL,message TEXT NOT NULL,role TEXT NOT NULL,PRIMARY KEY(device,message))`,
		`CREATE TABLE IF NOT EXISTS projection_work(device TEXT PRIMARY KEY, earliest TEXT NOT NULL, generation INTEGER NOT NULL DEFAULT 0)`,
	} {
		if _, err = db.Exec(q); err != nil {
			return fail(err)
		}
	}
	rows, err := db.Query("PRAGMA table_info(projection_work)")
	if err != nil {
		return fail(err)
	}
	found := false
	servedFound := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, kind string
		var def any
		if err = rows.Scan(&cid, &name, &kind, &notnull, &def, &pk); err != nil {
			rows.Close()
			return fail(err)
		}
		found = found || name == "generation"
		servedFound = servedFound || name == "last_served"
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fail(err)
	}
	if !found {
		if _, err = db.Exec("ALTER TABLE projection_work ADD COLUMN generation INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fail(err)
		}
	}
	if !servedFound {
		if _, err = db.Exec("ALTER TABLE projection_work ADD COLUMN last_served INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fail(err)
		}
	}
	if _, err = db.Exec(`CREATE INDEX IF NOT EXISTS raw_chronological_key ON raw(device,` + chronologicalKey + `) WHERE json_extract(known,'$.type')='location'`); err != nil {
		return fail(err)
	}
	if _, err = db.Exec(`CREATE INDEX IF NOT EXISTS raw_extensions_missing ON raw(device) WHERE ` + missingHistoryExtensions); err != nil {
		return fail(err)
	}
	if err = s.backfillObservationIdentity(); err != nil {
		return fail(err)
	}
	if err = s.upgradeHistoryReconstruction(); err != nil {
		return fail(err)
	}
	if err = s.validateProjectionCache(); err != nil {
		return fail(err)
	}
	if path != ":memory:" {
		// A single bounded WAL reader uses the same authoritative database. Cold
		// dashboard materialization must not hold the ingestion mutex/connection.
		s.viewDB, err = driver.Open(dsn, func(c *sqlite3.Conn) error {
			return c.Exec("PRAGMA query_only=ON; PRAGMA busy_timeout=5000")
		})
		if err != nil {
			return fail(err)
		}
		s.projectionDB, err = driver.Open(dsn, func(c *sqlite3.Conn) error {
			return c.Exec("PRAGMA query_only=ON; PRAGMA busy_timeout=5000")
		})
		if err != nil {
			s.viewDB.Close()
			return fail(err)
		}
		s.liveDB, err = driver.Open(dsn, func(c *sqlite3.Conn) error { return c.Exec("PRAGMA query_only=ON; PRAGMA busy_timeout=1000") })
		if err != nil {
			s.projectionDB.Close()
			s.viewDB.Close()
			return fail(err)
		}
		s.liveDB.SetMaxOpenConns(1)
		s.projectionDB.SetMaxOpenConns(1)
		s.viewDB.SetMaxOpenConns(1)
		if err = s.viewDB.Ping(); err != nil {
			s.viewDB.Close()
			return fail(err)
		}
	}
	if err = s.initPresentation(); err != nil {
		return fail(err)
	}
	if err = s.initPlaybackIndex(); err != nil {
		return fail(err)
	}
	s.presentationDone = make(chan struct{})
	go s.presentationRuntime()
	s.cleanProjectionChunks("", "")
	go s.projectionLoop()
	s.notifyProjection()
	return s, nil
}
func (s *Store) Close() error {
	s.closeOnce.Do(func() {
		close(s.stop)
		s.stopPreparation()
		s.stopLegacyAcquisition()
		<-s.done
		<-s.presentationDone
		if s.viewDB != nil {
			s.closeError = s.viewDB.Close()
		}
		if s.projectionDB != nil {
			s.closeError = errors.Join(s.closeError, s.projectionDB.Close())
		}
		if s.liveDB != nil {
			s.closeError = errors.Join(s.closeError, s.liveDB.Close())
		}
		s.closeError = errors.Join(s.closeError, s.db.Close())
	})
	return s.closeError
}

func loadReceiptState(tx *sql.Tx) (State, error) {
	var st State
	var b string
	if err := tx.QueryRow("SELECT data FROM state WHERE id=1").Scan(&b); err != nil {
		return st, err
	}
	err := json.Unmarshal([]byte(b), &st)

	// Additive upgrade for reserved SOS envelopes stored before Issue #5.
	if err == nil && st.Alerts == nil {
		st.Alerts = []SOSAlert{}
		rows, e := tx.Query("SELECT known,received FROM raw ORDER BY device,sequence")
		if e != nil {
			return st, e
		}
		for rows.Next() {
			var known, received string
			if e = rows.Scan(&known, &received); e != nil {
				rows.Close()
				return st, e
			}
			var m Message
			if e = json.Unmarshal([]byte(known), &m); e != nil {
				rows.Close()
				return st, e
			}
			if m.Type == "sos" && m.SOS != nil {
				st.Alerts = append(st.Alerts, alertFrom(m, received))
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return st, e
		}
	}
	return st, err
}
func loadState(tx *sql.Tx) (State, error) {
	st, err := loadReceiptState(tx)
	if err != nil {
		return st, err
	}
	var b string
	if err = tx.QueryRow("SELECT data FROM projection_state WHERE id=1").Scan(&b); err != nil {
		return st, err
	}
	var projection savedProjection
	if err = json.Unmarshal([]byte(b), &projection); err == nil {
		st.Points, st.Decisions = projection.Points, projection.Decisions
	}
	if err == nil && projection.Generations != nil {
		for device, generation := range projection.Generations {
			rows, e := tx.Query("SELECT data FROM projection_device_chunks WHERE device=? AND generation=? AND ordinal>=0 ORDER BY ordinal", device, generation)
			if e != nil {
				return st, e
			}
			count := 0
			for rows.Next() {
				if e = rows.Scan(&b); e != nil {
					break
				}
				var part savedProjection
				if e = json.Unmarshal([]byte(b), &part); e != nil {
					break
				}
				st.Points = append(st.Points, part.Points...)
				st.Decisions = append(st.Decisions, part.Decisions...)
				count++
			}
			if e == nil {
				e = rows.Err()
			}
			rows.Close()
			if e != nil {
				return st, e
			}
			if count != projection.Chunks[device] {
				return st, fmt.Errorf("projection cache incomplete for %s; raw retained; rebuild required", device)
			}
		}
		sortProjection(&st)
		return st, nil
	}
	if err != nil || !projection.Chunked {
		return st, err
	}
	rows, err := tx.Query("SELECT data FROM projection_chunks ORDER BY ordinal")
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		if err = rows.Scan(&b); err != nil {
			return st, err
		}
		var part savedProjection
		if err = json.Unmarshal([]byte(b), &part); err != nil {
			return st, err
		}
		st.Points = append(st.Points, part.Points...)
		st.Decisions = append(st.Decisions, part.Decisions...)
	}
	err = rows.Err()
	return st, err
}

type savedProjection struct {
	RawVersions map[string]int64   `json:"raw_versions,omitempty"`
	LegacyLarge bool               `json:"-"`
	Chunked     bool               `json:"chunked,omitempty"`
	Generations map[string]string  `json:"generations"`
	Chunks      map[string]int     `json:"chunks,omitempty"`
	Counts      map[string]int     `json:"counts,omitempty"`
	Preview     map[string][]Point `json:"preview,omitempty"`
	Versions    map[string]int64   `json:"versions,omitempty"`
	Points      []Point            `json:"points"`
	Decisions   []Decision         `json:"decisions"`
}

// Bound each SQLite value: a monolithic dense-history JSON projection can exceed
// the embedded runtime's 256 MiB allowance due to SQLite's temporary copies.
// This is the same derived cache, atomically replaced with its receipt metadata.
const projectionChunkRecords = 512

func saveProjection(tx *sql.Tx, st State) error {
	// Full replacement is used for explicit recording/policy operations and legacy
	// migration. Ordinary worker publication replaces only its affected device.
	header := newProjectionHeader()
	groups := map[string]State{}
	for _, p := range st.Points {
		x := groups[p.Device]
		x.Points = append(x.Points, p)
		groups[p.Device] = x
	}
	for _, d := range st.Decisions {
		x := groups[d.Device]
		x.Decisions = append(x.Decisions, d)
		groups[d.Device] = x
	}
	for device, group := range groups {
		prepared, err := prepareDeviceProjection(group)
		if err != nil {
			return err
		}
		if err = insertProjectionChunks(tx, device, prepared); err != nil {
			return err
		}
		header.set(device, prepared)
	}
	if _, err := tx.Exec("DELETE FROM projection_chunks"); err != nil {
		return err
	}
	return writeProjectionHeader(tx, header)
}
func saveReceiptState(tx *sql.Tx, st State) error {
	st.Points = nil
	st.Decisions = nil
	st.RawPoints = nil
	st.Provisional = nil
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	_, err = tx.Exec("UPDATE state SET data=? WHERE id=1", string(b))
	return err
}
func saveState(tx *sql.Tx, st State) error {
	for _, d := range st.Devices {
		d.UsefulPoints = 0
	}
	for _, p := range st.Points {
		if d := st.Devices[p.Device]; d != nil {
			d.UsefulPoints++
		}
	}
	if err := saveProjection(tx, st); err != nil {
		return err
	}
	return saveReceiptState(tx, st)
}
func configEqual(a, b Config) bool {
	if a.Authority == nil || b.Authority == nil || *a.Authority != *b.Authority || a.Version != b.Version {
		return false
	}
	return (a.Override == nil && b.Override == nil) || (a.Override != nil && b.Override != nil && *a.Override == *b.Override)
}
func (s *Store) Ingest(b []byte) (Ack, error) { return s.ingestAt(b, s.Now().UTC()) }

func (s *Store) ingestAt(b []byte, ingress time.Time) (Ack, error) {
	return s.ingestRole(b, ingress, "live")
}
func (s *Store) ingestRole(b []byte, ingress time.Time, role string) (out Ack, resultError error) {
	started := time.Now()
	defer func() { s.recordRuntime("receipt_live", started, resultError != nil, 0) }()
	m, err := Parse(b)
	if err != nil {
		return Ack{}, err
	}
	wait := time.Now()
	s.mu.Lock()
	s.recordRuntime("writer_wait_live", wait, false, 0)
	defer s.mu.Unlock()
	transaction := time.Now()
	defer func() { s.recordRuntime("transaction_live", transaction, resultError != nil, 0) }()
	received := ingress.UTC().Format(wireTime)
	tx, err := s.db.Begin()
	if err != nil {
		return Ack{}, err
	}
	defer tx.Rollback()
	st, err := loadReceiptState(tx)
	if err != nil {
		return Ack{}, err
	}
	if _, err = tx.Exec("INSERT OR IGNORE INTO receipt_roles VALUES(?,?,?)", m.Device, m.ID, role); err != nil {
		return Ack{}, err
	}
	ack, err := s.ingestMessage(tx, &st, m, b, received, role)
	if err != nil && !errors.Is(err, ErrConflict) {
		return Ack{}, err
	}
	if e := saveReceiptState(tx, st); e != nil {
		return Ack{}, e
	}
	if e := s.commitReceipt(tx, "commit_live"); e != nil {
		return Ack{}, e
	}
	s.notifyProjection()
	return ack, err
}
func (s *Store) ingestMessage(tx receiptSQL, st *State, m Message, b []byte, received string, role string) (Ack, error) {
	known, _ := json.Marshal(m)
	var old, first string
	err := tx.QueryRow("SELECT known,received FROM raw WHERE device=? AND message=? UNION ALL SELECT known,received FROM raw WHERE device=? AND sequence=? LIMIT 1", m.Device, m.ID, m.Device, m.Sequence).Scan(&old, &first)
	result := "stored"
	if err == nil {
		if old != string(known) {
			e := receiptEvidence(m, received, first, "conflict", st.Devices[m.Device])
			e.TimingClass, _ = receiptClass(m, received, st.Policy)
			e.ClockTolerance = st.Policy.Clock
			var existing Message
			_ = json.Unmarshal([]byte(old), &existing)
			e.ConflictingMessage = existing.ID
			e.ConflictingSequence = existing.Sequence
			if err = writeEvidence(tx, e); err != nil {
				return Ack{}, err
			}
			return Ack{}, ErrConflict
		}
		result = "duplicate"
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Ack{}, err
	} else {
		first = received
		if m.Observation != nil {
			o := m.Observation
			var start string
			startError := tx.QueryRow(`SELECT json_extract(r.known,'$.observation.session_started_at') FROM observation_identity i JOIN raw r ON r.device=i.device AND r.message=i.message WHERE i.device=? AND i.session=? LIMIT 1`, m.Device, o.Session).Scan(&start)
			if startError == nil && start != o.SessionStart {
				if err = writeObservationConflict(tx, st, m, received, role, "session_start_conflict", ""); err != nil {
					return Ack{}, err
				}
				return Ack{}, ErrConflict
			}
			if startError != nil && !errors.Is(startError, sql.ErrNoRows) {
				return Ack{}, startError
			}
			var existing string
			e := tx.QueryRow("SELECT message FROM observation_identity WHERE device=? AND session=? AND sequence=? UNION ALL SELECT message FROM observation_identity WHERE device=? AND observation=? LIMIT 1", m.Device, o.Session, o.Sequence, m.Device, o.ID).Scan(&existing)
			if e == nil {
				if err = writeObservationConflict(tx, st, m, received, role, "observation_sequence_conflict", existing); err != nil {
					return Ack{}, err
				}
				return Ack{}, ErrConflict
			}
			if !errors.Is(e, sql.ErrNoRows) {
				return Ack{}, e
			}
			if _, err = tx.Exec("INSERT INTO observation_identity VALUES(?,?,?,?,?)", m.Device, o.Session, o.Sequence, o.ID, m.ID); err != nil {
				return Ack{}, err
			}
		}
		if _, err = tx.Exec("INSERT INTO raw VALUES(?,?,?,?,?,?)", m.Device, m.ID, m.Sequence, string(known), b, first); err != nil {
			return Ack{}, err
		}
	}
	evidence := receiptEvidence(m, received, first, result, st.Devices[m.Device])
	evidence.DeliveryRole = role
	if d := st.Devices[m.Device]; d != nil && d.Location != nil && futureCandidate(*d.Location, received, st.Policy) {
		evidence.LiveBefore = "" // The anomalous future candidate was never a qualified current position.
	}
	quality, fresh := receiptQuality(m, received, st.Policy)
	evidence.SourceQuality, evidence.FreshAtReceipt = quality, &fresh
	evidence.TimingClass, _ = receiptClass(m, received, st.Policy)
	evidence.ClockTolerance = st.Policy.Clock
	evidence.UsefulBefore, evidence.DistanceBefore = trackEffect(*st, m.Device)
	d := st.Devices[m.Device]
	if d == nil {
		authority := st.Authority
		palette := []string{"#245fa5", "#8857a5", "#ad5525", "#267b7b", "#925a80", "#617224", "#5449a4", "#3b718a", "#996329", "#9b4660", "#4e6e50", "#76583f"}
		styles := []string{"", "10 4", "3 4", "12 4 3 4"}
		index := len(st.Devices)
		d = &Device{ID: m.Device, Snapshot: m, Desired: Config{Authority: &authority}, Color: palette[index%len(palette)], Dash: styles[(index/len(palette))%len(styles)]}
		st.Devices[m.Device] = d
		if err = presentationParticipants(tx, *st); err != nil {
			return Ack{}, err
		}
	}
	var reported *ReportedSession
	captureAge := instant(received).Sub(instant(m.Captured)).Seconds()
	if o := m.Observation; o != nil && role == "live" && captureAge >= -liveClockTolerance(st.Policy) && captureAge <= 30 && instant(received).Sub(instant(m.Fix.Observed)).Seconds() >= -liveClockTolerance(st.Policy) && instant(received).Sub(instant(m.Fix.Observed)).Seconds() <= 30 {
		reported = &ReportedSession{o.Session, o.SessionStart, m.Captured, m.Sequence}
	}
	if q := m.Progress; q != nil && captureAge >= -liveClockTolerance(st.Policy) && captureAge <= float64(2*m.Config.Effective+5) {
		reported = &ReportedSession{q.Session, q.SessionStart, q.Measured, m.Sequence}
	}
	if reported != nil && (d.Session == nil || reported.Reported > d.Session.Reported || (reported.Reported == d.Session.Reported && reported.Envelope > d.Session.Envelope)) {
		d.Session = reported
	}
	if m.Progress != nil && (d.PhoneQueue == nil || m.Progress.Measured > d.PhoneQueue.Measured) {
		q := *m.Progress
		d.PhoneQueue = &q
	}
	if received > d.Contact {
		d.Contact = received
	}
	previousParty := d.Snapshot.Party
	if !futureCapture(m, received, st.Policy) && (futureCapture(d.Snapshot, received, st.Policy) || less(d.Snapshot, m, false)) {
		d.Snapshot = m
	}
	if d.Snapshot.Party != previousParty && st.Recording != nil && st.Recording.Status != "stopped" {
		if _, err = tx.Exec(`UPDATE presentation_participants SET party=? WHERE recording=? AND device=?`, marshal(d.Snapshot.Party), st.Recording.ID, m.Device); err != nil {
			return Ack{}, err
		}
	}

	if m.Fix != nil && !futureCandidate(m, received, st.Policy) && (d.Location == nil || futureCandidate(*d.Location, received, st.Policy) || lessLive(*d.Location, m)) {
		copy := m
		d.Location = &copy
		d.LocationReceived = first
	}
	refreshLiveDevice(d, st.Policy)
	if result == "stored" && m.Type != "sos" {
		d.NonSOSReports++
	}
	if result == "stored" && m.Type == "sos" {
		st.Alerts = append(st.Alerts, alertFrom(m, first))
	}
	if result == "stored" && m.Type == "location" {
		d.DurableObservations++
		if d.Reconstruction != nil {
			d.Reconstruction.Received = int(d.DurableObservations)
			d.Reconstruction.Projection = "pending"
			d.Reconstruction.Route = "projection_pending"
		}
		if _, err = tx.Exec(`INSERT INTO projection_work(device,earliest) VALUES(?,?) ON CONFLICT(device) DO UPDATE SET earliest=MIN(earliest,excluded.earliest),generation=generation+1`, m.Device, m.Fix.Observed); err != nil {
			return Ack{}, err
		}
		st.RawVersion++
		st.ProjectionPending = true
	}
	st.ReceiptVersion++
	evidence.ProjectionPending = st.ProjectionPending
	evidence.ProjectionRawVersion = st.RawVersion
	evidence.LiveAfter = liveObserved(d)
	evidence.UsefulAfter, evidence.DistanceAfter = trackEffect(*st, m.Device)
	offered := d.Desired
	evidence.Offered = &offered
	if err = writeEvidence(tx, evidence); err != nil {
		return Ack{}, err
	}
	return Ack{1, m.Device, m.ID, m.Sequence, result, first, d.Desired}, nil
}

func (s *Store) change(kind, device string, fn func(*State, time.Time, *sql.Tx) error) error {
	now := s.Now().UTC() // Capture the operator boundary before waiting for existing work.
	if kind == "policy_changed" || strings.HasPrefix(kind, "recording_") {
		s.projectionMu.Lock()
		if e := s.processProjectionLocked(); e != nil {
			s.recordProjectionFailure(e)
		}
		s.projectionMu.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	header, err := readProjectionHeader(tx)
	if err != nil {
		return err
	}
	size := 0
	for _, count := range header.Chunks {
		size += count
	}
	bounded := size > 40 || header.Chunked || header.LegacyLarge
	var st State
	if bounded {
		st, err = loadReceiptState(tx)
	} else {
		st, err = loadState(tx)
	}
	if err != nil {
		return err
	}
	before := recordingEvidence(st)
	if err = fn(&st, now, tx); err != nil {
		return err
	}
	if kind == "policy_changed" || strings.HasPrefix(kind, "recording_") {
		st.ProjectionVersion++
		st.ProjectionPending = len(st.Devices) > 0
		for id := range st.Devices {
			if _, err = tx.Exec(`INSERT INTO projection_work(device,earliest) VALUES(?, '') ON CONFLICT(device) DO UPDATE SET earliest='',generation=generation+1`, id); err != nil {
				return err
			}
		}
	}
	st.ReceiptVersion++
	e := Evidence{At: now.Format(wireTime), Kind: kind, Device: device, Before: before, After: recordingEvidence(st)}
	if kind == "override_requested" {
		desired := st.Devices[device].Desired
		e.Offered = &desired
		e.Before = nil
		e.After = nil
	}
	if err = writeEvidence(tx, e); err != nil {
		return err
	}
	if bounded {
		if st.Recording == nil {
			if err = writeProjectionHeader(tx, newProjectionHeader()); err != nil {
				return err
			}
		}
		err = saveReceiptState(tx, st)
	} else {
		err = saveState(tx, st)
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err == nil {
		s.notifyProjection()
	}
	return err
}
func (s *Store) AcknowledgeSOS(device, event string) error {
	if !uuid.MatchString(device) || !uuid.MatchString(event) {
		return fmt.Errorf("device and event UUID required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	st, err := loadReceiptState(tx)
	if err != nil {
		return err
	}
	for i := range st.Alerts {
		a := &st.Alerts[i]
		if a.Device != device || a.Event != event {
			continue
		}
		if a.Acknowledged != nil {
			return nil
		}
		now := s.Now()
		at := now.UTC().Format(wireTime)
		a.Acknowledged = &at
		st.ReceiptVersion++
		if err = writeEvidence(tx, Evidence{At: at, Kind: "sos_operator_acknowledged", Device: a.Device,
			SOSRef: sosRef(a.Event), SOSAcknowledged: &at, FirstReceived: a.Received}); err != nil {
			return err
		}
		// #87: the phone notice is queued in this same transaction, or the reason
		// it cannot be sent is recorded. It never makes the acknowledgement fail.
		// s.mu is already held: never call controlLocal from here.
		if err = s.queueSOSAcknowledgement(tx, st.Authority, a, now); err != nil {
			return err
		}
		if err = saveReceiptState(tx, st); err != nil {
			return err
		}
		return tx.Commit()
	}
	return fmt.Errorf("unknown SOS device/event pair")
}

func (s *Store) Action(action string) error { return s.ActionMode(action, "from_now") }
func (s *Store) ActionMode(action, mode string) error {
	return s.actionModeOwned(action, mode, "", "", "", nil)
}
func (s *Store) actionModeOwned(action, mode, token, epoch, operatorAt string, boundary *presentationRequest) error {
	return s.change("recording_"+action, "", func(st *State, now time.Time, tx *sql.Tx) error {
		if token != "" {
			l, e := getLease(tx)
			if e != nil {
				return e
			}
			// The operator boundary precedes projection/lock waits. A heartbeat
			// committed during that wait must not fence the same authorized owner.
			if !owner(l, presentationRequest{Token: token, Epoch: epoch}, s.Now().UTC()) {
				return fmt.Errorf("browser owner fenced")
			}
		}
		receivedAt := now
		if operatorAt != "" {
			pressed, e := time.Parse(time.RFC3339Nano, operatorAt)
			if e != nil || pressed.After(now.Add(5*time.Second)) || now.Sub(pressed) > 30*time.Second {
				return fmt.Errorf("operator clock outside accepted uncertainty bounds")
			}
			now = pressed.UTC()
		}
		r := st.Recording
		open := func(reason string) {
			r.Active = true
			r.Status = "active"
			w := Window{ID: id(), Start: now, Policy: st.Policy, Reason: reason}
			w.AllHistory = r.Mode == "from_beginning" && reason == "start"
			r.Windows = append(r.Windows, w)
		}
		switch action {
		case "start":
			if r != nil {
				if r.Active {
					return nil
				}
				return ErrAction
			}
			if mode == "session_beginning" {
				mode = "from_beginning"
			} // Compatible local API alias.
			if mode != "from_now" && mode != "from_beginning" {
				return fmt.Errorf("unknown recording mode")
			}
			r = &Recording{ID: id(), Mode: mode, Status: "active", Started: now}
			st.Recording = r
			open("start")
		case "pause", "stop":
			if r == nil || (action == "pause" && r.Status == "stopped") {
				return ErrAction
			}
			if r.Active {
				r.Windows[len(r.Windows)-1].Stop = &now
				r.Active = false
			}
			if action == "stop" {
				r.Status = "stopped"
				if r.Stopped == nil {
					r.Stopped = &now
				}
			} else if r.Status != "stopped" {
				r.Status = "paused"
			}
		case "resume":
			if r == nil || r.Status == "stopped" {
				return ErrAction
			}
			if !r.Active {
				open("resume")
			}
		case "clear", "discard":
			if r != nil {
				b, _ := json.Marshal(r)
				if _, err := tx.Exec("INSERT INTO retired VALUES(?,?)", r.ID, string(b)); err != nil {
					return err
				}
				// Release the unsaved recording's enhanced revision pins (#96);
				// frozen snapshots hold their own saved-kind copies.
				if _, err := tx.Exec(`DELETE FROM offline_map_pins WHERE kind=?`, "rec:"+r.ID); err != nil {
					return err
				}
			}
			st.Recording = nil
			st.Points = []Point{}
			st.Decisions = []Decision{}
			for _, d := range st.Devices {
				d.Total = 0
			}
		default:
			return ErrAction
		}
		if r != nil {
			copy := *st
			copy.Recording = r
			if action == "stop" {
				rr := *r
				rr.Status = "active"
				copy.Recording = &rr
			}
			if e := presentationParticipants(tx, copy); e != nil {
				return e
			}
		}
		if e := presentationAction(tx, r, action, now, receivedAt); e != nil {
			return e
		}
		if token != "" && (action == "start" || action == "resume") {
			return presentationBoundary(tx, r, boundary, token, epoch, now, s.Now().UTC())
		}
		return nil
	})
}
func (s *Store) SetPolicy(p Policy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return s.change("policy_changed", "", func(st *State, now time.Time, _ *sql.Tx) error {
		p.Revision = st.Policy.Revision + 1
		st.Policy = p
		// An explicit quality edit reprojects the whole current recording, including
		// stopped/resumed and legacy policy windows. Lifecycle boundaries remain.
		if r := st.Recording; r != nil {
			windows := []Window{}
			for _, w := range r.Windows {
				w.Policy = p
				// Old policy-only boundaries are not recording lifecycle breaks.
				if w.Reason == "policy_change" && len(windows) > 0 && windows[len(windows)-1].Stop != nil && windows[len(windows)-1].Stop.Equal(w.Start) {
					windows[len(windows)-1].Stop = w.Stop
				} else {
					windows = append(windows, w)
				}
			}
			r.Windows = windows
		}
		return nil
	})
}
func (s *Store) SetOverride(device string, v *int) error {
	if v != nil && (*v < 5 || *v > 86400 || *v%5 != 0) {
		return fmt.Errorf("interval must be 5..86400 in multiples of 5")
	}
	return s.change("override_requested", device, func(st *State, _ time.Time, tx *sql.Tx) error {
		var enrolled int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM control_enrollment WHERE device=?`, device).Scan(&enrolled); err != nil {
			return err
		}
		if enrolled > 0 {
			return errors.New("use authenticated Phone controls for this enrolled phone")
		}
		d := st.Devices[device]
		if d == nil {
			return fmt.Errorf("unknown device")
		}
		if d.Desired.Version >= maxInteger {
			return fmt.Errorf("config version exhausted")
		}
		d.Desired.Version++
		d.Desired.Override = v
		return nil
	})
}
func (s *Store) Snapshot(dot int) (State, error) { return s.snapshot(dot, true, true) }
func (s *Store) snapshot(dot int, fullEvidence, diagnosticRaw bool) (State, error) {
	s.viewMu.Lock()
	defer s.viewMu.Unlock()
	s.mu.Lock()
	now := s.Now()
	db := s.viewDB
	if db == nil {
		// Private :memory: databases cannot share a second connection.
		db = s.db
		defer s.mu.Unlock()
	} else {
		s.mu.Unlock()
	}
	tx, err := db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	st, err := loadState(tx)
	if err != nil {
		return st, err
	}
	refreshContactState(&st, now)
	raw, err := s.viewCandidates(tx, st.Policy)
	if err != nil {
		return st, err
	}
	if err := populateHistoryFromRaw(tx, &st, now, raw); err != nil {
		return st, err
	}
	if err := populateViewsFromRaw(tx, &st, raw, diagnosticRaw); err != nil {
		return st, err
	}
	// Use the same origin for qualified, unfiltered, provisional and live layers.
	st.Points = Present(st.Points, dot)
	var origin *Fix
	var firstPoint *Point
	all := append(append(append([]Point{}, st.Points...), st.RawPoints...), st.Provisional...)
	for i := range all {
		if firstPoint == nil || originLess(all[i], *firstPoint) {
			firstPoint = &all[i]
		}
	}
	if firstPoint != nil {
		origin = &firstPoint.Fix
	}
	ids := []string{}
	for id := range st.Devices {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		d := st.Devices[id]
		if origin == nil && d.CurrentPosition {
			origin = d.Location.Fix
		}
	}
	for _, d := range st.Devices {
		if origin != nil && d.CurrentPosition {
			x, y := Project(*d.Location.Fix, *origin)
			d.LiveX, d.LiveY = &x, &y
		}
	}
	if origin != nil {
		for i := range st.Points {
			st.Points[i].X, st.Points[i].Y = Project(st.Points[i].Fix, *origin)
		}
	}
	if origin != nil {
		for i := range st.RawPoints {
			st.RawPoints[i].X, st.RawPoints[i].Y = Project(st.RawPoints[i].Fix, *origin)
		}
		for i := range st.Provisional {
			st.Provisional[i].X, st.Provisional[i].Y = Project(st.Provisional[i].Fix, *origin)
		}
	}
	if fullEvidence {
		report, err := s.fieldReportAt(tx, now)
		if err != nil {
			return st, err
		}
		for id, d := range st.Devices {
			d.Evidence = report.Devices[id]
		}
	} else {
		if err = s.populateDashboardEvidence(tx, &st, now); err != nil {
			return st, err
		}
	}

	return st, nil
}
func refreshContactState(state *State, now time.Time) {
	st := *state
	refreshLive(&st)
	for _, d := range st.Devices {
		d.Converged = configEqual(d.Desired, d.Snapshot.Config.Config)
		cadence := float64(d.Snapshot.Config.Effective)
		age := now.Sub(instant(d.Contact)).Seconds()
		d.ContactCondition = "healthy"
		if age > 2*cadence+5 {
			d.ContactCondition = "delayed"
		}
		if age > 4*cadence+10 {
			d.ContactCondition = "contact_lost"
		}
		d.GNSSCondition = d.Snapshot.Health.GNSS
		if d.Location != nil {
			locationAge := mathMax(float64(d.Location.Fix.Age)/1000, now.Sub(instant(d.Location.Fix.Observed)).Seconds())
			d.LocationAge = &locationAge
			if d.Snapshot.Health.GNSS == "fix" {
				d.GNSSCondition = d.LocationReason
				if locationAge > liveAgeLimit(st.Policy) {
					d.GNSSCondition = "stale"
				}
				if instant(d.Location.Captured).After(now.Add(time.Duration(liveClockTolerance(st.Policy)*float64(time.Second)))) || instant(d.Location.Fix.Observed).After(now.Add(time.Duration(liveClockTolerance(st.Policy)*float64(time.Second)))) {
					d.GNSSCondition = "clock_anomaly"
				}
			}
		}
		d.CurrentPosition = d.Location != nil && d.GNSSCondition == "valid" && d.LocationAge != nil && *d.LocationAge <= liveAgeLimit(st.Policy)
	}
}
func mathMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func liveAgeLimit(p Policy) float64 {
	if p.on("maximum_fix_age_s") && p.Age < 30 {
		return p.Age
	}
	return 30 // Historical policy cannot manufacture current GNSS freshness.
}

func liveClockTolerance(p Policy) float64 {
	if p.on("clock_tolerance_s") && p.Clock < 5 {
		return p.Clock
	}
	return 5 // A historical switch cannot make future measurements current.
}

// Live source integrity is independent of historical movement/segment decisions.
func refreshLive(st *State) {
	for _, d := range st.Devices {
		refreshLiveDevice(d, st.Policy)
	}
}
func refreshLiveDevice(d *Device, policy Policy) {
	d.CurrentPosition = false
	d.LiveX, d.LiveY = nil, nil
	if d.Location == nil {
		return
	}
	d.LocationReason = Quality(*d.Location, policy)
	if policy.on("clock_tolerance_s") && d.LocationReceived != "" && instant(d.Location.Captured).After(instant(d.LocationReceived).Add(time.Duration(policy.Clock*float64(time.Second)))) {
		d.LocationReason = "future_capture"
	}
}

func writeObservationConflict(tx receiptSQL, st *State, m Message, received, role, code, existing string) error {
	e := receiptEvidence(m, received, "", "conflict", st.Devices[m.Device])
	e.DeliveryRole = role
	e.FailureCode = code
	e.ConflictingMessage = existing
	return writeEvidence(tx, e)
}

// Retain clock-anomalous raw data without allowing its timestamp to pin the
// operational snapshot/marker ahead of later genuinely current observations.
func futureCapture(m Message, received string, p Policy) bool {
	return instant(m.Captured).Sub(instant(received)).Seconds() > liveClockTolerance(p)
}
func futureCandidate(m Message, received string, p Policy) bool {
	return futureCapture(m, received, p) || (m.Fix != nil && instant(m.Fix.Observed).Sub(instant(received)).Seconds() > liveClockTolerance(p))
}
