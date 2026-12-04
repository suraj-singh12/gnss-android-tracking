package core

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

type sosNoticeRow struct {
	ID, State, Enrollment string
	Instruction           controlInstruction
}

func sosNoticeRows(t *testing.T, s *Store) []sosNoticeRow {
	t.Helper()
	rows, e := s.db.Query(`SELECT id,state,enrollment,instruction FROM control_commands WHERE operation='sos_acknowledged' ORDER BY ordering`)
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	out := []sosNoticeRow{}
	for rows.Next() {
		var r sosNoticeRow
		var raw string
		if e = rows.Scan(&r.ID, &r.State, &r.Enrollment, &raw); e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal([]byte(raw), &r.Instruction); e != nil {
			t.Fatal(e)
		}
		out = append(out, r)
	}
	return out
}

func sosNoticeEvidence(t *testing.T, s *Store, kind string) int {
	t.Helper()
	var n int
	if e := s.db.QueryRow(`SELECT COUNT(*) FROM field_evidence WHERE json_extract(data,'$.kind')=?`, kind).Scan(&n); e != nil {
		t.Fatal(e)
	}
	return n
}

func TestSOSAckNoticeQueuedDeliveredAppliedAndIdempotent(t *testing.T) {
	s, now, path := open(t)
	*now = base
	m := emergency(t, 1, 0)
	ingest(t, s, m)
	a, en, k := controlEnroll(t, s, device)
	*now = base.Add(time.Minute)
	if e := s.AcknowledgeSOS(m.Device, m.ID); e != nil {
		t.Fatal(e)
	}
	alert := snapshot(t, s).Alerts[0]
	rows := sosNoticeRows(t, s)
	if len(rows) != 1 || alert.PhoneNotice != sosNoticeQueued || rows[0].State != "queued" || rows[0].Enrollment != en {
		t.Fatal("notice not queued with the acknowledgement", alert, rows)
	}
	ins := rows[0].Instruction
	if ins.Operation != sosAckOperation || ins.Version != 1 || ins.Priority != "normal" || ins.Ordering < 1 || ins.Expires-ins.Created != sosAckTTL.Milliseconds() || !validSOSAckPayload(ins.Payload) {
		t.Fatal("bad instruction", ins)
	}
	var payload map[string]string
	_ = json.Unmarshal(ins.Payload, &payload)
	if payload["event_id"] != m.ID || payload["acknowledged_at"] != *alert.Acknowledged || len(payload) != 2 {
		t.Fatal("payload", payload)
	}
	// Repeated operator acknowledgement is idempotent: no second notice or evidence.
	*now = base.Add(2 * time.Minute)
	if e := s.AcknowledgeSOS(m.Device, m.ID); e != nil {
		t.Fatal(e)
	}
	if len(sosNoticeRows(t, s)) != 1 || sosNoticeEvidence(t, s, "sos_ack_phone_notice_queued") != 1 {
		t.Fatal("re-acknowledgement queued another notice")
	}
	// Manual issue and operator cancellation cannot create or hide a notice.
	controlAPI(t, s, "issue", map[string]any{"targets": []string{device}, "operation": sosAckOperation, "payload": payload, "ttl": 300, "confirmed": true}, 400)
	controlAPI(t, s, "cancel", map[string]any{"id": rows[0].ID}, 200)
	if sosNoticeRows(t, s)[0].State != "queued" {
		t.Fatal("notice cancelled")
	}
	// A restart keeps the queued notice; the phone receives it on its next poll.
	if e := s.Close(); e != nil {
		t.Fatal(e)
	}
	restored, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	restored.Now = func() time.Time { return *now }
	v, _ := controlPoll(t, restored, device, en, k, a, randomControlKey(), nil, 200)
	var commands []controlInstruction
	_ = json.Unmarshal(v["commands"], &commands)
	if len(commands) != 1 || commands[0].ID != rows[0].ID || commands[0].Operation != sosAckOperation {
		t.Fatal("notice not delivered", commands)
	}
	notices, e := restored.sosPhoneNotices(context.Background())
	if e != nil || notices[m.Device+":"+m.ID].State != "sent_unknown" {
		t.Fatal("sent state", notices, e)
	}
	result := controlResult{rows[0].ID, 2, "applied", "Operator acknowledgement recorded on this phone", "Operator acknowledged at " + *alert.Acknowledged, now.UnixMilli(), true}
	v, _ = controlPoll(t, restored, device, en, k, a, randomControlKey(), []controlResult{result}, 200)
	if string(v["confirmed"]) == "{}" {
		t.Fatal("result not confirmed")
	}
	notices, _ = restored.sosPhoneNotices(context.Background())
	if n := notices[m.Device+":"+m.ID]; n.State != "applied" || n.PhoneState != "applied" || n.Received != now.UnixMilli() {
		t.Fatal("applied not projected", n)
	}
	// The dashboard state carries the projection for the SOS card.
	out := httptest.NewRecorder()
	restored.LocalHandler(nil).ServeHTTP(out, httptest.NewRequest("GET", "/local/live", nil))
	var view struct {
		Notices map[string]SOSPhoneNotice `json:"sos_phone_notices"`
		Alerts  []SOSAlert                `json:"sos_alerts"`
	}
	if e = json.Unmarshal(out.Body.Bytes(), &view); e != nil || view.Notices[m.Device+":"+m.ID].State != "applied" || view.Alerts[0].PhoneNotice != sosNoticeQueued {
		t.Fatal("live view", out.Body.String())
	}
	// Re-enrollment after an applied notice does not queue a duplicate.
	controlEnroll(t, restored, device)
	if len(sosNoticeRows(t, restored)) != 1 {
		t.Fatal("applied notice requeued on re-enrollment")
	}
	// A duplicate SOS retry neither re-acknowledges nor queues anything.
	if ack := ingest(t, restored, m); ack.Result != "duplicate" || len(sosNoticeRows(t, restored)) != 1 {
		t.Fatal("duplicate SOS changed notices")
	}
}

func TestSOSAckNoticeUnenrolledPhoneThenEnrollmentQueuesPending(t *testing.T) {
	s, now, _ := open(t)
	*now = base
	m := emergency(t, 1, 0)
	ingest(t, s, m)
	if e := s.AcknowledgeSOS(m.Device, m.ID); e != nil {
		t.Fatal("operator acknowledgement must not depend on phone enrollment", e)
	}
	alert := snapshot(t, s).Alerts[0]
	if alert.Acknowledged == nil || alert.PhoneNotice != sosNoticeUnenrolled || len(sosNoticeRows(t, s)) != 0 || sosNoticeEvidence(t, s, "sos_ack_phone_notice_unavailable") != 1 {
		t.Fatal("unenrolled path", alert)
	}
	a, en, k := controlEnroll(t, s, device)
	rows := sosNoticeRows(t, s)
	if len(rows) != 1 || rows[0].Enrollment != en || snapshot(t, s).Alerts[0].PhoneNotice != sosNoticeQueued {
		t.Fatal("pending acknowledgement not queued on enrollment", rows)
	}
	var payload map[string]string
	_ = json.Unmarshal(rows[0].Instruction.Payload, &payload)
	if payload["acknowledged_at"] != *alert.Acknowledged {
		t.Fatal("enrollment notice must carry the original acknowledgement time", payload)
	}
	// A legacy Android returns unsupported (no attempt); Command keeps that evidence.
	controlPoll(t, s, device, en, k, a, randomControlKey(), nil, 200)
	result := controlResult{rows[0].ID, 2, "unsupported", "Unsupported instruction", "", now.UnixMilli(), false}
	controlPoll(t, s, device, en, k, a, randomControlKey(), []controlResult{result}, 200)
	notices, _ := s.sosPhoneNotices(context.Background())
	if n := notices[m.Device+":"+m.ID]; n.State != "unsupported" || n.PhoneState != "unsupported" {
		t.Fatal("legacy result", n)
	}
	// An upgraded phone that re-enrolls gets a new notice, because none was applied.
	controlEnroll(t, s, device)
	if rows = sosNoticeRows(t, s); len(rows) != 2 || rows[1].State != "queued" {
		t.Fatal("re-enrollment after unsupported", rows)
	}
	notices, _ = s.sosPhoneNotices(context.Background())
	if notices[m.Device+":"+m.ID].State != "queued" {
		t.Fatal("latest notice not projected", notices)
	}
}

func TestSOSAckNoticeStorageLimitNeverFailsAcknowledgement(t *testing.T) {
	s, now, _ := open(t)
	*now = base
	m := emergency(t, 1, 0)
	ingest(t, s, m)
	controlEnroll(t, s, device)
	for i := 0; i < 256; i++ {
		controlAPI(t, s, "issue", map[string]any{"targets": []string{device}, "operation": "sync", "payload": map[string]any{}, "ttl": 300, "confirmed": true}, 200)
	}
	if e := s.AcknowledgeSOS(m.Device, m.ID); e != nil {
		t.Fatal(e)
	}
	alert := snapshot(t, s).Alerts[0]
	if alert.Acknowledged == nil || alert.PhoneNotice != sosNoticeStorageFull || len(sosNoticeRows(t, s)) != 0 {
		t.Fatal("limit path", alert)
	}
	var code string
	_ = s.db.QueryRow(`SELECT json_extract(data,'$.failure_code') FROM field_evidence WHERE json_extract(data,'$.kind')='sos_ack_phone_notice_unavailable'`).Scan(&code)
	if code != sosNoticeStorageFull {
		t.Fatal("missing evidence", code)
	}
}

func TestSOSAckNoticesForTwoEventsAreDeliveredInOrder(t *testing.T) {
	s, now, _ := open(t)
	*now = base
	first, second := emergency(t, 1, 0), emergency(t, 2, 10)
	ingest(t, s, first)
	ingest(t, s, second)
	a, en, k := controlEnroll(t, s, device)
	// Operator acknowledges the newer SOS first; both notices must still apply.
	if e := s.AcknowledgeSOS(second.Device, second.ID); e != nil {
		t.Fatal(e)
	}
	if e := s.AcknowledgeSOS(first.Device, first.ID); e != nil {
		t.Fatal(e)
	}
	seen := []string{}
	var results []controlResult
	for i := 0; i < 3; i++ {
		v, _ := controlPoll(t, s, device, en, k, a, randomControlKey(), results, 200)
		results = nil
		var commands []controlInstruction
		_ = json.Unmarshal(v["commands"], &commands)
		for _, c := range commands {
			var p map[string]string
			_ = json.Unmarshal(c.Payload, &p)
			seen = append(seen, p["event_id"])
			results = append(results, controlResult{c.ID, 2, "applied", "Operator acknowledgement recorded on this phone", "Operator acknowledged at " + p["acknowledged_at"], now.UnixMilli(), true})
		}
	}
	if len(seen) != 2 || seen[0] != second.ID || seen[1] != first.ID {
		t.Fatal("order", seen)
	}
	notices, _ := s.sosPhoneNotices(context.Background())
	if notices[device+":"+first.ID].State != "applied" || notices[device+":"+second.ID].State != "applied" {
		t.Fatal(notices)
	}
}

func TestSOSAckNoticeSharedFixtures(t *testing.T) {
	b, e := os.ReadFile("../../../protocol/fixtures/control-v1/sos-acknowledged.json")
	if e != nil {
		t.Fatal(e)
	}
	var fixtures struct {
		Valid   json.RawMessage            `json:"valid"`
		Invalid map[string]json.RawMessage `json:"invalid"`
		Applied json.RawMessage            `json:"applied_result"`
	}
	if e = json.Unmarshal(b, &fixtures); e != nil {
		t.Fatal(e)
	}
	if !validSOSAckPayload(fixtures.Valid) || len(fixtures.Invalid) < 5 {
		t.Fatal("valid fixture rejected")
	}
	for name, raw := range fixtures.Invalid {
		if validSOSAckPayload(raw) {
			t.Fatal("invalid fixture accepted", name)
		}
	}
	// Command accepts the documented applied result for a notice it issued.
	s, now, _ := open(t)
	*now = base
	m := emergency(t, 1, 0)
	ingest(t, s, m)
	a, en, k := controlEnroll(t, s, device)
	if e = s.AcknowledgeSOS(m.Device, m.ID); e != nil {
		t.Fatal(e)
	}
	controlPoll(t, s, device, en, k, a, randomControlKey(), nil, 200)
	var result controlResult
	_ = json.Unmarshal(fixtures.Applied, &result)
	result.ID = sosNoticeRows(t, s)[0].ID
	result.Received = now.UnixMilli()
	controlPoll(t, s, device, en, k, a, randomControlKey(), []controlResult{result}, 200)
	if sosNoticeRows(t, s)[0].State != "applied" {
		t.Fatal("fixture result not stored")
	}
}
