package v3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

const workerColumns = `id, worker_id, metadata_json, worker_name, state, current_task_id,
	current_lease_id, first_seen, last_seen, create_time, update_time`

// UpsertWorker registers a worker or refreshes its metadata, name and last_seen.
// State, current task and lease are owned by the claim/report path and are not
// touched here.
//
// workerName is replaced wholesale, exactly like metadataJSON: a heartbeat is a
// full statement of the node's identity, so a report that omits the name clears
// it instead of merging with the stored one (ADR-0005 §1.1/§1.4). The caller
// (WorkerService.Heartbeat) is the one place that trims it; the store writes
// what it is given, including names longer than the client's 32-character
// budget — the platform never truncates or rejects.
func UpsertWorker(ctx context.Context, s *storedb.Store, workerID, metadataJSON, workerName, now string) error {
	if metadataJSON == "" {
		metadataJSON = "{}"
	}
	_, err := s.Write().ExecContext(ctx, `
		INSERT INTO workers (worker_id, metadata_json, worker_name, state, first_seen, last_seen, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(worker_id) DO UPDATE SET
			metadata_json = excluded.metadata_json,
			worker_name = excluded.worker_name,
			last_seen = excluded.last_seen,
			update_time = excluded.update_time`,
		workerID, metadataJSON, workerName, enum.WorkerIdle, now, now, now, now)
	if err != nil {
		return fmt.Errorf("v3: upsert worker %s: %w", workerID, err)
	}
	return nil
}

// releaseWorkerForTask clears the occupancy of whichever worker points at
// taskPK, inside the caller's transaction. It is the counterpart of the
// ClaimTask projection: every path that takes a task away from a worker (report,
// lease reclaim, cancel, fail, project close) must give the pointer back, or the
// row keeps a current_task_id forever and PruneStaleWorkers can never retire it
// (issue #165 §1).
//
// The statement is conditional on current_task_id, so a stale release cannot
// clear a pointer a worker already moved to another card; ux_workers_current_task
// makes it match at most one row. last_seen is deliberately left alone: cancel,
// fail and project close are operator actions, not worker reports, so refreshing
// last_seen here would keep a dead node looking active for another worker_ttl and
// delay its retention.
func releaseWorkerForTask(ctx context.Context, tx *sql.Tx, taskPK int64, now string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE workers
		   SET state = ?, current_task_id = NULL, current_lease_id = NULL, update_time = ?
		 WHERE current_task_id = ?`,
		enum.WorkerIdle, now, taskPK); err != nil {
		return fmt.Errorf("v3: release worker holding task %d: %w", taskPK, err)
	}
	return nil
}

// GetWorker loads one worker by business id.
//
// The held task's business id (`t_...`) is resolved by the same LEFT JOIN the
// listing uses (Worker.CurrentTaskCode), so the detail endpoint and the list
// agree on occupancy instead of the detail answering null for a busy node
// (issue #165 §2 G1). A dangling pointer (task row gone) stays nil, exactly like
// "no work item".
func GetWorker(ctx context.Context, q storedb.Querier, workerID string) (Worker, error) {
	worker, err := storedb.One[Worker](ctx, q, `
		SELECT `+workerColumnsAliased+`, t.task_id AS current_task_code
		  FROM workers w
		  LEFT JOIN tasks t ON t.id = w.current_task_id
		 WHERE w.worker_id = ?`, workerID)
	if errors.Is(err, sql.ErrNoRows) {
		return Worker{}, fmt.Errorf("%w: %s", ErrWorkerNotFound, workerID)
	}
	if err != nil {
		return Worker{}, fmt.Errorf("v3: get worker %s: %w", workerID, err)
	}
	return worker, nil
}

// SetWorkerKinds replaces a worker's declared capabilities in one transaction.
// Duplicate kinds are ignored; an empty list leaves the worker with no kinds.
func SetWorkerKinds(ctx context.Context, s *storedb.Store, workerID string, kinds []enum.TaskKind) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM worker_kinds WHERE worker_id = ?`, workerID); err != nil {
			return fmt.Errorf("v3: clear worker kinds %s: %w", workerID, err)
		}
		seen := make(map[enum.TaskKind]bool, len(kinds))
		for _, kind := range kinds {
			if !kind.Valid() {
				return fmt.Errorf("v3: invalid kind %d", kind)
			}
			if seen[kind] {
				continue
			}
			seen[kind] = true
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO worker_kinds (worker_id, kind) VALUES (?, ?)`, workerID, kind); err != nil {
				return fmt.Errorf("v3: insert worker kind %s/%s: %w", workerID, kind, err)
			}
		}
		return nil
	})
}

// ListWorkerKinds returns a worker's declared kinds in numeric order.
func ListWorkerKinds(ctx context.Context, q storedb.Querier, workerID string) ([]enum.TaskKind, error) {
	rows, err := storedb.All[struct {
		Kind enum.TaskKind `db:"kind"`
	}](ctx, q, `SELECT kind FROM worker_kinds WHERE worker_id = ? ORDER BY kind ASC`, workerID)
	if err != nil {
		return nil, fmt.Errorf("v3: list worker kinds %s: %w", workerID, err)
	}
	out := make([]enum.TaskKind, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Kind)
	}
	return out, nil
}

// workerColumnsAliased is workerColumns qualified with the `w` alias, for the
// queries that JOIN other tables (bare names would be ambiguous with tasks).
const workerColumnsAliased = `w.id, w.worker_id, w.metadata_json, w.worker_name, w.state, w.current_task_id,
	w.current_lease_id, w.first_seen, w.last_seen, w.create_time, w.update_time`

// ListWorkers lists workers ordered by last_seen descending.
//
// The held task's business id (`t_...`) is resolved by the same statement
// (LEFT JOIN tasks → Worker.CurrentTaskCode), so one listing costs one query no
// matter how many workers it returns — resolving it per worker was an N+1
// (issue #89 C1/E4 review). A dangling pointer (task row gone) yields NULL,
// i.e. the same "no work item" the per-worker lookup used to return, and never
// fails the whole listing.
func ListWorkers(ctx context.Context, q storedb.Querier, limit int) ([]Worker, error) {
	if limit <= 0 {
		limit = 100
	}
	return storedb.All[Worker](ctx, q, `
		SELECT `+workerColumnsAliased+`, t.task_id AS current_task_code
		  FROM workers w
		  LEFT JOIN tasks t ON t.id = w.current_task_id
		 ORDER BY w.last_seen DESC, w.id ASC
		 LIMIT ?`, limit)
}

// ClearStaleWorkerPointers gives back the occupancy of workers whose pointer no
// longer names a live card, returning how many rows were released.
//
// The invariant is "current_task_id names an in_progress task, or it is NULL".
// A pointer that violates it is stale occupancy, and because PruneStaleWorkers
// refuses to delete a row while a pointer is set, such a row would otherwise
// stay listed forever. Two shapes reach it:
//
//   - the task row is gone (hard-deleted outside the API, e.g. a manual DELETE);
//   - the task left in_progress through a path that did not release the worker
//     (rows written before cancel/fail/close learned to release, issue #165 §1).
//
// A worker holding an in_progress task is never touched, however stale its
// last_seen is: current_task_id is the only record of that occupancy. Like
// releaseWorkerForTask, last_seen is not refreshed — the release is a
// reconciliation, not a report, so the row still ages out by retention.
func ClearStaleWorkerPointers(ctx context.Context, s *storedb.Store, now string) (int, error) {
	res, err := s.Write().ExecContext(ctx, `
		UPDATE workers
		   SET state = ?, current_task_id = NULL, current_lease_id = NULL, update_time = ?
		 WHERE current_task_id IS NOT NULL
		   AND NOT EXISTS (
		         SELECT 1 FROM tasks t
		          WHERE t.id = workers.current_task_id AND t.status = ?)`,
		enum.WorkerIdle, now, enum.InProgress)
	if err != nil {
		return 0, fmt.Errorf("v3: clear stale worker pointers: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("v3: clear stale worker pointers rows: %w", err)
	}
	return int(n), nil
}

// PruneStaleWorkers deletes the rows of workers that stopped reporting before
// the retention cutoff and hold no task. `before` is the cutoff itself (now -
// worker_retention), compared strictly: a row whose last_seen equals it stays.
//
// current_task_id is never ignored: the pointer is the only place a worker's
// occupancy lives, so deleting the row while it is set would orphan the task it
// names (issue #163). A node holding a card is therefore pruned only after its
// lease was reclaimed, its report released the pointer, or
// ClearStaleWorkerPointers dropped a pointer that no longer names an in_progress
// task; the sweep runs that reconciliation before this prune, so one pass does
// both (issue #165 §1).
//
// worker_kinds goes with the row in the same transaction: the table has no
// foreign key back to workers, so leaving the rows behind would leak a kind list
// per retired worker id.
func PruneStaleWorkers(ctx context.Context, s *storedb.Store, before string) (int, error) {
	deleted := 0
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			DELETE FROM workers
			 WHERE current_task_id IS NULL
			   AND last_seen < ?`, before)
		if err != nil {
			return fmt.Errorf("v3: prune stale workers: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("v3: prune stale workers rows: %w", err)
		}
		deleted = int(n)
		if deleted == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM worker_kinds
			 WHERE worker_id NOT IN (SELECT worker_id FROM workers)`); err != nil {
			return fmt.Errorf("v3: prune stale worker kinds: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
