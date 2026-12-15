package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Casper-Mars/echuan/internal/app"
	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/material"
	"github.com/Casper-Mars/echuan/internal/platform"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

type v3Handler struct {
	projects  *appv3.ProjectService
	tasks     *appv3.Service
	workers   *appv3.WorkerService
	materials *app.MaterialService
	logger    *slog.Logger
	// flow is the process-wide snapshot, read from the task service so the
	// engine and the HTTP projection can never disagree about the stage table
	// (GET /v1/flow, kind/kind_id/kind_label). It is never a second copy of the
	// configuration.
	flow platform.FlowConfig
}

func newV3Handler(services V3Services, logger *slog.Logger) *v3Handler {
	flow := platform.DefaultFlowProfile()
	if services.Tasks != nil {
		flow = services.Tasks.Flow()
	}
	return &v3Handler{
		projects:  services.Projects,
		tasks:     services.Tasks,
		workers:   services.Workers,
		materials: services.Materials,
		logger:    logger,
		flow:      flow,
	}
}

// ── responses ───────────────────────────────────────────────────────────

type v3ProjectResponse struct {
	ProjectID  string             `json:"project_id"`
	ProductID  string             `json:"product_id"`
	SeqNo      int                `json:"seq_no"`
	Name       string             `json:"name"`
	ContextMD  string             `json:"context_md"`
	Status     enum.ProjectStatus `json:"status"`
	CreateTime string             `json:"create_time"`
	UpdateTime string             `json:"update_time"`
	ClosedAt   *string            `json:"closed_at,omitempty"`
}

type v3ProjectListResponse struct {
	Items       []v3ProjectResponse `json:"items"`
	NextAfterID int64               `json:"next_after_id"`
}

func v3ProjectDTO(p storev3.Project) v3ProjectResponse {
	return v3ProjectResponse{
		ProjectID:  p.ProjectID,
		ProductID:  p.ProductCode,
		SeqNo:      p.SeqNo,
		Name:       p.Name,
		ContextMD:  p.ContextMD,
		Status:     p.Status,
		CreateTime: p.CreateTime,
		UpdateTime: p.UpdateTime,
		ClosedAt:   p.ClosedAt,
	}
}

// v3TaskResponse is the task wire shape. The kind triple is what §7.4 asks for:
//
//   - kind is the stage name (the public identifier every client already used:
//     the built-in names are unchanged, a configured stage contributes its name);
//   - kind_id is the integer stored in tasks.kind;
//   - kind_label is the display name (label, falling back to name);
//   - material_kind is the stage's deliverable category.
//
// A card whose kind the configuration no longer has answers kind =
// kind_label = "kind(<id>)" and an empty material_kind instead of failing the
// page: history outlives the flow it was created under (§7.4, AC10).
type v3TaskResponse struct {
	TaskID        string          `json:"task_id"`
	ProjectID     string          `json:"project_id"`
	ParentTaskID  *string         `json:"parent_task_id,omitempty"`
	Kind          string          `json:"kind"`
	KindID        int             `json:"kind_id"`
	KindLabel     string          `json:"kind_label"`
	MaterialKind  string          `json:"material_kind"`
	Title         string          `json:"title"`
	DescriptionMD string          `json:"description_md"`
	ContextMD     string          `json:"context_md"`
	Priority      int             `json:"priority"`
	Status        enum.TaskStatus `json:"status"`
	Attempt       int             `json:"attempt"`
	MaxAttempts   int             `json:"max_attempts"`
	LeaseID       *string         `json:"lease_id,omitempty"`
	LeaseUntil    *string         `json:"lease_until,omitempty"`
	WorkerID      *string         `json:"worker_id,omitempty"`
	// WorkerName is the live name of the node holding the lease (ADR-0005 §1.1,
	// tech design §3.4 / §3.5). It follows worker_id — the lease lifecycle stays
	// the only thing that adds or clears both — and it is a follower, never a
	// snapshot: the value is read through the LEFT JOIN on every request, so a
	// node that renames itself and heartbeats again shows the new name on the
	// next read of the very same card, without being re-claimed.
	//
	// omitempty is what keeps the three states apart at the JSON level:
	//
	//   - no holder (unclaimed, or delivered / failed / cancelled, where the
	//     lease takes worker_id with it): neither key appears;
	//   - a holder that reported no name, or an empty one: worker_id appears and
	//     worker_name appears as "" — an empty name is a value, not a missing key,
	//     so the client can tell "unnamed node" from "no node";
	//   - a holder whose registry row retention already removed: worker_id still
	//     appears, worker_name does not (the join yields NULL) and the card keeps
	//     reading 200 — a pruned node must not break a lease.
	WorkerName *string `json:"worker_name,omitempty"`
	Reason     *string `json:"reason,omitempty"`
	CreateTime string  `json:"create_time"`
	UpdateTime string  `json:"update_time"`
	// ProjectStageID / StageKey / StageLabel are the stage a card belongs to
	// (§6.3). project_stage_id is the stage's business id (`ps_...`), i.e. the
	// value `GET /v1/stages?id=` takes. A card without a stage (written before the
	// stage layer, §4.5) answers null / empty instead of being hidden.
	ProjectStageID *string `json:"project_stage_id"`
	StageKey       *string `json:"stage_key"`
	StageLabel     *string `json:"stage_label"`
	// ReviewRequired is the derived review switch of this card's task type
	// (tech design §5.3): true when a delivery waits in in_review for a human,
	// false when the kind is configured skipReview and the delivery closes the
	// card as done. It is derived from the running flow on every read — never
	// stored — so flipping the configuration also flips it for historical cards.
	// The UI uses it for exactly one thing: rendering 「交付即完结」 on a done
	// card instead of pretending done and reviewed are the same thing.
	ReviewRequired bool `json:"review_required"`
}

func (h *v3Handler) taskDTO(t storev3.Task) v3TaskResponse {
	name, label, material := h.stageNames(t.Kind)
	return v3TaskResponse{
		TaskID:         t.TaskID,
		ProjectID:      t.ProjectCode,
		ParentTaskID:   t.ParentCode,
		Kind:           name,
		KindID:         int(t.Kind),
		KindLabel:      label,
		MaterialKind:   material,
		Title:          t.Title,
		DescriptionMD:  t.DescriptionMD,
		ContextMD:      t.ContextMD,
		Priority:       t.Priority,
		Status:         t.Status,
		Attempt:        t.Attempt,
		MaxAttempts:    t.MaxAttempts,
		LeaseID:        t.LeaseID,
		LeaseUntil:     t.LeaseUntil,
		WorkerID:       t.WorkerID,
		WorkerName:     t.WorkerName,
		Reason:         t.Reason,
		CreateTime:     t.CreateTime,
		UpdateTime:     t.UpdateTime,
		ProjectStageID: t.ProjectStage,
		StageKey:       t.StageKey,
		StageLabel:     t.StageLabel,
		// §5.3: review_required is !skipReview(kind), read from the one flow
		// snapshot the process loaded. An id the configuration no longer has
		// answers true (reviewed): a historical card must never silently claim it
		// was delivered-and-closed.
		ReviewRequired: !h.flow.SkipReview(int(t.Kind)),
	}
}

type v3TaskListResponse struct {
	Items []v3TaskResponse `json:"items"`
}

type v3WorkerResponse struct {
	WorkerID string `json:"worker_id"`
	// WorkerName 是节点最近一次心跳上报的名称，与 metadata 平级的独立字段
	// （ADR-0005 §1.1，tech design §3.3）。不带 omitempty：未命名节点给 ""，
	// 「缺键」与「空串」必须分得开，列表每一项、详情每一个对象都有这个键。
	// 值原样搬运 workers.worker_name：接口层不截断、不折叠、不 trim——清洗只
	// 发生在心跳写入的 service 层（§3.2），所以一个 40 码点的名字、带换行或
	// 制表符的名字都按存储原值返回。
	//
	// 声明只此一处：详情继承 v3WorkerResponse，不在 v3WorkerDetailResponse 里
	// 重复声明（重复会走 shadowing，两处容易悄悄漂移，与 metadata 同一条约定）。
	WorkerName string           `json:"worker_name"`
	Kinds      []string         `json:"kinds"`
	State      enum.WorkerState `json:"state"`
	// CurrentTaskID 是数据库自增行 id（历史字段，保留给潜在消费者）。
	CurrentTaskID *int64 `json:"current_task_id,omitempty"`
	// CurrentWorkItemID 是任务业务标识（`t_...`），与旧版 /v1/workers、
	// 任务响应与 claim 信封同一口径；空闲节点为 null（不用 omitempty，
	// 前端契约是 `string | null`，null 与缺省要分得开）。
	CurrentWorkItemID *string `json:"current_work_item_id"`
	CurrentLeaseID    *string `json:"current_lease_id,omitempty"`
	LastSeen          string  `json:"last_seen"`
	// Presence 是服务端按 `last_seen + worker_ttl` 推导的在线态，取值
	// `active` / `offline`（domain.Presence）。客户端不再用自己的常量猜
	// 过期；同一个 last_seen 在列表与详情里得到同一个值（AC5）。
	Presence string `json:"presence"`
	// Metadata 是最近一次心跳上报的 metadata 原文。不带 omitempty：列表每一项
	// 一定有这个键，心跳没报过 metadata 的行给 `{}` 而不是缺键（issue #249）。
	// 取值只经过 workerMetadata，与详情同源，因此同一行两处逐字节相等。
	Metadata json.RawMessage `json:"metadata"`
}

type v3WorkerListResponse struct {
	Items []v3WorkerResponse `json:"items"`
}

// v3WorkerDetailResponse is the "?id=" form: the whole listing shape plus the
// operators' fields — 详情 ⊇ 列表 (需求 §3.7), so a client never has to stitch
// two shapes together.
//
// The two historical pointer fields are restated without omitempty: the detail
// contract is "every field is present", so an idle worker answers null instead
// of dropping the key. encoding/json prefers the shallower declaration, so the
// embedded copies are shadowed rather than duplicated.
//
// metadata is deliberately NOT restated here: it is declared once on
// v3WorkerResponse, so list and detail cannot drift apart (issue #249). Two
// declarations would compile fine and quietly depend on shadowing rules.
type v3WorkerDetailResponse struct {
	v3WorkerResponse
	CurrentTaskID       *int64  `json:"current_task_id"`
	CurrentLeaseID      *string `json:"current_lease_id"`
	FirstSeen           string  `json:"first_seen"`
	HeartbeatIntervalMS int64   `json:"heartbeat_interval_ms"`
	LeaseTTLSeconds     int64   `json:"lease_ttl_seconds"`
}

type v3EventResponse struct {
	ID         int64      `json:"id"`
	Event      enum.Event `json:"event"`
	Actor      *string    `json:"actor,omitempty"`
	DetailJSON string     `json:"detail_json"`
	CreateTime string     `json:"create_time"`
}

type v3EventListResponse struct {
	Items []v3EventResponse `json:"items"`
}

type v3DecisionResponse struct {
	ID         int64         `json:"id"`
	TaskID     string        `json:"task_id"`
	Gate       enum.TaskKind `json:"gate"`
	MaterialID *int64        `json:"material_id,omitempty"`
	Decision   enum.Decision `json:"decision"`
	DecidedBy  string        `json:"decided_by"`
	Reason     *string       `json:"reason,omitempty"`
	CreateTime string        `json:"create_time"`
}

type v3DecisionListResponse struct {
	Items []v3DecisionResponse `json:"items"`
}

// ── errors ──────────────────────────────────────────────────────────────

func (h *v3Handler) fail(w http.ResponseWriter, r *http.Request, err error) {
	if appv3.IsNoWork(err) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	status := appv3.StatusOf(err)
	// The application error carries the documented code (§6.6): the stage gate
	// answers stage_not_open, settle_required, settle_invalid and friends, and a
	// client branches on that code instead of on the message. The status-derived
	// fallback keeps the pre-gate answers unchanged.
	code := appv3.CodeOf(err)
	if code == "" {
		switch status {
		case http.StatusBadRequest:
			code = "invalid_argument"
		case http.StatusNotFound:
			code = "not_found"
		case http.StatusConflict:
			code = "conflict"
		default:
			code = "internal"
		}
	}
	if status == http.StatusInternalServerError && h.logger != nil {
		h.logger.Error("v3 request failed",
			"request_id", RequestIDFromContext(r.Context()),
			"method", r.Method, "path", r.URL.Path, "error", err)
	}
	// A field-level application error names its field: the client then has one
	// value to fix (start_stage), not just a prose message (§5.1).
	var details []ErrorDetail
	if field := appv3.FieldOf(err); field != "" {
		details = []ErrorDetail{{Field: field, Reason: err.Error()}}
	}
	writeError(w, r, status, code, err.Error(), details)
}

func invalidEnum(w http.ResponseWriter, r *http.Request, field, raw string) {
	writeError(w, r, http.StatusBadRequest, "invalid_argument",
		fmt.Sprintf("invalid %s", field),
		[]ErrorDetail{{Field: field, Reason: fmt.Sprintf("unknown value %q", raw)}})
}

// resolveKind maps a client-supplied stage spelling (name, label or numeric id)
// onto the id the service works with. Every inbound kind goes through this one
// function, and the failure answer is a 400 naming the field plus the stages the
// running flow actually has — a client that asked for a stage this deployment
// does not know cannot recover from a bare "invalid kind".
func (h *v3Handler) resolveKind(w http.ResponseWriter, r *http.Request, field, raw string) (enum.TaskKind, bool) {
	kind, err := h.tasks.ResolveKind(raw)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", err.Error(),
			[]ErrorDetail{{Field: field, Reason: err.Error()}})
		return 0, false
	}
	return kind, true
}

// ── projects ────────────────────────────────────────────────────────────

type v3CreateProjectRequest struct {
	ProductID string `json:"product_id"`
	Name      string `json:"name"`
	ContextMD string `json:"context_md"`
	// StartStage is the configured stage name the project starts at (§5.1).
	// Absent or blank means the first stage: today's behaviour, unchanged.
	// Declared as a string on purpose — a number / object / boolean is refused
	// by the decoder as details.field = start_stage before any write happens.
	StartStage string `json:"start_stage"`
	// Tasks are the business tasks that pre-fill the stage (issue #229). A
	// non-empty array suppresses the stage's opening orchestration card; absent,
	// null and [] all mean "no pre-filled work" and keep today's behaviour.
	//
	// The decoder is strict (DisallowUnknownFields) and caps the body at 1 MiB,
	// so a misspelt field inside an entry is a 400 and an oversized body a 413
	// without any extra code here.
	Tasks []v3CreateProjectTaskRequest `json:"tasks"`
}

// v3CreateProjectTaskRequest is one entry of the tasks array. It mirrors
// createTaskRequest minus project_id (the project is the one being created) and
// adds the attachments that belong to the task. Nothing is resolved here: kind
// stays the client spelling, and the application layer owns the static checks
// (issue #229 §1.1 / §1.2).
type v3CreateProjectTaskRequest struct {
	TaskID        string   `json:"task_id"`
	ParentTaskID  string   `json:"parent_task_id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	DescriptionMD string   `json:"description_md"`
	ContextMD     string   `json:"context_md"`
	Priority      int      `json:"priority"`
	MaxAttempts   int      `json:"max_attempts"`
	DependsOn     []string `json:"depends_on"`
	// Attachments is decoded and carried through; material existence and role
	// validity are the write step's checks, not this one's.
	Attachments []v3CreateProjectTaskAttachment `json:"attachments"`
}

// v3CreateProjectTaskAttachment is one attachment of a pre-filled task: the
// material it points at, the role it plays (input / output) and its display
// order inside the task.
type v3CreateProjectTaskAttachment struct {
	MaterialID string `json:"material_id"`
	Role       string `json:"role"`
	SortNo     int    `json:"sort_no"`
}

func (h *v3Handler) createProject(w http.ResponseWriter, r *http.Request) {
	var body v3CreateProjectRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	project, err := h.projects.CreateProject(r.Context(), appv3.CreateProjectRequest{
		ProductID:  body.ProductID,
		Name:       body.Name,
		ContextMD:  body.ContextMD,
		StartStage: body.StartStage,
		Tasks:      projectTaskRequests(body.Tasks),
		Actor:      ActorFromContext(r.Context()),
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/v1/projects?id="+project.ProjectID)
	writeJSON(w, http.StatusCreated, v3ProjectDTO(project))
}

// projectTaskRequests maps the decoded tasks array onto the application-layer
// request. It is a straight copy: the HTTP layer owns the wire spelling of a
// kind (raw string in), the application layer owns resolving it (issue #229
// §1.1 / §1.2).
func projectTaskRequests(tasks []v3CreateProjectTaskRequest) []appv3.CreateProjectTaskRequest {
	out := make([]appv3.CreateProjectTaskRequest, 0, len(tasks))
	for _, task := range tasks {
		attachments := make([]appv3.CreateProjectTaskAttachment, 0, len(task.Attachments))
		for _, attachment := range task.Attachments {
			attachments = append(attachments, appv3.CreateProjectTaskAttachment{
				MaterialID: attachment.MaterialID,
				Role:       attachment.Role,
				SortNo:     attachment.SortNo,
			})
		}
		out = append(out, appv3.CreateProjectTaskRequest{
			TaskID:        task.TaskID,
			ParentTaskID:  task.ParentTaskID,
			Kind:          task.Kind,
			Title:         task.Title,
			DescriptionMD: task.DescriptionMD,
			ContextMD:     task.ContextMD,
			Priority:      task.Priority,
			MaxAttempts:   task.MaxAttempts,
			DependsOn:     task.DependsOn,
			Attachments:   attachments,
		})
	}
	return out
}

func (h *v3Handler) listOrGetProject(w http.ResponseWriter, r *http.Request) {
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		project, err := h.projects.GetProject(r.Context(), id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, v3ProjectDTO(project))
		return
	}

	var status *enum.ProjectStatus
	if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
		parsed, err := enum.ParseProjectStatus(raw)
		if err != nil {
			invalidEnum(w, r, "status", raw)
			return
		}
		status = &parsed
	}
	// product_id is an optional filter on the product business id: a blank
	// value means "no filter" (the store trims and skips it), and an unknown
	// value is not an error — it yields an empty page, because this is a
	// filter parameter, not a resource locator (ADR-0002 §2.5).
	productID := strings.TrimSpace(r.URL.Query().Get("product_id"))
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	projects, err := h.projects.ListProjects(r.Context(), appv3.ProjectFilter{
		Status: status, ProductID: productID, AfterID: afterID, Limit: limit,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]v3ProjectResponse, 0, len(projects))
	for _, project := range projects {
		items = append(items, v3ProjectDTO(project))
	}
	// The page is newest first, so its last row carries the smallest id: that
	// is the cursor for the next (older) page. An empty page yields no cursor.
	var next int64
	if len(projects) > 0 {
		next = projects[len(projects)-1].ID
	}
	writeJSON(w, http.StatusOK, v3ProjectListResponse{Items: items, NextAfterID: next})
}

// v3UpdateProjectRequest is the PATCH /v1/projects body. The fields are
// pointers so that "not sent" (or an explicit JSON null) stays distinguishable
// from "sent empty": only the former leaves the stored column alone (B4).
type v3UpdateProjectRequest struct {
	Name      *string `json:"name"`
	ContextMD *string `json:"context_md"`
}

func (h *v3Handler) updateProject(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	var body v3UpdateProjectRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	project, err := h.projects.UpdateProject(r.Context(), appv3.UpdateProjectRequest{
		ProjectID: id, Name: body.Name, ContextMD: body.ContextMD,
		Actor: ActorFromContext(r.Context()),
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v3ProjectDTO(project))
}

func (h *v3Handler) closeProject(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	force := r.URL.Query().Get("force")
	if err := h.projects.CloseProject(r.Context(), id, force == "1" || force == "true", ActorFromContext(r.Context())); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *v3Handler) reopenProject(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	if err := h.projects.ReopenProject(r.Context(), id, ActorFromContext(r.Context())); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── tasks ───────────────────────────────────────────────────────────────

type createTaskRequest struct {
	ProjectID     string   `json:"project_id"`
	TaskID        string   `json:"task_id"`
	ParentTaskID  string   `json:"parent_task_id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	DescriptionMD string   `json:"description_md"`
	ContextMD     string   `json:"context_md"`
	Priority      int      `json:"priority"`
	MaxAttempts   int      `json:"max_attempts"`
	DependsOn     []string `json:"depends_on"`
}

func (h *v3Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var body createTaskRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	kind, ok := h.resolveKind(w, r, "kind", body.Kind)
	if !ok {
		return
	}
	taskID := strings.TrimSpace(body.TaskID)
	if taskID == "" {
		ulid, err := platform.NewULID(time.Now())
		if err != nil {
			h.fail(w, r, err)
			return
		}
		taskID = "t_" + ulid
	}
	task, err := h.tasks.CreateTask(r.Context(), appv3.CreateTaskRequest{
		ProjectID:     body.ProjectID,
		TaskID:        taskID,
		ParentTaskID:  body.ParentTaskID,
		Kind:          kind,
		Title:         body.Title,
		DescriptionMD: body.DescriptionMD,
		ContextMD:     body.ContextMD,
		Priority:      body.Priority,
		MaxAttempts:   body.MaxAttempts,
		DependsOn:     body.DependsOn,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/v1/tasks?id="+task.TaskID)
	writeJSON(w, http.StatusCreated, h.taskDTO(task))
}

func (h *v3Handler) listOrGetTask(w http.ResponseWriter, r *http.Request) {
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		task, err := h.tasks.GetTask(r.Context(), id)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, h.taskDTO(task))
		return
	}

	filter := storev3.TaskFilter{
		ProjectID: strings.TrimSpace(r.URL.Query().Get("project_id")),
		StageID:   strings.TrimSpace(r.URL.Query().Get("stage_id")),
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("kind")); raw != "" {
		kind, ok := h.resolveKind(w, r, "kind", raw)
		if !ok {
			return
		}
		filter.Kind = &kind
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("status")); raw != "" {
		status, err := enum.ParseTaskStatus(raw)
		if err != nil {
			invalidEnum(w, r, "status", raw)
			return
		}
		filter.Status = &status
	}
	filter.Limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))

	tasks, err := h.tasks.ListTasks(r.Context(), filter)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]v3TaskResponse, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, h.taskDTO(task))
	}
	writeJSON(w, http.StatusOK, v3TaskListResponse{Items: items})
}

// updateTaskRequest is the PATCH /v1/tasks body. Same pointer rule as the
// project patch: nil (absent or JSON null) means "keep the stored value", while
// "" / 0 is a value the caller asked for and does clear the field (B4).
type updateTaskRequest struct {
	Title         *string `json:"title"`
	DescriptionMD *string `json:"description_md"`
	ContextMD     *string `json:"context_md"`
	Priority      *int    `json:"priority"`
}

func (h *v3Handler) updateTask(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	var body updateTaskRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	task, err := h.tasks.UpdateTask(r.Context(), appv3.UpdateTaskRequest{
		TaskID: id, Title: body.Title, DescriptionMD: body.DescriptionMD,
		ContextMD: body.ContextMD, Priority: body.Priority,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.taskDTO(task))
}

func (h *v3Handler) deleteTask(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	if err := h.tasks.DeleteTask(r.Context(), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type v3AttachRequest struct {
	ProjectID  string `json:"project_id"`
	TaskID     string `json:"task_id"`
	MaterialID string `json:"material_id"`
	Role       string `json:"role"`
	SortNo     int    `json:"sort_no"`
}

func (h *v3Handler) attach(w http.ResponseWriter, r *http.Request) {
	var body v3AttachRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	role, err := enum.ParseAttachmentRole(body.Role)
	if err != nil {
		invalidEnum(w, r, "role", body.Role)
		return
	}
	attachment, err := h.tasks.Attach(r.Context(), appv3.AttachRequest{
		ProjectID: body.ProjectID, TaskID: body.TaskID,
		MaterialID: body.MaterialID, Role: role, SortNo: body.SortNo,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, attachment)
}

type v3ClaimResponse struct {
	Task             v3TaskResponse    `json:"task"`
	Project          v3ClaimProject    `json:"project"`
	Product          v3ClaimProduct    `json:"product"`
	Inputs           []v3ClaimInput    `json:"inputs"`
	Upstream         []v3ClaimUpstream `json:"upstream"`
	HasDownstreamDev bool              `json:"has_downstream_dev"`
}

type v3ClaimProject struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	ContextMD string `json:"context_md"`
}

type v3ClaimProduct struct {
	ProductID string `json:"product_id"`
	Name      string `json:"name"`
	GitURL    string `json:"git_url"`
}

type v3ClaimInput struct {
	MaterialID string `json:"material_id"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	// SourceMaterialID links a derived material to its source artifact version.
	SourceMaterialID *string `json:"source_material_id,omitempty"`
}

type v3ClaimUpstream struct {
	TaskID     string  `json:"task_id"`
	MaterialID *string `json:"material_id,omitempty"`
	Title      *string `json:"title,omitempty"`
}

type v3ClaimRequest struct {
	WorkerID string `json:"worker_id"`
	Kind     string `json:"kind"`
}

func (h *v3Handler) claim(w http.ResponseWriter, r *http.Request) {
	var body v3ClaimRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	kind, ok := h.resolveKind(w, r, "kind", body.Kind)
	if !ok {
		return
	}
	task, err := h.tasks.Claim(r.Context(), body.WorkerID, kind)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	envelope, err := h.tasks.ClaimEnvelope(r.Context(), task)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	inputs := make([]v3ClaimInput, 0, len(envelope.Inputs))
	for _, input := range envelope.Inputs {
		inputs = append(inputs, v3ClaimInput{
			MaterialID: input.MaterialID, Title: input.Title, Kind: input.Kind.String(), Role: input.Role.String(),
			SourceMaterialID: input.SourceMaterialID,
		})
	}
	writeJSON(w, http.StatusOK, v3ClaimResponse{
		Task: h.taskDTO(task),
		Project: v3ClaimProject{
			ProjectID: envelope.Project.ProjectID, Name: envelope.Project.Name, ContextMD: envelope.Project.ContextMD,
		},
		Product: v3ClaimProduct{
			ProductID: envelope.Product.ProductID, Name: envelope.Product.Name, GitURL: envelope.Product.GitURL,
		},
		Inputs: inputs, Upstream: toClaimUpstream(envelope.Upstream), HasDownstreamDev: envelope.HasDownstreamDev,
	})
}

type v3LeaseRequest struct {
	TaskID  string `json:"task_id"`
	LeaseID string `json:"lease_id"`
}

func (h *v3Handler) renewLease(w http.ResponseWriter, r *http.Request) {
	var body v3LeaseRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	until, err := h.tasks.Renew(r.Context(), body.TaskID, body.LeaseID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"task_id": body.TaskID, "lease_id": body.LeaseID, "lease_until": until,
	})
}

type v3ReportRequest struct {
	TaskID     string `json:"task_id"`
	LeaseID    string `json:"lease_id"`
	MaterialID string `json:"material_id"`
}

func (h *v3Handler) report(w http.ResponseWriter, r *http.Request) {
	var body v3ReportRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	// The declared caller identity travels with the report: a resubmission on an
	// in_review card has no lease holder left to attribute it to, so X-Actor is
	// what the reported event records. It is a declaration, not a credential
	// (AGENTS.md §7) — this endpoint has no authentication.
	task, err := h.tasks.Report(r.Context(), body.TaskID, body.LeaseID, body.MaterialID,
		ActorFromContext(r.Context()))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.taskDTO(task))
}

type v3DecideRequest struct {
	TaskID     string `json:"task_id"`
	Decision   string `json:"decision"`
	MaterialID string `json:"material_id"`
	DecidedBy  string `json:"decided_by"`
	Reason     string `json:"reason"`
}

func (h *v3Handler) decide(w http.ResponseWriter, r *http.Request) {
	var body v3DecideRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	decision, err := enum.ParseDecision(body.Decision)
	if err != nil {
		invalidEnum(w, r, "decision", body.Decision)
		return
	}
	task, err := h.tasks.Decide(r.Context(), appv3.DecideRequest{
		TaskID: body.TaskID, Decision: decision, MaterialID: body.MaterialID,
		DecidedBy: body.DecidedBy, Reason: body.Reason,
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.taskDTO(task))
}

type v3ResetRequest struct {
	TaskID string `json:"task_id"`
}

func (h *v3Handler) reset(w http.ResponseWriter, r *http.Request) {
	var body v3ResetRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	task, err := h.tasks.Reset(r.Context(), body.TaskID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.taskDTO(task))
}

func (h *v3Handler) events(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	if taskID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "task_id is required",
			[]ErrorDetail{{Field: "task_id", Reason: "is required"}})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	events, err := h.tasks.ListEvents(r.Context(), taskID, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]v3EventResponse, 0, len(events))
	for _, event := range events {
		items = append(items, v3EventResponse{
			ID: event.ID, Event: event.Event, Actor: event.Actor,
			DetailJSON: event.DetailJSON, CreateTime: event.CreateTime,
		})
	}
	writeJSON(w, http.StatusOK, v3EventListResponse{Items: items})
}

func (h *v3Handler) decisions(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	if taskID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "task_id is required",
			[]ErrorDetail{{Field: "task_id", Reason: "is required"}})
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	decisions, err := h.tasks.ListDecisions(r.Context(), taskID, limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	items := make([]v3DecisionResponse, 0, len(decisions))
	for _, decision := range decisions {
		items = append(items, v3DecisionResponse{
			ID: decision.ID, TaskID: decision.TaskID, Gate: decision.Gate,
			MaterialID: decision.MaterialID, Decision: decision.Decision,
			DecidedBy: decision.DecidedBy, Reason: decision.Reason, CreateTime: decision.CreateTime,
		})
	}
	writeJSON(w, http.StatusOK, v3DecisionListResponse{Items: items})
}

type v3HeartbeatRequest struct {
	WorkerID string `json:"worker_id"`
	State    string `json:"state"`
	// WorkerName 是节点的名称，与 metadata 平级的独立字段（ADR-0005 §1.1）。
	// 用 string 而不是 *string：省略等价空串，心跳整体替换名称，指针只会多出
	// 一条 NULL 分支而没有收益（tech design §3.1）。
	WorkerName string          `json:"worker_name"`
	Metadata   json.RawMessage `json:"metadata"`
	Kinds      []string        `json:"kinds"`
}

func (h *v3Handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	var body v3HeartbeatRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	kinds := make([]enum.TaskKind, 0, len(body.Kinds))
	for _, raw := range body.Kinds {
		kind, ok := h.resolveKind(w, r, "kinds", raw)
		if !ok {
			return
		}
		kinds = append(kinds, kind)
	}
	metadata := "{}"
	if len(body.Metadata) > 0 {
		metadata = string(body.Metadata)
	}
	// The name is passed through untouched: trimming is the service's single
	// responsibility, so the handler keeps its decode-and-map-errors role (§3.2).
	if err := h.workers.Heartbeat(r.Context(), body.WorkerID, body.WorkerName, metadata, kinds); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listOrGetWorker handles GET /v1/workers: ?id= selects the detail form
// (a bare worker object), otherwise the collection is listed. The presence of
// the query key decides the shape, not the emptiness of its value, so
// `?id=` is a 400 naming the field rather than a silent fallback to the list
// (the same house style as GET /v1/products).
func (h *v3Handler) listOrGetWorker(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if query.Has("id") {
		h.getWorker(w, r, query.Get("id"))
		return
	}
	h.listWorkers(w, r)
}

// getWorker answers GET /v1/workers?id=: 200 with the bare detail object,
// 404 not_found for an id the registry never had (or retention already
// retired), 400 invalid_argument with details[0].field == "id" for a blank id.
func (h *v3Handler) getWorker(w http.ResponseWriter, r *http.Request, workerID string) {
	if strings.TrimSpace(workerID) == "" {
		writeDomainError(w, r, h.logger, invalidField("id", "is required"))
		return
	}
	WithSubject(r.Context(), workerID)

	worker, err := h.workers.Get(r.Context(), workerID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.workerDetailDTO(r, worker))
}

// workerDetailDTO assembles the detail object: the listing shape plus the
// process-level freshness contract and first_seen. presence comes from the
// service (the only place that owns worker_ttl), never from a handler-side
// constant; metadata comes in through v3WorkerResponse, so the detail never
// renders it a second time.
func (h *v3Handler) workerDetailDTO(r *http.Request, worker storev3.Worker) v3WorkerDetailResponse {
	rhythm := h.workers.Rhythm()
	return v3WorkerDetailResponse{
		v3WorkerResponse:    workerDTO(worker, h.workerKindNames(r, worker.WorkerID), h.workers.Presence(worker)),
		CurrentTaskID:       worker.CurrentTaskID,
		CurrentLeaseID:      worker.CurrentLeaseID,
		FirstSeen:           worker.FirstSeen,
		HeartbeatIntervalMS: rhythm.HeartbeatInterval.Milliseconds(),
		LeaseTTLSeconds:     int64(rhythm.LeaseTTL / time.Second),
	}
}

func (h *v3Handler) listWorkers(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	workers, err := h.workers.List(r.Context(), limit)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	// One presence derivation for the whole page: two rows with the same
	// last_seen cannot land on different sides of the TTL inside one response.
	presences := h.workers.PresenceOf(workers)
	items := make([]v3WorkerResponse, 0, len(workers))
	for i, worker := range workers {
		items = append(items, workerDTO(worker, h.workerKindNames(r, worker.WorkerID), presences[i]))
	}
	writeJSON(w, http.StatusOK, v3WorkerListResponse{Items: items})
}

// workerKindNames renders one worker's declared kinds as contract strings. A
// failed kind lookup degrades to an empty list rather than failing the page:
// kinds are informational, and a listing of a hundred workers must not turn
// into a hundred fatal reads.
func (h *v3Handler) workerKindNames(r *http.Request, workerID string) []string {
	kinds, _ := h.workers.Kinds(r.Context(), workerID)
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		// A configured stage answers its name; an id the flow no longer has
		// keeps the "kind(<id>)" spelling of the task DTO, so one worker row
		// cannot render a value no task ever shows.
		names = append(names, h.stageName(kind))
	}
	return names
}

// workerDTO maps one row to the shared listing shape. 占用口径是行 id
// （workers.current_task_id），对外契约要业务标识 `t_...`（issue #89 C1/E4）；
// 映射已经并进 ListWorkers/GetWorker 的 LEFT JOIN，这里不再逐节点查任务，
// 否则 100 个忙碌节点就是 100 次串行 SELECT（review：N+1）。
func workerDTO(worker storev3.Worker, kindNames []string, presence string) v3WorkerResponse {
	return v3WorkerResponse{
		WorkerID: worker.WorkerID, Kinds: kindNames, State: worker.State,
		CurrentTaskID: worker.CurrentTaskID, CurrentWorkItemID: worker.CurrentTaskCode,
		CurrentLeaseID: worker.CurrentLeaseID,
		LastSeen:       worker.LastSeen, Presence: presence,
		// The stored name, passed through as-is: the service already trimmed it
		// on write (§3.2), so trimming again here would be a second rule for one
		// value — and truncating a 33-code-point name would break §3.3's
		// "接口层不加工" contract for both shapes at once.
		WorkerName: worker.WorkerName,
		// The one renderer for both shapes (list + detail): dirty rows degrade to
		// {} here, so "list and detail agree" is structural, not a convention.
		Metadata: workerMetadata(worker),
	}
}

// workerMetadata is the single renderer of workers.metadata_json: workerDTO
// (list) and workerDetailDTO (detail) both go through it, so the two shapes
// cannot disagree for the same row, dirty values included.
//
// A dirty row must not turn the page into a 500 (writeJSON cannot encode
// invalid JSON), so an empty or malformed value degrades to {} — the same "no
// metadata" the column's default expresses. Legal-but-non-object JSON (an
// array, a string, a number) passes through unchanged: reshaping it here would
// narrow the existing detail contract.
func workerMetadata(worker storev3.Worker) json.RawMessage {
	raw := json.RawMessage(worker.MetadataJSON)
	if len(raw) == 0 || !json.Valid(raw) {
		return json.RawMessage(`{}`)
	}
	return raw
}

func (h *v3Handler) inbox(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	ready := enum.Ready
	inReview := enum.InReview
	tasks, err := h.tasks.ListTasks(r.Context(), storev3.TaskFilter{Status: &ready, Limit: 100})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	review, err := h.tasks.ListTasks(ctx, storev3.TaskFilter{Status: &inReview, Limit: 100})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	tasks = append(tasks, review...)
	items := make([]v3TaskResponse, 0, len(tasks))
	for _, task := range tasks {
		items = append(items, h.taskDTO(task))
	}
	writeJSON(w, http.StatusOK, v3TaskListResponse{Items: items})
}

type v3CreateMaterialRequest struct {
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	BodyMD string `json:"body_md"`
	// SourceMaterialID links this material to the artifact it describes
	// (a decision brief points at the requirement version it summarizes).
	SourceMaterialID string `json:"source_material_id"`
}

type v3MaterialResponse struct {
	MaterialID string `json:"material_id"`
	Kind       string `json:"kind"`
	Version    int    `json:"version"`
	Title      string `json:"title"`
}

// createMaterial stores an inline markdown artifact as a material. Reports need
// a material id, and a worker should not have to invent one.
func (h *v3Handler) createMaterial(w http.ResponseWriter, r *http.Request) {
	var body v3CreateMaterialRequest
	if err := decodeJSONBody(w, r, &body); err != nil {
		writeDomainError(w, r, h.logger, err)
		return
	}
	kind, err := enum.ParseMaterialKind(body.Kind)
	if err != nil {
		invalidEnum(w, r, "kind", body.Kind)
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "title is required",
			[]ErrorDetail{{Field: "title", Reason: "is required"}})
		return
	}
	if body.BodyMD == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "body_md is required",
			[]ErrorDetail{{Field: "body_md", Reason: "is required"}})
		return
	}

	row, err := h.materials.CreateMaterial(r.Context(), int(kind), body.Title, []byte(body.BodyMD), ActorFromContext(r.Context()), body.SourceMaterialID)
	if err != nil {
		switch {
		case errors.Is(err, material.ErrTooLarge):
			writeError(w, r, http.StatusRequestEntityTooLarge, "too_large", "material is too large", nil)
		case errors.Is(err, material.ErrEmpty):
			writeError(w, r, http.StatusBadRequest, "invalid_argument", "material body is empty", nil)
		default:
			h.fail(w, r, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, v3MaterialResponse{
		MaterialID: row.MaterialID,
		Kind:       kind.String(),
		Version:    row.Version,
		Title:      row.Title,
	})
}

func toClaimUpstream(values []storev3.UpstreamRef) []v3ClaimUpstream {
	out := make([]v3ClaimUpstream, 0, len(values))
	for _, value := range values {
		out = append(out, v3ClaimUpstream{TaskID: value.TaskID, MaterialID: value.MaterialID, Title: value.Title})
	}
	return out
}

type v3DependencyList struct {
	Items []string `json:"items"`
}

func (h *v3Handler) dependencies(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	if taskID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "task_id is required",
			[]ErrorDetail{{Field: "task_id", Reason: "is required"}})
		return
	}
	deps, err := h.tasks.Dependencies(r.Context(), taskID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v3DependencyList{Items: deps})
}

type v3AttachmentList struct {
	Items []v3ClaimInput `json:"items"`
}

// v3ProjectMaterialItem is one row of the project material view. Unlike the
// attachment DTO it carries task_id: the project view is derived from the
// project's tasks, and the client groups by (task, kind).
type v3ProjectMaterialItem struct {
	TaskID     string `json:"task_id"`
	MaterialID string `json:"material_id"`
	Title      string `json:"title"`
	Kind       string `json:"kind"`
	Role       string `json:"role"`
	// SourceMaterialID links a derived material to its source artifact version.
	SourceMaterialID *string `json:"source_material_id,omitempty"`
}

type v3ProjectMaterialList struct {
	Items []v3ProjectMaterialItem `json:"items"`
}

func (h *v3Handler) attachments(w http.ResponseWriter, r *http.Request) {
	taskID := strings.TrimSpace(r.URL.Query().Get("task_id"))
	if taskID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "task_id is required",
			[]ErrorDetail{{Field: "task_id", Reason: "is required"}})
		return
	}
	refs, err := h.tasks.Attachments(r.Context(), taskID)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v3AttachmentList{Items: attachmentItems(refs)})
}

// projectMaterials lists the materials produced inside a project. It is derived
// from the project's tasks (attachments belong to tasks) and every item carries
// the task_id that produced it. role is optional: input / output.
func (h *v3Handler) projectMaterials(w http.ResponseWriter, r *http.Request) {
	projectID := strings.TrimSpace(r.URL.Query().Get("id"))
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_argument", "id is required",
			[]ErrorDetail{{Field: "id", Reason: "is required"}})
		return
	}
	var role *enum.AttachmentRole
	if raw := strings.TrimSpace(r.URL.Query().Get("role")); raw != "" {
		parsed, err := enum.ParseAttachmentRole(raw)
		if err != nil {
			invalidEnum(w, r, "role", raw)
			return
		}
		role = &parsed
	}
	refs, err := h.tasks.ProjectMaterials(r.Context(), projectID, role)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v3ProjectMaterialList{Items: projectMaterialItems(refs)})
}

// attachmentItems maps material refs onto the shared attachment DTO. The task
// attachment endpoint keeps this DTO: it has no task_id, the caller already
// knows the task.
func attachmentItems(refs []storev3.MaterialRef) []v3ClaimInput {
	items := make([]v3ClaimInput, 0, len(refs))
	for _, ref := range refs {
		items = append(items, v3ClaimInput{
			MaterialID: ref.MaterialID, Title: ref.Title, Kind: ref.Kind.String(), Role: ref.Role.String(),
			SourceMaterialID: ref.SourceMaterialID,
		})
	}
	return items
}

// projectMaterialItems maps project material refs onto the project view DTO,
// which additionally carries the producing task_id.
func projectMaterialItems(refs []storev3.ProjectMaterialRef) []v3ProjectMaterialItem {
	items := make([]v3ProjectMaterialItem, 0, len(refs))
	for _, ref := range refs {
		items = append(items, v3ProjectMaterialItem{
			TaskID: ref.TaskID, MaterialID: ref.MaterialID, Title: ref.Title,
			Kind: ref.Kind.String(), Role: ref.Role.String(), SourceMaterialID: ref.SourceMaterialID,
		})
	}
	return items
}
