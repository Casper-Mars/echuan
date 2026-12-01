package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// The review switch on the wire (tech design flow-stage-refactor-195 §5.3 / §5.4):
//
//   - every task DTO carries the derived review_required, on the list *and* the
//     detail path, and it follows the configuration (business kinds reviewed,
//     orchestrate whatever flow.kinds[] says);
//   - a decide on a no-review kind is refused with its own 409 code, for both
//     approve and reject, instead of the generic not-in-review conflict;
//   - a settlement card keeps settle_no_review, so the new code never swallows it.

// allKindsFlowYAML puts the four business kinds in one stage so a single project
// can hold one card of each, and leaves the platform types undeclared — that is
// the "orchestrate is reviewed" configuration (the shipped default).
const allKindsFlowYAML = `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement, design, breakdown, dev], closing: true }
`

// orchestrateSkipReviewYAML is the shipped configuration's switch: the
// orchestration card is delivered straight to done.
const orchestrateSkipReviewYAML = `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
    - { id: 5, name: orchestrate, label: 编排, material: report, skipReview: true }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement, design, breakdown, dev], closing: true }
`

// createTaskRow creates one business card and returns its DTO.
func createTaskRow(t *testing.T, a *apiServer, projectID, kind, title string) v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": kind, "title": title,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task %s = %d (%s)", kind, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// listTaskRows lists a project's cards through the documented filter.
func listTaskRows(t *testing.T, a *apiServer, projectID string) []v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?project_id="+projectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list tasks = %d (%s)", resp.StatusCode, payload)
	}
	return decodeBody[v3TaskListResponse](t, payload).Items
}

// getTaskRow reads one card through the detail path.
func getTaskRow(t *testing.T, a *apiServer, taskID string) v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?id="+taskID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task %s = %d (%s)", taskID, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// TestTaskDTOReviewRequiredFollowsTheFlow pins the derivation on both read paths:
// review_required is true for the four business kinds, true for an undeclared
// orchestrate (the platform default is "reviewed") and false once the flow
// declares skipReview: true.
func TestTaskDTOReviewRequiredFollowsTheFlow(t *testing.T) {
	a, _ := newAPIServerWithFlow(t, allKindsFlowYAML)
	projectID := createProject(t, a, "APP", "审查")
	for _, kind := range []string{"requirement", "design", "breakdown", "dev"} {
		createTaskRow(t, a, projectID, kind, kind)
	}

	rows := listTaskRows(t, a, projectID)
	if len(rows) != 5 {
		t.Fatalf("cards = %d (%+v), want 4 business + 1 orchestration", len(rows), rows)
	}
	for _, row := range rows {
		want := true
		if row.Kind == "orchestrate" {
			// Undeclared platform type: platformSkipReviewDefaults says reviewed.
			want = true
		}
		if row.ReviewRequired != want {
			t.Errorf("list: %s review_required = %v, want %v", row.Kind, row.ReviewRequired, want)
		}
		detail := getTaskRow(t, a, row.TaskID)
		if detail.ReviewRequired != row.ReviewRequired {
			t.Errorf("detail: %s review_required = %v, list said %v (one derivation, two paths)",
				row.Kind, detail.ReviewRequired, row.ReviewRequired)
		}
	}

	// The same flow with the switch on: the orchestration card stops requiring a
	// review, the business kinds do not move.
	b, _ := newAPIServerWithFlow(t, orchestrateSkipReviewYAML)
	projectID = createProject(t, b, "APP", "免审")
	byKind := map[string]v3TaskResponse{}
	for _, row := range listTaskRows(t, b, projectID) {
		byKind[row.Kind] = row
	}
	orch, ok := byKind["orchestrate"]
	if !ok {
		t.Fatalf("no orchestration card in %+v", byKind)
	}
	if orch.ReviewRequired {
		t.Errorf("orchestrate review_required = true, want false (skipReview: true)")
	}
	if got := getTaskRow(t, b, orch.TaskID).ReviewRequired; got {
		t.Errorf("orchestrate detail review_required = true, want false")
	}
	dev := createTaskRow(t, b, projectID, "dev", "开发")
	if !dev.ReviewRequired {
		t.Errorf("dev review_required = false, want true (business kinds are reviewed)")
	}
}

// TestDecideOnNoReviewKindIsRefused is AC-7: both verdicts on a card whose type
// is delivered straight to done answer 409 review_not_required, never a 2xx and
// never the generic transition conflict.
func TestDecideOnNoReviewKindIsRefused(t *testing.T) {
	a, _ := newAPIServerWithFlow(t, orchestrateSkipReviewYAML)
	projectID := createProject(t, a, "APP", "免审拒绝码")

	heartbeat(t, a, "w_orch", "orchestrate")
	card := claimCard(t, a, "w_orch", "orchestrate")
	resp, payload := reportCard(t, a, card.TaskID, card.LeaseID, deliverMaterial(t, a, "# 阶段编排\n\n安排了三张卡"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver orchestration card = %d (%s)", resp.StatusCode, payload)
	}
	delivered := decodeBody[v3TaskResponse](t, payload)
	if delivered.Status != enum.Done || delivered.ReviewRequired {
		t.Fatalf("delivered card = status %s review_required %v, want done/false",
			delivered.Status, delivered.ReviewRequired)
	}

	// The list path agrees with the detail path: one card, delivered and un-reviewed.
	if rows := listTaskRows(t, a, projectID); len(rows) != 1 || rows[0].ReviewRequired {
		t.Fatalf("list rows = %+v, want one orchestration card with review_required=false", rows)
	}

	for _, decision := range []string{"approve", "reject"} {
		body := map[string]any{
			"task_id": card.TaskID, "decision": decision, "decided_by": "zhang",
		}
		if decision == "reject" {
			body["reason"] = "这份编排不行，重排"
		}
		resp, payload := a.do(t, http.MethodPost, "/v1/tasks/decide", body)
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("decide %s on a no-review card = %d (%s), want 409", decision, resp.StatusCode, payload)
		}
		code := errorCode(t, payload)
		if code != "review_not_required" {
			t.Errorf("decide %s code = %q, want review_not_required", decision, code)
		}
		message := decodeBody[ErrorBody](t, payload).Message
		for _, want := range []string{"不需要审核", "交付即完结"} {
			if !strings.Contains(message, want) {
				t.Errorf("decide %s message misses %q: %q", decision, want, message)
			}
		}
	}

	after := getTaskRow(t, a, card.TaskID)
	if after.Status != enum.Done {
		t.Errorf("status after the refused decides = %s, want done (nothing moved)", after.Status)
	}
	if decisions := countRows(t, a, `SELECT COUNT(*) FROM gate_decisions`); decisions != 0 {
		t.Errorf("gate_decisions = %d, want 0 (a refused decide records nothing)", decisions)
	}
}

// TestDecideOnSettlementKeepsItsCode is the regression half of §5.4: settle is a
// no-review type too, but it answers its own code — the frontend binds
// settle_no_review to the "re-settle on the stage panel" copy.
func TestDecideOnSettlementKeepsItsCode(t *testing.T) {
	a, _ := newAPIServerWithFlow(t, orchestrateSkipReviewYAML)
	projectID := createProject(t, a, "APP", "结算回归")
	stage := gateStages(t, a, projectID)[0]

	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": stage.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("dispatch settlement = %d (%s)", resp.StatusCode, payload)
	}
	settleCard := claimCard(t, a, "w_orch", "settle")
	if resp, payload := reportCard(t, a, settleCard.TaskID, settleCard.LeaseID,
		deliverMaterial(t, a, `{"handoff_md":"本阶段收口"}`)); resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement = %d (%s)", resp.StatusCode, payload)
	}

	for _, decision := range []string{"approve", "reject"} {
		body := map[string]any{
			"task_id": settleCard.TaskID, "decision": decision, "decided_by": "zhang",
		}
		if decision == "reject" {
			body["reason"] = "结果不对"
		}
		resp, payload := a.do(t, http.MethodPost, "/v1/tasks/decide", body)
		if resp.StatusCode != http.StatusConflict {
			t.Fatalf("decide %s on a settlement = %d (%s), want 409", decision, resp.StatusCode, payload)
		}
		if code := errorCode(t, payload); code != "settle_no_review" {
			t.Errorf("decide %s on a settlement code = %q, want settle_no_review", decision, code)
		}
	}
}
