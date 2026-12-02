package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// Issue #229, first card of the split, over HTTP: POST /v1/projects accepts the
// optional tasks array (each entry with its attachments), answers 400 on the four
// static checks with details.field pointing at the real index, and writes the
// project plus its stage rows without the opening orchestration card when tasks
// are present. The tasks themselves are not persisted yet — that is the next card
// of the split, and the assertions below pin that boundary on purpose.

// createProjectWithTasks posts one combined request and returns the response.
func createProjectWithTasks(t *testing.T, a *apiServer, body map[string]any) (*http.Response, []byte) {
	t.Helper()
	return a.do(t, http.MethodPost, "/v1/projects", body)
}

// TestCreateProjectWithTasksSkipsOpenCard is AC3 over HTTP: with a non-empty tasks
// array the project and its three stage rows are created as usual (first row
// open, the rest pending), no orchestration card is written, and — this card's
// boundary — no task row either.
func TestCreateProjectWithTasksSkipsOpenCard(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP",
		"name":       "带任务创建",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "写需求", "context_md": "issue #229"},
			{"kind": "开发", "title": "实现", "priority": 2, "attachments": []map[string]any{
				{"material_id": "m_req", "role": "input", "sort_no": 1},
			}},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project with tasks = %d (%s), want 201", resp.StatusCode, payload)
	}
	project := decodeBody[v3ProjectResponse](t, payload)
	if project.ProjectID != "APP-1" || project.Status != enum.ProjectOpen {
		t.Errorf("project = %+v, want APP-1 open", project)
	}
	// AC19-shaped guard that belongs to this card too: the request gained fields,
	// the response did not.
	if strings.Contains(string(payload), `"tasks"`) {
		t.Errorf("response = %s, must not grow a tasks field", payload)
	}
	if got := resp.Header.Get("Location"); got != "/v1/projects?id=APP-1" {
		t.Errorf("Location = %q, want /v1/projects?id=APP-1", got)
	}

	rows := stageRowsOfProject(t, a, project.ProjectID)
	if len(rows) != 3 {
		t.Fatalf("stage rows = %d, want 3", len(rows))
	}
	for i, row := range rows {
		wantStatus := enum.StagePending
		if i == 0 {
			wantStatus = enum.StageOpen
		}
		if row.Ordinal != i+1 || row.Status != wantStatus {
			t.Errorf("stage %d = ordinal %d / %s, want %d / %s", i, row.Ordinal, row.Status, i+1, wantStatus)
		}
	}

	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks WHERE kind = ?", int(enum.Orchestrate)); got != 0 {
		t.Errorf("orchestration cards = %d, want 0 (a pre-filled stage opens without one)", got)
	}
	// Boundary of this card: the tasks are validated, not written. The next card
	// of the split inserts them and this assertion becomes "2 business tasks".
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks"); got != 0 {
		t.Errorf("task rows = %d, want 0 (this step validates, it does not persist)", got)
	}
}

// TestCreateProjectEmptyTasksKeepsOpenCard is AC4 / AC5 over HTTP: the three wire
// spellings of "no pre-filled work" — the field absent, an explicit null and an
// empty array — all keep today's behaviour. Each project gets exactly one
// orchestration card and no business task.
func TestCreateProjectEmptyTasksKeepsOpenCard(t *testing.T) {
	cases := []struct {
		name string
		body func(name string) map[string]any
	}{
		{name: "absent", body: func(name string) map[string]any {
			return map[string]any{"product_id": "APP", "name": name}
		}},
		{name: "null", body: func(name string) map[string]any {
			return map[string]any{"product_id": "APP", "name": name, "tasks": nil}
		}},
		{name: "empty array", body: func(name string) map[string]any {
			return map[string]any{"product_id": "APP", "name": name, "tasks": []map[string]any{}}
		}},
	}
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := createProjectWithTasks(t, a, tc.body("空任务"))
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("create project = %d (%s), want 201", resp.StatusCode, payload)
			}
			projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

			var total, cards, business int
			if err := a.store.Read().QueryRowContext(context.Background(), `
				SELECT COUNT(*),
				       COUNT(CASE WHEN t.kind = ? THEN 1 END),
				       COUNT(CASE WHEN t.kind NOT IN (?, ?) THEN 1 END)
				FROM tasks t JOIN projects p ON p.id = t.project_id
				WHERE p.project_id = ?`,
				int(enum.Orchestrate), int(enum.Orchestrate), int(enum.Settle), projectID).
				Scan(&total, &cards, &business); err != nil {
				t.Fatalf("count tasks of %s: %v", projectID, err)
			}
			if cards != 1 || total != 1 {
				t.Errorf("tasks of %s = %d rows / %d cards, want exactly the one opening card", projectID, total, cards)
			}
			if business != 0 {
				t.Errorf("business tasks of %s = %d, want 0", projectID, business)
			}
		})
	}
}

// TestCreateProjectTasksStaticChecks is AC6 plus the other three static rules over
// HTTP: every rejection is a 400 with the contract's code and details[0].field,
// and none of them leaves a project, a stage row or a task behind.
func TestCreateProjectTasksStaticChecks(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	projectsBefore := countRows(t, a, "SELECT COUNT(*) FROM projects")
	stagesBefore := countRows(t, a, "SELECT COUNT(*) FROM project_stages")
	tasksBefore := countRows(t, a, "SELECT COUNT(*) FROM tasks")

	cases := []struct {
		name      string
		tasks     []map[string]any
		wantCode  string
		wantField string
		wantText  []string
	}{
		{
			name:      "orchestrate is a platform kind",
			tasks:     []map[string]any{{"kind": "orchestrate", "title": "编排"}},
			wantCode:  "platform_kind",
			wantField: "tasks[0].kind",
			wantText:  []string{"平台任务类型"},
		},
		{
			name: "settle at the second position",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求"},
				{"kind": "结算", "title": "结算"},
			},
			wantCode:  "platform_kind",
			wantField: "tasks[1].kind",
			wantText:  []string{"平台任务类型"},
		},
		{
			name: "unknown kind",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求"},
				{"kind": "nope", "title": "猜的"},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[1].kind",
			wantText:  []string{"可用任务类型", "requirement(需求)"},
		},
		{
			name:      "blank title",
			tasks:     []map[string]any{{"kind": "requirement", "title": "   "}},
			wantCode:  "invalid_argument",
			wantField: "tasks[0].title",
			wantText:  []string{"title is required"},
		},
		{
			name: "duplicate task_id",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "一", "task_id": "t_dup"},
				{"kind": "dev", "title": "二", "task_id": "t_dup"},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[1].task_id",
			wantText:  []string{"t_dup", "tasks[0]"},
		},
		// The §4 depends_on rules of the second card, over the wire: the code and
		// details.field are the contract, so they are pinned at this layer too.
		{
			name: "depends_on names no task",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求", "task_id": "t_a"},
				{"kind": "dev", "title": "开发", "task_id": "t_b", "depends_on": []string{"t_ghost"}},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[1].depends_on",
			wantText:  []string{"t_ghost", "不存在"},
		},
		{
			name: "depends_on names itself",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求", "task_id": "t_a", "depends_on": []string{"t_a"}},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[0].depends_on",
			wantText:  []string{"自己", "t_a"},
		},
		{
			name: "depends_on repeats an id",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求", "task_id": "t_a"},
				{"kind": "dev", "title": "开发", "task_id": "t_b", "depends_on": []string{"t_a", "t_a"}},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[1].depends_on",
			wantText:  []string{"重复", "t_a"},
		},
		{
			name: "depends_on carries an empty entry",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "需求", "task_id": "t_a", "depends_on": []string{""}},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[0].depends_on",
			wantText:  []string{"空字符串"},
		},
		{
			name: "depends_on forms a cycle",
			tasks: []map[string]any{
				{"kind": "requirement", "title": "一", "task_id": "t_a", "depends_on": []string{"t_b"}},
				{"kind": "dev", "title": "二", "task_id": "t_b", "depends_on": []string{"t_a"}},
			},
			wantCode:  "invalid_argument",
			wantField: "tasks[0].depends_on",
			wantText:  []string{"循环依赖", "t_a → t_b → t_a"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := createProjectWithTasks(t, a, map[string]any{
				"product_id": "APP", "name": "静态校验", "tasks": tc.tasks,
			})
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("create project = %d (%s), want 400", resp.StatusCode, payload)
			}
			body := decodeBody[ErrorBody](t, payload)
			if body.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", body.Code, tc.wantCode)
			}
			if len(body.Details) != 1 || body.Details[0].Field != tc.wantField {
				t.Errorf("details = %+v, want one entry with field=%s", body.Details, tc.wantField)
			}
			for _, want := range tc.wantText {
				if !strings.Contains(body.Message, want) {
					t.Errorf("message = %q, want it to contain %q", body.Message, want)
				}
			}
		})
	}

	// A rejected task list creates nothing at all: no project, no stage row, no
	// task — and the product still has no project (the AC's 按产品查项目数,
	// which the GET below answers through the list projection).
	if got := countRows(t, a, "SELECT COUNT(*) FROM projects"); got != projectsBefore {
		t.Errorf("projects = %d, want %d", got, projectsBefore)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM project_stages"); got != stagesBefore {
		t.Errorf("stage rows = %d, want %d", got, stagesBefore)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks"); got != tasksBefore {
		t.Errorf("tasks = %d, want %d", got, tasksBefore)
	}
	resp, payload := a.do(t, http.MethodGet, "/v1/projects?product_id=APP", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list projects = %d (%s)", resp.StatusCode, payload)
	}
	if items := decodeBody[v3ProjectListResponse](t, payload).Items; len(items) != 0 {
		t.Errorf("projects of APP = %d, want 0", len(items))
	}
}

// TestCreateProjectTasksAttachmentsDecoded pins the decoding half of the request
// body: a task carries a list of attachments with material_id / role / sort_no,
// and the values reach the application layer.
//
// The request below names a material that does not exist and a role the enum does
// not have, and it is still created: material existence and role validity are the
// write step's checks (a later card of this split), not this one's. When that card
// lands, this case becomes the 400 it will be.
func TestCreateProjectTasksAttachmentsDecoded(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "附件解码",
		"tasks": []map[string]any{{
			"kind": "design", "title": "带附件的任务",
			"attachments": []map[string]any{
				{"material_id": "m_missing", "role": "input", "sort_no": 1},
				{"material_id": "m_other", "role": "whatever", "sort_no": 2},
			},
		}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project with attachments = %d (%s), want 201 (decode only)", resp.StatusCode, payload)
	}

	// A wrong type inside an attachment entry is still refused by the strict
	// decoder: the field is really decoded, not silently dropped.
	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "附件类型错",
		"tasks": []map[string]any{{
			"kind": "design", "title": "x",
			"attachments": []map[string]any{{"material_id": "m1", "role": "input", "sort_no": "one"}},
		}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("wrong attachment type = %d (%s), want 400", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", body.Code)
	}
	if !strings.Contains(string(payload), "sort_no") {
		t.Errorf("answer = %s, want it to name the offending field", payload)
	}
}

// TestCreateProjectTasksUnknownFieldRejected keeps the strict decoder over the new
// nested shape: a misspelt field inside a task entry is a 400, never ignored.
func TestCreateProjectTasksUnknownFieldRejected(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "未知字段",
		"tasks": []map[string]any{{"kind": "requirement", "title": "x", "titel": "typo"}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field in a task = %d (%s), want 400", resp.StatusCode, payload)
	}
	body := decodeBody[ErrorBody](t, payload)
	if body.Code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", body.Code)
	}
	if len(body.Details) != 1 || body.Details[0].Field != "titel" {
		t.Errorf("details = %+v, want one entry naming the unknown field", body.Details)
	}
}

// TestCreateProjectTasksBodyTooLarge keeps the existing 1 MiB body cap over the
// enlarged request: an oversized body is a 413 too_large and reaches no service
// code (the AC's "现有解码上限，不重做").
func TestCreateProjectTasksBodyTooLarge(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	projectsBefore := countRows(t, a, "SELECT COUNT(*) FROM projects")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP",
		"name":       strings.Repeat("x", 1<<20+1024),
		"tasks":      []map[string]any{{"kind": "requirement", "title": "撑爆请求体"}},
	})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d (%s), want 413", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "too_large" {
		t.Errorf("code = %q, want too_large", body.Code)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM projects"); got != projectsBefore {
		t.Errorf("projects = %d, want %d (an oversized body creates nothing)", got, projectsBefore)
	}
}
