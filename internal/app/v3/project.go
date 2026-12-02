package v3

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// ProjectService is the V3 project use-case layer. A project is only a
// container: name, product, background context and open/closed — plus the stage
// rows it materialises on creation (§7.1).
type ProjectService struct {
	st          *storedb.Store
	now         func() time.Time
	flow        platform.FlowConfig
	maxAttempts int
}

// NewProjectService returns a service with the real clock and the built-in
// default flow: a project created by an unwired service still gets the built-in
// three-stage sequence.
func NewProjectService(st *storedb.Store) *ProjectService {
	return &ProjectService{
		st:          st,
		now:         time.Now,
		flow:        platform.DefaultFlowProfile(),
		maxAttempts: defaultMaxAttempts,
	}
}

// WithMaxAttempts sets the attempt budget of the orchestration card a new project
// opens with, and the configured default of its pre-filled tasks. Non-positive
// values are ignored: platform.Config.normalize rejects them before the wiring
// runs, so a zero here can only be a caller bug.
func (s *ProjectService) WithMaxAttempts(n int) *ProjectService {
	if n > 0 {
		s.maxAttempts = n
	}
	return s
}

// attemptLimit resolves the attempt budget of a pre-filled task exactly like
// Service.attemptLimit resolves it for POST /v1/tasks: an explicit request value
// wins, otherwise the configured limit applies, and only an unwired service falls
// back to the default. The store's own fallback (3) is never the answer here — it
// exists to catch a caller that forgot to resolve the budget at all.
func (s *ProjectService) attemptLimit(requested int) int {
	if requested > 0 {
		return requested
	}
	if s.maxAttempts > 0 {
		return s.maxAttempts
	}
	return defaultMaxAttempts
}

// WithFlow installs the flow snapshot a new project's stage rows come from. It is
// wired once at startup (cmd/echuan), so a running process keeps the sequence it
// started with. A zero flow is ignored: it would materialise nothing.
//
// The guard looks at the stage sequence, not the kind table: the stage rows come
// from flow.Stages, and R1 guarantees a configured flow has both.
func (s *ProjectService) WithFlow(flow platform.FlowConfig) *ProjectService {
	if len(flow.Stages) > 0 {
		s.flow = flow
	}
	return s
}

// WithClock replaces the clock (tests).
func (s *ProjectService) WithClock(now func() time.Time) *ProjectService {
	s.now = now
	return s
}

// CreateProjectRequest is the API-facing project creation request.
type CreateProjectRequest struct {
	ProductID string
	Name      string
	ContextMD string
	// StartStage is the configured stage name (flow.stages[].name) the project
	// starts at (issue #209 A-1). Empty / blank means "the first stage", i.e.
	// exactly today's behaviour. A value the running flow does not know is a
	// 400 whose details.field is start_stage; no row is created.
	StartStage string
	// Tasks are the business tasks the caller pre-fills the stage with (issue
	// #229). They are validated here, then written in the project transaction in
	// their stable topological order, together with their dependency edges and
	// their attachments. A non-empty list also suppresses the stage's opening
	// orchestration card (§5); see CreateProject.
	Tasks []CreateProjectTaskRequest
	Actor string
}

// CreateProject validates and inserts one project together with its stage rows
// (§7.1). It never creates a task: the project is a container, and the stage
// that opens arranges its own work.
func (s *ProjectService) CreateProject(ctx context.Context, req CreateProjectRequest) (storev3.Project, error) {
	if strings.TrimSpace(req.ProductID) == "" {
		return storev3.Project{}, invalid("product_id is required")
	}
	if strings.TrimSpace(req.Name) == "" {
		return storev3.Project{}, invalid("name is required")
	}
	// The start position is resolved before anything is written: an unknown
	// start_stage answers 400 with no project and no stage row (§5.1).
	start, err := s.resolveStartStage(req.StartStage)
	if err != nil {
		return storev3.Project{}, err
	}
	// The task-level static checks are stage A of the combined request (§3): they
	// run before anything is written, so a rejected task list leaves no project,
	// no stage row and no task row behind.
	normalised, err := validateProjectTasks(s.flow, req.Tasks, s.now())
	if err != nil {
		return storev3.Project{}, err
	}
	// Rule (b) of §4 — a depends_on entry may name a task that already exists —
	// is the only part of the check that needs the database, so it is resolved
	// here, outside the graph function: one read-only lookup per referenced id (a
	// handful per request), no transaction, no write.
	existingTaskIDs, err := s.existingProjectTaskIDs(ctx, normalised)
	if err != nil {
		return storev3.Project{}, err
	}
	// The stable topological order (§4, AC12) is computed before the transaction
	// begins, so a self reference, a duplicate, an unknown id or a cycle is a 400
	// with nothing written — project, stage rows and tasks included.
	//
	// This is the order the write step inserts the tasks in: the same slice, in
	// the same sequence, is handed to the store (§1.3). Nothing downstream may
	// sort again — a dependency on a task of the same request only resolves
	// because orderProjectTasks put the dependency first.
	ordered, err := orderProjectTasks(normalised, existingTaskIDs)
	if err != nil {
		return storev3.Project{}, err
	}
	// The attachment checks that need no database (role, material_id present) run
	// here, before any write, and the store write model is built from the ordered
	// slice: mapping only, never a second ordering.
	taskWrites, err := s.projectTaskWrites(ordered)
	if err != nil {
		return storev3.Project{}, err
	}
	now := formatTime(s.now())
	stages, err := s.newStageRows(now, start)
	if err != nil {
		return storev3.Project{}, Translate(err)
	}
	// The first materialised stage opens with its orchestration card (§7.3): the
	// stage row and the card are created in the project transaction, so "stage N is
	// open" and "stage N has the card that arranges its work" is one fact.
	//
	// The card carries the configured position (ordinal N) and the configured
	// total (M, not the row count): a project that started at stage N of M must
	// read as "第 N/M 阶段", not "第 1/(M-N+1) 阶段" (issue #209 A-3).
	var openCard *storev3.PlatformCard
	// §5 of issue #229: whether the stage opens with its card is decided by one
	// fact and one fact only — the caller sent a non-empty tasks array. Absent,
	// explicit null and [] all mean "no pre-filled work", so one length check
	// covers the three spellings, and no start_stage / whitelist / configuration
	// condition can drift the decision.
	if len(stages) > 0 && len(req.Tasks) == 0 {
		card, err := orchestrateCard(s.flow, s.now(), s.maxAttempts, orchestrateRequest{
			stageLabel: stages[0].Label,
			ordinal:    stages[0].Ordinal,
			total:      s.StageTotal(),
			kinds:      stages[0].KindIDs,
			startFrom:  start + 1,
		})
		if err != nil {
			return storev3.Project{}, err
		}
		openCard = &card
	}
	// The tasks land in the project transaction (§1.3): the project, its stage
	// rows, the tasks, their dependency edges and their attachments are one fact,
	// so a request refused on its third task leaves no first task behind.
	project, err := storev3.CreateProject(ctx, s.st, storev3.CreateProjectInput{
		ProductID: req.ProductID,
		Name:      req.Name,
		ContextMD: req.ContextMD,
		Actor:     req.Actor,
		Now:       now,
		Stages:    stages,
		OpenCard:  openCard,
		Tasks:     taskWrites,
	})
	return project, s.translateProjectTaskWrite(err)
}

// existingProjectTaskIDs reports which of the ids the normalised tasks depend on
// already exist in the task table (§4 rule b of issue #229). It is read-only by
// design: one GetTask per id the request cannot resolve itself (a pre-filled list
// holds single digits of tasks), no transaction and nothing written. Ids that the
// request writes out are skipped — they resolve against each other — and a
// generated id is looked up like any other, because the table is the only place
// that could legitimately hold it.
//
// The function answers "which of these exist", not "is every one of them fine":
// a missing id is left out of the set and orderProjectTasks turns it into the 400
// with details.field = tasks[i].depends_on. Any other lookup failure is returned
// as it came and becomes a 500 at the boundary.
func (s *ProjectService) existingProjectTaskIDs(ctx context.Context, tasks []CreateProjectTask) (map[string]struct{}, error) {
	existing := make(map[string]struct{})
	requestIDs := make(map[string]struct{}, len(tasks))
	for _, task := range tasks {
		if !task.TaskIDGenerated {
			requestIDs[task.TaskID] = struct{}{}
		}
	}
	for _, task := range tasks {
		for _, dep := range task.DependsOn {
			// An empty entry is a validation error of the graph function, not
			// something to look up.
			if strings.TrimSpace(dep) == "" {
				continue
			}
			if _, ok := requestIDs[dep]; ok {
				continue
			}
			if _, ok := existing[dep]; ok {
				continue
			}
			if _, err := storev3.GetTask(ctx, s.st.Read(), dep); err != nil {
				if errors.Is(err, storev3.ErrTaskNotFound) {
					continue
				}
				return nil, err
			}
			existing[dep] = struct{}{}
		}
	}
	return existing, nil
}

// newStageRows turns the configured stage sequence (flow.stages[], config scheme
// 3) into the rows the project opens with (§7.1 step 2): one ps_<ULID> per
// materialised stage, in configured order, starting at index `start` (0-based).
//
// The ordinal written on the row is the configured position (start+1 .. M), not
// the position inside the slice: a project that starts at the Nth stage has rows
// N..M and its stage 1 + N - 1 is still "the Nth stage" for advance, rollback
// and the card denominators (issue #209 A-3). The first row opens and the rest
// wait — that split belongs to the store, which writes it in the project's
// transaction together with the project insert.
func (s *ProjectService) newStageRows(now string, start int) ([]storev3.NewStage, error) {
	sequence := s.flow.Stages
	if start < 0 || start >= len(sequence) {
		return nil, invalid("start_stage: no stage to materialise at position %d", start+1)
	}
	out := make([]storev3.NewStage, 0, len(sequence)-start)
	for i := start; i < len(sequence); i++ {
		stage := sequence[i]
		stageID, err := newStageID(now)
		if err != nil {
			return nil, err
		}
		out = append(out, storev3.NewStage{
			StageID:     stageID,
			FlowStageID: stage.ID,
			Key:         stage.Name,
			Label:       stage.LabelOrName(),
			Ordinal:     i + 1,
			KindIDs:     stage.KindIDs,
		})
	}
	return out, nil
}

// resolveStartStage maps start_stage (a configured stage name) onto the 0-based
// index of that stage in the configured sequence (§5.1). Blank means "the first
// stage" and is not an error: a client that sends "" asked for no start stage.
// The match is case sensitive — the name is the stage identity, not a label.
//
// A miss is a 400 whose details.field is start_stage and whose reason lists the
// names the running flow actually has: a client that guessed a stage of another
// flow has no way to recover from a bare "invalid stage".
func (s *ProjectService) resolveStartStage(raw string) (int, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return 0, nil
	}
	for i, stage := range s.flow.Stages {
		if stage.Name == name {
			return i, nil
		}
	}
	return 0, invalidField("start_stage", "unknown stage %q, want one of: %s", name, s.stageNames())
}

// StageTotal is the number of stages the running flow configures (M). It is the
// denominator every stage card and the stage list response use: a project may
// have fewer rows than that (it started mid-flow), but the sequence it belongs
// to still has M positions (issue #209 A-3).
func (s *ProjectService) StageTotal() int {
	return len(s.flow.Stages)
}

// stageNames renders the configured stage names for error messages.
func (s *ProjectService) stageNames() string {
	names := make([]string, 0, len(s.flow.Stages))
	for _, stage := range s.flow.Stages {
		names = append(names, stage.Name)
	}
	if len(names) == 0 {
		return "（无）"
	}
	return strings.Join(names, " / ")
}

// newStageID renders one stage business id (`ps_<ULID>`). The ULID is derived
// from the same clock reading the row is stamped with, like the task ids.
func newStageID(now string) (string, error) {
	t, err := time.Parse("2006-01-02T15:04:05.000Z", now)
	if err != nil {
		return "", fmt.Errorf("stage: parse time %q: %w", now, err)
	}
	ulid, err := platform.NewULID(t)
	if err != nil {
		return "", fmt.Errorf("stage: new stage id: %w", err)
	}
	return "ps_" + ulid, nil
}

// GetProject loads one project.
func (s *ProjectService) GetProject(ctx context.Context, projectID string) (storev3.Project, error) {
	if strings.TrimSpace(projectID) == "" {
		return storev3.Project{}, invalid("project_id is required")
	}
	project, err := storev3.GetProject(ctx, s.st.Read(), projectID)
	return project, Translate(err)
}

// ProjectFilter narrows ListProjects. ProductID is the product business id
// (empty means "no product filter"); AfterID is a keyset cursor walking towards
// older projects.
type ProjectFilter struct {
	Status    *enum.ProjectStatus
	ProductID string
	AfterID   int64
	Limit     int
}

// ListProjects lists projects newest first.
func (s *ProjectService) ListProjects(ctx context.Context, filter ProjectFilter) ([]storev3.Project, error) {
	projects, err := storev3.ListProjects(ctx, s.st.Read(), filter.Status, filter.ProductID, filter.AfterID, filter.Limit)
	return projects, Translate(err)
}

// UpdateProjectRequest edits the container metadata. Nil means "not supplied":
// a PATCH that sends only name keeps the project background, and one that sends
// only context_md keeps the name (B4).
type UpdateProjectRequest struct {
	ProjectID string
	Name      *string
	ContextMD *string
	Actor     string
}

// UpdateProject edits only the supplied container fields.
func (s *ProjectService) UpdateProject(ctx context.Context, req UpdateProjectRequest) (storev3.Project, error) {
	if strings.TrimSpace(req.ProjectID) == "" {
		return storev3.Project{}, invalid("project_id is required")
	}
	if req.Name == nil && req.ContextMD == nil {
		return storev3.Project{}, invalidField("body", "at least one of name, context_md is required")
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if trimmed == "" {
			return storev3.Project{}, invalid("name is required")
		}
		req.Name = &trimmed
	}
	err := storev3.UpdateProjectContext(ctx, s.st, storev3.UpdateProjectInput{
		ProjectID: req.ProjectID,
		Name:      req.Name,
		ContextMD: req.ContextMD,
		Actor:     req.Actor,
		Now:       formatTime(s.now()),
	})
	if err != nil {
		return storev3.Project{}, Translate(err)
	}
	return s.GetProject(ctx, req.ProjectID)
}

// CloseProject closes a project. Unfinished tasks are a 409 unless force is
// set; force cancels them and writes a cancelled event per task.
func (s *ProjectService) CloseProject(ctx context.Context, projectID string, force bool, actor string) error {
	if strings.TrimSpace(projectID) == "" {
		return invalid("project_id is required")
	}
	return Translate(storev3.CloseProject(ctx, s.st, projectID, force, actor, formatTime(s.now())))
}

// ReopenProject flips a closed project back to open.
func (s *ProjectService) ReopenProject(ctx context.Context, projectID, actor string) error {
	if strings.TrimSpace(projectID) == "" {
		return invalid("project_id is required")
	}
	return Translate(storev3.ReopenProject(ctx, s.st, projectID, actor, formatTime(s.now())))
}
