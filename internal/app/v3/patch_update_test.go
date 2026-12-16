package v3

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// This file is the B4 contract at the use-case layer: "nil = not supplied",
// "supplied zero value = clear", "nothing supplied = 400", "title / name still
// required when supplied". The end-to-end version lives in
// internal/api/v3_patch_api_test.go.

func strPtr(v string) *string { return &v }

func intPtr(v int) *int { return &v }

func TestUpdateTaskPartialKeepsUnsuppliedFields(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	projectID := seedProject(t, st, "APP")

	if _, err := svc.CreateTask(context.Background(), CreateTaskRequest{
		ProjectID: projectID, TaskID: "t_a", Kind: enum.Dev, Title: "原",
		DescriptionMD: "原描述", ContextMD: "原上下文", Priority: 7,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	updated, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", Title: strPtr("新标题"),
	})
	if err != nil {
		t.Fatalf("UpdateTask title only: %v", err)
	}
	if updated.Title != "新标题" {
		t.Errorf("title = %q, want 新标题", updated.Title)
	}
	if updated.DescriptionMD != "原描述" || updated.ContextMD != "原上下文" || updated.Priority != 7 {
		t.Fatalf("description_md=%q context_md=%q priority=%d, want the stored values (B4)",
			updated.DescriptionMD, updated.ContextMD, updated.Priority)
	}

	// The watershed: priority=0 is a value, and it is the only field sent.
	cleared, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", Priority: intPtr(0),
	})
	if err != nil {
		t.Fatalf("UpdateTask priority 0: %v", err)
	}
	if cleared.Priority != 0 || cleared.Title != "新标题" || cleared.ContextMD != "原上下文" {
		t.Fatalf("task = %+v, want priority cleared and the rest kept", cleared)
	}

	// "" clears the text columns.
	emptied, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", DescriptionMD: strPtr(""), ContextMD: strPtr(""),
	})
	if err != nil {
		t.Fatalf("UpdateTask empty strings: %v", err)
	}
	if emptied.DescriptionMD != "" || emptied.ContextMD != "" || emptied.Title != "新标题" {
		t.Fatalf("task = %+v, want the two text columns cleared", emptied)
	}
}

func TestUpdateTaskRejectsEmptyPatchAndBlankTitle(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	projectID := seedProject(t, st, "APP")
	createReadyTask(t, svc, projectID, "t_a", enum.Dev)

	// Nothing supplied is not "patch nothing": it is a request the caller has to
	// fix (B4 keeps the pre-existing 400).
	_, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{TaskID: "t_a"})
	if got := StatusOf(err); got != 400 {
		t.Fatalf("empty patch = %d (%v), want 400", got, err)
	}
	if field := FieldOf(err); field != "body" {
		t.Errorf("empty patch field = %q, want body", field)
	}

	// A null title is "not supplied"; a blank title is supplied and invalid.
	_, err = svc.UpdateTask(context.Background(), UpdateTaskRequest{TaskID: "t_a", Title: strPtr("   ")})
	if got := StatusOf(err); got != 400 {
		t.Fatalf("blank title = %d (%v), want 400", got, err)
	}
	task, getErr := svc.GetTask(context.Background(), "t_a")
	if getErr != nil {
		t.Fatalf("GetTask: %v", getErr)
	}
	if task.Title != "t_a" {
		t.Fatalf("title = %q, want the seeded t_a (a rejected patch must not write)", task.Title)
	}
}

func TestUpdateProjectPartialKeepsUnsuppliedFields(t *testing.T) {
	now := testClock
	_, st := newTestService(t, &now)
	projects := NewProjectService(st).WithClock(func() time.Time { return now })
	seedProductOnly(t, st, "APP")
	project, err := projects.CreateProject(context.Background(), CreateProjectRequest{
		ProductID: "APP", Name: "原名", ContextMD: "原背景",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	renamed, err := projects.UpdateProject(context.Background(), UpdateProjectRequest{
		ProjectID: project.ProjectID, Name: strPtr("新名"),
	})
	if err != nil {
		t.Fatalf("UpdateProject name only: %v", err)
	}
	if renamed.Name != "新名" || renamed.ContextMD != "原背景" {
		t.Fatalf("project = %+v, want name 新名 and context_md kept (B4)", renamed)
	}

	recontexted, err := projects.UpdateProject(context.Background(), UpdateProjectRequest{
		ProjectID: project.ProjectID, ContextMD: strPtr("新背景"),
	})
	if err != nil {
		t.Fatalf("UpdateProject context_md only: %v", err)
	}
	if recontexted.Name != "新名" || recontexted.ContextMD != "新背景" {
		t.Fatalf("project = %+v, want name kept and context_md 新背景", recontexted)
	}

	// Boundaries: nothing supplied is a 400, a blank name is a 400.
	if _, err := projects.UpdateProject(context.Background(), UpdateProjectRequest{
		ProjectID: project.ProjectID,
	}); StatusOf(err) != 400 {
		t.Fatalf("empty patch = %v, want 400", err)
	}
	var appErr *Error
	if _, err := projects.UpdateProject(context.Background(), UpdateProjectRequest{
		ProjectID: project.ProjectID, Name: strPtr("  "),
	}); StatusOf(err) != 400 || !errors.As(err, &appErr) {
		t.Fatalf("blank name = %v, want 400", err)
	}
}

// TestUpdateTaskInReviewSucceedsAndInProgressConflicts is issue #297 §11.1 at the
// use-case layer: the store widened its status gate for in_review, so UpdateTask
// must carry that through (fields written, status untouched) while a card in a
// worker's hands still answers 409 conflict and writes nothing.
func TestUpdateTaskInReviewSucceedsAndInProgressConflicts(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	projectID := seedProject(t, st, "APP")
	if _, err := svc.CreateTask(context.Background(), CreateTaskRequest{
		ProjectID: projectID, TaskID: "t_a", Kind: enum.Dev, Title: "原",
		DescriptionMD: "原描述", ContextMD: "原上下文", Priority: 7,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	seedWorker(t, st, "w1")
	materialID := createMaterial(t, svc, "m_v1")
	claimed, err := svc.Claim(context.Background(), "w1", enum.Dev)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}

	// in_progress: the content is in a worker's hands, so the patch stays a 409
	// conflict and writes nothing.
	_, err = svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", Title: strPtr("worker-hands"),
	})
	if got := StatusOf(err); got != 409 {
		t.Fatalf("UpdateTask in_progress = %d (%v), want 409", got, err)
	}
	if code := CodeOf(err); code != "conflict" {
		t.Fatalf("in_progress code = %q, want conflict", code)
	}
	started, err := svc.GetTask(context.Background(), "t_a")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if started.Title != "原" || started.Status != enum.InProgress {
		t.Fatalf("rejected patch wrote: title=%q status=%s, want 原 / in_progress",
			started.Title, started.Status)
	}

	reported, err := svc.Report(context.Background(), "t_a", *claimed.LeaseID, materialID, "")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if reported.Status != enum.InReview {
		t.Fatalf("status after report = %s, want in_review", reported.Status)
	}

	updated, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", Title: strPtr("审核中改标题"),
	})
	if err != nil {
		t.Fatalf("UpdateTask in_review: %v", err)
	}
	if updated.Title != "审核中改标题" || updated.Status != enum.InReview {
		t.Fatalf("task = %+v, want title 审核中改标题 and status in_review", updated)
	}
	if updated.DescriptionMD != "原描述" || updated.ContextMD != "原上下文" || updated.Priority != 7 {
		t.Fatalf("description_md=%q context_md=%q priority=%d, want the stored values",
			updated.DescriptionMD, updated.ContextMD, updated.Priority)
	}

	cleared, err := svc.UpdateTask(context.Background(), UpdateTaskRequest{
		TaskID: "t_a", Priority: intPtr(0),
	})
	if err != nil {
		t.Fatalf("UpdateTask in_review priority 0: %v", err)
	}
	if cleared.Priority != 0 || cleared.Title != "审核中改标题" || cleared.Status != enum.InReview {
		t.Fatalf("task = %+v, want priority cleared, title kept and status in_review", cleared)
	}
}
