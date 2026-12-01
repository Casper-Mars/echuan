package v3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// Issue #209 group A at the application layer: start_stage resolves against the
// configured sequence, only the suffix is materialised, the ordinals are the
// configured positions and the opening card says where the project started.
//
// The flow below is the built-in default one (intake / solution / delivery, M = 3):
// the same sequence a deployment without a flow section runs.

// startStageFixture builds a project service over the built-in default flow.
func startStageFixture(t *testing.T) (*ProjectService, *storedb.Store) {
	t.Helper()
	now := testClock
	_, st := newTestService(t, &now)
	seedProductOnly(t, st, "APP")
	return NewProjectService(st).WithClock(func() time.Time { return now }), st
}

// stageRowsOf lists one project's stage rows.
func stageRowsOf(t *testing.T, st *storedb.Store, projectID string) []storev3.ProjectStage {
	t.Helper()
	stages, err := storev3.ListProjectStages(context.Background(), st.Read(), projectID)
	if err != nil {
		t.Fatalf("list stages of %s: %v", projectID, err)
	}
	return stages
}

// openCardOf reads the title and body of one project's opening card.
func openCardOf(t *testing.T, st *storedb.Store, projectID string) (string, string) {
	t.Helper()
	var title, body string
	err := st.Read().QueryRowContext(context.Background(), `
		SELECT t.title, t.description_md
		  FROM tasks t JOIN projects p ON p.id = t.project_id
		 WHERE p.project_id = ? AND t.kind = ?
		 ORDER BY t.id ASC LIMIT 1`,
		projectID, int(enum.Orchestrate)).Scan(&title, &body)
	if err != nil {
		t.Fatalf("read opening card of %s: %v", projectID, err)
	}
	return title, body
}

// ordinalsOf renders the ordinal set of one project for failure messages.
func ordinalsOf(stages []storev3.ProjectStage) []int {
	out := make([]int, 0, len(stages))
	for _, stage := range stages {
		out = append(out, stage.Ordinal)
	}
	return out
}

// TestCreateProjectStartStageSuffix is AC-2 / AC-3 / AC-4 / AC-5 / AC-9: a start
// stage materialises only that stage and the ones after it, keeps the configured
// ordinals (N..M, not 1..M-N+1), opens exactly one row and the opening card reads
// "第 N/M 阶段" with "no upstream handoff" instead of an empty handoff quote.
func TestCreateProjectStartStageSuffix(t *testing.T) {
	ctx := context.Background()
	projects, st := startStageFixture(t)

	project, err := projects.CreateProject(ctx, CreateProjectRequest{
		ProductID: "APP", Name: "中间起步", StartStage: "solution",
	})
	if err != nil {
		t.Fatalf("CreateProject(start_stage=solution): %v", err)
	}

	stages := stageRowsOf(t, st, project.ProjectID)
	if len(stages) != 2 {
		t.Fatalf("stages = %d (%v), want 2 (solution..delivery)", len(stages), ordinalsOf(stages))
	}
	if got := ordinalsOf(stages); got[0] != 2 || got[1] != 3 {
		t.Fatalf("ordinals = %v, want [2 3] (configured positions, not renumbered)", got)
	}
	if stages[0].Key != "solution" || stages[1].Key != "delivery" {
		t.Errorf("stage keys = %s/%s, want solution/delivery", stages[0].Key, stages[1].Key)
	}
	if stages[0].Status != enum.StageOpen || stages[1].Status != enum.StagePending {
		t.Errorf("statuses = %s/%s, want open/pending", stages[0].Status, stages[1].Status)
	}
	// The skipped stage has no row at all: no placeholder, no unknown status.
	for _, stage := range stages {
		if stage.Key == "intake" {
			t.Errorf("the skipped stage intake exists as ordinal %d, want no row", stage.Ordinal)
		}
	}

	title, body := openCardOf(t, st, project.ProjectID)
	if !strings.Contains(title, "第 2/3 阶段") {
		t.Errorf("card title = %q, want it to read 第 2/3 阶段 (N of the configured total)", title)
	}
	if !strings.Contains(body, "从第 2 阶段起步、无上游交接") {
		t.Errorf("card body misses the mid-flow sentence:\n%s", body)
	}
	// AC-9: no upstream handoff block and no rollback-reason block.
	if strings.Contains(body, "上游给的说明") {
		t.Errorf("card body still quotes an upstream handoff:\n%s", body)
	}
	if strings.Contains(body, "回退理由") {
		t.Errorf("card body carries a rollback reason:\n%s", body)
	}
	if !strings.Contains(body, "方案(design), 拆解(breakdown)") {
		t.Errorf("card body misses the start stage whitelist:\n%s", body)
	}
}

// TestCreateProjectStartStageLastStage is the N == M edge: one row, ordinal M,
// open, and the card still names the configured total.
func TestCreateProjectStartStageLastStage(t *testing.T) {
	ctx := context.Background()
	projects, st := startStageFixture(t)

	project, err := projects.CreateProject(ctx, CreateProjectRequest{
		ProductID: "APP", Name: "末段起步", StartStage: "delivery",
	})
	if err != nil {
		t.Fatalf("CreateProject(start_stage=delivery): %v", err)
	}
	stages := stageRowsOf(t, st, project.ProjectID)
	if len(stages) != 1 || stages[0].Ordinal != 3 || stages[0].Status != enum.StageOpen {
		t.Fatalf("stages = %v, want one open row at ordinal 3", ordinalsOf(stages))
	}
	title, _ := openCardOf(t, st, project.ProjectID)
	if !strings.Contains(title, "第 3/3 阶段") {
		t.Errorf("card title = %q, want 第 3/3 阶段", title)
	}
}

// TestCreateProjectNoStartStageUnchanged is AC-1 at the application layer: absent,
// empty and blank start_stage all produce the same full sequence and the same
// opening card, byte for byte.
func TestCreateProjectNoStartStageUnchanged(t *testing.T) {
	ctx := context.Background()
	projects, st := startStageFixture(t)

	baseline, err := projects.CreateProject(ctx, CreateProjectRequest{ProductID: "APP", Name: "基线"})
	if err != nil {
		t.Fatalf("CreateProject(baseline): %v", err)
	}
	baselineTitle, baselineBody := openCardOf(t, st, baseline.ProjectID)
	baselineStages := stageRowsOf(t, st, baseline.ProjectID)
	if got := ordinalsOf(baselineStages); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("baseline ordinals = %v, want [1 2 3]", got)
	}

	for _, rawStart := range []string{"", "   "} {
		project, err := projects.CreateProject(ctx, CreateProjectRequest{
			ProductID: "APP", Name: "空白起步", StartStage: rawStart,
		})
		if err != nil {
			t.Fatalf("CreateProject(start_stage=%q): %v", rawStart, err)
		}
		stages := stageRowsOf(t, st, project.ProjectID)
		if got := ordinalsOf(stages); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
			t.Fatalf("start_stage=%q ordinals = %v, want [1 2 3]", rawStart, got)
		}
		title, body := openCardOf(t, st, project.ProjectID)
		// The two cards differ only by the task id they carry, which is in neither
		// the title nor the body: everything a reader sees must match the baseline.
		if title != baselineTitle {
			t.Errorf("start_stage=%q card title = %q, want %q", rawStart, title, baselineTitle)
		}
		if body != baselineBody {
			t.Errorf("start_stage=%q card body differs from the baseline:\ngot:\n%s\nwant:\n%s", rawStart, body, baselineBody)
		}
		if !strings.Contains(body, "上游给的说明：") {
			t.Errorf("start_stage=%q body lost the upstream section:\n%s", rawStart, body)
		}
	}
}

// TestCreateProjectStartStageUnknown is AC-7 at the application layer: a name the
// running flow does not have is a 400 whose field is start_stage, and nothing is
// written.
func TestCreateProjectStartStageUnknown(t *testing.T) {
	ctx := context.Background()
	projects, st := startStageFixture(t)

	_, err := projects.CreateProject(ctx, CreateProjectRequest{
		ProductID: "APP", Name: "不存在的阶段", StartStage: "review",
	})
	if StatusOf(err) != 400 {
		t.Fatalf("status = %d (%v), want 400", StatusOf(err), err)
	}
	if field := FieldOf(err); field != "start_stage" {
		t.Errorf("details.field = %q, want start_stage", field)
	}
	if !strings.Contains(err.Error(), "intake / solution / delivery") {
		t.Errorf("message = %q, want the configured names listed", err.Error())
	}
	// The name is matched case sensitively: the stage identity is not a label.
	if _, err := projects.CreateProject(ctx, CreateProjectRequest{
		ProductID: "APP", Name: "大小写", StartStage: "Solution",
	}); StatusOf(err) != 400 {
		t.Errorf("start_stage=Solution = %d (%v), want 400", StatusOf(err), err)
	}

	var projectCount, stageCount int
	if err := st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&projectCount); err != nil {
		t.Fatalf("count projects: %v", err)
	}
	if err := st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM project_stages`).Scan(&stageCount); err != nil {
		t.Fatalf("count stages: %v", err)
	}
	if projectCount != 0 || stageCount != 0 {
		t.Errorf("projects/stages = %d/%d after a rejected start_stage, want 0/0", projectCount, stageCount)
	}
}

// TestStageTotalIsTheConfiguredCount pins the denominator the read side serves
// (§5.2): M for every project, whatever its row count.
func TestStageTotalIsTheConfiguredCount(t *testing.T) {
	projects, _ := startStageFixture(t)
	if got := projects.StageTotal(); got != 3 {
		t.Errorf("StageTotal() = %d, want 3 (the built-in default flow)", got)
	}
}
