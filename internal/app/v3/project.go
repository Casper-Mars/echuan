package v3

import (
	"context"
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
// opens with. Non-positive values are ignored: platform.Config.normalize rejects
// them before the wiring runs, so a zero here can only be a caller bug.
func (s *ProjectService) WithMaxAttempts(n int) *ProjectService {
	if n > 0 {
		s.maxAttempts = n
	}
	return s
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
	Actor     string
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
	now := formatTime(s.now())
	stages, err := s.newStageRows(now)
	if err != nil {
		return storev3.Project{}, Translate(err)
	}
	// The first stage opens with its orchestration card (§7.3): the stage row and
	// the card are created in the project transaction, so "stage 1 is open" and
	// "stage 1 has the card that arranges its work" is one fact.
	var openCard *storev3.PlatformCard
	if len(stages) > 0 {
		card, err := orchestrateCard(s.flow, s.now(), s.maxAttempts, orchestrateRequest{
			stageLabel: stages[0].Label,
			ordinal:    1,
			total:      len(stages),
			kinds:      stages[0].KindIDs,
		})
		if err != nil {
			return storev3.Project{}, err
		}
		openCard = &card
	}
	project, err := storev3.CreateProject(ctx, s.st, storev3.CreateProjectInput{
		ProductID: req.ProductID,
		Name:      req.Name,
		ContextMD: req.ContextMD,
		Actor:     req.Actor,
		Now:       now,
		Stages:    stages,
		OpenCard:  openCard,
	})
	return project, Translate(err)
}

// newStageRows turns the configured stage sequence (flow.stages[], config scheme
// 3) into the rows the project opens with (§7.1 step 2): one ps_<ULID> per
// configured stage, in configured order. The first row opens and the rest wait —
// that split, and the ordinal, belong to the store, which writes them in the
// project's transaction.
func (s *ProjectService) newStageRows(now string) ([]storev3.NewStage, error) {
	sequence := s.flow.Stages
	out := make([]storev3.NewStage, 0, len(sequence))
	for _, stage := range sequence {
		stageID, err := newStageID(now)
		if err != nil {
			return nil, err
		}
		out = append(out, storev3.NewStage{
			StageID:     stageID,
			FlowStageID: stage.ID,
			Key:         stage.Name,
			Label:       stage.LabelOrName(),
			KindIDs:     stage.KindIDs,
		})
	}
	return out, nil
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

// UpdateProjectRequest edits the container metadata.
type UpdateProjectRequest struct {
	ProjectID string
	Name      string
	ContextMD string
	Actor     string
}

// UpdateProject edits name and background context.
func (s *ProjectService) UpdateProject(ctx context.Context, req UpdateProjectRequest) (storev3.Project, error) {
	if strings.TrimSpace(req.ProjectID) == "" {
		return storev3.Project{}, invalid("project_id is required")
	}
	if strings.TrimSpace(req.Name) == "" {
		return storev3.Project{}, invalid("name is required")
	}
	if err := storev3.UpdateProjectContext(ctx, s.st, req.ProjectID, req.Name, req.ContextMD, req.Actor, formatTime(s.now())); err != nil {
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
