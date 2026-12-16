// Package v3 is the V3 persistence layer: projects are containers, tasks are
// the only execution unit, and the workflow is a dependency graph.
//
// It lives beside the legacy v2 store (still used by the old services) so the
// refactor can land incrementally. Once the application layer moves to V3 the
// legacy files can be deleted without touching this package.
package v3

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// Sentinel errors. Callers translate them into HTTP/domain errors; they never
// inspect driver strings.
var (
	ErrProjectNotFound   = errors.New("v3: project not found")
	ErrProductNotFound   = errors.New("v3: product not found")
	ErrProjectClosed     = errors.New("v3: project is closed")
	ErrProjectNotEmpty   = errors.New("v3: project still has unfinished tasks")
	ErrTaskNotFound      = errors.New("v3: task not found")
	ErrMaterialNotFound  = errors.New("v3: material not found")
	ErrNoWork            = errors.New("v3: no ready task")
	ErrLeaseLost         = errors.New("v3: lease lost")
	ErrInvalidTransition = errors.New("v3: invalid task transition")
	ErrInvalidAttachment = errors.New("v3: attachment must have exactly one owner")
	// ErrWorkerNotFound reports a worker id the registry has no row for. The
	// detail endpoint translates it to 404 not_found; a heartbeat naming an
	// unknown id is a registration and never produces it.
	ErrWorkerNotFound = errors.New("v3: worker not found")
	// ErrWorkerNotRegistered reports a claim whose worker_id has no registry
	// row: the card would lease to a holder nobody can list, renew or prune.
	// ClaimTask raises it inside its transaction (after the worker projection
	// matched no row), so the lease is rolled back and the caller answers 409 —
	// the recovery is "send a heartbeat first", not "retry the claim".
	ErrWorkerNotRegistered = errors.New("v3: worker not registered")
	// ErrStageNotFound reports an unknown stage business id. The stage endpoints
	// answer 404 not_found; task creation answers the same when a caller names a
	// stage that is not this project's.
	ErrStageNotFound = errors.New("v3: stage not found")
	// ErrWorkerBusy reports a claim from a worker that still holds a card. One
	// worker, one lease (ux_tasks_worker_lease), so the second claim has to be
	// answered 409 rather than letting the unique index fail the transaction and
	// surface as a 500 (issue #165 D-1). ClaimTask raises it only when a card is
	// actually available to lease: a busy worker facing an empty queue keeps the
	// ordinary 204 "no work".
	ErrWorkerBusy = errors.New("v3: worker already holds a task")
	// ErrReviewMaterialRequired reports an approve on a card that has an output
	// artifact but names no material_id (issue #297 §4.2): the reviewer has to say
	// which version they read. The application layer answers 400 invalid_argument
	// with details.field=material_id. Reject never raises it.
	ErrReviewMaterialRequired = errors.New("v3: approve requires material_id")
	// ErrReviewMaterialMissing is the name the report/resubmission card (in_review
	// design §5 item 3) declared for this same refusal. It is deliberately bound to
	// the very same value as ErrReviewMaterialRequired rather than dropped: either
	// name then matches errors.Is against the other, and both reach the one 400
	// invalid_argument mapping in the application layer instead of falling through
	// to a bare 500. TestReviewMaterialMissingAliasIsTheRequiredSentinel pins it.
	ErrReviewMaterialMissing = ErrReviewMaterialRequired
	// ErrReviewMaterialStale reports an approve whose material_id is not the
	// card's current artifact output (issue #297 §4.2): the version the reviewer
	// read has been replaced by a resubmission. The message carries the current
	// material_id so the reviewer can refresh and approve that version; the
	// application layer answers 409 invalid_version. Both cards declared this one
	// sentinel; it is raised only by the decide material_id guard, never by the
	// report path.
	ErrReviewMaterialStale = errors.New("v3: approve material is not the current output")
)

// Project is one row of projects.
type Project struct {
	ID          int64              `db:"id"`
	ProjectID   string             `db:"project_id"`
	ProductID   int64              `db:"product_id"`
	ProductCode string             `db:"product_code"`
	SeqNo       int                `db:"seq_no"`
	Name        string             `db:"name"`
	ContextMD   string             `db:"context_md"`
	Status      enum.ProjectStatus `db:"status"`
	CreateTime  string             `db:"create_time"`
	UpdateTime  string             `db:"update_time"`
	ClosedAt    *string            `db:"closed_at"`
	LastActor   *string            `db:"last_actor"`
}

// Task is one row of tasks.
type Task struct {
	ID            int64           `db:"id"`
	TaskID        string          `db:"task_id"`
	ProjectID     int64           `db:"project_id"`
	ParentTaskID  *int64          `db:"parent_task_id"`
	ParentCode    *string         `db:"parent_code"`
	Kind          enum.TaskKind   `db:"kind"`
	Title         string          `db:"title"`
	DescriptionMD string          `db:"description_md"`
	ContextMD     string          `db:"context_md"`
	Priority      int             `db:"priority"`
	Status        enum.TaskStatus `db:"status"`
	Attempt       int             `db:"attempt"`
	MaxAttempts   int             `db:"max_attempts"`
	NotBefore     *string         `db:"not_before"`
	LeaseID       *string         `db:"lease_id"`
	LeaseUntil    *string         `db:"lease_until"`
	WorkerID      *string         `db:"worker_id"`
	// WorkerName is the name of the worker holding the lease, read live through
	// the LEFT JOIN of taskFrom (ADR-0005 §1.1) and never snapshot into tasks:
	// nil means "no name to show" — no holder, or a holder whose registry row
	// retention already removed — while a holder that reported nothing gives the
	// empty string. The two states stay distinguishable on purpose.
	WorkerName  *string `db:"worker_name"`
	Reason      *string `db:"reason"`
	CreateTime  string  `db:"create_time"`
	UpdateTime  string  `db:"update_time"`
	ProjectCode string  `db:"project_code"`

	// ProjectStage is the stage this card belongs to (§4.2 tasks.project_stage_id).
	// It is the stage's business id (`ps_...`), not the row id: clients hand it
	// back to GET /v1/stages?id=. The column is nullable by design (§4.5): a card
	// written before the stage layer belongs to no stage.
	ProjectStage *string `db:"project_stage_id"`
	// StageKey and StageLabel are the stage's snapshots (stage_key/stage_label),
	// read through the stage row so a card never re-derives them from the
	// configuration it was created under.
	StageKey   *string `db:"stage_key"`
	StageLabel *string `db:"stage_label"`
}

// ProjectStage is one row of project_stages: a stage of one project.
//
// The stage is an entity, not a project column (ADR-0004): it has its own
// status, its whitelist snapshot and the settlement result a human decides on.
// The four fields at the end are *derived* (queried, never stored, §6.3).
type ProjectStage struct {
	ID          int64            `db:"id"`
	StageID     string           `db:"stage_id"`
	ProjectID   int64            `db:"project_id"`
	ProjectCode string           `db:"project_code"`
	FlowStageID int              `db:"flow_stage_id"`
	Key         string           `db:"stage_key"`
	Label       string           `db:"stage_label"`
	Ordinal     int              `db:"ordinal"`
	Status      enum.StageStatus `db:"status"`
	// KindsJSON is the whitelist snapshot: the business kind ids this stage
	// accepts, as a JSON array.
	KindsJSON  string  `db:"kinds_json"`
	HandoffMD  string  `db:"handoff_md"`
	IssuesJSON string  `db:"issues_json"`
	SettledAt  *string `db:"settled_at"`
	SettledBy  *string `db:"settled_by"`
	NotesJSON  string  `db:"notes_json"`
	DecidedBy  *string `db:"decided_by"`
	DoneAt     *string `db:"done_at"`
	CreateTime string  `db:"create_time"`
	UpdateTime string  `db:"update_time"`

	// OpenTasks / DoneTasks count this stage's business cards. Platform cards
	// (orchestrate / settle) are excluded: they are the platform's own work and
	// never make a stage "unfinished" (§7.8).
	OpenTasks int `db:"open_tasks"`
	DoneTasks int `db:"done_tasks"`
	// SettlingTaskID is the stage's unsettled settlement card (non-empty means
	// "settlement is running", which disables re-settling); LastSettleTaskID is
	// the last delivered one. Both are derived — the client must not reverse
	// engineer them from the notes timeline (§6.3).
	SettlingTaskID   *string `db:"settling_task_id"`
	LastSettleTaskID *string `db:"last_settle_task_id"`
}

// NewStage is one stage row CreateProject materialises (§7.1). The ids are
// resolved by the caller: the store layer never reads the flow configuration.
type NewStage struct {
	// StageID is the business id (ps_<ULID>), generated once and never reused.
	StageID string
	// FlowStageID is the configured stage id (flow_stages.flow_stage_id).
	FlowStageID int
	// Key is the stage name snapshot; Label the display name snapshot.
	Key   string
	Label string
	// Ordinal is the position of the stage in the configured sequence (1..M),
	// not the position of the row in this slice: a project that starts at the
	// Nth stage materialises rows N..M and keeps those numbers (issue #209 A-3).
	// The store writes it verbatim; advance (ordinal + 1) and rollback
	// (ordinal > ?) walk these numbers, so renumbering a suffix would break both.
	Ordinal int
	// KindIDs is the whitelist snapshot stored as kinds_json.
	KindIDs []int
}

// TaskFilter narrows ListTasks. Empty values mean "no filter".
type TaskFilter struct {
	ProjectID string
	Kind      *enum.TaskKind
	Status    *enum.TaskStatus
	// StageID is the stage business id (ps_...): the stage panel asks for the
	// cards of one stage instead of the whole project (§6.1).
	StageID string
	Limit   int
}

// Attachment is one row of attachments.
type Attachment struct {
	ID         int64               `db:"id"`
	ProjectID  *int64              `db:"project_id"`
	TaskID     *int64              `db:"task_id"`
	MaterialID int64               `db:"material_id"`
	Role       enum.AttachmentRole `db:"role"`
	SortNo     int                 `db:"sort_no"`
	CreateTime string              `db:"create_time"`
}

// Material is one row of materials.
type Material struct {
	ID                 int64             `db:"id"`
	MaterialID         string            `db:"material_id"`
	Kind               enum.MaterialKind `db:"kind"`
	Version            int               `db:"version"`
	Title              string            `db:"title"`
	Sha256             string            `db:"sha256"`
	Size               int64             `db:"size"`
	Path               string            `db:"path"`
	UploadedBy         string            `db:"uploaded_by"`
	PreviousMaterialID *int64            `db:"previous_material_id"`
	CreateTime         string            `db:"create_time"`
	UpdateTime         string            `db:"update_time"`
}

// Decision is one row of gate_decisions.
type Decision struct {
	ID         int64         `db:"id"`
	TaskID     string        `db:"task_id"`
	Gate       enum.TaskKind `db:"gate"`
	MaterialID *int64        `db:"material_id"`
	Decision   enum.Decision `db:"decision"`
	DecidedBy  string        `db:"decided_by"`
	Reason     *string       `db:"reason"`
	CreateTime string        `db:"create_time"`
}

// Event is one row of task_events.
type Event struct {
	ID         int64      `db:"id"`
	TaskID     int64      `db:"task_id"`
	Event      enum.Event `db:"event"`
	Actor      *string    `db:"actor"`
	DetailJSON string     `db:"detail_json"`
	CreateTime string     `db:"create_time"`
}

// Worker is one row of workers.
type Worker struct {
	ID           int64  `db:"id"`
	WorkerID     string `db:"worker_id"`
	MetadataJSON string `db:"metadata_json"`
	// WorkerName is the name the node reported on its last heartbeat, a
	// first-class attribute beside MetadataJSON and never a key inside it
	// (ADR-0005 §1.1). The column is NOT NULL DEFAULT '', so "unnamed" is the
	// empty string: consumers branch on empty once, never on NULL (§1.4).
	WorkerName     string           `db:"worker_name"`
	State          enum.WorkerState `db:"state"`
	CurrentTaskID  *int64           `db:"current_task_id"`
	CurrentLeaseID *string          `db:"current_lease_id"`
	FirstSeen      string           `db:"first_seen"`
	LastSeen       string           `db:"last_seen"`
	CreateTime     string           `db:"create_time"`
	UpdateTime     string           `db:"update_time"`

	// CurrentTaskCode is the business id (`t_...`) of CurrentTaskID. Only
	// ListWorkers fills it (LEFT JOIN tasks); GetWorker's single-table query
	// leaves it nil. A dangling pointer (task row gone) stays nil.
	CurrentTaskCode *string `db:"current_task_code"`
}

// CreateProjectInput is the write model for CreateProject.
type CreateProjectInput struct {
	ProductID string
	Name      string
	ContextMD string
	Actor     string
	Now       string
	// Stages is the stage sequence materialised in the same transaction
	// (§7.1). The first entry opens (status = open), the rest wait. An empty
	// slice creates no stage rows: the caller owns the sequence (the application
	// layer reads it from the flow configuration). It may be a suffix of that
	// sequence (a project created with start_stage): the ordinals carry the
	// configured positions, so the store never renumbers them.
	Stages []NewStage
	// OpenCard is the orchestration card the first stage opens with (§7.1 step 3).
	// The application layer renders the text; nil means "open the stage without a
	// card", which only a caller that is not the project creation path wants.
	OpenCard *PlatformCard
	// Tasks are the business tasks the request pre-fills the opening stage with
	// (issue #229 §1.3). They are written in the same transaction as the project
	// and its stage rows, in the given order — the caller's stable topological
	// order — so a failure on one of them leaves nothing behind. An empty slice
	// means "no pre-filled work": the stage then opens with its card, as before.
	Tasks []NewProjectTask
}

// CreateTaskInput is the write model for CreateTask.
type CreateTaskInput struct {
	ProjectID    string
	TaskID       string
	ParentTaskID string
	Kind         enum.TaskKind
	// ProjectStageID is the stage this card belongs to, as the stage's business
	// id (`ps_...`). Empty means "no stage": the store then leaves the column
	// NULL instead of guessing one.
	ProjectStageID string
	Title          string
	DescriptionMD  string
	ContextMD      string
	Priority       int
	MaxAttempts    int
	DependsOn      []string
	Now            string
}

// ClaimInput is the write model for ClaimTask.
type ClaimInput struct {
	Kind       enum.TaskKind
	WorkerID   string
	LeaseID    string
	Now        string
	LeaseUntil string
}

// DecideInput is the write model for DecideTask.
type DecideInput struct {
	TaskID     string
	Decision   enum.Decision
	MaterialID *int64
	DecidedBy  string
	Reason     string
	Now        string
	// AfterApprove runs inside the approval transaction after the task is
	// done and its direct dependents are promoted. The flow engine uses it to
	// create successor tasks atomically; a hook error rolls the approval back.
	AfterApprove func(context.Context, *sql.Tx, Task) error
}

// AttachInput is the write model for Attach.
type AttachInput struct {
	ProjectID  string
	TaskID     string
	MaterialID int64
	Role       enum.AttachmentRole
	SortNo     int
	Now        string
}

// CreateMaterialInput is the write model for CreateMaterialRecord.
type CreateMaterialInput struct {
	MaterialID         string
	Kind               enum.MaterialKind
	Version            int
	Title              string
	Sha256             string
	Size               int64
	Path               string
	UploadedBy         string
	PreviousMaterialID *int64
	Now                string
}
