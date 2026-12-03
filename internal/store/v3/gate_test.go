package v3

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// The stage gate at the persistence layer (tech design flow-stage-refactor-195
// §7.3-§7.9): the transitions are conditional, the platform cards are created in
// the same transaction as the transition that justifies them, and a settlement
// either lands completely or not at all.

// gateProjectWithStages seeds one project with the three-stage sequence and the
// orchestration card stage 1 opens with.
func gateProjectWithStages(t *testing.T, st *storedb.Store) Project {
	t.Helper()
	ctx := context.Background()
	seedProduct(t, st, "GATE")
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "GATE", Name: "闸门", Actor: "zhang", Now: testNow,
		Stages:   stageRows(),
		OpenCard: &PlatformCard{TaskID: "t_orch_intake", Title: "阶段编排：立项", Body: "# 编排"},
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return project
}

// markSettled writes a settlement result straight into the stage row: the
// transition tests care about the state the gate reads (settled_at, the delivered
// settlement card), not about how the delivery got there — that path has its own
// test below.
func markSettled(t *testing.T, st *storedb.Store, stageID string) {
	t.Helper()
	if _, err := st.Write().ExecContext(context.Background(), `
		UPDATE project_stages
		   SET handoff_md = ?, settled_at = ?, settled_by = ?, issues_json = ?
		 WHERE stage_id = ?`, "交接事项", testNow, "zhang", "[]", stageID); err != nil {
		t.Fatalf("mark stage %s settled: %v", stageID, err)
	}
}

func stageByID(t *testing.T, st *storedb.Store, stageID string) ProjectStage {
	t.Helper()
	stage, err := GetProjectStage(context.Background(), st.Read(), stageID)
	if err != nil {
		t.Fatalf("get stage %s: %v", stageID, err)
	}
	return stage
}

// countStageCards counts the cards of one kind in one stage.
func countStageCards(t *testing.T, st *storedb.Store, stageID string, kind enum.TaskKind) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
		 WHERE ps.stage_id = ? AND t.kind = ?`, stageID, int(kind)).Scan(&n); err != nil {
		t.Fatalf("count cards of stage %s: %v", stageID, err)
	}
	return n
}

// countProjectCards counts every card the project holds, whatever its stage or
// kind. The closed-project guard is "nothing was created", so its assertions
// compare before and after instead of a hard-coded number.
func countProjectCards(t *testing.T, st *storedb.Store, projectID string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM tasks t JOIN projects p ON p.id = t.project_id
		 WHERE p.project_id = ?`, projectID).Scan(&n); err != nil {
		t.Fatalf("count cards of project %s: %v", projectID, err)
	}
	return n
}

// TestAdvanceStageMovesOneStageOnce pins §7.5 + §6.7: the open stage completes,
// the next one opens with exactly one orchestration card, and a second attempt is
// a stage_not_open conflict rather than a second card.
func TestAdvanceStageMovesOneStageOnce(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)
	markSettled(t, st, "ps_intake")

	result, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "阶段编排：方案", Body: "# 编排"},
	})
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if result.Stage.Status != enum.StageDone || result.Stage.DecidedBy == nil || *result.Stage.DecidedBy != "zhang" {
		t.Errorf("completed stage = %s decided_by=%v, want done by zhang", result.Stage.Status, result.Stage.DecidedBy)
	}
	if result.NextStage == nil || result.NextStage.Status != enum.StageOpen {
		t.Fatalf("next stage = %+v, want the second stage open", result.NextStage)
	}
	if result.CreatedTaskID != "t_orch_solution" {
		t.Errorf("created task = %q, want t_orch_solution", result.CreatedTaskID)
	}
	if got := countStageCards(t, st, "ps_solution", enum.Orchestrate); got != 1 {
		t.Errorf("orchestration cards of the opened stage = %d, want 1", got)
	}

	// The timeline of both stages records what happened (§8.2).
	notes := stageByID(t, st, "ps_intake").NotesJSON
	if !containsAll(notes, "advance", "t_orch_solution") {
		t.Errorf("completed stage notes = %s, want an advance entry naming the new card", notes)
	}
	opened := stageByID(t, st, "ps_solution").NotesJSON
	if !containsAll(opened, "opened", "t_orch_solution") {
		t.Errorf("opened stage notes = %s, want an opened entry naming the card", opened)
	}

	// Second attempt: the conditional UPDATE matches no row, so nothing is created.
	_, err = AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_again", Title: "重复", Body: "x"},
	})
	if !errors.Is(err, ErrStageNotOpen) {
		t.Fatalf("second advance = %v, want ErrStageNotOpen", err)
	}
	if got := countStageCards(t, st, "ps_solution", enum.Orchestrate); got != 1 {
		t.Errorf("orchestration cards after the second advance = %d, want 1", got)
	}
	if _, err := GetTask(ctx, st.Read(), "t_orch_again"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("second card = %v, want it never created", err)
	}
	// Exactly one stage is open (ux_project_stages_open guards it at the schema).
	var open int
	if err := st.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM project_stages WHERE project_id = ? AND status = ?`,
		project.ID, int(enum.StageOpen)).Scan(&open); err != nil {
		t.Fatalf("count open stages: %v", err)
	}
	if open != 1 {
		t.Errorf("open stages = %d, want 1", open)
	}
}

// TestAdvanceStageConcurrent pins the concurrency half of §6.7: two advances both
// try open -> done, exactly one matches a row and exactly one card is created.
func TestAdvanceStageConcurrent(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)
	markSettled(t, st, "ps_intake")

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		success   int
		conflicts int
	)
	start := make(chan struct{})
	for _, taskID := range []string{"t_orch_a", "t_orch_b"} {
		taskID := taskID
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := AdvanceStage(ctx, st, AdvanceInput{
				StageID: "ps_intake", Actor: "zhang", Now: testNow,
				Next: &PlatformCard{TaskID: taskID, Title: "并发", Body: "x"},
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, ErrStageNotOpen):
				conflicts++
			default:
				t.Errorf("advance %s: %v", taskID, err)
			}
		}()
	}
	close(start)
	wg.Wait()

	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d, want exactly one of each", success, conflicts)
	}
	if got := countStageCards(t, st, "ps_solution", enum.Orchestrate); got != 1 {
		t.Errorf("orchestration cards of the opened stage = %d, want 1", got)
	}
}

// TestSettleStageRefusesUnfinishedBusinessCards pins §7.4 step 5 / §7.8: a stage
// with an unfinished business card cannot be settled, and the answer names it.
func TestSettleStageRefusesUnfinishedBusinessCards(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_req", Kind: enum.Requirement,
		ProjectStageID: "ps_intake", Title: "需求", MaxAttempts: 3, Now: testNow,
	}); err != nil {
		t.Fatalf("create business card: %v", err)
	}

	_, err := SettleStage(ctx, st, SettleInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: "t_settle", Title: "结算", Body: "x"},
	})
	if !errors.Is(err, ErrStageHasOpenCards) {
		t.Fatalf("settle = %v, want ErrStageHasOpenCards", err)
	}
	var openCards *OpenCardsError
	if !errors.As(err, &openCards) || len(openCards.TaskIDs) != 1 || openCards.TaskIDs[0] != "t_req" {
		t.Errorf("open cards error = %v, want it to name t_req", err)
	}
	if got := countStageCards(t, st, "ps_intake", enum.Settle); got != 0 {
		t.Errorf("settlement cards = %d, want 0 (the dispatch was refused)", got)
	}
}

// TestSettleStageIsIdempotent pins §6.7: a second dispatch while the first
// settlement is running answers the same card instead of creating another one.
func TestSettleStageIsIdempotent(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)

	first, err := SettleStage(ctx, st, SettleInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: "t_settle_one", Title: "结算", Body: "x"},
	})
	if err != nil || first.Reused {
		t.Fatalf("first settle = %+v (%v), want a new card", first, err)
	}
	second, err := SettleStage(ctx, st, SettleInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: "t_settle_two", Title: "结算", Body: "x"},
	})
	if err != nil {
		t.Fatalf("second settle: %v", err)
	}
	if !second.Reused || second.TaskID != first.TaskID {
		t.Errorf("second settle = %+v, want the running card %s reused", second, first.TaskID)
	}
	if _, err := GetTask(ctx, st.Read(), "t_settle_two"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("second card = %v, want it never created", err)
	}
}

// TestCompleteSettleRollsBackOnWriteFailure pins the transaction boundary of
// §7.4: the stage row, the attachment and the card move together, so a write that
// fails half way leaves the stage untouched and the card in_progress — the agent
// keeps its lease and can deliver again.
func TestCompleteSettleRollsBackOnWriteFailure(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)

	dispatch, err := SettleStage(ctx, st, SettleInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: "t_settle", Title: "结算", Body: "x"},
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	seedWorkerKinds(t, st, "w_settle", testNow, enum.Settle)
	claimed, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Settle, WorkerID: "w_settle", LeaseID: "l_settle",
		Now: testNow, LeaseUntil: testUntil,
	})
	if err != nil {
		t.Fatalf("claim settlement: %v", err)
	}
	if claimed.TaskID != dispatch.TaskID {
		t.Fatalf("claimed %s, want the settlement card %s", claimed.TaskID, dispatch.TaskID)
	}

	// A material id that does not exist trips the attachments foreign key, so the
	// insert fails after the task and the stage were already read: the whole
	// transaction must roll back.
	err = CompleteSettle(ctx, st, SettleReportInput{
		TaskID: dispatch.TaskID, LeaseID: "l_settle", MaterialID: 1 << 40,
		HandoffMD: "交接", IssuesJSON: "[]", Now: testNow,
	})
	if err == nil {
		t.Fatal("CompleteSettle with a dangling material = nil, want the foreign key to fail")
	}

	stage := stageByID(t, st, "ps_intake")
	if stage.SettledAt != nil || stage.HandoffMD != "" || stage.IssuesJSON != "[]" {
		t.Errorf("stage after the failed settlement = settled_at %v handoff %q issues %q, want it untouched",
			stage.SettledAt, stage.HandoffMD, stage.IssuesJSON)
	}
	card, err := GetTask(ctx, st.Read(), dispatch.TaskID)
	if err != nil {
		t.Fatalf("get settlement card: %v", err)
	}
	if card.Status != enum.InProgress || card.LeaseID == nil || *card.LeaseID != "l_settle" {
		t.Errorf("settlement card = %s lease=%v, want it still in_progress with its lease", card.Status, card.LeaseID)
	}
	var attachments int
	if err := st.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM attachments WHERE task_id = ?`, card.ID).Scan(&attachments); err != nil {
		t.Fatalf("count attachments: %v", err)
	}
	if attachments != 0 {
		t.Errorf("attachments = %d, want 0 (the insert rolled back)", attachments)
	}
}

// TestClaimOnlyDispatchesOpenStages pins §6.4 / §7.9: a card of a stage that is
// not open is not dispatchable, while the open stage cards are.
func TestClaimOnlyDispatchesOpenStages(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_design", Kind: enum.Design,
		ProjectStageID: "ps_solution", Title: "方案", MaxAttempts: 3, Now: testNow,
	}); err != nil {
		t.Fatalf("create card of a pending stage: %v", err)
	}
	seedWorkerKinds(t, st, "w1", testNow, enum.Design, enum.Orchestrate)

	if _, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Design, WorkerID: "w1", LeaseID: "l_design", Now: testNow, LeaseUntil: testUntil,
	}); !errors.Is(err, ErrNoWork) {
		t.Fatalf("claim of a pending-stage card = %v, want ErrNoWork", err)
	}

	// The orchestration card of the open stage is dispatchable: the filter is about
	// the stage, not about the kind.
	claimed, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Orchestrate, WorkerID: "w1", LeaseID: "l_orch", Now: testNow, LeaseUntil: testUntil,
	})
	if err != nil {
		t.Fatalf("claim orchestration card: %v", err)
	}
	if claimed.TaskID != "t_orch_intake" {
		t.Errorf("claimed %s, want t_orch_intake", claimed.TaskID)
	}
}

// TestRollbackStageSuspendsDownstream pins §7.6: the target re-opens, every
// downstream stage that had moved goes back to pending, their historical cards are
// untouched, the target gets a rollback card and the downstream timeline records
// who pushed it back.
func TestRollbackStageSuspendsDownstream(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	markSettled(t, st, "ps_intake")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to solution: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_design", Kind: enum.Design,
		ProjectStageID: "ps_solution", Title: "方案", MaxAttempts: 3, Now: testNow,
	}); err != nil {
		t.Fatalf("create card of the open stage: %v", err)
	}
	// It has to be finished before the stage can advance (§7.8); it stays in the
	// stage as the historical record the rollback must not touch.
	claimReportApprove(t, st, "t_design", enum.Design)
	markSettled(t, st, "ps_solution")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_solution", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_delivery", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to delivery: %v", err)
	}

	result, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_intake", Actor: "zhang", Reason: "并发口径不一致", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_back", Title: "回退编排", Body: "回退理由：并发口径不一致"},
	})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if result.Stage.Status != enum.StageOpen || result.CreatedTaskID != "t_orch_back" {
		t.Errorf("rollback result = %s / %q, want the target open with its rollback card",
			result.Stage.Status, result.CreatedTaskID)
	}
	if len(result.Suspended) != 2 {
		t.Fatalf("suspended = %d (%+v), want solution and delivery", len(result.Suspended), result.Suspended)
	}
	for _, stage := range result.Suspended {
		if stage.Status != enum.StagePending {
			t.Errorf("suspended stage %s = %s, want pending", stage.Key, stage.Status)
		}
	}

	// The historical card of the suspended stage is untouched: it is what happened
	// there, and the rollback card lists it for the agent to judge.
	historical, err := GetTask(ctx, st.Read(), "t_design")
	if err != nil {
		t.Fatalf("get historical card: %v", err)
	}
	if historical.Status != enum.Done {
		t.Errorf("historical card status = %s, want done (unchanged by the rollback)", historical.Status)
	}
	if got := countStageCards(t, st, "ps_intake", enum.Orchestrate); got != 2 {
		t.Errorf("orchestration cards of the rollback target = %d, want 2 (initial + rollback)", got)
	}
	// The downstream timeline says who pushed it back (§8.2: from / from_key).
	suspendedNotes := stageByID(t, st, "ps_solution").NotesJSON
	if !containsAll(suspendedNotes, "suspended", "\"from\"", "\"from_key\"", "立项") {
		t.Errorf("suspended stage notes = %s, want a suspended entry naming the rollback target", suspendedNotes)
	}

	// Only a done stage can be rolled back.
	if _, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_delivery", Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_nope", Title: "x", Body: "x"},
	}); !errors.Is(err, ErrStageNotDone) {
		t.Fatalf("rollback to a pending stage = %v, want ErrStageNotDone", err)
	}
}

// ── 关项守卫：已关闭项目拒绝推进 / 回退，且不造卡 (AC-B3) ─────────────────

// TestClosedProjectStageGateRefusesAdvance is AC-B3-1 / AC-B3-2 at the store
// layer: a closed project answers ErrProjectClosed and the guard runs before the
// transaction writes anything — the stage that would have moved stays open, the
// downstream stage stays pending and the card that would have opened it never
// exists.
func TestClosedProjectStageGateRefusesAdvance(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	// Everything an advance needs is in place, so the closed project is the only
	// possible reason for the refusal.
	markSettled(t, st, "ps_intake")
	if err := CloseProject(ctx, st, project.ProjectID, false, "cto", testNow); err != nil {
		t.Fatalf("close project: %v", err)
	}
	cardsBefore := countProjectCards(t, st, project.ProjectID)

	_, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "阶段编排：方案", Body: "# 编排"},
	})
	if !errors.Is(err, ErrProjectClosed) {
		t.Fatalf("advance of a closed project = %v, want ErrProjectClosed", err)
	}
	if got := countProjectCards(t, st, project.ProjectID); got != cardsBefore {
		t.Errorf("cards after the refused advance = %d, want %d (nothing created)", got, cardsBefore)
	}
	if _, err := GetTask(ctx, st.Read(), "t_orch_solution"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("card of the refused advance = %v, want it never created", err)
	}
	if stage := stageByID(t, st, "ps_intake"); stage.Status != enum.StageOpen || stage.SettledAt == nil {
		t.Errorf("stage after the refused advance = %s settled_at=%v, want it untouched",
			stage.Status, stage.SettledAt)
	}
	if stage := stageByID(t, st, "ps_solution"); stage.Status != enum.StagePending {
		t.Errorf("downstream stage after the refused advance = %s, want pending", stage.Status)
	}
}

// TestClosedProjectStageGateRefusesRollback is AC-B3-1 / AC-B3-3 at the store
// layer: a closed project answers ErrProjectClosed and nothing moves — the target
// stays done, the downstream stage stays open and no rollback card is created.
func TestClosedProjectStageGateRefusesRollback(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	// Reach a state a rollback would otherwise accept: the target is done and the
	// downstream stage is open.
	markSettled(t, st, "ps_intake")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to solution: %v", err)
	}
	if err := CloseProject(ctx, st, project.ProjectID, false, "cto", testNow); err != nil {
		t.Fatalf("close project: %v", err)
	}
	cardsBefore := countProjectCards(t, st, project.ProjectID)

	_, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_intake", Actor: "zhang", Reason: "并发口径不一致", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_back", Title: "回退编排", Body: "回退理由：并发口径不一致"},
	})
	if !errors.Is(err, ErrProjectClosed) {
		t.Fatalf("rollback of a closed project = %v, want ErrProjectClosed", err)
	}
	if got := countProjectCards(t, st, project.ProjectID); got != cardsBefore {
		t.Errorf("cards after the refused rollback = %d, want %d (nothing created)", got, cardsBefore)
	}
	if _, err := GetTask(ctx, st.Read(), "t_orch_back"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("rollback card = %v, want it never created", err)
	}
	if stage := stageByID(t, st, "ps_intake"); stage.Status != enum.StageDone {
		t.Errorf("rollback target after the refusal = %s, want it still done", stage.Status)
	}
	if stage := stageByID(t, st, "ps_solution"); stage.Status != enum.StageOpen {
		t.Errorf("downstream stage after the refusal = %s, want it still open", stage.Status)
	}
}

// TestOpenProjectStageGateTransitionsStillSucceed is AC-B3-4: the guard reads the
// project status only. An open project advances and rolls back exactly as before,
// creating its cards.
func TestOpenProjectStageGateTransitionsStillSucceed(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)
	markSettled(t, st, "ps_intake")

	advanced, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "编排", Body: "x"},
	})
	if err != nil {
		t.Fatalf("advance of an open project: %v", err)
	}
	if advanced.NextStage == nil || advanced.CreatedTaskID != "t_orch_solution" {
		t.Fatalf("advance = %+v, want stage 2 open with its card", advanced)
	}

	rolled, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_intake", Actor: "zhang", Reason: "并发口径不一致", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_back", Title: "回退编排", Body: "回退理由：并发口径不一致"},
	})
	if err != nil {
		t.Fatalf("rollback of an open project: %v", err)
	}
	if rolled.Stage.Status != enum.StageOpen || rolled.CreatedTaskID != "t_orch_back" {
		t.Errorf("rollback = %s / %q, want the target open with its card",
			rolled.Stage.Status, rolled.CreatedTaskID)
	}
}

// ── 回退清结算与决策标记 (AC-B1) ──────────────────────────────────────────

// assertStageMarksCleared pins the values a stage row carries after a rollback
// revoked its round: no settlement, no decision, no handed-down text and no issue
// list. A stage that went back to open/pending is "never settled" again (B1).
func assertStageMarksCleared(t *testing.T, stage ProjectStage) {
	t.Helper()
	if stage.SettledAt != nil {
		t.Errorf("stage %s settled_at = %q, want nil (the settlement was revoked)", stage.Key, *stage.SettledAt)
	}
	if stage.SettledBy != nil {
		t.Errorf("stage %s settled_by = %q, want nil", stage.Key, *stage.SettledBy)
	}
	if stage.DecidedBy != nil {
		t.Errorf("stage %s decided_by = %q, want nil", stage.Key, *stage.DecidedBy)
	}
	if stage.DoneAt != nil {
		t.Errorf("stage %s done_at = %q, want nil", stage.Key, *stage.DoneAt)
	}
	if stage.HandoffMD != "" {
		t.Errorf("stage %s handoff_md = %q, want empty (the rolled-back round handed nothing down)", stage.Key, stage.HandoffMD)
	}
	if stage.IssuesJSON != "[]" {
		t.Errorf("stage %s issues_json = %q, want []", stage.Key, stage.IssuesJSON)
	}
}

// settleStageForTest drives one stage through the real settlement path — dispatch,
// claim, deliver — so the stage row carries a delivered result and the stage owns a
// done settlement card. The gate tests need that card: it is what a rollback revokes.
func settleStageForTest(t *testing.T, st *storedb.Store, stageID, settleTaskID, handoff, issuesJSON string) {
	t.Helper()
	ctx := context.Background()
	if _, err := SettleStage(ctx, st, SettleInput{
		StageID: stageID, Actor: "zhang", Now: testNow,
		Card: PlatformCard{TaskID: settleTaskID, Title: "结算", Body: "x"},
	}); err != nil {
		t.Fatalf("settle %s: %v", stageID, err)
	}
	seedWorkerKinds(t, st, "w_settle", testNow, enum.Settle)
	claimed, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Settle, WorkerID: "w_settle", LeaseID: "l_" + settleTaskID,
		Now: testNow, LeaseUntil: testUntil,
	})
	if err != nil {
		t.Fatalf("claim settlement of %s: %v", stageID, err)
	}
	if claimed.TaskID != settleTaskID {
		t.Fatalf("claimed %s, want the settlement card %s", claimed.TaskID, settleTaskID)
	}
	materialPK, err := CreateMaterialRecord(ctx, st, CreateMaterialInput{
		MaterialID: "m_" + settleTaskID, Kind: enum.MaterialReport, Title: "结算",
		UploadedBy: "w_settle", Now: testNow,
	})
	if err != nil {
		t.Fatalf("settlement material of %s: %v", stageID, err)
	}
	if err := CompleteSettle(ctx, st, SettleReportInput{
		TaskID: settleTaskID, LeaseID: "l_" + settleTaskID, MaterialID: materialPK,
		HandoffMD: handoff, IssuesJSON: issuesJSON, Now: testNow,
	}); err != nil {
		t.Fatalf("deliver settlement of %s: %v", stageID, err)
	}
}

// TestRollbackClearsTargetSettlementMarks pins AC-B1-1 at the store layer: the
// rollback target loses its settlement result and its decision marks in the same
// transaction, so the advance gate answers settle_required again instead of passing
// on the marks of the round the operator just rolled back — and the refused advance
// creates no card. The rollback note keeps the revoked settlement card, which is all
// that is left of that round on the stage row.
func TestRollbackClearsTargetSettlementMarks(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)

	settleStageForTest(t, st, "ps_intake", "t_settle_intake", "立项交接",
		"[{\"stage\":\"solution\",\"detail\":\"并发口径要一致\"}]")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to solution: %v", err)
	}
	before := stageByID(t, st, "ps_intake")
	if before.SettledAt == nil || before.SettledBy == nil || before.DecidedBy == nil || before.DoneAt == nil {
		t.Fatalf("stage before the rollback = settled_at %v settled_by %v decided_by %v done_at %v, want all set",
			before.SettledAt, before.SettledBy, before.DecidedBy, before.DoneAt)
	}

	if _, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_intake", Actor: "zhang", Reason: "并发口径不一致", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_back", Title: "回退编排", Body: "回退理由：并发口径不一致"},
	}); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	stage := stageByID(t, st, "ps_intake")
	if stage.Status != enum.StageOpen {
		t.Fatalf("rollback target status = %s, want open", stage.Status)
	}
	assertStageMarksCleared(t, stage)

	// The gate reads the marks, so the second advance is a settle_required again.
	_, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_again", Title: "重复", Body: "x"},
	})
	if !errors.Is(err, ErrSettleRequired) {
		t.Fatalf("advance after the rollback = %v, want ErrSettleRequired", err)
	}
	if _, err := GetTask(ctx, st.Read(), "t_orch_again"); !errors.Is(err, ErrTaskNotFound) {
		t.Errorf("card of the refused advance = %v, want it never created", err)
	}
	if got := countStageCards(t, st, "ps_solution", enum.Orchestrate); got != 1 {
		t.Errorf("orchestration cards of the downstream stage = %d, want 1 (the refused advance created none)", got)
	}

	// The marks are gone, the timeline is not: the rollback note names the settlement
	// card whose result was just revoked.
	notes := stageByID(t, st, "ps_intake").NotesJSON
	if !containsAll(notes, "\"action\":\"rollback\"", "\"settle\":\"t_settle_intake\"") {
		t.Errorf("rollback note = %s, want it to name the revoked settlement card t_settle_intake", notes)
	}
	// The revoked settlement card itself is history and keeps its status.
	settleCard, err := GetTask(ctx, st.Read(), "t_settle_intake")
	if err != nil {
		t.Fatalf("get the revoked settlement card: %v", err)
	}
	if settleCard.Status != enum.Done {
		t.Errorf("revoked settlement card status = %s, want done (a rollback does not rewrite cards)", settleCard.Status)
	}
}

// TestRollbackClearsSuspendedStageMarks pins AC-B1-2 at the store layer, on its own:
// a downstream stage that had already been completed becomes pending again **and**
// loses the marks of that round. Keeping them would let the stage be advanced a
// second time without a new settlement, carrying the old handoff downstream.
func TestRollbackClearsSuspendedStageMarks(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	project := gateProjectWithStages(t, st)

	// Walk the whole project: every stage is settled and advanced, so stage 2 and
	// stage 3 are done — the two rows a rollback to stage 1 has to push back.
	settleStageForTest(t, st, "ps_intake", "t_settle_intake", "立项交接", "[]")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_intake", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_solution", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to solution: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_design", Kind: enum.Design,
		ProjectStageID: "ps_solution", Title: "方案", MaxAttempts: 3, Now: testNow,
	}); err != nil {
		t.Fatalf("create card of the open stage: %v", err)
	}
	claimReportApprove(t, st, "t_design", enum.Design)
	settleStageForTest(t, st, "ps_solution", "t_settle_solution", "方案交接",
		"[{\"stage\":\"delivery\",\"detail\":\"交付口径待定\"}]")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_solution", Actor: "zhang", Now: testNow,
		Next: &PlatformCard{TaskID: "t_orch_delivery", Title: "编排", Body: "x"},
	}); err != nil {
		t.Fatalf("advance to delivery: %v", err)
	}
	settleStageForTest(t, st, "ps_delivery", "t_settle_delivery", "交付交接", "[]")
	if _, err := AdvanceStage(ctx, st, AdvanceInput{
		StageID: "ps_delivery", Actor: "zhang", Now: testNow,
	}); err != nil {
		t.Fatalf("complete the last stage: %v", err)
	}
	for _, stageID := range []string{"ps_solution", "ps_delivery"} {
		stage := stageByID(t, st, stageID)
		if stage.Status != enum.StageDone || stage.SettledAt == nil || stage.DoneAt == nil {
			t.Fatalf("stage %s before the rollback = %s settled_at %v done_at %v, want done and settled",
				stage.Key, stage.Status, stage.SettledAt, stage.DoneAt)
		}
	}

	result, err := RollbackStage(ctx, st, RollbackInput{
		TargetStageID: "ps_intake", Actor: "zhang", Reason: "并发口径不一致", Now: testNow,
		Card: PlatformCard{TaskID: "t_orch_back", Title: "回退编排", Body: "回退理由：并发口径不一致"},
	})
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if len(result.Suspended) != 2 {
		t.Fatalf("suspended = %d (%+v), want solution and delivery", len(result.Suspended), result.Suspended)
	}
	for _, suspended := range result.Suspended {
		if suspended.Status != enum.StagePending {
			t.Errorf("suspended stage %s = %s, want pending", suspended.Key, suspended.Status)
		}
	}
	// Read them again: the response is built from the same rows, but the assertion
	// belongs to the stored state.
	for _, stageID := range []string{"ps_solution", "ps_delivery"} {
		stage := stageByID(t, st, stageID)
		if stage.Status != enum.StagePending {
			t.Errorf("stage %s after the rollback = %s, want pending", stage.Key, stage.Status)
		}
		assertStageMarksCleared(t, stage)
	}
}

// containsAll reports whether every needle appears in haystack.
func containsAll(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if !strings.Contains(haystack, needle) {
			return false
		}
	}
	return true
}

// TestClaimRequiresDeclaredKind pins the dispatch isolation of §10.1: a worker only
// receives a kind it declared for itself. The platform cards are the case that
// matters — a worker that declared business kinds must not be handed the stage
// orchestration card, while the orchestration worker is.
func TestClaimRequiresDeclaredKind(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	gateProjectWithStages(t, st)

	seedWorkerKinds(t, st, "w_biz", testNow,
		enum.Requirement, enum.Design, enum.Breakdown, enum.Dev)
	if _, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Orchestrate, WorkerID: "w_biz", LeaseID: "l_biz",
		Now: testNow, LeaseUntil: testUntil,
	}); !errors.Is(err, ErrNoWork) {
		t.Fatalf("claim orchestrate by a business-only worker = %v, want ErrNoWork", err)
	}
	untouched, err := GetTask(ctx, st.Read(), "t_orch_intake")
	if err != nil {
		t.Fatalf("get orchestration card: %v", err)
	}
	if untouched.Status != enum.Ready || untouched.WorkerID != nil || untouched.LeaseID != nil {
		t.Errorf("card after the refused claim = %s worker=%v lease=%v, want ready/unleased",
			untouched.Status, untouched.WorkerID, untouched.LeaseID)
	}

	seedWorkerKinds(t, st, "w_orch", testNow, enum.Orchestrate, enum.Settle)
	claimed, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Orchestrate, WorkerID: "w_orch", LeaseID: "l_orch",
		Now: testNow, LeaseUntil: testUntil,
	})
	if err != nil {
		t.Fatalf("claim orchestrate by the orchestration worker: %v", err)
	}
	if claimed.TaskID != "t_orch_intake" || claimed.Status != enum.InProgress {
		t.Errorf("claimed %s (%s), want t_orch_intake in_progress", claimed.TaskID, claimed.Status)
	}
}

// TestSettleSourceNormalisation pins the mapping of one dispatch source (issue
// #250 §3.4). Two spellings mean "a human did it" — the empty value of every note
// written before the field existed, and the explicit manual one — one means the
// platform, and anything else is a caller bug that lands on manual on purpose: an
// unknown value must never inflate the automatic trigger rate with an event the
// platform did not cause.
func TestSettleSourceNormalisation(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", SettleSourceManual},
		{SettleSourceManual, SettleSourceManual},
		{SettleSourceAuto, SettleSourceAuto},
		{"automatic", SettleSourceManual},
		{" automatic ", SettleSourceManual},
		{"AUTO", SettleSourceManual},
	}
	for _, tc := range cases {
		if got := settleSourceOf(tc.in); got != tc.want {
			t.Errorf("settleSourceOf(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
