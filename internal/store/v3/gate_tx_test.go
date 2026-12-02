package v3

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// The task-creation gate as a reusable transaction kernel (tech design §2, change
// one): CreateBusinessTaskTx runs both decisions of §7.2 — "which stage is open"
// and "is that kind in its whitelist" — on a transaction the caller owns, so the
// card can be created atomically with the change that justifies it.
//
// A wrapper-only implementation cannot satisfy this: these tests call the kernel
// from inside st.Tx and assert what only a real transaction core can show — the
// row is visible inside that transaction, it disappears when the caller aborts,
// and the refusal the kernel reports is the very error the single-create path
// reports.

// TestCreateBusinessTaskTxReusesCallerTransaction pins the ownership contract:
// the kernel writes on the caller's tx (the row is readable there before commit)
// and the lifecycle stays with the caller (the row is readable through the store
// after commit).
func TestCreateBusinessTaskTxReusesCallerTransaction(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	err := st.Tx(ctx, func(tx *sql.Tx) error {
		task, err := CreateBusinessTaskTx(ctx, tx, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_tx_business", Kind: enum.Requirement,
			Title: "需求", MaxAttempts: 3, Now: testNow,
		})
		if err != nil {
			return err
		}
		// The stage assignment is the kernel's answer, not the caller's guess.
		if task.ProjectStage == nil || *task.ProjectStage != "ps_intake" {
			t.Errorf("kernel card stage = %v, want the open stage ps_intake", task.ProjectStage)
		}
		if task.StageKey == nil || *task.StageKey != "intake" {
			t.Errorf("kernel card stage_key = %v, want intake", task.StageKey)
		}
		// Visible inside the caller's transaction: the insert went to tx, not to a
		// connection of its own (which would either commit early or block on the
		// write lock the caller already holds).
		var rows int
		if qerr := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM tasks WHERE task_id = ?`, "t_tx_business").Scan(&rows); qerr != nil {
			return qerr
		}
		if rows != 1 {
			t.Errorf("rows visible inside the caller transaction = %d, want 1", rows)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("kernel inside caller transaction: %v", err)
	}

	// Committed with the caller: the card is an ordinary card of the project.
	stored, err := GetTask(ctx, st.Read(), "t_tx_business")
	if err != nil {
		t.Fatalf("read committed kernel card: %v", err)
	}
	if stored.ProjectStage == nil || *stored.ProjectStage != "ps_intake" {
		t.Errorf("committed card stage = %v, want ps_intake", stored.ProjectStage)
	}
	if got := countStageCards(t, st, "ps_intake", enum.Requirement); got != 1 {
		t.Errorf("requirement cards of ps_intake = %d, want 1", got)
	}
}

// TestCreateBusinessTaskTxRollsBackWithCaller pins the other half of the
// ownership contract: the kernel never commits. A caller that fails after the
// insertion decides the outcome, so nothing the kernel wrote survives.
func TestCreateBusinessTaskTxRollsBackWithCaller(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)
	abort := errors.New("caller aborted after creating the card")

	err := st.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := CreateBusinessTaskTx(ctx, tx, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_tx_rolled_back", Kind: enum.Requirement,
			Title: "需求", MaxAttempts: 3, Now: testNow,
		}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) {
		t.Fatalf("caller transaction = %v, want the caller error %v", err, abort)
	}
	if _, err := GetTask(ctx, st.Read(), "t_tx_rolled_back"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("kernel card after rollback = %v, want it never stored", err)
	}
	if got := countStageCards(t, st, "ps_intake", enum.Requirement); got != 0 {
		t.Errorf("requirement cards of ps_intake after rollback = %d, want 0", got)
	}
}

// TestCreateBusinessTaskTxWhitelistErrorMatchesSingleCreate pins that the
// whitelist decision has exactly one implementation: the kernel and the
// CreateBusinessTask wrapper must refuse the same kind with the same
// *KindNotInStageError — same stage label, same accepted ids in the same order,
// same message text — because both are the same code.
func TestCreateBusinessTaskTxWhitelistErrorMatchesSingleCreate(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)
	// Stage 2 accepts two kinds, so the order of the reported ids is observable;
	// a single-kind stage could not tell a copy from the original.
	markSettled(t, st, "ps_intake")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "阶段编排：方案", Body: "# 编排"},
	}); err != nil {
		t.Fatalf("advance to the solution stage: %v", err)
	}

	// Kernel path: refused inside a caller transaction, and nothing is written.
	kernelErr := st.Tx(ctx, func(tx *sql.Tx) error {
		_, err := CreateBusinessTaskTx(ctx, tx, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_tx_refused", Kind: enum.Dev,
			Title: "实施", MaxAttempts: 3, Now: testNow,
		})
		return err
	})
	var kindErr *KindNotInStageError
	if !errors.As(kernelErr, &kindErr) {
		t.Fatalf("kernel error = %v, want *KindNotInStageError", kernelErr)
	}
	if !errors.Is(kernelErr, ErrKindNotInStage) {
		t.Errorf("kernel error %v does not unwrap to ErrKindNotInStage", kernelErr)
	}
	if kindErr.Kind != enum.Dev {
		t.Errorf("kernel error kind = %s, want dev", kindErr.Kind)
	}
	if kindErr.StageKey != "solution" || kindErr.StageLabel != "方案" {
		t.Errorf("kernel error stage = %s/%s, want solution/方案", kindErr.StageKey, kindErr.StageLabel)
	}
	if want := []int{int(enum.Design), int(enum.Breakdown)}; !reflect.DeepEqual(kindErr.Available, want) {
		t.Errorf("kernel error available ids = %v, want %v (whitelist order)", kindErr.Available, want)
	}
	if _, err := GetTask(ctx, st.Read(), "t_tx_refused"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("refused kernel card = %v, want it never stored", err)
	}

	// Single-create path: the same refusal, from the same code.
	_, wrapperErr := CreateBusinessTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_wrapped_refused", Kind: enum.Dev,
		Title: "实施", MaxAttempts: 3, Now: testNow,
	})
	var wrappedKindErr *KindNotInStageError
	if !errors.As(wrapperErr, &wrappedKindErr) {
		t.Fatalf("single create error = %v, want *KindNotInStageError", wrapperErr)
	}
	if kernelErr.Error() != wrapperErr.Error() {
		t.Errorf("kernel error text = %q, want the single-create text %q",
			kernelErr.Error(), wrapperErr.Error())
	}
	if !reflect.DeepEqual(kindErr.Available, wrappedKindErr.Available) {
		t.Errorf("available ids = %v, want the single-create order %v",
			kindErr.Available, wrappedKindErr.Available)
	}
	if _, err := GetTask(ctx, st.Read(), "t_wrapped_refused"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("refused single-create card = %v, want it never stored", err)
	}
}
