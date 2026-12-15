package v3

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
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

// seedPatchTask creates one APP project plus one requirement card with all four
// mutable columns non-zero, so a partial patch has something to lose. It returns
// the project id for tests that need a second card in the same project.
func seedPatchTask(t *testing.T, st *storedb.Store) string {
	t.Helper()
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
	return project.ProjectID
}

// TestUpdateTaskContentInReviewIsEditable is issue #297 at the store layer: a
// card under review can still have its content corrected, because the reviewer
// may ask for a wording fix without a new delivery. Both halves of the patch
// contract stay intact on the new status — an unsupplied field keeps its value
// and a supplied ""/0 clears its column — and the status itself never moves.
func TestUpdateTaskContentInReviewIsEditable(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	seedPatchTask(t, st)
	claimAndReport(t, st, "t_a", enum.Requirement)

	partial, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_a", Title: strPtr("改"), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent in_review (title only): %v", err)
	}
	if partial.Title != "改" {
		t.Errorf("title = %q, want 改", partial.Title)
	}
	if partial.DescriptionMD != "原描述" || partial.ContextMD != "原上下文" || partial.Priority != 7 {
		t.Fatalf("description_md=%q context_md=%q priority=%d, want the stored values",
			partial.DescriptionMD, partial.ContextMD, partial.Priority)
	}
	if partial.Status != enum.InReview {
		t.Fatalf("status = %s, want in_review (a patch is not a transition)", partial.Status)
	}

	// A supplied ""/0 is a value: it clears that column and leaves the others
	// (including the title just written) alone.
	cleared, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_a", DescriptionMD: strPtr(""), ContextMD: strPtr(""), Priority: intPtr(0), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent in_review (clear): %v", err)
	}
	if cleared.DescriptionMD != "" || cleared.ContextMD != "" || cleared.Priority != 0 {
		t.Fatalf("cleared fields did not take: description_md=%q context_md=%q priority=%d",
			cleared.DescriptionMD, cleared.ContextMD, cleared.Priority)
	}
	if cleared.Title != "改" || cleared.Status != enum.InReview {
		t.Fatalf("task = %+v, want title 改 kept and status in_review", cleared)
	}

	stored, err := GetTask(ctx, st.Read(), "t_a")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if stored.Title != "改" || stored.DescriptionMD != "" || stored.ContextMD != "" || stored.Priority != 0 {
		t.Fatalf("stored task = %+v, want the cleared row", stored)
	}
}

// TestUpdateTaskContentRefusesStartedAndTerminal keeps the rest of the status
// gate closed: in_progress (the content is in a worker's hands) and the three
// terminal states still answer ErrInvalidTransition, write nothing, and name the
// widened status set in the message instead of "pending or ready" alone.
func TestUpdateTaskContentRefusesStartedAndTerminal(t *testing.T) {
	cases := []struct {
		status enum.TaskStatus
		drive  func(t *testing.T, st *storedb.Store)
	}{
		{enum.InProgress, func(t *testing.T, st *storedb.Store) {
			seedWorkerKinds(t, st, "w_a", testNow, enum.Requirement)
			if _, err := ClaimTask(context.Background(), st, ClaimInput{
				Kind: enum.Requirement, WorkerID: "w_a", LeaseID: "l_a", Now: testNow, LeaseUntil: testUntil,
			}); err != nil {
				t.Fatalf("claim: %v", err)
			}
		}},
		{enum.Done, func(t *testing.T, st *storedb.Store) {
			claimReportApprove(t, st, "t_a", enum.Requirement)
		}},
		{enum.Failed, func(t *testing.T, st *storedb.Store) {
			if err := FailTask(context.Background(), st, "t_a", "boom", testNow); err != nil {
				t.Fatalf("FailTask: %v", err)
			}
		}},
		{enum.Cancelled, func(t *testing.T, st *storedb.Store) {
			if err := CancelTask(context.Background(), st, "t_a", "cto", testNow); err != nil {
				t.Fatalf("CancelTask: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.status.String(), func(t *testing.T) {
			st := testStore(t)
			ctx := context.Background()
			seedPatchTask(t, st)
			tc.drive(t, st)

			_, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
				TaskID: "t_a", Title: strPtr("改"), Now: testNow,
			})
			if !errors.Is(err, ErrInvalidTransition) {
				t.Fatalf("UpdateTaskContent on %s = %v, want ErrInvalidTransition", tc.status, err)
			}
			if !strings.Contains(err.Error(), "in_review") {
				t.Errorf("message = %q, want the widened status set (it must mention in_review)", err.Error())
			}
			if !strings.Contains(err.Error(), "pending") || !strings.Contains(err.Error(), "ready") {
				t.Errorf("message = %q, want pending and ready kept", err.Error())
			}
			task, getErr := GetTask(ctx, st.Read(), "t_a")
			if getErr != nil {
				t.Fatalf("GetTask: %v", getErr)
			}
			if task.Title != "原" {
				t.Fatalf("title = %q, want the untouched 原", task.Title)
			}
			if task.Status != tc.status {
				t.Fatalf("status = %s, want %s untouched", task.Status, tc.status)
			}
		})
	}
}

// TestUpdateTaskContentPendingStaysEditable pins the other end of the widened
// gate: pending was editable before issue #297 and the new whitelist entry must
// not have displaced it. The card waits on an unfinished dependency, so it is
// pending rather than ready.
func TestUpdateTaskContentPendingStaysEditable(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	projectID := seedPatchTask(t, st)
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: projectID, TaskID: "t_b", Kind: enum.Requirement, Title: "等上游",
		DescriptionMD: "原描述", ContextMD: "原上下文", Priority: 7,
		DependsOn: []string{"t_a"}, Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask t_b: %v", err)
	}
	waiting, err := GetTask(ctx, st.Read(), "t_b")
	if err != nil {
		t.Fatalf("GetTask t_b: %v", err)
	}
	if waiting.Status != enum.Pending {
		t.Fatalf("t_b status = %s, want pending (its dependency is not done yet)", waiting.Status)
	}

	partial, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_b", Title: strPtr("改"), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent pending (title only): %v", err)
	}
	if partial.Title != "改" || partial.Status != enum.Pending {
		t.Fatalf("task = %+v, want title 改 and status pending", partial)
	}
	if partial.DescriptionMD != "原描述" || partial.ContextMD != "原上下文" || partial.Priority != 7 {
		t.Fatalf("description_md=%q context_md=%q priority=%d, want the stored values",
			partial.DescriptionMD, partial.ContextMD, partial.Priority)
	}

	cleared, err := UpdateTaskContent(ctx, st, UpdateTaskContentInput{
		TaskID: "t_b", DescriptionMD: strPtr(""), Priority: intPtr(0), Now: testNow,
	})
	if err != nil {
		t.Fatalf("UpdateTaskContent pending (clear): %v", err)
	}
	if cleared.DescriptionMD != "" || cleared.Priority != 0 {
		t.Fatalf("cleared fields did not take: description_md=%q priority=%d",
			cleared.DescriptionMD, cleared.Priority)
	}
	if cleared.Title != "改" || cleared.ContextMD != "原上下文" || cleared.Status != enum.Pending {
		t.Fatalf("task = %+v, want title 改 / context_md kept / status pending", cleared)
	}
}
