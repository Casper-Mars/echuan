package domain

import (
	"time"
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
