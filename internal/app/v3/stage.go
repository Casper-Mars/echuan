package v3

import (
	"context"
	"strings"

	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// ListStages answers GET /v1/stages?project_id=: one project's stages in
// execution order (tech design §6.1).
//
// The list is the source of truth for "which stage is current": exactly one row
// answers status = open (§6.3), so the project DTO deliberately has no
// current_stage field.
func (s *ProjectService) ListStages(ctx context.Context, projectID string) ([]storev3.ProjectStage, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, invalid("project_id is required")
	}
	stages, err := storev3.ListProjectStages(ctx, s.st.Read(), projectID)
	return stages, Translate(err)
}

// GetStage answers GET /v1/stages?id=: one stage by its business id (ps_...).
func (s *ProjectService) GetStage(ctx context.Context, stageID string) (storev3.ProjectStage, error) {
	if strings.TrimSpace(stageID) == "" {
		return storev3.ProjectStage{}, invalid("id is required")
	}
	stage, err := storev3.GetProjectStage(ctx, s.st.Read(), stageID)
	return stage, Translate(err)
}
