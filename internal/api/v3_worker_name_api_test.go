package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// Issue #269 card 2/7: POST /v1/workers/heartbeat accepts worker_name as a
// first-class field beside metadata (ADR-0005 §1.1, tech design §3.1), and the
// value a heartbeat reports replaces the stored name wholesale after the service
// trims it (tech design §3.2). These cases pin the HTTP face of that contract:
// the field is accepted, the handler passes the value through untouched, and a
// bad field is answered with a 400 whose details name worker_name.
//
// Division of labour with the service layer (internal/app/v3/worker_name_test.go
// :55 and :79): the cleaning rules themselves — trim the ends, keep inner blanks,
// keep a 40-code-point name untruncated — are pinned there, at the boundary that
// owns them. The cases below reuse those shapes as end-to-end fixtures, so this
// file adds the pass-through evidence rather than a second guard on §3.2.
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

// heartbeatOK sends one heartbeat that must answer 204 and returns the name the
// row now holds. The empty body of a 204 is net/http's own doing (WriteHeader
// plus the length fix-up in the transport, which forbids a length on 204), not
// something a test can guard, so the only thing asserted here is the status code
// the endpoint promises.
func (a *apiServer) heartbeatOK(t *testing.T, workerID string, body map[string]any) string {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat %s = %d (%s), want 204", workerID, resp.StatusCode, payload)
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

// TestHeartbeatAcceptsWorkerName is task acceptance 1 (tech design §3.1): a
// heartbeat carrying worker_name is accepted with 204, and the row holds the
// value as the service leaves it — ends trimmed, nothing else changed.
func TestHeartbeatAcceptsWorkerName(t *testing.T) {
	a := newAPIServer(t)

	body := heartbeatBody("w_named")
	body["worker_name"] = "  build-01\t "
	if got := a.heartbeatOK(t, "w_named", body); got != "build-01" {
		t.Errorf("stored worker_name = %q, want %q (surrounding blanks trimmed)", got, "build-01")
	}
}

// TestHeartbeatClearsWorkerNameOnMissingOrBlank is task acceptance 2 (tech
// design §3.2, the storage face of the PRD's "unnamed falls back to the id"
// rule): the field omitted, the empty string and pure whitespace (spaces, tabs,
// newlines) all answer 204 and all leave the empty string behind, because the
// report replaces the name wholesale (ADR-0005 §1.4). Each case starts from a
// named row so "cleared" cannot be confused with "never written".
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

// TestHeartbeatWorkerNameIsNotNormalisedByTheHandler is what this layer can
// prove about the handler: beyond decoding and mapping the decoder error it does
// no processing of its own — it does not fold blanks, does not truncate an
// over-long name and does not rewrite the value. That the trim happens exactly
// once is not observable here (a handler that also trimmed would store the same
// bytes); that claim is pinned at the service boundary, in
// internal/app/v3/worker_name_test.go:55.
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

// TestHeartbeatRejectsUnknownField is task acceptance 3 (tech design §3.1, over
// the decoder every endpoint shares): DisallowUnknownFields stays on here, so a
// misspelt worker_name is a 400 naming the unknown key and never a silently
// ignored field (which would clear the stored name behind the client's back).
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
	// t.Fatalf, not Errorf: the next assertion indexes Details[0], and an empty
	// list must fail readably instead of panicking the whole test binary.
	if len(errBody.Details) != 1 || errBody.Details[0].Field != "worker_nam" {
		t.Fatalf("details = %+v, want one entry with field=worker_nam", errBody.Details)
	}
	if !strings.Contains(errBody.Details[0].Reason, "unknown field") {
		t.Errorf("reason = %q, want it to say the field is unknown", errBody.Details[0].Reason)
	}
	// The refused request must not have touched the row.
	if got := a.storedWorkerName(t, "w_typo"); got != "build-01" {
		t.Errorf("stored worker_name after the refused heartbeat = %q, want %q untouched", got, "build-01")
	}
}

// TestHeartbeatRejectsWorkerNameTypeErrors is task acceptance 4 (tech design
// §3.1): the field is really decoded, so a number or an array in worker_name is a
// 400 whose details[0].field is worker_name itself — not a generic body error,
// and not a coerced value.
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
			// t.Fatalf for the same reason as the unknown-field case: the reason
			// assertion below indexes Details[0].
			if len(errBody.Details) != 1 || errBody.Details[0].Field != "worker_name" {
				t.Fatalf("details = %+v, want one entry with field=worker_name", errBody.Details)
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
