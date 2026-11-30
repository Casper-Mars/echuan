package v3

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// Platform task kinds (tech design §4.3).
//
// They are the platform's own work cards — 编排 (orchestrate) and 结算 (settle).
// The stage read model needs their ids for two things: excluding them from the
// business-card counters (§7.8) and finding a stage's settlement cards (§6.3).
// The enum constants and the write paths land with the platform-task card; until
// then these two stay local, so no business code has to spell a bare number.
const (
	orchestrateKind enum.TaskKind = 5
	settleKind      enum.TaskKind = 6
)

// activeStatuses are the non-terminal task states: a card in one of these still
// counts as "unfinished" (§7.8).
var activeStatuses = []enum.TaskStatus{
	enum.Pending, enum.Ready, enum.InProgress, enum.InReview,
}

// projectStageSelect reads one stage row together with the four fields the DTO
// needs but the table must not store (§6.3):
//
//   - open_tasks / done_tasks count the stage's *business* cards, so the platform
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

// ListProjectStages lists one project's stages in execution order (ordinal).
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

// GetProjectStage loads one stage by its business id (`ps_...`).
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

// stageOpenedNote is one entry of project_stages.notes_json (§8.2).
//
// Only the fields this write path knows are spelled out; the transaction that
// opens the stage writes the "opened" entry, and the orchestration card the
// stage opens with adds its `task` — that half belongs to the platform-task
// work, so the key is simply absent here.
type stageOpenedNote struct {
	At     string `json:"at"`
	Action string `json:"action"`
	By     string `json:"by"`
}

// insertProjectStagesTx writes the stage rows of a new project (§7.1).
//
// The first stage opens and the rest wait; the caller's transaction also holds
// the project insert, so a half-materialised project can never be committed.
func insertProjectStagesTx(ctx context.Context, tx *sql.Tx, projectPK int64, stages []NewStage, actor, now string) error {
	for i, stage := range stages {
		kindIDs := stage.KindIDs
		if kindIDs == nil {
			kindIDs = []int{}
		}
		kindsJSON, err := json.Marshal(kindIDs)
		if err != nil {
			return fmt.Errorf("v3: encode kinds of stage %s: %w", stage.Key, err)
		}

		status := enum.StagePending
		notesJSON := "[]"
		if i == 0 {
			status = enum.StageOpen
			note, err := json.Marshal(stageOpenedNote{At: now, Action: "opened", By: actor})
			if err != nil {
				return fmt.Errorf("v3: encode opened note of stage %s: %w", stage.Key, err)
			}
			notesJSON = "[" + string(note) + "]"
		}

		if _, err := tx.ExecContext(ctx, `
			INSERT INTO project_stages (stage_id, project_id, flow_stage_id, stage_key, stage_label,
			                            ordinal, status, kinds_json, notes_json, create_time, update_time)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			stage.StageID, projectPK, stage.FlowStageID, stage.Key, stage.Label,
			i+1, status, string(kindsJSON), notesJSON, now, now); err != nil {
			if isUniqueViolation(err) {
				return fmt.Errorf("%w: stage %s of project %d: %v", storedb.ErrUniqueViolation, stage.Key, projectPK, err)
			}
			return fmt.Errorf("v3: insert stage %s: %w", stage.Key, err)
		}
	}
	return nil
}

// StageKinds decodes kinds_json into the whitelist ids.
func (s ProjectStage) StageKinds() ([]int, error) {
	var ids []int
	if strings.TrimSpace(s.KindsJSON) == "" {
		return ids, nil
	}
	if err := json.Unmarshal([]byte(s.KindsJSON), &ids); err != nil {
		return nil, fmt.Errorf("v3: decode kinds of stage %s: %w", s.StageID, err)
	}
	return ids, nil
}
