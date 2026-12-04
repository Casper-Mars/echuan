package v3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// Worker name write semantics, asserted at the WorkerService.Heartbeat boundary:
// a heartbeat states the node's name in full, so the stored value is replaced
// wholesale — never merged, never kept when the report omits it (ADR-0005
// §1.1/§1.4). Trimming is the service's single cleaning step; everything else is
// stored verbatim.

// heartbeatNamed sends one heartbeat with name and reads the worker row back.
func heartbeatNamed(t *testing.T, workers *WorkerService, workerID, name string) string {
	t.Helper()
	if err := workers.Heartbeat(context.Background(), workerID, name, "{}", []enum.TaskKind{enum.Dev}); err != nil {
		t.Fatalf("Heartbeat %s %q: %v", workerID, name, err)
	}
	worker, err := workers.Get(context.Background(), workerID)
	if err != nil {
		t.Fatalf("Get %s: %v", workerID, err)
	}
	return worker.WorkerName
}

// TestHeartbeatReplacesWorkerName pins the replacement and the clearing: A → B
// becomes B, and A → (no name) becomes "" instead of keeping A.
func TestHeartbeatReplacesWorkerName(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	workers := NewWorkerService(st).WithClock(func() time.Time { return now })

	if got := heartbeatNamed(t, workers, "w_1", "build-01"); got != "build-01" {
		t.Fatalf("first heartbeat name = %q, want \"build-01\"", got)
	}
	if got := heartbeatNamed(t, workers, "w_1", "build-02"); got != "build-02" {
		t.Errorf("second heartbeat name = %q, want \"build-02\" (replaced, not merged)", got)
	}
	if got := heartbeatNamed(t, workers, "w_1", ""); got != "" {
		t.Errorf("heartbeat without a name = %q, want \"\" (cleared, not kept)", got)
	}
	if got := heartbeatNamed(t, workers, "w_1", "build-03"); got != "build-03" {
		t.Errorf("heartbeat after the clearing one = %q, want \"build-03\"", got)
	}
}

// TestHeartbeatTrimsWorkerNameOnce covers the cleaning table: surrounding blanks
// have no meaning, and a value made only of blanks is "unnamed".
func TestHeartbeatTrimsWorkerNameOnce(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	workers := NewWorkerService(st).WithClock(func() time.Time { return now })

	cases := []struct{ in, want string }{
		{"  cto  ", "cto"},
		{"\t build-01 \n", "build-01"},
		{"   ", ""},
		{"\t\n", ""},
	}
	for _, c := range cases {
		if got := heartbeatNamed(t, workers, "w_trim", c.in); got != c.want {
			t.Errorf("heartbeat %q stored %q, want %q", c.in, got, c.want)
		}
	}
}

// TestHeartbeatKeepsInnerWhitespaceAndLongNames pins what the platform must NOT
// do: fold inner whitespace (that is the front end's display rule, AC8), and
// validate or truncate the length (32 characters is a client startup rule,
// AC7). Both are stored byte for byte.
func TestHeartbeatKeepsInnerWhitespaceAndLongNames(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	workers := NewWorkerService(st).WithClock(func() time.Time { return now })

	long := strings.Repeat("码", 40)
	for _, name := range []string{"build\n01", "a\tb", "multi\r\nline", long} {
		if got := heartbeatNamed(t, workers, "w_verbatim", name); got != name {
			t.Errorf("heartbeat %q stored %q, want it verbatim", name, got)
		}
	}
}

// TestLegacyHeartbeatKeepsStoredWorkerName is the rollback matrix (ADR-0005
// §6.3): a rolled-back binary writes the pre-0005 statement, which never names
// the column, so a stored name freezes instead of disappearing. The statement
// still refreshes metadata and last_seen, which the assertions check so the test
// cannot pass by doing nothing.
func TestLegacyHeartbeatKeepsStoredWorkerName(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	workers := NewWorkerService(st).WithClock(func() time.Time { return now })

	if got := heartbeatNamed(t, workers, "w_rollback", "build-01"); got != "build-01" {
		t.Fatalf("seed name = %q, want \"build-01\"", got)
	}

	legacyUpsert := `INSERT INTO workers (worker_id, metadata_json, state, first_seen, last_seen, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(worker_id) DO UPDATE SET
			metadata_json = excluded.metadata_json,
			last_seen = excluded.last_seen,
			update_time = excluded.update_time`
	later := "2026-11-18T00:10:00.000Z"
	if _, err := st.Write().ExecContext(context.Background(), legacyUpsert,
		"w_rollback", `{"host":"old-binary"}`, enum.WorkerIdle, later, later, later, later); err != nil {
		t.Fatalf("legacy upsert: %v", err)
	}

	worker, err := workers.Get(context.Background(), "w_rollback")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if worker.WorkerName != "build-01" {
		t.Errorf("name after an old-binary heartbeat = %q, want \"build-01\" (frozen, not cleared)", worker.WorkerName)
	}
	if worker.MetadataJSON != `{"host":"old-binary"}` {
		t.Errorf("metadata = %q, want the old binary's value (the statement must have run)",
			worker.MetadataJSON)
	}
	if worker.LastSeen != later {
		t.Errorf("last_seen = %q, want %q (the statement must have run)", worker.LastSeen, later)
	}
}

// TestHeartbeatNameOnlyTouchesName keeps the write path honest: the name column
// is the only thing a rename changes about the row, so state/occupancy/lease
// stay owned by the claim path.
func TestHeartbeatNameOnlyTouchesName(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	workers := NewWorkerService(st).WithClock(func() time.Time { return now })

	if got := heartbeatNamed(t, workers, "w_scope", "build-01"); got != "build-01" {
		t.Fatalf("seed name = %q", got)
	}
	before := mustWorkerRow(t, st, "w_scope")

	if got := heartbeatNamed(t, workers, "w_scope", "build-02"); got != "build-02" {
		t.Fatalf("rename = %q, want \"build-02\"", got)
	}
	after := mustWorkerRow(t, st, "w_scope")

	if before.MetadataJSON != after.MetadataJSON {
		t.Errorf("metadata changed on a rename: %q → %q", before.MetadataJSON, after.MetadataJSON)
	}
	if before.State != after.State || before.CurrentTaskID != nil || after.CurrentTaskID != nil {
		t.Errorf("occupancy changed on a rename: %+v → %+v", before, after)
	}
	if before.FirstSeen != after.FirstSeen {
		t.Errorf("first_seen changed on a heartbeat: %q → %q", before.FirstSeen, after.FirstSeen)
	}
}

// mustWorkerRow reads one worker row straight from the store.
func mustWorkerRow(t *testing.T, st *storedb.Store, workerID string) (worker struct {
	MetadataJSON   string
	State          enum.WorkerState
	CurrentTaskID  *int64
	FirstSeen      string
	CurrentLeaseID *string
}) {
	t.Helper()
	rows, err := st.Read().QueryContext(context.Background(), `
		SELECT metadata_json, state, current_task_id, current_lease_id, first_seen
		  FROM workers WHERE worker_id = ?`, workerID)
	if err != nil {
		t.Fatalf("query worker %s: %v", workerID, err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatalf("worker %s not found", workerID)
	}
	if err := rows.Scan(&worker.MetadataJSON, &worker.State, &worker.CurrentTaskID,
		&worker.CurrentLeaseID, &worker.FirstSeen); err != nil {
		t.Fatalf("scan worker %s: %v", workerID, err)
	}
	return worker
}
