package core

// A logical job's allowance survives retries and restarts. Reserve before reads:
// a process interruption may overcharge one 32 KiB read, never grant extra bytes.
import (
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"path"
	"time"
)

const mapConsentBytes int64 = 5_000_000

// Counts remain signed 64-bit values in SQLite and in the wire protocol.
// Saturate estimates and escalation requests instead of wrapping on bad headers.
func addMapBytes(a, b int64) int64 {
	if b > math.MaxInt64-a {
		return math.MaxInt64
	}
	return a + b
}

var errMapConsent = errors.New("additional map transfer approval required")

type mapTransfer struct {
	FullMap   bool   `json:"full_map_approved,omitempty"`
	Allowance int64  `json:"approved_bytes"`
	Charged   int64  `json:"reserved_bytes"`
	Received  int64  `json:"received_bytes"`
	Required  int64  `json:"approval_required_bytes,omitempty"`
	Source    string `json:"current_source,omitempty"`
}

func (t mapTransfer) remaining() int64 {
	if t.FullMap {
		return math.MaxInt64 - t.Charged
	}
	return t.Allowance - t.Charged
}

func (t *mapTransfer) approveFullMap() {
	t.FullMap = true
	t.Allowance = 0
	t.Required = 0
}
func (s *Store) approveFullMap(id string) error {
	_, err := s.changeTransfer(id, func(t *mapTransfer) error { t.approveFullMap(); return nil })
	return err
}

type mapBudgetKey struct{}

// A source-specific resource check runs before the generic consent gate can
// request authorization. It must not read a response body.
type mapAdmissionKey struct{}
type mapSourceAttempt struct {
	Source    string `json:"source"`
	Operation string `json:"operation"`
	Error     string `json:"error,omitempty"`
	At        string `json:"at"`
}
type mapBudget struct {
	attempts []mapSourceAttempt
	fixed    bool
	s        *Store
	id       string
	emit     demObserver
}

// Called under the Store mutex. Child metadata preserves byte-identical legacy
// GeoJSON and avoids rewriting a potentially large geographic plan on every read.
func (s *Store) readTransferLocked(id string) (mapTransfer, error) {
	var t mapTransfer
	var b []byte
	err := s.db.QueryRow(`SELECT data FROM offline_map_transfers WHERE map_id=?`, id).Scan(&b)
	if err == sql.ErrNoRows {
		var raw map[string]json.RawMessage
		err = s.db.QueryRow(`SELECT data FROM offline_maps WHERE id=?`, id).Scan(&b)
		if err != nil {
			return t, err
		}
		if err = json.Unmarshal(b, &raw); err != nil {
			return t, err
		}
		if v := raw["transfer"]; len(v) > 0 {
			if err = json.Unmarshal(v, &t); err != nil {
				return t, err
			}
		}
		// Compatibility with an acquisition started before the child-ledger migration.
		if !t.FullMap && t.Allowance == 0 {
			var received int64
			_ = json.Unmarshal(raw["source_bytes"], &received)
			if received > 0 && received <= mapConsentBytes {
				t.Received = received
				t.Charged = received
			}
		}
	} else if err == nil {
		err = json.Unmarshal(b, &t)
	}
	if !t.FullMap && t.Allowance == 0 {
		t.Allowance = mapConsentBytes
	}
	return t, err
}
func (s *Store) transferState(id string) (mapTransfer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readTransferLocked(id)
}
func (s *Store) changeTransfer(id string, f func(*mapTransfer) error) (mapTransfer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.readTransferLocked(id)
	if err != nil {
		return t, err
	}
	decision := f(&t)
	_, err = s.db.Exec(`INSERT INTO offline_map_transfers(map_id,data) VALUES(?,?) ON CONFLICT(map_id) DO UPDATE SET data=excluded.data`, id, string(mustJSON(t)))
	if err != nil {
		return t, err
	}
	return t, decision
}
func (s *Store) approveMapTransfer(id string, allowance int64) error {
	_, err := s.changeTransfer(id, func(t *mapTransfer) error {
		if t.FullMap || allowance < t.Allowance || allowance < t.Required {
			return errors.New("approval must cover the displayed cumulative bytes and cannot reduce an existing approval")
		}
		t.Allowance = allowance
		t.Required = 0
		return nil
	})
	return err
}

type mapBudgetTransport struct {
	base   http.RoundTripper
	budget *mapBudget
}

func (t mapBudgetTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodHead {
		// HEAD's Content-Length describes the GET representation, not a body.
		return t.base.RoundTrip(r)
	}
	_, err := t.budget.s.changeTransfer(t.budget.id, func(s *mapTransfer) error {
		s.Source = r.URL.String()
		s.Required = 0
		if s.remaining() <= 0 {
			if t.budget.fixed {
				return errors.New("approved map transfer limit reached; existing assets retained")
			}
			if s.Charged == math.MaxInt64 {
				return errors.New("map transfer counter exhausted")
			}
			s.Required = addMapBytes(s.Allowance, mapConsentBytes)
			return errMapConsent
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if admit, ok := r.Context().Value(mapAdmissionKey{}).(func(*http.Response) error); ok && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if err := admit(resp); err != nil {
			resp.Body.Close()
			return nil, err
		}
	}
	// No body is read when the announced transfer exceeds consent. Unknown sizes
	// are limited by every subsequent read. Redirect bodies are not drained.
	_, err = t.budget.s.changeTransfer(t.budget.id, func(s *mapTransfer) error {
		s.Source = r.URL.String()
		// A requirement describes this response, not a rejected earlier source.
		// Preserve the cumulative charged/approved ledger across source changes.
		s.Required = 0
		// Do not hide provider errors/redirects behind an error-page size approval.
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil
		}
		if resp.ContentLength > math.MaxInt64-s.Charged {
			return errors.New("source size would overflow the cumulative transfer counter")
		}
		if resp.ContentLength > s.remaining() {
			if t.budget.fixed {
				return errors.New("source would exceed the approved map transfer limit; verified data retained")
			}
			s.Required = s.Charged + resp.ContentLength
			return fmt.Errorf("%w: %s requires cumulative %d bytes", errMapConsent, r.URL.Host, s.Required)
		}
		return nil
	})
	if err != nil {
		resp.Body.Close()
		return nil, err
	}
	resp.Body = &mapBudgetBody{ReadCloser: resp.Body, budget: t.budget, remaining: resp.ContentLength}
	return resp, nil
}

type mapBudgetBody struct {
	io.ReadCloser
	budget    *mapBudget
	remaining int64
}

func (b *mapBudgetBody) Read(dst []byte) (int, error) {
	if b.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(dst), 32768)
	if b.remaining > 0 {
		n = int(min(int64(n), b.remaining))
	}
	_, err := b.budget.s.changeTransfer(b.budget.id, func(s *mapTransfer) error {
		n = int(min(int64(n), s.remaining()))
		if n <= 0 {
			if b.budget.fixed {
				s.Required = 0
				return errors.New("approved map transfer limit reached; existing assets retained")
			}
			if s.Charged == math.MaxInt64 {
				s.Required = 0
				return errors.New("map transfer counter exhausted")
			}
			s.Required = max(s.Required, addMapBytes(s.Allowance, mapConsentBytes))
			return errMapConsent
		}
		s.Charged += int64(n)
		if s.Required > 0 {
			s.Required = addMapBytes(s.Required, int64(n))
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	got, readErr := b.ReadCloser.Read(dst[:n])
	if b.remaining > 0 {
		b.remaining -= int64(got)
	}
	state, err := b.budget.s.changeTransfer(b.budget.id, func(s *mapTransfer) error {
		s.Received += int64(got)
		s.Charged -= int64(n - got)
		if s.Required > 0 {
			s.Required -= int64(n - got)
		}
		return nil
	})
	label := state.Source
	if u, e := url.Parse(label); e == nil {
		label = u.Host + " / " + path.Base(u.Path)
	}
	emitDEM(b.budget.emit, DEMProgress{Stage: "receiving " + label + " — cumulative logical job", Bytes: state.Received})
	if err != nil {
		return got, err
	}
	return got, readErr
}
func mapHTTPClient(ctx context.Context, c *http.Client) *http.Client {
	budget, _ := ctx.Value(mapBudgetKey{}).(*mapBudget)

	copy := *c
	base := copy.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	// HTTP/1 avoids HTTP/2 stream-window read-ahead outside the application
	// allowance. Bound the HTTP buffer and request a small socket receive buffer;
	// OS protocol/kernel accounting remains separate from delivered body bytes.
	if transport, ok := base.(*http.Transport); ok {
		bounded := transport.Clone()
		bounded.DisableCompression = true
		bounded.DisableKeepAlives = true
		bounded.ForceAttemptHTTP2 = false
		bounded.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
		if bounded.TLSClientConfig == nil {
			bounded.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else {
			bounded.TLSClientConfig = bounded.TLSClientConfig.Clone()
		}
		bounded.TLSClientConfig.NextProtos = []string{"http/1.1"}
		bounded.ReadBufferSize = 4096
		bounded.MaxResponseHeaderBytes = 32768
		dial := bounded.DialContext
		if dial == nil {
			d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
			dial = d.DialContext
		}
		bounded.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, e := dial(ctx, network, address)
			if e == nil {
				if tcp, ok := conn.(*net.TCPConn); ok {
					if e = tcp.SetReadBuffer(128 * 1024); e != nil {
						conn.Close()
						return nil, e
					}
				}
			}
			return conn, e
		}
		base = bounded
	}
	if budget != nil {
		copy.Transport = mapBudgetTransport{base, budget}
	} else {
		copy.Transport = base
	}
	copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &copy
}
