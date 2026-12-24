package core

import (
	"errors"
	"io"
	"math"
	"net/url"
	"path"
	"time"
)

// The ledger stays exact, but it is no longer committed twice per 32 KiB read.
// Each body reserves a block of bytes in one commit, reads from that block
// without touching SQLite, and records Received with the next reservation, at
// least once a second, and when the body ends or closes. Every commit takes the
// store mutex that live tracking and SOS receipts also use (#124 audit D1).
// An interrupted process can overcharge one block, never grant extra bytes.
const (
	mapReserveBlock    int64 = 4 << 20
	mapLedgerFlushWait       = time.Second
)

type mapBudgetBody struct {
	io.ReadCloser
	budget    *mapBudget
	remaining int64
	reserved  int64 // charged to the ledger, not yet read
	pending   int64 // read, not yet recorded as Received
	received  int64 // Received as of the last ledger commit
	flushed   time.Time
	source    string
	closed    bool
}

// sync records pending bytes and then either reserves another block or, when
// release is set, returns the unused reservation.
func (b *mapBudgetBody) sync(reserve, release bool) error {
	pending := b.pending
	var grant int64
	state, err := b.budget.s.changeTransfer(b.budget.id, func(s *mapTransfer) error {
		s.Received += pending
		if release {
			s.Charged -= b.reserved
			if s.Required > 0 {
				s.Required = max(s.Required-b.reserved, 0)
			}
			return nil
		}
		if !reserve {
			return nil
		}
		grant = min(mapReserveBlock, s.remaining())
		if !s.FullMap {
			// Concurrent downloads share one finite allowance; do not let one
			// reservation starve the other.
			grant = min(grant, max(int64(32768), s.remaining()/4))
		}
		if b.remaining > 0 {
			grant = min(grant, b.remaining-b.reserved)
		}
		if grant <= 0 && b.reserved <= 0 {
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
		grant = max(grant, 0)
		s.Charged += grant
		if s.Required > 0 {
			s.Required = addMapBytes(s.Required, grant)
		}
		return nil
	})
	b.pending = 0
	b.flushed = time.Now()
	b.received = state.Received
	b.source = state.Source
	if release {
		b.reserved = 0
	} else {
		b.reserved += grant
	}
	return err
}

func (b *mapBudgetBody) Read(dst []byte) (int, error) {
	if b.remaining == 0 {
		return 0, io.EOF
	}
	n := min(len(dst), 32768)
	if b.remaining > 0 {
		n = int(min(int64(n), b.remaining))
	}
	reserve := b.reserved < int64(n)
	if reserve || (b.pending > 0 && time.Since(b.flushed) >= mapLedgerFlushWait) {
		if err := b.sync(reserve, false); err != nil {
			return 0, err
		}
	}
	n = int(min(int64(n), b.reserved))
	got, readErr := b.ReadCloser.Read(dst[:n])
	b.reserved -= int64(got)
	b.pending += int64(got)
	if b.remaining > 0 {
		b.remaining -= int64(got)
	}
	var err error
	if readErr != nil || b.remaining == 0 {
		b.closed = true
		err = b.sync(false, true)
	}
	label := b.source
	if u, e := url.Parse(label); e == nil {
		label = u.Host + " / " + path.Base(u.Path)
	}
	emitDEM(b.budget.emit, DEMProgress{Stage: "receiving " + label + " — cumulative logical job", Bytes: b.received + b.pending})
	if err != nil {
		return got, err
	}
	return got, readErr
}

func (b *mapBudgetBody) Close() error {
	if !b.closed {
		b.closed = true
		b.sync(false, true)
	}
	return b.ReadCloser.Close()
}
