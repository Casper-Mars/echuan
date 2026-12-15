package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// The automatic settlement dispatch over HTTP (issue #250 §4.1 / §4.6). Everything
// here runs on the default configuration — stage_auto_settle on — and through the
// real router, so the panel (the stage read model) and the timeline are what a
// client would actually see. The manual gate suite runs with the switch off
// (newGateServer), which is what keeps its answers unchanged.

// settleNotesOf collects the "settle" entries of one stage timeline.
func settleNotesOf(t *testing.T, a *apiServer, projectID, stageID string) []map[string]any {
	t.Helper()
	out := make([]map[string]any, 0, 2)
	for _, entry := range stageTimeline(t, a, projectID, stageID) {
		if entry["action"] == "settle" {
			out = append(out, entry)
		}
	}
	return out
}

// countUnsettledSettleCards is the panel "结算中" in query form: the settlement
// cards of one stage that are not done. The two ids come from the enum package,
// never from a literal: a literal would keep matching after the enum moves and
// turn the assertion into "always zero".
func countUnsettledSettleCards(t *testing.T, a *apiServer, stageID string) int {
	t.Helper()
	return countRows(t, a, `
		SELECT COUNT(*) FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
		 WHERE ps.stage_id = ? AND t.kind = ? AND t.status <> ?`,
		stageID, int(enum.Settle), int(enum.Done))
}

// addBusinessCard creates one business card in the open stage and returns it.
func addBusinessCard(t *testing.T, a *apiServer, projectID, kind, title string) v3TaskResponse {
	t.Helper()
	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": kind, "title": title,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create %s card = %d (%s)", kind, resp.StatusCode, payload)
	}
	return decodeBody[v3TaskResponse](t, payload)
}

// deliverSettlement claims the running settlement card, delivers a valid JSON
// result and returns the card id it delivered.
func deliverSettlement(t *testing.T, a *apiServer, handoff string) string {
	t.Helper()
	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	card := claimCard(t, a, "w_orch", "settle")
	body := `{"handoff_md":"` + handoff + `","issues":[]}`
	materialID := deliverMaterial(t, a, body)
	resp, payload := reportCard(t, a, card.TaskID, card.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement %s = %d (%s)", card.TaskID, resp.StatusCode, payload)
	}
	return card.TaskID
}

// TestAutoSettleDispatchesOnTheLastCard walks AC1 → AC2 → AC3 → AC6 in one
// project: the first approval dispatches nothing, the last one dispatches exactly
// one card with source=auto, the button reuses it, and a stage that has already
// been settled is not settled again by an approval.
func TestAutoSettleDispatchesOnTheLastCard(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "自动结算")
	intake := gateStages(t, a, projectID)[0]

	// Two business cards in the open stage (the harness stage accepts both).
	addBusinessCard(t, a, projectID, "requirement", "需求")
	addBusinessCard(t, a, projectID, "dev", "开发")
	heartbeat(t, a, "w_biz", "requirement", "dev")

	// AC1: one of two cards approved — the stage is not finished, so nothing is
	// dispatched and the timeline records no dispatch.
	finishBusinessCard(t, a, "w_biz", "requirement")
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Fatalf("settlement cards after the first approval = %d, want 0", got)
	}
	if notes := settleNotesOf(t, a, projectID, intake.StageID); len(notes) != 0 {
		t.Fatalf("settle notes after the first approval = %v, want none", notes)
	}

	// AC2: the last card — exactly one settlement card, one automatic note.
	finishBusinessCard(t, a, "w_biz", "dev")
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 1 {
		t.Fatalf("settlement cards after the last approval = %d, want 1", got)
	}
	stage := gateStages(t, a, projectID)[0]
	if stage.SettlingTaskID == nil {
		t.Fatal("settling_task_id = null, want the running settlement (panel shows 结算中)")
	}
	notes := settleNotesOf(t, a, projectID, intake.StageID)
	if len(notes) != 1 {
		t.Fatalf("settle notes after the last approval = %v, want exactly 1", notes)
	}
	if notes[0]["source"] != "auto" {
		t.Errorf("settle note source = %v, want auto", notes[0]["source"])
	}
	if notes[0]["settle"] != *stage.SettlingTaskID || notes[0]["by"] != "platform" {
		t.Errorf("settle note = %v, want it to name %s and the platform actor",
			notes[0], *stage.SettlingTaskID)
	}
	dispatched := *stage.SettlingTaskID

	// AC3: the button answers with the same card and creates nothing.
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manual settle while running = %d (%s), want 200 reused", resp.StatusCode, payload)
	}
	reused := decodeBody[v3SettleResponse](t, payload)
	if !reused.Reused || reused.SettleTaskID != dispatched {
		t.Fatalf("manual settle = %+v, want %s reused", reused, dispatched)
	}
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 1 {
		t.Fatalf("settlement cards after the manual click = %d, want 1", got)
	}
	if notes := settleNotesOf(t, a, projectID, intake.StageID); len(notes) != 1 {
		t.Fatalf("settle notes after the manual click = %v, want still 1", notes)
	}

	// AC6: the stage is settled and not advanced yet; a new card approved there
	// must not trigger a second settlement. The button still can (重派结算).
	deliverSettlement(t, a, "本阶段交接")
	addBusinessCard(t, a, projectID, "requirement", "结算后的新需求")
	finishBusinessCard(t, a, "w_biz", "requirement")
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Fatalf("settlement cards after a settled stage got a new card = %d, want 0", got)
	}
	if notes := settleNotesOf(t, a, projectID, intake.StageID); len(notes) != 1 {
		t.Fatalf("settle notes after the post-settlement approval = %v, want still 1", notes)
	}

	resp, payload = a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manual re-settle of a settled stage = %d (%s), want 201", resp.StatusCode, payload)
	}
	again := decodeBody[v3SettleResponse](t, payload)
	if again.Reused || again.SettleTaskID == dispatched {
		t.Fatalf("manual re-settle = %+v, want a fresh card", again)
	}
	notes = settleNotesOf(t, a, projectID, intake.StageID)
	if len(notes) != 2 || notes[1]["source"] != "manual" {
		t.Fatalf("settle notes after the re-settle = %v, want a second entry with source=manual", notes)
	}
}

// TestAutoSettleBatchProducesOneCard is AC7 (§4.6): several approvals in a row —
// the last one included — produce exactly one settlement card. The write pool has
// one connection, so the batch is a queue of transactions and every transaction
// after the first sees the card.
func TestAutoSettleBatchProducesOneCard(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "批量验收")
	intake := gateStages(t, a, projectID)[0]

	for i := 0; i < 3; i++ {
		addBusinessCard(t, a, projectID, "requirement", "需求")
	}
	heartbeat(t, a, "w_biz", "requirement")
	for i := 0; i < 3; i++ {
		finishBusinessCard(t, a, "w_biz", "requirement")
	}
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 1 {
		t.Fatalf("settlement cards after the batch = %d, want 1", got)
	}
	notes := settleNotesOf(t, a, projectID, intake.StageID)
	if len(notes) != 1 || notes[0]["source"] != "auto" {
		t.Fatalf("settle notes after the batch = %v, want one automatic entry", notes)
	}
}

// TestAutoSettleSkipsAStageWithOnlyPlatformCards is AC5 (§2.1 decision 2): a
// stage whose only card is the orchestration card is never settled, not even when
// that card is closed. The orchestration card is reviewed by default, so closing
// it is an approval — the same door the derivative hangs on.
func TestAutoSettleSkipsAStageWithOnlyPlatformCards(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "只有编排卡")
	intake := gateStages(t, a, projectID)[0]

	cards := stageCards(t, a, intake.StageID)
	if len(cards) != 1 || cards[0].Kind != "orchestrate" {
		t.Fatalf("open stage cards = %+v, want the orchestration card alone", cards)
	}
	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	orch := claimCard(t, a, "w_orch", "orchestrate")
	materialID := deliverMaterial(t, a, "# 编排交付")
	resp, payload := reportCard(t, a, orch.TaskID, orch.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("report the orchestration card = %d (%s)", resp.StatusCode, payload)
	}
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": orch.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve the orchestration card = %d (%s)", resp.StatusCode, payload)
	}

	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Fatalf("settlement cards of an orchestration-only stage = %d, want 0", got)
	}
	if notes := settleNotesOf(t, a, projectID, intake.StageID); len(notes) != 0 {
		t.Fatalf("settle notes of an orchestration-only stage = %v, want none", notes)
	}
}

// TestAutoSettleSwitchOffOverHTTP is AC4 over the wire: with the switch off the
// last approval dispatches nothing and POST /v1/stages/settle still creates the
// card (201, not a reuse).
func TestAutoSettleSwitchOffOverHTTP(t *testing.T) {
	cfg := harnessConfig(t)
	cfg.StageAutoSettle = false
	a := newAPIServerWithConfig(t, cfg)
	projectID := createProject(t, a, "APP", "开关关闭")
	intake := gateStages(t, a, projectID)[0]

	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")

	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Fatalf("settlement cards with the switch off = %d, want 0", got)
	}
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manual settle with the switch off = %d (%s), want 201", resp.StatusCode, payload)
	}
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 1 {
		t.Fatalf("settlement cards after the manual dispatch = %d, want 1", got)
	}
}

// TestAutoSettleRestartDispatchesNothing is AC8 over the wire: a stage that already
// meets every condition while the switch is off is not dispatched by turning the
// switch on and rebuilding the service. The rebuild is a second router over the
// same database — the platform has no startup scan to run.
func TestAutoSettleRestartDispatchesNothing(t *testing.T) {
	off := harnessConfig(t)
	off.StageAutoSettle = false
	a := newAPIServerWithConfig(t, off)
	projectID := createProject(t, a, "APP", "重启不补派")
	intake := gateStages(t, a, projectID)[0]

	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Fatalf("settlement cards with the switch off = %d, want 0", got)
	}

	// "Restart": the same database, the switch back on.
	restarted := newAPIServerOnStore(t, a.store, harnessConfig(t))
	stage := gateStages(t, restarted, projectID)[0]
	if stage.SettlingTaskID != nil || stage.SettledAt != nil {
		t.Fatalf("stage after the restart = settling %v / settled %v, want neither",
			stage.SettlingTaskID, stage.SettledAt)
	}
	if got := countUnsettledSettleCards(t, restarted, intake.StageID); got != 0 {
		t.Fatalf("settlement cards after the restart = %d, want 0 (no backfill)", got)
	}

	// The trigger is alive on the restarted process: the next terminal state
	// dispatches.
	addBusinessCard(t, restarted, projectID, "dev", "重启后的开发")
	heartbeat(t, restarted, "w_biz2", "dev")
	finishBusinessCard(t, restarted, "w_biz2", "dev")
	if got := countUnsettledSettleCards(t, restarted, intake.StageID); got != 1 {
		t.Fatalf("settlement cards after the next approval = %d, want 1", got)
	}
}

// TestAutoSettleFailureAnswerIsItsOwnCode is AC9 over the wire: a broken
// derivation answers 500 auto_settle_failed — not a generic 500 and not the
// approval's own conflict — keeps the card in in_review, and the same request
// succeeds once the switch is off.
func TestAutoSettleFailureAnswerIsItsOwnCode(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "派生失败")
	intake := gateStages(t, a, projectID)[0]

	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	card := claimCard(t, a, "w_biz", "requirement")
	materialID := deliverMaterial(t, a, "# 交付")
	if resp, payload := reportCard(t, a, card.TaskID, card.LeaseID, materialID); resp.StatusCode != http.StatusOK {
		t.Fatalf("report = %d (%s)", resp.StatusCode, payload)
	}
	// Break the derivation: the stage timeline cannot be decoded, so appending the
	// settle note fails. The request itself is valid, which is the situation the
	// operator has to be able to recognise.
	if _, err := a.store.Write().ExecContext(context.Background(),
		`UPDATE project_stages SET notes_json = ? WHERE stage_id = ?`, "{not json", intake.StageID); err != nil {
		t.Fatalf("break the timeline: %v", err)
	}

	resp, payload := a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("approve with a broken derivative = %d (%s), want 500", resp.StatusCode, payload)
	}
	if code := errorCode(t, payload); code != "auto_settle_failed" {
		t.Fatalf("code = %q, want auto_settle_failed", code)
	}
	if !strings.Contains(string(payload), "automatic settlement dispatch failed") {
		t.Errorf("body does not name the failed dispatch: %s", payload)
	}
	if got := cardOf(t, a, card.TaskID).Status; got != enum.InReview {
		t.Errorf("card status after the failed approval = %s, want in_review", got)
	}
	if got := countUnsettledSettleCards(t, a, intake.StageID); got != 0 {
		t.Errorf("settlement cards after the failed approval = %d, want 0", got)
	}

	// The circuit breaker: the same request on a process with the switch off.
	off := harnessConfig(t)
	off.StageAutoSettle = false
	recovered := newAPIServerOnStore(t, a.store, off)
	resp, payload = recovered.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": materialID, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve with the switch off = %d (%s), want 200", resp.StatusCode, payload)
	}
	if got := cardOf(t, recovered, card.TaskID).Status; got != enum.Done {
		t.Errorf("card status after the recovery = %s, want done", got)
	}
}

// TestAutoSettleMetricsSQL pins the two queries the operations runbook documents
// (issue #250 §3.4): they run on this build and count a stage once per source.
// The precondition of the whole indicator is that this SQLite build answers
// json_each / json_extract, which is what this test proves.
func TestAutoSettleMetricsSQL(t *testing.T) {
	a := newAPIServer(t)
	projectID := createProject(t, a, "APP", "指标口径")
	intake := gateStages(t, a, projectID)[0]

	// One automatic dispatch: the last of two cards.
	addBusinessCard(t, a, projectID, "requirement", "需求")
	addBusinessCard(t, a, projectID, "dev", "开发")
	heartbeat(t, a, "w_biz", "requirement", "dev")
	finishBusinessCard(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "dev")

	since := "2000-01-01T00:00:00.000Z"
	numerator := `
		SELECT COUNT(DISTINCT ps.id) AS auto_stages
		  FROM project_stages ps, json_each(ps.notes_json) n
		 WHERE json_extract(n.value, '$.action') = 'settle'
		   AND json_extract(n.value, '$.source') = 'auto'
		   AND json_extract(n.value, '$.at') >= ?`
	denominator := `
		SELECT COUNT(DISTINCT ps.id) AS all_stages
		  FROM project_stages ps, json_each(ps.notes_json) n
		 WHERE json_extract(n.value, '$.action') = 'settle'
		   AND json_extract(n.value, '$.at') >= ?`
	if got := countRows(t, a, numerator, since); got != 1 {
		t.Fatalf("auto_stages = %d, want 1 (one automatic dispatch)", got)
	}
	if got := countRows(t, a, denominator, since); got != 1 {
		t.Fatalf("all_stages = %d, want 1", got)
	}

	// A manual re-settle after the delivery adds a second note with source=manual:
	// the stage stays one row in both queries — the numerator still counts it once.
	deliverSettlement(t, a, "本阶段交接")
	resp, payload := a.do(t, http.MethodPost, "/v1/stages/settle", map[string]any{
		"stage_id": intake.StageID, "actor": "zhang",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("manual re-settle = %d (%s)", resp.StatusCode, payload)
	}
	if got := countRows(t, a, numerator, since); got != 1 {
		t.Fatalf("auto_stages after the manual re-settle = %d, want 1 (the stage counts once)", got)
	}
	if got := countRows(t, a, denominator, since); got != 1 {
		t.Fatalf("all_stages after the manual re-settle = %d, want 1", got)
	}

	// The window is honoured: nothing happened before it.
	if got := countRows(t, a, denominator, "2200-01-01T00:00:00.000Z"); got != 0 {
		t.Fatalf("all_stages in a future window = %d, want 0", got)
	}

	// The timeline the queries read is the one the API serves (§8.2).
	var served int
	for _, raw := range gateStages(t, a, projectID)[0].Notes {
		entry := map[string]any{}
		if err := json.Unmarshal(raw, &entry); err != nil {
			t.Fatalf("decode note: %v", err)
		}
		if entry["action"] == "settle" && entry["source"] == "auto" {
			served++
		}
	}
	if served != 1 {
		t.Errorf("timeline automatic settle entries = %d, want 1", served)
	}
}
