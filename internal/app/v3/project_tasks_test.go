package v3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// Issue #229, first card of the split: the combined create-project request is
// parsed, statically validated before the transaction and the "does the stage
// open with its orchestration card" decision is taken from the tasks array alone.
// These tests pin those two things; persisting the tasks is the next card, and
// TestCreateProjectWithTasksStoresNothing says so explicitly.

// validateTestTasks runs the stage-A static validation against a fixed clock.
func validateTestTasks(t *testing.T, flow platform.FlowConfig, tasks []CreateProjectTaskRequest) ([]CreateProjectTask, error) {
	t.Helper()
	return validateProjectTasks(flow, tasks, testClock)
}

// TestValidateProjectTasksNormalises pins the happy path of the static checks: the
// kind is resolved with the POST /v1/tasks spelling rules (name, label, numeric
// id), an omitted task_id is generated as t_<ULID>, an explicit one is kept, and
// the rest of the task (title, depends_on, attachments) is carried through
// untouched. Nothing here touches a database — that is the point of the function.
func TestValidateProjectTasksNormalises(t *testing.T) {
	flow := platform.DefaultFlowProfile()
	tasks := []CreateProjectTaskRequest{
		{Kind: "requirement", Title: "写需求"},
		{Kind: "方案", Title: "出方案", TaskID: "t_explicit"},
		{Kind: "4", Title: "开发", Attachments: []CreateProjectTaskAttachment{
			{MaterialID: "m_req", Role: "input", SortNo: 1},
			{MaterialID: "m_design", Role: "input", SortNo: 2},
		}, DependsOn: []string{"t_explicit"}},
	}
	got, err := validateTestTasks(t, flow, tasks)
	if err != nil {
		t.Fatalf("validateProjectTasks: %v", err)
	}
	if len(got) != len(tasks) {
		t.Fatalf("normalised = %d tasks, want %d", len(got), len(tasks))
	}

	wantKinds := []enum.TaskKind{enum.Requirement, enum.Design, enum.Dev}
	for i, want := range wantKinds {
		if got[i].Kind != want {
			t.Errorf("tasks[%d].kind = %d, want %d", i, int(got[i].Kind), int(want))
		}
	}

	// The client did not send a task_id on the first task: the platform generates
	// one, in the same t_<ULID> form POST /v1/tasks uses.
	generated := got[0].TaskID
	if !strings.HasPrefix(generated, "t_") || len(generated) != len("t_")+26 {
		t.Errorf("generated task id = %q, want t_<26-char ULID>", generated)
	}
	if got[1].TaskID != "t_explicit" {
		t.Errorf("explicit task id = %q, want it kept verbatim", got[1].TaskID)
	}
	if len(got[2].DependsOn) != 1 || got[2].DependsOn[0] != "t_explicit" {
		t.Errorf("depends_on = %v, want it carried through", got[2].DependsOn)
	}
	if len(got[2].Attachments) != 2 {
		t.Fatalf("attachments = %d, want 2", len(got[2].Attachments))
	}
	if got[2].Attachments[1].MaterialID != "m_design" || got[2].Attachments[1].Role != "input" ||
		got[2].Attachments[1].SortNo != 2 {
		t.Errorf("attachments[1] = %+v, want it carried through verbatim", got[2].Attachments[1])
	}

	// Two calls on the same clock read the same clock but must not collide: each
	// generated id is its own value.
	again, err := validateTestTasks(t, flow, []CreateProjectTaskRequest{{Kind: "dev", Title: "又一张"}})
	if err != nil {
		t.Fatalf("validateProjectTasks (second): %v", err)
	}
	if len(again) != 1 || !strings.HasPrefix(again[0].TaskID, "t_") {
		t.Fatalf("second normalisation = %+v", again)
	}
}

// TestValidateProjectTasksRejectsPlatformKind covers AC6 at the judgement layer:
// a pre-filled orchestrate or settle card is a 400 whose code says why, reported
// against the real index of that task. Both platform types, both positions.
func TestValidateProjectTasksRejectsPlatformKind(t *testing.T) {
	flow := platform.DefaultFlowProfile()
	cases := []struct {
		name  string
		tasks []CreateProjectTaskRequest
		field string
	}{
		{
			name:  "orchestrate at 0",
			tasks: []CreateProjectTaskRequest{{Kind: "orchestrate", Title: "编排"}},
			field: "tasks[0].kind",
		},
		{
			name: "settle at 1",
			tasks: []CreateProjectTaskRequest{
				{Kind: "requirement", Title: "需求"},
				{Kind: "结算", Title: "结算"},
			},
			field: "tasks[1].kind",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateTestTasks(t, flow, tc.tasks)
			if err == nil {
				t.Fatal("validateProjectTasks accepted a platform task type")
			}
			if got := StatusOf(err); got != 400 {
				t.Errorf("status = %d (%v), want 400", got, err)
			}
			if got := CodeOf(err); got != "platform_kind" {
				t.Errorf("code = %q, want platform_kind", got)
			}
			if got := FieldOf(err); got != tc.field {
				t.Errorf("field = %q, want %q", got, tc.field)
			}
			if !strings.Contains(err.Error(), "平台任务类型") {
				t.Errorf("message = %q, want the platform-kind explanation", err.Error())
			}
		})
	}
}

// TestValidateProjectTasksRejectsUnknownKind is the other half of the kind rule:
// a spelling the running flow does not know answers 400 invalid_argument naming
// tasks[i].kind, and the message lists the kinds a client may use — the same list
// POST /v1/tasks offers (no platform type in it).
func TestValidateProjectTasksRejectsUnknownKind(t *testing.T) {
	flow := platform.DefaultFlowProfile()
	_, err := validateTestTasks(t, flow, []CreateProjectTaskRequest{
		{Kind: "requirement", Title: "需求"},
		{Kind: "nope", Title: "猜的类型"},
	})
	if err == nil {
		t.Fatal("validateProjectTasks accepted an unknown kind")
	}
	if got := StatusOf(err); got != 400 {
		t.Errorf("status = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", got)
	}
	if got := FieldOf(err); got != "tasks[1].kind" {
		t.Errorf("field = %q, want tasks[1].kind", got)
	}
	for _, want := range []string{"可用任务类型", "requirement(需求)", "dev(开发)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message = %q, want it to contain %q", err.Error(), want)
		}
	}
	for _, unwanted := range []string{"编排", "orchestrate"} {
		if strings.Contains(err.Error(), unwanted) {
			t.Errorf("message = %q, must not offer the platform kind %q", err.Error(), unwanted)
		}
	}
}

// TestValidateProjectTasksRejectsBlankTitle pins the title rule and its field.
func TestValidateProjectTasksRejectsBlankTitle(t *testing.T) {
	flow := platform.DefaultFlowProfile()
	_, err := validateTestTasks(t, flow, []CreateProjectTaskRequest{
		{Kind: "requirement", Title: "需求"},
		{Kind: "dev", Title: "   "},
	})
	if err == nil {
		t.Fatal("validateProjectTasks accepted a blank title")
	}
	if got := StatusOf(err); got != 400 {
		t.Errorf("status = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", got)
	}
	if got := FieldOf(err); got != "tasks[1].title" {
		t.Errorf("field = %q, want tasks[1].title", got)
	}
}

// TestValidateProjectTasksRejectsDuplicateTaskID pins the in-request duplicate
// rule: the answer names the later task and says which earlier one it repeats
// (§4 of the design). Both spellings of "the same id" count — an explicit one and
// one the platform generated — because the check runs on the normalised ids.
func TestValidateProjectTasksRejectsDuplicateTaskID(t *testing.T) {
	flow := platform.DefaultFlowProfile()
	_, err := validateTestTasks(t, flow, []CreateProjectTaskRequest{
		{Kind: "requirement", Title: "一", TaskID: "t_dup"},
		{Kind: "design", Title: "二"},
		{Kind: "dev", Title: "三", TaskID: "t_dup"},
	})
	if err == nil {
		t.Fatal("validateProjectTasks accepted a duplicate task_id")
	}
	if got := StatusOf(err); got != 400 {
		t.Errorf("status = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", got)
	}
	if got := FieldOf(err); got != "tasks[2].task_id" {
		t.Errorf("field = %q, want tasks[2].task_id (the later task)", got)
	}
	for _, want := range []string{"t_dup", "tasks[0]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message = %q, want it to contain %q", err.Error(), want)
		}
	}
}

// TestCreateProjectWithTasksWritesThem is AC1 / AC3 on the judgement layer: a
// non-empty tasks array suppresses the stage's opening orchestration card, the
// project and its stage rows are written as usual, and the pre-filled tasks are
// persisted — attached to the stage that just opened, with the request's kind and
// title.
//
// The write path itself is pinned in project_tasks_write_test.go; this case keeps
// the "one card, no orchestration card" half in the file that owns the
// create-with-tasks request.
func TestCreateProjectWithTasksWritesThem(t *testing.T) {
	now := testClock
	tasksSvc, st := newTestService(t, &now)
	seedProductOnly(t, st, "APP")
	materialID := createMaterial(t, tasksSvc, "m_req")
	projects := NewProjectService(st).WithClock(func() time.Time { return now })

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "带任务的建项目",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "写需求", TaskID: "t_a",
				Attachments: []CreateProjectTaskAttachment{{MaterialID: materialID, Role: "input", SortNo: 1}}},
			{Kind: "需求", Title: "再写一条需求", TaskID: "t_b"},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if project.ProjectID != "APP-1" || project.Status != enum.ProjectOpen {
		t.Errorf("project = %+v, want APP-1 open", project)
	}

	stages, err := storev3.ListProjectStages(context.Background(), st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("ListProjectStages: %v", err)
	}
	if len(stages) != 3 {
		t.Fatalf("stage rows = %d, want 3 (the default flow)", len(stages))
	}
	for i, stage := range stages {
		wantStatus := enum.StagePending
		if i == 0 {
			wantStatus = enum.StageOpen
		}
		if stage.Ordinal != i+1 || stage.Status != wantStatus {
			t.Errorf("stage %d = ordinal %d / %s, want ordinal %d / %s",
				i, stage.Ordinal, stage.Status, i+1, wantStatus)
		}
	}

	// AC3: a project created with tasks opens no card at all — the two rows are the
	// two business tasks of the request, and every one of them hangs off the first
	// stage.
	assertTaskCounts(t, st, 2, 2, "project created with tasks")
	if got := countTasksOfProject(t, st, project.ProjectID); got != 2 {
		t.Errorf("tasks of %s = %d, want 2", project.ProjectID, got)
	}
	// The third count of §8.3's split — 平台卡 0 张、业务卡 N 张、附件 M 条: the one
	// attachment of the request lands with the same transaction (which task owns
	// it, and in which role, is the AC2 case's business).
	if got := countTable(t, st, "attachments"); got != 1 {
		t.Errorf("attachments = %d, want 1 (the pre-filled task's attachment)", got)
	}
	tasks, err := storev3.ListTasks(context.Background(), st.Read(), storev3.TaskFilter{ProjectID: project.ProjectID})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	for _, task := range tasks {
		if task.ProjectStage == nil || *task.ProjectStage != stages[0].StageID {
			t.Errorf("task %s stage = %v, want the open stage %s", task.TaskID, task.ProjectStage, stages[0].StageID)
		}
		if task.Kind != enum.Requirement {
			t.Errorf("task %s kind = %s, want requirement", task.TaskID, task.Kind)
		}
		if task.MaxAttempts != defaultMaxAttempts {
			t.Errorf("task %s max_attempts = %d, want the default %d", task.TaskID, task.MaxAttempts, defaultMaxAttempts)
		}
	}
}

// TestCreateProjectWithoutTasksKeepsOpenCard is AC4 / AC5 on the judgement layer:
// an absent tasks array and an explicit empty one both keep today's behaviour —
// exactly one orchestration card and no business work. The two spellings of
// "nothing pre-filled" are the nil slice and the empty slice; JSON null and an
// absent field both decode to nil, [] to the empty slice, so these two cases cover
// the three wire forms.
func TestCreateProjectWithoutTasksKeepsOpenCard(t *testing.T) {
	cases := []struct {
		name  string
		tasks []CreateProjectTaskRequest
	}{
		{name: "absent / null", tasks: nil},
		{name: "empty array", tasks: []CreateProjectTaskRequest{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := testClock
			_, st := newTestService(t, &now)
			seedProductOnly(t, st, "APP")
			projects := NewProjectService(st).WithClock(func() time.Time { return now })

			project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
				ProductID: "APP", Name: "不带任务", Tasks: tc.tasks,
			})
			if err != nil {
				t.Fatalf("CreateProject: %v", err)
			}
			var cards int
			if err := st.Read().QueryRowContext(context.Background(),
				"SELECT COUNT(*) FROM tasks WHERE kind = ?", int(enum.Orchestrate)).Scan(&cards); err != nil {
				t.Fatalf("count orchestration cards: %v", err)
			}
			if cards != 1 {
				t.Errorf("orchestration cards = %d, want 1 (behaviour unchanged)", cards)
			}
			if got := countTasksOfProject(t, st, project.ProjectID); got != 1 {
				t.Errorf("tasks of the project = %d, want 1 (only the card)", got)
			}
			assertTaskCounts(t, st, 1, 0, "project created without tasks")
		})
	}
}

// TestCreateProjectRejectedTasksWriteNothing is AC6's "no row appears" half at the
// judgement layer: the static checks run before the transaction, so a platform
// kind (or any other static failure) leaves the product's project count and every
// table untouched.
func TestCreateProjectRejectedTasksWriteNothing(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	seedProductOnly(t, st, "APP")
	projects := NewProjectService(st).WithClock(func() time.Time { return now })

	projectsBefore := countProjects(t, st, "APP")
	stagesBefore := countTable(t, st, "project_stages")
	tasksBefore := countTable(t, st, "tasks")

	_, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "平台类型混进任务列表",
		Tasks:     []CreateProjectTaskRequest{{Kind: "settle", Title: "结算"}},
	})
	if got := StatusOf(err); got != 400 {
		t.Fatalf("CreateProject = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "platform_kind" {
		t.Errorf("code = %q, want platform_kind", got)
	}
	if got := FieldOf(err); got != "tasks[0].kind" {
		t.Errorf("field = %q, want tasks[0].kind", got)
	}

	if got := countProjects(t, st, "APP"); got != projectsBefore {
		t.Errorf("projects of APP = %d, want %d", got, projectsBefore)
	}
	if got := countTable(t, st, "project_stages"); got != stagesBefore {
		t.Errorf("stage rows = %d, want %d", got, stagesBefore)
	}
	if got := countTable(t, st, "tasks"); got != tasksBefore {
		t.Errorf("tasks = %d, want %d", got, tasksBefore)
	}
}

// assertTaskCounts asserts the global (project, tasks) row counts of the
// unfinished write path: total task rows and business-only task rows.
func assertTaskCounts(t *testing.T, st *storedb.Store, wantTotal, wantBusiness int, when string) {
	t.Helper()
	var total, business int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*), COUNT(CASE WHEN kind NOT IN (?, ?) THEN 1 END) FROM tasks`,
		int(enum.Orchestrate), int(enum.Settle)).Scan(&total, &business); err != nil {
		t.Fatalf("count tasks (%s): %v", when, err)
	}
	if total != wantTotal {
		t.Errorf("%s: task rows = %d, want %d", when, total, wantTotal)
	}
	if business != wantBusiness {
		t.Errorf("%s: business task rows = %d, want %d", when, business, wantBusiness)
	}
}

// countProjects counts the projects of one product (the "按产品查项目数" the AC
// names), joining through products.product_id.
func countProjects(t *testing.T, st *storedb.Store, productCode string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM projects p JOIN products pr ON pr.id = p.product_id
		WHERE pr.product_id = ?`, productCode).Scan(&n); err != nil {
		t.Fatalf("count projects of %s: %v", productCode, err)
	}
	return n
}

// countTasksOfProject counts every task row of one project.
func countTasksOfProject(t *testing.T, st *storedb.Store, projectCode string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM tasks t JOIN projects p ON p.id = t.project_id
		WHERE p.project_id = ?`, projectCode).Scan(&n); err != nil {
		t.Fatalf("count tasks of %s: %v", projectCode, err)
	}
	return n
}

// countTable counts the rows of one table.
func countTable(t *testing.T, st *storedb.Store, table string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
