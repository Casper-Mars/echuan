// Package domain holds the pure domain model: entities, value types and state
// invariants. It must not perform I/O and only depends on the standard
// library.
//
// Task-03 adds the Product entity and the shared error types; Task-04 adds the
// Project entity, the material entity and the projects.status table. The task
// state machine lives in the taskstate subpackage; the project status is only
// open/closed.
// Tasks, attempts and inbox follow in later tasks.
package domain
