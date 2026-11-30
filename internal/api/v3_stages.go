package api

import (
	"encoding/json"
	"net/http"
	"strings"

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
	writeJSON(w, http.StatusOK, v3StageListResponse{Items: items})
}
