package api

import (
	"net/http"
	"testing"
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
