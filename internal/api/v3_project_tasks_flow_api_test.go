package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// Issue #229 over HTTP, part 2: what the pre-filled tasks do *after* the project
// exists. These cases pin AC12 / AC13 / AC15 / AC16 / AC17 (plus the AC3
// regression) through the real router over the real store, so a client sees
// exactly these statuses, stage rows and card states.
//
// The fixture is the gate flow of v3_gate_api_test.go: intake [requirement] /
// solution [design, breakdown] / delivery [dev], three stages with disjoint
// whitelists. Disjoint whitelists are what "the whitelist comes from the stage the
// project starts at" needs in order to be observable at all.

// taskCardsOfProject lists the cards of one project through the documented filter.
func taskCardsOfProject(t *testing.T, a *apiServer, projectID string) []v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?project_id="+projectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list cards of %s = %d (%s)", projectID, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskListResponse](t, payload).Items
}

// taskDepsOf reads one card's dependency list through the documented endpoint.
func taskDepsOf(t *testing.T, a *apiServer, taskID string) []string {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks/dependencies?task_id="+taskID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dependencies of %s = %d (%s)", taskID, resp.StatusCode, payload)
	}
	return decodeBody[v3DependencyList](t, payload).Items
}

// createProjectWithTasksGate creates one project with pre-filled tasks on the gate
// flow and returns its business id.
func createProjectWithTasksGate(t *testing.T, a *apiServer, name string, tasks []map[string]any) string {
	t.Helper()
	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": name, "tasks": tasks,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project %q with tasks = %d (%s), want 201", name, resp.StatusCode, payload)
	}
	return decodeBody[v3ProjectResponse](t, payload).ProjectID
}

// ── AC12: 数组顺序不是写入顺序 ───────────────────────────────────────────

// TestProjectTasksDependencyOrderAC12 is AC12 over HTTP: a request that lists B
// (depending on A) before A is accepted as it is, both cards are written, A is
// dispatchable while B waits, the edge B → A exists — and running the same
// request shape again yields the same graph, because the request order was never
// the write order.
//
// The pre-filled work lives on the open stage (intake, whitelist [requirement]),
// so both cards are requirement cards.
func TestProjectTasksDependencyOrderAC12(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")

	// oneRun is everything the client can see after one request. Running it twice
	// and comparing the two observations is the "same request, same result" half
	// of AC12; the ids differ per run because a repeated task_id is a 409.
	type oneRun struct {
		projectID string
		aID, bID  string
		statusA   enum.TaskStatus
		statusB   enum.TaskStatus
		depsOfA   []string
		depsOfB   []string
		claimed   string
	}
	run := func(suffix, workerID string) oneRun {
		obs := oneRun{aID: "t_a_" + suffix, bID: "t_b_" + suffix}
		obs.projectID = createProjectWithTasksGate(t, a, "依赖顺序 "+suffix, []map[string]any{
			// B first on purpose: it depends on a task the same request writes later.
			{"kind": "requirement", "title": "B 依赖 A", "task_id": obs.bID, "depends_on": []string{obs.aID}},
			{"kind": "需求", "title": "A 无依赖", "task_id": obs.aID},
		})

		openStage := gateStages(t, a, obs.projectID)[0]
		cards := taskCardsOfProject(t, a, obs.projectID)
		if len(cards) != 2 {
			t.Fatalf("cards of %s = %+v, want the 2 pre-filled cards", obs.projectID, cards)
		}
		for _, card := range cards {
			switch card.TaskID {
			case obs.aID:
				obs.statusA = card.Status
			case obs.bID:
				obs.statusB = card.Status
			default:
				t.Fatalf("unexpected card %s in project %s", card.TaskID, obs.projectID)
			}
			if card.ProjectStageID == nil || *card.ProjectStageID != openStage.StageID {
				t.Errorf("card %s stage = %v, want the open stage %s", card.TaskID, card.ProjectStageID, openStage.StageID)
			}
		}
		obs.depsOfA = taskDepsOf(t, a, obs.aID)
		obs.depsOfB = taskDepsOf(t, a, obs.bID)

		// Only A is dispatchable, so a requirement worker is handed A. A lone
		// worker id per run keeps the "one worker, one lease" rule out of the way.
		heartbeat(t, a, workerID, "requirement")
		obs.claimed = claimCard(t, a, workerID, "requirement").TaskID
		return obs
	}

	first := run("r1", "w_r1")
	second := run("r2", "w_r2")

	for i, obs := range []oneRun{first, second} {
		if obs.statusA != enum.Ready {
			t.Errorf("run %d: A (%s) status = %s, want ready", i+1, obs.aID, obs.statusA)
		}
		if obs.statusB != enum.Pending {
			t.Errorf("run %d: B (%s) status = %s, want pending (its dependency A is not done)", i+1, obs.bID, obs.statusB)
		}
		if len(obs.depsOfB) != 1 || obs.depsOfB[0] != obs.aID {
			t.Errorf("run %d: dependencies of B = %v, want exactly [%s]", i+1, obs.depsOfB, obs.aID)
		}
		if len(obs.depsOfA) != 0 {
			t.Errorf("run %d: dependencies of A = %v, want none", i+1, obs.depsOfA)
		}
		if obs.claimed != obs.aID {
			t.Errorf("run %d: claim returned %s, want A (%s) — B must not be dispatchable", i+1, obs.claimed, obs.aID)
		}
	}

	// The same request, run twice, leaves the same shape behind.
	if first.projectID == second.projectID {
		t.Fatalf("both requests answered project %s, want two projects", first.projectID)
	}
	if first.statusA != second.statusA || first.statusB != second.statusB || len(first.depsOfB) != len(second.depsOfB) {
		t.Errorf("the two runs disagree: %+v vs %+v", first, second)
	}
}

// ── AC13: 起步阶段的白名单 ──────────────────────────────────────────────

// TestProjectTasksStartStageWhitelistAC13 is AC13 over HTTP: with the project
// starting at the third stage, a request carrying one dev task is accepted, the
// stage rows start at the third stage (configured ordinal kept, no renumbering),
// only that stage is open, and the card hangs off it.
//
// The second half is the proof that the whitelist is read from *that* stage and
// not from the first configured one: requirement is allowed on intake alone, so
// the same request with a requirement task is refused with the kinds delivery
// actually accepts.
func TestProjectTasksStartStageWhitelistAC13(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "第三段起步带任务", "start_stage": "delivery",
		"tasks": []map[string]any{{"kind": "dev", "title": "实施活", "task_id": "t_dev_start"}},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project at delivery with a dev task = %d (%s), want 201", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	_, payload = a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	list := decodeBody[v3StageListResponse](t, payload)
	if list.StageTotal != 3 {
		t.Errorf("stage_total = %d, want 3 (the configured stage count)", list.StageTotal)
	}
	if len(list.Items) != 1 {
		t.Fatalf("stage rows = %d (%+v), want 1 (delivery only)", len(list.Items), list.Items)
	}
	delivery := list.Items[0]
	if delivery.Key != "delivery" || delivery.Ordinal != 3 {
		t.Errorf("stage row = %s/ordinal %d, want delivery/3 (the configured position, not 1)", delivery.Key, delivery.Ordinal)
	}
	if delivery.Status != enum.StageOpen {
		t.Errorf("delivery status = %s, want open", delivery.Status)
	}

	cards := stageCards(t, a, delivery.StageID)
	if len(cards) != 1 {
		t.Fatalf("cards of delivery = %+v, want the 1 pre-filled card", cards)
	}
	card := cards[0]
	if card.TaskID != "t_dev_start" || card.Kind != "dev" {
		t.Errorf("card = %s/%s, want t_dev_start/dev", card.TaskID, card.Kind)
	}
	if card.Status != enum.Ready {
		t.Errorf("card status = %s, want ready", card.Status)
	}
	if card.ProjectStageID == nil || *card.ProjectStageID != delivery.StageID {
		t.Errorf("card stage = %v, want delivery %s", card.ProjectStageID, delivery.StageID)
	}
	if card.StageKey == nil || *card.StageKey != "delivery" {
		t.Errorf("card stage_key = %v, want delivery", card.StageKey)
	}

	// Reverse evidence: requirement belongs to intake only, so at delivery it is
	// outside the whitelist — and the answer lists the kinds delivery accepts.
	projectsBefore := countRows(t, a, "SELECT COUNT(*) FROM projects")
	tasksBefore := countRows(t, a, "SELECT COUNT(*) FROM tasks")
	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "第三段起步带错类型", "start_stage": "delivery",
		"tasks": []map[string]any{{"kind": "requirement", "title": "需求", "task_id": "t_req_at_delivery"}},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("requirement at delivery = %d (%s), want 400", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "kind_not_in_stage" {
		t.Errorf("code = %q, want kind_not_in_stage", code)
	}
	if !strings.Contains(string(payload), "开发(dev)") {
		t.Errorf("400 body does not list delivery's own kinds: %s", payload)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM projects"); got != projectsBefore {
		t.Errorf("projects = %d, want %d (the refused request writes nothing)", got, projectsBefore)
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks"); got != tasksBefore {
		t.Errorf("cards = %d, want %d (the refused request writes nothing)", got, tasksBefore)
	}
}

// ── AC15: 并发两个带任务的建项目 ─────────────────────────────────────────

// TestProjectTasksConcurrentCreateAC15 is AC15 over HTTP: two concurrent
// create-project requests on the same product, each carrying one task with its
// own task_id, both answer 201 with different project ids. Each task belongs to
// its own project and to no other, and nothing half-written survives: 2 projects,
// 2 cards, 6 stage rows and no dependency / attachment row.
//
// The requests are released together through one channel and joined with a
// WaitGroup — the ordering is the scheduler's, never a sleep.
func TestProjectTasksConcurrentCreateAC15(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")

	type reply struct {
		status  int
		payload []byte
		err     error
	}
	const requests = 2
	replies := make([]reply, requests)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, err := json.Marshal(map[string]any{
				"product_id": "APP", "name": fmt.Sprintf("并发建项目 %d", i),
				"tasks": []map[string]any{{
					"kind": "requirement", "title": fmt.Sprintf("并发任务 %d", i),
					"task_id": fmt.Sprintf("t_conc_%d", i),
				}},
			})
			if err != nil {
				replies[i] = reply{err: err}
				return
			}
			// A raw request rather than the harness helper: this runs off the test
			// goroutine, where t.Fatalf is not allowed.
			<-start
			resp, err := a.server.Client().Post(a.server.URL+"/v1/projects", "application/json", bytes.NewReader(body))
			if err != nil {
				replies[i] = reply{err: err}
				return
			}
			defer resp.Body.Close()
			payload, err := io.ReadAll(resp.Body)
			replies[i] = reply{status: resp.StatusCode, payload: payload, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	projectIDs := make([]string, requests)
	for i, got := range replies {
		if got.err != nil {
			t.Fatalf("concurrent create %d: %v", i, got.err)
		}
		if got.status != http.StatusCreated {
			t.Fatalf("concurrent create %d = %d (%s), want 201", i, got.status, got.payload)
		}
		projectIDs[i] = decodeBody[v3ProjectResponse](t, got.payload).ProjectID
	}
	if projectIDs[0] == projectIDs[1] {
		t.Fatalf("both requests answered project %s, want two ids", projectIDs[0])
	}

	// No crossing: each project holds exactly its own card, on its own open stage.
	for i, projectID := range projectIDs {
		cards := taskCardsOfProject(t, a, projectID)
		if len(cards) != 1 {
			t.Fatalf("cards of %s = %+v, want exactly its own 1 card", projectID, cards)
		}
		want := fmt.Sprintf("t_conc_%d", i)
		if cards[0].TaskID != want {
			t.Errorf("project %s holds card %s, want %s", projectID, cards[0].TaskID, want)
		}
		if cards[0].ProjectID != projectID {
			t.Errorf("card %s project_id = %s, want %s", cards[0].TaskID, cards[0].ProjectID, projectID)
		}
		stages := gateStages(t, a, projectID)
		if len(stages) != 3 || stages[0].Status != enum.StageOpen {
			t.Fatalf("stages of %s = %+v, want 3 rows with the first open", projectID, stages)
		}
		if cards[0].ProjectStageID == nil || *cards[0].ProjectStageID != stages[0].StageID {
			t.Errorf("card %s stage = %v, want its own open stage %s", cards[0].TaskID, cards[0].ProjectStageID, stages[0].StageID)
		}
	}

	// No half project left behind: two of everything the requests write, none of
	// the tables that would show a split transaction.
	for _, want := range []struct {
		table string
		query string
		rows  int
	}{
		{"projects", "SELECT COUNT(*) FROM projects", 2},
		{"tasks", "SELECT COUNT(*) FROM tasks", 2},
		{"project_stages", "SELECT COUNT(*) FROM project_stages", 6},
		{"task_deps", "SELECT COUNT(*) FROM task_deps", 0},
		{"attachments", "SELECT COUNT(*) FROM attachments", 0},
	} {
		if got := countRows(t, a, want.query); got != want.rows {
			t.Errorf("%s rows = %d, want %d", want.table, got, want.rows)
		}
	}
}

// ── AC16: 预置任务同样挡住结算与推进 ─────────────────────────────────────

// TestProjectTasksOpenCardsGateAdvanceAC16 is AC16 over HTTP: the pre-filled card
// is an open business card like any other, so settling the stage is a 409
// stage_has_open_cards naming it and a plain advance is a 409 settle_required.
// Once the pre-filled card is delivered and approved, the same sequence goes
// through and the stage closes.
func TestProjectTasksOpenCardsGateAdvanceAC16(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")
	projectID := createProjectWithTasksGate(t, a, "预置任务的闸门", []map[string]any{
		{"kind": "requirement", "title": "预置需求", "task_id": "t_req_gate"},
	})
	intake := gateStages(t, a, projectID)[0]

	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("settle with an open pre-filled card = %d (%s), want 409", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "stage_has_open_cards" {
		t.Errorf("code = %q, want stage_has_open_cards", code)
	}
	if !strings.Contains(string(payload), "t_req_gate") {
		t.Errorf("409 body does not name the pre-filled card: %s", payload)
	}

	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "settle_required" {
		t.Fatalf("advance before the settlement = %d %s, want 409 settle_required", resp.StatusCode, payload)
	}

	// Deliver and approve the pre-filled card through the ordinary lifecycle.
	heartbeat(t, a, "w_biz", "requirement")
	card := claimCard(t, a, "w_biz", "requirement")
	if card.TaskID != "t_req_gate" {
		t.Fatalf("claimed %s, want the pre-filled card t_req_gate", card.TaskID)
	}
	materialID := deliverMaterial(t, a, "# 预置需求的交付")
	resp, payload = reportCard(t, a, card.TaskID, card.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report the pre-filled card = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.InReview {
		t.Errorf("status after the delivery = %s, want in_review", got)
	}
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve the pre-filled card = %d (%s)", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.Done {
		t.Errorf("status after the approval = %s, want done", got)
	}

	// Settle → deliver the settlement → advance: the gate lets the stage close.
	advanced := settleAndAdvance(t, a, intake.StageID)
	if advanced.Stage.Status != enum.StageDone {
		t.Errorf("completed stage = %s, want done", advanced.Stage.Status)
	}
	if advanced.NextStage == nil || advanced.NextStage.Ordinal != 2 {
		t.Errorf("next stage = %+v, want stage 2", advanced.NextStage)
	}
}

// ── AC17: 后续阶段照旧生成编排卡 ────────────────────────────────────────

// TestProjectTasksNextStageOrchestrationAC17 is AC17 over HTTP: a project created
// with pre-filled tasks suppresses the orchestration card of its *first* stage
// only. After that stage is finished, settled and advanced, the second stage
// carries exactly one ready orchestration card and the orchestration worker can
// claim it.
func TestProjectTasksNextStageOrchestrationAC17(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")
	projectID := createProjectWithTasksGate(t, a, "预置任务的后续阶段", []map[string]any{
		{"kind": "requirement", "title": "预置需求", "task_id": "t_req_next"},
	})
	intake := gateStages(t, a, projectID)[0]

	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")
	advanced := settleAndAdvance(t, a, intake.StageID)
	if advanced.NextStage == nil || advanced.NextStage.Ordinal != 2 || advanced.NextStage.Status != enum.StageOpen {
		t.Fatalf("next stage = %+v, want stage 2 open", advanced.NextStage)
	}
	if advanced.CreatedTaskID == "" {
		t.Fatal("the advance created no orchestration card")
	}
	second := advanced.NextStage

	cards := stageCards(t, a, second.StageID)
	if len(cards) != 1 {
		t.Fatalf("cards of the second stage = %d (%+v), want exactly 1 orchestration card", len(cards), cards)
	}
	orch := cards[0]
	if orch.TaskID != advanced.CreatedTaskID {
		t.Errorf("card = %s, want the one the advance reported %s", orch.TaskID, advanced.CreatedTaskID)
	}
	if orch.Kind != "orchestrate" || orch.KindID != 5 {
		t.Errorf("card kind = %s/%d, want orchestrate/5", orch.Kind, orch.KindID)
	}
	if orch.Status != enum.Ready {
		t.Errorf("orchestration card status = %s, want ready", orch.Status)
	}
	if orch.ProjectStageID == nil || *orch.ProjectStageID != second.StageID {
		t.Errorf("orchestration card stage = %v, want the second stage %s", orch.ProjectStageID, second.StageID)
	}

	// Claimable: the orchestration worker is handed it, and it lands in progress.
	claimed := claimCard(t, a, "w_orch", "orchestrate")
	if claimed.TaskID != orch.TaskID {
		t.Errorf("claimed %s, want the second stage card %s", claimed.TaskID, orch.TaskID)
	}
	if claimed.ProjectStageID == nil || *claimed.ProjectStageID != second.StageID {
		t.Errorf("claimed card stage = %v, want the second stage %s", claimed.ProjectStageID, second.StageID)
	}
	if got := cardOf(t, a, claimed.TaskID).Status; got != enum.InProgress {
		t.Errorf("status after the claim = %s, want in_progress", got)
	}
}

// ── AC3 回归：预置阶段没有可领取的编排任务 ─────────────────────────────

// TestProjectTasksOrchestratorHasNothingToClaimAC3 is the AC3 regression next to
// this card work: a project created with a non-empty tasks array writes no
// orchestration card, so the orchestration worker is answered 204 instead of a
// card, and the pre-filled business card is left ready and unleased.
func TestProjectTasksOrchestratorHasNothingToClaimAC3(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")
	projectID := createProjectWithTasksGate(t, a, "预置阶段无编排卡", []map[string]any{
		{"kind": "requirement", "title": "预置需求", "task_id": "t_req_noc"},
	})

	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w_orch", "kind": "orchestrate",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("orchestrate claim on a pre-filled project = %d (%s), want 204", resp.StatusCode, payload)
	}

	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks"+
		" WHERE kind = ? AND project_id = (SELECT id FROM projects WHERE project_id = ?)",
		int(enum.Orchestrate), projectID); got != 0 {
		t.Errorf("orchestration cards of %s = %d, want 0", projectID, got)
	}

	cards := taskCardsOfProject(t, a, projectID)
	if len(cards) != 1 {
		t.Fatalf("cards of %s = %+v, want the 1 pre-filled card", projectID, cards)
	}
	card := cards[0]
	if card.TaskID != "t_req_noc" || card.Kind != "requirement" {
		t.Errorf("card = %s/%s, want t_req_noc/requirement", card.TaskID, card.Kind)
	}
	if card.Status != enum.Ready || card.WorkerID != nil || card.LeaseID != nil {
		t.Errorf("pre-filled card after the orchestrate claim = %+v, want ready and unleased", card)
	}
}
