package domain

import (
	"time"
)

// Project status values (tech design §3.2). The integer is the canonical value
// stored in projects.status; the names are code aliases and are never
// persisted.
const (
	// StatusRequirementDraft is a freshly created project: the requirement is
	// still editable and has not been submitted for review.
	StatusRequirementDraft = 0
	// StatusRequirementReview waits for a human decision on the requirement.
	StatusRequirementReview = 1
	// StatusSpecDraft is writing the implementation spec.
	StatusSpecDraft = 2
	// StatusSpecReview waits for a human decision on the spec.
	StatusSpecReview = 3
	// StatusTasksDraft is breaking the project down into task cards.
	StatusTasksDraft = 4
	// StatusTasksReview waits for a human decision on the task batch.
	StatusTasksReview = 5
	// StatusPendingDone has every card settled but is not closed yet (the
	// umbrella task is still open).
	StatusPendingDone = 6
	// StatusCompleted is finished; terminal.
	StatusCompleted = 7
	// StatusCancelled ended without acceptance; terminal.
	StatusCancelled = 8
)

// Material kinds (tech design §3.2).
const (
	// MaterialKindRequirement holds the requirement document (kind=1).
	MaterialKindRequirement = 1
	// MaterialKindSpec holds the implementation spec (kind=2).
	MaterialKindSpec = 2
	// MaterialKindReport holds a task report (kind=3).
	MaterialKindReport = 3
	// MaterialKindPlan holds the dev plan of a breakdown card (kind=4).
	MaterialKindPlan = 4
)

// Project actions. "submit" sends the current draft for review, "decide"
// records a verdict, "cancel" aborts a project that is not terminal and
// "complete" closes a pending_done project.
//
// Two actions are internal state moves driven by the task endpoints, never by a
// human request: the first card of a tasks draft opens its review, and an
// approved batch moves to pending_done.
//
// Completion is the opposite case: it has no internal trigger at all. A settled
// pending_done project stays there until a human calls the complete endpoint,
// which is the only writer of the 6→7 edge (issue #39).
const (
	// ProjectActionSubmit moves a draft to its review gate.
	ProjectActionSubmit = "submit"
	// ProjectActionDecide records an approve/reject verdict.
	ProjectActionDecide = "decide"
	// ProjectActionCancel moves any non-terminal project to cancelled.
	ProjectActionCancel = "cancel"
	// ProjectActionAddFirstTask moves a tasks draft to tasks review.
	ProjectActionAddFirstTask = "add_first_task"
	// ProjectActionReviewTasks moves a reviewed batch to pending_done.
	ProjectActionReviewTasks = "review_tasks"
	// ProjectActionComplete closes a pending_done project. It is triggered by a
	// human request only; no card decision advances the project any more.
	ProjectActionComplete = "complete"
)

// Material is one version of a material chain. The bytes live in the
// content-addressed object store; SHA256/Size describe them and are what the
// API exposes.
//
// Path is deliberately absent: it is a storage detail owned by the store
// package and the domain layer performs no I/O.
type Material struct {
	MaterialID string
	Kind       int
	Version    int
	Title      string
	SHA256     string
	Size       int64
	UploadedBy string
	CreateTime time.Time
}

// WorkItemStats summarises the work items of one project.
//
// ByState is only filled in by the detail endpoint (the list stays a single
// query); Done counts items whose state is "accepted".
type WorkItemStats struct {
	Total   int64
	Done    int64
	ByState map[string]int64
}

// Project is one requirement being tracked to completion.
//
// ID is the physical row id and stays internal (it only surfaces inside the
// opaque list cursor); ProjectID ("APP-1") is the business id used by the API.
// RequirementMaterialID/SpecMaterialID are physical material ids, 0 when the
// pointer is empty.
type Project struct {
	ID        int64
	ProjectID string
	ProductID string
	SeqNo     int
	Title     string
	// DevBranch is the project's single feature branch, e.g.
	// "feat/app-1-social-login". Empty means "not generated yet": the platform
	// generates it on create and lazily backfills old rows on first dispatch.
	DevBranch             string
	Status                int
	Reason                string
	LastActor             string
	Version               int
	TasksReviewReason     string
	TasksReviewRejectedAt string
	RequirementMaterialID int64
	SpecMaterialID        int64
	WorkItemStats         WorkItemStats
	CreateTime            time.Time
	UpdateTime            time.Time
}

// ProjectDetail is a project plus the material metadata the detail endpoint
// returns. Requirement/Spec are nil when the pointer is empty.
//
// The bodies are deliberately absent: a detail response is a fixed-size
// metadata document, and clients load the bytes from GET /v1/materials using
// Requirement.MaterialID or Spec.MaterialID. That keeps a multi-megabyte
// requirement from being re-serialised on every poll.
type ProjectDetail struct {
	Project     Project
	Requirement *Material
	Spec        *Material
}
