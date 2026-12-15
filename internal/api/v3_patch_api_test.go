package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// This file is the B4 regression suite: PATCH /v1/tasks and PATCH /v1/projects
// must change only the fields the request actually carries (G4). The broken
// behaviour it locks out is "full overwrite": on v0.9.2 (24d7f4b) a
// {"title":"..."} patch silently blanked description_md / context_md and reset
// priority to 0. TestPatchExplicitClearStillWorks is the other half of the
// contract — an explicit ""/0 must still clear a field, otherwise the fix just
// trades one defect for another.

// patchFixture is one product + one project + one dev card whose four mutable
// fields all carry non-zero values, so a partial PATCH has something to lose.
type patchFixture struct {
	server  *apiServer
	project v3ProjectResponse
	task    v3TaskResponse
}

const (
	fixtureTitle       = "原始标题"
	fixtureDescription = "原始描述"
	fixtureContext     = "原始上下文"
	fixturePriority    = 7
	fixtureProjectName = "登录改造"
	fixtureProjectCtx  = "项目背景：issue #12"
)

func newPatchFixture(t *testing.T) *patchFixture {
	t.Helper()
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": fixtureProjectName, "context_md": fixtureProjectCtx,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d (%s)", resp.StatusCode, payload)
	}
	project := decodeBody[v3ProjectResponse](t, payload)

	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project.ProjectID, "task_id": "t_patch", "kind": "dev",
		"title": fixtureTitle, "description_md": fixtureDescription,
		"context_md": fixtureContext, "priority": fixturePriority,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task = %d (%s)", resp.StatusCode, payload)
	}
	task := decodeBody[v3TaskResponse](t, payload)
	return &patchFixture{server: a, project: project, task: task}
}

// getTask re-reads the card so the assertions cover the stored row, not just the
// PATCH response.
func (f *patchFixture) getTask(t *testing.T) v3TaskResponse {
	t.Helper()
	resp, payload := f.server.do(t, http.MethodGet, "/v1/tasks?id="+f.task.TaskID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// getProject re-reads the project row.
func (f *patchFixture) getProject(t *testing.T) v3ProjectResponse {
	t.Helper()
	resp, payload := f.server.do(t, http.MethodGet, "/v1/projects?id="+f.project.ProjectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get project = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3ProjectResponse](t, payload)
}

func (f *patchFixture) patchTask(t *testing.T, body any) (*http.Response, []byte) {
	t.Helper()
	return f.server.do(t, http.MethodPatch, "/v1/tasks?id="+f.task.TaskID, body)
}

func (f *patchFixture) patchProject(t *testing.T, body any) (*http.Response, []byte) {
	t.Helper()
	return f.server.do(t, http.MethodPatch, "/v1/projects?id="+f.project.ProjectID, body)
}

func assertTaskFieldsUntouched(t *testing.T, task v3TaskResponse) {
	t.Helper()
	if task.DescriptionMD != fixtureDescription || task.ContextMD != fixtureContext || task.Priority != fixturePriority {
		t.Fatalf("partial PATCH overwrote untouched fields: description_md=%q context_md=%q priority=%d, want %q / %q / %d",
			task.DescriptionMD, task.ContextMD, task.Priority,
			fixtureDescription, fixtureContext, fixturePriority)
	}
}

// TestPatchTaskOnlyTitleKeepsOtherFields is AC-B4-1 / G4: a task PATCH that
// carries only title changes only title.
func TestPatchTaskOnlyTitleKeepsOtherFields(t *testing.T) {
	f := newPatchFixture(t)

	resp, payload := f.patchTask(t, map[string]any{"title": "改过的标题"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch title = %d (%s)", resp.StatusCode, payload)
	}
	updated := decodeBody[v3TaskResponse](t, payload)
	if updated.Title != "改过的标题" {
		t.Fatalf("title = %q, want 改过的标题", updated.Title)
	}
	assertTaskFieldsUntouched(t, updated)
	assertTaskFieldsUntouched(t, f.getTask(t))
}

// TestPatchTaskJSONNullIsAbsent pins the null rule: JSON null means "not sent",
// so it must neither clear nor count as one of the supplied fields.
func TestPatchTaskJSONNullIsAbsent(t *testing.T) {
	f := newPatchFixture(t)

	resp, payload := f.patchTask(t, map[string]any{
		"title": "改过的标题", "description_md": nil, "context_md": nil, "priority": nil,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch with nulls = %d (%s)", resp.StatusCode, payload)
	}
	assertTaskFieldsUntouched(t, decodeBody[v3TaskResponse](t, payload))

	// null carries no field at all: the patch is empty and therefore a 400, not
	// a silent no-op that still bumps update_time.
	resp, payload = f.patchTask(t, map[string]any{"description_md": nil, "priority": nil})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("patch of only nulls = %d (%s), want 400", resp.StatusCode, payload)
	}
}

// TestPatchProjectOnlyNameKeepsContextMD is AC-B4-2: a project PATCH that
// carries only name changes only name.
func TestPatchProjectOnlyNameKeepsContextMD(t *testing.T) {
	f := newPatchFixture(t)

	resp, payload := f.patchProject(t, map[string]any{"name": "改过的项目名"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch name = %d (%s)", resp.StatusCode, payload)
	}
	updated := decodeBody[v3ProjectResponse](t, payload)
	if updated.Name != "改过的项目名" {
		t.Fatalf("name = %q, want 改过的项目名", updated.Name)
	}
	if updated.ContextMD != fixtureProjectCtx {
		t.Fatalf("project PATCH name overwrote context_md = %q, want %q", updated.ContextMD, fixtureProjectCtx)
	}

	// The other direction: context_md alone must not touch name.
	resp, payload = f.patchProject(t, map[string]any{"context_md": "新的项目背景"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch context_md = %d (%s)", resp.StatusCode, payload)
	}
	stored := f.getProject(t)
	if stored.Name != "改过的项目名" || stored.ContextMD != "新的项目背景" {
		t.Fatalf("project = %+v, want name 改过的项目名 / context_md 新的项目背景", stored)
	}
}

// TestPatchExplicitClearStillWorks is AC-B4-3. It is the guard against "fixed it
// into a second defect": treating ""/0 as "not sent" would make a field
// impossible to clear. Note this case is already green on 24d7f4b (a full
// overwrite clears everything) — it is a regression guard, not改前红.
func TestPatchExplicitClearStillWorks(t *testing.T) {
	f := newPatchFixture(t)

	// title rides along in this request on purpose: the point of the case is the
	// empty string / zero, and sending them next to a field the old code demands
	// keeps the case green on 24d7f4b as well (it is a regression guard).
	resp, payload := f.patchTask(t, map[string]any{
		"title": fixtureTitle, "description_md": "", "context_md": "", "priority": 0,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch explicit clear = %d (%s)", resp.StatusCode, payload)
	}
	cleared := decodeBody[v3TaskResponse](t, payload)
	if cleared.DescriptionMD != "" || cleared.ContextMD != "" || cleared.Priority != 0 {
		t.Fatalf("explicit clear did not take: description_md=%q context_md=%q priority=%d",
			cleared.DescriptionMD, cleared.ContextMD, cleared.Priority)
	}
	if cleared.Title != fixtureTitle {
		t.Fatalf("explicit clear also changed title = %q, want %q", cleared.Title, fixtureTitle)
	}
	stored := f.getTask(t)
	if stored.DescriptionMD != "" || stored.ContextMD != "" || stored.Priority != 0 {
		t.Fatalf("stored task = %+v, want cleared fields", stored)
	}

	// Same for the project context_md: an empty string clears it.
	resp, payload = f.patchProject(t, map[string]any{"name": fixtureProjectName, "context_md": ""})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch project clear = %d (%s)", resp.StatusCode, payload)
	}
	if stored := f.getProject(t); stored.ContextMD != "" || stored.Name != fixtureProjectName {
		t.Fatalf("project = %+v, want context_md cleared and name kept", stored)
	}
}

// TestPatchPriorityZeroDiffersFromAbsent is the watershed of "was it sent": the
// two requests differ only in whether priority appears at all, so they must not
// land on the same value.
func TestPatchPriorityZeroDiffersFromAbsent(t *testing.T) {
	f := newPatchFixture(t)

	resp, payload := f.patchTask(t, map[string]any{"title": "不传 priority"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch without priority = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload); got.Priority != fixturePriority {
		t.Fatalf("priority after a patch that did not carry it = %d, want %d", got.Priority, fixturePriority)
	}

	resp, payload = f.patchTask(t, map[string]any{"priority": 0})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch priority=0 = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload); got.Priority != 0 {
		t.Fatalf("priority after an explicit priority=0 = %d, want 0", got.Priority)
	}
	if stored := f.getTask(t); stored.Priority != 0 || stored.Title != "不传 priority" {
		t.Fatalf("stored task = %+v, want priority 0 and the earlier title kept", stored)
	}
}

// TestPatchRejectsEmptyUnknownAndBlank keeps the pre-existing boundaries in
// place: partial update must not become "anything goes".
func TestPatchRejectsEmptyUnknownAndBlank(t *testing.T) {
	f := newPatchFixture(t)

	// wantField is asserted only where it is pre-existing behaviour (an unknown
	// member names itself); the other rows are about the status code, because
	// "still 400" is what must not regress.
	cases := []struct {
		name      string
		method    string
		path      string
		body      any
		wantField string
	}{
		{"task empty body", http.MethodPatch, "/v1/tasks?id=" + f.task.TaskID, map[string]any{}, ""},
		{"task unknown field", http.MethodPatch, "/v1/tasks?id=" + f.task.TaskID,
			map[string]any{"title": "x", "nope": 1}, "nope"},
		{"task blank title", http.MethodPatch, "/v1/tasks?id=" + f.task.TaskID,
			map[string]any{"title": "   "}, ""},
		{"task missing id", http.MethodPatch, "/v1/tasks", map[string]any{"title": "x"}, "id"},
		{"project empty body", http.MethodPatch, "/v1/projects?id=" + f.project.ProjectID, map[string]any{}, ""},
		{"project unknown field", http.MethodPatch, "/v1/projects?id=" + f.project.ProjectID,
			map[string]any{"name": "x", "nope": 1}, "nope"},
		{"project blank name", http.MethodPatch, "/v1/projects?id=" + f.project.ProjectID,
			map[string]any{"name": "  "}, ""},
		{"project missing id", http.MethodPatch, "/v1/projects", map[string]any{"name": "x"}, "id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := f.server.do(t, tc.method, tc.path, tc.body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("%s = %d (%s), want 400", tc.name, resp.StatusCode, payload)
			}
			body := decodeBody[ErrorBody](t, payload)
			if tc.wantField != "" && (len(body.Details) == 0 || body.Details[0].Field != tc.wantField) {
				t.Fatalf("%s details = %+v, want field %q", tc.name, body.Details, tc.wantField)
			}
		})
	}

	// A rejected patch must not have written anything.
	assertTaskFieldsUntouched(t, f.getTask(t))
	if stored := f.getProject(t); stored.Name != fixtureProjectName || stored.ContextMD != fixtureProjectCtx {
		t.Fatalf("rejected project patch wrote: %+v", stored)
	}
}

// TestPatchStartedTaskStillConflicts is the other half of the boundary set: a
// card already in a worker's hands stays immutable (409), and the partial
// PATCH rule does not buy a way around it.
func TestPatchStartedTaskStillConflicts(t *testing.T) {
	f := newPatchFixture(t)

	f.server.registerWorker(t, "w_patch")
	resp, payload := f.server.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w_patch", "kind": "dev",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("claim = %d (%s)", resp.StatusCode, payload)
	}

	resp, payload = f.patchTask(t, map[string]any{"title": "改过的标题"})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("patch started task = %d (%s), want 409", resp.StatusCode, payload)
	}
	if stored := f.getTask(t); stored.Title != fixtureTitle {
		t.Fatalf("409 patch wrote title = %q, want %q", stored.Title, fixtureTitle)
	}
}

// driveToReview moves the fixture card through the real lifecycle into in_review:
// claim by a registered dev worker, then report one delivered material. It
// returns the material id so a caller can drive the same card on to done.
func driveToReview(t *testing.T, f *patchFixture) string {
	t.Helper()
	f.server.registerWorker(t, "w_patch")
	resp, payload := f.server.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w_patch", "kind": "dev",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("claim = %d (%s)", resp.StatusCode, payload)
	}
	leaseID := decodeBody[v3ClaimResponse](t, payload).Task.LeaseID
	if leaseID == nil {
		t.Fatal("claim returned no lease")
	}
	materialID := deliverMaterial(t, f.server, "# 交付\n\n正文")
	resp, payload = f.server.do(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": f.task.TaskID, "lease_id": *leaseID, "material_id": materialID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.InReview {
		t.Fatalf("status after report = %s, want in_review", got)
	}
	return materialID
}

// driveToDone finishes the fixture card: claim, report, approve.
func driveToDone(t *testing.T, f *patchFixture) {
	t.Helper()
	materialID := driveToReview(t, f)
	resp, payload := f.server.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": f.task.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "cto",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("decide = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.Done {
		t.Fatalf("status after approve = %s, want done", got)
	}
}

// TestPatchInReviewTaskSucceeds is issue #297 at the HTTP boundary: a card in
// review answers 200 and the two halves of the B4 contract still hold on that
// status — an unsupplied field keeps its stored value, a supplied ""/0 clears
// its column — and the status itself stays in_review.
func TestPatchInReviewTaskSucceeds(t *testing.T) {
	f := newPatchFixture(t)
	driveToReview(t, f)

	resp, payload := f.patchTask(t, map[string]any{"title": "评审中改标题"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch in_review title only = %d (%s), want 200", resp.StatusCode, payload)
	}
	updated := decodeBody[v3TaskResponse](t, payload)
	if updated.Title != "评审中改标题" {
		t.Fatalf("title = %q, want 评审中改标题", updated.Title)
	}
	assertTaskFieldsUntouched(t, updated)
	if updated.Status != enum.InReview {
		t.Fatalf("status = %s, want in_review (a patch is not a transition)", updated.Status)
	}
	assertTaskFieldsUntouched(t, f.getTask(t))

	// Explicit clear on the same status: "" and 0 are values, and the title
	// written by the previous request survives.
	resp, payload = f.patchTask(t, map[string]any{"description_md": "", "context_md": "", "priority": 0})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch in_review clear = %d (%s), want 200", resp.StatusCode, payload)
	}
	cleared := decodeBody[v3TaskResponse](t, payload)
	if cleared.DescriptionMD != "" || cleared.ContextMD != "" || cleared.Priority != 0 {
		t.Fatalf("explicit clear did not take: description_md=%q context_md=%q priority=%d",
			cleared.DescriptionMD, cleared.ContextMD, cleared.Priority)
	}
	if cleared.Title != "评审中改标题" || cleared.Status != enum.InReview {
		t.Fatalf("task = %+v, want title 评审中改标题 kept and status in_review", cleared)
	}
	stored := f.getTask(t)
	if stored.Title != "评审中改标题" || stored.DescriptionMD != "" || stored.ContextMD != "" ||
		stored.Priority != 0 || stored.Status != enum.InReview {
		t.Fatalf("stored task = %+v, want the cleared row under review", stored)
	}
}

// TestPatchRefusesStartedAndTerminalCards keeps the rest of the status gate at
// 409 conflict, one case per status (issue #297 §7.1): widening the gate for
// in_review must not open in_progress, done, failed or cancelled.
func TestPatchRefusesStartedAndTerminalCards(t *testing.T) {
	const failNow = "2026-11-18T00:01:00.000Z"
	cases := []struct {
		status enum.TaskStatus
		drive  func(t *testing.T, f *patchFixture)
	}{
		{enum.InProgress, func(t *testing.T, f *patchFixture) {
			f.server.registerWorker(t, "w_patch")
			resp, payload := f.server.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
				"worker_id": "w_patch", "kind": "dev",
			})
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("claim = %d (%s)", resp.StatusCode, payload)
			}
		}},
		{enum.Done, func(t *testing.T, f *patchFixture) { driveToDone(t, f) }},
		{enum.Failed, func(t *testing.T, f *patchFixture) {
			if err := storev3.FailTask(context.Background(), f.server.store,
				f.task.TaskID, "boom", failNow); err != nil {
				t.Fatalf("FailTask: %v", err)
			}
		}},
		{enum.Cancelled, func(t *testing.T, f *patchFixture) {
			if err := f.server.tasks.Cancel(context.Background(), f.task.TaskID, "zhang"); err != nil {
				t.Fatalf("Cancel: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.status.String(), func(t *testing.T) {
			f := newPatchFixture(t)
			tc.drive(t, f)

			resp, payload := f.patchTask(t, map[string]any{"title": "改过的标题"})
			if resp.StatusCode != http.StatusConflict {
				t.Fatalf("patch %s task = %d (%s), want 409", tc.status, resp.StatusCode, payload)
			}
			body := decodeBody[ErrorBody](t, payload)
			if body.Code != "conflict" {
				t.Fatalf("code = %q, want conflict", body.Code)
			}
			if !strings.Contains(body.Message, "in_review") {
				t.Errorf("message = %q, want it to name the widened status set (in_review)", body.Message)
			}
			if stored := f.getTask(t); stored.Title != fixtureTitle || stored.Status != tc.status {
				t.Fatalf("rejected patch wrote: title=%q status=%s, want %q / %s",
					stored.Title, stored.Status, fixtureTitle, tc.status)
			}
		})
	}
}
