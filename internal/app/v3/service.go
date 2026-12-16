package v3

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// defaultMaxAttempts is the attempt budget used when the service was built
// without WithMaxAttempts (tests, embedders). It mirrors
// platform.DefaultConfig().MaxAttempts so an unwired service behaves exactly
// like an unconfigured instance; production wiring passes
// platform.Config.MaxAttempts explicitly.
const defaultMaxAttempts = 3

// Service is the V3 task use-case layer. It owns validation, time and error
// translation; persistence stays in store/v3.
type Service struct {
	st          *storedb.Store
	now         func() time.Time
	leaseTTL    time.Duration
	flow        platform.FlowConfig
	logger      *slog.Logger
	maxAttempts int
	// stageAutoSettle is the master switch of the automatic settlement dispatch
	// (issue #250 §3.2). Off is the documented circuit breaker: the derivative
	// hook is never installed, so an approval or a no-review delivery behaves
	// exactly as it did before the feature existed.
	stageAutoSettle bool
	// materialBody reads a delivered material body. The settlement path parses
	// that body as JSON (§7.4); the API layer wires the material service into it.
	materialBody MaterialBodyFunc
	// webBaseURL is the configured project page base (issue #250 §3.5). It is only
	// used to build line 7 of the settlement notification; empty degrades that line
	// to plain-text guidance (U1), it is never an error.
	webBaseURL string
	// notify is the post-commit settlement notification channel (§3.3). Nil means
	// "no notification": the IM integration is off, or nothing was wired.
	notify *SettleNotifyQueue
}

// New returns a service with the real clock, a 60s default lease, the built-in
// default flow and the default attempt budget.
//
// The default flow is the same value a configuration without a flow section
// resolves to, so a service built without WithFlow behaves exactly like the
// platform always has (AC7 / AC10). The logger starts as a discard handler: a
// service used by a test or an embedder must not write to the process logger.
func New(st *storedb.Store) *Service {
	return &Service{
		st:          st,
		now:         time.Now,
		leaseTTL:    60 * time.Second,
		flow:        platform.DefaultFlowProfile(),
		logger:      slog.New(slog.DiscardHandler),
		maxAttempts: defaultMaxAttempts,
		// The switch defaults to on, like stage_auto_settle (§3.2): a service
		// built without configuration (tests, embedders) behaves like a platform
		// whose configuration left the key out.
		stageAutoSettle: true,
	}
}

// WithFlow installs the flow snapshot the service resolves kinds against. It is
// wired once at startup (cmd/echuan), so a running process keeps the configuration
// it started with even if the file changes on disk. A zero flow is ignored: it
// would make every kind lookup fail. R1 guarantees a configured flow has both
// segments, so both are checked here (a half-filled literal is a caller bug).
func (s *Service) WithFlow(flow platform.FlowConfig) *Service {
	if len(flow.Kinds) > 0 && len(flow.Stages) > 0 {
		s.flow = flow
	}
	return s
}

// WithLogger installs the process logger used by the stage and worker warnings.
func (s *Service) WithLogger(logger *slog.Logger) *Service {
	if logger != nil {
		s.logger = logger
	}
	return s
}

// WithMaxAttempts sets the attempt budget written into every task this service
// creates. Non-positive values are
// ignored: platform.Config.normalize rejects them before the wiring runs, so a
// zero here can only be a caller bug and must not silently become unlimited.
func (s *Service) WithMaxAttempts(n int) *Service {
	if n > 0 {
		s.maxAttempts = n
	}
	return s
}

// WithStageAutoSettle installs the automatic settlement switch (issue #250
// §3.2). It is not a "false means unset" option like the others: false is the
// documented circuit breaker, so the value always applies.
func (s *Service) WithStageAutoSettle(on bool) *Service {
	s.stageAutoSettle = on
	return s
}

// attemptLimit resolves the budget of a new task: an explicit request value
// wins, otherwise the configured limit applies.
func (s *Service) attemptLimit(requested int) int {
	if requested > 0 {
		return requested
	}
	if s.maxAttempts > 0 {
		return s.maxAttempts
	}
	return defaultMaxAttempts
}

// WithMaterialBody installs the reader the settlement path uses to parse a
// delivered body. A nil reader is ignored: a service without one still serves
// every other use case, and the settlement path answers 500 rather than guessing.
func (s *Service) WithMaterialBody(read MaterialBodyFunc) *Service {
	if read != nil {
		s.materialBody = read
	}
	return s
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// WithLeaseTTL changes the default lease duration.
func (s *Service) WithLeaseTTL(ttl time.Duration) *Service {
	if ttl > 0 {
		s.leaseTTL = ttl
	}
	return s
}

// CreateTaskRequest is the API-facing task creation request.
type CreateTaskRequest struct {
	ProjectID     string
	TaskID        string
	ParentTaskID  string
	Kind          enum.TaskKind
	Title         string
	DescriptionMD string
	ContextMD     string
	Priority      int
	// MaxAttempts is optional. A value <= 0 means "not provided" and resolves
	// to the configured limit (platform.Config.MaxAttempts, wired through
	// Service.WithMaxAttempts); it is deliberately not a validation error, so
	// an omitted JSON field and an explicit 0 behave the same. Only a positive
	// value overrides the configuration.
	MaxAttempts int
	DependsOn   []string
}

// CreateTask validates and inserts one task.
func (s *Service) CreateTask(ctx context.Context, req CreateTaskRequest) (storev3.Task, error) {
	if strings.TrimSpace(req.ProjectID) == "" {
		return storev3.Task{}, invalid("project_id is required")
	}
	if strings.TrimSpace(req.TaskID) == "" {
		return storev3.Task{}, invalid("task_id is required")
	}
	if strings.TrimSpace(req.Title) == "" {
		return storev3.Task{}, invalid("title is required")
	}
	if !req.Kind.Valid() {
		return storev3.Task{}, invalid("kind: invalid value %d", req.Kind)
	}
	// The platform owns the two platform types (§4.3): a hand-created orchestrate
	// or settle card would fake a stage transition the state machine never made.
	if enum.IsPlatformKind(req.Kind) {
		return storev3.Task{}, invalidCode("platform_kind",
			"kind %s 是平台任务类型（编排 / 结算），由平台在阶段转移时创建，不能手工创建",
			kindLabel(s.flow, req.Kind))
	}
	for _, dep := range req.DependsOn {
		if strings.TrimSpace(dep) == "" {
			return storev3.Task{}, invalid("depends_on contains an empty task id")
		}
	}

	// A business card belongs to the project's open stage (§7.2): the store
	// resolves the stage and checks the whitelist in the insert transaction.
	task, err := storev3.CreateBusinessTask(ctx, s.st, storev3.CreateTaskInput{
		ProjectID:     req.ProjectID,
		TaskID:        req.TaskID,
		ParentTaskID:  req.ParentTaskID,
		Kind:          req.Kind,
		Title:         req.Title,
		DescriptionMD: req.DescriptionMD,
		ContextMD:     req.ContextMD,
		Priority:      req.Priority,
		MaxAttempts:   s.attemptLimit(req.MaxAttempts),
		DependsOn:     req.DependsOn,
		Now:           s.nowString(),
	})
	var kindErr *storev3.KindNotInStageError
	if errors.As(err, &kindErr) {
		return storev3.Task{}, conflictCode("kind_not_in_stage",
			"kind %s 不在阶段「%s」的白名单里；本阶段可用：%s",
			kindLabel(s.flow, kindErr.Kind), kindErr.StageLabel, whitelistText(s.flow, kindErr.Available))
	}
	return task, Translate(err)
}

// GetTask loads one task.
func (s *Service) GetTask(ctx context.Context, taskID string) (storev3.Task, error) {
	task, err := storev3.GetTask(ctx, s.st.Read(), taskID)
	return task, Translate(err)
}

// ListTasks lists tasks with filters.
func (s *Service) ListTasks(ctx context.Context, filter storev3.TaskFilter) ([]storev3.Task, error) {
	tasks, err := storev3.ListTasks(ctx, s.st.Read(), filter)
	return tasks, Translate(err)
}

// TaskReviewStates reports the current status of the given tasks. The IM card
// poller asks it before closing a card, so the answer has to come from the task
// table, not from any cached projection.
func (s *Service) TaskReviewStates(ctx context.Context, taskIDs []string) (map[string]enum.TaskStatus, error) {
	states, err := storev3.TaskReviewStates(ctx, s.st.Read(), taskIDs)
	return states, Translate(err)
}

// UpdateTaskRequest edits an unclaimed task. Every field is optional: nil means
// "not supplied" and leaves the stored value untouched, while a supplied zero
// value ("", 0) does clear it — that is the whole B4 contract in one struct.
// Title stays required when it is supplied: a card without a title cannot be
// reviewed or found in a board column.
type UpdateTaskRequest struct {
	TaskID        string
	Title         *string
	DescriptionMD *string
	ContextMD     *string
	Priority      *int
}

// UpdateTask edits only the supplied fields of a pending, ready or in-review
// task (the store owns the status gate: in_progress and terminal cards are 409).
func (s *Service) UpdateTask(ctx context.Context, req UpdateTaskRequest) (storev3.Task, error) {
	if strings.TrimSpace(req.TaskID) == "" {
		return storev3.Task{}, invalid("task_id is required")
	}
	if req.Title == nil && req.DescriptionMD == nil && req.ContextMD == nil && req.Priority == nil {
		return storev3.Task{}, invalidField("body",
			"at least one of title, description_md, context_md, priority is required")
	}
	if req.Title != nil {
		trimmed := strings.TrimSpace(*req.Title)
		if trimmed == "" {
			return storev3.Task{}, invalid("title is required")
		}
		req.Title = &trimmed
	}
	task, err := storev3.UpdateTaskContent(ctx, s.st, storev3.UpdateTaskContentInput{
		TaskID:        req.TaskID,
		Title:         req.Title,
		DescriptionMD: req.DescriptionMD,
		ContextMD:     req.ContextMD,
		Priority:      req.Priority,
		Now:           s.nowString(),
	})
	return task, Translate(err)
}

// DeleteTask removes an unclaimed task.
func (s *Service) DeleteTask(ctx context.Context, taskID string) error {
	if strings.TrimSpace(taskID) == "" {
		return invalid("task_id is required")
	}
	return Translate(storev3.DeleteTask(ctx, s.st, taskID))
}

// Claim leases the next ready task for a worker.
//
// The registry is checked before the queue, deliberately: a claim with an
// unregistered worker_id is a 409 even when no card is waiting, so a stale id
// cannot spin forever on "no work" while the operator has no way to learn it is
// not registered. The transaction repeats the check with its own projection
// guard, which covers the row disappearing between this read and the lease.
func (s *Service) Claim(ctx context.Context, workerID string, kind enum.TaskKind) (storev3.Task, error) {
	if strings.TrimSpace(workerID) == "" {
		return storev3.Task{}, invalid("worker_id is required")
	}
	if !kind.Valid() {
		return storev3.Task{}, invalid("kind: invalid value %d", kind)
	}
	if _, err := storev3.GetWorker(ctx, s.st.Read(), workerID); err != nil {
		if errors.Is(err, storev3.ErrWorkerNotFound) {
			return storev3.Task{}, workerNotRegistered(workerID)
		}
		return storev3.Task{}, Translate(err)
	}
	now := s.now()
	ulid, err := platform.NewULID(now)
	if err != nil {
		return storev3.Task{}, err
	}
	task, err := storev3.ClaimTask(ctx, s.st, storev3.ClaimInput{
		Kind:       kind,
		WorkerID:   workerID,
		LeaseID:    "l_" + ulid,
		Now:        formatTime(now),
		LeaseUntil: formatTime(now.Add(s.leaseTTL)),
	})
	if errors.Is(err, storev3.ErrWorkerNotRegistered) {
		// The row was deleted after the pre-check (retention sweep). Same
		// answer, same recovery: send a heartbeat, then claim again.
		return storev3.Task{}, workerNotRegistered(workerID)
	}
	if errors.Is(err, storev3.ErrWorkerBusy) {
		// One worker, one lease: the registry pointer is still set and the
		// unique index ux_tasks_worker_lease would reject the second lease.
		// The transaction already rolled back, so the queued card is untouched
		// and the caller gets a conflict instead of a 500 (issue #165 D-1).
		return storev3.Task{}, workerBusy(workerID)
	}
	return task, Translate(err)
}

// Renew extends a lease by the service TTL and returns the new expiry.
func (s *Service) Renew(ctx context.Context, taskID, leaseID string) (string, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseID) == "" {
		return "", invalid("task_id and lease_id are required")
	}
	now := s.now()
	until := formatTime(now.Add(s.leaseTTL))
	if err := storev3.RenewLease(ctx, s.st, taskID, leaseID, until, formatTime(now)); err != nil {
		return "", Translate(err)
	}
	return until, nil
}

// Report writes the output attachment and moves the task to in_review.
//
// A card that is already in_review takes a **resubmission** instead of a delivery
// (in_review design §4.1): it holds no lease, so a report carrying none appends
// one more output version and leaves the card in in_review — no re-claim, no
// attempt spent. Which question the lease answers therefore depends on the
// status, which is why the task is read before the lease is judged:
//
//   - in_review and no lease_id → resubmission (ReportTaskWithOutput appends the
//     version, keeps the status, records the actor on the reported event);
//   - in_review with a lease_id → 409 lease_lost, deliberately: an old client
//     retrying a delivery with the lease it used to hold must not silently turn
//     into a new version of the output;
//   - in_progress with no lease_id → 400 invalid_argument: the request is
//     malformed, it is not a lease conflict, so it must not read as one;
//   - in_progress with another lease, and every other status (pending / ready /
//     done / failed / cancelled) → 409 lease_lost, from the store's own guard.
//
// actor is the identity the caller declared (X-Actor). The resubmission records
// it in task_events.actor: a card waiting for review has no holder left, so the
// declaration is the only trace of who handed over the new version. It is a
// declaration and not an authorisation — this endpoint has no authentication.
//
// Two kinds skip the review, and they are deliberately different things:
//
//   - a settlement card (§7.4 / §7.7): its delivery is parsed and written into the
//     stage row, and the card goes straight to done — a settlement is never
//     reviewed, so it never enters in_review;
//   - any kind the running flow configures with skipReview: true (scheme 4, #209
//     §6.4): the output attachment is written and the card closes as done, with no
//     gate decision and no downstream promotion. An orchestration card is the
//     shipped example — a stage briefing is not an acceptance anybody signs.
//
// The switch is read from the flow snapshot, never from the task kind, so flipping
// it is a configuration change: flow.kinds[].skipReview (absent = reviewed).
func (s *Service) Report(ctx context.Context, taskID, leaseID, materialID, actor string) (storev3.Task, error) {
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(materialID) == "" {
		return storev3.Task{}, invalid("task_id and material_id are required")
	}
	leaseID = strings.TrimSpace(leaseID)
	materialID = strings.TrimSpace(materialID)

	// The task is read first: whether a lease belongs in this request is a
	// property of the status the row holds, not of the request alone (§4.1).
	task, err := storev3.GetTask(ctx, s.st.Read(), taskID)
	if err != nil {
		return storev3.Task{}, Translate(err)
	}
	switch {
	case task.Status == enum.InReview:
		if leaseID != "" {
			return storev3.Task{}, leaseLost(
				"task %s 处于 in_review 且已无租约：审核中的重交不能带 lease_id（in_review 不接受租约，带租约一律 409 lease_lost）",
				taskID)
		}
	case task.Status == enum.InProgress && leaseID == "":
		// Only the review stage can be reported without a lease. An in_progress
		// card is held by a worker, so a report with no lease_id is a malformed
		// request: 400, not the 409 lease_lost the store would answer with.
		return storev3.Task{}, invalidField("lease_id",
			"lease_id is required: 只有 in_review 的重交可以不带租约，in_progress 交付必须带 lease_id")
	}
	if task.Kind == enum.Settle {
		return s.reportSettle(ctx, task, leaseID, materialID)
	}
	material, err := storev3.GetMaterial(ctx, s.st.Read(), materialID)
	if err != nil {
		return storev3.Task{}, Translate(err)
	}
	in := storev3.ReportInput{
		TaskID:     taskID,
		LeaseID:    leaseID,
		MaterialID: material.ID,
		Now:        s.nowString(),
		Actor:      actor,
	}
	// The review switch decides which write model runs; both write the same output
	// attachment, they differ only in where the card lands.
	//
	// issue #250 §3.1: a no-review delivery is one of the two doors into a
	// terminal state, so the automatic settlement dispatch of the stage runs in
	// the same transaction. The switch is the cheap short-circuit: off means the
	// hook is never installed and the delivery behaves exactly as it did before.
	report := storev3.ReportTaskWithOutput
	var settle storev3.AutoSettleOutcome
	if s.flow.SkipReview(int(task.Kind)) {
		report = storev3.ReportTaskWithoutReview
		if s.stageAutoSettle {
			in.AfterDone = s.autoSettleHook(&settle)
		}
	}
	if err := report(ctx, s.st, in); err != nil {
		s.logAutoSettleFailure(taskID, err)
		// Every lease refusal of this endpoint answers 409 lease_lost (§7.2), not
		// the generic conflict the store sentinel translates to by default: a
		// worker branches on the code to stop working on the card.
		if errors.Is(err, storev3.ErrLeaseLost) {
			return storev3.Task{}, leaseLost("%s", err.Error())
		}
		return storev3.Task{}, Translate(err)
	}
	s.logAutoSettle(settle)
	return s.GetTask(ctx, taskID)
}

// leaseLost is the 409 lease_lost of POST /v1/tasks/report (§7.2). The code is
// part of the contract: a client tells "this lease is gone" from any other
// conflict by the code alone, without parsing the message.
func leaseLost(format string, args ...any) *Error {
	return conflictCode("lease_lost", format, args...)
}

// DecideRequest is one gate verdict.
type DecideRequest struct {
	TaskID     string
	Decision   enum.Decision
	MaterialID string
	DecidedBy  string
	Reason     string
}

// Decide records a gate verdict.
func (s *Service) Decide(ctx context.Context, req DecideRequest) (storev3.Task, error) {
	if strings.TrimSpace(req.TaskID) == "" {
		return storev3.Task{}, invalid("task_id is required")
	}
	if !req.Decision.Valid() {
		return storev3.Task{}, invalid("decision: invalid value %d", req.Decision)
	}
	if strings.TrimSpace(req.DecidedBy) == "" {
		return storev3.Task{}, invalid("decided_by is required")
	}
	if req.Decision == enum.Reject && strings.TrimSpace(req.Reason) == "" {
		return storev3.Task{}, invalid("reason is required on reject")
	}

	// The task type is judged before the status (§5.4). A kind the flow delivers
	// straight to done never waits in in_review, so a decide on one of its cards
	// can only be a client mistake: it answers 409 review_not_required instead of
	// the generic invalid_transition a done card would otherwise produce.
	//
	// A settlement card is asked first and keeps its own code (settle_no_review):
	// settle is skipReview by default, so skipping this step would relabel every
	// settlement mistake as review_not_required and lose the frontend's
	// "re-settle on the stage panel" copy.
	card, err := storev3.GetTask(ctx, s.st.Read(), req.TaskID)
	if err != nil {
		return storev3.Task{}, Translate(err)
	}
	if card.Kind == enum.Settle {
		return storev3.Task{}, Translate(fmt.Errorf("%w: %s", storev3.ErrSettleNoReview, req.TaskID))
	}
	if s.flow.SkipReview(int(card.Kind)) {
		return storev3.Task{}, reviewNotRequired(card)
	}

	var materialPK *int64
	if strings.TrimSpace(req.MaterialID) != "" {
		material, err := storev3.GetMaterial(ctx, s.st.Read(), req.MaterialID)
		if err != nil {
			return storev3.Task{}, Translate(err)
		}
		materialPK = &material.ID
	}

	// Config scheme 3 has no flow derivation: an approval records the verdict.
	// What happens next in the stage is the orchestration agent's job, dispatched
	// when the stage opens (§3.3 / §7.3).
	//
	// issue #250 §3.1 adds one thing and only one: the approval is a door into a
	// terminal state, so the automatic settlement dispatch of the card's stage
	// runs inside the same transaction. Its judgement and its write belong to the
	// store, so the approval stays a single write or none at all.
	var settle storev3.AutoSettleOutcome
	decide := storev3.DecideInput{
		TaskID:     req.TaskID,
		Decision:   req.Decision,
		MaterialID: materialPK,
		DecidedBy:  req.DecidedBy,
		Reason:     req.Reason,
		Now:        s.nowString(),
	}
	if s.stageAutoSettle && req.Decision == enum.Approve {
		decide.AfterApprove = s.autoSettleHook(&settle)
	}
	task, err := storev3.DecideTask(ctx, s.st, decide)
	if err != nil {
		s.logAutoSettleFailure(req.TaskID, err)
		return task, Translate(err)
	}
	s.logAutoSettle(settle)
	return task, nil
}

// Reset re-queues a failed task.
func (s *Service) Reset(ctx context.Context, taskID string) (storev3.Task, error) {
	if strings.TrimSpace(taskID) == "" {
		return storev3.Task{}, invalid("task_id is required")
	}
	if err := storev3.ResetTask(ctx, s.st, taskID, s.nowString()); err != nil {
		return storev3.Task{}, Translate(err)
	}
	return s.GetTask(ctx, taskID)
}

// Fail marks a task failed.
func (s *Service) Fail(ctx context.Context, taskID, reason string) error {
	if strings.TrimSpace(taskID) == "" {
		return invalid("task_id is required")
	}
	return Translate(storev3.FailTask(ctx, s.st, taskID, reason, s.nowString()))
}

// Cancel cancels a task.
func (s *Service) Cancel(ctx context.Context, taskID, actor string) error {
	if strings.TrimSpace(taskID) == "" {
		return invalid("task_id is required")
	}
	return Translate(storev3.CancelTask(ctx, s.st, taskID, actor, s.nowString()))
}

// ReclaimExpired returns expired leases to the pool.
func (s *Service) ReclaimExpired(ctx context.Context) (int, error) {
	n, err := storev3.ReclaimExpired(ctx, s.st, s.nowString())
	return n, Translate(err)
}

// CreateMaterialRequest inserts a material metadata row. Object storage is the
// caller's concern; the service only owns the database row and the clock.
type CreateMaterialRequest struct {
	MaterialID         string
	Kind               enum.MaterialKind
	Version            int
	Title              string
	Sha256             string
	Size               int64
	Path               string
	UploadedBy         string
	PreviousMaterialID *int64
}

// CreateMaterial inserts one material row and returns its business id.
func (s *Service) CreateMaterial(ctx context.Context, req CreateMaterialRequest) (string, error) {
	if strings.TrimSpace(req.MaterialID) == "" {
		return "", invalid("material_id is required")
	}
	if !req.Kind.Valid() {
		return "", invalid("kind: invalid value %d", req.Kind)
	}
	if strings.TrimSpace(req.Title) == "" {
		return "", invalid("title is required")
	}
	_, err := storev3.CreateMaterialRecord(ctx, s.st, storev3.CreateMaterialInput{
		MaterialID:         req.MaterialID,
		Kind:               req.Kind,
		Version:            req.Version,
		Title:              req.Title,
		Sha256:             req.Sha256,
		Size:               req.Size,
		Path:               req.Path,
		UploadedBy:         req.UploadedBy,
		PreviousMaterialID: req.PreviousMaterialID,
		Now:                s.nowString(),
	})
	if err != nil {
		return "", Translate(err)
	}
	return req.MaterialID, nil
}

// AttachRequest links a material to a project or a task.
type AttachRequest struct {
	ProjectID  string
	TaskID     string
	MaterialID string
	Role       enum.AttachmentRole
	SortNo     int
}

// Attach links a material to exactly one owner.
func (s *Service) Attach(ctx context.Context, req AttachRequest) (storev3.Attachment, error) {
	if (strings.TrimSpace(req.ProjectID) == "") == (strings.TrimSpace(req.TaskID) == "") {
		return storev3.Attachment{}, invalid("exactly one of project_id / task_id is required")
	}
	if strings.TrimSpace(req.MaterialID) == "" {
		return storev3.Attachment{}, invalid("material_id is required")
	}
	if !req.Role.Valid() {
		return storev3.Attachment{}, invalid("role: invalid value %d", req.Role)
	}
	material, err := storev3.GetMaterial(ctx, s.st.Read(), req.MaterialID)
	if err != nil {
		return storev3.Attachment{}, Translate(err)
	}
	attachment, err := storev3.Attach(ctx, s.st, storev3.AttachInput{
		ProjectID:  req.ProjectID,
		TaskID:     req.TaskID,
		MaterialID: material.ID,
		Role:       req.Role,
		SortNo:     req.SortNo,
		Now:        s.nowString(),
	})
	return attachment, Translate(err)
}

// LatestOutput returns the artifact a gate reviews.
func (s *Service) LatestOutput(ctx context.Context, taskID string) (storev3.Attachment, error) {
	attachment, err := storev3.LatestOutput(ctx, s.st.Read(), taskID)
	return attachment, Translate(err)
}

// ListEvents returns the task timeline.
func (s *Service) ListEvents(ctx context.Context, taskID string, limit int) ([]storev3.Event, error) {
	events, err := storev3.ListEvents(ctx, s.st.Read(), taskID, limit)
	return events, Translate(err)
}

// ListDecisions returns the task gate decisions.
func (s *Service) ListDecisions(ctx context.Context, taskID string, limit int) ([]storev3.Decision, error) {
	decisions, err := storev3.ListDecisions(ctx, s.st.Read(), taskID, limit)
	return decisions, Translate(err)
}

// CheckInvariants exposes the cross-row invariant check to operators.
func (s *Service) CheckInvariants(ctx context.Context) error {
	return storev3.CheckInvariants(ctx, s.st.Read())
}

func (s *Service) nowString() string { return formatTime(s.now()) }

func formatTime(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// Dependencies returns the business ids a task depends on.
func (s *Service) Dependencies(ctx context.Context, taskID string) ([]string, error) {
	deps, err := storev3.ListDependencies(ctx, s.st.Read(), taskID)
	return deps, Translate(err)
}

// Attachments returns every attachment of one task.
func (s *Service) Attachments(ctx context.Context, taskID string) ([]storev3.MaterialRef, error) {
	task, err := storev3.GetTask(ctx, s.st.Read(), taskID)
	if err != nil {
		return nil, Translate(err)
	}
	refs, err := storev3.ListTaskAttachmentRefs(ctx, s.st.Read(), task.ID)
	return refs, Translate(err)
}

// ProjectMaterials returns every material produced inside a project, optionally
// filtered by attachment role. It is derived from the tasks of the project: a
// project owns no attachment of its own. Each row carries the task_id that
// produced it (the project view groups by task).
func (s *Service) ProjectMaterials(ctx context.Context, projectID string, role *enum.AttachmentRole) ([]storev3.ProjectMaterialRef, error) {
	project, err := storev3.GetProject(ctx, s.st.Read(), projectID)
	if err != nil {
		return nil, Translate(err)
	}
	refs, err := storev3.ListProjectMaterialRefs(ctx, s.st.Read(), project.ID)
	if err != nil {
		return nil, Translate(err)
	}
	if role == nil {
		return refs, nil
	}
	filtered := make([]storev3.ProjectMaterialRef, 0, len(refs))
	for _, ref := range refs {
		if ref.Role == *role {
			filtered = append(filtered, ref)
		}
	}
	return filtered, nil
}

// LatestOutputMaterialID returns the business id of the task's latest output
// material. IM decisions need the business id, not the attachment's physical id.
func (s *Service) LatestOutputMaterialID(ctx context.Context, taskID string) (string, error) {
	attachment, err := storev3.LatestOutput(ctx, s.st.Read(), taskID)
	if err != nil {
		return "", Translate(err)
	}
	material, err := storev3.GetMaterialByID(ctx, s.st.Read(), attachment.MaterialID)
	if err != nil {
		return "", Translate(err)
	}
	return material.MaterialID, nil
}
