package v3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// ErrTaskHasDependents blocks deleting a task another task still depends on.
var ErrTaskHasDependents = errors.New("v3: task has dependents")

// UpdateTaskContentInput is the write model for editing a task that has not been
// started: pending, ready or in review (a card under review carries no lease
// either).
// Every mutable field is a pointer: nil means "the caller did not send it" and
// the stored column is left alone, so a one-field patch cannot blank the other
// three (B4). A supplied zero value ("", 0) is a real value and does clear the
// column.
type UpdateTaskContentInput struct {
	TaskID        string
	Title         *string
	DescriptionMD *string
	ContextMD     *string
	Priority      *int
	Now           string
}

// UpdateTaskContent edits title/description/context/priority of a task that is
// pending, ready or in review, touching only the supplied fields. update_time
// always moves: the row was written.
//
// A card under review is editable on purpose (issue #297): the reviewer may ask
// for a wording fix before deciding, and the fix is not a new delivery — the
// status, the lease-less row and the outputs stay as they are. Started tasks
// (in_progress) and finished ones are immutable: the content of the former is
// already in a worker's hands, the latter are history.
func UpdateTaskContent(ctx context.Context, s *storedb.Store, in UpdateTaskContentInput) (Task, error) {
	var out Task
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		pk, err := resolveTaskPK(ctx, tx, in.TaskID)
		if err != nil {
			return err
		}
		// Column names are internal constants, so building the SET list is a
		// matter of which fields arrived; the values stay parameterised.
		sets := []string{"update_time = ?"}
		args := []any{in.Now}
		if in.Title != nil {
			sets = append(sets, "title = ?")
			args = append(args, *in.Title)
		}
		if in.DescriptionMD != nil {
			sets = append(sets, "description_md = ?")
			args = append(args, *in.DescriptionMD)
		}
		if in.ContextMD != nil {
			sets = append(sets, "context_md = ?")
			args = append(args, *in.ContextMD)
		}
		if in.Priority != nil {
			sets = append(sets, "priority = ?")
			args = append(args, *in.Priority)
		}
		args = append(args, pk, enum.Pending, enum.Ready, enum.InReview)
		res, err := tx.ExecContext(ctx,
			"UPDATE tasks SET "+strings.Join(sets, ", ")+" WHERE id = ? AND status IN (?, ?, ?)",
			args...)
		if err != nil {
			return fmt.Errorf("v3: update task %s: %w", in.TaskID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("v3: update task rows: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: task %s is not pending, ready or in_review", ErrInvalidTransition, in.TaskID)
		}
		out, err = loadTaskTx(ctx, tx, pk)
		return err
	})
	return out, err
}

// DeleteTask removes an unclaimed task and its owned rows. A task another task
// depends on cannot be deleted: the dependency would dangle.
func DeleteTask(ctx context.Context, s *storedb.Store, taskID string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var (
			pk     int64
			status enum.TaskStatus
		)
		if err := tx.QueryRowContext(ctx,
			`SELECT id, status FROM tasks WHERE task_id = ?`, taskID).Scan(&pk, &status); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
			}
			return fmt.Errorf("v3: delete task %s: %w", taskID, err)
		}
		if status != enum.Pending && status != enum.Ready {
			return fmt.Errorf("%w: task %s is %s", ErrInvalidTransition, taskID, status)
		}

		var dependents int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM task_deps WHERE depends_on_task_id = ?`, pk).Scan(&dependents); err != nil {
			return fmt.Errorf("v3: count dependents of %s: %w", taskID, err)
		}
		if dependents > 0 {
			return fmt.Errorf("%w: %s (%d)", ErrTaskHasDependents, taskID, dependents)
		}

		for _, query := range []string{
			`DELETE FROM task_events WHERE task_id = ?`,
			`DELETE FROM attachments WHERE task_id = ?`,
			`DELETE FROM task_deps WHERE task_id = ?`,
		} {
			if _, err := tx.ExecContext(ctx, query, pk); err != nil {
				return fmt.Errorf("v3: delete task %s child rows: %w", taskID, err)
			}
		}
		// gate_decisions references tasks(task_id), so remove those by string.
		if _, err := tx.ExecContext(ctx, `DELETE FROM gate_decisions WHERE task_id = ?`, taskID); err != nil {
			return fmt.Errorf("v3: delete decisions of %s: %w", taskID, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, pk); err != nil {
			return fmt.Errorf("v3: delete task %s: %w", taskID, err)
		}
		return nil
	})
}

// ReportInput is the write model for ReportTaskWithOutput.
type ReportInput struct {
	TaskID string
	// LeaseID is the lease a delivery holds. A resubmission (a report on an
	// in_review card) carries none: the transaction that reached in_review
	// released it, and in_review never holds one.
	LeaseID    string
	MaterialID int64
	Now        string
	// Actor is the identity declared for this call (X-Actor). Only the
	// resubmission writes it, into the reported event's actor column: a card
	// waiting for review has no holder left, so the declaration is the only
	// trace of who handed over the new version. A first delivery keeps the
	// empty actor it has always had — the worker on the row is its author.
	Actor string
	// AfterDone runs inside the transaction of a delivery that closes the card
	// without a review (ReportTaskWithoutReview), after the card is done. The
	// automatic settlement dispatch of issue #250 §3.1 is its one user: the card
	// reaching a terminal state and the settlement of its stage are one fact.
	// The two reviewed reports ignore it — their card is not finished when they
	// return, so there is no terminal state to react to.
	AfterDone func(context.Context, *sql.Tx, Task) error
}

// ReportTaskWithOutput writes the output attachment and moves the task to
// in_review in one transaction. This is the only report path the V3 service
// uses: a report without a deliverable is not a report.
//
// A card that is already in_review takes a **resubmission** instead of a
// delivery (in_review design §4.1): the transaction that reached in_review
// released the lease, so a report carrying no lease is how a new version of the
// output is handed over while the card is under review. It appends one more
// output row, leaves the status where it is, moves update_time and writes a
// reported event marked resubmitted:true. Two things it deliberately does not
// do: it does not add an event type (task_events.event has a CHECK constraint,
// so a new value would be a migration — §6.3 reuses reported + detail_json), and
// it does not touch attempt (attempt only moves on claim, which is the round of
// re-claim/report this branch exists to remove).
//
// A lease on an in_review card stays a refused report, on purpose: an old client
// retrying a delivery with the lease it used to hold must not silently turn into
// a new version of the output.
func ReportTaskWithOutput(ctx context.Context, s *storedb.Store, in ReportInput) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var (
			pk       int64
			status   enum.TaskStatus
			workerID *string
			current  *string
		)
		if err := tx.QueryRowContext(ctx,
			`SELECT id, status, worker_id, lease_id FROM tasks WHERE task_id = ?`, in.TaskID).
			Scan(&pk, &status, &workerID, &current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrTaskNotFound, in.TaskID)
			}
			return fmt.Errorf("v3: report task %s: %w", in.TaskID, err)
		}
		// The status decides which question the lease answers, and it is asked
		// first: in in_review no lease exists, so an empty lease means "hand over
		// the next version" while a non-empty one is the refusal below. An
		// in_progress card with an empty lease is a lost lease, never a
		// resubmission — the two branches must not be reachable from each other.
		if status == enum.InReview && in.LeaseID == "" {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO attachments (task_id, material_id, role, sort_no, create_time)
				VALUES (?, ?, ?, 0, ?)`, pk, in.MaterialID, enum.Output, in.Now); err != nil {
				return fmt.Errorf("v3: attach output %s: %w", in.TaskID, err)
			}
			// Only update_time moves. The status is already in_review and the
			// lease columns are already NULL (the delivery that got here cleared
			// them), so writing them again would be a second opinion about a
			// state this branch must not change (in_review design §4.3).
			if _, err := tx.ExecContext(ctx,
				`UPDATE tasks SET update_time = ? WHERE id = ?`, in.Now, pk); err != nil {
				return fmt.Errorf("v3: resubmit task %s: %w", in.TaskID, err)
			}
			return appendEvent(ctx, tx, pk, enum.EventReported, in.Actor,
				fmt.Sprintf(`{"material_id":%d,"resubmitted":true}`, in.MaterialID), in.Now)
		}
		if status != enum.InProgress || current == nil || *current != in.LeaseID {
			if status == enum.InReview {
				// The message names the in_review rule: the card holds no lease,
				// so a report that carries one is refused rather than treated as
				// a resubmission.
				return fmt.Errorf("%w: task %s is in_review and holds no lease; a resubmission takes no lease_id (in_review never carries one)",
					ErrLeaseLost, in.TaskID)
			}
			return fmt.Errorf("%w: %s", ErrLeaseLost, in.TaskID)
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (task_id, material_id, role, sort_no, create_time)
			VALUES (?, ?, ?, 0, ?)`, pk, in.MaterialID, enum.Output, in.Now); err != nil {
			return fmt.Errorf("v3: attach output %s: %w", in.TaskID, err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			   SET status = ?, lease_id = NULL, lease_until = NULL, worker_id = NULL, update_time = ?
			 WHERE id = ?`, enum.InReview, in.Now, pk); err != nil {
			return fmt.Errorf("v3: report task %s: %w", in.TaskID, err)
		}
		if workerID != nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE workers
				   SET state = ?, current_task_id = NULL, current_lease_id = NULL, last_seen = ?, update_time = ?
				 WHERE worker_id = ? AND current_task_id = ?`,
				enum.WorkerIdle, in.Now, in.Now, *workerID, pk); err != nil {
				return fmt.Errorf("v3: release worker %s: %w", *workerID, err)
			}
		}
		return appendEvent(ctx, tx, pk, enum.EventReported, "",
			fmt.Sprintf(`{"material_id":%d}`, in.MaterialID), in.Now)
	})
}

// ReportTaskWithoutReview writes the output attachment and closes the task in one
// transaction: the kind is configured with skipReview, so the delivery needs no
// gate decision and the card goes straight to done (§6.4 of the #209 design).
//
// Two things are deliberately absent. No gate_decisions row: nobody decided, and a
// review record would claim otherwise. No promoteDependents call either: promotion
// belongs to an approval that *is* an acceptance, while closing a no-review card is
// an action on that card alone — a downstream card waiting for it still waits for
// whatever its stage review decides.
func ReportTaskWithoutReview(ctx context.Context, s *storedb.Store, in ReportInput) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var (
			pk       int64
			status   enum.TaskStatus
			workerID *string
			current  *string
		)
		if err := tx.QueryRowContext(ctx,
			`SELECT id, status, worker_id, lease_id FROM tasks WHERE task_id = ?`, in.TaskID).
			Scan(&pk, &status, &workerID, &current); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrTaskNotFound, in.TaskID)
			}
			return fmt.Errorf("v3: report task %s: %w", in.TaskID, err)
		}
		if status != enum.InProgress || current == nil || *current != in.LeaseID {
			return fmt.Errorf("%w: %s", ErrLeaseLost, in.TaskID)
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (task_id, material_id, role, sort_no, create_time)
			VALUES (?, ?, ?, 0, ?)`, pk, in.MaterialID, enum.Output, in.Now); err != nil {
			return fmt.Errorf("v3: attach output %s: %w", in.TaskID, err)
		}

		if _, err := tx.ExecContext(ctx, `
			UPDATE tasks
			   SET status = ?, lease_id = NULL, lease_until = NULL, worker_id = NULL, update_time = ?
			 WHERE id = ?`, enum.Done, in.Now, pk); err != nil {
			return fmt.Errorf("v3: close task %s: %w", in.TaskID, err)
		}
		if workerID != nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE workers
				   SET state = ?, current_task_id = NULL, current_lease_id = NULL, last_seen = ?, update_time = ?
				 WHERE worker_id = ? AND current_task_id = ?`,
				enum.WorkerIdle, in.Now, in.Now, *workerID, pk); err != nil {
				return fmt.Errorf("v3: release worker %s: %w", *workerID, err)
			}
		}
		if err := appendEvent(ctx, tx, pk, enum.EventReported, "",
			fmt.Sprintf(`{"material_id":%d,"skip_review":true}`, in.MaterialID), in.Now); err != nil {
			return err
		}
		if in.AfterDone == nil {
			return nil
		}
		task, err := loadTaskTx(ctx, tx, pk)
		if err != nil {
			return err
		}
		return in.AfterDone(ctx, tx, task)
	})
}

// ReclaimExpired returns expired in-progress tasks to the pool: ready when
// attempts remain, failed when the budget is exhausted.
func ReclaimExpired(ctx context.Context, s *storedb.Store, now string) (int, error) {
	reclaimed := 0
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT id, attempt, max_attempts, worker_id
			  FROM tasks
			 WHERE status = ? AND lease_until IS NOT NULL AND lease_until < ?`,
			enum.InProgress, now)
		if err != nil {
			return fmt.Errorf("v3: list expired leases: %w", err)
		}
		type expired struct {
			pk          int64
			attempt     int
			maxAttempts int
			workerID    *string
		}
		var items []expired
		for rows.Next() {
			var item expired
			if err := rows.Scan(&item.pk, &item.attempt, &item.maxAttempts, &item.workerID); err != nil {
				rows.Close()
				return fmt.Errorf("v3: scan expired lease: %w", err)
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("v3: iterate expired leases: %w", err)
		}
		rows.Close()

		for _, item := range items {
			next := enum.Ready
			event := enum.EventReset
			if item.attempt >= item.maxAttempts {
				next = enum.Failed
				event = enum.EventFailed
			}
			if _, err := tx.ExecContext(ctx, `
				UPDATE tasks
				   SET status = ?, lease_id = NULL, lease_until = NULL, worker_id = NULL,
				       reason = 'lease expired', update_time = ?
				 WHERE id = ?`,
				next, now, item.pk); err != nil {
				return fmt.Errorf("v3: reclaim task %d: %w", item.pk, err)
			}
			if item.workerID != nil {
				if _, err := tx.ExecContext(ctx, `
					UPDATE workers
					   SET state = ?, current_task_id = NULL, current_lease_id = NULL, update_time = ?
					 WHERE worker_id = ? AND current_task_id = ?`,
					enum.WorkerIdle, now, *item.workerID, item.pk); err != nil {
					return fmt.Errorf("v3: release worker %s: %w", *item.workerID, err)
				}
			}
			if err := appendEvent(ctx, tx, item.pk, event, "reclaimer",
				`{"reason":"lease expired"}`, now); err != nil {
				return err
			}
			reclaimed++
		}
		return nil
	})
	return reclaimed, err
}
