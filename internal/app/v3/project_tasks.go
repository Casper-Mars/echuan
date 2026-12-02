package v3

import (
	"fmt"
	"strings"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// The combined create-project request (tech design issue #229): POST /v1/projects
// may carry the stage's initial business tasks, each with its attachments. This
// file owns the stage-A work of that feature — the in-memory static validation
// that runs before any write. Persisting the tasks, the dependency graph, the
// stage whitelist and the material lookups belong to the following cards of the
// same split and are deliberately absent here.

// CreateProjectTaskRequest is one pre-filled task of a create-project request.
// The fields mirror POST /v1/tasks minus project_id (the project is the one
// being created). Kind stays the client spelling: it is resolved here, against
// the running flow, exactly like POST /v1/tasks resolves it.
type CreateProjectTaskRequest struct {
	TaskID        string
	ParentTaskID  string
	Kind          string
	Title         string
	DescriptionMD string
	ContextMD     string
	Priority      int
	MaxAttempts   int
	DependsOn     []string
	// Attachments is carried through untouched: decoding it is this card's
	// business, role validity and material existence are the next card's.
	Attachments []CreateProjectTaskAttachment
}

// CreateProjectTaskAttachment is one attachment of a pre-filled task. Role and
// MaterialID are validated by the write step (material existence, role set),
// never here: this stage touches no database.
type CreateProjectTaskAttachment struct {
	MaterialID string
	Role       string
	SortNo     int
}

// CreateProjectTask is one normalised pre-filled task: the kind resolved to its
// id, the task id present (generated when the client omitted it). It is the input
// of the write step that a later card implements — nothing persists it yet.
type CreateProjectTask struct {
	TaskID        string
	ParentTaskID  string
	Kind          enum.TaskKind
	Title         string
	DescriptionMD string
	ContextMD     string
	Priority      int
	MaxAttempts   int
	DependsOn     []string
	Attachments   []CreateProjectTaskAttachment
}

// validateProjectTasks is the stage-A static validation of a combined request
// (tech design issue #229 §3): pure, in-memory, and therefore callable with no
// store — which is also what makes the generated task ids and the in-request
// duplicate check assertable before the write path exists.
//
// Per task the order is kind → title → task_id: the kind is resolved first (a
// platform task type is refused next, before the configuration is trusted for
// anything else), then the title must be non-blank, then the id is generated when
// the client omitted it and checked against the ids seen so far. The first
// offending task wins, and the error names that task by its real index
// (tasks[i].kind and friends, §6 of the design).
//
// Not checked here, on purpose — each needs the database and belongs to a later
// card of the split: depends_on existence / self reference / cycles, the stage
// whitelist, the attachments' material existence and role. A request that passes
// this function can still be refused by the write step.
func validateProjectTasks(flow platform.FlowConfig, tasks []CreateProjectTaskRequest, now time.Time) ([]CreateProjectTask, error) {
	normalised := make([]CreateProjectTask, 0, len(tasks))
	// seen maps a task id of this request onto the index that claimed it, so a
	// duplicate is reported on the later task and names the earlier one (§4).
	seen := make(map[string]int, len(tasks))
	for i, task := range tasks {
		kind, err := resolveKindInFlow(flow, task.Kind)
		if err != nil {
			// The resolver's message (usable kinds included) is kept verbatim;
			// only the field changes, because in a combined request the offending
			// value is tasks[i].kind, not the body's top-level kind.
			return nil, withField(err, projectTaskField(i, "kind"))
		}
		// The platform owns the two platform types (§4.3 of the stage design): a
		// pre-filled orchestrate or settle card would fake a stage transition the
		// state machine never made. Same rule and same message as POST /v1/tasks.
		if enum.IsPlatformKind(kind) {
			return nil, withField(invalidCode("platform_kind",
				"kind %s 是平台任务类型（编排 / 结算），由平台在阶段转移时创建，不能手工创建",
				kindLabel(flow, kind)), projectTaskField(i, "kind"))
		}
		if strings.TrimSpace(task.Title) == "" {
			return nil, invalidField(projectTaskField(i, "title"), "title is required")
		}
		taskID := strings.TrimSpace(task.TaskID)
		if taskID == "" {
			// Absent id: the platform generates one, exactly like POST /v1/tasks.
			// A generated id cannot be referenced from depends_on (§4), which is a
			// consequence of the caller not knowing it — nothing to check here.
			generated, err := newTaskID(now)
			if err != nil {
				return nil, err
			}
			taskID = generated
		}
		if earlier, ok := seen[taskID]; ok {
			return nil, invalidField(projectTaskField(i, "task_id"),
				"task_id %q 与 tasks[%d] 重复；同一请求内每条任务的 task_id 必须唯一", taskID, earlier)
		}
		seen[taskID] = i

		normalised = append(normalised, CreateProjectTask{
			TaskID:        taskID,
			ParentTaskID:  task.ParentTaskID,
			Kind:          kind,
			Title:         task.Title,
			DescriptionMD: task.DescriptionMD,
			ContextMD:     task.ContextMD,
			Priority:      task.Priority,
			MaxAttempts:   task.MaxAttempts,
			DependsOn:     task.DependsOn,
			Attachments:   task.Attachments,
		})
	}
	return normalised, nil
}

// projectTaskField renders one field of a pre-filled task as the contract spells
// it in details.field: the real index, never the literal "tasks[i]".
func projectTaskField(index int, name string) string {
	return fmt.Sprintf("tasks[%d].%s", index, name)
}
