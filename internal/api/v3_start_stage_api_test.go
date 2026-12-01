package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// Issue #209 group A over HTTP: POST /v1/projects takes an optional start_stage
// (a configured stage name), materialises only that stage and the ones after it,
// keeps the configured ordinals, and GET /v1/stages answers stage_total.
//
// The harness flow is three stages: intake (1) / solution (2) / delivery (3).

// openCardSQL reads the title and body of the opening card of one project.
const openCardSQL = "SELECT t.title, t.description_md" +
	" FROM tasks t JOIN projects p ON p.id = t.project_id" +
	" WHERE p.project_id = ? AND t.kind = ? ORDER BY t.id ASC LIMIT 1"

// stageRowsOfProject answers the stage rows of one project.
func stageRowsOfProject(t *testing.T, a *apiServer, projectID string) []v3StageResponse {
	t.Helper()
	_, payload := a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	return decodeBody[v3StageListResponse](t, payload).Items
}

// openCardText reads the title and body of the opening card of one project.
func openCardText(t *testing.T, a *apiServer, projectID string) (string, string) {
	t.Helper()
	var title, body string
	err := a.store.Read().QueryRowContext(context.Background(), openCardSQL,
		projectID, int(enum.Orchestrate)).Scan(&title, &body)
	if err != nil {
		t.Fatalf("read opening card of %s: %v", projectID, err)
	}
	return title, body
}

// TestCreateProjectWithoutStartStage is AC-1 on the server side: without
// start_stage the behaviour is the pre-#209 one — M rows, ordinals 1..M, only
// the first open, and an opening card that still quotes the empty upstream
// handoff of the first stage.
func TestCreateProjectWithoutStartStage(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "全量阶段")

	rows := stageRowsOfProject(t, a, projectID)
	if len(rows) != 3 {
		t.Fatalf("stages = %d, want 3", len(rows))
	}
	wantKeys := []string{"intake", "solution", "delivery"}
	for i, row := range rows {
		if row.Ordinal != i+1 || row.Key != wantKeys[i] {
			t.Errorf("stage %d = %s/ordinal %d, want %s/%d", i, row.Key, row.Ordinal, wantKeys[i], i+1)
		}
		wantStatus := enum.StagePending
		if i == 0 {
			wantStatus = enum.StageOpen
		}
		if row.Status != wantStatus {
			t.Errorf("stage %d status = %s, want %s", i, row.Status, wantStatus)
		}
	}

	title, body := openCardText(t, a, projectID)
	if !strings.Contains(title, "第 1/3 阶段") {
		t.Errorf("card title = %q, want 第 1/3 阶段", title)
	}
	if !strings.Contains(body, "上游给的说明：") {
		t.Errorf("card body lost the upstream section:\n%s", body)
	}
	if !strings.Contains(body, "> （无）") {
		t.Errorf("card body lost the empty-handoff quote:\n%s", body)
	}
}

// TestCreateProjectStartStageSuffix is AC-2 / AC-4 / AC-5 over HTTP: the
// suffix is materialised, its ordinals are the configured ones, exactly the
// first row opens, stage_total stays M and the card reads 第 N/M 阶段.
func TestCreateProjectStartStageSuffix(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": "中间起步", "start_stage": "solution",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	_, payload = a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	list := decodeBody[v3StageListResponse](t, payload)
	if list.StageTotal != 3 {
		t.Errorf("stage_total = %d, want 3 (the configured stage count)", list.StageTotal)
	}
	if len(list.Items) != 2 {
		t.Fatalf("items = %d, want 2 (solution..delivery)", len(list.Items))
	}
	if list.Items[0].Key != "solution" || list.Items[0].Ordinal != 2 || list.Items[0].Status != enum.StageOpen {
		t.Errorf("first row = %+v, want solution/2/open", list.Items[0])
	}
	if list.Items[1].Key != "delivery" || list.Items[1].Ordinal != 3 || list.Items[1].Status != enum.StagePending {
		t.Errorf("second row = %+v, want delivery/3/pending", list.Items[1])
	}
	// AC-3: the skipped stage is absent from the response, with no placeholder.
	for _, row := range list.Items {
		if row.Key == "intake" {
			t.Errorf("the skipped stage intake is served at ordinal %d", row.Ordinal)
		}
	}

	title, body := openCardText(t, a, projectID)
	if !strings.Contains(title, "第 2/3 阶段") {
		t.Errorf("card title = %q, want 第 2/3 阶段 (x = N, y = M)", title)
	}
	if !strings.Contains(body, "从第 2 阶段起步、无上游交接") {
		t.Errorf("card body misses the mid-flow sentence:\n%s", body)
	}
	if strings.Contains(body, "上游给的说明") || strings.Contains(body, "回退理由") {
		t.Errorf("card body still quotes an upstream handoff / rollback reason:\n%s", body)
	}
}

// TestCreateProjectStartStageRejected is AC-7 / AC-8: a stage of another flow
// and the three wrong JSON types are all 400 with details.field = start_stage,
// and none of them creates a project or a stage row.
func TestCreateProjectStartStageRejected(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")

	projectsBefore := countRows(t, a, "SELECT COUNT(*) FROM projects")
	stagesBefore := countRows(t, a, "SELECT COUNT(*) FROM project_stages")

	cases := []struct {
		name string
		body map[string]any
	}{
		{name: "unknown stage", body: map[string]any{"product_id": "APP", "name": "未知", "start_stage": "review"}},
		{name: "number", body: map[string]any{"product_id": "APP", "name": "数字", "start_stage": 2}},
		{name: "object", body: map[string]any{"product_id": "APP", "name": "对象", "start_stage": map[string]any{"name": "solution"}}},
		{name: "boolean", body: map[string]any{"product_id": "APP", "name": "布尔", "start_stage": true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := a.do(t, http.MethodPost, "/v1/projects", tc.body)
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("create project = %d (%s), want 400", resp.StatusCode, payload)
			}
			body := decodeBody[ErrorBody](t, payload)
			if body.Code != "invalid_argument" {
				t.Errorf("code = %q, want invalid_argument", body.Code)
			}
			if len(body.Details) != 1 || body.Details[0].Field != "start_stage" {
				t.Errorf("details = %+v, want one entry with field=start_stage", body.Details)
			}
		})
	}

	// The unknown-name answer lists the stages the running flow has, so a client
	// can correct itself from the response alone.
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": "未知", "start_stage": "review",
	})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(payload), "intake / solution / delivery") {
		t.Errorf("answer = %d (%s), want 400 listing the configured stages", resp.StatusCode, payload)
	}

	if got := countRows(t, a, "SELECT COUNT(*) FROM projects"); got != projectsBefore {
		t.Errorf("projects = %d, want %d (a rejected start_stage creates nothing)", got, projectsBefore)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM project_stages"); got != stagesBefore {
		t.Errorf("stage rows = %d, want %d (a rejected start_stage creates nothing)", got, stagesBefore)
	}
}

// TestSkippedStageIsNotATarget is AC-10: the skipped stage cannot be a rollback
// target, a settlement target or the stage a card lands in — each answers 4xx
// with a specific code and the stage rows do not move.
func TestSkippedStageIsNotATarget(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": "跳过第一段", "start_stage": "solution",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID
	rowsBefore := stageRowsOfProject(t, a, projectID)

	// The skipped stage has no ps_ id, so a client can only name it by the
	// identifier it does know (the configured key).
	skipped := "intake"
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/rollback", map[string]any{
		"target_stage_id": skipped, "actor": "cto", "reason": "跳过阶段不能回退",
	})
	if resp.StatusCode < 400 {
		t.Fatalf("rollback to the skipped stage = %d (%s), want a 4xx", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "not_found" {
		t.Errorf("rollback code = %q, want not_found", body.Code)
	}

	resp, payload = a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": skipped, "actor": "cto",
	})
	if resp.StatusCode < 400 {
		t.Fatalf("settle of the skipped stage = %d (%s), want a 4xx", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "not_found" {
		t.Errorf("settle code = %q, want not_found", body.Code)
	}

	// A card of the skipped stage whitelist has no open stage to land in: the
	// project starts at stage 2, so requirement belongs to no row of it.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "requirement", "title": "跳过阶段的任务",
	})
	if resp.StatusCode < 400 {
		t.Fatalf("task in the skipped stage = %d (%s), want a 4xx", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "kind_not_in_stage" {
		t.Errorf("task code = %q, want kind_not_in_stage", body.Code)
	}

	rowsAfter := stageRowsOfProject(t, a, projectID)
	if len(rowsAfter) != len(rowsBefore) {
		t.Fatalf("stage rows = %d, want %d (a rejected target must not move rows)", len(rowsAfter), len(rowsBefore))
	}
	for i := range rowsBefore {
		if rowsAfter[i].StageID != rowsBefore[i].StageID || rowsAfter[i].Status != rowsBefore[i].Status {
			t.Errorf("stage %d moved: %+v -> %+v", i, rowsBefore[i], rowsAfter[i])
		}
	}
}
