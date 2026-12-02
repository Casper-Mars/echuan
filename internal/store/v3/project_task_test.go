package v3

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// The write step of the combined create-project request (issue #229 §1.3) inside
// the store: the pre-filled tasks, their dependency edges and their attachments
// are written in the project transaction, in the order the caller hands them over.
// These cases pin the store's own contract — order taken as given, one
// transaction, and every failure named by the index of the request it belongs to.

// projectWriteStages is the stage sequence these cases materialise: one open stage
// whose whitelist accepts requirement, like the built-in intake stage.
func projectWriteStages(code string) []NewStage {
	return []NewStage{{
		StageID:     "ps_" + code + "_intake",
		FlowStageID: 1,
		Key:         "intake",
		Label:       "立项",
		Ordinal:     1,
		KindIDs:     []int{int(enum.Requirement)},
	}}
}

// seedMaterial inserts one material row and returns its business id.
func seedMaterial(t *testing.T, st *storedb.Store, materialID string) string {
	t.Helper()
	if _, err := CreateMaterialRecord(context.Background(), st, CreateMaterialInput{
		MaterialID: materialID,
		Kind:       enum.MaterialRequirement,
		Version:    1,
		Title:      materialID,
		Sha256:     "sha-" + materialID,
		Size:       1,
		Path:       "/tmp/" + materialID,
		UploadedBy: "tester",
		Now:        testNow,
	}); err != nil {
		t.Fatalf("seed material %s: %v", materialID, err)
	}
	return materialID
}

// rowCounts is the row count of every table the write step touches.
type rowCounts struct {
	projects    int
	stages      int
	tasks       int
	deps        int
	attachments int
}

func countRowsNow(t *testing.T, st *storedb.Store) rowCounts {
	t.Helper()
	count := func(table string) int {
		t.Helper()
		var n int
		if err := st.Read().QueryRowContext(context.Background(),
			"SELECT COUNT(*) FROM "+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}
	return rowCounts{
		projects:    count("projects"),
		stages:      count("project_stages"),
		tasks:       count("tasks"),
		deps:        count("task_deps"),
		attachments: count("attachments"),
	}
}

// TestCreateProjectWritesPreFilledTasksInGivenOrder pins the store half of the
// insertion order: the slice is written as given — never re-sorted — with the
// dependency edge resolved against the task written before it, the attachment
// linked to the card that owns it, and the card assigned to the stage the project
// just opened. No orchestration card is created for a pre-filled stage, but the
// stage's opened note is still written.
func TestCreateProjectWritesPreFilledTasksInGivenOrder(t *testing.T) {
	st := testStore(t)
	seedProduct(t, st, "APP")
	material := seedMaterial(t, st, "m_req")

	project, err := CreateProject(context.Background(), st, CreateProjectInput{
		ProductID: "APP",
		Name:      "带任务",
		Actor:     "tester",
		Now:       testNow,
		Stages:    projectWriteStages("APP"),
		Tasks: []NewProjectTask{
			{Index: 1, TaskID: "t_a", Kind: enum.Requirement, Title: "先做 A", MaxAttempts: 3},
			{
				Index: 0, TaskID: "t_b", Kind: enum.Requirement, Title: "后做 B",
				MaxAttempts: 3, DependsOn: []string{"t_a"},
				Attachments: []NewProjectAttachment{{Index: 0, MaterialID: material, Role: enum.Input, SortNo: 1}},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	a, err := GetTask(context.Background(), st.Read(), "t_a")
	if err != nil {
		t.Fatalf("GetTask t_a: %v", err)
	}
	b, err := GetTask(context.Background(), st.Read(), "t_b")
	if err != nil {
		t.Fatalf("GetTask t_b: %v", err)
	}
	if a.ID >= b.ID {
		t.Errorf("row ids: t_a = %d, t_b = %d; the slice order must be the insertion order", a.ID, b.ID)
	}
	if a.ProjectStage == nil || *a.ProjectStage != "ps_APP_intake" {
		t.Errorf("t_a stage = %v, want ps_APP_intake", a.ProjectStage)
	}
	if a.Status != enum.Ready || b.Status != enum.Pending {
		t.Errorf("statuses = t_a %s / t_b %s, want ready / pending", a.Status, b.Status)
	}
	deps, err := ListDependencies(context.Background(), st.Read(), "t_b")
	if err != nil {
		t.Fatalf("ListDependencies: %v", err)
	}
	if len(deps) != 1 || deps[0] != "t_a" {
		t.Errorf("dependencies of t_b = %v, want [t_a]", deps)
	}

	attachments, err := ListTaskAttachments(context.Background(), st.Read(), "t_b", nil)
	if err != nil {
		t.Fatalf("ListTaskAttachments: %v", err)
	}
	if len(attachments) != 1 || attachments[0].Role != enum.Input {
		t.Fatalf("attachments of t_b = %+v, want one input attachment", attachments)
	}
	if m, err := GetMaterialByID(context.Background(), st.Read(), attachments[0].MaterialID); err != nil ||
		m.MaterialID != material {
		t.Errorf("attachment material = %v (%v), want %s", m.MaterialID, err, material)
	}

	// The stage opened without a card: no orchestration task, but the opened note.
	var cards int
	if err := st.Read().QueryRowContext(context.Background(),
		"SELECT COUNT(*) FROM tasks WHERE kind = ?", int(enum.Orchestrate)).Scan(&cards); err != nil {
		t.Fatalf("count orchestration cards: %v", err)
	}
	if cards != 0 {
		t.Errorf("orchestration cards = %d, want 0", cards)
	}
	var notes string
	if err := st.Read().QueryRowContext(context.Background(),
		"SELECT notes_json FROM project_stages WHERE stage_id = ?", "ps_APP_intake").Scan(&notes); err != nil {
		t.Fatalf("read stage notes: %v", err)
	}
	if !strings.Contains(notes, `"action":"opened"`) || strings.Contains(notes, `"task"`) {
		t.Errorf("stage notes = %s, want an opened entry without a task", notes)
	}
	if got := countProjectTasks(t, st, project.ProjectID); got != 2 {
		t.Errorf("tasks of %s = %d, want 2", project.ProjectID, got)
	}
}

// countProjectTasks counts every task row of one project.
func countProjectTasks(t *testing.T, st *storedb.Store, projectCode string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM tasks t JOIN projects p ON p.id = t.project_id
		 WHERE p.project_id = ?`, projectCode).Scan(&n); err != nil {
		t.Fatalf("count tasks of %s: %v", projectCode, err)
	}
	return n
}

// TestCreateProjectWriteStepRollsBackWholeRequest is AC8 / AC20 at the store
// level: the second task names a kind the stage does not accept, so the answer is
// the whitelist refusal wrapped with that task's index — and the project, its
// stage row, the first task and every edge are rolled back with it.
func TestCreateProjectWriteStepRollsBackWholeRequest(t *testing.T) {
	st := testStore(t)
	seedProduct(t, st, "APP")
	before := countRowsNow(t, st)

	_, err := CreateProject(context.Background(), st, CreateProjectInput{
		ProductID: "APP",
		Name:      "第二条非法",
		Now:       testNow,
		Stages:    projectWriteStages("APP"),
		Tasks: []NewProjectTask{
			{Index: 0, TaskID: "t_ok", Kind: enum.Requirement, Title: "合法", MaxAttempts: 3},
			{Index: 1, TaskID: "t_bad", Kind: enum.Design, Title: "不在白名单", MaxAttempts: 3,
				DependsOn: []string{"t_ok"}},
		},
	})
	if err == nil {
		t.Fatal("CreateProject accepted a kind outside the stage whitelist")
	}
	var writeErr *ProjectTaskWriteError
	if !errors.As(err, &writeErr) {
		t.Fatalf("error = %v, want a *ProjectTaskWriteError", err)
	}
	if writeErr.TaskIndex != 1 || writeErr.HasAttachment {
		t.Errorf("write error = %+v, want task index 1 and no attachment index", writeErr)
	}
	if !errors.Is(err, ErrKindNotInStage) {
		t.Errorf("error = %v, want it to wrap ErrKindNotInStage", err)
	}
	var kindErr *KindNotInStageError
	if !errors.As(err, &kindErr) {
		t.Fatalf("error = %v, want it to carry the *KindNotInStageError", err)
	}
	if kindErr.Kind != enum.Design || kindErr.StageLabel != "立项" {
		t.Errorf("kind error = %+v, want design refused by 立项", kindErr)
	}
	if after := countRowsNow(t, st); after != before {
		t.Errorf("row counts = %+v, want %+v (whole request rolled back)", after, before)
	}
}

// TestCreateProjectAttachmentNamesTheAttachment is the attachment face: a material
// that does not exist is refused inside the transaction and the error names both
// the task and the attachment — which is what the application layer turns into
// tasks[i].attachments[j].material_id. Nothing is written.
func TestCreateProjectAttachmentNamesTheAttachment(t *testing.T) {
	st := testStore(t)
	seedProduct(t, st, "APP")
	before := countRowsNow(t, st)

	_, err := CreateProject(context.Background(), st, CreateProjectInput{
		ProductID: "APP",
		Name:      "素材不存在",
		Now:       testNow,
		Stages:    projectWriteStages("APP"),
		Tasks: []NewProjectTask{{
			Index: 0, TaskID: "t_a", Kind: enum.Requirement, Title: "带附件", MaxAttempts: 3,
			Attachments: []NewProjectAttachment{{Index: 2, MaterialID: "m_ghost", Role: enum.Input}},
		}},
	})
	if err == nil {
		t.Fatal("CreateProject accepted an attachment pointing at no material")
	}
	var writeErr *ProjectTaskWriteError
	if !errors.As(err, &writeErr) {
		t.Fatalf("error = %v, want a *ProjectTaskWriteError", err)
	}
	if !writeErr.HasAttachment || writeErr.TaskIndex != 0 || writeErr.AttachmentIndex != 2 {
		t.Errorf("write error = %+v, want tasks[0].attachments[2]", writeErr)
	}
	if !errors.Is(err, ErrMaterialNotFound) {
		t.Errorf("error = %v, want it to wrap ErrMaterialNotFound", err)
	}
	if after := countRowsNow(t, st); after != before {
		t.Errorf("row counts = %+v, want %+v (nothing written)", after, before)
	}
}

// TestCreateProjectTaskIDTaken is the conflict face: a task id the table already
// holds is refused with the unique violation wrapped and the index of the task
// that collided, and the request writes nothing.
func TestCreateProjectTaskIDTaken(t *testing.T) {
	st := testStore(t)
	seedProduct(t, st, "APP")
	existing, err := CreateProject(context.Background(), st, CreateProjectInput{
		ProductID: "APP",
		Name:      "先有的项目",
		Now:       testNow,
		Stages:    projectWriteStages("first"),
		Tasks:     []NewProjectTask{{Index: 0, TaskID: "t_taken", Kind: enum.Requirement, Title: "已有", MaxAttempts: 3}},
	})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	before := countRowsNow(t, st)

	_, err = CreateProject(context.Background(), st, CreateProjectInput{
		ProductID: "APP",
		Name:      "撞号",
		Now:       testNow,
		Stages:    projectWriteStages("second"),
		Tasks: []NewProjectTask{
			{Index: 0, TaskID: "t_new", Kind: enum.Requirement, Title: "新的", MaxAttempts: 3},
			{Index: 1, TaskID: "t_taken", Kind: enum.Requirement, Title: "撞了", MaxAttempts: 3},
		},
	})
	if err == nil {
		t.Fatal("CreateProject accepted a task_id that already exists")
	}
	var writeErr *ProjectTaskWriteError
	if !errors.As(err, &writeErr) {
		t.Fatalf("error = %v, want a *ProjectTaskWriteError", err)
	}
	if writeErr.TaskIndex != 1 {
		t.Errorf("write error = %+v, want task index 1", writeErr)
	}
	if !errors.Is(err, storedb.ErrUniqueViolation) {
		t.Errorf("error = %v, want it to wrap storedb.ErrUniqueViolation", err)
	}
	if after := countRowsNow(t, st); after != before {
		t.Errorf("row counts = %+v, want %+v (request rolled back)", after, before)
	}
	kept, err := GetTask(context.Background(), st.Read(), "t_taken")
	if err != nil {
		t.Fatalf("GetTask t_taken: %v", err)
	}
	if kept.Title != "已有" || kept.ProjectID != existing.ID {
		t.Errorf("existing task = %+v, want it unchanged in project %s", kept, existing.ProjectID)
	}
}
