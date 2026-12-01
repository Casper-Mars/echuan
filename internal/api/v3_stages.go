package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Casper-Mars/echuan/internal/app"
	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// GET /v1/stages — the stage read model (tech design §6.1 / §6.3).
//
// There is deliberately no "current stage" field: exactly one row of a project
// answers status = open, and the client picks that one. The two derived ids
// (settling_task_id / last_settle_task_id) are served because a client that had
// to reverse engineer them from the notes timeline would guess wrong the moment
// a settlement fails and is re-dispatched.

// v3StageKind is one entry of a stage's whitelist snapshot.
type v3StageKind struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Material string `json:"material"`
}

// v3StageResponse is one stage row as the API serves it.
type v3StageResponse struct {
	StageID   string           `json:"stage_id"`
	Key       string           `json:"key"`
	Label     string           `json:"label"`
	Ordinal   int              `json:"ordinal"`
	Status    enum.StageStatus `json:"status"`
	Kinds     []v3StageKind    `json:"kinds"`
	HandoffMD string           `json:"handoff_md"`
	// Issues is issues_json expanded: the settlement result's problem list, one
	// object per entry (`{"stage":…,"detail":…}` by contract, §7.4). It is passed
	// through verbatim so a client never sees a shape the API invented.
	Issues []json.RawMessage `json:"issues"`
	// SettledAt / SettledBy / DecidedBy / DoneAt drive the button states: advancing
	// requires a non-empty settled_at (§7.5).
	SettledAt *string `json:"settled_at"`
	SettledBy *string `json:"settled_by"`
	DecidedBy *string `json:"decided_by"`
	DoneAt    *string `json:"done_at"`
	// OpenTasks / DoneTasks count this stage's business cards only.
	OpenTasks int `json:"open_tasks"`
	DoneTasks int `json:"done_tasks"`
	// Notes is notes_json expanded: the append-only stage timeline (§8.2).
	Notes            []json.RawMessage `json:"notes"`
	SettlingTaskID   *string           `json:"settling_task_id"`
	LastSettleTaskID *string           `json:"last_settle_task_id"`
}

type v3StageListResponse struct {
	Items []v3StageResponse `json:"items"`
	// StageTotal is the number of stages the running flow configures (M). It is
	// the denominator of "第 x / y 段": a project created with start_stage = the
	// Nth stage has M-N+1 rows but still belongs to an M-stage sequence (§5.2).
	// Clients must not use len(items) as the total any more.
	StageTotal int `json:"stage_total"`
}

func (h *v3Handler) stageDTO(stage storev3.ProjectStage) v3StageResponse {
	return v3StageResponse{
		StageID:          stage.StageID,
		Key:              stage.Key,
		Label:            stage.Label,
		Ordinal:          stage.Ordinal,
		Status:           stage.Status,
		Kinds:            h.stageKinds(stage),
		HandoffMD:        stage.HandoffMD,
		Issues:           decodeJSONArray(stage.IssuesJSON),
		SettledAt:        stage.SettledAt,
		SettledBy:        stage.SettledBy,
		DecidedBy:        stage.DecidedBy,
		DoneAt:           stage.DoneAt,
		OpenTasks:        stage.OpenTasks,
		DoneTasks:        stage.DoneTasks,
		Notes:            decodeJSONArray(stage.NotesJSON),
		SettlingTaskID:   stage.SettlingTaskID,
		LastSettleTaskID: stage.LastSettleTaskID,
	}
}

// stageKinds renders the whitelist snapshot with the labels of the running flow.
// An id the flow no longer knows keeps its id and renders as "kind(<id>)", the
// same fallback a task uses: a stage row outlives the configuration it was
// created under.
func (h *v3Handler) stageKinds(stage storev3.ProjectStage) []v3StageKind {
	ids, err := stage.StageKinds()
	out := make([]v3StageKind, 0, len(ids))
	if err != nil {
		return out
	}
	for _, id := range ids {
		name, label, material := h.stageNames(enum.TaskKind(id))
		out = append(out, v3StageKind{ID: id, Name: name, Label: label, Material: material})
	}
	return out
}

// decodeJSONArray expands a JSON array column into raw entries. A column that is
// not a JSON array (a hand-edited row) answers an empty list rather than
// failing the whole stage: the read side must never 500 on stored audit data.
func decodeJSONArray(raw string) []json.RawMessage {
	out := []json.RawMessage{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return []json.RawMessage{}
	}
	return out
}

// listOrGetStage answers GET /v1/stages?id=<stage_id> and
// GET /v1/stages?project_id=<project_id>.
func (h *v3Handler) listOrGetStage(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	if id := strings.TrimSpace(query.Get("id")); id != "" {
		stage, err := h.projects.GetStage(r.Context(), id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, h.stageDTO(stage))
		return
	}

	projectID := strings.TrimSpace(query.Get("project_id"))
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument",
			"id or project_id is required",
			[]ErrorDetail{{Field: "id", Reason: "one of id / project_id must be given"}})
		return
	}
	stages, err := h.projects.ListStages(r.Context(), projectID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]v3StageResponse, 0, len(stages))
	for _, stage := range stages {
		items = append(items, h.stageDTO(stage))
	}
	writeJSON(w, http.StatusOK, v3StageListResponse{Items: items, StageTotal: h.projects.StageTotal()})
}

// ── stage actions (§6.1) ────────────────────────────────────────────────
//
// The three write paths of the stage gate. None of them takes a verdict on a
// settlement card: the settlement result is already on the stage row, and these
// are the human decisions that read it.

type v3SettleRequest struct {
	StageID string `json:"stage_id"`
	Actor   string `json:"actor"`
}

type v3SettleResponse struct {
	SettleTaskID string `json:"settle_task_id"`
	// Reused is true when a settlement was already running: the answer is that
	// card, not a new one (§6.7).
	Reused bool `json:"reused"`
}

// settleStage answers POST /v1/stages/settle: dispatch (or re-dispatch) the
// settlement card of one stage. 201 for a new card, 200 when the running one is
// reused — the client learns from the code that nothing new was created.
func (h *v3Handler) settleStage(w http.ResponseWriter, r *http.Request) {
	var body v3SettleRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	result, err := h.tasks.SettleStage(r.Context(), body.StageID, body.Actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if result.Reused {
		status = http.StatusOK
	}
	writeJSON(w, status, v3SettleResponse{SettleTaskID: result.TaskID, Reused: result.Reused})
}

type v3AdvanceRequest struct {
	StageID string `json:"stage_id"`
	Actor   string `json:"actor"`
}

type v3AdvanceResponse struct {
	Stage v3StageResponse `json:"stage"`
	// NextStage is null on the last stage: the project stays open without an open
	// stage, and creating a task answers 409 no_open_stage (§7.10).
	NextStage     *v3StageResponse `json:"next_stage"`
	CreatedTaskID string           `json:"created_task_id"`
}

// advanceStage answers POST /v1/stages/advance: complete the open stage and open
// the next one, creating its orchestration card in the same transaction.
func (h *v3Handler) advanceStage(w http.ResponseWriter, r *http.Request) {
	var body v3AdvanceRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	result, err := h.tasks.AdvanceStage(r.Context(), body.StageID, body.Actor)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response := v3AdvanceResponse{
		Stage:         h.stageDTO(result.Stage),
		CreatedTaskID: result.CreatedTaskID,
	}
	if result.NextStage != nil {
		next := h.stageDTO(*result.NextStage)
		response.NextStage = &next
	}
	writeJSON(w, http.StatusOK, response)
}

type v3RollbackRequest struct {
	TargetStageID string `json:"target_stage_id"`
	Actor         string `json:"actor"`
	Reason        string `json:"reason"`
}

type v3RollbackResponse struct {
	Stage v3StageResponse `json:"stage"`
	// Suspended lists every downstream stage that had moved, in ordinal order.
	Suspended     []v3StageResponse `json:"suspended"`
	CreatedTaskID string            `json:"created_task_id"`
}

// rollbackStage answers POST /v1/stages/rollback: re-open a done stage and put
// every downstream stage that had moved back to pending.
func (h *v3Handler) rollbackStage(w http.ResponseWriter, r *http.Request) {
	var body v3RollbackRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	result, err := h.tasks.RollbackStage(r.Context(), body.TargetStageID, body.Actor, body.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	response := v3RollbackResponse{
		Stage:         h.stageDTO(result.Stage),
		CreatedTaskID: result.CreatedTaskID,
		Suspended:     make([]v3StageResponse, 0, len(result.Suspended)),
	}
	for _, stage := range result.Suspended {
		response.Suspended = append(response.Suspended, h.stageDTO(stage))
	}
	writeJSON(w, http.StatusOK, response)
}

// MaterialBodyReader adapts the material service to the reader the V3 settlement
// path needs: the delivery body is a material, and the gate parses it as JSON
// (§7.4 step 3). The reader is bounded by material_max_bytes because Download
// refuses anything larger.
func MaterialBodyReader(materials *app.MaterialService) appv3.MaterialBodyFunc {
	return func(ctx context.Context, materialID string) ([]byte, error) {
		download, err := materials.Download(ctx, materialID)
		if err != nil {
			return nil, err
		}
		defer download.Content.Close()
		return io.ReadAll(download.Content)
	}
}
