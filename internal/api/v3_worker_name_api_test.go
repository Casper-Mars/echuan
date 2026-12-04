package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Issue #269 card 2/7: POST /v1/workers/heartbeat accepts worker_name as a
// first-class field beside metadata (ADR-0005 §1.1, tech design §3.1) and the
// cleaning of that value happens in exactly one place, WorkerService.Heartbeat
// (tech design §3.2). These cases pin the HTTP face of that contract: what the
// status code is, what the body is, which 400 the strict decoder answers with,
// and what actually reaches the row.
//
// The value is read back through the service, not through GET /v1/workers: the
// response key worker_name is card 3/7 (tech design §3.3) and is deliberately
// absent here, so the assertion stops one layer below the DTO it will be served
// from — the same read path (storev3.GetWorker with worker_name in
// workerColumns) card 3 renders.

// heartbeatBody builds the smallest legal heartbeat body. The caller adds
// worker_name itself, which keeps "field omitted" and "field sent as X"
// distinguishable in the table below.
func heartbeatBody(workerID string) map[string]any {
	return map[string]any{"worker_id": workerID, "kinds": []string{"dev"}}
}

// heartbeatOK sends one heartbeat and requires the 204-empty-body contract
// unchanged by this field, returning the trimmed name the row now holds.
func (a *apiServer) heartbeatOK(t *testing.T, workerID string, body map[string]any) string {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat %s = %d (%s), want 204", workerID, resp.StatusCode, payload)
	}
	if len(payload) != 0 {
		t.Fatalf("heartbeat %s body = %q, want empty", workerID, payload)
	}
	if resp.ContentLength > 0 {
		t.Errorf("heartbeat %s content-length = %d, want 0", workerID, resp.ContentLength)
	}
	return a.storedWorkerName(t, workerID)
}

// storedWorkerName reads the name the node registry holds for workerID through
// the read path the node endpoints are built on (see the file comment).
func (a *apiServer) storedWorkerName(t *testing.T, workerID string) string {
	t.Helper()
	worker, err := a.workers.Get(context.Background(), workerID)
	if err != nil {
		t.Fatalf("read worker %s: %v", workerID, err)
	}
	return worker.WorkerName
}

// TestHeartbeatAcceptsWorkerName is AC1: a heartbeat carrying worker_name with
// surrounding blanks answers 204 with an empty body, and the row holds the value
// with those blanks gone.
func TestHeartbeatAcceptsWorkerName(t *testing.T) {
	a := newAPIServer(t)

	body := heartbeatBody("w_named")
	body["worker_name"] = "  build-01\t "
	if got := a.heartbeatOK(t, "w_named", body); got != "build-01" {
		t.Errorf("stored worker_name = %q, want %q (surrounding blanks trimmed)", got, "build-01")
	}
}

// TestHeartbeatClearsWorkerNameOnMissingOrBlank is AC2: the field omitted, the
// empty string and pure whitespace (spaces, tabs, newlines) all answer 204 and
// all leave the empty string behind, because the report replaces the name
// wholesale (ADR-0005 §1.4). Each case starts from a named row so "cleared"
// cannot be confused with "never written".
func TestHeartbeatClearsWorkerNameOnMissingOrBlank(t *testing.T) {
	cases := []struct {
		name   string
		field  string
		value  any
		absent bool
	}{
		{name: "omitted", absent: true},
		{name: "empty string", field: "worker_name", value: ""},
		{name: "spaces", field: "worker_name", value: "   "},
		{name: "tabs", field: "worker_name", value: "\t\t"},
		{name: "mixed blanks", field: "worker_name", value: " \t\n\r "},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newAPIServer(t)

			seed := heartbeatBody("w_blank")
			seed["worker_name"] = "build-01"
			if got := a.heartbeatOK(t, "w_blank", seed); got != "build-01" {
				t.Fatalf("seed name = %q, want %q", got, "build-01")
			}

			body := heartbeatBody("w_blank")
			if !tc.absent {
				body[tc.field] = tc.value
			}
			if got := a.heartbeatOK(t, "w_blank", body); got != "" {
				t.Errorf("stored worker_name after %s = %q, want \"\"", tc.name, got)
			}
		})
	}
}

// TestHeartbeatWorkerNameIsNotNormalisedByTheHandler is the "cleaning happens
// once, in the service" half of the card: the handler neither rejects, nor
// truncates, nor folds an over-long or multi-line name. Inner whitespace
// survives verbatim (ADR-0005: folding is the display layer's job) and the value
// keeps its full length, so the only transformation visible end to end is the
// service's TrimSpace.
func TestHeartbeatWorkerNameIsNotNormalisedByTheHandler(t *testing.T) {
	a := newAPIServer(t)

	// 40 code points — past the 32 the client validates at startup, which the
	// platform must store untouched (§3.2 table, ADR-0005 §1.5).
	long := strings.Repeat("a", 40)
	for _, tc := range []struct{ name, sent, want string }{
		{name: "inner whitespace kept", sent: " build line-2 ", want: "build line-2"},
		{name: "inner newline and tab kept", sent: "  build\n01\tline  ", want: "build\n01\tline"},
		{name: "over 32 code points kept", sent: "  " + long + "  ", want: long},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := heartbeatBody("w_raw")
			body["worker_name"] = tc.sent
			if got := a.heartbeatOK(t, "w_raw", body); got != tc.want {
				t.Errorf("stored worker_name = %q, want %q (no folding, no truncation)", got, tc.want)
			}
		})
	}
}

// TestHeartbeatRejectsUnknownField is AC3: DisallowUnknownFields stays on for
// this endpoint, so a misspelt worker_name is a 400 naming the unknown key and
// never a silently ignored field (which would clear the stored name behind the
// client's back).
func TestHeartbeatRejectsUnknownField(t *testing.T) {
	a := newAPIServer(t)
	seed := heartbeatBody("w_typo")
	seed["worker_name"] = "build-01"
	if got := a.heartbeatOK(t, "w_typo", seed); got != "build-01" {
		t.Fatalf("seed name = %q, want %q", got, "build-01")
	}

	body := heartbeatBody("w_typo")
	body["worker_nam"] = "typo"
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field = %d (%s), want 400", resp.StatusCode, payload)
	}
	errBody := decodeBody[ErrorBody](t, payload)
	if errBody.Code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", errBody.Code)
	}
	if len(errBody.Details) != 1 || errBody.Details[0].Field != "worker_nam" {
		t.Errorf("details = %+v, want one entry with field=worker_nam", errBody.Details)
	}
	if !strings.Contains(errBody.Details[0].Reason, "unknown field") {
		t.Errorf("reason = %q, want it to say the field is unknown", errBody.Details[0].Reason)
	}
	// The refused request must not have touched the row.
	if got := a.storedWorkerName(t, "w_typo"); got != "build-01" {
		t.Errorf("stored worker_name after the refused heartbeat = %q, want %q untouched", got, "build-01")
	}
}

// TestHeartbeatRejectsWorkerNameTypeErrors is AC4: the field is really decoded,
// so a number or an array in worker_name is a 400 whose details[0].field is
// worker_name itself — not a generic body error, and not a coerced value.
func TestHeartbeatRejectsWorkerNameTypeErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value any
	}{
		{name: "number", value: 7},
		{name: "array", value: []string{"build-01"}},
		{name: "object", value: map[string]any{"name": "build-01"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAPIServer(t)
			body := heartbeatBody("w_type")
			body["worker_name"] = tc.value

			resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("worker_name as %s = %d (%s), want 400", tc.name, resp.StatusCode, payload)
			}
			errBody := decodeBody[ErrorBody](t, payload)
			if errBody.Code != "invalid_argument" {
				t.Errorf("code = %q, want invalid_argument", errBody.Code)
			}
			if len(errBody.Details) != 1 || errBody.Details[0].Field != "worker_name" {
				t.Errorf("details = %+v, want one entry with field=worker_name", errBody.Details)
			}
			if !strings.Contains(errBody.Details[0].Reason, "wrong type") {
				t.Errorf("reason = %q, want it to name the type mismatch", errBody.Details[0].Reason)
			}
			// A refused heartbeat registers nothing: the decode fails before the
			// service runs, so the node never enters the registry.
			if _, err := a.workers.Get(context.Background(), "w_type"); err == nil {
				t.Errorf("worker w_type exists after a refused heartbeat, want it unregistered")
			}
		})
	}
}
