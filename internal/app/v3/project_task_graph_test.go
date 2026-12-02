package v3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// Issue #229, second card of the split: the request-local dependency graph of a
// pre-filled task list. The pure tests below pin §4 — which depends_on entry is
// legal, and which insertion order the graph produces — with no database at all;
// the two service tests at the end pin the wiring (the ids that already exist are
// looked up read-only before the transaction, and the ordered tasks are the ones
// the write step inserts).

// graphTask builds one normalised pre-filled task exactly as validateProjectTasks
// hands it to the graph: an explicit id unless a generated one is asked for.
func graphTask(id string, deps ...string) CreateProjectTask {
	return CreateProjectTask{TaskID: id, Kind: enum.Requirement, Title: id, DependsOn: deps}
}

// taskIDs renders the ids of an ordered list, which is what the order assertion
// compares.
func taskIDs(tasks []CreateProjectTask) []string {
	ids := make([]string, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.TaskID)
	}
	return ids
}

func assertTaskOrder(t *testing.T, got []CreateProjectTask, want ...string) {
	t.Helper()
	gotIDs := taskIDs(got)
	if len(gotIDs) != len(want) {
		t.Fatalf("order = %v, want %v", gotIDs, want)
	}
	for i := range want {
		if gotIDs[i] != want[i] {
			t.Fatalf("order = %v, want %v", gotIDs, want)
		}
	}
}

// TestOrderProjectTasksStableOrder covers AC12: a dependent listed before its
// dependency is inserted after it, same-layer tasks keep the request order, and a
// dependency on a task that already exists in the table does not push a pre-filled
// task to a later layer (that task is not part of this insert).
func TestOrderProjectTasksStableOrder(t *testing.T) {
	cases := []struct {
		name     string
		tasks    []CreateProjectTask
		existing map[string]struct{}
		want     []string
	}{
		{
			// AC12's own case: B depends on A but is listed first.
			name:  "dependent listed before its dependency",
			tasks: []CreateProjectTask{graphTask("t_b", "t_a"), graphTask("t_a")},
			want:  []string{"t_a", "t_b"},
		},
		{
			// AC12's second case: C, A and D are one layer — request order decides
			// — and B waits for A, so it moves behind the whole layer.
			name:  "same layer keeps request order",
			tasks: []CreateProjectTask{graphTask("t_c"), graphTask("t_a"), graphTask("t_b", "t_a"), graphTask("t_d")},
			want:  []string{"t_c", "t_a", "t_d", "t_b"},
		},
		{
			name:  "chain sent backwards",
			tasks: []CreateProjectTask{graphTask("t_c", "t_b"), graphTask("t_b", "t_a"), graphTask("t_a")},
			want:  []string{"t_a", "t_b", "t_c"},
		},
		{
			name:  "independent tasks keep request order",
			tasks: []CreateProjectTask{graphTask("t_b"), graphTask("t_a"), graphTask("t_c")},
			want:  []string{"t_b", "t_a", "t_c"},
		},
		{
			// The layer comes from the request's own graph only: depending on an
			// id that already exists in the task table constrains nothing here,
			// because that row is not part of this insert.
			name:     "existing dependency imposes no layer",
			tasks:    []CreateProjectTask{graphTask("t_b", "t_seed"), graphTask("t_a")},
			existing: map[string]struct{}{"t_seed": {}},
			want:     []string{"t_b", "t_a"},
		},
		{
			// A diamond: both middle tasks keep the request order, and the join
			// task waits for the whole layer.
			name: "diamond keeps every layer stable",
			tasks: []CreateProjectTask{
				graphTask("t_join", "t_left", "t_right"),
				graphTask("t_right", "t_top"),
				graphTask("t_left", "t_top"),
				graphTask("t_top"),
			},
			want: []string{"t_top", "t_right", "t_left", "t_join"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := orderProjectTasks(tc.tasks, tc.existing)
			if err != nil {
				t.Fatalf("orderProjectTasks: %v", err)
			}
			assertTaskOrder(t, got, tc.want...)
		})
	}
}

// TestOrderProjectTasksIsRepeatable pins the "same input, same output" half of
// AC12: the sequence is reproducible run after run, which is what lets the write
// card reuse it inside its transaction instead of inventing its own.
func TestOrderProjectTasksIsRepeatable(t *testing.T) {
	tasks := []CreateProjectTask{
		graphTask("t_d", "t_c", "t_seed"),
		graphTask("t_c", "t_b"),
		graphTask("t_a"),
		graphTask("t_b", "t_a"),
		graphTask("t_e"),
	}
	existing := map[string]struct{}{"t_seed": {}}

	first, err := orderProjectTasks(tasks, existing)
	if err != nil {
		t.Fatalf("orderProjectTasks: %v", err)
	}
	assertTaskOrder(t, first, "t_a", "t_e", "t_b", "t_c", "t_d")

	for i := 0; i < 20; i++ {
		again, err := orderProjectTasks(tasks, existing)
		if err != nil {
			t.Fatalf("orderProjectTasks (run %d): %v", i, err)
		}
		if got, want := strings.Join(taskIDs(again), ","), strings.Join(taskIDs(first), ","); got != want {
			t.Fatalf("run %d order = %s, want %s (the order must be reproducible)", i, got, want)
		}
	}
}

// TestOrderProjectTasksRejectsBadDependencies covers AC10 and the §3 rules as the
// judgement layer sees them: every illegal depends_on entry is a 400
// invalid_argument whose details.field is tasks[i].depends_on of the offending
// task — the real index — and whose reason says what is wrong (the missing id for
// an unknown reference, the path for a cycle).
func TestOrderProjectTasksRejectsBadDependencies(t *testing.T) {
	cases := []struct {
		name     string
		tasks    []CreateProjectTask
		existing map[string]struct{}
		wantFile string
		wantText []string
	}{
		{
			name:     "self reference",
			tasks:    []CreateProjectTask{graphTask("t_a"), graphTask("t_b", "t_b")},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"自己", "t_b"},
		},
		{
			name:     "duplicate id inside one depends_on",
			tasks:    []CreateProjectTask{graphTask("t_a"), graphTask("t_b", "t_a", "t_a")},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"重复", "t_a"},
		},
		{
			name:     "empty entry",
			tasks:    []CreateProjectTask{graphTask("t_a"), graphTask("t_b", "")},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"空字符串"},
		},
		{
			name:     "blank entry",
			tasks:    []CreateProjectTask{graphTask("t_a", "   ")},
			wantFile: "tasks[0].depends_on",
			wantText: []string{"空字符串"},
		},
		{
			name:     "unknown id",
			tasks:    []CreateProjectTask{graphTask("t_a"), graphTask("t_b", "t_ghost")},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"不存在", "t_ghost"},
		},
		{
			// §4: a generated id cannot be referenced — the caller never learns
			// it, so it is not part of the set a request may point at.
			name: "generated id is not referencable",
			tasks: []CreateProjectTask{
				{TaskID: "t_gen", TaskIDGenerated: true, Kind: enum.Requirement, Title: "生成"},
				graphTask("t_b", "t_gen"),
			},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"不存在", "t_gen"},
		},
		{
			name:     "two-task cycle",
			tasks:    []CreateProjectTask{graphTask("t_a", "t_b"), graphTask("t_b", "t_a")},
			wantFile: "tasks[0].depends_on",
			wantText: []string{"循环依赖", "t_a → t_b → t_a"},
		},
		{
			name: "three-task cycle",
			tasks: []CreateProjectTask{
				graphTask("t_a", "t_c"),
				graphTask("t_b", "t_a"),
				graphTask("t_c", "t_b"),
			},
			wantFile: "tasks[0].depends_on",
			wantText: []string{"循环依赖", "t_a → t_c → t_b → t_a"},
		},
		{
			// The cycle is reported on a task that is actually in it, not on the
			// task that merely waits for the cycle.
			name: "cycle behind a downstream task",
			tasks: []CreateProjectTask{
				graphTask("t_down", "t_a"),
				graphTask("t_a", "t_b"),
				graphTask("t_b", "t_a"),
			},
			wantFile: "tasks[1].depends_on",
			wantText: []string{"循环依赖", "t_a → t_b → t_a"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := orderProjectTasks(tc.tasks, tc.existing)
			if err == nil {
				t.Fatal("orderProjectTasks accepted an illegal depends_on")
			}
			if got := StatusOf(err); got != 400 {
				t.Errorf("status = %d (%v), want 400", got, err)
			}
			if got := CodeOf(err); got != "invalid_argument" {
				t.Errorf("code = %q, want invalid_argument", got)
			}
			if got := FieldOf(err); got != tc.wantFile {
				t.Errorf("field = %q, want %q", got, tc.wantFile)
			}
			for _, want := range tc.wantText {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("message = %q, want it to contain %q", err.Error(), want)
				}
			}
		})
	}
}

// TestCreateProjectTaskDepsUnknownReferenceWritesNothing is AC10 at the service
// layer: a depends_on entry that names neither a task of this request nor an
// existing task answers 400 invalid_argument at tasks[i].depends_on, and the
// project count of the product is unchanged — nothing was written.
func TestCreateProjectTaskDepsUnknownReferenceWritesNothing(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	seedProductOnly(t, st, "APP")
	projects := NewProjectService(st).WithClock(func() time.Time { return now }).WithFlow(testFlow(t))

	before := countProjects(t, st, "APP")
	tasksBefore := countTable(t, st, "tasks")

	_, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP",
		Name:      "依赖了不存在的任务",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "requirement", Title: "需求", TaskID: "t_req"},
			{Kind: "dev", Title: "开发", TaskID: "t_dev", DependsOn: []string{"t_ghost"}},
		},
	})
	if err == nil {
		t.Fatal("CreateProject accepted a depends_on pointing at no task")
	}
	if got := StatusOf(err); got != 400 {
		t.Errorf("status = %d (%v), want 400", got, err)
	}
	if got := CodeOf(err); got != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", got)
	}
	if got := FieldOf(err); got != "tasks[1].depends_on" {
		t.Errorf("field = %q, want tasks[1].depends_on", got)
	}
	if !strings.Contains(err.Error(), "t_ghost") {
		t.Errorf("message = %q, want it to name the missing id", err.Error())
	}

	if got := countProjects(t, st, "APP"); got != before {
		t.Errorf("projects of APP = %d, want %d (nothing is written)", got, before)
	}
	if got := countTable(t, st, "tasks"); got != tasksBefore {
		t.Errorf("tasks = %d, want %d (nothing is written)", got, tasksBefore)
	}
}

// TestCreateProjectTaskDepsOnExistingTask is AC10's positive half: a depends_on
// entry may name a task that already exists — in this test one of another project,
// because §11 R3 keeps the lookup global for now — and the request passes.
//
// The write step resolves that edge like any other: nothing inside the request has
// to be ordered for it (the dependency is already there), so the pre-filled task
// lands in the first layer, waiting for the seeded task.
func TestCreateProjectTaskDepsOnExistingTask(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	projects := NewProjectService(st).WithClock(func() time.Time { return now }).WithFlow(testFlow(t))

	// The dependency lives in a different project on purpose.
	otherProject := seedProject(t, st, "OTHER")
	createReadyTask(t, svc, otherProject, "t_seed", enum.Design)

	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "OTHER",
		Name:      "依赖别的项目的任务",
		Tasks: []CreateProjectTaskRequest{
			{Kind: "design", Title: "下游", TaskID: "t_down", DependsOn: []string{"t_seed"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if project.ProjectID == otherProject {
		t.Fatalf("project = %s, want a new project next to %s", project.ProjectID, otherProject)
	}

	// The seeded task is untouched, the pre-filled task is written, and the edge to
	// the task outside this request is resolved: the card exists and waits (pending)
	// for a dependency that is not done.
	if got := countTable(t, st, "tasks"); got != 2 {
		t.Errorf("tasks = %d, want 2 (the seeded task and the pre-filled one)", got)
	}
	if got := countTasksOfProject(t, st, project.ProjectID); got != 1 {
		t.Errorf("tasks of %s = %d, want 1 (the pre-filled task)", project.ProjectID, got)
	}
	deps, err := storev3.ListDependencies(context.Background(), st.Read(), "t_down")
	if err != nil {
		t.Fatalf("ListDependencies: %v", err)
	}
	if len(deps) != 1 || deps[0] != "t_seed" {
		t.Errorf("dependencies of t_down = %v, want [t_seed]", deps)
	}
	down, err := storev3.GetTask(context.Background(), st.Read(), "t_down")
	if err != nil {
		t.Fatalf("GetTask t_down: %v", err)
	}
	if down.Status != enum.Pending {
		t.Errorf("t_down status = %s, want pending (its dependency is not done)", down.Status)
	}
}
