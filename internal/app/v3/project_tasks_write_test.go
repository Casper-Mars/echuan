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

// Issue #229, third card of the split: the pre-filled tasks of a combined
// create-project request are written in the project transaction, in the stable
// topological order computed before it, together with their dependency edges and
// their attachments. The cases below pin the four properties the contract names —
// where the tasks land (AC1), the attachment they carry (AC2), the order they are
// inserted in, and the two error faces over the write path (whitelist 400, taken
// id 409) plus the attachment refusals — and the rollback that makes all of them
// all-or-nothing (AC8 / AC20).

// newWriteTestProjects returns a project service on the built-in flow, which is
// what the contract's examples use: its intake stage accepts requirement only, so
// a task of another kind is the whitelist refusal of §6 row 11.
func newWriteTestProjects(t *testing.T, now *time.Time) (*ProjectService, *Service) {
	t.Helper()
	tasks, st := newTestService(t, now)
	projects := NewProjectService(st).WithClock(func() time.Time { return *now })
	return projects, tasks
}

// tableSnapshot is the row count of every table the write step touches, so a
// refused request can be compared against the state it found: a request that
// fails on its third task must leave the first two nowhere.
type tableSnapshot struct {
	projects    int
	stages      int
	tasks       int
	deps        int
	attachments int
}

func snapshotTables(t *testing.T, st *storedb.Store) tableSnapshot {
	t.Helper()
	return tableSnapshot{
		projects:    countTable(t, st, "projects"),
		stages:      countTable(t, st, "project_stages"),
		tasks:       countTable(t, st, "tasks"),
		deps:        countTable(t, st, "task_deps"),
		attachments: countTable(t, st, "attachments"),
	}
}

// TestCreateProjectWithOneTaskIsAC1 is AC1: a single requirement task produces a
// project with three stage rows (only the first open) and exactly one business
// task — same kind, same title, attached to the first stage.
func TestCreateProjectWithOneTaskIsAC1(t *testing.T) {
	now := testClock
	projects, _ := newWriteTestProjects(t, &now)
	st := projects.st
	seedProductOnly(t, st, "APP")

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "一条需求任务",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "写需求", TaskID: "t_req"},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	stages, err := storev3.ListProjectStages(context.Background(), st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("ListProjectStages: %v", err)
	}
	if len(stages) != 3 {
		t.Fatalf("stage rows = %d, want 3", len(stages))
	}
	for i, stage := range stages {
		want := enum.StagePending
		if i == 0 {
			want = enum.StageOpen
		}
		if stage.Status != want {
			t.Errorf("stage %d status = %s, want %s", i, stage.Status, want)
		}
	}

	tasks, err := storev3.ListTasks(context.Background(), st.Read(), storev3.TaskFilter{ProjectID: project.ProjectID})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d, want exactly the one pre-filled task", len(tasks))
	}
	task := tasks[0]
	if task.TaskID != "t_req" || task.Kind != enum.Requirement || task.Title != "写需求" {
		t.Errorf("task = %+v, want t_req / requirement / 写需求", task)
	}
	if task.ProjectStage == nil || *task.ProjectStage != stages[0].StageID {
		t.Errorf("task stage = %v, want the open stage %s", task.ProjectStage, stages[0].StageID)
	}
	if task.Status != enum.Ready {
		t.Errorf("task status = %s, want ready (it waits for nothing)", task.Status)
	}

	// AC3: the stage opened without its orchestration card, and its opened note is
	// still there — just without a task id.
	if got := countTasksOfProject(t, st, project.ProjectID); got != 1 {
		t.Errorf("tasks of %s = %d, want 1 (no orchestration card)", project.ProjectID, got)
	}
	notes := stages[0].NotesJSON
	if !strings.Contains(notes, `"action":"opened"`) {
		t.Errorf("opened note = %s, want an opened entry", notes)
	}
	if strings.Contains(notes, `"task"`) {
		t.Errorf("opened note = %s, must not name a task (no card was created)", notes)
	}
}

// TestCreateProjectTaskAttachmentIsAC2 is AC2: the attachment a pre-filled task
// carries is written with the material and the role of the request, and the
// project material view derives it back through the task that owns it.
func TestCreateProjectTaskAttachmentIsAC2(t *testing.T) {
	now := testClock
	projects, tasksSvc := newWriteTestProjects(t, &now)
	st := projects.st
	seedProductOnly(t, st, "APP")
	createMaterial(t, tasksSvc, "m_req")

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "带附件的任务",
		Tasks: []CreateProjectTaskRequest{{
			Kind: "requirement", Title: "写需求", TaskID: "t_req",
			Attachments: []CreateProjectTaskAttachment{{MaterialID: "m_req", Role: "input", SortNo: 1}},
		}},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	attachments, err := tasksSvc.Attachments(context.Background(), "t_req")
	if err != nil {
		t.Fatalf("Attachments: %v", err)
	}
	if len(attachments) != 1 {
		t.Fatalf("attachments of t_req = %d, want 1", len(attachments))
	}
	if attachments[0].MaterialID != "m_req" || attachments[0].Role != enum.Input {
		t.Errorf("attachment = %+v, want m_req / input", attachments[0])
	}

	refs, err := tasksSvc.ProjectMaterials(context.Background(), project.ProjectID, nil)
	if err != nil {
		t.Fatalf("ProjectMaterials: %v", err)
	}
	if len(refs) != 1 {
		t.Fatalf("project materials = %d, want 1", len(refs))
	}
	if refs[0].MaterialID != "m_req" || refs[0].TaskID != "t_req" || refs[0].Role != enum.Input {
		t.Errorf("project material = %+v, want m_req / t_req / input", refs[0])
	}
}

// TestCreateProjectTasksInsertedInTopologicalOrder pins the §1.3 insertion order:
// the tasks are written in the order orderProjectTasks produced, not in the order
// the client sent them. The request below names B before A while B depends on A,
// so the only way the request can succeed is A being written first — a store that
// re-sorted by request position would fail to resolve B's dependency.
func TestCreateProjectTasksInsertedInTopologicalOrder(t *testing.T) {
	now := testClock
	projects, _ := newWriteTestProjects(t, &now)
	st := projects.st
	seedProductOnly(t, st, "APP")

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "B 在前但依赖 A",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "先做 B", TaskID: "t_b", DependsOn: []string{"t_a"}},
			{Kind: "requirement", Title: "后做 A", TaskID: "t_a"},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	taskA, err := storev3.GetTask(context.Background(), st.Read(), "t_a")
	if err != nil {
		t.Fatalf("GetTask t_a: %v", err)
	}
	taskB, err := storev3.GetTask(context.Background(), st.Read(), "t_b")
	if err != nil {
		t.Fatalf("GetTask t_b: %v", err)
	}
	if taskA.ID >= taskB.ID {
		t.Errorf("row ids: t_a = %d, t_b = %d; A must be inserted before B", taskA.ID, taskB.ID)
	}
	if taskA.Status != enum.Ready || taskB.Status != enum.Pending {
		t.Errorf("statuses = t_a %s / t_b %s, want ready / pending", taskA.Status, taskB.Status)
	}
	deps, err := storev3.ListDependencies(context.Background(), st.Read(), "t_b")
	if err != nil {
		t.Fatalf("ListDependencies: %v", err)
	}
	if len(deps) != 1 || deps[0] != "t_a" {
		t.Errorf("dependencies of t_b = %v, want [t_a]", deps)
	}
	if got := countTasksOfProject(t, st, project.ProjectID); got != 2 {
		t.Errorf("tasks of %s = %d, want 2", project.ProjectID, got)
	}
}

// TestCreateProjectTaskKindNotInStage is the whitelist face of §6 row 11 (AC8 /
// AC20): a task whose kind is outside the stage whitelist is a 400
// kind_not_in_stage naming tasks[i].kind — and because the write is one
// transaction, the two legal tasks in front of it leave nothing behind either.
func TestCreateProjectTaskKindNotInStage(t *testing.T) {
	now := testClock
	projects, _ := newWriteTestProjects(t, &now)
	st := projects.st
	seedProductOnly(t, st, "APP")

	projectsBefore := countProjects(t, st, "APP")
	before := snapshotTables(t, st)

	_, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "第三条不在白名单",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "一", TaskID: "t_1"},
			{Kind: "requirement", Title: "二", TaskID: "t_2"},
			{Kind: "design", Title: "三", TaskID: "t_3"},
		},
	})
	if err == nil {
		t.Fatal("CreateProject accepted a kind outside the stage whitelist")
	}
	if got := StatusOf(err); got != 400 {
		t.Errorf("status = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "kind_not_in_stage" {
		t.Errorf("code = %q, want kind_not_in_stage (400 for the combined request)", got)
	}
	if got := FieldOf(err); got != "tasks[2].kind" {
		t.Errorf("field = %q, want tasks[2].kind", got)
	}
	for _, want := range []string{"方案(design)", "立项", "需求(requirement)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message = %q, want it to contain %q", err.Error(), want)
		}
	}

	// AC8 / AC20: the whole request is rolled back — not a single project, stage
	// row, task, dependency edge or attachment from the two legal tasks survives.
	if got := countProjects(t, st, "APP"); got != projectsBefore {
		t.Errorf("projects of APP = %d, want %d", got, projectsBefore)
	}
	if after := snapshotTables(t, st); after != before {
		t.Errorf("row counts = %+v, want %+v (nothing written)", after, before)
	}
}

// TestCreateProjectTaskIDCollision is the taken-task-id face of §6 row 14: a task
// id that already exists in the table is a 409 conflict naming tasks[i].task_id,
// the existing task keeps its content and status, and the request writes nothing.
func TestCreateProjectTaskIDCollision(t *testing.T) {
	now := testClock
	projects, tasksSvc := newWriteTestProjects(t, &now)
	st := projects.st
	existing := seedProject(t, st, "OTHER")
	createReadyTask(t, tasksSvc, existing, "t_taken", enum.Design)
	before := snapshotTables(t, st)

	_, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "OTHER",
		Name:      "撞号",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "新的", TaskID: "t_new"},
			{Kind: "requirement", Title: "撞了", TaskID: "t_taken"},
		},
	})
	if err == nil {
		t.Fatal("CreateProject accepted a task_id that already exists")
	}
	if got := StatusOf(err); got != 409 {
		t.Errorf("status = %d (%v), want 409", got, err)
	}
	if got := CodeOf(err); got != "conflict" {
		t.Errorf("code = %q, want conflict", got)
	}
	if got := FieldOf(err); got != "tasks[1].task_id" {
		t.Errorf("field = %q, want tasks[1].task_id", got)
	}

	// The existing task is the one it was, and no row of the refused request landed.
	task, err := storev3.GetTask(context.Background(), st.Read(), "t_taken")
	if err != nil {
		t.Fatalf("GetTask t_taken: %v", err)
	}
	if task.Kind != enum.Design || task.Title != "t_taken" || task.Status != enum.Ready {
		t.Errorf("existing task = %+v, want it unchanged", task)
	}
	if after := snapshotTables(t, st); after != before {
		t.Errorf("row counts = %+v, want %+v (request rolled back)", after, before)
	}
	if _, err := storev3.GetTask(context.Background(), st.Read(), "t_new"); err == nil {
		t.Error("t_new exists, want the whole request rolled back")
	}
}

// TestCreateProjectTaskAttachmentRefusals covers the two attachment error faces of
// §6: a material that does not exist is a 400 naming
// tasks[i].attachments[j].material_id (resolved inside the transaction, so the
// rule and the row never disagree), and a role outside input / output is a 400
// naming tasks[i].attachments[j].role. Neither leaves a row behind.
func TestCreateProjectTaskAttachmentRefusals(t *testing.T) {
	cases := []struct {
		name       string
		attachment CreateProjectTaskAttachment
		wantCode   string
		wantField  string
	}{
		{
			name:       "material does not exist",
			attachment: CreateProjectTaskAttachment{MaterialID: "m_ghost", Role: "input"},
			wantCode:   "invalid_argument",
			wantField:  "tasks[0].attachments[0].material_id",
		},
		{
			name:       "role is not input or output",
			attachment: CreateProjectTaskAttachment{MaterialID: "m_req", Role: "whatever"},
			wantCode:   "invalid_argument",
			wantField:  "tasks[0].attachments[0].role",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := testClock
			projects, tasksSvc := newWriteTestProjects(t, &now)
			st := projects.st
			seedProductOnly(t, st, "APP")
			createMaterial(t, tasksSvc, "m_req")
			before := snapshotTables(t, st)

			_, err := projects.CreateProject(context.Background(), CreateProjectRequest{
				ProductID: "APP",
				Name:      "附件被拒",
				Tasks: []CreateProjectTaskRequest{{
					Kind: "requirement", Title: "写需求", TaskID: "t_req",
					Attachments: []CreateProjectTaskAttachment{tc.attachment},
				}},
			})
			if err == nil {
				t.Fatal("CreateProject accepted an invalid attachment")
			}
			if got := StatusOf(err); got != 400 {
				t.Errorf("status = %d (%v), want 400", got, err)
			}
			if got := CodeOf(err); got != tc.wantCode {
				t.Errorf("code = %q, want %q", got, tc.wantCode)
			}
			if got := FieldOf(err); got != tc.wantField {
				t.Errorf("field = %q, want %q", got, tc.wantField)
			}
			if after := snapshotTables(t, st); after != before {
				t.Errorf("row counts = %+v, want %+v (nothing written)", after, before)
			}
		})
	}
}

// TestCreateProjectTaskAttempts pins the attempt budget rule of §1.3: an explicit
// max_attempts wins, an omitted one resolves to the configured limit (never the
// store's bare fallback), exactly like POST /v1/tasks.
func TestCreateProjectTaskAttempts(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	seedProductOnly(t, st, "APP")
	projects := NewProjectService(st).WithClock(func() time.Time { return now }).WithMaxAttempts(5)

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "重试预算",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "默认预算", TaskID: "t_default"},
			{Kind: "requirement", Title: "显式预算", TaskID: "t_explicit", MaxAttempts: 7},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	for id, want := range map[string]int{"t_default": 5, "t_explicit": 7} {
		task, err := storev3.GetTask(context.Background(), st.Read(), id)
		if err != nil {
			t.Fatalf("GetTask %s: %v", id, err)
		}
		if task.MaxAttempts != want {
			t.Errorf("%s max_attempts = %d, want %d", id, task.MaxAttempts, want)
		}
	}
	if got := countTasksOfProject(t, st, project.ProjectID); got != 2 {
		t.Errorf("tasks of %s = %d, want 2", project.ProjectID, got)
	}
}
