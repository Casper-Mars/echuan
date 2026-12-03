package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// Issue #249: GET /v1/workers (the list form) carries `metadata` on every item.
// The value comes from the one renderer workerMetadata, which the detail form
// shares, so list and detail are equal for the same row by construction — these
// cases lock that in, including the dirty rows a hand-edited database can hold.

// heartbeatWorkerWithMetadata sends a heartbeat that carries an explicit
// metadata document. registerWorker deliberately sends none, which keeps the
// "no metadata reported" branch distinguishable in these tests.
func (a *apiServer) heartbeatWorkerWithMetadata(t *testing.T, workerID string, metadata json.RawMessage) {
	t.Helper()
	body := map[string]any{"worker_id": workerID, "kinds": []string{"dev", "design"}}
	// json.RawMessage is marshalled verbatim, so the test can report exactly the
	// bytes a client would (nested objects, numbers, whatever the fixture says).
	body["metadata"] = metadata
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", body)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat %s = %d (%s)", workerID, resp.StatusCode, payload)
	}
}

// setWorkerMetadata rewrites workers.metadata_json behind the API's back, which
// is the only way to reach the dirty-row branches (the heartbeat path always
// stores what the client sent).
func (a *apiServer) setWorkerMetadata(t *testing.T, workerID, metadataJSON string) {
	t.Helper()
	if _, err := a.store.Write().ExecContext(context.Background(),
		`UPDATE workers SET metadata_json = ? WHERE worker_id = ?`, metadataJSON, workerID); err != nil {
		t.Fatalf("update metadata_json %s: %v", workerID, err)
	}
}

// listWorkerItemsRaw returns the list items as raw key→bytes maps, so a case can
// assert both "the key exists" and "the bytes are these" without going through a
// typed struct (a typed decode cannot tell a missing key from a null value).
func (a *apiServer) listWorkerItemsRaw(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/workers", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list workers = %d (%s), want 200", resp.StatusCode, payload)
	}
	var body struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("decode list body: %v (%s)", err, payload)
	}
	return body.Items
}

// rawWorkerField finds one worker's field bytes in a raw item list.
func rawWorkerField(t *testing.T, items []map[string]json.RawMessage, workerID, field string) json.RawMessage {
	t.Helper()
	for _, item := range items {
		if string(item["worker_id"]) != quoteJSON(workerID) {
			continue
		}
		raw, ok := item[field]
		if !ok {
			t.Fatalf("list item %s has no %q key: %v", workerID, field, item)
		}
		return raw
	}
	t.Fatalf("worker %s not in list %v", workerID, items)
	return nil
}

func quoteJSON(s string) string {
	raw, err := json.Marshal(s)
	if err != nil {
		return s
	}
	return string(raw)
}

// TestWorkerListCarriesMetadata is fact 1: a metadata document reported by a
// heartbeat comes back on the list item unchanged (same object, not a string,
// not a re-serialized shadow).
func TestWorkerListCarriesMetadata(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	a.heartbeatWorkerWithMetadata(t, "w_meta", json.RawMessage(`{"host":"mac","os":"linux"}`))

	raw := rawWorkerField(t, a.listWorkerItemsRaw(t), "w_meta", "metadata")

	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("metadata = %s, want a JSON object: %v", raw, err)
	}
	want := map[string]string{"host": "mac", "os": "linux"}
	if len(got) != len(want) || got["host"] != want["host"] || got["os"] != want["os"] {
		t.Errorf("metadata = %s, want %v", raw, want)
	}
}

// TestWorkerListMetadataDefaultsToEmptyObject is fact 2: a heartbeat without
// metadata (the normal case for registerWorker) yields a {} value on the list
// item, not a missing key — the absence must be visible as a value, because the
// console column renders "no metadata" instead of "field not implemented".
func TestWorkerListMetadataDefaultsToEmptyObject(t *testing.T) {
	a := newAPIServer(t)
	a.registerWorker(t, "w_plain")

	raw := rawWorkerField(t, a.listWorkerItemsRaw(t), "w_plain", "metadata")
	if string(raw) != "{}" {
		t.Errorf("metadata = %s, want {}", raw)
	}
}

// TestWorkerListMetadataDirtyDegrades is fact 3: an empty string or invalid
// JSON in the column degrades to {} and the page stays 200. A 500 here would
// take down every other row for one bad row.
func TestWorkerListMetadataDirtyDegrades(t *testing.T) {
	for _, dirty := range []string{"", "{bad", "   "} {
		a := newAPIServer(t)
		a.registerWorker(t, "w_dirty")
		a.setWorkerMetadata(t, "w_dirty", dirty)

		raw := rawWorkerField(t, a.listWorkerItemsRaw(t), "w_dirty", "metadata")
		if string(raw) != "{}" {
			t.Errorf("metadata_json = %q → list metadata = %s, want {} (status must stay 200)", dirty, raw)
		}
	}
}

// TestWorkerListMetadataPassesNonObject is fact 4: legal-but-non-object JSON is
// passed through verbatim. The heartbeat path accepts it (json.RawMessage in,
// no shape check on write) and reshaping it on read would narrow the detail
// contract that already shipped — so this test pins "do not tidy it up".
func TestWorkerListMetadataPassesNonObject(t *testing.T) {
	a := newAPIServer(t)
	a.registerWorker(t, "w_array")
	a.setWorkerMetadata(t, "w_array", "[1,2]")

	got := string(rawWorkerField(t, a.listWorkerItemsRaw(t), "w_array", "metadata"))
	if got != "[1,2]" {
		t.Errorf("metadata = %s, want the stored array [1,2]", got)
	}
}

// TestWorkerListAndDetailMetadataAgree is fact 5 and the structural lock: the
// same row read through the list and through ?id= must carry byte-identical
// metadata. It is a regression lock on "one renderer, two shapes" — if someone
// re-adds a second declaration, this case is the one that fails.
func TestWorkerListAndDetailMetadataAgree(t *testing.T) {
	a := newAPIServer(t)
	a.heartbeatWorkerWithMetadata(t, "w_nested",
		json.RawMessage(`{"host":"race-box","agent_version":"0.6.0","labels":{"env":"staging","team":"platform"}}`))
	a.registerWorker(t, "w_empty")
	a.registerWorker(t, "w_dirty")
	a.setWorkerMetadata(t, "w_dirty", "{bad")

	items := a.listWorkerItemsRaw(t)
	for _, workerID := range []string{"w_nested", "w_empty", "w_dirty"} {
		listRaw := string(rawWorkerField(t, items, workerID, "metadata"))

		resp, payload := a.do(t, http.MethodGet, "/v1/workers?id="+workerID, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("detail %s = %d (%s)", workerID, resp.StatusCode, payload)
		}
		detailRaw := string(decodeRaw(t, payload)["metadata"])
		if listRaw != detailRaw {
			t.Errorf("%s metadata: list = %s, detail = %s, want identical bytes", workerID, listRaw, detailRaw)
		}
	}
}
