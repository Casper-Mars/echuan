package api

// Issue #269 card 4/7: the task read surface carries the live worker name.
//
// This file pins the four-state table of tech design §3.4 / §3.5 at the wire,
// where "the key is absent" and "the key is present with an empty value" are two
// different answers. Decoding into v3TaskResponse would fold both into a nil /
// empty pair that no regression could be caught in, so every assertion below
// reads the response body as a raw JSON object.
//
// Division of labour with internal/store/v3/task_worker_name_test.go: the join
// itself — claim, rename, pruned row — is pinned there, at the read path that
// owns it. What is pinned here is what the HTTP layer does with the column: one
// shared taskDTO, which the claim envelope, the list, the inbox and the
// single-card reads all go through, so a follower field added there reaches every
// one of them or none.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// taskObject decodes a task body as a raw object: key presence is the thing
// under test, so the assertions never go through the typed DTO.
func taskObject(t *testing.T, payload []byte) map[string]any {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode task object %s: %v", payload, err)
	}
	return raw
}

// readTaskCard is GET /v1/tasks?id= as a raw object. A card whose node row is
// gone must still answer 200 here — that is one of the rows below, so the
// helper carries the status check itself.
func readTaskCard(t *testing.T, a *apiServer, taskID string) map[string]any {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?id="+taskID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task %s = %d (%s), want 200", taskID, resp.StatusCode, payload)
	}
	return taskObject(t, payload)
}

// listTaskObjects is the list surface as raw objects, so the per-item key check
// stays possible: the list shares v3TaskResponse with the single-card read.
func listTaskObjects(t *testing.T, a *apiServer, query string) []map[string]any {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?"+query, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list tasks %q = %d (%s), want 200", query, resp.StatusCode, payload)
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(payload, &body); err != nil {
		t.Fatalf("decode task list %s: %v", payload, err)
	}
	return body.Items
}

// listedCard finds one card in a list response by id. The harness project opens
// with its own stage card, so a fixture is never alone in the list; these cases
// are about this card, not about how many the list happens to hold.
func listedCard(t *testing.T, items []map[string]any, taskID string) map[string]any {
	t.Helper()
	for _, item := range items {
		if item["task_id"] == taskID {
			return item
		}
	}
	t.Fatalf("card %s missing from the list (%d items)", taskID, len(items))
	return nil
}

// namedHeartbeat registers a node, or renames an already registered one: the
// heartbeat is the only door a name enters the registry through (tech design
// §3.1), and re-sending it is exactly how a rename happens (§3.5).
func namedHeartbeat(t *testing.T, a *apiServer, workerID, name string) {
	t.Helper()
	body := heartbeatBody(workerID)
	body["worker_name"] = name
	a.heartbeatOK(t, workerID, body)
}

// assertNoWorkerKeys is the "neither key appears" row: no key at all, rather than
// a key carrying null or the empty string.
func assertNoWorkerKeys(t *testing.T, raw map[string]any) {
	t.Helper()
	if v, ok := raw["worker_id"]; ok {
		t.Errorf("worker_id = %v, want the key absent", v)
	}
	if v, ok := raw["worker_name"]; ok {
		t.Errorf("worker_name = %v, want the key absent", v)
	}
}

// assertWorkerKey pins one follower key: present with want, or absent when want
// is nil. The nil case is a state of its own ("no name to show"), not a missing
// assertion.
func assertWorkerKey(t *testing.T, raw map[string]any, key string, want *string) {
	t.Helper()
	got, ok := raw[key]
	if want == nil {
		if ok {
			t.Errorf("%s = %v, want the key absent", key, got)
		}
		return
	}
	if !ok {
		t.Fatalf("%s key absent, want %q", key, *want)
	}
	if got != *want {
		t.Errorf("%s = %v, want %q", key, got, *want)
	}
}

// strPtr is a value the assertions above compare a JSON string against.
func strPtr(s string) *string { return &s }

// claimCardObject claims one card of a kind and returns the claimed card id plus
// the task object of the claim envelope — the first surface a client sees, and
// one of the readers that share taskDTO.
func claimCardObject(t *testing.T, a *apiServer, workerID, kind string) (string, map[string]any) {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": workerID, "kind": kind,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("claim %q by %s = %d (%s), want 200", kind, workerID, resp.StatusCode, payload)
	}
	var envelope struct {
		Task map[string]any `json:"task"`
	}
	if err := json.Unmarshal(payload, &envelope); err != nil {
		t.Fatalf("decode claim envelope %s: %v", payload, err)
	}
	id, _ := envelope.Task["task_id"].(string)
	if id == "" {
		t.Fatalf("claim envelope carries no task_id: %s", payload)
	}
	return id, envelope.Task
}

// TestTaskReadOmitsWorkerKeysWithoutHolder covers the two "no holder" rows of the
// table: a card nobody ever claimed, and a card whose lease ended in a terminal
// state (done / failed / cancelled). In all of them neither follower key may
// appear — the field follows the lease, and the lease took worker_id with it.
//
// Every terminal row starts from a named holder and asserts the name is there
// first, so "gone" cannot be confused with "never written".
func TestTaskReadOmitsWorkerKeysWithoutHolder(t *testing.T) {
	t.Run("unclaimed", func(t *testing.T) {
		a := newAPIServer(t)
		projectID := createProject(t, a, "APP", "未领取")
		card := addBusinessCard(t, a, projectID, "dev", "未领取的卡")

		assertNoWorkerKeys(t, readTaskCard(t, a, card.TaskID))

		// The inbox shares taskDTO. The card is ready, so it is listed there; the
		// assertion is about the row, not about an empty page.
		resp, payload := a.do(t, http.MethodGet, "/v1/inbox", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("inbox = %d (%s), want 200", resp.StatusCode, payload)
		}
		var inbox struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(payload, &inbox); err != nil {
			t.Fatalf("decode inbox %s: %v", payload, err)
		}
		var listed bool
		for _, item := range inbox.Items {
			if item["task_id"] != card.TaskID {
				continue
			}
			listed = true
			assertNoWorkerKeys(t, item)
		}
		if !listed {
			t.Fatalf("ready card %s missing from the inbox: %s", card.TaskID, payload)
		}
	})

	t.Run("done", func(t *testing.T) {
		a := newAPIServer(t)
		projectID := createProject(t, a, "APP", "已交付")
		card := addBusinessCard(t, a, projectID, "dev", "已交付的卡")
		namedHeartbeat(t, a, "w_dev", "build-01")
		taskID, claimed := claimCardObject(t, a, "w_dev", "dev")
		if taskID != card.TaskID {
			t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
		}
		assertWorkerKey(t, claimed, "worker_name", strPtr("build-01"))

		materialID := deliverMaterial(t, a, "# 交付\n\n正文")
		leaseID, _ := claimed["lease_id"].(string)
		resp, payload := reportCard(t, a, taskID, strPtr(leaseID), materialID)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("report %s = %d (%s), want 200", taskID, resp.StatusCode, payload)
		}
		// The report answers with the same DTO: the lease is gone by then, so the
		// write surface and the read surface must agree about it.
		assertNoWorkerKeys(t, taskObject(t, payload))

		resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
			"task_id": taskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
		})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("decide %s = %d (%s), want 200", taskID, resp.StatusCode, payload)
		}
		assertNoWorkerKeys(t, taskObject(t, payload))

		raw := readTaskCard(t, a, taskID)
		if raw["status"] != enum.Done.String() {
			t.Fatalf("status = %v, want %q", raw["status"], enum.Done.String())
		}
		// The lease ended on delivery and the name followed it out: the lifecycle
		// is untouched, the card just stops publishing a holder it no longer has.
		assertNoWorkerKeys(t, raw)
	})

	t.Run("failed", func(t *testing.T) {
		a := newAPIServer(t)
		projectID := createProject(t, a, "APP", "失败")
		card := addBusinessCard(t, a, projectID, "dev", "失败的卡")
		namedHeartbeat(t, a, "w_dev", "build-01")
		taskID, claimed := claimCardObject(t, a, "w_dev", "dev")
		if taskID != card.TaskID {
			t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
		}
		assertWorkerKey(t, claimed, "worker_name", strPtr("build-01"))

		if err := a.tasks.Fail(context.Background(), taskID, "boom"); err != nil {
			t.Fatalf("fail %s: %v", taskID, err)
		}

		raw := readTaskCard(t, a, taskID)
		if raw["status"] != enum.Failed.String() {
			t.Fatalf("status = %v, want %q", raw["status"], enum.Failed.String())
		}
		assertNoWorkerKeys(t, raw)
	})

	t.Run("cancelled", func(t *testing.T) {
		a := newAPIServer(t)
		projectID := createProject(t, a, "APP", "取消")
		card := addBusinessCard(t, a, projectID, "dev", "取消的卡")
		namedHeartbeat(t, a, "w_dev", "build-01")
		taskID, claimed := claimCardObject(t, a, "w_dev", "dev")
		if taskID != card.TaskID {
			t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
		}
		assertWorkerKey(t, claimed, "worker_name", strPtr("build-01"))

		if err := a.tasks.Cancel(context.Background(), taskID, "zhang"); err != nil {
			t.Fatalf("cancel %s: %v", taskID, err)
		}

		raw := readTaskCard(t, a, taskID)
		if raw["status"] != enum.Cancelled.String() {
			t.Fatalf("status = %v, want %q", raw["status"], enum.Cancelled.String())
		}
		assertNoWorkerKeys(t, raw)
	})
}

// TestTaskReadCarriesLiveWorkerName is the "leased, node has a name" row: the
// value is the name the node reported, byte for byte — no folding, no
// truncation — and it reaches every surface that shares taskDTO: the claim
// envelope, the single-card read and the list. The neighbouring fields keep their
// meaning while they are at it.
func TestTaskReadCarriesLiveWorkerName(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "租约中节点有名")
	card := addBusinessCard(t, a, projectID, "dev", "有名节点持有")

	// Inner blanks and a 33-code-point tail: a trimming or truncating mapper would
	// answer something else, and the value is what the node reported.
	const name = "build 01 / line-2 / 0123456789abcdef"

	namedHeartbeat(t, a, "w_named", name)
	taskID, claimed := claimCardObject(t, a, "w_named", "dev")
	if taskID != card.TaskID {
		t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
	}

	assertWorkerKey(t, claimed, "worker_id", strPtr("w_named"))
	assertWorkerKey(t, claimed, "worker_name", strPtr(name))
	if claimed["lease_id"] == nil {
		t.Fatalf("claim envelope carries no lease_id: %+v", claimed)
	}

	read := readTaskCard(t, a, taskID)
	assertWorkerKey(t, read, "worker_id", strPtr("w_named"))
	assertWorkerKey(t, read, "worker_name", strPtr(name))
	// The follower field adds a key; it does not reinterpret the card.
	if read["title"] != "有名节点持有" {
		t.Errorf("title = %v, want %q", read["title"], "有名节点持有")
	}
	if read["status"] != enum.InProgress.String() {
		t.Errorf("status = %v, want %q", read["status"], enum.InProgress.String())
	}

	listed := listedCard(t, listTaskObjects(t, a, "project_id="+projectID), taskID)
	assertWorkerKey(t, listed, "worker_id", strPtr("w_named"))
	assertWorkerKey(t, listed, "worker_name", strPtr(name))
}

// TestTaskReadCarriesEmptyWorkerNameForUnnamedHolder is the row the card exists
// for: a holder that reported no name answers worker_id plus worker_name = "",
// not a missing worker_name key. "Unnamed node" and "no node" must stay
// distinguishable on the wire, which is why the field is omitempty on a pointer
// and not on a plain string.
func TestTaskReadCarriesEmptyWorkerNameForUnnamedHolder(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "无名节点")
	card := addBusinessCard(t, a, projectID, "dev", "无名节点持有")

	// registerWorker sends no worker_name field at all, which the registry stores
	// as the empty string (empty means unnamed, ADR-0005 §1.4).
	a.registerWorker(t, "w_anon")
	taskID, claimed := claimCardObject(t, a, "w_anon", "dev")
	if taskID != card.TaskID {
		t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
	}
	assertWorkerKey(t, claimed, "worker_name", strPtr(""))

	raw := readTaskCard(t, a, taskID)
	assertWorkerKey(t, raw, "worker_id", strPtr("w_anon"))
	assertWorkerKey(t, raw, "worker_name", strPtr(""))

	// An explicit empty name keeps the holder in place: the key stays, the value
	// stays empty. That is still not the "no node" answer.
	namedHeartbeat(t, a, "w_anon", "")
	assertWorkerKey(t, readTaskCard(t, a, taskID), "worker_name", strPtr(""))
}

// TestTaskReadOmitsWorkerNameWhenRegistryRowIsGone is the pruned-row row: the
// lease is still stored, the registry row that retention removed is gone, so the
// LEFT JOIN yields NULL. The card must keep reading 200 with worker_id present
// and worker_name absent — a dangling holder is "no name to show", never a 404 /
// 500 and never an empty-string name.
func TestTaskReadOmitsWorkerNameWhenRegistryRowIsGone(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "节点行已清理")
	card := addBusinessCard(t, a, projectID, "dev", "悬挂节点持有")

	namedHeartbeat(t, a, "w_pruned", "build-01")
	taskID, _ := claimCardObject(t, a, "w_pruned", "dev")
	if taskID != card.TaskID {
		t.Fatalf("claimed %s, want %s", taskID, card.TaskID)
	}
	assertWorkerKey(t, readTaskCard(t, a, taskID), "worker_name", strPtr("build-01"))

	// Retention removes the registry row; the lease on tasks is untouched, which is
	// exactly the state the LEFT JOIN has to survive.
	if _, err := a.store.Write().ExecContext(context.Background(),
		`DELETE FROM workers WHERE worker_id = ?`, "w_pruned"); err != nil {
		t.Fatalf("delete worker row: %v", err)
	}

	raw := readTaskCard(t, a, taskID)
	assertWorkerKey(t, raw, "worker_id", strPtr("w_pruned"))
	assertWorkerKey(t, raw, "worker_name", nil)
	if raw["status"] != enum.InProgress.String() {
		t.Errorf("status = %v, want the lease to survive (%q)", raw["status"], enum.InProgress.String())
	}

	listed := listedCard(t, listTaskObjects(t, a, "project_id="+projectID), taskID)
	assertWorkerKey(t, listed, "worker_id", strPtr("w_pruned"))
	assertWorkerKey(t, listed, "worker_name", nil)
}

// TestTaskReadFollowsRenameWithoutReclaim is the live-read row (§3.5): the same
// card, still under the same lease, shows the new name after the node renames
// itself and heartbeats. Nothing was snapshotted into tasks, so no re-claim is
// needed — the unchanged lease id is what proves the card was not claimed again.
func TestTaskReadFollowsRenameWithoutReclaim(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "改名实时读")
	addBusinessCard(t, a, projectID, "dev", "租约中改名")

	namedHeartbeat(t, a, "w_dev", "build-01")
	taskID, claimed := claimCardObject(t, a, "w_dev", "dev")
	before := readTaskCard(t, a, taskID)
	assertWorkerKey(t, before, "worker_name", strPtr("build-01"))

	namedHeartbeat(t, a, "w_dev", "build-02")

	after := readTaskCard(t, a, taskID)
	assertWorkerKey(t, after, "worker_name", strPtr("build-02"))
	assertWorkerKey(t, after, "worker_id", strPtr("w_dev"))
	// Same lease: the card was never claimed again, so the new name comes from the
	// registry read, not from a fresh lease.
	if after["lease_id"] != before["lease_id"] || after["lease_id"] != claimed["lease_id"] {
		t.Errorf("lease_id changed on rename: before=%v after=%v claim=%v",
			before["lease_id"], after["lease_id"], claimed["lease_id"])
	}

	listed := listedCard(t, listTaskObjects(t, a, "project_id="+projectID), taskID)
	assertWorkerKey(t, listed, "worker_name", strPtr("build-02"))
}
