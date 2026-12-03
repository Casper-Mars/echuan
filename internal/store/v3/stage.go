package v3

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// Platform task kinds (tech design §4.3): 编排 (orchestrate) and 结算 (settle).
//
// The stage read model needs their ids for two things: excluding them from the
// business-card counters (§7.8) and finding a stage settlement cards (§6.3).
// The constants live in the enum package, which is the single source of truth for
// every persisted enumeration; the write paths that create such tasks live in
// gate.go and share these two names.
const (
	orchestrateKind = enum.Orchestrate
	settleKind      = enum.Settle
)

// activeStatuses are the non-terminal task states: a card in one of these still
// counts as "unfinished" (§7.8).
var activeStatuses = []enum.TaskStatus{
	enum.Pending, enum.Ready, enum.InProgress, enum.InReview,
}

// projectStageSelect reads one stage row together with the four fields the DTO
// needs but the table must not store (§6.3):
//
//   - open_tasks / done_tasks count the stage business cards, so the platform
//     cards never block a stage (§7.8);
//   - settling_task_id is the unsettled settlement card ("settlement is running"),
//     last_settle_task_id the most recently delivered one.
//
// The counts are subqueries rather than joins so that one stage always answers
// exactly one row: a stage with no cards still answers 0, not NULL.
var projectStageSelect = fmt.Sprintf(`ps.id, ps.stage_id, ps.project_id, ps.flow_stage_id, ps.stage_key,
	ps.stage_label, ps.ordinal, ps.status, ps.kinds_json, ps.handoff_md, ps.issues_json,
	ps.settled_at, ps.settled_by, ps.notes_json, ps.decided_by, ps.done_at,
	ps.create_time, ps.update_time, p.project_id AS project_code,
	(SELECT COUNT(*) FROM tasks t
	  WHERE t.project_stage_id = ps.id AND t.kind NOT IN (%d, %d)
	    AND t.status IN (%d, %d, %d, %d)) AS open_tasks,
	(SELECT COUNT(*) FROM tasks t
	  WHERE t.project_stage_id = ps.id AND t.kind NOT IN (%d, %d)
	    AND t.status = %d) AS done_tasks,
	(SELECT t.task_id FROM tasks t
	  WHERE t.project_stage_id = ps.id AND t.kind = %d
	    AND t.status IN (%d, %d, %d, %d)
	  ORDER BY t.id DESC LIMIT 1) AS settling_task_id,
	(SELECT t.task_id FROM tasks t
	  WHERE t.project_stage_id = ps.id AND t.kind = %d AND t.status = %d
	  ORDER BY t.id DESC LIMIT 1) AS last_settle_task_id`,
	int(orchestrateKind), int(settleKind),
	int(activeStatuses[0]), int(activeStatuses[1]), int(activeStatuses[2]), int(activeStatuses[3]),
	int(orchestrateKind), int(settleKind),
	int(enum.Done),
	int(settleKind),
	int(activeStatuses[0]), int(activeStatuses[1]), int(activeStatuses[2]), int(activeStatuses[3]),
	int(settleKind), int(enum.Done))

const projectStageFrom = ` FROM project_stages ps JOIN projects p ON p.id = ps.project_id`

// ListProjectStages lists one project stages in execution order (ordinal).
func ListProjectStages(ctx context.Context, q storedb.Querier, projectID string) ([]ProjectStage, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: empty project id", ErrProjectNotFound)
	}
	stages, err := storedb.All[ProjectStage](ctx, q,
		`SELECT `+projectStageSelect+projectStageFrom+` WHERE p.project_id = ? ORDER BY ps.ordinal ASC`,
		projectID)
	if err != nil {
		return nil, fmt.Errorf("v3: list stages of %s: %w", projectID, err)
	}
	return stages, nil
}

// GetProjectStage loads one stage by its business id (ps_...).
func GetProjectStage(ctx context.Context, q storedb.Querier, stageID string) (ProjectStage, error) {
	stages, err := storedb.All[ProjectStage](ctx, q,
		`SELECT `+projectStageSelect+projectStageFrom+` WHERE ps.stage_id = ?`, stageID)
	if err != nil {
		return ProjectStage{}, fmt.Errorf("v3: get stage %s: %w", stageID, err)
	}
	if len(stages) == 0 {
		return ProjectStage{}, fmt.Errorf("%w: %s", ErrStageNotFound, stageID)
	}
	return stages[0], nil
}

// stageNote is one entry of project_stages.notes_json (§8.2).
//
// The fields are omitempty so one struct carries every action: the timeline is
// read by humans and by the client, and an empty key would say "this action has no
// task" where the truth is "this action is not about a task".
type stageNote struct {
	At      string `json:"at"`
	Action  string `json:"action"`
	By      string `json:"by,omitempty"`
	Task    string `json:"task,omitempty"`
	Settle  string `json:"settle,omitempty"`
	Reason  string `json:"reason,omitempty"`
	From    string `json:"from,omitempty"`
	FromKey string `json:"from_key,omitempty"`
	// Source says who dispatched this settlement (issue #250 §3.4): "auto" for
	// the platform, "manual" for a human click. It is written on "settle" notes
	// only; a note without it predates the field, which means a human clicked.
	Source string `json:"source,omitempty"`
	// Suspended lists the ordinals of the downstream stages a rollback pushed
	// back to pending.
	Suspended []int `json:"suspended,omitempty"`
}

// stageNotesTx decodes one stage timeline.
func stageNotesTx(ctx context.Context, tx *sql.Tx, stagePK int64) ([]stageNote, error) {
	var raw string
	if err := tx.QueryRowContext(ctx,
		`SELECT notes_json FROM project_stages WHERE id = ?`, stagePK).Scan(&raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("%w: stage row %d", ErrStageNotFound, stagePK)
		}
		return nil, fmt.Errorf("v3: read notes of stage %d: %w", stagePK, err)
	}
	notes := []stageNote{}
	if strings.TrimSpace(raw) == "" {
		return notes, nil
	}
	if err := json.Unmarshal([]byte(raw), &notes); err != nil {
		return nil, fmt.Errorf("v3: decode notes of stage %d: %w", stagePK, err)
	}
	return notes, nil
}

// appendStageNoteTx appends one entry to the stage timeline. The array is
// append-only (§8.1): entries are never rewritten, so the read/modify/write below
// only ever adds at the end.
func appendStageNoteTx(ctx context.Context, tx *sql.Tx, stagePK int64, note stageNote) error {
	notes, err := stageNotesTx(ctx, tx, stagePK)
	if err != nil {
		return err
	}
	notes = append(notes, note)
	raw, err := json.Marshal(notes)
	if err != nil {
		return fmt.Errorf("v3: encode stage notes of %d: %w", stagePK, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE project_stages SET notes_json = ? WHERE id = ?`, string(raw), stagePK); err != nil {
		return fmt.Errorf("v3: write stage notes of %d: %w", stagePK, err)
	}
	return nil
}

// insertProjectStagesTx writes the stage rows of a new project (§7.1).
//
// The rows are the sequence the caller asked for, not necessarily every configured
// stage: a project created with start_stage = the Nth stage materialises N..M and
// keeps the configured ordinals (issue #209 A-3), so the row count is M-N+1 while
// the ordinal set is {N..M}. The first row of the slice opens and the rest wait;
// the caller transaction also holds the project insert, so a half-materialised
// project can never be committed. When the caller supplies the opening card, it is
// created in the same transaction: "the first stage is open" and "it has its
// orchestration card" are one fact (§7.3).
func insertProjectStagesTx(ctx context.Context, tx *sql.Tx, projectPK int64,
	stages []NewStage, openCard *PlatformCard, actor, now string) error {
	var firstStagePK int64
	for i, stage := range stages {
		kindIDs := stage.KindIDs
		if kindIDs == nil {
			kindIDs = []int{}
		}
		kindsJSON, err := json.Marshal(kindIDs)
		if err != nil {
			return fmt.Errorf("v3: encode kinds of stage %s: %w", stage.Key, err)
		}

		// The ordinal comes from the caller (configured position), never from the
		// slice index: a suffix keeps its configured numbers (issue #209 A-3).
		if stage.Ordinal < 1 {
			return fmt.Errorf("v3: stage %s of project %d has ordinal %d, want >= 1",
				stage.Key, projectPK, stage.Ordinal)
		}

		status := enum.StagePending
		if i == 0 {
			status = enum.StageOpen
		}

		res, err := tx.ExecContext(ctx, `
			INSERT INTO project_stages (stage_id, project_id, flow_stage_id, stage_key, stage_label,
			                            ordinal, status, kinds_json, notes_json, create_time, update_time)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, '[]', ?, ?)`,
			stage.StageID, projectPK, stage.FlowStageID, stage.Key, stage.Label,
			stage.Ordinal, int(status), string(kindsJSON), now, now)
		if err != nil {
			if isUniqueViolation(err) {
				return fmt.Errorf("%w: stage %s of project %d: %v", storedb.ErrUniqueViolation, stage.Key, projectPK, err)
			}
			return fmt.Errorf("v3: insert stage %s: %w", stage.Key, err)
		}
		if i == 0 {
			pk, err := res.LastInsertId()
			if err != nil {
				return fmt.Errorf("v3: stage id: %w", err)
			}
			firstStagePK = pk
		}
	}

	if firstStagePK == 0 {
		return nil
	}
	opened := stageNote{At: now, Action: "opened", By: actor}
	if openCard != nil {
		if err := insertPlatformCardTx(ctx, tx, projectPK, firstStagePK, orchestrateKind, *openCard, now); err != nil {
			return err
		}
		opened.Task = openCard.TaskID
	}
	return appendStageNoteTx(ctx, tx, firstStagePK, opened)
}

// decodeKinds decodes a whitelist snapshot. An empty column answers an empty
// slice: a stage that accepts nothing is a configuration fact, not an error.
func decodeKinds(raw, stageID string) ([]int, error) {
	ids := []int{}
	if strings.TrimSpace(raw) == "" {
		return ids, nil
	}
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("v3: decode kinds of stage %s: %w", stageID, err)
	}
	return ids, nil
}

// StageKinds decodes kinds_json into the whitelist ids.
func (s ProjectStage) StageKinds() ([]int, error) {
	return decodeKinds(s.KindsJSON, s.StageID)
}
