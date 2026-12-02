package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// Issue #229 over HTTP, the acceptance card: one runnable case per AC of the
// 需求 (AC1 / AC8 / AC19 / AC20 live here; AC2 and AC4 / AC5 keep their cases in
// v3_project_tasks_api_test.go). Every case is named after the AC it covers and
// prefixes its failure messages with it too, so a red run says which acceptance
// line broke and `-run TestCreateProjectAC8...` reproduces that line alone.
// Each case builds its own project and fixtures: none of them depends on another
// or on the order they run in.
//
// Not repeated here on purpose: the error-code matrix (another card of the same
// split owns it) and the stage-advance behaviour.

// countTableRows is the row count of one whole table, used by the "nothing was
// left behind" half of AC8 / AC20.
func countTableRows(t *testing.T, a *apiServer, table string) int {
	t.Helper()
	return countRows(t, a, "SELECT COUNT(*) FROM "+table)
}

// projectCountOfProduct asks the API for one product's project count — the AC's
// 按产品查项目数, read the way a client reads it rather than through the store.
func projectCountOfProduct(t *testing.T, a *apiServer, productID string) int {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/projects?product_id="+productID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list projects of %s = %d (%s)", productID, resp.StatusCode, payload)
	}
	return len(decodeBody[v3ProjectListResponse](t, payload).Items)
}

// seedRequirementMaterial stores one requirement material and returns it: the
// attachment fixture of AC2 and of the two rollback cases.
func seedRequirementMaterial(t *testing.T, a *apiServer, title string) v3MaterialResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/materials", map[string]any{
		"kind": "requirement", "title": title, "body_md": "# " + title,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create material = %d (%s), want 201", resp.StatusCode, payload)
	}
	return decodeBody[v3MaterialResponse](t, payload)
}

// jsonObjectKeys returns the sorted top-level keys of one response body.
func jsonObjectKeys(t *testing.T, payload []byte) []string {
	t.Helper()
	var object map[string]json.RawMessage
	if err := json.Unmarshal(payload, &object); err != nil {
		t.Fatalf("decode object %s: %v", payload, err)
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// TestCreateProjectAC1OneRequirementTask is AC1 over HTTP: a create-project
// request carrying exactly one requirement task answers 201, the project has
// three stage rows (only the first open), and the project has exactly one task —
// the request's kind and title, hanging off that first stage.
func TestCreateProjectAC1OneRequirementTask(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP",
		"name":       "一条需求任务",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "写需求", "task_id": "t_req"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("AC1: create project = %d (%s), want 201", resp.StatusCode, payload)
	}
	project := decodeBody[v3ProjectResponse](t, payload)

	rows := stageRowsOfProject(t, a, project.ProjectID)
	if len(rows) != 3 {
		t.Fatalf("AC1: stage rows of %s = %d, want 3", project.ProjectID, len(rows))
	}
	for i, row := range rows {
		want := enum.StagePending
		if i == 0 {
			want = enum.StageOpen
		}
		if row.Ordinal != i+1 || row.Status != want {
			t.Errorf("AC1: stage %d = ordinal %d / %s, want ordinal %d / %s (only the first open)",
				i, row.Ordinal, row.Status, i+1, want)
		}
	}

	resp, payload = a.do(t, http.MethodGet, "/v1/tasks?project_id="+project.ProjectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("AC1: list tasks of %s = %d (%s)", project.ProjectID, resp.StatusCode, payload)
	}
	items := decodeBody[v3TaskListResponse](t, payload).Items
	if len(items) != 1 {
		t.Fatalf("AC1: tasks of %s = %d (%+v), want exactly the one pre-filled task", project.ProjectID, len(items), items)
	}
	task := items[0]
	if task.TaskID != "t_req" || task.Kind != "requirement" || task.Title != "写需求" {
		t.Errorf("AC1: task = %s / kind %q / title %q, want t_req / requirement / 写需求",
			task.TaskID, task.Kind, task.Title)
	}
	if task.ProjectStageID == nil || *task.ProjectStageID != rows[0].StageID {
		t.Errorf("AC1: task stage = %v, want the open stage %s", task.ProjectStageID, rows[0].StageID)
	}
	if task.Status != enum.Ready {
		t.Errorf("AC1: task status = %s, want ready", task.Status)
	}
}

// TestCreateProjectAC8ThirdTaskIllegalLeavesNoResidue is AC8 over HTTP: three
// tasks whose third kind is outside the open stage's whitelist answer 400, the
// product's project count does not move, and the two legal tasks that preceded
// the refusal left nothing behind — no task row, no dependency edge, no
// attachment row.
//
// The first two tasks are deliberately the ones that write the most: an
// attachment (a row in attachments) and a dependency on a task of the same
// request (a row in task_deps). A project already exists in the product, so
// "unchanged" is measured against a non-zero baseline.
func TestCreateProjectAC8ThirdTaskIllegalLeavesNoResidue(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	material := seedRequirementMaterial(t, a, "需求正文")

	resp, payload := createProjectWithTasks(t, a, map[string]any{"product_id": "APP", "name": "先有的项目"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("AC8: seed project = %d (%s), want 201", resp.StatusCode, payload)
	}
	survivor := decodeBody[v3ProjectResponse](t, payload).ProjectID
	projectsBefore := projectCountOfProduct(t, a, "APP")
	rowsBefore := map[string]int{
		"projects":       countTableRows(t, a, "projects"),
		"project_stages": countTableRows(t, a, "project_stages"),
		"tasks":          countTableRows(t, a, "tasks"),
		"task_deps":      countTableRows(t, a, "task_deps"),
		"attachments":    countTableRows(t, a, "attachments"),
	}

	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP",
		"name":       "第三条非法",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "一", "task_id": "t_a",
				"attachments": []map[string]any{{"material_id": material.MaterialID, "role": "input", "sort_no": 1}}},
			{"kind": "requirement", "title": "二", "task_id": "t_b", "depends_on": []string{"t_a"}},
			// design is configured, but not in the intake whitelist: the write step
			// refuses it, i.e. after the first two tasks were inserted in the same
			// transaction.
			{"kind": "design", "title": "三", "task_id": "t_c"},
		},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("AC8: create project = %d (%s), want 400", resp.StatusCode, payload)
	}
	body := decodeBody[ErrorBody](t, payload)
	if body.Code != "kind_not_in_stage" {
		t.Errorf("AC8: code = %q, want kind_not_in_stage", body.Code)
	}
	if len(body.Details) != 1 || body.Details[0].Field != "tasks[2].kind" {
		t.Errorf("AC8: details = %+v, want one entry with field=tasks[2].kind", body.Details)
	}

	// 按产品查项目数不变 — and it is still the project that was there before.
	if got := projectCountOfProduct(t, a, "APP"); got != projectsBefore {
		t.Errorf("AC8: projects of APP = %d, want %d", got, projectsBefore)
	}
	resp, payload = a.do(t, http.MethodGet, "/v1/projects?product_id=APP", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("AC8: list projects = %d (%s)", resp.StatusCode, payload)
	}
	items := decodeBody[v3ProjectListResponse](t, payload).Items
	if len(items) != 1 || items[0].ProjectID != survivor {
		t.Errorf("AC8: projects of APP = %+v, want only %s", items, survivor)
	}

	// The two legal tasks left nothing at all: not the rows themselves, not their
	// dependency edge, not the attachment.
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks WHERE task_id IN ('t_a', 't_b', 't_c')"); got != 0 {
		t.Errorf("AC8: task rows of the refused request = %d, want 0", got)
	}
	for _, table := range []string{"projects", "project_stages", "tasks", "task_deps", "attachments"} {
		if got := countTableRows(t, a, table); got != rowsBefore[table] {
			t.Errorf("AC8: %s rows = %d, want %d (the request is one transaction)", table, got, rowsBefore[table])
		}
	}
}

// TestCreateProjectAC19ResponseUnchangedWithTasks is AC19 over HTTP: a successful
// create-project with tasks answers the same body as the one without tasks — the
// same key set, no tasks array — and still sets the same Location header.
//
// The expected key set is spelled out instead of compared with the no-tasks
// answer alone: if the DTO grew a field, both answers would grow it together and
// the AC ("返回字段跟今天完全一样") would silently stop being checked.
func TestCreateProjectAC19ResponseUnchangedWithTasks(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	plainResp, plainPayload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "不带任务",
	})
	if plainResp.StatusCode != http.StatusCreated {
		t.Fatalf("AC19: create project without tasks = %d (%s), want 201", plainResp.StatusCode, plainPayload)
	}

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "带任务",
		"tasks": []map[string]any{{"kind": "requirement", "title": "写需求", "task_id": "t_req"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("AC19: create project with tasks = %d (%s), want 201", resp.StatusCode, payload)
	}
	project := decodeBody[v3ProjectResponse](t, payload)

	wantKeys := []string{
		"context_md", "create_time", "name", "product_id",
		"project_id", "seq_no", "status", "update_time",
	}
	if got := jsonObjectKeys(t, payload); !slices.Equal(got, wantKeys) {
		t.Errorf("AC19: response keys = %v, want %v (today's project body, nothing more)", got, wantKeys)
	}
	if got := jsonObjectKeys(t, payload); !slices.Equal(got, jsonObjectKeys(t, plainPayload)) {
		t.Errorf("AC19: with-tasks body = %v, without-tasks body = %v, want the same shape",
			got, jsonObjectKeys(t, plainPayload))
	}
	if slices.Contains(jsonObjectKeys(t, payload), "tasks") {
		t.Errorf("AC19: response grew a tasks field: %s", payload)
	}

	if want, got := "/v1/projects?id="+project.ProjectID, resp.Header.Get("Location"); got != want {
		t.Errorf("AC19: Location = %q, want %q", got, want)
	}
	if plainLocation := plainResp.Header.Get("Location"); len(plainLocation) == 0 {
		t.Errorf("AC19: the no-tasks answer lost its Location header")
	}
}

// TestCreateProjectAC20FailedRequestLeavesNoHalfProject is AC20 over HTTP, as a
// case of its own: one failed request leaves no half project behind — the
// product's project count does not move and neither the task table nor the
// attachment table gains a row.
//
// The failure is picked from the attachment face on purpose, not from the
// whitelist AC8 uses: the two tasks before the bad one carry attachments to a
// real material, so the case proves the attachment rows written before the
// refusal are rolled back too.
func TestCreateProjectAC20FailedRequestLeavesNoHalfProject(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	material := seedRequirementMaterial(t, a, "需求正文")

	resp, payload := createProjectWithTasks(t, a, map[string]any{"product_id": "APP", "name": "先有的项目"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("AC20: seed project = %d (%s), want 201", resp.StatusCode, payload)
	}
	projectsBefore := projectCountOfProduct(t, a, "APP")
	tasksBefore := countTableRows(t, a, "tasks")
	attachmentsBefore := countTableRows(t, a, "attachments")

	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP",
		"name":       "附件素材不存在",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "一", "task_id": "t_a",
				"attachments": []map[string]any{{"material_id": material.MaterialID, "role": "input", "sort_no": 1}}},
			{"kind": "requirement", "title": "二", "task_id": "t_b",
				"attachments": []map[string]any{{"material_id": material.MaterialID, "role": "input", "sort_no": 2}}},
			{"kind": "requirement", "title": "三", "task_id": "t_c",
				"attachments": []map[string]any{{"material_id": "m_ghost", "role": "input"}}},
		},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("AC20: create project = %d (%s), want 400", resp.StatusCode, payload)
	}
	body := decodeBody[ErrorBody](t, payload)
	if body.Code != "invalid_argument" {
		t.Errorf("AC20: code = %q, want invalid_argument", body.Code)
	}
	if len(body.Details) != 1 || body.Details[0].Field != "tasks[2].attachments[0].material_id" {
		t.Errorf("AC20: details = %+v, want one entry with field=tasks[2].attachments[0].material_id", body.Details)
	}

	if got := projectCountOfProduct(t, a, "APP"); got != projectsBefore {
		t.Errorf("AC20: projects of APP = %d, want %d", got, projectsBefore)
	}
	if got := countTableRows(t, a, "tasks"); got != tasksBefore {
		t.Errorf("AC20: task rows = %d, want %d (no new task)", got, tasksBefore)
	}
	if got := countTableRows(t, a, "attachments"); got != attachmentsBefore {
		t.Errorf("AC20: attachment rows = %d, want %d (the earlier attachments rolled back too)", got, attachmentsBefore)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks WHERE task_id IN ('t_a', 't_b', 't_c')"); got != 0 {
		t.Errorf("AC20: task rows of the refused request = %d, want 0", got)
	}
}
