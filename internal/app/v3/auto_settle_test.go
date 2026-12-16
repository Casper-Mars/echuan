package v3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The automatic settlement dispatch at the use-case layer (issue #250 §3.1):
// the switch is the cheap short-circuit, a restart dispatches nothing, and a
// broken derivative is reported as its own failure without losing the card.
// The judgement of the six conditions lives in the store and is exercised end to
// end over HTTP in internal/api/v3_auto_settle_api_test.go.

// approveCard drives one card claim → report → approve and returns the error of
// the approval, so a test can assert both the happy path and a failing one.
func approveCard(t *testing.T, svc *Service, st *storedb.Store, workerID, taskID string, kind enum.TaskKind) error {
	t.Helper()
	ctx := context.Background()
	seedWorker(t, st, workerID)
	claimed, err := svc.Claim(ctx, workerID, kind)
	if err != nil {
		t.Fatalf("claim %s by %s: %v", kind, workerID, err)
	}
	if claimed.TaskID != taskID {
		t.Fatalf("claimed %s, want %s", claimed.TaskID, taskID)
	}
	if claimed.LeaseID == nil {
		t.Fatalf("card %s has no lease", taskID)
	}
	materialID := createMaterial(t, svc, "m_"+taskID)
	if _, err := svc.Report(ctx, taskID, *claimed.LeaseID, materialID, ""); err != nil {
		t.Fatalf("report %s: %v", taskID, err)
	}
	_, err = svc.Decide(ctx, DecideRequest{
		TaskID: taskID, Decision: enum.Approve, MaterialID: materialID, DecidedBy: "zhang",
	})
	return err
}

// countStageSettleCards counts the settlement cards of one stage that are not
// done: the observable form of "结算中" (a card waiting for or holding the
// orchestration agent).
func countStageSettleCards(t *testing.T, st *storedb.Store, stageID string) int {
	t.Helper()
	var n int
	if err := st.Read().QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM tasks t JOIN project_stages ps ON ps.id = t.project_stage_id
		 WHERE ps.stage_id = ? AND t.kind = ? AND t.status <> ?`,
		stageID, int(enum.Settle), int(enum.Done)).Scan(&n); err != nil {
		t.Fatalf("count settlement cards of stage %s: %v", stageID, err)
	}
	return n
}

// settleNotes decodes the "settle" entries of one stage timeline.
func settleNotes(t *testing.T, stage storev3.ProjectStage) []map[string]any {
	t.Helper()
	var raw []map[string]any
	if err := json.Unmarshal([]byte(stage.NotesJSON), &raw); err != nil {
		t.Fatalf("decode notes: %v", err)
	}
	out := make([]map[string]any, 0, 2)
	for _, note := range raw {
		if note["action"] == "settle" {
			out = append(out, note)
		}
	}
	return out
}

// loadStage reads one stage row back.
func loadStage(t *testing.T, st *storedb.Store, stageID string) storev3.ProjectStage {
	t.Helper()
	stage, err := storev3.GetProjectStage(context.Background(), st.Read(), stageID)
	if err != nil {
		t.Fatalf("get stage %s: %v", stageID, err)
	}
	return stage
}

// TestAutoSettleSwitchOffKeepsTheManualButton is AC4 (§3.2 of the plan): with
// stage_auto_settle off the last approval dispatches nothing and the button still
// creates the card, exactly as before the feature existed.
func TestAutoSettleSwitchOffKeepsTheManualButton(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(testFlow(t)).WithStageAutoSettle(false)
	projectID := seedProject(t, st, "APP")
	stageID := "ps_APP_intake"

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	if err := approveCard(t, svc, st, "w1", "t_req", enum.Requirement); err != nil {
		t.Fatalf("approve the last card with the switch off: %v", err)
	}

	stage := loadStage(t, st, stageID)
	if got := countStageSettleCards(t, st, stageID); got != 0 {
		t.Fatalf("settlement cards with the switch off = %d, want 0", got)
	}
	if notes := settleNotes(t, stage); len(notes) != 0 {
		t.Fatalf("settle notes with the switch off = %v, want none", notes)
	}

	// The button is the documented manual path and still works (§3.2: only the
	// automatic dispatch disappears).
	result, err := svc.SettleStage(context.Background(), stageID, "zhang")
	if err != nil {
		t.Fatalf("manual settle with the switch off: %v", err)
	}
	if result.TaskID == "" || result.Reused {
		t.Fatalf("manual settle = %+v, want a fresh card", result)
	}
	if got := countStageSettleCards(t, st, stageID); got != 1 {
		t.Fatalf("settlement cards after the manual dispatch = %d, want 1", got)
	}
	notes := settleNotes(t, loadStage(t, st, stageID))
	if len(notes) != 1 || notes[0]["source"] != storev3.SettleSourceManual {
		t.Fatalf("manual settle note = %v, want one entry with source=manual", notes)
	}
}

// TestAutoSettleDoesNotBackfillAfterRestart is AC8 (§2.3 "no backfill"): a stage
// that meets every condition while the switch is off is not dispatched when the
// switch comes back on and the process restarts. There is no startup scan, so the
// restart is modelled as a second service over the same database.
func TestAutoSettleDoesNotBackfillAfterRestart(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(testFlow(t)).WithStageAutoSettle(false)
	projectID := seedProject(t, st, "APP")
	stageID := "ps_APP_intake"

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	for _, card := range []struct {
		id   string
		kind enum.TaskKind
	}{{"t_req", enum.Requirement}, {"t_dev", enum.Dev}} {
		if err := approveCard(t, svc, st, "w_"+card.id, card.id, card.kind); err != nil {
			t.Fatalf("approve %s with the switch off: %v", card.id, err)
		}
	}

	// Restart: a fresh service on the same database, switch back on (the default).
	restarted := New(st).WithFlow(testFlow(t)).WithClock(func() time.Time { return now })
	if !restarted.stageAutoSettle {
		t.Fatal("a service built without WithStageAutoSettle defaults to the switch off")
	}
	stage := loadStage(t, st, stageID)
	if stage.SettledAt != nil || stage.SettlingTaskID != nil {
		t.Fatalf("stage after the restart = settled %v / settling %v, want an unsettled stage",
			stage.SettledAt, stage.SettlingTaskID)
	}
	if got := countStageSettleCards(t, st, stageID); got != 0 {
		t.Fatalf("settlement cards after the restart = %d, want 0 (no backfill)", got)
	}

	// The trigger itself still works after the restart: the next terminal state
	// dispatches, which is what proves "nothing was dispatched" is the absence of a
	// scan and not a dead switch.
	createReadyTask(t, restarted, projectID, "t_after", enum.Breakdown)
	if err := approveCard(t, restarted, st, "w_after", "t_after", enum.Breakdown); err != nil {
		t.Fatalf("approve after the restart: %v", err)
	}
	if got := countStageSettleCards(t, st, stageID); got != 1 {
		t.Fatalf("settlement cards after the next terminal state = %d, want 1", got)
	}
}

// TestAutoSettleFailureIsIdentifiable is AC9 (§3.1 requirement 3): a broken
// derivative rolls the approval back, the failure carries its own code and log
// event, and turning the switch off makes the very same request succeed.
func TestAutoSettleFailureIsIdentifiable(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	var logs bytes.Buffer
	svc = svc.WithFlow(testFlow(t)).WithLogger(slog.New(slog.NewJSONHandler(&logs, nil)))
	projectID := seedProject(t, st, "APP")
	stageID := "ps_APP_intake"

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	// Break the derivation path: the timeline column cannot be decoded, so
	// appending the settle note fails. Nothing about the request is wrong, which is
	// exactly the case the operator has to be able to tell apart.
	if _, err := st.Write().ExecContext(context.Background(),
		`UPDATE project_stages SET notes_json = ? WHERE stage_id = ?`, "{not json", stageID); err != nil {
		t.Fatalf("break the timeline: %v", err)
	}

	err := approveCard(t, svc, st, "w1", "t_req", enum.Requirement)
	if err == nil {
		t.Fatal("approve with a broken derivative = nil, want an error")
	}
	if got := StatusOf(err); got != 500 {
		t.Errorf("status = %d, want 500", got)
	}
	if got := CodeOf(err); got != "auto_settle_failed" {
		t.Errorf("code = %q, want auto_settle_failed", got)
	}

	// The rollback is the documented semantic (§3.1 choice 甲): the card never
	// reached done and nothing was dispatched.
	task, gerr := svc.GetTask(context.Background(), "t_req")
	if gerr != nil {
		t.Fatalf("get the card after the failed approval: %v", gerr)
	}
	if task.Status != enum.InReview {
		t.Errorf("card status after the failed approval = %s, want in_review", task.Status)
	}
	if got := countStageSettleCards(t, st, stageID); got != 0 {
		t.Errorf("settlement cards after the failed approval = %d, want 0", got)
	}

	// The log is the operator record: one event of its own, naming the card.
	var failed map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		entry := map[string]any{}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		if entry["event"] == "dispatch-failed" {
			failed = entry
		}
	}
	if failed == nil {
		t.Fatalf("no dispatch-failed log line in %q", logs.String())
	}
	if failed["task"] != "t_req" || failed["source"] != storev3.SettleSourceAuto || failed["msg"] != "stage_settle" {
		t.Errorf("dispatch-failed line = %v, want msg=stage_settle task=t_req source=auto", failed)
	}
	if failed["error"] == nil {
		t.Error("dispatch-failed line carries no error field")
	}

	// The circuit breaker (§3.1 requirement 2): the same request succeeds with the
	// switch off, and nothing is dispatched. The approval still names the reviewed
	// version, which is the card's current output (issue #297 §4.2).
	reviewed, err := svc.LatestOutputMaterialID(context.Background(), "t_req")
	if err != nil {
		t.Fatalf("latest output of t_req: %v", err)
	}
	off := svc.WithStageAutoSettle(false)
	if _, err := off.Decide(context.Background(), DecideRequest{
		TaskID: "t_req", Decision: enum.Approve, MaterialID: reviewed, DecidedBy: "zhang",
	}); err != nil {
		t.Fatalf("approve with the switch off = %v, want success", err)
	}
	task, gerr = svc.GetTask(context.Background(), "t_req")
	if gerr != nil {
		t.Fatalf("get the card after the recovery: %v", gerr)
	}
	if task.Status != enum.Done {
		t.Errorf("card status after the recovery = %s, want done", task.Status)
	}
	if got := countStageSettleCards(t, st, stageID); got != 0 {
		t.Errorf("settlement cards after the recovery = %d, want 0", got)
	}
}

// TestAutoSettleRunsOnTheNoReviewDelivery covers the second door into a terminal
// state (§3.1 path 2): a kind configured skipReview closes its card on delivery,
// and that delivery — not an approval — is what dispatches the settlement.
func TestAutoSettleRunsOnTheNoReviewDelivery(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(skipReviewFlow(t))
	projectID := seedProject(t, st, "APP")
	stageID := "ps_APP_intake"

	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	seedWorker(t, st, "w1")
	claimed, err := svc.Claim(context.Background(), "w1", enum.Dev)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	materialID := createMaterial(t, svc, "m_t_dev")
	delivered, err := svc.Report(context.Background(), "t_dev", *claimed.LeaseID, materialID, "")
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if delivered.Status != enum.Done {
		t.Fatalf("delivered status = %s, want done (skipReview kind)", delivered.Status)
	}

	if got := countStageSettleCards(t, st, stageID); got != 1 {
		t.Fatalf("settlement cards after the no-review delivery = %d, want 1", got)
	}
	notes := settleNotes(t, loadStage(t, st, stageID))
	if len(notes) != 1 || notes[0]["source"] != storev3.SettleSourceAuto {
		t.Fatalf("settle notes = %v, want one entry with source=auto", notes)
	}
	if notes[0]["by"] != platformActor {
		t.Errorf("settle note by = %v, want %s", notes[0]["by"], platformActor)
	}
}

// TestAutoSettleFailureCodeWinsOverItsCause is the other half of AC9 (§3.1
// requirement 3): the hook wraps the original error with %w as well, so the
// failure of the derivative can also be reachable as a not-found or a unique
// violation. Translate must answer the dispatch code anyway — otherwise an
// operator cannot tell "turn stage_auto_settle off" from "fix the request", and a
// 404 on an approval would read as a missing card.
func TestAutoSettleFailureCodeWinsOverItsCause(t *testing.T) {
	cases := []struct {
		name  string
		cause error
	}{
		{"stage not found", storev3.ErrStageNotFound},
		{"task not found", storev3.ErrTaskNotFound},
		{"unique violation", storedb.ErrUniqueViolation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The exact shape the hook produces: sentinel first, cause second.
			wrapped := fmt.Errorf("%w: %w", storev3.ErrAutoSettleDispatch, tc.cause)
			// The cause stays reachable on the raw error: the answer wins over it,
			// it does not erase it.
			if !errors.Is(wrapped, storev3.ErrAutoSettleDispatch) || !errors.Is(wrapped, tc.cause) {
				t.Fatalf("wrapped error does not carry both the sentinel and the cause %v", tc.cause)
			}
			translated := Translate(wrapped)
			if got := StatusOf(translated); got != 500 {
				t.Errorf("status = %d, want 500", got)
			}
			if got := CodeOf(translated); got != "auto_settle_failed" {
				t.Errorf("code = %q, want auto_settle_failed (the cause family must not win)", got)
			}
		})
	}
}
