package v3

import (
	"context"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// The stage read/write path of a project: creating a project materialises its
// stages (§7.1), the stage query answers the DTO fields of §6.3, and a card can
// carry the stage it belongs to (§4.2).

// stageRows is the sequence the tests below materialise: the ordinals are the
// configured positions, which the store now writes verbatim (issue #209 A-3).
func stageRows() []NewStage {
	return []NewStage{
		{StageID: "ps_intake", FlowStageID: 1, Key: "intake", Label: "立项", Ordinal: 1, KindIDs: []int{1}},
		{StageID: "ps_solution", FlowStageID: 2, Key: "solution", Label: "方案", Ordinal: 2, KindIDs: []int{2, 3}},
		{StageID: "ps_delivery", FlowStageID: 3, Key: "delivery", Label: "实施", Ordinal: 3, KindIDs: []int{4}},
	}
}

func seedProjectWithStages(t *testing.T, st interface {
	Read() interface {
		QueryContext(context.Context, string, ...any) (any, error)
	}
}) {
	t.Helper()
}

// TestCreateProjectMaterialisesStages pins §7.1 under the ordinal-is-configuration-
// position rule (issue #209 A-3): the rows carry the ordinals the caller asked
// for, the first one opens and every row carries its snapshot. The caller writes
// the ordinals, so this test proves the store does not renumber them.
func TestCreateProjectMaterialisesStages(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")

	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "登录改造", Actor: "zhang", Now: testNow,
		Stages: stageRows(),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	stages, err := ListProjectStages(ctx, st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("list stages: %v", err)
	}
	if len(stages) != len(stageRows()) {
		t.Fatalf("stages = %d, want %d", len(stages), len(stageRows()))
	}

	open := 0
	for i, stage := range stages {
		want := stageRows()[i]
		// The ordinal is the configured position the caller supplied, not the
		// slice index: a suffix (N..M) keeps its configured numbers.
		if stage.Ordinal != want.Ordinal {
			t.Errorf("stage %d ordinal = %d, want %d", i, stage.Ordinal, want.Ordinal)
		}
		if stage.StageID != want.StageID || stage.Key != want.Key || stage.Label != want.Label {
			t.Errorf("stage %d = %s/%s/%s, want %s/%s/%s", i,
				stage.StageID, stage.Key, stage.Label, want.StageID, want.Key, want.Label)
		}
		if stage.FlowStageID != want.FlowStageID {
			t.Errorf("stage %d flow_stage_id = %d, want %d", i, stage.FlowStageID, want.FlowStageID)
		}
		if stage.ProjectCode != project.ProjectID {
			t.Errorf("stage %d project = %q, want %q", i, stage.ProjectCode, project.ProjectID)
		}
		// The whitelist snapshot is ids, not names: the flow may be edited after
		// the project exists and the stage must keep what it was created with.
		ids, err := stage.StageKinds()
		if err != nil {
			t.Fatalf("stage %d kinds: %v", i, err)
		}
		if len(ids) != len(want.KindIDs) {
			t.Fatalf("stage %d kinds = %v, want %v", i, ids, want.KindIDs)
		}
		for j := range ids {
			if ids[j] != want.KindIDs[j] {
				t.Errorf("stage %d kinds[%d] = %d, want %d", i, j, ids[j], want.KindIDs[j])
			}
		}

		wantStatus := enum.StagePending
		if i == 0 {
			wantStatus = enum.StageOpen
		}
		if stage.Status != wantStatus {
			t.Errorf("stage %d status = %s, want %s", i, stage.Status, wantStatus)
		}
		if stage.Status == enum.StageOpen {
			open++
			// §8.2: opening a stage is an audited action.
			if stage.NotesJSON == "[]" {
				t.Errorf("open stage %d has an empty notes_json, want the opened entry", i)
			}
		} else if stage.NotesJSON != "[]" {
			t.Errorf("pending stage %d notes_json = %q, want []", i, stage.NotesJSON)
		}
	}
	if open != 1 {
		t.Fatalf("open stages = %d, want exactly 1", open)
	}
	if stages[0].Status != enum.StageOpen {
		t.Error("the first materialised stage is not the open stage")
	}

	// GetProjectStage answers the same row by its business id.
	one, err := GetProjectStage(ctx, st.Read(), "ps_solution")
	if err != nil {
		t.Fatalf("get stage: %v", err)
	}
	if one.StageID != "ps_solution" || one.Ordinal != 2 || one.Status != enum.StagePending {
		t.Errorf("stage = %+v", one)
	}
	if _, err := GetProjectStage(ctx, st.Read(), "ps_missing"); err == nil {
		t.Error("GetProjectStage(ps_missing) succeeded, want ErrStageNotFound")
	}
}

// TestCreateProjectWithoutStages writes no stage rows: the sequence is the
// caller's data, and an empty one must not invent stages.
func TestCreateProjectWithoutStages(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")

	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "空序列", Now: testNow,
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	stages, err := ListProjectStages(ctx, st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("list stages: %v", err)
	}
	if len(stages) != 0 {
		t.Errorf("stages = %d, want 0", len(stages))
	}
}

// TestProjectStageCardCountersAndSettlements pins the derived fields of §6.3:
// the counters ignore the platform kinds, and the two settlement ids tell
// "settlement is running" from "this is the last delivered settlement".
func TestProjectStageCardCountersAndSettlements(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "阶段计数", Now: testNow, Stages: stageRows(),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	// A business card of this stage: the stage triple comes back on the task.
	task, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_business", Kind: enum.Requirement,
		ProjectStageID: "ps_intake", Title: "需求", Now: testNow,
	})
	if err != nil {
		t.Fatalf("create business card: %v", err)
	}
	if task.ProjectStage == nil || *task.ProjectStage != "ps_intake" {
		t.Fatalf("task project_stage_id = %v, want ps_intake", task.ProjectStage)
	}
	if task.StageKey == nil || *task.StageKey != "intake" || task.StageLabel == nil || *task.StageLabel != "立项" {
		t.Fatalf("task stage snapshot = %v/%v, want intake/立项", task.StageKey, task.StageLabel)
	}

	// Platform cards of the same stage, written with raw SQL: orchestrate (5) is
	// never counted, and one of the two settle cards (6) is still running while
	// the other was delivered.
	seedCard := func(taskID string, kind enum.TaskKind, status enum.TaskStatus, withLease bool) {
		t.Helper()
		var leaseID, leaseUntil, workerID any
		if withLease {
			// in_progress implies a lease (the 0003 table CHECK).
			leaseID, leaseUntil, workerID = "l_"+taskID, testUntil, "w_"+taskID
		}
		if _, err := st.Write().ExecContext(ctx, `
			INSERT INTO tasks (task_id, project_id, kind, project_stage_id, title, status,
			                   lease_id, lease_until, worker_id, create_time, update_time)
			VALUES (?, (SELECT id FROM projects WHERE project_id = ?), ?,
			        (SELECT id FROM project_stages WHERE stage_id = ?), '平台卡', ?,
			        ?, ?, ?, ?, ?)`,
			taskID, project.ProjectID, int(kind), "ps_intake", int(status),
			leaseID, leaseUntil, workerID, testNow, testNow); err != nil {
			t.Fatalf("seed %s: %v", taskID, err)
		}
	}
	seedCard("t_orchestrate", orchestrateKind, enum.Ready, false)
	seedCard("t_settle_done", settleKind, enum.Done, false)
	seedCard("t_settle_running", settleKind, enum.InProgress, true)

	stage, err := GetProjectStage(ctx, st.Read(), "ps_intake")
	if err != nil {
		t.Fatalf("get stage: %v", err)
	}
	if stage.OpenTasks != 1 {
		t.Errorf("open_tasks = %d, want 1 (the business card; platform cards never count)", stage.OpenTasks)
	}
	if stage.DoneTasks != 0 {
		t.Errorf("done_tasks = %d, want 0", stage.DoneTasks)
	}
	if stage.SettlingTaskID == nil || *stage.SettlingTaskID != "t_settle_running" {
		t.Errorf("settling_task_id = %v, want t_settle_running", stage.SettlingTaskID)
	}
	if stage.LastSettleTaskID == nil || *stage.LastSettleTaskID != "t_settle_done" {
		t.Errorf("last_settle_task_id = %v, want t_settle_done", stage.LastSettleTaskID)
	}

	// Finishing the business card moves it from the open counter to the done one.
	claimReportApprove(t, st, task.TaskID, enum.Requirement)
	stage, err = GetProjectStage(ctx, st.Read(), "ps_intake")
	if err != nil {
		t.Fatalf("get stage: %v", err)
	}
	if stage.OpenTasks != 0 || stage.DoneTasks != 1 {
		t.Errorf("open/done = %d/%d, want 0/1", stage.OpenTasks, stage.DoneTasks)
	}
}

// TestCreateTaskUnknownStage refuses a stage that is not in the database rather
// than writing a dangling card.
func TestCreateTaskUnknownStage(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "未知阶段", Now: testNow, Stages: stageRows(),
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	_, err = CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_bad_stage", Kind: enum.Requirement,
		ProjectStageID: "ps_nope", Title: "卡片", Now: testNow,
	})
	if err == nil {
		t.Fatal("CreateTask with an unknown stage succeeded, want ErrStageNotFound")
	}
}

// TestCreateProjectWithSuffixStages is the store side of issue #209 A-2/A-5: a
// project created at the Nth stage materialises rows N..M, keeps those ordinals
// (N is not renumbered to 1), opens exactly the first materialised row and
// refuses a duplicate ordinal / a second open row exactly as before.
func TestCreateProjectWithSuffixStages(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")

	suffix := stageRows()[1:] // solution (2), delivery (3)
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "中间起步", Now: testNow, Stages: suffix,
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	stages, err := ListProjectStages(ctx, st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("list stages: %v", err)
	}
	if len(stages) != len(suffix) {
		t.Fatalf("stages = %d, want %d", len(stages), len(suffix))
	}
	for i, stage := range stages {
		if stage.Ordinal != suffix[i].Ordinal {
			t.Errorf("stage %d ordinal = %d, want %d (configured position)", i, stage.Ordinal, suffix[i].Ordinal)
		}
		want := enum.StagePending
		if i == 0 {
			want = enum.StageOpen
		}
		if stage.Status != want {
			t.Errorf("stage %d status = %s, want %s", i, stage.Status, want)
		}
	}
	// The skipped stage is absent: no row, no placeholder.
	if _, err := GetProjectStage(ctx, st.Read(), "ps_intake"); err == nil {
		t.Error("the skipped stage ps_intake exists, want ErrStageNotFound")
	}

	// The unique-open and unique-ordinal constraints still hold on a suffix.
	next, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "重复序号", Now: testNow,
		Stages: []NewStage{
			// Different configured ids, same ordinal: only UNIQUE(project, ordinal)
			// can refuse this, so the assertion is about the ordinal, not the id.
			{StageID: "ps_dup_a", FlowStageID: 1, Key: "intake", Label: "立项", Ordinal: 2},
			{StageID: "ps_dup_b", FlowStageID: 2, Key: "solution", Label: "方案", Ordinal: 2},
		},
	})
	if err == nil {
		t.Fatalf("duplicate ordinal accepted (project %s), want a unique violation", next.ProjectID)
	}
}
