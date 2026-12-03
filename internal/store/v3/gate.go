package v3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// Stage-gate sentinels (tech design flow-stage-refactor-195 §6.6). The
// application layer maps each of them onto the documented HTTP status *and* code;
// the store knows about neither.
var (
	// ErrStageNotOpen reports a stage transition attempted from the wrong state
	// (repeat click, concurrent advance): 409 stage_not_open.
	ErrStageNotOpen = errors.New("v3: stage is not open")
	// ErrStageHasOpenCards reports unfinished business cards (§7.8): 409
	// stage_has_open_cards. The concrete error lists them.
	ErrStageHasOpenCards = errors.New("v3: stage still has unfinished business cards")
	// ErrSettleRequired reports an advance without a settlement result (§7.5):
	// 409 settle_required.
	ErrSettleRequired = errors.New("v3: stage has no settlement result")
	// ErrSettleInvalid reports a settlement delivery that is not the documented
	// JSON (§7.4): 409 settle_invalid. The card keeps its lease, so the agent can
	// fix the body and report again.
	ErrSettleInvalid = errors.New("v3: settlement delivery is invalid")
	// ErrSettleNoReview reports decide on a settlement card. Settlement is not a
	// review (§7.7): 409 settle_no_review.
	ErrSettleNoReview = errors.New("v3: a settlement card is never reviewed")
	// ErrStageNotDone reports a rollback whose target is not done: 409
	// stage_not_done.
	ErrStageNotDone = errors.New("v3: stage is not done")
	// ErrNoOpenStage reports task creation in a project without an open stage
	// (§7.2 / §7.10): 409 no_open_stage.
	ErrNoOpenStage = errors.New("v3: project has no open stage")
	// ErrKindNotInStage reports a kind outside the stage whitelist (§7.2): 409
	// kind_not_in_stage. The concrete error carries the accepted ids.
	ErrKindNotInStage = errors.New("v3: kind is not in the stage whitelist")
	// ErrPlatformKind reports an attempt to create a platform task by hand
	// (§6.6): 400 platform_kind.
	ErrPlatformKind = errors.New("v3: platform task types are created by the platform")
	// ErrAutoSettleDispatch wraps every failure of the automatic settlement
	// dispatch (issue #250 §3.1). The dispatch runs inside the transaction that
	// closes a business card, so a failure there rolls the whole write back —
	// the card stays where it was. The sentinel exists so the caller can tell
	// "the derivation broke" (an operator answers it by turning
	// stage_auto_settle off) from "the request was wrong" (the client retries).
	ErrAutoSettleDispatch = errors.New("v3: automatic settlement dispatch failed")
)

// Settle sources recorded on the stage timeline (issue #250 §3.4). The key is
// written on every new "settle" note. A note without it was written before the
// key existed, when every dispatch was a human clicking the button, so the read
// side treats a missing source as manual and no backfill is needed.
const (
	// SettleSourceAuto says the platform dispatched this settlement when the last
	// business card of the stage reached a terminal state.
	SettleSourceAuto = "auto"
	// SettleSourceManual says a human clicked 派结算 / 重派结算.
	SettleSourceManual = "manual"
)

// The conditions of PRD §4.1 that can answer "not now". They are the skip
// reasons the caller logs (issue #250 §10) instead of an error: a stage that is
// not ready for its settlement is not a failure.
const (
	skipPlatformCard   = "not a business card"
	skipNoStage        = "card belongs to no stage"
	skipProjectClosed  = "project is closed"
	skipStageNotOpen   = "stage is not open"
	skipSettled        = "stage already settled"
	skipNoBusinessCard = "stage never had a business card"
	skipOpenCards      = "stage still has unfinished business cards"
)

// settleCardTaskLimit caps the cards handed to a renderer. It mirrors the limit
// the stage endpoints use for the same list: a settlement prompt is a briefing,
// not a full dump of a runaway stage.
const settleCardTaskLimit = 200

// OpenCardsError lists the business cards that still block a stage (§7.8). The
// card ids are part of the answer on purpose: "stage has open cards" without
// names leaves the operator with nothing to cancel.
type OpenCardsError struct {
	StageKey   string
	StageLabel string
	TaskIDs    []string
}

func (e *OpenCardsError) Error() string {
	return fmt.Sprintf("%v: stage %s still has %d unfinished card(s): %s",
		ErrStageHasOpenCards, e.StageLabel, len(e.TaskIDs), strings.Join(e.TaskIDs, ", "))
}

func (e *OpenCardsError) Unwrap() error { return ErrStageHasOpenCards }

// KindNotInStageError names the stage and the business kinds it accepts (§7.2).
// The ids are resolved against the whitelist snapshot; the application layer
// turns them into name(label) with the flow it loaded.
type KindNotInStageError struct {
	Kind       enum.TaskKind
	StageKey   string
	StageLabel string
	Available  []int
}

func (e *KindNotInStageError) Error() string {
	return fmt.Sprintf("%v: kind %s is not accepted by stage %s (available ids: %v)",
		ErrKindNotInStage, e.Kind, e.StageLabel, e.Available)
}

func (e *KindNotInStageError) Unwrap() error { return ErrKindNotInStage }

// PlatformCard is the text of one card the platform creates (orchestration or
// settlement, §7.3 / §7.4). The caller renders it: the store never reads the flow
// configuration, so a template always belongs to the layer that owns the labels.
type PlatformCard struct {
	// TaskID is the card business id (t_<ULID>), generated by the caller.
	TaskID string
	Title  string
	Body   string
	// MaxAttempts is the retry budget; a value <= 0 falls back to 3.
	MaxAttempts int
}

// knownPlatformAttempts is the budget a platform card gets when the caller did
// not configure one. It mirrors the store fallback in CreateTaskTx: a task is
// never stored without a bounded budget.
const knownPlatformAttempts = 3

// gateStage is one stage row read for a gate decision: the row plus the project
// status the decision depends on.
type gateStage struct {
	pk            int64
	stageID       string
	projectPK     int64
	projectCode   string
	projectStatus enum.ProjectStatus
	key           string
	label         string
	ordinal       int
	status        enum.StageStatus
	settledAt     *string
	issuesJSON    string
	kindsJSON     string
}

// stageGateSelect is the one column list a gate decision reads.
const stageGateSelect = `SELECT ps.id, ps.stage_id, ps.project_id, p.project_id, p.status,
	ps.stage_key, ps.stage_label, ps.ordinal, ps.status,
	ps.settled_at, ps.issues_json, ps.kinds_json
	  FROM project_stages ps JOIN projects p ON p.id = ps.project_id`

// loadGateStageTx reads one stage (and its project) by business id.
func loadGateStageTx(ctx context.Context, tx *sql.Tx, stageID string) (gateStage, error) {
	out, err := gateStageWhere(ctx, tx, "ps.stage_id = ?", stageID)
	if errors.Is(err, sql.ErrNoRows) {
		return gateStage{}, fmt.Errorf("%w: %s", ErrStageNotFound, stageID)
	}
	if err != nil {
		return gateStage{}, fmt.Errorf("v3: load stage %s: %w", stageID, err)
	}
	return out, nil
}

// gateStageByPKTx reads one stage (and its project) by row id. The automatic
// trigger starts from a card, which carries the stage row, not its business id.
func gateStageByPKTx(ctx context.Context, tx *sql.Tx, stagePK int64) (gateStage, error) {
	out, err := gateStageWhere(ctx, tx, "ps.id = ?", stagePK)
	if err != nil {
		return gateStage{}, fmt.Errorf("v3: load stage row %d: %w", stagePK, err)
	}
	return out, nil
}

// gateStageWhere reads one stage row and the project status the gate depends on.
func gateStageWhere(ctx context.Context, tx *sql.Tx, where string, arg any) (gateStage, error) {
	var out gateStage
	err := tx.QueryRowContext(ctx, stageGateSelect+" WHERE "+where, arg).
		Scan(&out.pk, &out.stageID, &out.projectPK, &out.projectCode, &out.projectStatus,
			&out.key, &out.label, &out.ordinal, &out.status,
			&out.settledAt, &out.issuesJSON, &out.kindsJSON)
	return out, err
}

// stageHasBusinessCardTx answers PRD §4.1 condition 2: the stage held at least
// one business card. Platform cards do not count — a stage that only ever had its
// orchestration card has nothing to settle (issue #250 §2.1 decision 2).
func stageHasBusinessCardTx(ctx context.Context, tx *sql.Tx, stagePK int64) (bool, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM tasks
		 WHERE project_stage_id = ? AND kind NOT IN (?, ?)`,
		stagePK, int(orchestrateKind), int(settleKind)).Scan(&n); err != nil {
		return false, fmt.Errorf("v3: count business cards of stage %d: %w", stagePK, err)
	}
	return n > 0, nil
}

// openBusinessCardsTx lists the business cards that still block a stage (§7.8):
// unfinished (pending / ready / in_progress / in_review) and not a platform card.
// Platform cards are excluded by design: an orchestration card lives through the
// whole stage, and a settlement card must never block its own settlement.
func openBusinessCardsTx(ctx context.Context, tx *sql.Tx, stagePK int64) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT t.task_id FROM tasks t
		 WHERE t.project_stage_id = ? AND t.kind NOT IN (?, ?)
		   AND t.status IN (?, ?, ?, ?)
		 ORDER BY t.id ASC`,
		stagePK, int(orchestrateKind), int(settleKind),
		int(enum.Pending), int(enum.Ready), int(enum.InProgress), int(enum.InReview))
	if err != nil {
		return nil, fmt.Errorf("v3: list unfinished cards of stage %d: %w", stagePK, err)
	}
	defer rows.Close()
	out := make([]string, 0, 4)
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			return nil, fmt.Errorf("v3: scan unfinished card: %w", err)
		}
		out = append(out, taskID)
	}
	return out, rows.Err()
}

// lastSettleCardTx returns the stage settlement card in one of the given states
// ("" when there is none). It answers both the idempotency check (reuse the
// unsettled card, §6.7) and the "which settlement produced this result" pointer
// the advance timeline records.
func lastSettleCardTx(ctx context.Context, tx *sql.Tx, stagePK int64, statuses ...enum.TaskStatus) (string, error) {
	if len(statuses) == 0 {
		return "", nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",")
	args := make([]any, 0, len(statuses)+2)
	args = append(args, stagePK, int(settleKind))
	for _, status := range statuses {
		args = append(args, int(status))
	}
	var taskID string
	err := tx.QueryRowContext(ctx, `
		SELECT task_id FROM tasks
		 WHERE project_stage_id = ? AND kind = ? AND status IN (`+placeholders+`)
		 ORDER BY id DESC LIMIT 1`, args...).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("v3: find settlement card of stage %d: %w", stagePK, err)
	}
	return taskID, nil
}

// insertPlatformCardTx inserts one card the platform owns (kind 5 or 6). Such a
// card never waits for a dependency and never enters a gate: it starts ready, and
// its event says who created it.
func insertPlatformCardTx(ctx context.Context, tx *sql.Tx, projectPK, stagePK int64,
	kind enum.TaskKind, card PlatformCard, now string) error {
	if strings.TrimSpace(card.TaskID) == "" {
		return fmt.Errorf("v3: platform card of stage %d has no task id", stagePK)
	}
	attempts := card.MaxAttempts
	if attempts <= 0 {
		attempts = knownPlatformAttempts
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO tasks (task_id, project_id, kind, project_stage_id, title, description_md,
		                   priority, status, attempt, max_attempts, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, 0, ?, ?, ?)`,
		card.TaskID, projectPK, int(kind), stagePK, card.Title, card.Body,
		int(enum.Ready), attempts, now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %v", storedb.ErrUniqueViolation, err)
		}
		return fmt.Errorf("v3: insert platform card %s: %w", card.TaskID, err)
	}
	pk, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("v3: platform card id: %w", err)
	}
	return appendEvent(ctx, tx, pk, enum.EventFlowAutoCreate, "flow",
		fmt.Sprintf(`{"kind":%q}`, kind.String()), now)
}

// setStageStatusTx performs one conditional stage transition. Zero rows means
// somebody else moved the stage first (or it was never in the expected state);
// the caller decides which sentinel that is (§6.7).
func setStageStatusTx(ctx context.Context, tx *sql.Tx, stagePK int64,
	from []enum.StageStatus, to enum.StageStatus, now string) (bool, error) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(from)), ",")
	args := make([]any, 0, len(from)+3)
	args = append(args, int(to), now, stagePK)
	for _, status := range from {
		args = append(args, int(status))
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE project_stages SET status = ?, update_time = ?
		 WHERE id = ? AND status IN (`+placeholders+`)`, args...)
	if err != nil {
		return false, fmt.Errorf("v3: transition stage %d: %w", stagePK, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("v3: transition stage rows: %w", err)
	}
	return n == 1, nil
}

// clearStageSettlementTx wipes the settlement result and the decision marks of one
// stage: settled_at / settled_by / decided_by / done_at become NULL again, and the
// two result columns fall back to the defaults an untouched stage carries: an
// empty handoff and an empty issue list.
//
// It is the rollback half of §7.6 (B1): a stage that goes back to open/pending has
// no settlement and no decision any more, so the gate that reads settled_at must
// see "never settled" instead of the previous round value. The caller runs it in
// the same transaction as the status change, so a stage is never observed open
// while still carrying the marks of the round that was revoked.
//
// notes_json is deliberately not touched: the timeline is append-only (§8.1) and
// is what keeps the revoked round traceable after its marks are gone.
func clearStageSettlementTx(ctx context.Context, tx *sql.Tx, stagePK int64, now string) error {
	if _, err := tx.ExecContext(ctx, `
		UPDATE project_stages
		   SET settled_at = NULL, settled_by = NULL, decided_by = NULL, done_at = NULL,
		       handoff_md = '', issues_json = '[]', update_time = ?
		 WHERE id = ?`, now, stagePK); err != nil {
		return fmt.Errorf("v3: clear settlement of stage %d: %w", stagePK, err)
	}
	return nil
}

// CreateBusinessTask inserts a business card into the project open stage (§7.2).
// The stage assignment and the whitelist check happen in the same transaction as
// the insert, so "which stage" and "is that kind allowed" cannot disagree with the
// row that lands.
//
// It is the thin wrapper over CreateBusinessTaskTx: it owns the transaction when
// the caller has none, and nothing else. Every rule lives in the core, so a
// caller that already holds a transaction gets the same answer as this path.
//
// A platform kind never reaches this function: the application layer answers 400
// platform_kind first (§6.6).
func CreateBusinessTask(ctx context.Context, s *storedb.Store, in CreateTaskInput) (Task, error) {
	var out Task
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = CreateBusinessTaskTx(ctx, tx, in)
		return err
	})
	return out, err
}

// CreateBusinessTaskTx is CreateBusinessTask inside a caller-owned transaction.
// It is the seam a caller uses to create a business card atomically with the
// change that justifies it, the same way CreateTaskTx serves CreateTask: the open
// stage of the project is resolved, the whitelist of that stage is enforced and
// the card is inserted, all on tx.
//
// The transaction lifecycle stays with the caller: this function never begins,
// commits or rolls back. It also never re-reads anything the caller already
// decided, so a card it creates is visible to the rest of the caller's
// transaction and disappears with it on rollback.
func CreateBusinessTaskTx(ctx context.Context, tx *sql.Tx, in CreateTaskInput) (Task, error) {
	stage, err := openStageForCardTx(ctx, tx, in.ProjectID)
	if err != nil {
		return Task{}, err
	}
	if err := requireKindInStage(stage, in.Kind); err != nil {
		return Task{}, err
	}
	in.ProjectStageID = stage.stageID
	return CreateTaskTx(ctx, tx, in)
}

// openStageForCardTx resolves the open stage a new business card belongs to
// (§7.2 steps 1-2). It is the first of the two decisions the gate makes, and the
// only place task creation answers "which stage, and does the project even have
// one".
func openStageForCardTx(ctx context.Context, tx *sql.Tx, projectID string) (gateStage, error) {
	stages, err := stagesTx(ctx, tx, ` WHERE p.project_id = ? AND ps.status = ?`,
		projectID, int(enum.StageOpen))
	if err != nil {
		return gateStage{}, fmt.Errorf("v3: resolve open stage of %s: %w", projectID, err)
	}
	if len(stages) == 0 {
		// A project whose stages have all completed answers 409 no_open_stage
		// (§7.10); a project that does not exist is a 404. This second read is
		// what lets the caller tell those two apart.
		var exists int
		if qerr := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM projects WHERE project_id = ?", projectID).Scan(&exists); qerr != nil {
			return gateStage{}, fmt.Errorf("v3: check project %s: %w", projectID, qerr)
		}
		if exists == 0 {
			return gateStage{}, fmt.Errorf("%w: %s", ErrProjectNotFound, projectID)
		}
		return gateStage{}, fmt.Errorf("%w: project %s", ErrNoOpenStage, projectID)
	}
	return stages[0], nil
}

// requireKindInStage is the second decision: the kind must be in the whitelist
// snapshot of the stage (§7.2 step 3). It is the only place a business kind is
// compared against a stage whitelist, so every task-creation path — the wrapper,
// the transaction core and whoever calls the core next — refuses the same kinds
// and reports the same accepted ids in the same order.
//
// An empty whitelist is a refusal, not an allow: a stage whose snapshot lists no
// business kind accepts no hand-created card, and the error then carries no
// available id at all.
func requireKindInStage(stage gateStage, kind enum.TaskKind) error {
	whitelist, err := decodeKinds(stage.kindsJSON, stage.stageID)
	if err != nil {
		return err
	}
	for _, id := range whitelist {
		if id == int(kind) {
			return nil
		}
	}
	return &KindNotInStageError{
		Kind:       kind,
		StageKey:   stage.key,
		StageLabel: stage.label,
		Available:  whitelist,
	}
}

// SettleCardRender builds the settlement card of one stage inside the dispatch
// transaction. It is handed the stage row and the cards it holds, both read on
// the caller transaction, so the card describes the stage as it is at the moment
// of the dispatch — not as the caller saw it before the write. The labels belong
// to the flow, which only the application layer knows; keeping the renderer a
// callback is what lets the store stay free of the configuration.
//
// The renderer runs inside the write transaction, so it must not do any external
// IO: no IM, no file, no HTTP.
type SettleCardRender func(stage ProjectStage, tasks []Task) (PlatformCard, error)

// SettleInput is the write model for SettleStage. Now and Card are only used when
// a new card has to be created: a re-dispatch of a still-running settlement
// reuses that card instead (§6.7).
type SettleInput struct {
	StageID string
	Actor   string
	Now     string
	Card    PlatformCard
	// Source is recorded on the settle note (issue #250 §3.4). Empty means
	// manual, which is what every dispatch before the field existed was.
	Source string
	// Render builds Card inside the transaction instead of taking it from the
	// caller. Nil keeps Card as rendered by the caller.
	Render SettleCardRender
}

// SettleResult answers a settlement dispatch. Reused says the answer is the
// still-running card, not a new one.
type SettleResult struct {
	TaskID string
	Reused bool
}

// settleOutcome is the answer of the one dispatch path before either caller
// renders it: a card (new or reused), or the single condition that said "not
// now". The manual button turns a skip into the documented conflict; the
// automatic trigger turns it into a log line (§3.1 / §10 of the issue #250 plan).
type settleOutcome struct {
	result SettleResult
	// skip is "" when a card was dispatched or reused, and otherwise names the
	// PRD §4.1 condition that failed.
	skip string
	// openCards carries the cards behind skipOpenCards: the manual answer names
	// them (§7.8), which is the operator only lead.
	openCards []string
}

// settleSourceOf normalises the source of one dispatch, one branch per accepted
// value. The two ways of saying "a human did it" are the empty value (every
// dispatch written before the field existed was a human click, §3.4) and the
// explicit manual value.
//
// Anything else is a caller bug and lands on manual, deliberately: only the
// automatic trigger passes a source (it always passes auto) and the button passes
// none, so an unknown value can never mean "the platform dispatched this". Turning
// it into auto would inflate the automatic trigger rate with events the platform
// did not cause; manual keeps the metric honest and the timeline readable. The
// caller-facing behaviour is identical either way — the source only labels the
// note, it never takes part in the six conditions.
func settleSourceOf(source string) string {
	switch strings.TrimSpace(source) {
	case SettleSourceAuto:
		return SettleSourceAuto
	case "", SettleSourceManual:
		return SettleSourceManual
	default:
		return SettleSourceManual
	}
}

// SettleStage dispatches (or re-dispatches) the settlement card of a stage in a
// transaction of its own (§7.4 steps 1-6). It is the manual button path: every
// condition it fails is a documented error, because a human asked for something
// the stage cannot give yet.
func SettleStage(ctx context.Context, s *storedb.Store, in SettleInput) (SettleResult, error) {
	var out SettleResult
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		stage, err := loadGateStageTx(ctx, tx, in.StageID)
		if err != nil {
			return err
		}
		outcome, err := settleStageTx(ctx, tx, stage, in)
		if err != nil {
			return err
		}
		if err := manualSettleRefusal(stage, outcome); err != nil {
			return err
		}
		out = outcome.result
		return nil
	})
	return out, err
}

// settleStageTx is the one dispatch path of a stage settlement: the manual button
// and the automatic trigger both run it, so the judgement lives in one place and
// the two sources can never drift apart (issue #250 §3.1).
//
// The conditions of PRD §4.1 split in two groups on purpose:
//
//   - project open / stage open / no running settlement / no unfinished business
//     card hold for both sources. They are the four judgements the button has
//     always made, unchanged.
//   - "never settled" and "the stage held at least one business card" hold for
//     the automatic trigger only. A human may re-settle a settled stage, and a
//     stage holding nothing but its orchestration card is theirs to settle — the
//     two rules the PRD adds (§2.1 decisions 2 and 4) must not take the button
//     behaviour away.
func settleStageTx(ctx context.Context, tx *sql.Tx, stage gateStage, in SettleInput) (settleOutcome, error) {
	source := settleSourceOf(in.Source)

	// Condition 6 (project open) and condition 1 (this is the current stage).
	if stage.projectStatus != enum.ProjectOpen {
		return settleOutcome{skip: skipProjectClosed}, nil
	}
	if stage.status != enum.StageOpen {
		return settleOutcome{skip: skipStageNotOpen}, nil
	}

	if source == SettleSourceAuto {
		// Condition 4: the stage has no settlement result yet. A human wanting a
		// second round clicks 重派结算; the automatic trigger stays out of it.
		if stage.settledAt != nil && strings.TrimSpace(*stage.settledAt) != "" {
			return settleOutcome{skip: skipSettled}, nil
		}
		// Condition 2: the stage held at least one business card (PRD §2.1 #2).
		held, err := stageHasBusinessCardTx(ctx, tx, stage.pk)
		if err != nil {
			return settleOutcome{}, err
		}
		if !held {
			return settleOutcome{skip: skipNoBusinessCard}, nil
		}
	}

	// Condition 5: a settlement that is still running is the answer to a second
	// trigger: dispatching another one would put two settlements on one stage
	// (§6.7).
	running, err := lastSettleCardTx(ctx, tx, stage.pk, activeStatuses...)
	if err != nil {
		return settleOutcome{}, err
	}
	if running != "" {
		return settleOutcome{result: SettleResult{TaskID: running, Reused: true}}, nil
	}

	// Condition 3: no business card may still be unfinished (§7.8).
	unfinished, err := openBusinessCardsTx(ctx, tx, stage.pk)
	if err != nil {
		return settleOutcome{}, err
	}
	if len(unfinished) > 0 {
		return settleOutcome{skip: skipOpenCards, openCards: unfinished}, nil
	}

	card := in.Card
	if in.Render != nil {
		rendered, err := renderSettleCardTx(ctx, tx, stage, in.Render)
		if err != nil {
			return settleOutcome{}, err
		}
		card = rendered
	}

	if err := insertPlatformCardTx(ctx, tx, stage.projectPK, stage.pk, settleKind, card, in.Now); err != nil {
		return settleOutcome{}, err
	}
	if err := appendStageNoteTx(ctx, tx, stage.pk, stageNote{
		At: in.Now, Action: "settle", By: in.Actor, Settle: card.TaskID, Source: source,
	}); err != nil {
		return settleOutcome{}, err
	}
	return settleOutcome{result: SettleResult{TaskID: card.TaskID}}, nil
}

// renderSettleCardTx hands the stage row and its cards to the caller renderer.
// Both reads happen on the dispatch transaction, so the card lists the stage as
// it is after the terminal write that triggered it.
func renderSettleCardTx(ctx context.Context, tx *sql.Tx, stage gateStage,
	render SettleCardRender) (PlatformCard, error) {
	row, err := GetProjectStage(ctx, tx, stage.stageID)
	if err != nil {
		return PlatformCard{}, err
	}
	cards, err := ListTasks(ctx, tx, TaskFilter{StageID: stage.stageID, Limit: settleCardTaskLimit})
	if err != nil {
		return PlatformCard{}, err
	}
	card, err := render(row, cards)
	if err != nil {
		return PlatformCard{}, err
	}
	return card, nil
}

// manualSettleRefusal renders a skipped dispatch as the answer the button has
// always given. The two conditions that belong to the automatic trigger only can
// never reach here; if one does, it is a programming error rather than a stage
// condition, so it is reported as such instead of being dressed up as a 409.
func manualSettleRefusal(stage gateStage, outcome settleOutcome) error {
	switch outcome.skip {
	case "":
		return nil
	case skipProjectClosed:
		return fmt.Errorf("%w: %s", ErrProjectClosed, stage.projectCode)
	case skipStageNotOpen:
		return fmt.Errorf("%w: stage %s is %s", ErrStageNotOpen, stage.stageID, stage.status)
	case skipOpenCards:
		return &OpenCardsError{StageKey: stage.key, StageLabel: stage.label, TaskIDs: outcome.openCards}
	default:
		return fmt.Errorf("v3: settle stage %s: unexpected skip %q", stage.stageID, outcome.skip)
	}
}

// AutoSettleInput is the write model of the automatic settlement dispatch
// (issue #250 §3.1): it runs inside the transaction that moves a business card
// into a terminal state, so "the card is done" and "its stage got a settlement"
// are one fact — or neither.
type AutoSettleInput struct {
	// TaskID is the card that just reached a terminal state. It names the stage
	// to settle; a card without one settles nothing.
	TaskID string
	// Actor is the platform identity recorded on the timeline. The source is a
	// field of its own (§3.4), so the actor stays a plain system name.
	Actor string
	Now   string
	// Render builds the card once every condition holds (see SettleCardRender).
	Render SettleCardRender
}

// AutoSettleOutcome reports what the automatic dispatch did. The application
// layer logs it (§10): a dispatch, a reuse, or the one condition that said no.
type AutoSettleOutcome struct {
	StageID     string
	ProjectCode string
	// TaskID is the settlement card the question was answered with: the new one
	// on a dispatch, the still-running one on a reuse.
	TaskID     string
	Dispatched bool
	Reused     bool
	// SkipReason is "" when nothing was judged and otherwise names the condition
	// of PRD §4.1 that failed.
	SkipReason string
}

// AutoSettleStageTx dispatches the settlement of the stage a card just left,
// inside the caller transaction (issue #250 §3.1). It never begins, commits or
// rolls back: the caller owns the transaction, and an error here is what makes
// the terminal write fail as a whole (the "+rollback" choice of §3.1).
func AutoSettleStageTx(ctx context.Context, tx *sql.Tx, in AutoSettleInput) (AutoSettleOutcome, error) {
	out := AutoSettleOutcome{}
	var (
		kind    enum.TaskKind
		stagePK *int64
	)
	if err := tx.QueryRowContext(ctx,
		`SELECT kind, project_stage_id FROM tasks WHERE task_id = ?`, in.TaskID).
		Scan(&kind, &stagePK); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, fmt.Errorf("%w: %s", ErrTaskNotFound, in.TaskID)
		}
		return out, fmt.Errorf("v3: auto settle after %s: %w", in.TaskID, err)
	}
	// A platform card is not a business card: finishing the orchestration card of
	// a stage must not settle it, and a settlement never settles itself (§4.3).
	if enum.IsPlatformKind(kind) {
		out.SkipReason = skipPlatformCard
		return out, nil
	}
	if stagePK == nil {
		out.SkipReason = skipNoStage
		return out, nil
	}

	stage, err := gateStageByPKTx(ctx, tx, *stagePK)
	if err != nil {
		return out, err
	}
	out.StageID = stage.stageID
	out.ProjectCode = stage.projectCode

	outcome, err := settleStageTx(ctx, tx, stage, SettleInput{
		StageID: stage.stageID,
		Actor:   in.Actor,
		Now:     in.Now,
		Source:  SettleSourceAuto,
		Render:  in.Render,
	})
	if err != nil {
		return out, err
	}
	if outcome.skip != "" {
		out.SkipReason = outcome.skip
		return out, nil
	}
	out.TaskID = outcome.result.TaskID
	out.Reused = outcome.result.Reused
	out.Dispatched = !outcome.result.Reused
	return out, nil
}

// SettleReportInput is the write model for CompleteSettle: the delivery of one
// settlement card, already parsed and normalised by the application layer.
type SettleReportInput struct {
	TaskID     string
	LeaseID    string
	MaterialID int64
	HandoffMD  string
	// IssuesJSON is the normalised problem list ([{"stage":"<stage_key>",
	// "detail":"..."}]). It is stored verbatim: the stage row is where a settlement
	// result lives (§7.4).
	IssuesJSON string
	Now        string
}

// CompleteSettle writes a settlement delivery into the stage row and closes the
// card, in one transaction (§7.4). Nothing here writes gate_decisions: a
// settlement is not a review (§7.7).
func CompleteSettle(ctx context.Context, s *storedb.Store, in SettleReportInput) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var (
			pk       int64
			kind     enum.TaskKind
			status   enum.TaskStatus
			workerID *string
			current  *string
			stagePK  *int64
		)
		if err := tx.QueryRowContext(ctx, `
			SELECT id, kind, status, worker_id, lease_id, project_stage_id
			  FROM tasks WHERE task_id = ?`, in.TaskID).
			Scan(&pk, &kind, &status, &workerID, &current, &stagePK); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: %s", ErrTaskNotFound, in.TaskID)
			}
			return fmt.Errorf("v3: settle task %s: %w", in.TaskID, err)
		}
		if kind != settleKind {
			return fmt.Errorf("v3: task %s is not a settlement card", in.TaskID)
		}
		if status != enum.InProgress || current == nil || *current != in.LeaseID {
			return fmt.Errorf("%w: %s", ErrLeaseLost, in.TaskID)
		}
		if stagePK == nil {
			return fmt.Errorf("v3: settlement card %s belongs to no stage", in.TaskID)
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO attachments (task_id, material_id, role, sort_no, create_time)
			VALUES (?, ?, ?, 0, ?)`, pk, in.MaterialID, enum.Output, in.Now); err != nil {
			return fmt.Errorf("v3: attach settlement output %s: %w", in.TaskID, err)
		}

		// settled_by is the person who dispatched this settlement: the stage own
		// timeline already records it (§8.2), so the result row names the same person
		// instead of the agent that delivered.
		dispatcher, err := lastSettleDispatcherTx(ctx, tx, *stagePK)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_stages
			   SET handoff_md = ?, issues_json = ?, settled_at = ?, settled_by = ?, update_time = ?
			 WHERE id = ?`,
			in.HandoffMD, in.IssuesJSON, in.Now, nullableString(dispatcher), in.Now, *stagePK); err != nil {
			return fmt.Errorf("v3: write settlement of stage %d: %w", *stagePK, err)
		}

		// Delivered means done: the card never enters in_review (§7.7).
		res, err := tx.ExecContext(ctx, `
			UPDATE tasks
			   SET status = ?, lease_id = NULL, lease_until = NULL, worker_id = NULL, update_time = ?
			 WHERE id = ? AND status = ?`,
			enum.Done, in.Now, pk, enum.InProgress)
		if err != nil {
			return fmt.Errorf("v3: close settlement card %s: %w", in.TaskID, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("v3: close settlement card rows: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: %s", ErrLeaseLost, in.TaskID)
		}
		if workerID != nil {
			if _, err := tx.ExecContext(ctx, `
				UPDATE workers
				   SET state = ?, current_task_id = NULL, current_lease_id = NULL, last_seen = ?, update_time = ?
				 WHERE worker_id = ? AND current_task_id = ?`,
				enum.WorkerIdle, in.Now, in.Now, *workerID, pk); err != nil {
				return fmt.Errorf("v3: release worker %s: %w", *workerID, err)
			}
		}
		if err := appendEvent(ctx, tx, pk, enum.EventReported, "", `{"settled":true}`, in.Now); err != nil {
			return err
		}
		return appendStageNoteTx(ctx, tx, *stagePK, stageNote{
			At: in.Now, Action: "settled", By: dispatcher, Settle: in.TaskID,
		})
	})
}

// lastSettleDispatcherTx reads the actor of the stage latest "settle" note: the
// person who dispatched the settlement currently being delivered.
func lastSettleDispatcherTx(ctx context.Context, tx *sql.Tx, stagePK int64) (string, error) {
	notes, err := stageNotesTx(ctx, tx, stagePK)
	if err != nil {
		return "", err
	}
	for i := len(notes) - 1; i >= 0; i-- {
		if notes[i].Action == "settle" {
			return notes[i].By, nil
		}
	}
	return "", nil
}

// nullableString renders "" as SQL NULL: several project_stages columns are
// nullable on purpose (they answer "never happened").
func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

// AdvanceInput is the write model for AdvanceStage (§7.5). Next is the card the
// next stage opens with, rendered by the application layer; it is nil on the last
// stage.
type AdvanceInput struct {
	StageID string
	Actor   string
	Now     string
	Next    *PlatformCard
}

// AdvanceResult answers an advance: the stage that is now done, the stage that
// opened (nil on the last stage) and the orchestration card created for it.
type AdvanceResult struct {
	Stage         ProjectStage
	NextStage     *ProjectStage
	CreatedTaskID string
}

// AdvanceStage completes the open stage and opens the next one, in one
// transaction (§7.5). The conditional UPDATE is the idempotency key (§6.7): two
// concurrent advances both try to move status open -> done, exactly one matches a
// row, and ux_project_stages_open backs it up at the schema level.
func AdvanceStage(ctx context.Context, s *storedb.Store, in AdvanceInput) (AdvanceResult, error) {
	var out AdvanceResult
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		stage, err := loadGateStageTx(ctx, tx, in.StageID)
		if err != nil {
			return err
		}
		// A closed project accepts no gate transition. The guard sits first in the
		// transaction, before any conditional update and before the card of the next
		// stage is written, so a closed project never moves a stage and never gets a
		// card out of a refused advance.
		if stage.projectStatus != enum.ProjectOpen {
			return fmt.Errorf("%w: %s", ErrProjectClosed, stage.projectCode)
		}
		if stage.status != enum.StageOpen {
			return fmt.Errorf("%w: stage %s is %s", ErrStageNotOpen, stage.stageID, stage.status)
		}
		if stage.settledAt == nil || strings.TrimSpace(*stage.settledAt) == "" {
			return fmt.Errorf("%w: stage %s was never settled", ErrSettleRequired, stage.label)
		}
		unfinished, err := openBusinessCardsTx(ctx, tx, stage.pk)
		if err != nil {
			return err
		}
		if len(unfinished) > 0 {
			return &OpenCardsError{StageKey: stage.key, StageLabel: stage.label, TaskIDs: unfinished}
		}
		settled, err := lastSettleCardTx(ctx, tx, stage.pk, enum.Done)
		if err != nil {
			return err
		}

		ok, err := setStageStatusTx(ctx, tx, stage.pk, []enum.StageStatus{enum.StageOpen}, enum.StageDone, in.Now)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: stage %s", ErrStageNotOpen, stage.stageID)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE project_stages SET decided_by = ?, done_at = ? WHERE id = ?`,
			nullableString(in.Actor), in.Now, stage.pk); err != nil {
			return fmt.Errorf("v3: stamp decision on stage %s: %w", stage.stageID, err)
		}

		next, err := stageByOrdinalTx(ctx, tx, stage.projectPK, stage.ordinal+1)
		if err != nil {
			return err
		}
		createdTaskID := ""
		if next != nil {
			if in.Next == nil {
				return fmt.Errorf("v3: advance of stage %s has no card for stage %s", stage.stageID, next.stageID)
			}
			opened, err := setStageStatusTx(ctx, tx, next.pk, []enum.StageStatus{enum.StagePending}, enum.StageOpen, in.Now)
			if err != nil {
				return err
			}
			if !opened {
				return fmt.Errorf("%w: stage %s was not pending", ErrStageNotOpen, next.stageID)
			}
			if err := insertPlatformCardTx(ctx, tx, next.projectPK, next.pk, orchestrateKind, *in.Next, in.Now); err != nil {
				return err
			}
			if err := appendStageNoteTx(ctx, tx, next.pk, stageNote{
				At: in.Now, Action: "opened", By: in.Actor, Task: in.Next.TaskID,
			}); err != nil {
				return err
			}
			createdTaskID = in.Next.TaskID
		}

		if err := appendStageNoteTx(ctx, tx, stage.pk, stageNote{
			At: in.Now, Action: "advance", By: in.Actor, Settle: settled, Task: createdTaskID,
		}); err != nil {
			return err
		}

		if out.Stage, err = GetProjectStage(ctx, tx, stage.stageID); err != nil {
			return err
		}
		if next != nil {
			openedStage, err := GetProjectStage(ctx, tx, next.stageID)
			if err != nil {
				return err
			}
			out.NextStage = &openedStage
		}
		out.CreatedTaskID = createdTaskID
		return nil
	})
	return out, err
}

// RollbackInput is the write model for RollbackStage (§7.6).
type RollbackInput struct {
	TargetStageID string
	Actor         string
	Reason        string
	Now           string
	Card          PlatformCard
}

// RollbackResult answers a rollback: the target stage (now open), the stages that
// were suspended (every downstream stage that had moved) and the card created for
// the target.
type RollbackResult struct {
	Stage         ProjectStage
	Suspended     []ProjectStage
	CreatedTaskID string
}

// RollbackStage re-opens a done stage and pushes every downstream stage that had
// moved back to pending (§7.6).
//
// Every stage the rollback moves (the target and each suspended one) also loses
// its settlement result and its decision marks, in the same transaction (B1): the
// revoked round must not keep answering the advance gate, or the next advance would
// pass the settled check with the handoff of the round the operator just rolled
// back. The revoked settlement card is recorded on the rollback note instead, so
// the round stays traceable through the timeline.
//
// Historical cards are deliberately untouched: the cards of a suspended stage are
// what happened in that stage, and the rollback card lists them for the agent to
// judge. Rollback does not need a settlement: the reason (and the target issue
// list, when it has one) is the whole basis.
func RollbackStage(ctx context.Context, s *storedb.Store, in RollbackInput) (RollbackResult, error) {
	var out RollbackResult
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		target, err := loadGateStageTx(ctx, tx, in.TargetStageID)
		if err != nil {
			return err
		}
		// Same guard as AdvanceStage, for the same reason: a closed project is not
		// reopened behind the operator's back, and a refused rollback leaves no card.
		if target.projectStatus != enum.ProjectOpen {
			return fmt.Errorf("%w: %s", ErrProjectClosed, target.projectCode)
		}
		if target.status != enum.StageDone {
			return fmt.Errorf("%w: stage %s is %s", ErrStageNotDone, target.stageID, target.status)
		}

		// Which downstream stages actually move is decided before the update, so
		// the response and the "suspended" notes name the same rows.
		moved, err := stagesAfterTx(ctx, tx, target.projectPK, target.ordinal,
			enum.StageOpen, enum.StageDone)
		if err != nil {
			return err
		}

		// The settlement card this rollback revokes is the last delivered one of the
		// target. It is read before the marks are cleared, and it is the only record
		// the timeline keeps of the round that just lost its result.
		revoked, err := lastSettleCardTx(ctx, tx, target.pk, enum.Done)
		if err != nil {
			return err
		}

		// Order matters: the downstream stages are pushed back first. Re-opening the
		// target first would put two stages of the project in status open for the
		// duration of that statement, and ux_project_stages_open forbids exactly
		// that. Both steps are in one transaction, so the intermediate state is
		// never observable anyway.
		suspended := make([]int, 0, len(moved))
		for _, stage := range moved {
			pushed, err := setStageStatusTx(ctx, tx, stage.pk,
				[]enum.StageStatus{enum.StageOpen, enum.StageDone}, enum.StagePending, in.Now)
			if err != nil {
				return err
			}
			if !pushed {
				continue
			}
			// A suspended stage goes back to pending without a settlement and
			// without a decision: it will be done a second time, on its own new
			// round, and the old marks would make that round look already decided.
			if err := clearStageSettlementTx(ctx, tx, stage.pk, in.Now); err != nil {
				return err
			}
			if err := appendStageNoteTx(ctx, tx, stage.pk, stageNote{
				At: in.Now, Action: "suspended", By: in.Actor,
				From: target.label, FromKey: target.key,
			}); err != nil {
				return err
			}
			suspended = append(suspended, stage.ordinal)
		}

		ok, err := setStageStatusTx(ctx, tx, target.pk, []enum.StageStatus{enum.StageDone}, enum.StageOpen, in.Now)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: stage %s", ErrStageNotDone, target.stageID)
		}
		if err := clearStageSettlementTx(ctx, tx, target.pk, in.Now); err != nil {
			return err
		}

		if err := insertPlatformCardTx(ctx, tx, target.projectPK, target.pk, orchestrateKind, in.Card, in.Now); err != nil {
			return err
		}
		if err := appendStageNoteTx(ctx, tx, target.pk, stageNote{
			At: in.Now, Action: "rollback", By: in.Actor, Reason: in.Reason,
			Settle: revoked, Task: in.Card.TaskID, Suspended: suspended,
		}); err != nil {
			return err
		}

		if out.Stage, err = GetProjectStage(ctx, tx, target.stageID); err != nil {
			return err
		}
		for _, stage := range moved {
			current, err := GetProjectStage(ctx, tx, stage.stageID)
			if err != nil {
				return err
			}
			out.Suspended = append(out.Suspended, current)
		}
		out.CreatedTaskID = in.Card.TaskID
		return nil
	})
	return out, err
}

// stageByOrdinalTx loads one stage of a project by its ordinal (nil when the
// project has no such stage).
func stageByOrdinalTx(ctx context.Context, tx *sql.Tx, projectPK int64, ordinal int) (*gateStage, error) {
	stages, err := stagesTx(ctx, tx,
		` WHERE ps.project_id = ? AND ps.ordinal = ?`, projectPK, ordinal)
	if err != nil {
		return nil, err
	}
	if len(stages) == 0 {
		return nil, nil
	}
	return &stages[0], nil
}

// stagesAfterTx lists the stages of a project after one ordinal, in one of the
// given states.
func stagesAfterTx(ctx context.Context, tx *sql.Tx, projectPK int64, ordinal int,
	statuses ...enum.StageStatus) ([]gateStage, error) {
	args := []any{projectPK, ordinal}
	filter := ""
	if len(statuses) > 0 {
		filter = ` AND ps.status IN (` + strings.TrimSuffix(strings.Repeat("?,", len(statuses)), ",") + `)`
		for _, status := range statuses {
			args = append(args, int(status))
		}
	}
	return stagesTx(ctx, tx,
		` WHERE ps.project_id = ? AND ps.ordinal > ?`+filter+` ORDER BY ps.ordinal ASC`, args...)
}

// stagesTx is the one gate-stage query shape: the columns loadGateStageTx needs,
// with a caller-supplied WHERE clause.
func stagesTx(ctx context.Context, tx *sql.Tx, where string, args ...any) ([]gateStage, error) {
	rows, err := tx.QueryContext(ctx, stageGateSelect+where, args...)
	if err != nil {
		return nil, fmt.Errorf("v3: list stages: %w", err)
	}
	defer rows.Close()
	var out []gateStage
	for rows.Next() {
		var stage gateStage
		if err := rows.Scan(&stage.pk, &stage.stageID, &stage.projectPK, &stage.projectCode, &stage.projectStatus,
			&stage.key, &stage.label, &stage.ordinal, &stage.status,
			&stage.settledAt, &stage.issuesJSON, &stage.kindsJSON); err != nil {
			return nil, fmt.Errorf("v3: scan stage: %w", err)
		}
		out = append(out, stage)
	}
	return out, rows.Err()
}
