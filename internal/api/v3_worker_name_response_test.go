package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"
)

// Issue #269 card 3/7: GET /v1/workers serves the node's name on both shapes —
// the list item and the ?id= detail (ADR-0005 §1.1, tech design §3.3). The
// contract has three parts, one case each:
//
//   - the key is always there: an unnamed node answers "" instead of dropping
//     worker_name, so a client cannot mistake an older platform for an unnamed
//     node;
//   - the value is not processed at this layer: a 40-code-point name, an inner
//     newline and an inner tab come back exactly as stored. The trim lives in
//     the heartbeat write path (§3.2); folding and truncation are the front
//     end's single job (AC8);
//   - list and detail carry the same bytes for the same row, because the field
//     is declared once on v3WorkerResponse and rendered once in workerDTO.
//
// The input face — the field accepted, the missing/blank rules, the type errors
// — is pinned one card earlier in v3_worker_name_api_test.go. These cases start
// below it and read the two responses a client actually receives.
//
// workerDetailKeys in v3_worker_detail_test.go is issue #249's field set for the
// detail object and is deliberately not extended here: that case also guards
// presence / kinds / occupancy, which this card must not touch. Detail key
// presence for worker_name, and its byte equality with the list, are asserted
// below instead.

// heartbeatWorkerWithName reports one node: the kinds every other case uses, the
// name, and optionally a metadata document (nil = report none, the "no metadata"
// branch v3_worker_metadata_test.go also exercises).
func (a *apiServer) heartbeatWorkerWithName(t *testing.T, workerID, name string, metadata json.RawMessage) {
	t.Helper()
	body := map[string]any{"worker_id": workerID, "kinds": []string{"dev"}}
	body["worker_name"] = name
	if metadata != nil {
		body["metadata"] = metadata
	}
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat %s = %d (%s), want 204", workerID, resp.StatusCode, payload)
	}
}

// detailWorkerField returns one field of GET /v1/workers?id=<workerID> as raw
// bytes. Raw rather than typed for the same reason as rawWorkerField: a decode
// into string reads a missing key and an empty value identically.
func (a *apiServer) detailWorkerField(t *testing.T, workerID, field string) json.RawMessage {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/workers?id="+workerID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("detail %s = %d (%s), want 200", workerID, resp.StatusCode, payload)
	}
	raw, ok := decodeRaw(t, payload)[field]
	if !ok {
		t.Fatalf("detail %s has no %q key: %s", workerID, field, payload)
	}
	return raw
}

// servedNames returns the raw worker_name of one row from both public shapes, so
// a case can assert on each separately instead of trusting the one it happened to
// read. The list is fetched once per call: the point is "what a client sees now",
// not a cached page.
func servedNames(t *testing.T, a *apiServer, workerID string) (list, detail string) {
	t.Helper()
	items := a.listWorkerItemsRaw(t)
	return string(rawWorkerField(t, items, workerID, "worker_name")),
		string(a.detailWorkerField(t, workerID, "worker_name"))
}

// assertServedName checks both shapes answer exactly want (raw bytes compared
// against the JSON encoding of want, so escaping is part of the assertion).
func assertServedName(t *testing.T, a *apiServer, workerID, want string) {
	t.Helper()
	list, detail := servedNames(t, a, workerID)
	if list != quoteJSON(want) {
		t.Errorf("list worker_name = %s, want %s", list, quoteJSON(want))
	}
	if detail != quoteJSON(want) {
		t.Errorf("detail worker_name = %s, want %s", detail, quoteJSON(want))
	}
}

// TestWorkerListCarriesWorkerNameKey is card acceptance 1: every list item has a
// top-level worker_name — the unnamed node answers "" rather than dropping the
// key, the named node answers its name.
func TestWorkerListCarriesWorkerNameKey(t *testing.T) {
	a := newAPIServer(t)
	// registerWorker heartbeats without worker_name, which is how a client that
	// never configured a name enters the registry.
	a.registerWorker(t, "w_unnamed")
	a.heartbeatWorkerWithName(t, "w_named", "build-01", nil)

	items := a.listWorkerItemsRaw(t)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	// The key check runs over every item, so the unnamed row cannot be the one a
	// "skip empty values" implementation drops.
	for _, item := range items {
		if _, ok := item["worker_name"]; !ok {
			t.Errorf("list item %s has no worker_name key: %v", item["worker_id"], item)
		}
	}
	if got := string(rawWorkerField(t, items, "w_unnamed", "worker_name")); got != "\"\"" {
		t.Errorf("unnamed worker_name = %s, want \"\" (key present, value empty)", got)
	}
	if got := string(rawWorkerField(t, items, "w_named", "worker_name")); got != quoteJSON("build-01") {
		t.Errorf("named worker_name = %s, want %s", got, quoteJSON("build-01"))
	}
}

// TestWorkerDetailCarriesWorkerNameKey is card acceptance 2, key half: the
// detail object has the same top-level key with the same "unnamed = empty
// string, never absent" rule. The byte-equality half is the next case.
func TestWorkerDetailCarriesWorkerNameKey(t *testing.T) {
	a := newAPIServer(t)
	a.registerWorker(t, "w_unnamed")
	a.heartbeatWorkerWithName(t, "w_named", "build-01", nil)

	if got := string(a.detailWorkerField(t, "w_unnamed", "worker_name")); got != "\"\"" {
		t.Errorf("unnamed detail worker_name = %s, want \"\"", got)
	}
	if got := string(a.detailWorkerField(t, "w_named", "worker_name")); got != quoteJSON("build-01") {
		t.Errorf("named detail worker_name = %s, want %s", got, quoteJSON("build-01"))
	}
}

// TestWorkerListAndDetailWorkerNameAgree is card acceptance 2, equality half, and
// the structural lock: one row read through the list and through ?id= must carry
// byte-identical worker_name. It is a regression lock on "one declaration, one
// renderer" — re-declaring the field on v3WorkerDetailResponse would compile and
// then drift here.
func TestWorkerListAndDetailWorkerNameAgree(t *testing.T) {
	a := newAPIServer(t)
	// 40 code points and inner control characters are the shapes the two shapes
	// could disagree on if either of them encoded or sanitized the value.
	long := strings.Repeat("名", 40)
	for _, tc := range []struct{ workerID, name string }{
		{"w_unnamed", ""},
		{"w_named", "build-01"},
		{"w_long", long},
		{"w_multiline", "build\nline-2\tend"},
	} {
		a.heartbeatWorkerWithName(t, tc.workerID, tc.name, nil)
	}

	items := a.listWorkerItemsRaw(t)
	for _, workerID := range []string{"w_unnamed", "w_named", "w_long", "w_multiline"} {
		listRaw := string(rawWorkerField(t, items, workerID, "worker_name"))
		detailRaw := string(a.detailWorkerField(t, workerID, "worker_name"))
		if listRaw != detailRaw {
			t.Errorf("%s worker_name: list = %s, detail = %s, want identical bytes", workerID, listRaw, detailRaw)
		}
	}
}

// TestWorkerNameIsServedUntouched is card acceptance 3: the interface layer does
// no value processing. A 40-code-point name keeps all 40 (the 32 budget is the
// client's startup check, never a server truncation), and a name with an inner
// newline and tab keeps both — no folding, no trimming, no ellipsis. Both shapes
// are asserted, because "one shape starts tidying it up" is exactly the failure
// this pins.
func TestWorkerNameIsServedUntouched(t *testing.T) {
	a := newAPIServer(t)

	// 40 runes, 120 bytes: past the client's 32-code-point budget, so a byte- or
	// rune-based truncation anywhere on the path shows up in the count.
	long := strings.Repeat("界", 40)
	if got := utf8.RuneCountInString(long); got != 40 {
		t.Fatalf("fixture is %d code points, want 40", got)
	}
	cases := []struct{ workerID, name string }{
		{"w_long", long},
		{"w_multiline", "build\n01\tline"},
		{"w_tabbed", "a\tb"},
	}
	for _, tc := range cases {
		a.heartbeatWorkerWithName(t, tc.workerID, tc.name, nil)
	}

	for _, tc := range cases {
		list, detail := servedNames(t, a, tc.workerID)
		for _, got := range []struct{ shape, value string }{{"list", list}, {"detail", detail}} {
			var value string
			if err := json.Unmarshal([]byte(got.value), &value); err != nil {
				t.Fatalf("%s worker_name = %s, want a JSON string: %v", got.shape, got.value, err)
			}
			if value != tc.name {
				t.Errorf("%s worker_name = %q, want %q verbatim (no truncation, no folding, no trim)",
					got.shape, value, tc.name)
			}
			if utf8.RuneCountInString(value) != utf8.RuneCountInString(tc.name) {
				t.Errorf("%s worker_name has %d code points, want %d",
					got.shape, utf8.RuneCountInString(value), utf8.RuneCountInString(tc.name))
			}
		}
	}
}

// TestWorkerNameFollowsTheLatestHeartbeat is card acceptance 4 (AC4): the name is
// read live from the row, never snapshotted, so a rename shows on both shapes
// immediately — no restart, no cache flush.
func TestWorkerNameFollowsTheLatestHeartbeat(t *testing.T) {
	a := newAPIServer(t)

	a.heartbeatWorkerWithName(t, "w_rename", "build-01", nil)
	assertServedName(t, a, "w_rename", "build-01")

	a.heartbeatWorkerWithName(t, "w_rename", "build-02", nil)
	assertServedName(t, a, "w_rename", "build-02")
}

// TestWorkerNameSurvivesMetadataOnlyHeartbeat is card acceptance 5 (AC5): a
// heartbeat that only changes metadata leaves the name alone. The metadata
// assertion is what keeps the case falsifiable — without it the second heartbeat
// could have been dropped entirely and the name assertion would still pass.
func TestWorkerNameSurvivesMetadataOnlyHeartbeat(t *testing.T) {
	a := newAPIServer(t)

	a.heartbeatWorkerWithName(t, "w_meta", "build-01", json.RawMessage("{\"host\":\"mac\",\"os\":\"linux\"}"))
	a.heartbeatWorkerWithName(t, "w_meta", "build-01", json.RawMessage("{\"os\":\"linux\"}"))

	assertServedName(t, a, "w_meta", "build-01")
	if got := string(a.detailWorkerField(t, "w_meta", "metadata")); got != "{\"os\":\"linux\"}" {
		t.Errorf("metadata = %s, want {\"os\":\"linux\"} (the second heartbeat must have landed)", got)
	}
}

// TestWorkerNameIsIndependentOfMetadata is card acceptance 6 (AC6): the name is a
// first-class field, never a key inside metadata. Both directions:
//
//   - a client that still puts a name inside metadata gets that document rendered
//     verbatim (the metadata rules are unchanged), while the served name comes
//     from worker_name — there is no fallback path that reads metadata.name;
//   - a node that reports no metadata keeps {} and still has a name, so the name
//     is not carried by the metadata document.
func TestWorkerNameIsIndependentOfMetadata(t *testing.T) {
	a := newAPIServer(t)

	a.heartbeatWorkerWithName(t, "w_legacy", "build-01", json.RawMessage("{\"host\":\"mac\",\"name\":\"legacy\"}"))
	assertServedName(t, a, "w_legacy", "build-01")
	items := a.listWorkerItemsRaw(t)
	// metadata is passed through as reported, "name" key included: this endpoint
	// neither tidies the client's document nor reads the name out of it.
	for _, got := range []struct{ shape, value string }{
		{"list", string(rawWorkerField(t, items, "w_legacy", "metadata"))},
		{"detail", string(a.detailWorkerField(t, "w_legacy", "metadata"))},
	} {
		if got.value != "{\"host\":\"mac\",\"name\":\"legacy\"}" {
			t.Errorf("%s metadata = %s, want the reported document verbatim", got.shape, got.value)
		}
	}

	a.heartbeatWorkerWithName(t, "w_bare", "build-02", nil)
	assertServedName(t, a, "w_bare", "build-02")
	items = a.listWorkerItemsRaw(t)
	if got := string(rawWorkerField(t, items, "w_bare", "metadata")); got != "{}" {
		t.Errorf("metadata of a node that reported none = %s, want {}", got)
	}
}
