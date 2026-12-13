package core

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/suraj-singh12/gnss-android-tracking/command/internal/pairing"
)

const (
	pairCodeTTL      = 2 * time.Minute
	pairHandshakeTTL = 15 * time.Second
	pairGrantTTL     = 10 * time.Minute
	pairCodeAttempts = 5
	pairOperatorMin  = 32
	pairRemoteMin    = 80
	pairPeerMin      = 30
	pairPendingMax   = 8
	pairMessageMax   = 4096
)

var errPairRate = errors.New("too many pairing attempts; wait a minute")
var errPairUnavailable = errors.New("pairing is unavailable, expired, or already used")

type pairRuntime struct {
	mu       sync.Mutex
	requests atomic.Int32
	offer    *pairOffer
}

type pairOffer struct {
	ID, Authority, Code string
	Expires             time.Time
	PAKE                *pairing.Offer
	Attempts            int
	Challenges          map[string]pairChallenge
	Claim               *pairClaim
}

type pairChallenge struct {
	Challenge *pairing.Challenge
	Expires   time.Time
}

type pairClaim struct {
	ID, Device, Phone string
	Key               []byte
	Generation        string
}

type pairGrant struct {
	Authority  string `json:"authority"`
	Session    string `json:"session"`
	Device     string `json:"device"`
	Generation string `json:"generation"`
	Key        string `json:"key"`
	Command    string `json:"command"`
}

type pairWire struct {
	Session    string `json:"session"`
	Attempt    string `json:"attempt"`
	Device     string `json:"device"`
	Generation string `json:"generation"`
	Data       []byte `json:"data"`
	Proof      []byte `json:"proof"`
}

func (s *Store) initPairing() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS pair_rate(scope TEXT PRIMARY KEY, minute INTEGER NOT NULL, used INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS pair_pending(attempt TEXT PRIMARY KEY, session TEXT NOT NULL, authority TEXT NOT NULL, device TEXT NOT NULL UNIQUE, generation TEXT NOT NULL, prior TEXT NOT NULL, secret TEXT NOT NULL, expires INTEGER NOT NULL, packet BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS pair_committed(device TEXT PRIMARY KEY, session TEXT NOT NULL, generation TEXT NOT NULL);
DELETE FROM pair_pending WHERE expires <= unixepoch() * 1000;
`)
	return err
}

// Fixed-minute budgets are committed before PAKE work. A clock rollback fails
// closed for a retained bucket, and the global cap bounds the peer rows.
func (s *Store) admitPair(peer string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	minute := now.Unix() / 60
	if _, err := tx.Exec(`DELETE FROM pair_rate WHERE minute<?`, minute); err != nil {
		return err
	}
	increment := func(scope string, limit int) error {
		result, err := tx.Exec(`INSERT INTO pair_rate(scope,minute,used) VALUES(?,?,1)
ON CONFLICT(scope) DO UPDATE SET used=used+1 WHERE minute=excluded.minute AND used<?`, scope, minute, limit)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return errPairRate
		}
		return err
	}
	if peer == "" {
		err = increment("operator", pairOperatorMin)
	} else if err = increment("remote", pairRemoteMin); err == nil {
		err = increment("peer:"+peer, pairPeerMin)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func pairRead(w http.ResponseWriter, r *http.Request, out any) bool {
	if r.Method != http.MethodPost || strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" || r.ContentLength > pairMessageMax {
		failure(w, 400, "pair_request", errors.New("use a bounded pairing JSON request"))
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, pairMessageMax))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil || d.Decode(new(any)) != io.EOF {
		failure(w, 400, "pair_request", errors.New("invalid pairing request"))
		return false
	}
	return true
}

func pairFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errPairRate):
		w.Header().Set("Retry-After", "60")
		failure(w, 429, "pair_limited", errPairRate)
	case errors.Is(err, pairing.ErrAuthentication):
		failure(w, 403, "pair_authentication", pairing.ErrAuthentication)
	case errors.Is(err, errPairUnavailable):
		failure(w, 409, "pair_unavailable", errPairUnavailable)
	default:
		failure(w, 503, "pair_unavailable", errors.New("Command could not complete pairing"))
	}
}

func (p *pairOffer) clear() {
	for _, h := range p.Challenges {
		h.Challenge.Clear()
	}
	if p.Claim != nil {
		clear(p.Claim.Key)
	}
	p.Code, p.PAKE, p.Challenges, p.Claim = "", nil, nil, nil
}

func (p *pairRuntime) current(now time.Time) *pairOffer {
	o := p.offer
	if o == nil {
		return nil
	}
	if !now.Before(o.Expires) {
		o.clear()
		p.offer = nil
		return nil
	}
	for id, h := range o.Challenges {
		if !now.Before(h.Expires) {
			h.Challenge.Clear()
			delete(o.Challenges, id)
		}
	}
	return o
}

func (s *Store) newPairOffer(now time.Time) (*pairOffer, error) {
	if err := s.admitPair("", now); err != nil {
		return nil, err
	}
	s.mu.Lock()
	var st State
	tx, err := s.db.Begin()
	if err == nil {
		st, err = loadReceiptState(tx)
		tx.Rollback()
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	o := &pairOffer{
		ID: id(), Authority: st.Authority, Code: pairing.Code(), Expires: now.Add(pairCodeTTL),
		Challenges: make(map[string]pairChallenge),
	}
	o.PAKE, err = pairing.Register(o.Authority, o.ID, o.Code)
	if err != nil {
		return nil, err
	}
	return o, nil
}

func cleanPairLabel(value string) string {
	label := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return -1
		}
		return r
	}, value))
	return strings.TrimSpace(string(label[:min(80, len(label))]))
}

// Called only under the existing loopback and origin checks in controlLocal.
func (s *Store) pairingLocal(w http.ResponseWriter, r *http.Request) {
	p := &s.pairing
	p.mu.Lock()
	defer p.mu.Unlock()
	now := s.Now()
	o := p.current(now)
	if r.Method == http.MethodGet && r.URL.Path == "/local/control/pair" {
		view := map[string]any{"stage": "idle"}
		if o != nil {
			view["session"], view["expires"] = o.ID, o.Expires.UnixMilli()
			switch {
			case o.Claim == nil:
				view["stage"], view["code"] = "code", o.Code
			case o.Claim.Generation == "":
				view["stage"], view["phone"] = "review", o.Claim.Phone
			default:
				view["stage"], view["phone"] = "approved", o.Claim.Phone
				var gen string
				if s.db.QueryRow(`SELECT generation FROM pair_committed WHERE device=? AND session=?`, o.Claim.Device, o.ID).Scan(&gen) == nil && gen == o.Claim.Generation {
					view["stage"] = "done"
					o.clear()
					p.offer = nil
				}
			}
		}
		respond(w, 200, view)
		return
	}
	var request struct {
		Session string `json:"session"`
	}
	if !pairRead(w, r, &request) {
		return
	}
	var err error
	switch r.URL.Path {
	case "/local/control/pair/start":
		if o != nil {
			err = errPairUnavailable
		} else {
			p.offer, err = s.newPairOffer(now)
		}
	case "/local/control/pair/approve":
		if o == nil || o.ID != request.Session || o.Claim == nil || o.Claim.Generation != "" {
			err = errPairUnavailable
		} else {
			err = s.approvePairOffer(o, now)
		}
	case "/local/control/pair/cancel":
		if o == nil || o.ID != request.Session {
			err = errPairUnavailable
			break
		}
		if o.Claim != nil && o.Claim.Generation != "" {
			var deleted sql.Result
			deleted, err = s.db.Exec(`DELETE FROM pair_pending WHERE session=?`, o.ID)
			if err == nil {
				var count int64
				count, err = deleted.RowsAffected()
				if err == nil && count == 0 {
					err = errPairUnavailable
				}
			}
		}
		if err == nil {
			o.clear()
			p.offer = nil
		}
	default:
		err = errPairUnavailable
	}
	if err != nil {
		pairFailure(w, err)
		return
	}
	respond(w, 200, map[string]bool{"ok": true})
}

func (s *Store) approvePairOffer(o *pairOffer, now time.Time) error {
	host, _ := os.Hostname()
	command := cleanPairLabel(host)
	if command == "" {
		command = "Command"
	}
	c := o.Claim
	g := pairGrant{o.Authority, o.ID, c.Device, id(), randomControlKey(), command}
	packet, err := pairing.Seal(c.Key, g.Authority, g.Session, "", "", pairing.Grant, mustJSON(g))
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM pair_pending WHERE expires<=?`, now.UnixMilli()); err != nil {
		return err
	}
	var pending int
	if err := tx.QueryRow(`SELECT count(*) FROM pair_pending WHERE device<>?`, g.Device).Scan(&pending); err != nil {
		return err
	}
	if pending >= pairPendingMax {
		return errPairUnavailable
	}
	prior, err := pairPrevious(tx, g.Device)
	if err != nil {
		return err
	}
	expires := now.Add(pairGrantTTL)
	_, err = tx.Exec(`INSERT INTO pair_pending(attempt,session,authority,device,generation,prior,secret,expires,packet) VALUES(?,?,?,?,?,?,?,?,?)
ON CONFLICT(device) DO UPDATE SET attempt=excluded.attempt,session=excluded.session,authority=excluded.authority,generation=excluded.generation,
prior=excluded.prior,secret=excluded.secret,expires=excluded.expires,packet=excluded.packet`, c.ID, g.Session, g.Authority, g.Device, g.Generation, prior, g.Key, expires.UnixMilli(), packet)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	c.Generation = g.Generation
	clear(c.Key)
	o.Expires = expires
	return nil
}

func pairPrevious(tx *sql.Tx, device string) (string, error) {
	var generation string
	var enabled int
	err := tx.QueryRow(`SELECT enrollment,enabled FROM control_enrollment WHERE device=?`, device).Scan(&generation, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if enabled == 0 {
		generation += "/disabled"
	}
	return generation, err
}

func (s *Store) pairingLAN(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/api/v1/pair" && !strings.HasPrefix(r.URL.Path, "/api/v1/pair/") {
		return false
	}
	w.Header().Set("Cache-Control", "no-store")
	if n := s.pairing.requests.Add(1); n > 8 {
		s.pairing.requests.Add(-1)
		pairFailure(w, errPairRate)
		return true
	}
	defer s.pairing.requests.Add(-1)
	if r.URL.Path == "/api/v1/pair/grant" && r.Method == http.MethodGet {
		reportAttempt := r.URL.Query().Get("attempt")
		if !uuid.MatchString(reportAttempt) {
			pairFailure(w, errPairUnavailable)
			return true
		}
		p := &s.pairing
		p.mu.Lock()
		defer p.mu.Unlock()
		now := s.Now()
		var packet []byte
		if err := s.db.QueryRow(`SELECT packet FROM pair_pending WHERE attempt=? AND expires>?`, reportAttempt, now.UnixMilli()).Scan(&packet); err == nil {
			respond(w, 200, pairWire{Data: packet})
		} else if errors.Is(err, sql.ErrNoRows) {
			if o := p.current(now); o != nil && o.Claim != nil && o.Claim.ID == reportAttempt && o.Claim.Generation == "" {
				respond(w, 202, map[string]string{"status": "waiting"})
			} else {
				pairFailure(w, errPairUnavailable)
			}
		} else {
			pairFailure(w, err)
		}
		return true
	}
	if r.URL.Path == "/api/v1/pair/commit" {
		var request pairWire
		if pairRead(w, r, &request) {
			if result, err := s.commitPair(request); err != nil {
				pairFailure(w, err)
			} else {
				respond(w, 200, pairWire{Data: result})
			}
		}
		return true
	}
	if r.URL.Path != "/api/v1/pair" && r.URL.Path != "/api/v1/pair/hello" && r.URL.Path != "/api/v1/pair/claim" {
		return false
	}
	var request pairWire
	if (r.URL.Path != "/api/v1/pair" || r.Method != http.MethodGet) && !pairRead(w, r, &request) {
		return true
	}
	p := &s.pairing
	p.mu.Lock()
	defer p.mu.Unlock()
	now := s.Now()
	o := p.current(now)
	if o == nil || o.Claim != nil {
		pairFailure(w, errPairUnavailable)
		return true
	}
	switch r.URL.Path {
	case "/api/v1/pair":
		if r.Method == http.MethodGet {
			respond(w, 200, map[string]string{"authority": o.Authority, "session": o.ID})
			return true
		}
	case "/api/v1/pair/hello":
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(peer)
		if err != nil || ip == nil || request.Session != o.ID || len(request.Data) != 96 || o.Attempts >= pairCodeAttempts {
			break
		}
		if err := s.admitPair(ip.String(), now); err != nil {
			pairFailure(w, err)
			return true
		}
		o.Attempts++
		challenge, response, err := o.PAKE.Start(request.Data)
		if err != nil {
			pairFailure(w, err)
			return true
		}
		token := id()
		o.Challenges[token] = pairChallenge{challenge, now.Add(pairHandshakeTTL)}
		respond(w, 200, pairWire{Session: o.ID, Attempt: token, Data: response})
		return true
	case "/api/v1/pair/claim":
		ch, ok := o.Challenges[request.Attempt]
		if !ok || request.Session != o.ID {
			break
		}
		delete(o.Challenges, request.Attempt)
		key, err := ch.Challenge.Finish(request.Data)
		if err != nil {
			pairFailure(w, err)
			return true
		}
		raw, err := pairing.Open(key, o.Authority, o.ID, "", "", pairing.Claim, request.Proof)
		var claim struct {
			Device string `json:"device"`
			Phone  string `json:"phone"`
		}
		if err != nil || json.Unmarshal(raw, &claim) != nil || !uuid.MatchString(claim.Device) {
			clear(key)
			pairFailure(w, pairing.ErrAuthentication)
			return true
		}
		phone := cleanPairLabel(claim.Phone)
		if phone == "" {
			phone = "Phone"
		}
		for _, h := range o.Challenges {
			h.Challenge.Clear()
		}
		o.Code, o.PAKE, o.Challenges = "", nil, nil
		o.Claim = &pairClaim{ID: request.Attempt, Device: claim.Device, Phone: phone, Key: key}
		respond(w, 202, map[string]string{"status": "review"})
		return true
	}
	pairFailure(w, errPairUnavailable)
	return true
}

func (s *Store) commitPair(request pairWire) ([]byte, error) {
	if !uuid.MatchString(request.Session) || !uuid.MatchString(request.Device) || !uuid.MatchString(request.Generation) {
		return nil, pairing.ErrAuthentication
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	st, err := loadReceiptState(tx)
	if err != nil {
		return nil, err
	}
	var secret, prior string
	err = tx.QueryRow(`SELECT e.secret FROM control_enrollment e JOIN pair_committed p ON e.device=p.device AND e.enrollment=p.generation
WHERE p.device=? AND p.session=? AND p.generation=? AND e.enabled=1`, request.Device, request.Session, request.Generation).Scan(&secret)
	already := err == nil
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRow(`SELECT secret,prior FROM pair_pending WHERE device=? AND session=? AND generation=? AND authority=? AND expires>?`,
			request.Device, request.Session, request.Generation, st.Authority, s.Now().UnixMilli()).Scan(&secret, &prior)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errPairUnavailable
	}
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(secret)
	if err != nil {
		return nil, pairing.ErrAuthentication
	}
	defer clear(key)
	proof, err := pairing.Open(key, st.Authority, request.Session, request.Device, request.Generation, pairing.Commit, request.Proof)
	if err != nil || !bytes.Equal(proof, []byte("authorize")) {
		return nil, pairing.ErrAuthentication
	}
	if !already {
		current, err := pairPrevious(tx, request.Device)
		if err != nil {
			return nil, err
		}
		if current != prior {
			return nil, errPairUnavailable
		}
		if err := s.installControlEnrollment(tx, &st, request.Device, request.Generation, secret); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`INSERT INTO pair_committed(device,session,generation) VALUES(?,?,?) ON CONFLICT(device) DO UPDATE SET session=excluded.session,generation=excluded.generation`, request.Device, request.Session, request.Generation); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM pair_pending WHERE device=?`, request.Device); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return pairing.Seal(key, st.Authority, request.Session, request.Device, request.Generation, pairing.Receipt, []byte("committed"))
}
