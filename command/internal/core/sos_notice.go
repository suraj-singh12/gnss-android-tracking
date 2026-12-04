package core

// Issue #87: Command tells the originating phone that an operator acknowledged its
// SOS, through the existing authenticated control extension (control version 1).
// The notice is evidence that Command recorded a human acknowledgement. It is not
// proof that the person holding the phone saw it, and it never changes SOS receipt.
import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

const sosAckOperation = "sos_acknowledged"

// sosAckTTL is deliberately longer than the 1-day manual instruction bound: the
// notice has no side effect on the phone, and a phone in distress may stay out of
// Wi-Fi range for days. A queued notice occupies one of the 256 outstanding slots
// per phone until it is delivered or expires.
const sosAckTTL = 30 * 24 * time.Hour

// Phone notice state recorded on the SOS alert at acknowledgement time.
const (
	sosNoticeQueued      = "queued"
	sosNoticeUnenrolled  = "phone_not_enrolled"
	sosNoticeStorageFull = "phone_control_storage_full"
)

var (
	errControlUnenrolled  = errors.New("recipient remote control unavailable")
	errControlOutstanding = errors.New("phone outstanding control storage limit reached")
	errControlRetained    = errors.New("phone command journal full; preserve and archive before issuing more")
)

// controlCapacity returns the active enrollment for device when it may receive one
// more instruction. Caller holds s.mu and the write transaction.
func controlCapacity(tx *sql.Tx, device string) (string, error) {
	var enrollment string
	var seen int64
	if e := tx.QueryRow(`SELECT enrollment,last_seen FROM control_enrollment WHERE device=? AND enabled=1`, device).Scan(&enrollment, &seen); e != nil {
		if errors.Is(e, sql.ErrNoRows) {
			return "", errControlUnenrolled
		}
		return "", e
	}
	var count int
	if e := tx.QueryRow(`SELECT COUNT(*) FROM control_commands WHERE device=? AND (result IS NULL OR state IN ('received','output_attempted','alert_blocked','cancel_requested_unknown')) AND state IN ('queued','sent_unknown','received','output_attempted','alert_blocked','cancel_requested_unknown')`, device).Scan(&count); e != nil {
		return "", e
	}
	if count >= 256 {
		return "", errControlOutstanding
	}
	var retained int
	if e := tx.QueryRow(`SELECT COUNT(*) FROM control_commands WHERE device=?`, device).Scan(&retained); e != nil {
		return "", e
	}
	if retained >= 10000 {
		return "", errControlRetained
	}
	return enrollment, nil
}

// insertControl durably queues one instruction and stores its SQLite ordering.
func insertControl(tx *sql.Tx, ins *controlInstruction, now time.Time) error {
	raw, _ := json.Marshal(ins)
	res, e := tx.Exec(`INSERT INTO control_commands(id,device,enrollment,operation,instruction,state,issued) VALUES(?,?,?,?,?,'queued',?)`, ins.ID, ins.Device, ins.Enrollment, ins.Operation, string(raw), now.UTC().Format(time.RFC3339Nano))
	if e != nil {
		return e
	}
	if ins.Ordering, e = res.LastInsertId(); e != nil {
		return e
	}
	raw, _ = json.Marshal(ins)
	_, e = tx.Exec(`UPDATE control_commands SET instruction=? WHERE id=?`, string(raw), ins.ID)
	return e
}

// validSOSAckPayload is the operation version 1 contract shared with Android
// through protocol/fixtures/control-v1/sos-acknowledged.json.
func validSOSAckPayload(raw []byte) bool {
	v, e := decode(raw)
	if e != nil || len(v) != 2 {
		return false
	}
	event, ok := v["event_id"].(string)
	return ok && uuid.MatchString(event) && stamp(v["acknowledged_at"])
}

// queueSOSAcknowledgement records whether the phone can be told and, when it can,
// queues the notice in the caller's transaction. Unavailability never fails the
// operator acknowledgement; it is recorded on the alert and as field evidence.
func (s *Store) queueSOSAcknowledgement(tx *sql.Tx, authority string, a *SOSAlert, now time.Time) error {
	if a.Acknowledged == nil {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"event_id": a.Event, "acknowledged_at": *a.Acknowledged})
	at := now.UTC().Format(wireTime)
	enrollment, e := controlCapacity(tx, a.Device)
	switch {
	case errors.Is(e, errControlUnenrolled):
		a.PhoneNotice = sosNoticeUnenrolled
	case errors.Is(e, errControlOutstanding), errors.Is(e, errControlRetained):
		a.PhoneNotice = sosNoticeStorageFull
	case e != nil:
		return e
	}
	if e != nil {
		return writeEvidence(tx, Evidence{At: at, Kind: "sos_ack_phone_notice_unavailable", Device: a.Device,
			SOSRef: sosRef(a.Event), FailureCode: a.PhoneNotice, FirstReceived: a.Received})
	}
	ins := controlInstruction{Priority: "normal", ID: id(), Authority: authority, Device: a.Device, Enrollment: enrollment,
		Operation: sosAckOperation, Version: 1, Payload: payload, Created: now.UnixMilli(),
		Expires: now.Add(sosAckTTL).UnixMilli(), Disposition: "queued"}
	if e = insertControl(tx, &ins, now); e != nil {
		return e
	}
	a.PhoneNotice = sosNoticeQueued
	return writeEvidence(tx, Evidence{At: at, Kind: "sos_ack_phone_notice_queued", Device: a.Device,
		SOSRef: sosRef(a.Event), FirstReceived: a.Received})
}

// queuePendingSOSAcknowledgements runs on (re-)enrollment. Every acknowledged SOS of
// that phone without an applied notice gets one for the new enrollment.
func (s *Store) queuePendingSOSAcknowledgements(tx *sql.Tx, st *State, device string, now time.Time) error {
	changed := false
	for i := range st.Alerts {
		a := &st.Alerts[i]
		if a.Device != device || a.Acknowledged == nil {
			continue
		}
		var applied int
		if e := tx.QueryRow(`SELECT COUNT(*) FROM control_commands WHERE device=? AND operation=? AND state='applied' AND json_extract(instruction,'$.payload.event_id')=?`, device, sosAckOperation, a.Event).Scan(&applied); e != nil {
			return e
		}
		if applied > 0 {
			continue
		}
		if e := s.queueSOSAcknowledgement(tx, st.Authority, a, now); e != nil {
			return e
		}
		changed = true
	}
	if !changed {
		return nil
	}
	st.ReceiptVersion++
	return saveReceiptState(tx, *st)
}

// SOSPhoneNotice is the dashboard projection of the notice for one SOS event.
type SOSPhoneNotice struct {
	State      string `json:"state"`
	PhoneState string `json:"phone_state,omitempty"`
	Reason     string `json:"phone_reason,omitempty"`
	Received   int64  `json:"phone_received_ms,omitempty"`
}

// sosPhoneNotices maps "device:event" to the best notice evidence. An applied
// result wins; otherwise the latest notice (highest ordering) is shown.
func (s *Store) sosPhoneNotices(ctx context.Context) (map[string]SOSPhoneNotice, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	db := s.liveDB
	if db == nil {
		db = s.viewDB
	}
	if db == nil {
		db = s.db
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	rows, e := db.QueryContext(ctx, `SELECT device,json_extract(instruction,'$.payload.event_id'),state,result FROM control_commands WHERE operation=? ORDER BY ordering`, sosAckOperation)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[string]SOSPhoneNotice{}
	for rows.Next() {
		var device, state string
		var event, result sql.NullString
		if e = rows.Scan(&device, &event, &state, &result); e != nil {
			return nil, e
		}
		key := device + ":" + event.String
		if out[key].State == "applied" {
			continue
		}
		n := SOSPhoneNotice{State: state}
		if result.Valid {
			var r controlResult
			if json.Unmarshal([]byte(result.String), &r) == nil {
				n.PhoneState, n.Reason, n.Received = r.State, r.Reason, r.Received
			}
		}
		out[key] = n
	}
	return out, rows.Err()
}
