package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// The stage gate end to end (tech design flow-stage-refactor-195 §6.4-§6.7,
// §7.1-§7.10). Everything here goes through the real router over the real store:
// a client would see exactly these statuses, codes and payloads.

// gateFlowYAML is the documented sample flow (§5.1): three stages with disjoint
// whitelists, which is what the whitelist and advance rules need to be observable.
const gateFlowYAML = `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
    - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
`

// newGateServer runs the gate suite with stage_auto_settle off.
//
// The suite pins the manual answers of the stage gate: 派结算 on a finished stage
// creates a fresh card (201), a second click reuses it, settled_by is the person
// who clicked. Issue #250 leaves every one of those unchanged but adds a
// derivative that runs on the same terminal state, so running this suite with the
// switch off keeps it measuring the manual path only. The automatic dispatch has
// its own suite (v3_auto_settle_api_test.go), which runs on the default value.
func newGateServer(t *testing.T) *apiServer {
	t.Helper()
	cfg, _ := flowConfig(t, gateFlowYAML)
	cfg.StageAutoSettle = false
	return newAPIServerWithConfig(t, cfg)
}

// gateStages lists a project stages in ordinal order.
func gateStages(t *testing.T, a *apiServer, projectID string) []v3StageResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/stages?project_id="+projectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list stages = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3StageListResponse](t, payload).Items
}

// stageCards asks for one stage cards through the documented filter (§6.1).
func stageCards(t *testing.T, a *apiServer, stageID string) []v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?stage_id="+stageID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list cards of stage %s = %d (%s)", stageID, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskListResponse](t, payload).Items
}

// heartbeat registers a worker declaring the given kinds.
func heartbeat(t *testing.T, a *apiServer, workerID string, kinds ...string) {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", map[string]any{
		"worker_id": workerID, "kinds": kinds,
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat %s = %d (%s)", workerID, resp.StatusCode, payload)
	}
}

// deliverMaterial stores one report material carrying body and returns its id.
func deliverMaterial(t *testing.T, a *apiServer, body string) string {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/materials", map[string]any{
		"kind": "report", "title": "交付", "body_md": body,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create material = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3MaterialResponse](t, payload).MaterialID
}

// claimCard leases one card of a kind and returns it (with its lease id).
func claimCard(t *testing.T, a *apiServer, workerID, kind string) v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": workerID, "kind": kind,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("claim %q by %s = %d (%s)", kind, workerID, resp.StatusCode, payload)
	}
	return decodeBody[v3ClaimResponse](t, payload).Task
}

// reportCard delivers one material on a claimed card.
func reportCard(t *testing.T, a *apiServer, taskID string, leaseID *string, materialID string) (*http.Response, []byte) {
	t.Helper()
	if leaseID == nil {
		t.Fatalf("card %s has no lease", taskID)
	}
	return a.do(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": taskID, "lease_id": *leaseID, "material_id": materialID,
	})
}

// finishBusinessCard drives one business card claim → report → approve.
func finishBusinessCard(t *testing.T, a *apiServer, workerID, kind string) v3TaskResponse {
	t.Helper()
	card := claimCard(t, a, workerID, kind)
	materialID := deliverMaterial(t, a, "# 交付\n\n正文")
	resp, payload := reportCard(t, a, card.TaskID, card.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report %s = %d (%s)", card.TaskID, resp.StatusCode, payload)
	}
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("decide %s = %d (%s)", card.TaskID, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// settleAndAdvance dispatches a settlement, delivers a valid JSON result with the
// orchestration worker and advances the stage.
func settleAndAdvance(t *testing.T, a *apiServer, stageID string) v3AdvanceResponse {
	t.Helper()
	heartbeat(t, a, "w_orch", "orchestrate", "settle")

	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": stageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("settle %s = %d (%s)", stageID, resp.StatusCode, payload)
	}
	settleCard := claimCard(t, a, "w_orch", "settle")
	materialID := deliverMaterial(t, a, `{"handoff_md":"本阶段交接","issues":[]}`)
	resp, payload = reportCard(t, a, settleCard.TaskID, settleCard.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement = %d (%s)", resp.StatusCode, payload)
	}

	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": stageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("advance %s = %d (%s)", stageID, resp.StatusCode, payload)
	}
	return decodeBody[v3AdvanceResponse](t, payload)
}

// errorCode reads the documented code out of a failure body (§6.6).
func errorCode(t *testing.T, payload []byte) string {
	t.Helper()
	return decodeBody[ErrorBody](t, payload).Code
}

// ── §7.1 / §7.2: 建项目开阶段、建任务挂阶段 ───────────────────────────────

func TestGateProjectOpensWithOrchestrationCard(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "立项")

	stages := gateStages(t, a, projectID)
	if len(stages) != 3 {
		t.Fatalf("stages = %d, want 3", len(stages))
	}
	if stages[0].Status != enum.StageOpen || stages[1].Status != enum.StagePending || stages[2].Status != enum.StagePending {
		t.Fatalf("stage statuses = %s/%s/%s, want open/pending/pending",
			stages[0].Status, stages[1].Status, stages[2].Status)
	}

	// §7.1 step 3: the project opens with exactly one orchestration card on stage 1.
	cards := stageCards(t, a, stages[0].StageID)
	if len(cards) != 1 {
		t.Fatalf("cards of the open stage = %d (%+v), want 1 orchestration card", len(cards), cards)
	}
	orch := cards[0]
	if orch.Kind != "orchestrate" || orch.KindID != 5 || orch.KindLabel != "编排" {
		t.Errorf("card = kind %q/%d/%q, want orchestrate/5/编排", orch.Kind, orch.KindID, orch.KindLabel)
	}
	if orch.Status != enum.Ready {
		t.Errorf("orchestration card status = %s, want ready", orch.Status)
	}
	if orch.ProjectStageID == nil || *orch.ProjectStageID != stages[0].StageID {
		t.Errorf("orchestration card stage = %v, want %s", orch.ProjectStageID, stages[0].StageID)
	}
	// The body carries what the agent needs: the whitelist and the instruction to
	// create the work (§7.3 template).
	for _, want := range []string{"可用任务类型（白名单）：需求(requirement)", "本阶段现有任务", "第 1/3 阶段"} {
		if !strings.Contains(orch.DescriptionMD, want) {
			t.Errorf("orchestration body misses %q:\n%s", want, orch.DescriptionMD)
		}
	}
	if stages[0].OpenTasks != 0 {
		t.Errorf("open business cards = %d, want 0 (the platform card does not count)", stages[0].OpenTasks)
	}

	// §6.4: a worker that only declares business kinds finds nothing to claim —
	// there is no business card yet, and the orchestration card is not its kind.
	heartbeat(t, a, "w_biz", "requirement", "design", "breakdown", "dev")
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w_biz", "kind": "requirement",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("claim by a business worker = %d (%s), want 204", resp.StatusCode, payload)
	}
	// §10.1 dispatch isolation: declaring business kinds is not enough to be handed
	// the stage orchestration card — the claim answers 204 and leaves it ready.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w_biz", "kind": "orchestrate",
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("orchestrate claim by a business worker = %d (%s), want 204", resp.StatusCode, payload)
	}
	if got := stageCards(t, a, stages[0].StageID); len(got) != 1 || got[0].Status != enum.Ready || got[0].WorkerID != nil {
		t.Fatalf("orchestration card after the refused claim = %+v, want it still ready and unleased", got)
	}

	// A worker that declared the kind gets the card.
	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	claimed := claimCard(t, a, "w_orch", "orchestrate")
	if claimed.TaskID != orch.TaskID {
		t.Errorf("claimed %s, want the stage orchestration card %s", claimed.TaskID, orch.TaskID)
	}
}

// TestGateProjectWithTasksSkipsOrchestrationCard is the "with tasks" half of
// TestGateProjectOpensWithOrchestrationCard (tech design issue #229 §8.3): the
// same project, created with the stage's first business tasks, opens with no
// orchestration card at all and N business cards on the first stage. The case
// above is left exactly as it was — this one is the second half of the split,
// not a rewrite of it.
func TestGateProjectWithTasksSkipsOrchestrationCard(t *testing.T) {
	a := newGateServer(t)
	a.seedProduct(t, "APP")

	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": "带任务的立项",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "需求一", "task_id": "t_req1"},
			{"kind": "需求", "title": "需求二", "task_id": "t_req2"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project with tasks = %d (%s), want 201", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	stages := gateStages(t, a, projectID)
	if len(stages) != 3 {
		t.Fatalf("stages = %d, want 3", len(stages))
	}
	if stages[0].Status != enum.StageOpen {
		t.Fatalf("first stage status = %s, want open", stages[0].Status)
	}

	// §7.1 step 3 is suppressed: no platform card was written for the open stage.
	cards := stageCards(t, a, stages[0].StageID)
	if len(cards) != 2 {
		t.Fatalf("cards of the open stage = %d (%+v), want the 2 pre-filled business cards", len(cards), cards)
	}
	for _, card := range cards {
		if card.Kind != "requirement" {
			t.Errorf("card %s kind = %q, want requirement", card.TaskID, card.Kind)
		}
		if card.ProjectStageID == nil || *card.ProjectStageID != stages[0].StageID {
			t.Errorf("card %s stage = %v, want the open stage %s", card.TaskID, card.ProjectStageID, stages[0].StageID)
		}
		if card.Status != enum.Ready {
			t.Errorf("card %s status = %s, want ready", card.TaskID, card.Status)
		}
	}
	if got := countRows(t, a, "SELECT COUNT(*) FROM tasks WHERE kind = ?", int(enum.Orchestrate)); got != 0 {
		t.Errorf("orchestration cards = %d, want 0 (a pre-filled stage opens without one)", got)
	}
	// The other two stages are untouched: opening the project pre-fills the first
	// stage only, so they hold no card at all yet.
	for _, stage := range stages[1:] {
		if got := stageCards(t, a, stage.StageID); len(got) != 0 {
			t.Errorf("cards of stage %s = %+v, want none", stage.Key, got)
		}
	}
}

// ── §7.2 / §7.4 / §7.5: 白名单、结算落阶段、推进 ─────────────────────────

func TestGateSettleAndAdvance(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "结算推进")
	stages := gateStages(t, a, projectID)
	intake := stages[0]

	// §7.2: the card lands in the open stage and carries its snapshot.
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "requirement", "title": "需求",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create requirement = %d (%s)", resp.StatusCode, payload)
	}
	req := decodeBody[v3TaskResponse](t, payload)
	if req.ProjectStageID == nil || *req.ProjectStageID != intake.StageID {
		t.Fatalf("project_stage_id = %v, want the open stage %s", req.ProjectStageID, intake.StageID)
	}
	if req.StageKey == nil || *req.StageKey != "intake" {
		t.Errorf("stage_key = %v, want intake", req.StageKey)
	}

	// §7.2 step 3: a kind outside the whitelist is refused with the accepted kinds.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "design", "title": "方案",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("create a kind outside the whitelist = %d (%s), want 409", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "kind_not_in_stage" {
		t.Errorf("code = %q, want kind_not_in_stage", code)
	}
	if !strings.Contains(string(payload), "需求(requirement)") {
		t.Errorf("409 body does not list the accepted kinds: %s", payload)
	}

	// §6.6: the platform task types are never created by hand.
	for _, kind := range []string{"orchestrate", "settle"} {
		resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
			"project_id": projectID, "kind": kind, "title": "手工平台卡",
		})
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("create %s by hand = %d (%s), want 400", kind, resp.StatusCode, payload)
		}
		if code := errorCode(t, payload); code != "platform_kind" {
			t.Errorf("create %s code = %q, want platform_kind", kind, code)
		}
	}

	// §7.4 step 5: an unfinished business card blocks the settlement, and the
	// answer names it.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("settle with an open card = %d (%s), want 409", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "stage_has_open_cards" {
		t.Errorf("code = %q, want stage_has_open_cards", code)
	}
	if !strings.Contains(string(payload), req.TaskID) {
		t.Errorf("409 body does not name the unfinished card %s: %s", req.TaskID, payload)
	}

	// §7.5 step 3: no settlement result yet, so the advance is a settle_required.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "settle_required" {
		t.Fatalf("advance without a settlement = %d %s, want 409 settle_required", resp.StatusCode, payload)
	}

	// Finish the business card: from here on the stage has no open business work.
	heartbeat(t, a, "w_biz", "requirement", "design", "breakdown", "dev")
	finishBusinessCard(t, a, "w_biz", "requirement")

	// §6.7: the first dispatch creates the settlement card, the second one reuses it.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("settle = %d (%s), want 201", resp.StatusCode, payload)
	}
	settled := decodeBody[v3SettleResponse](t, payload)
	if settled.SettleTaskID == "" || settled.Reused {
		t.Fatalf("settle = %+v, want a new card", settled)
	}
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("re-settle = %d (%s), want 200 with the running card", resp.StatusCode, payload)
	}
	again := decodeBody[v3SettleResponse](t, payload)
	if !again.Reused || again.SettleTaskID != settled.SettleTaskID {
		t.Fatalf("re-settle = %+v, want %s reused", again, settled.SettleTaskID)
	}

	// The settlement is delivered by the orchestration worker.
	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	card := claimCard(t, a, "w_orch", "settle")
	if card.TaskID != settled.SettleTaskID {
		t.Fatalf("claimed %s, want the settlement card %s", card.TaskID, settled.SettleTaskID)
	}

	// §7.4 step 3: an unusable delivery is a 409 settle_invalid, and the card keeps
	// its lease so the agent can fix the body and report again.
	resp, payload = reportCard(t, a, card.TaskID, card.LeaseID, deliverMaterial(t, a, "这不是 JSON"))
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "settle_invalid" {
		t.Fatalf("invalid delivery = %d %s, want 409 settle_invalid", resp.StatusCode, payload)
	}
	resp, payload = a.do(t, http.MethodGet, "/v1/tasks?id="+card.TaskID, nil)
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.InProgress {
		t.Fatalf("status after the invalid delivery = %s, want in_progress", got)
	}

	// §7.4 step 4-5: a valid delivery lands in the stage row and closes the card —
	// without a gate decision, because a settlement is not a review.
	decisionsBefore := countRows(t, a, `SELECT COUNT(*) FROM gate_decisions`)
	delivery := `{"handoff_md":"需求已确认，方案可以开工","issues":[{"stage":"方案","detail":"并发口径要一致"}]}`
	resp, payload = reportCard(t, a, card.TaskID, card.LeaseID, deliverMaterial(t, a, delivery))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement = %d (%s)", resp.StatusCode, payload)
	}
	delivered := decodeBody[v3TaskResponse](t, payload)
	if delivered.Status != enum.Done {
		t.Errorf("settlement card status = %s, want done (never in_review)", delivered.Status)
	}
	if decisions := countRows(t, a, `SELECT COUNT(*) FROM gate_decisions`); decisions != decisionsBefore {
		t.Errorf("gate_decisions = %d, want %d (a settlement writes no decision)", decisions, decisionsBefore)
	}

	stage := gateStages(t, a, projectID)[0]
	if stage.SettledAt == nil || *stage.SettledAt == "" {
		t.Errorf("settled_at = %v, want a timestamp", stage.SettledAt)
	}
	if stage.SettledBy == nil || *stage.SettledBy != "zhang" {
		t.Errorf("settled_by = %v, want zhang", stage.SettledBy)
	}
	if stage.HandoffMD != "需求已确认，方案可以开工" {
		t.Errorf("handoff_md = %q", stage.HandoffMD)
	}
	if len(stage.Issues) != 1 || !strings.Contains(string(stage.Issues[0]), "solution") {
		t.Errorf("issues = %s, want one entry normalised to the stage key solution", stage.Issues)
	}

	// §7.7: decide on a settlement card is refused by code.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "settle_no_review" {
		t.Fatalf("decide on a settlement = %d %s, want 409 settle_no_review", resp.StatusCode, payload)
	}

	// §7.5: the advance completes the stage and opens the next one with its card.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("advance = %d (%s)", resp.StatusCode, payload)
	}
	advanced := decodeBody[v3AdvanceResponse](t, payload)
	if advanced.Stage.Status != enum.StageDone {
		t.Errorf("completed stage = %s, want done", advanced.Stage.Status)
	}
	if advanced.NextStage == nil || advanced.NextStage.Status != enum.StageOpen || advanced.NextStage.Ordinal != 2 {
		t.Fatalf("next stage = %+v, want stage 2 open", advanced.NextStage)
	}
	if advanced.CreatedTaskID == "" {
		t.Fatal("advance created no orchestration card")
	}
	nextCards := stageCards(t, a, advanced.NextStage.StageID)
	if len(nextCards) != 1 || nextCards[0].TaskID != advanced.CreatedTaskID || nextCards[0].KindID != 5 {
		t.Fatalf("cards of the opened stage = %+v, want exactly the new orchestration card", nextCards)
	}

	// §6.7: the second advance of the same stage is a stage_not_open, not a new card.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "stage_not_open" {
		t.Fatalf("second advance = %d %s, want 409 stage_not_open", resp.StatusCode, payload)
	}
	if again := stageCards(t, a, advanced.NextStage.StageID); len(again) != 1 {
		t.Errorf("cards of the opened stage after the second advance = %d, want 1", len(again))
	}

	// §6.1: the stage filter answers only the requested stage cards.
	for _, listed := range stageCards(t, a, intake.StageID) {
		if listed.ProjectStageID == nil || *listed.ProjectStageID != intake.StageID {
			t.Errorf("stage filter leaked %s (%v)", listed.TaskID, listed.ProjectStageID)
		}
	}
	if got := len(stageCards(t, a, intake.StageID)); got != 3 {
		t.Errorf("cards of the completed stage = %d, want 3 (orchestration + requirement + settlement)", got)
	}
}

// ── §7.6 / §7.10: 回退与收尾 ─────────────────────────────────────────────

func TestGateRollbackAndCompletion(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "回退")
	stages := gateStages(t, a, projectID)

	// Stage 1 has no business work: settle + advance opens stage 2.
	if opened := settleAndAdvance(t, a, stages[0].StageID); opened.NextStage == nil {
		t.Fatal("advancing stage 1 opened no stage")
	}

	// Stage 2 gets one business card. It is finished before the stage can advance
	// and stays in the stage as the record a rollback must not touch.
	heartbeat(t, a, "w_biz", "requirement", "design", "breakdown", "dev")
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "design", "title": "方案",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create design = %d (%s)", resp.StatusCode, payload)
	}
	finished := finishBusinessCard(t, a, "w_biz", "design")
	if finished.Status != enum.Done {
		t.Fatalf("design card status = %s, want done", finished.Status)
	}

	// §7.8: only the platform cards are unfinished now, and they never block.
	if opened := settleAndAdvance(t, a, stages[1].StageID); opened.NextStage == nil {
		t.Fatal("advancing stage 2 opened no stage")
	}
	// The last stage has nothing but its orchestration card: settling it is allowed.
	last := settleAndAdvance(t, a, stages[2].StageID)
	if last.NextStage != nil {
		t.Errorf("last stage opened %+v, want next_stage null", last.NextStage)
	}

	// §7.10: the project is still open and has no open stage, so new work is a 409.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "dev", "title": "收尾后的新任务",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "no_open_stage" {
		t.Fatalf("create after the last stage = %d %s, want 409 no_open_stage", resp.StatusCode, payload)
	}

	// §7.6: rollback to stage 1 re-opens it and suspends both downstream stages.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/rollback", map[string]any{
		"target_stage_id": stages[0].StageID, "actor": "zhang", "reason": "并发口径不一致",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback = %d (%s)", resp.StatusCode, payload)
	}
	rolled := decodeBody[v3RollbackResponse](t, payload)
	if rolled.Stage.StageID != stages[0].StageID || rolled.Stage.Status != enum.StageOpen {
		t.Errorf("rollback target = %s/%s, want the first stage open", rolled.Stage.StageID, rolled.Stage.Status)
	}
	if len(rolled.Suspended) != 2 {
		t.Fatalf("suspended = %d (%+v), want stage 2 and 3", len(rolled.Suspended), rolled.Suspended)
	}
	after := gateStages(t, a, projectID)
	if after[0].Status != enum.StageOpen || after[1].Status != enum.StagePending || after[2].Status != enum.StagePending {
		t.Fatalf("stage statuses after the rollback = %s/%s/%s, want open/pending/pending",
			after[0].Status, after[1].Status, after[2].Status)
	}

	// The historical card of the suspended stage is unchanged: a rollback does not
	// rewrite what happened, it asks for a new arrangement.
	resp, payload = a.do(t, http.MethodGet, "/v1/tasks?id="+finished.TaskID, nil)
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.Done {
		t.Errorf("historical card status = %s, want done (untouched)", got)
	}

	// The target carries a second orchestration card, the rollback one, whose body
	// opens with the reason (§7.3 rollback template).
	rollbackCard := v3TaskResponse{}
	orchestrations := 0
	for _, card := range stageCards(t, a, stages[0].StageID) {
		if card.KindID != 5 {
			continue
		}
		orchestrations++
		if card.TaskID == rolled.CreatedTaskID {
			rollbackCard = card
		}
	}
	if orchestrations != 2 {
		t.Errorf("orchestration cards of the rollback target = %d, want 2 (initial + rollback)", orchestrations)
	}
	if rollbackCard.TaskID == "" {
		t.Fatalf("the rollback card %s is not in the target stage", rolled.CreatedTaskID)
	}
	if !strings.Contains(rollbackCard.DescriptionMD, "并发口径不一致") {
		t.Errorf("rollback card body misses the reason:\n%s", rollbackCard.DescriptionMD)
	}

	// §8.2: the suspended stage timeline records who pushed it back (from / from_key).
	notes := ""
	for _, entry := range after[1].Notes {
		notes += string(entry)
	}
	for _, want := range []string{"suspended", "\"from\"", "\"from_key\"", "intake"} {
		if !strings.Contains(notes, want) {
			t.Errorf("suspended stage notes miss %q: %s", want, notes)
		}
	}

	// §6.7: only a done stage can be rolled back.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/rollback", map[string]any{
		"target_stage_id": stages[1].StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "stage_not_done" {
		t.Fatalf("rollback to a pending stage = %d %s, want 409 stage_not_done", resp.StatusCode, payload)
	}
}

// ── §7.6 回退清结算 (AC-B1) ──────────────────────────────────────────────

// settleStageWithHandoff drives one settlement round of a stage over the API and
// returns the settlement card it created. Running it twice on one stage is the
// documented re-settle (§7.4): the delivered card is done, so the second dispatch
// creates a new card instead of reusing the revoked one.
func settleStageWithHandoff(t *testing.T, a *apiServer, stageID, handoff string) string {
	t.Helper()
	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": stageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("settle %s = %d (%s)", stageID, resp.StatusCode, payload)
	}
	settled := decodeBody[v3SettleResponse](t, payload)
	card := claimCard(t, a, "w_orch", "settle")
	if card.TaskID != settled.SettleTaskID {
		t.Fatalf("claimed %s, want the settlement card %s", card.TaskID, settled.SettleTaskID)
	}
	materialID := deliverMaterial(t, a, "{\"handoff_md\":\""+handoff+"\",\"issues\":[]}")
	resp, payload = reportCard(t, a, card.TaskID, card.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement of %s = %d (%s)", stageID, resp.StatusCode, payload)
	}
	return settled.SettleTaskID
}

// cardOf reads one card through the documented read endpoint.
func cardOf(t *testing.T, a *apiServer, taskID string) v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?id="+taskID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get card %s = %d (%s)", taskID, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// stageTimeline decodes the notes of one stage into key/value entries (§8.2).
func stageTimeline(t *testing.T, a *apiServer, projectID, stageID string) []map[string]any {
	t.Helper()
	for _, stage := range gateStages(t, a, projectID) {
		if stage.StageID != stageID {
			continue
		}
		out := make([]map[string]any, 0, len(stage.Notes))
		for _, raw := range stage.Notes {
			entry := map[string]any{}
			if err := json.Unmarshal(raw, &entry); err != nil {
				t.Fatalf("decode note %s of stage %s: %v", raw, stageID, err)
			}
			out = append(out, entry)
		}
		return out
	}
	t.Fatalf("stage %s is not in the listing of project %s", stageID, projectID)
	return nil
}

// lastNoteWithAction returns the last timeline entry with the given action.
func lastNoteWithAction(t *testing.T, timeline []map[string]any, action string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, entry := range timeline {
		if entry["action"] == action {
			found = entry
		}
	}
	if found == nil {
		t.Fatalf("timeline has no %q entry: %v", action, timeline)
	}
	return found
}

// assertStageMarksClearedAPI pins the values a revoked stage answers over the API:
// no settlement, no decision, no handoff and an empty issue list (AC-B1).
func assertStageMarksClearedAPI(t *testing.T, stage v3StageResponse) {
	t.Helper()
	if stage.SettledAt != nil {
		t.Errorf("stage %s settled_at = %q, want null", stage.Key, *stage.SettledAt)
	}
	if stage.SettledBy != nil {
		t.Errorf("stage %s settled_by = %q, want null", stage.Key, *stage.SettledBy)
	}
	if stage.DecidedBy != nil {
		t.Errorf("stage %s decided_by = %q, want null", stage.Key, *stage.DecidedBy)
	}
	if stage.DoneAt != nil {
		t.Errorf("stage %s done_at = %q, want null", stage.Key, *stage.DoneAt)
	}
	if stage.HandoffMD != "" {
		t.Errorf("stage %s handoff_md = %q, want empty", stage.Key, stage.HandoffMD)
	}
	if len(stage.Issues) != 0 {
		t.Errorf("stage %s issues = %s, want []", stage.Key, stage.Issues)
	}
}

// TestGateRollbackForcesANewSettlement pins AC-B1-1 / AC-B1-2 / AC-B1-3 over the
// API: after a rollback the target is "never settled" again, so a plain advance is a
// settle_required that creates no card; the advance after a new settlement carries
// the new handoff, and both the downstream orchestration card and the advance note
// point at the new round. The revoked round stays readable as history — the rollback
// rewrites no card status.
func TestGateRollbackForcesANewSettlement(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "回退重结算")
	stages := gateStages(t, a, projectID)
	intake, solution := stages[0], stages[1]

	// Round 1: settle stage 1 with the first handoff, then advance. Stage 2 opens
	// with the orchestration card built from that handoff.
	firstSettle := settleStageWithHandoff(t, a, intake.StageID, "旧交接：立项初版")
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("advance %s = %d (%s)", intake.StageID, resp.StatusCode, payload)
	}
	firstAdvance := decodeBody[v3AdvanceResponse](t, payload)
	if firstAdvance.NextStage == nil || firstAdvance.CreatedTaskID == "" {
		t.Fatalf("advancing stage 1 = %+v, want stage 2 open with its card", firstAdvance)
	}
	firstOrchestration := firstAdvance.CreatedTaskID
	if body := cardOf(t, a, firstOrchestration).DescriptionMD; !strings.Contains(body, "旧交接：立项初版") {
		t.Fatalf("orchestration card of round 1 does not quote the first handoff:\n%s", body)
	}

	// §7.6: roll back to stage 1. Its settlement is revoked, which the response says
	// by clearing every mark; stage 2 goes back to pending.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/rollback", map[string]any{
		"target_stage_id": intake.StageID, "actor": "zhang", "reason": "并发口径不一致",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rollback = %d (%s)", resp.StatusCode, payload)
	}
	rolled := decodeBody[v3RollbackResponse](t, payload)
	if rolled.Stage.Status != enum.StageOpen {
		t.Fatalf("rollback target status = %s, want open", rolled.Stage.Status)
	}
	assertStageMarksClearedAPI(t, rolled.Stage)
	if len(rolled.Suspended) != 1 || rolled.Suspended[0].StageID != solution.StageID {
		t.Fatalf("suspended = %+v, want stage 2 alone", rolled.Suspended)
	}
	if rolled.Suspended[0].Status != enum.StagePending {
		t.Errorf("suspended stage status = %s, want pending", rolled.Suspended[0].Status)
	}

	// The gate reads the marks: a plain advance is refused and creates no card.
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict || errorCode(t, payload) != "settle_required" {
		t.Fatalf("advance after the rollback = %d %s, want 409 settle_required", resp.StatusCode, payload)
	}
	cardIDs := func() []string {
		ids := make([]string, 0, 4)
		for _, card := range stageCards(t, a, solution.StageID) {
			ids = append(ids, card.TaskID)
		}
		return ids
	}
	afterRefusal := cardIDs()
	if len(afterRefusal) != 1 || afterRefusal[0] != firstOrchestration {
		t.Fatalf("cards of stage 2 after the refused advance = %v, want only %s", afterRefusal, firstOrchestration)
	}

	// Round 2: settle again — a new card, not the revoked one — and advance.
	secondSettle := settleStageWithHandoff(t, a, intake.StageID, "新交接：口径已统一")
	if secondSettle == firstSettle {
		t.Fatalf("re-settle reused the revoked settlement card %s", firstSettle)
	}
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("advance after the re-settlement = %d (%s)", resp.StatusCode, payload)
	}
	secondAdvance := decodeBody[v3AdvanceResponse](t, payload)
	secondOrchestration := secondAdvance.CreatedTaskID
	if secondOrchestration == "" || secondOrchestration == firstOrchestration {
		t.Fatalf("orchestration card of round 2 = %q, want a new card", secondOrchestration)
	}

	body := cardOf(t, a, secondOrchestration).DescriptionMD
	if !strings.Contains(body, "新交接：口径已统一") {
		t.Errorf("orchestration card of round 2 does not quote the new handoff:\n%s", body)
	}
	if strings.Contains(body, "旧交接：立项初版") {
		t.Errorf("orchestration card of round 2 still quotes the rolled-back handoff:\n%s", body)
	}

	// The timeline points at the new round: the rollback note names the revoked
	// settlement card, the last advance note the new one and the card it opened.
	timeline := stageTimeline(t, a, projectID, intake.StageID)
	if got, _ := lastNoteWithAction(t, timeline, "rollback")["settle"].(string); got != firstSettle {
		t.Errorf("rollback note settle = %q, want the revoked settlement card %s", got, firstSettle)
	}
	lastAdvance := lastNoteWithAction(t, timeline, "advance")
	if got, _ := lastAdvance["settle"].(string); got != secondSettle {
		t.Errorf("advance note settle = %q, want the new settlement card %s", got, secondSettle)
	}
	if got, _ := lastAdvance["task"].(string); got != secondOrchestration {
		t.Errorf("advance note task = %q, want the new orchestration card %s", got, secondOrchestration)
	}

	// A rollback rewrites no card: the revoked settlement card is still done and the
	// round 1 orchestration card still carries what it was created with.
	if got := cardOf(t, a, firstSettle).Status; got != enum.Done {
		t.Errorf("revoked settlement card status = %s, want done", got)
	}
	firstCard := cardOf(t, a, firstOrchestration)
	if firstCard.Status != enum.Ready {
		t.Errorf("round 1 orchestration card status = %s, want ready (untouched)", firstCard.Status)
	}
	if !strings.Contains(firstCard.DescriptionMD, "旧交接：立项初版") {
		t.Errorf("round 1 orchestration card body was rewritten:\n%s", firstCard.DescriptionMD)
	}
}

// ── 关项守卫：已关闭项目不推进 / 不回退，也不造卡 (AC-B3) ────────────────

// closeProject closes a project over HTTP and requires the 204 of a clean close.
func closeProject(t *testing.T, a *apiServer, projectID string) {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/projects/close?id="+projectID, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("close project %s = %d (%s)", projectID, resp.StatusCode, payload)
	}
}

// TestGateClosedProjectRefusesAdvance is the HTTP half of AC-B3-1 / AC-B3-2: a
// closed project answers 409 conflict on advance and no card appears. The stage is
// settled first, so the closed project is the only reason for the refusal.
func TestGateClosedProjectRefusesAdvance(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "关项推进")
	intake := gateStages(t, a, projectID)[0]

	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("settle %s = %d (%s)", intake.StageID, resp.StatusCode, payload)
	}
	settleCard := claimCard(t, a, "w_orch", "settle")
	resp, payload = reportCard(t, a, settleCard.TaskID, settleCard.LeaseID,
		deliverMaterial(t, a, `{"handoff_md":"本阶段交接","issues":[]}`))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement = %d (%s)", resp.StatusCode, payload)
	}
	closeProject(t, a, projectID)

	cardsBefore := countRows(t, a, `SELECT COUNT(*) FROM tasks`)
	resp, payload = a.do(t, http.MethodPost, "/v1/stages/advance", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("advance of a closed project = %d (%s), want 409", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "conflict" {
		t.Errorf("advance of a closed project code = %q, want conflict", code)
	}
	if got := countRows(t, a, `SELECT COUNT(*) FROM tasks`); got != cardsBefore {
		t.Errorf("cards after the refused advance = %d, want %d (nothing created)", got, cardsBefore)
	}
	stages := gateStages(t, a, projectID)
	if stages[0].Status != enum.StageOpen || stages[1].Status != enum.StagePending {
		t.Errorf("stage statuses after the refusal = %s/%s, want open/pending",
			stages[0].Status, stages[1].Status)
	}
}

// TestGateClosedProjectRefusesRollback is the HTTP half of AC-B3-1 / AC-B3-3: a
// closed project answers 409 conflict on rollback and no card appears. Stage 1 is
// done first, so the target is valid on its own terms.
func TestGateClosedProjectRefusesRollback(t *testing.T) {
	a := newGateServer(t)
	projectID := createProject(t, a, "APP", "关项回退")
	stages := gateStages(t, a, projectID)
	if opened := settleAndAdvance(t, a, stages[0].StageID); opened.NextStage == nil {
		t.Fatal("advancing stage 1 opened no stage")
	}
	closeProject(t, a, projectID)

	cardsBefore := countRows(t, a, `SELECT COUNT(*) FROM tasks`)
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/rollback", map[string]any{
		"target_stage_id": stages[0].StageID, "actor": "zhang", "reason": "并发口径不一致",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("rollback of a closed project = %d (%s), want 409", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "conflict" {
		t.Errorf("rollback of a closed project code = %q, want conflict", code)
	}
	if got := countRows(t, a, `SELECT COUNT(*) FROM tasks`); got != cardsBefore {
		t.Errorf("cards after the refused rollback = %d, want %d (nothing created)", got, cardsBefore)
	}
	after := gateStages(t, a, projectID)
	if after[0].Status != enum.StageDone || after[1].Status != enum.StageOpen {
		t.Errorf("stage statuses after the refusal = %s/%s, want done/open",
			after[0].Status, after[1].Status)
	}
}
