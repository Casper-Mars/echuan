package v3

import (
	"context"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// This file is the B4 regression suite at the store layer: the update functions
// must put only the supplied columns into the SET list, so one field cannot
// blank the others. The same contract is asserted end-to-end in
// internal/api/v3_patch_api_test.go; here it is the SQL itself that is on
// trial, and here a regression fails with the column names instead of a JSON
// body.

func strPtr(v string) *string { return &v }

func intPtr(v int) *int { return &v }

// TestUpdateTaskContentPartial pins "only the supplied columns are written",
// including the explicit zero value, which must still clear its column.
func TestUpdateTaskContentPartial(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{ProductID: "APP", Name: "容器", Now: testNow})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_a", Kind: enum.Requirement, Title: "原",
		DescriptionMD: "原描述", ContextMD: "原上下文", Priority: 7, Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	titleOnly, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_a", Title: strPtr("改"), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent title: %v", err)
	}
	if titleOnly.Title != "改" {
		t.Errorf("title = %q, want 改", titleOnly.Title)
	}
	if titleOnly.DescriptionMD != "原描述" || titleOnly.ContextMD != "原上下文" || titleOnly.Priority != 7 {
		t.Fatalf("description_md=%q context_md=%q priority=%d, want the stored values",
			titleOnly.DescriptionMD, titleOnly.ContextMD, titleOnly.Priority)
	}

	// A supplied 0 is a value, not "absent": it clears priority and leaves the
	// columns the request did not mention alone.
	zeroed, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_a", Priority: intPtr(0), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent priority: %v", err)
	}
	if zeroed.Priority != 0 || zeroed.Title != "改" || zeroed.DescriptionMD != "原描述" || zeroed.ContextMD != "原上下文" {
		t.Fatalf("task = %+v, want priority cleared and the rest kept", zeroed)
	}
}

// TestUpdateTaskContentKeepsStartedConflict locks the other boundary: the
// status guard still answers ErrInvalidTransition (409) whatever fields arrive.
func TestUpdateTaskContentKeepsStartedConflict(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{ProductID: "APP", Name: "容器", Now: testNow})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_a", Kind: enum.Requirement, Title: "原", Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	// Claim is the real way into in_progress, and it keeps the lease invariant
	// (the CHECK constraint rejects a hand-written status bump).
	seedWorkerKinds(t, st, "w_a", testNow, enum.Requirement)
	if _, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Requirement, WorkerID: "w_a", LeaseID: "l_a", Now: testNow, LeaseUntil: testUntil,
	}); err != nil {
		t.Fatalf("claim: %v", err)
	}

	_, err = UpdateTaskContent(ctx, st, UpdateTaskContentInput{TaskID: "t_a", Title: strPtr("改"), Now: testNow})
	if err == nil {
		t.Fatal("UpdateTaskContent on an in_progress task = nil error, want ErrInvalidTransition")
	}
	task, getErr := GetTask(ctx, st.Read(), "t_a")
	if getErr != nil {
		t.Fatalf("GetTask: %v", getErr)
	}
	if task.Title != "原" {
		t.Fatalf("title = %q, want the untouched 原", task.Title)
	}
}

// TestUpdateProjectContextPartial pins the same rule for the project container:
// name alone keeps context_md and context_md alone keeps name.
func TestUpdateProjectContextPartial(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "原名", ContextMD: "原背景", Actor: "pm", Now: testNow,
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	if err := UpdateProjectContext(ctx, st, UpdateProjectInput{
		ProjectID: project.ProjectID, Name: strPtr("新名"), Actor: "cto", Now: testNow,
	}); err != nil {
		t.Fatalf("UpdateProjectContext name: %v", err)
	}
	renamed, err := GetProject(ctx, st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if renamed.Name != "新名" || renamed.ContextMD != "原背景" {
		t.Fatalf("project = %+v, want name 新名 and context_md kept", renamed)
	}

	if err := UpdateProjectContext(ctx, st, UpdateProjectInput{
		ProjectID: project.ProjectID, ContextMD: strPtr(""), Actor: "cto", Now: testNow,
	}); err != nil {
		t.Fatalf("UpdateProjectContext context_md: %v", err)
	}
	cleared, err := GetProject(ctx, st.Read(), project.ProjectID)
	if err != nil {
		t.Fatalf("GetProject after clear: %v", err)
	}
	if cleared.ContextMD != "" || cleared.Name != "新名" {
		t.Fatalf("project = %+v, want context_md cleared and name kept", cleared)
	}
}
