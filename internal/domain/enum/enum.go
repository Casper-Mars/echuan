// Package enum is the single source of truth for every persisted enumeration
// in the V3 schema.
//
// Rules (tech design v2.0 §2.1):
//   - every value is an int that starts at 1; 0 is never valid;
//   - the database stores the integer, the JSON boundary uses the string name;
//   - business code must use these constants, never a bare number;
//   - a new value must be added here, in the SQL CHECK and in the tests at the
//     same time.
package enum

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"sort"
)

// ── projects.status ─────────────────────────────────────────────────────

// ProjectStatus is projects.status.
type ProjectStatus int

const (
	ProjectOpen   ProjectStatus = 1
	ProjectClosed ProjectStatus = 2
)

var projectStatusNames = map[ProjectStatus]string{
	ProjectOpen:   "open",
	ProjectClosed: "closed",
}

func (v ProjectStatus) String() string { return nameOf(projectStatusNames, v) }
func (v ProjectStatus) Valid() bool    { return validOf(projectStatusNames, v) }
func (v ProjectStatus) Value() (driver.Value, error) {
	return valueOf(v, projectStatusNames, "project status")
}
func (v ProjectStatus) MarshalJSON() ([]byte, error) {
	return marshalOf(v, projectStatusNames, "project status")
}
func (v *ProjectStatus) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, projectStatusNames, "project status")
}
func (v *ProjectStatus) Scan(src any) error {
	return scanOf(src, v, projectStatusNames, "project status")
}

// ParseProjectStatus parses the JSON/database string name.
func ParseProjectStatus(s string) (ProjectStatus, error) {
	return parseOf(projectStatusNames, "project status", s)
}

// ProjectStatuses returns all values in numeric order.
func ProjectStatuses() []ProjectStatus { return valuesOf(projectStatusNames) }

// ── project_stages.status ───────────────────────────────────────────────

// StageStatus is project_stages.status: the three states of one stage row.
//
// The database only has three states. The fourth badge the UI shows ("rolled
// back") is derived from status = pending plus a suspended note in notes_json
// (tech design §8.5), so it must not become a fourth value here.
type StageStatus int

const (
	// StagePending waits for its predecessor: nothing is dispatched yet.
	StagePending StageStatus = 1
	// StageOpen is the current stage. At most one per project
	// (ux_project_stages_open).
	StageOpen StageStatus = 2
	// StageDone was finished by a human decision.
	StageDone StageStatus = 3
)

var stageStatusNames = map[StageStatus]string{
	StagePending: "pending",
	StageOpen:    "open",
	StageDone:    "done",
}

func (v StageStatus) String() string { return nameOf(stageStatusNames, v) }
func (v StageStatus) Valid() bool    { return validOf(stageStatusNames, v) }
func (v StageStatus) Value() (driver.Value, error) {
	return valueOf(v, stageStatusNames, "stage status")
}
func (v StageStatus) MarshalJSON() ([]byte, error) {
	return marshalOf(v, stageStatusNames, "stage status")
}
func (v *StageStatus) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, stageStatusNames, "stage status")
}
func (v *StageStatus) Scan(src any) error {
	return scanOf(src, v, stageStatusNames, "stage status")
}

// ParseStageStatus parses the JSON/database string name.
func ParseStageStatus(s string) (StageStatus, error) {
	return parseOf(stageStatusNames, "stage status", s)
}

// StageStatuses returns all values in numeric order.
func StageStatuses() []StageStatus { return valuesOf(stageStatusNames) }

// ── tasks.kind / worker_kinds.kind / gate_decisions.gate ─────────────────

// TaskKind is the task type — the workflow stage id.
//
// The vocabulary is owned by the flow configuration (ADR-0003 D2″), not by this
// package: a configured flow may add a stage whose id this package has never
// heard of. So Valid only requires a positive id (the schema CHECK is  kind > 0),
// while the four built-in stages keep their names for logs and for the
// requirement→design audit rule string. Resolving a stage name to its id is the
// flow configuration's job; ParseTaskKind below still only knows the built-in
// four, which is what keeps the existing HTTP contract unchanged.
type TaskKind int

const (
	Requirement TaskKind = 1
	Design      TaskKind = 2
	Breakdown   TaskKind = 3
	Dev         TaskKind = 4
	// Orchestrate is the platform task type 编排 (id 5): the work item a stage
	// hands to the orchestration agent when it opens (§4.3). Only the platform
	// creates it, it never enters a stage whitelist and it never waits for a
	// gate review.
	Orchestrate TaskKind = 5
	// Settle is the platform task type 结算 (id 6): the work item that asks the
	// orchestration agent to write a stage's handoff summary and issue list.
	// Delivered means done — it never enters in_review (§4.3 / §7.4).
	Settle TaskKind = 6
)

// taskKindNames are the four business task types. They are also the built-in
// default flow ids, which is why TaskKinds() keeps returning exactly these four.
var taskKindNames = map[TaskKind]string{
	Requirement: "requirement",
	Design:      "design",
	Breakdown:   "breakdown",
	Dev:         "dev",
}

// platformKindNames are the two platform task types. They are deliberately not in
// taskKindNames: TaskKinds() feeds the built-in default flow, which must keep
// describing business types only. Everything that has to *name* a task kind
// (String, JSON, parsing) consults both maps (taskKindName below).
var platformKindNames = map[TaskKind]string{
	Orchestrate: "orchestrate",
	Settle:      "settle",
}

// taskKindName resolves a kind against the business names first and the platform
// names second.
func taskKindName(v TaskKind) string {
	if name, ok := taskKindNames[v]; ok {
		return name
	}
	if name, ok := platformKindNames[v]; ok {
		return name
	}
	return fmt.Sprintf("invalid(%d)", int(v))
}

func (v TaskKind) String() string { return taskKindName(v) }

// Valid reports whether v is a legal stage id: any positive integer. 0 stays
// illegal because it is the Go zero value and the schema rejects it.
func (v TaskKind) Valid() bool { return v > 0 }

// Value renders the kind as the integer stored in the database.
func (v TaskKind) Value() (driver.Value, error) {
	if !v.Valid() {
		return nil, fmt.Errorf("task kind: invalid value %d", int(v))
	}
	return int64(v), nil
}

// MarshalJSON renders both the business and the platform names: a platform task
// in a response body must not degrade to invalid(5).
func (v TaskKind) MarshalJSON() ([]byte, error) {
	if name, ok := taskKindNames[v]; ok {
		return json.Marshal(name)
	}
	if name, ok := platformKindNames[v]; ok {
		return json.Marshal(name)
	}
	return nil, fmt.Errorf("task kind: invalid value %d", int(v))
}

// UnmarshalJSON parses both the business and the platform names.
func (v *TaskKind) UnmarshalJSON(b []byte) error {
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return fmt.Errorf("task kind: %w", err)
	}
	value, err := parseTaskKindName(name)
	if err != nil {
		return err
	}
	*v = value
	return nil
}

// Scan reads the integer column. Any positive id is accepted, including stages
// this binary has no name for (a flow configured after this build).
func (v *TaskKind) Scan(src any) error {
	value, err := scanInt(src, "task kind")
	if err != nil {
		return err
	}
	if value <= 0 {
		return fmt.Errorf("task kind: invalid value %d", value)
	}
	*v = TaskKind(value)
	return nil
}

// ParseTaskKind parses the JSON string name. The four built-in business names and
// the two platform names (orchestrate / settle) resolve here; a *configured* kind
// name is mapped by the flow configuration, which is the only place that knows it.
func ParseTaskKind(s string) (TaskKind, error) { return parseTaskKindName(s) }

// parseTaskKindName resolves a name against the business and the platform tables.
func parseTaskKindName(s string) (TaskKind, error) {
	for value, name := range taskKindNames {
		if name == s {
			return value, nil
		}
	}
	for value, name := range platformKindNames {
		if name == s {
			return value, nil
		}
	}
	return 0, fmt.Errorf("%s: unknown value %q", "task kind", s)
}

// TaskKinds returns the four built-in business values in numeric order. It is the
// built-in default flow, not the whole legal set (see Valid): the platform task
// types 5/6 are returned by PlatformTaskKinds instead, so nothing that builds the
// default flow from TaskKinds() starts listing them.
func TaskKinds() []TaskKind { return valuesOf(taskKindNames) }

// PlatformTaskKinds returns the two platform task types (orchestrate, settle) in
// numeric order.
func PlatformTaskKinds() []TaskKind { return valuesOf(platformKindNames) }

// IsPlatformKind reports whether a kind is a platform task type (5 or 6). It is
// the one predicate the business code should use instead of comparing against the
// constants, because "is a platform task" is a policy question (§4.3): such a task
// never enters a stage whitelist, is never created by hand and never blocks a
// stage from completing.
func IsPlatformKind(v TaskKind) bool {
	_, ok := platformKindNames[v]
	return ok
}

// ── tasks.status ────────────────────────────────────────────────────────

// TaskStatus is the task business state. See tech design §3.2:
// pending waits for dependencies, ready is dispatchable, in_progress holds a
// lease, in_review waits for a gate decision, done/failed/cancelled are
// terminal.
type TaskStatus int

const (
	Pending    TaskStatus = 1
	Ready      TaskStatus = 2
	InProgress TaskStatus = 3
	InReview   TaskStatus = 4
	Done       TaskStatus = 5
	Failed     TaskStatus = 6
	Cancelled  TaskStatus = 7
)

var taskStatusNames = map[TaskStatus]string{
	Pending:    "pending",
	Ready:      "ready",
	InProgress: "in_progress",
	InReview:   "in_review",
	Done:       "done",
	Failed:     "failed",
	Cancelled:  "cancelled",
}

func (v TaskStatus) String() string { return nameOf(taskStatusNames, v) }
func (v TaskStatus) Valid() bool    { return validOf(taskStatusNames, v) }
func (v TaskStatus) Value() (driver.Value, error) {
	return valueOf(v, taskStatusNames, "task status")
}
func (v TaskStatus) MarshalJSON() ([]byte, error) {
	return marshalOf(v, taskStatusNames, "task status")
}
func (v *TaskStatus) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, taskStatusNames, "task status")
}
func (v *TaskStatus) Scan(src any) error {
	return scanOf(src, v, taskStatusNames, "task status")
}

// ParseTaskStatus parses the JSON/database string name.
func ParseTaskStatus(s string) (TaskStatus, error) {
	return parseOf(taskStatusNames, "task status", s)
}

// TaskStatuses returns all values in numeric order.
func TaskStatuses() []TaskStatus { return valuesOf(taskStatusNames) }

// ── materials.kind ──────────────────────────────────────────────────────

// MaterialKind is the material content category. It only affects rendering; it
// never drives the workflow.
type MaterialKind int

const (
	MaterialRequirement MaterialKind = 1
	MaterialDesign      MaterialKind = 2
	MaterialPlan        MaterialKind = 3
	MaterialReport      MaterialKind = 4
	MaterialContext     MaterialKind = 5
	MaterialOther       MaterialKind = 6
)

var materialKindNames = map[MaterialKind]string{
	MaterialRequirement: "requirement",
	MaterialDesign:      "design",
	MaterialPlan:        "plan",
	MaterialReport:      "report",
	MaterialContext:     "context",
	MaterialOther:       "other",
}

func (v MaterialKind) String() string { return nameOf(materialKindNames, v) }
func (v MaterialKind) Valid() bool    { return validOf(materialKindNames, v) }
func (v MaterialKind) Value() (driver.Value, error) {
	return valueOf(v, materialKindNames, "material kind")
}
func (v MaterialKind) MarshalJSON() ([]byte, error) {
	return marshalOf(v, materialKindNames, "material kind")
}
func (v *MaterialKind) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, materialKindNames, "material kind")
}
func (v *MaterialKind) Scan(src any) error {
	return scanOf(src, v, materialKindNames, "material kind")
}

// ParseMaterialKind parses the JSON/database string name.
func ParseMaterialKind(s string) (MaterialKind, error) {
	return parseOf(materialKindNames, "material kind", s)
}

// MaterialKinds returns all values in numeric order.
func MaterialKinds() []MaterialKind { return valuesOf(materialKindNames) }

// ── attachments.role ────────────────────────────────────────────────────

// AttachmentRole tells a reference input from a deliverable.
type AttachmentRole int

const (
	Input  AttachmentRole = 1
	Output AttachmentRole = 2
)

var attachmentRoleNames = map[AttachmentRole]string{
	Input:  "input",
	Output: "output",
}

func (v AttachmentRole) String() string { return nameOf(attachmentRoleNames, v) }
func (v AttachmentRole) Valid() bool    { return validOf(attachmentRoleNames, v) }
func (v AttachmentRole) Value() (driver.Value, error) {
	return valueOf(v, attachmentRoleNames, "attachment role")
}
func (v AttachmentRole) MarshalJSON() ([]byte, error) {
	return marshalOf(v, attachmentRoleNames, "attachment role")
}
func (v *AttachmentRole) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, attachmentRoleNames, "attachment role")
}
func (v *AttachmentRole) Scan(src any) error {
	return scanOf(src, v, attachmentRoleNames, "attachment role")
}

// ParseAttachmentRole parses the JSON/database string name.
func ParseAttachmentRole(s string) (AttachmentRole, error) {
	return parseOf(attachmentRoleNames, "attachment role", s)
}

// AttachmentRoles returns all values in numeric order.
func AttachmentRoles() []AttachmentRole { return valuesOf(attachmentRoleNames) }

// ── gate_decisions.decision ─────────────────────────────────────────────

// Decision is one human verdict on a task gate.
type Decision int

const (
	Approve Decision = 1
	Reject  Decision = 2
)

var decisionNames = map[Decision]string{
	Approve: "approve",
	Reject:  "reject",
}

func (v Decision) String() string { return nameOf(decisionNames, v) }
func (v Decision) Valid() bool    { return validOf(decisionNames, v) }
func (v Decision) Value() (driver.Value, error) {
	return valueOf(v, decisionNames, "decision")
}
func (v Decision) MarshalJSON() ([]byte, error) {
	return marshalOf(v, decisionNames, "decision")
}
func (v *Decision) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, decisionNames, "decision")
}
func (v *Decision) Scan(src any) error { return scanOf(src, v, decisionNames, "decision") }

// ParseDecision parses the JSON/database string name.
func ParseDecision(s string) (Decision, error) { return parseOf(decisionNames, "decision", s) }

// Decisions returns all values in numeric order.
func Decisions() []Decision { return valuesOf(decisionNames) }

// ── task_events.event ───────────────────────────────────────────────────

// Event is the append-only task event type.
type Event int

const (
	EventCreated        Event = 1
	EventClaimed        Event = 2
	EventRenewed        Event = 3
	EventReported       Event = 4
	EventApproved       Event = 5
	EventRejected       Event = 6
	EventFailed         Event = 7
	EventCancelled      Event = 8
	EventFlowAutoCreate Event = 9
	EventPromoted       Event = 10
	EventReset          Event = 11
)

var eventNames = map[Event]string{
	EventCreated:        "created",
	EventClaimed:        "claimed",
	EventRenewed:        "renewed",
	EventReported:       "reported",
	EventApproved:       "approved",
	EventRejected:       "rejected",
	EventFailed:         "failed",
	EventCancelled:      "cancelled",
	EventFlowAutoCreate: "flow.auto_create",
	EventPromoted:       "promoted",
	EventReset:          "reset",
}

func (v Event) String() string { return nameOf(eventNames, v) }
func (v Event) Valid() bool    { return validOf(eventNames, v) }
func (v Event) Value() (driver.Value, error) {
	return valueOf(v, eventNames, "task event")
}
func (v Event) MarshalJSON() ([]byte, error) {
	return marshalOf(v, eventNames, "task event")
}
func (v *Event) UnmarshalJSON(b []byte) error { return unmarshalOf(b, v, eventNames, "task event") }
func (v *Event) Scan(src any) error           { return scanOf(src, v, eventNames, "task event") }

// ParseEvent parses the JSON/database string name.
func ParseEvent(s string) (Event, error) { return parseOf(eventNames, "task event", s) }

// Events returns all values in numeric order.
func Events() []Event { return valuesOf(eventNames) }

// ── workers.state ───────────────────────────────────────────────────────

// WorkerState is workers.state.
type WorkerState int

const (
	WorkerIdle WorkerState = 1
	WorkerBusy WorkerState = 2
)

var workerStateNames = map[WorkerState]string{
	WorkerIdle: "idle",
	WorkerBusy: "busy",
}

func (v WorkerState) String() string { return nameOf(workerStateNames, v) }
func (v WorkerState) Valid() bool    { return validOf(workerStateNames, v) }
func (v WorkerState) Value() (driver.Value, error) {
	return valueOf(v, workerStateNames, "worker state")
}
func (v WorkerState) MarshalJSON() ([]byte, error) {
	return marshalOf(v, workerStateNames, "worker state")
}
func (v *WorkerState) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, workerStateNames, "worker state")
}
func (v *WorkerState) Scan(src any) error {
	return scanOf(src, v, workerStateNames, "worker state")
}

// ParseWorkerState parses the JSON/database string name.
func ParseWorkerState(s string) (WorkerState, error) {
	return parseOf(workerStateNames, "worker state", s)
}

// WorkerStates returns all values in numeric order.
func WorkerStates() []WorkerState { return valuesOf(workerStateNames) }

// ── im_card.subject_kind ────────────────────────────────────────────────

// SubjectKind is the IM card subject type.
type SubjectKind int

const (
	SubjectProject SubjectKind = 1
	SubjectTask    SubjectKind = 2
)

var subjectKindNames = map[SubjectKind]string{
	SubjectProject: "project",
	SubjectTask:    "task",
}

func (v SubjectKind) String() string { return nameOf(subjectKindNames, v) }
func (v SubjectKind) Valid() bool    { return validOf(subjectKindNames, v) }
func (v SubjectKind) Value() (driver.Value, error) {
	return valueOf(v, subjectKindNames, "subject kind")
}
func (v SubjectKind) MarshalJSON() ([]byte, error) {
	return marshalOf(v, subjectKindNames, "subject kind")
}
func (v *SubjectKind) UnmarshalJSON(b []byte) error {
	return unmarshalOf(b, v, subjectKindNames, "subject kind")
}
func (v *SubjectKind) Scan(src any) error {
	return scanOf(src, v, subjectKindNames, "subject kind")
}

// ParseSubjectKind parses the JSON/database string name.
func ParseSubjectKind(s string) (SubjectKind, error) {
	return parseOf(subjectKindNames, "subject kind", s)
}

// SubjectKinds returns all values in numeric order.
func SubjectKinds() []SubjectKind { return valuesOf(subjectKindNames) }

// ── generic helpers ─────────────────────────────────────────────────────

func nameOf[T ~int](names map[T]string, v T) string {
	if name, ok := names[v]; ok {
		return name
	}
	return fmt.Sprintf("invalid(%d)", int(v))
}

func validOf[T ~int](names map[T]string, v T) bool {
	_, ok := names[v]
	return ok
}

func parseOf[T ~int](names map[T]string, field, s string) (T, error) {
	for v, name := range names {
		if name == s {
			return v, nil
		}
	}
	var zero T
	return zero, fmt.Errorf("%s: unknown value %q", field, s)
}

func valuesOf[T ~int](names map[T]string) []T {
	values := make([]T, 0, len(names))
	for v := range names {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values
}

func valueOf[T ~int](v T, names map[T]string, field string) (driver.Value, error) {
	if !validOf(names, v) {
		return nil, fmt.Errorf("%s: invalid value %d", field, int(v))
	}
	return int64(v), nil
}

// scanInt converts one scanned database value into an int64. It is shared by
// the closed enums (via scanOf, which then looks the value up in the name map)
// and by the open ones such as TaskKind, whose legal set is a range and not a
// fixed name map.
func scanInt(src any, field string) (int64, error) {
	switch raw := src.(type) {
	case int64:
		return raw, nil
	case int:
		return int64(raw), nil
	case []byte:
		var value int64
		if _, err := fmt.Sscan(string(raw), &value); err != nil {
			return 0, fmt.Errorf("%s: scan %q: %w", field, string(raw), err)
		}
		return value, nil
	case string:
		var value int64
		if _, err := fmt.Sscan(raw, &value); err != nil {
			return 0, fmt.Errorf("%s: scan %q: %w", field, raw, err)
		}
		return value, nil
	case nil:
		return 0, fmt.Errorf("%s: cannot scan NULL", field)
	default:
		return 0, fmt.Errorf("%s: unsupported scan type %T", field, src)
	}
}

func scanOf[T ~int](src any, dst *T, names map[T]string, field string) error {
	value, err := scanInt(src, field)
	if err != nil {
		return err
	}
	converted := T(value)
	if !validOf(names, converted) {
		return fmt.Errorf("%s: invalid value %d", field, value)
	}
	*dst = converted
	return nil
}

func marshalOf[T ~int](v T, names map[T]string, field string) ([]byte, error) {
	if !validOf(names, v) {
		return nil, fmt.Errorf("%s: invalid value %d", field, int(v))
	}
	return json.Marshal(names[v])
}

func unmarshalOf[T ~int](b []byte, dst *T, names map[T]string, field string) error {
	var name string
	if err := json.Unmarshal(b, &name); err != nil {
		return fmt.Errorf("%s: %w", field, err)
	}
	value, err := parseOf(names, field, name)
	if err != nil {
		return err
	}
	*dst = value
	return nil
}
