package v3

import (
	"context"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// The task read surface and the worker name.
//
// All three read paths (GetTask, ListTasks and loadTaskTx behind ClaimTask)
// share taskColumns/taskFrom, so adding the column there covers them at once.
// The name is resolved by a LEFT JOIN and never snapshotted into tasks: a rename
// shows up on the next read, and a card whose registry row is gone still reads.

// seedNamedProjectAndTasks seeds a project with one card per caller-supplied id.
func seedNamedProjectAndTasks(t *testing.T, st *storedb.Store, taskIDs ...string) string {
	t.Helper()
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "名称读取", Now: testNow,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	for _, taskID := range taskIDs {
		if _, err := CreateTask(ctx, st, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: taskID, Kind: enum.Dev, Title: taskID, Now: testNow,
		}); err != nil {
			t.Fatalf("CreateTask %s: %v", taskID, err)
		}
	}
	return project.ProjectID
}

// TestTaskReadsCarryLiveWorkerName walks the whole path: an unnamed holder, a
// rename that needs no re-claim, a card nobody holds, and a holder whose
// registry row was pruned by retention.
func TestTaskReadsCarryLiveWorkerName(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	projectID := seedNamedProjectAndTasks(t, st, "t_held", "t_idle")

	if err := UpsertWorker(ctx, st, "w_dev", "{}", "", testNow); err != nil {
		t.Fatalf("UpsertWorker: %v", err)
	}
	if err := SetWorkerKinds(ctx, st, "w_dev", []enum.TaskKind{enum.Dev}); err != nil {
		t.Fatalf("SetWorkerKinds: %v", err)
	}

	// ClaimTask returns the loadTaskTx projection: the third read path.
	claimed, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Dev, WorkerID: "w_dev", LeaseID: "l_held", Now: testNow, LeaseUntil: testUntil,
	})
	if err != nil {
		t.Fatalf("ClaimTask: %v", err)
	}
	if claimed.WorkerName == nil || *claimed.WorkerName != "" {
		t.Fatalf("claimed worker_name = %v, want a pointer to \"\" (holder with no name)", claimed.WorkerName)
	}

	// The holder reports a name: the card shows it without being re-claimed,
	// because nothing was snapshotted into tasks.
	if err := UpsertWorker(ctx, st, "w_dev", "{}", "build-01", testNow); err != nil {
		t.Fatalf("UpsertWorker with name: %v", err)
	}
	got, err := GetTask(ctx, st.Read(), "t_held")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.WorkerName == nil || *got.WorkerName != "build-01" {
		t.Errorf("GetTask worker_name = %v, want \"build-01\"", got.WorkerName)
	}

	// A card nobody holds has no name to show: NULL, not the empty string.
	idle, err := GetTask(ctx, st.Read(), "t_idle")
	if err != nil {
		t.Fatalf("GetTask idle: %v", err)
	}
	if idle.WorkerName != nil {
		t.Errorf("unclaimed task worker_name = %q, want nil", *idle.WorkerName)
	}

	// ListTasks is the second read path; it agrees with GetTask on both cards.
	tasks, err := ListTasks(ctx, st.Read(), TaskFilter{ProjectID: projectID, Limit: 10})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("tasks = %d, want 2", len(tasks))
	}
	for _, task := range tasks {
		switch task.TaskID {
		case "t_held":
			if task.WorkerName == nil || *task.WorkerName != "build-01" {
				t.Errorf("ListTasks %s worker_name = %v, want \"build-01\"", task.TaskID, task.WorkerName)
			}
		case "t_idle":
			if task.WorkerName != nil {
				t.Errorf("ListTasks %s worker_name = %q, want nil", task.TaskID, *task.WorkerName)
			}
		default:
			t.Errorf("unexpected task %s", task.TaskID)
		}
	}

	// Retention removes the registry row while the lease is still stored: the
	// card must keep rendering (LEFT JOIN), with no name to show.
	if _, err := st.Write().ExecContext(ctx,
		`DELETE FROM workers WHERE worker_id = 'w_dev'`); err != nil {
		t.Fatalf("delete worker row: %v", err)
	}
	orphaned, err := GetTask(ctx, st.Read(), "t_held")
	if err != nil {
		t.Fatalf("GetTask after prune: %v", err)
	}
	if orphaned.WorkerName != nil {
		t.Errorf("pruned holder worker_name = %q, want nil", *orphaned.WorkerName)
	}
	if orphaned.WorkerID == nil || *orphaned.WorkerID != "w_dev" {
		t.Errorf("worker_id = %v, want the lease's id to survive", orphaned.WorkerID)
	}
}

// TestWorkerReadsCarryName covers the other two surfaces of the same column:
// the listing and the detail must both select it.
func TestWorkerReadsCarryName(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	if err := UpsertWorker(ctx, st, "w_named", "{}", "build-01", testNow); err != nil {
		t.Fatalf("UpsertWorker: %v", err)
	}
	if err := UpsertWorker(ctx, st, "w_anon", "{}", "", testNow); err != nil {
		t.Fatalf("UpsertWorker anon: %v", err)
	}

	detail, err := GetWorker(ctx, st.Read(), "w_named")
	if err != nil {
		t.Fatalf("GetWorker: %v", err)
	}
	if detail.WorkerName != "build-01" {
		t.Errorf("GetWorker worker_name = %q, want \"build-01\"", detail.WorkerName)
	}

	list, err := ListWorkers(ctx, st.Read(), 10)
	if err != nil {
		t.Fatalf("ListWorkers: %v", err)
	}
	names := make(map[string]string, len(list))
	for _, worker := range list {
		names[worker.WorkerID] = worker.WorkerName
	}
	want := map[string]string{"w_named": "build-01", "w_anon": ""}
	for workerID, name := range want {
		got, ok := names[workerID]
		if !ok {
			t.Fatalf("ListWorkers missing %s", workerID)
		}
		if got != name {
			t.Errorf("ListWorkers %s worker_name = %q, want %q", workerID, got, name)
		}
	}
}
