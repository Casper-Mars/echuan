package api

import (
	"context"
	"net/http"
	"sort"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// GET /v1/stages acceptance (tech design flow-stage-refactor-195 §6.1/§6.3) and
// the stage triple on the task DTO.
//
// The router is the real one (NewRouterV3 over the real store), so these tests
// pin what a client actually receives.

// createProject creates one project over HTTP and returns its business id.
func createProject(t *testing.T, a *apiServer, productID, name string) string {
	t.Helper()
	a.seedProduct(t, productID)
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": productID, "name": name,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3ProjectResponse](t, payload).ProjectID
}

// countRows runs a scalar count against the test database.
func countRows(t *testing.T, a *apiServer, query string, args ...any) int {
	t.Helper()
	var n int
	if err := a.store.Read().QueryRowContext(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", query, err)
	}
	return n
}

// TestStagesOfNewProject is the acceptance point of §7.1 over HTTP: a project
// created without start_stage materialises every configured stage, ordinal 1..M
// (the configured positions), exactly one of them open — and it creates no task.
//
// The ordinal of a row is the position in the configured sequence, not the
// position inside the project (issue #209 A-3): a project created at the Nth
// stage has rows N..M, so "1..M without gaps" is only true for a project that
// started at the first stage — which is this one.
func TestStagesOfNewProject(t *testing.T) {
	// The built-in default flow: this test pins the stage sequence a project
	// materialises from the shipped configuration.
	a := newAPIServerWithConfig(t, platform.DefaultConfig())
	projectID := createProject(t, a, "APP", "登录改造")

	// The project is a container plus its opening card: stage 1 opens and carries
	// exactly one orchestration card (§7.1 step 3), no business card exists.
	if got := countRows(t, a, `SELECT COUNT(*) FROM tasks`); got != 1 {
		t.Errorf("tasks after creating a project = %d, want 1 (the orchestration card)", got)
	}
	if got := countRows(t, a,
		`SELECT COUNT(*) FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
		  WHERE t.kind = ? AND t.status = ? AND ps.ordinal = 1`,
		int(enum.Orchestrate), int(enum.Ready)); got != 1 {
		t.Errorf("orchestration cards of stage 1 = %d, want 1 (kind 5, ready)", got)
	}

	resp, payload := a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list stages = %d (%s)", resp.StatusCode, payload)
	}
	list := decodeBody[v3StageListResponse](t, payload)
	want := platform.DefaultFlowProfile().Stages
	if len(want) == 0 {
		t.Fatal("the built-in default flow has no stage sequence")
	}
	if len(list.Items) != len(want) {
		t.Fatalf("stages = %d, want %d (one row per configured stage)", len(list.Items), len(want))
	}
	// stage_total is the configured stage count M, never the row count: it is the
	// denominator a client renders "第 x / y 段" with (§5.2).
	if list.StageTotal != len(want) {
		t.Errorf("stage_total = %d, want %d (the configured stage count)", list.StageTotal, len(want))
	}

	open := 0
	for i, stage := range list.Items {
		if stage.Ordinal != i+1 {
			t.Errorf("stage %d ordinal = %d, want %d (configured position)", i, stage.Ordinal, i+1)
		}
		if stage.Key != want[i].Name {
			t.Errorf("stage %d key = %q, want %q", i, stage.Key, want[i].Name)
		}
		if stage.Label != want[i].LabelOrName() {
			t.Errorf("stage %d label = %q, want %q", i, stage.Label, want[i].LabelOrName())
		}
		if len(stage.Kinds) == 0 {
			t.Errorf("stage %d has an empty whitelist, want the configured kinds", i)
		}
		for j, kind := range stage.Kinds {
			if kind.ID != want[i].KindIDs[j] {
				t.Errorf("stage %d kinds[%d].id = %d, want %d", i, j, kind.ID, want[i].KindIDs[j])
			}
			if kind.Name == "" || kind.Label == "" || kind.Material == "" {
				t.Errorf("stage %d kinds[%d] = %+v, want name/label/material filled", i, j, kind)
			}
		}
		if stage.Status == enum.StageOpen {
			open++
			if stage.Ordinal != 1 {
				t.Errorf("open stage ordinal = %d, want 1", stage.Ordinal)
			}
		}
		if stage.StageID == "" {
			t.Errorf("stage %d has no stage_id", i)
		}
	}
	if open != 1 {
		t.Fatalf("open stages = %d, want exactly 1", open)
	}
}

// TestStageByIDDTO is §6.3 verbatim: the field set of one stage, the two derived
// fields and the deliberate absence of a "current stage" field.
func TestStageByIDDTO(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "阶段 DTO")

	_, payload := a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	list := decodeBody[v3StageListResponse](t, payload)
	stageID := list.Items[1].StageID

	resp, payload := a.do(t, http.MethodGet, "/v1/stages?id="+stageID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get stage = %d (%s)", resp.StatusCode, payload)
	}

	// The exact key set: every field §6.3 lists, and nothing that pretends to be
	// the project's current stage.
	raw := decodeBody[map[string]any](t, payload)
	got := make([]string, 0, len(raw))
	for key := range raw {
		got = append(got, key)
	}
	sort.Strings(got)
	want := []string{
		"decided_by", "done_at", "done_tasks", "handoff_md", "issues", "key", "kinds",
		"label", "last_settle_task_id", "notes", "open_tasks", "ordinal", "settled_at",
		"settled_by", "settling_task_id", "stage_id", "status",
	}
	if len(got) != len(want) {
		t.Fatalf("stage keys = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("stage keys = %v, want %v", got, want)
		}
	}

	stage := decodeBody[v3StageResponse](t, payload)
	if stage.StageID != stageID || stage.Ordinal != 2 {
		t.Errorf("stage = %+v", stage)
	}
	if stage.Status != enum.StagePending {
		t.Errorf("status = %s, want pending", stage.Status)
	}
	if stage.HandoffMD != "" || len(stage.Issues) != 0 {
		t.Errorf("handoff/issues = %q/%v, want empty (this stage was never settled)", stage.HandoffMD, stage.Issues)
	}
	if stage.SettledAt != nil || stage.SettledBy != nil || stage.DecidedBy != nil || stage.DoneAt != nil {
		t.Errorf("settlement fields = %v/%v/%v/%v, want all null",
			stage.SettledAt, stage.SettledBy, stage.DecidedBy, stage.DoneAt)
	}
	if stage.SettlingTaskID != nil || stage.LastSettleTaskID != nil {
		t.Errorf("derived ids = %v/%v, want both null",
			stage.SettlingTaskID, stage.LastSettleTaskID)
	}
	if stage.OpenTasks != 0 || stage.DoneTasks != 0 {
		t.Errorf("open/done tasks = %d/%d, want 0/0", stage.OpenTasks, stage.DoneTasks)
	}

	// A delivered settlement and a running one: the two derived ids answer the
	// question the client must not reverse engineer from the notes timeline.
	ctx := context.Background()
	stagePK := countRows(t, a, `SELECT id FROM project_stages WHERE stage_id = ?`, stageID)
	seedPlatformCard := func(taskID string, kind enum.TaskKind, status enum.TaskStatus) {
		t.Helper()
		var leaseID, leaseUntil, workerID any
		if status == enum.InProgress {
			leaseID, leaseUntil, workerID = "l_"+taskID, "2099-01-01T00:00:00.000Z", "w_"+taskID
		}
		if _, err := a.store.Write().ExecContext(ctx, `
			INSERT INTO tasks (task_id, project_id, kind, project_stage_id, title, status,
			                   lease_id, lease_until, worker_id, create_time, update_time)
			VALUES (?, (SELECT id FROM projects WHERE project_id = ?), ?, ?,
			        '平台卡', ?, ?, ?, ?, '2026-11-26T00:00:00.000Z', '2026-11-26T00:00:00.000Z')`,
			taskID, projectID, int(kind), stagePK, int(status), leaseID, leaseUntil, workerID); err != nil {
			t.Fatalf("seed %s: %v", taskID, err)
		}
	}
	seedPlatformCard("t_settle_done", 6, enum.Done)
	seedPlatformCard("t_settle_running", 6, enum.InProgress)
	seedPlatformCard("t_orchestrate", 5, enum.Ready)

	_, payload = a.do(t, http.MethodGet, "/v1/stages?id="+stageID, nil)
	stage = decodeBody[v3StageResponse](t, payload)
	if stage.SettlingTaskID == nil || *stage.SettlingTaskID != "t_settle_running" {
		t.Errorf("settling_task_id = %v, want t_settle_running", stage.SettlingTaskID)
	}
	if stage.LastSettleTaskID == nil || *stage.LastSettleTaskID != "t_settle_done" {
		t.Errorf("last_settle_task_id = %v, want t_settle_done", stage.LastSettleTaskID)
	}
	// Platform cards never make a stage look unfinished (§7.8).
	if stage.OpenTasks != 0 {
		t.Errorf("open_tasks = %d, want 0 (the seeded cards are all platform cards)", stage.OpenTasks)
	}
}

// TestStagesParameters pins the two query forms and their error answers.
func TestStagesParameters(t *testing.T) {
	a := newAPIServer(t)
	createProject(t, a, "APP", "参数")

	resp, payload := a.do(t, http.MethodGet, "/v1/stages", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no parameters = %d (%s), want 400", resp.StatusCode, payload)
	}
	body := decodeBody[ErrorBody](t, payload)
	if body.Code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", body.Code)
	}

	resp, payload = a.do(t, http.MethodGet, "/v1/stages?id=ps_missing", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown stage = %d (%s), want 404", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "not_found" {
		t.Errorf("code = %q, want not_found", body.Code)
	}

	// A project without stages answers an empty list, not an error: the filter is
	// a resource locator only for ?id=.
	resp, payload = a.do(t, http.MethodGet, "/v1/stages?project_id=APP-404", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unknown project = %d (%s), want 200 with no rows", resp.StatusCode, payload)
	}
	if list := decodeBody[v3StageListResponse](t, payload); len(list.Items) != 0 {
		t.Errorf("items = %d, want 0", len(list.Items))
	}
}

// TestTaskDTOStageFields pins §6.3 for the task DTO: the three stage fields are
// always present, null for a card without a stage, and carry the stage's
// snapshots when the card belongs to one.
func TestTaskDTOStageFields(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "任务阶段字段")

	// A card created over the API belongs to the project's open stage (§7.2): the
	// three fields answer the stage triple, and the id is the value
	// GET /v1/stages?id= takes.
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "requirement", "title": "需求",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task = %d (%s)", resp.StatusCode, payload)
	}
	created := decodeBody[v3TaskResponse](t, payload)

	_, payload = a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	list := decodeBody[v3StageListResponse](t, payload)
	openStage := list.Items[0]
	if created.ProjectStageID == nil || *created.ProjectStageID != openStage.StageID {
		t.Errorf("project_stage_id = %v, want the open stage %s", created.ProjectStageID, openStage.StageID)
	}
	if created.StageKey == nil || *created.StageKey != openStage.Key {
		t.Errorf("stage_key = %v, want %s", created.StageKey, openStage.Key)
	}
	if created.StageLabel == nil || *created.StageLabel != openStage.Label {
		t.Errorf("stage_label = %v, want %s", created.StageLabel, openStage.Label)
	}
	// The keys are always present — the DTO never drops them — and the values are
	// never null for a card the API created: every business card has a stage now.
	taskResp, taskPayload := a.do(t, http.MethodGet, "/v1/tasks?id="+created.TaskID, nil)
	if taskResp.StatusCode != http.StatusOK {
		t.Fatalf("get created task = %d (%s)", taskResp.StatusCode, taskPayload)
	}
	raw := decodeBody[map[string]any](t, taskPayload)
	for _, key := range []string{"project_stage_id", "stage_key", "stage_label"} {
		value, ok := raw[key]
		if !ok {
			t.Fatalf("task body has no %q: %v", key, raw)
		}
		if value == nil {
			t.Errorf("%s = null, want the stage snapshot", key)
		}
	}

	ctx := context.Background()
	var projectPK int64
	if err := a.store.Read().QueryRowContext(ctx,
		`SELECT id FROM projects WHERE project_id = ?`, projectID).Scan(&projectPK); err != nil {
		t.Fatalf("project pk: %v", err)
	}
	if _, err := a.store.Write().ExecContext(ctx, `
		INSERT INTO tasks (task_id, project_id, kind, project_stage_id, title, status, create_time, update_time)
		VALUES ('t_staged', ?, ?, (SELECT id FROM project_stages WHERE stage_id = ?),
		        '归属阶段', ?, '2026-11-26T00:00:00.000Z', '2026-11-26T00:00:00.000Z')`,
		projectPK, int(enum.Requirement), openStage.StageID, int(enum.Ready)); err != nil {
		t.Fatalf("seed staged task: %v", err)
	}

	resp, payload = a.do(t, http.MethodGet, "/v1/tasks?id=t_staged", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task = %d (%s)", resp.StatusCode, payload)
	}
	task := decodeBody[v3TaskResponse](t, payload)
	if task.ProjectStageID == nil || *task.ProjectStageID != openStage.StageID {
		t.Errorf("project_stage_id = %v, want %s", task.ProjectStageID, openStage.StageID)
	}
	if task.StageKey == nil || *task.StageKey != openStage.Key {
		t.Errorf("stage_key = %v, want %s", task.StageKey, openStage.Key)
	}
	if task.StageLabel == nil || *task.StageLabel != openStage.Label {
		t.Errorf("stage_label = %v, want %s", task.StageLabel, openStage.Label)
	}

	// The stage DTO's own counters see both business cards: the one created over the
	// API and the one seeded above. Platform cards never count (§7.8).
	_, payload = a.do(t, http.MethodGet, "/v1/stages?id="+openStage.StageID, nil)
	stage := decodeBody[v3StageResponse](t, payload)
	if stage.OpenTasks != 2 {
		t.Errorf("open_tasks = %d, want 2", stage.OpenTasks)
	}
}
