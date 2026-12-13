package core

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/suraj-singh12/gnss-android-tracking/command/internal/pairing"
)

func pairTestHTTP(handler http.Handler, method, path string, body any, peer string) *httptest.ResponseRecorder {
	var data []byte
	if body != nil {
		data = mustJSON(body)
	}
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(data))
	r.RemoteAddr = peer
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func pairTestDecode(t *testing.T, w *httptest.ResponseRecorder, code int, value any) {
	t.Helper()
	if w.Code != code {
		t.Fatalf("pairing endpoint status %d, want %d: %s", w.Code, code, w.Body.String())
	}
	if value != nil {
		if err := json.Unmarshal(w.Body.Bytes(), value); err != nil {
			t.Fatal(err)
		}
	}
}

type pairTestPhone struct {
	seed                           struct{ Code, Session string }
	authority, peer, token, device string
	key                            []byte
}

func newTestPairOffer(t *testing.T, s *Store, device string) *pairTestPhone {
	t.Helper()
	const localhost = "127.0.0.1:45000"
	const peer = "192.0.2.1:45000"
	local, lan := s.LocalHandler(nil), s.IngestHandler()
	phone := &pairTestPhone{peer: peer, device: device}
	pairTestDecode(t, pairTestHTTP(local, "POST", "/local/control/pair/start", map[string]string{}, localhost), 200, nil)
	pairTestDecode(t, pairTestHTTP(local, "GET", "/local/control/pair", nil, localhost), 200, &phone.seed)
	var discover map[string]string
	pairTestDecode(t, pairTestHTTP(lan, "GET", "/api/v1/pair", nil, peer), 200, &discover)
	if strings.Contains(string(mustJSON(discover)), phone.seed.Code) || len(phone.seed.Code) != 8 {
		t.Fatal("LAN exposed a code, or code length changed")
	}
	phone.authority = discover["authority"]
	if discover["session"] != phone.seed.Session {
		t.Fatal("discovery returned a different session")
	}
	return phone
}

func prepareTestPairClaim(t *testing.T, s *Store, phone *pairTestPhone) pairWire {
	t.Helper()
	lan := s.IngestHandler()
	client, ke1, err := pairing.Start(phone.authority, phone.seed.Session, strings.ToLower(phone.seed.Code))
	if err != nil {
		t.Fatal(err)
	}
	var hello pairWire
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/hello", pairWire{Session: phone.seed.Session, Data: ke1}, phone.peer), 200, &hello)
	ke3, key, err := client.Finish(hello.Data)
	if err != nil {
		t.Fatal(err)
	}
	phone.token, phone.key = hello.Attempt, key
	t.Cleanup(func() { clear(key) })
	proof, err := pairing.Seal(key, phone.authority, phone.seed.Session, "", "", pairing.Claim, mustJSON(map[string]string{"device": phone.device, "phone": "Ridge team"}))
	if err != nil {
		t.Fatal(err)
	}
	return pairWire{Session: phone.seed.Session, Attempt: hello.Attempt, Data: ke3, Proof: proof}
}

func startTestPair(t *testing.T, s *Store, device string) *pairTestPhone {
	t.Helper()
	phone := newTestPairOffer(t, s, device)
	claim := prepareTestPairClaim(t, s, phone)
	lan := s.IngestHandler()
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/claim", claim, phone.peer), 202, nil)
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/claim", claim, phone.peer), 409, nil)
	pairTestDecode(t, pairTestHTTP(lan, "GET", "/api/v1/pair/grant?attempt="+phone.token, nil, phone.peer), 202, nil)
	return phone
}

func (p *pairTestPhone) approve(t *testing.T, s *Store) pairGrant {
	t.Helper()
	pairTestDecode(t, pairTestHTTP(s.LocalHandler(nil), "POST", "/local/control/pair/approve", map[string]string{"session": p.seed.Session}, "127.0.0.1:45000"), 200, nil)
	return p.grant(t, s)
}

func (p *pairTestPhone) grant(t *testing.T, s *Store) pairGrant {
	t.Helper()
	var packet pairWire
	pairTestDecode(t, pairTestHTTP(s.IngestHandler(), "GET", "/api/v1/pair/grant?attempt="+p.token, nil, p.peer), 200, &packet)
	cleartext, err := pairing.Open(p.key, p.authority, p.seed.Session, "", "", pairing.Grant, packet.Data)
	if err != nil {
		t.Fatal(err)
	}
	var grant pairGrant
	if json.Unmarshal(cleartext, &grant) != nil || grant.Device != p.device || grant.Authority != p.authority || grant.Session != p.seed.Session {
		t.Fatal("grant identity binding failed")
	}
	return grant
}

func pairTestCommit(t *testing.T, s *Store, g pairGrant, code int) {
	t.Helper()
	key, err := hex.DecodeString(g.Key)
	if err != nil {
		t.Fatal(err)
	}
	proof, err := pairing.Seal(key, g.Authority, g.Session, g.Device, g.Generation, pairing.Commit, []byte("authorize"))
	if err != nil {
		t.Fatal(err)
	}
	var result pairWire
	pairTestDecode(t, pairTestHTTP(s.IngestHandler(), "POST", "/api/v1/pair/commit",
		pairWire{Session: g.Session, Device: g.Device, Generation: g.Generation, Proof: proof}, "192.0.2.1:45000"), code, &result)
	if code == 200 {
		ok, err := pairing.Open(key, g.Authority, g.Session, g.Device, g.Generation, pairing.Receipt, result.Data)
		if err != nil || string(ok) != "committed" {
			t.Fatal("unverified result")
		}
	}
}

func TestPairingFleetAtOneAddress(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "fleet.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now().Truncate(time.Minute)
	s.Now = func() time.Time { return now }
	start := time.Now()
	for i := 0; i < 21; i++ {
		t.Logf("enrolling phone %d", i+1)
		phone := startTestPair(t, s, id())
		grant := phone.approve(t, s)
		pairTestCommit(t, s, grant, 200)
		pairTestDecode(t, pairTestHTTP(s.LocalHandler(nil), "GET", "/local/control/pair", nil, "127.0.0.1:45000"), 200, nil)
	}
	var count int
	if err := s.db.QueryRow(`SELECT count(*) FROM control_enrollment WHERE enabled=1`).Scan(&count); err != nil || count != 21 {
		t.Fatalf("fleet enrollment count %d: %v", count, err)
	}
	t.Logf("21 sequential phones using one source address and one admission minute in %s", time.Since(start))
}

func TestPairingOnlyOneConcurrentClaimWins(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "shared-code.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first := newTestPairOffer(t, s, id())
	second := &pairTestPhone{
		seed: first.seed, authority: first.authority, peer: "192.0.2.2:45000", device: id(),
	}
	type result struct {
		phone  *pairTestPhone
		status int
	}
	ready, results := make(chan struct{}), make(chan result, 2)
	lan := s.IngestHandler()
	claims := []pairWire{prepareTestPairClaim(t, s, first), prepareTestPairClaim(t, s, second)}
	for i, phone := range []*pairTestPhone{first, second} {
		go func() {
			<-ready
			status := pairTestHTTP(lan, "POST", "/api/v1/pair/claim", claims[i], phone.peer).Code
			results <- result{phone, status}
		}()
	}
	close(ready)
	winner, other := <-results, <-results
	if winner.status != 202 {
		winner, other = other, winner
	}
	if winner.status != 202 || other.status != 409 {
		t.Fatalf("expected one claim and one rejection, got %d and %d", winner.status, other.status)
	}
	pairTestDecode(t, pairTestHTTP(lan, "GET", "/api/v1/pair/grant?attempt="+other.phone.token, nil, other.phone.peer), 409, nil)
	grant := winner.phone.approve(t, s)
	pairTestCommit(t, s, grant, 200)
}

func TestPairingRecoveryReplacementAndRevocation(t *testing.T) {
	db := filepath.Join(t.TempDir(), "command.db")
	open := func() *Store {
		s, err := Open(db)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	device := id()
	phone := startTestPair(t, s, device)
	grant := phone.approve(t, s)
	s.Close()
	s = open()
	if recovered := phone.grant(t, s); recovered.Generation != grant.Generation {
		t.Fatal("lost approved grant at restart")
	}
	pairTestCommit(t, s, grant, 200)
	// Treat the first response as lost, then recover well after grant expiry.
	s.Close()
	s = open()
	defer s.Close()
	now := time.Now().Add(2 * pairGrantTTL)
	s.Now = func() time.Time { return now }
	pairTestCommit(t, s, grant, 200)
	newPhone := startTestPair(t, s, device)
	next := newPhone.approve(t, s)
	pairTestCommit(t, s, grant, 200)
	wrongDevice := next
	wrongDevice.Device = id()
	pairTestCommit(t, s, wrongDevice, 409)
	wrongKey := next
	wrongKey.Key = strings.Repeat("0", 64)
	pairTestCommit(t, s, wrongKey, 403)
	pairTestCommit(t, s, next, 200)
	pairTestDecode(t, pairTestHTTP(s.LocalHandler(nil), "POST", "/local/control/pair/cancel",
		map[string]string{"session": next.Session}, "127.0.0.1:45000"), 409, nil)
	pairTestCommit(t, s, grant, 409)
	pairTestCommit(t, s, next, 200)
	pairTestDecode(t, pairTestHTTP(s.LocalHandler(nil), "GET", "/local/control/pair", nil, "127.0.0.1:45000"), 200, nil)
	replacement := startTestPair(t, s, device).approve(t, s)
	// An intentional revoke supersedes the outstanding replacement.
	pairTestDecode(t, pairTestHTTP(s.LocalHandler(nil), "POST", "/local/control/revoke",
		map[string]any{"device": device, "confirmed": true}, "127.0.0.1:45000"), 200, nil)
	pairTestCommit(t, s, replacement, 409)
	pairTestCommit(t, s, next, 409)
}

func TestPairingExpiredGrantAndListenerBoundaries(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "boundaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Now()
	s.Now = func() time.Time { return now }
	local, lan := s.LocalHandler(nil), s.IngestHandler()
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/local/control/pair/start", map[string]string{}, "192.0.2.4:1"), 404, nil)
	pairTestDecode(t, pairTestHTTP(local, "POST", "/local/control/pair/start", map[string]string{}, "192.0.2.4:1"), 403, nil)
	r := httptest.NewRequest("POST", "http://127.0.0.1/local/control/pair/start", strings.NewReader("{}"))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://example.invalid")
	w := httptest.NewRecorder()
	local.ServeHTTP(w, r)
	pairTestDecode(t, w, 403, nil)
	phone := startTestPair(t, s, id())
	grant := phone.approve(t, s)
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/commit", strings.Repeat("A", pairMessageMax), phone.peer), 400, nil)
	now = now.Add(pairGrantTTL)
	pairTestCommit(t, s, grant, 409)
	pairTestDecode(t, pairTestHTTP(lan, "GET", "/api/v1/pair/grant?attempt="+phone.token, nil, phone.peer), 409, nil)
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM control_enrollment WHERE device=?", phone.device).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expired grant changed enrollment: count=%d error=%v", count, err)
	}
}

func TestPairingGuessBudgetIsDurable(t *testing.T) {
	db := filepath.Join(t.TempDir(), "command.db")
	s, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Minute)
	s.Now = func() time.Time { return now }
	local, lan := s.LocalHandler(nil), s.IngestHandler()
	pairTestDecode(t, pairTestHTTP(local, "POST", "/local/control/pair/start", map[string]string{}, "127.0.0.1:1"), 200, nil)
	var state map[string]any
	pairTestDecode(t, pairTestHTTP(local, "GET", "/local/control/pair", nil, "127.0.0.1:1"), 200, &state)
	session := state["session"].(string)
	wrong := "AAAAAAAA"
	if wrong == state["code"] {
		wrong = "BBBBBBBB"
	}
	st, err := loadPairTestState(s)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < pairCodeAttempts; i++ {
		c, ke1, err := pairing.Start(st.Authority, session, wrong)
		if err != nil {
			t.Fatal(err)
		}
		var hello pairWire
		pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/hello", pairWire{Session: session, Data: ke1}, "192.0.2.2:1"), 200, &hello)
		if _, _, err := c.Finish(hello.Data); err == nil {
			t.Fatal("incorrect code passed server authentication")
		}
	}
	pairTestDecode(t, pairTestHTTP(lan, "POST", "/api/v1/pair/hello", pairWire{Session: session, Data: make([]byte, 96)}, "192.0.2.3:1"), 409, nil)
	for i := pairCodeAttempts; i < pairPeerMin; i++ {
		if err := s.admitPair("192.0.2.2", now); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s, err = Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.admitPair("192.0.2.2", now); err != errPairRate {
		t.Fatalf("peer limit lost at restart: %v", err)
	}
	if err := s.admitPair("192.0.2.2", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	pairTestDecode(t, pairTestHTTP(s.IngestHandler(), "GET", "/api/v1/pair", nil, "192.0.2.2:1"), 409, nil)
}

func loadPairTestState(s *Store) (State, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return State{}, err
	}
	defer tx.Rollback()
	return loadReceiptState(tx)
}
