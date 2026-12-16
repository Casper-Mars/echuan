// Package v3 is the V3 application layer: it validates requests, maps
// persistence errors to HTTP-ready statuses, and composes the store calls that
// make up one use case.
package v3

import (
	"errors"
	"fmt"

	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// Error is an application error with an HTTP status and a machine-readable code
// attached. The API layer only has to read Status / Code / Message; the
// persistence layer never knows about HTTP.
//
// The code is part of the contract (tech design flow-stage-refactor-195 §6.6):
// a stage gate answers 409 with stage_has_open_cards, settle_required,
// settle_invalid, settle_no_review, stage_not_done, no_open_stage,
// kind_not_in_stage or stage_not_open, and a client decides what to do from that
// code rather than from prose.
type Error struct {
	Status  int
	Code    string
	Message string
	// Field names the request field the error is about, when the error is a
	// field-level validation failure (start_stage and friends). The API layer
	// turns it into details.field; an empty value means "not about one field".
	Field string
}

func (e *Error) Error() string { return e.Message }

// StatusOf returns the HTTP status carried by err, or 500 when err is not an
// application error.
func StatusOf(err error) int {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Status
	}
	var noWork *NoWorkError
	if errors.As(err, &noWork) {
		return 204
	}
	return 500
}

// CodeOf returns the machine-readable code carried by err ("" when err is not an
// application error). The API layer falls back to a status-derived code when it
// is empty.
func CodeOf(err error) string {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Code
	}
	return ""
}

func invalid(format string, args ...any) *Error {
	return &Error{Status: 400, Code: "invalid_argument", Message: fmt.Sprintf(format, args...)}
}

// invalidField is the 400 of a named request field: same code as invalid, plus
// the field so the response carries details.field (§5.1). Callers use it where
// the recovery is "fix that one value", not "read the message".
func invalidField(field, format string, args ...any) *Error {
	err := invalid(format, args...)
	err.Field = field
	return err
}

// withField names the request field of an existing application error, keeping
// its status, code and message. Callers use it where the answer already carries
// a message worth keeping (the kind resolver's list of usable kinds,
// platform_kind's explanation) but has to point at one field of the request
// body — a combined create-project request reports tasks[i].kind, not "kind"
// (issue #229 §6). A non-application error is returned unchanged.
func withField(err error, field string) error {
	var appErr *Error
	if !errors.As(err, &appErr) {
		return err
	}
	named := *appErr
	named.Field = field
	return &named
}

// FieldOf returns the request field carried by err ("" when err is not a
// field-level application error).
func FieldOf(err error) string {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr.Field
	}
	return ""
}

// invalidCode is the 400 with a documented code of its own (platform_kind,
// settle_invalid, ...).
func invalidCode(code, format string, args ...any) *Error {
	return &Error{Status: 400, Code: code, Message: fmt.Sprintf(format, args...)}
}

func notFound(format string, args ...any) *Error {
	return &Error{Status: 404, Code: "not_found", Message: fmt.Sprintf(format, args...)}
}

func conflict(format string, args ...any) *Error {
	return &Error{Status: 409, Code: "conflict", Message: fmt.Sprintf(format, args...)}
}

// conflictCode is the 409 with a documented code of its own (§6.6): the stage
// gate answers one code per situation so a client never has to parse a message.
func conflictCode(code, format string, args ...any) *Error {
	return &Error{Status: 409, Code: code, Message: fmt.Sprintf(format, args...)}
}

// internalCode is the 500 with a documented code of its own. It is used only
// where the failure has an operator action attached, so a bare internal is not
// enough: auto_settle_failed means the automatic settlement dispatch broke and
// the answer is to turn stage_auto_settle off (issue #250 §3.1 requirement 3),
// not to retry the request.
func internalCode(code, format string, args ...any) *Error {
	return &Error{Status: 500, Code: code, Message: fmt.Sprintf(format, args...)}
}

// workerNotRegistered is the single message both claim checks answer with: the
// pre-check (before taking a card) and the transaction own guard (a row that
// vanished between the two). The worker_id is the recovery instruction — a
// client that never sent a heartbeat is one heartbeat away from claiming.
func workerNotRegistered(workerID string) *Error {
	return conflict("worker %q 未注册，请先发一次心跳", workerID)
}

// workerBusy is the answer to a claim from a worker that still holds a card.
// One worker, one lease (ux_tasks_worker_lease): the second claim must not
// surface as a 500 from the unique index (issue #165 D-1), and the recovery is
// report (or wait for the lease to expire), never a blind retry.
func workerBusy(workerID string) *Error {
	return conflict("worker %q 已持卡（busy），同一时间只能持有一张卡；请先上报交付或等租约过期后再 claim", workerID)
}

// reviewNotRequired is the 409 of a decide on a card whose task type is
// delivered straight to done (tech design §5.4): there is no review to answer,
// so approve and reject are both refused. It carries a code of its own because
// the generic invalid_transition would read as "wrong moment, come back later",
// while the truth is "this kind is never reviewed".
//
// A settlement card keeps settle_no_review: the frontend binds that code to the
// "re-settle on the stage panel" copy, which would point an orchestration card
// at the wrong place.
func reviewNotRequired(task storev3.Task) *Error {
	return conflictCode("review_not_required",
		"task %s（%s）：本类型免审，交付即完结，不需要审核（409 review_not_required）",
		task.TaskID, task.Kind)
}

// NoWorkError is returned by Claim when the queue is empty. It carries 204 so
// the HTTP layer can answer "no content" without a body.
type NoWorkError struct{}

func (*NoWorkError) Error() string { return "no ready task" }

// IsNoWork reports whether err means "nothing to claim".
func IsNoWork(err error) bool {
	var target *NoWorkError
	return errors.As(err, &target)
}

// Translate maps a store/v3 sentinel to an application error. Unknown errors
// pass through unchanged and become 500 at the boundary.
func Translate(err error) error {
	if err == nil {
		return nil
	}
	switch {
	// The automatic settlement dispatch is asked first, before anything else and
	// in particular before the families its cause may belong to. The hook wraps
	// the original error with %w twice (fmt.Errorf("%w: %w", ...)), so a failure
	// whose cause is a not-found or a unique-violation hit those cases first and
	// would answer 404/409 — the derivation would then be indistinguishable from
	// a bad request, which is exactly what issue #250 §3.1 requirement 3 forbids.
	// The dispatch broke inside the write that closed a card: the whole write
	// rolled back, so the card is where it was (choice 甲), and the answer is an
	// operator action — turn stage_auto_settle off — not a retry.
	case errors.Is(err, storev3.ErrAutoSettleDispatch):
		return internalCode("auto_settle_failed", "%s", err.Error())
	case errors.Is(err, storev3.ErrNoWork):
		return &NoWorkError{}
	case errors.Is(err, storev3.ErrProjectNotFound), errors.Is(err, storev3.ErrProductNotFound),
		errors.Is(err, storev3.ErrTaskNotFound), errors.Is(err, storev3.ErrMaterialNotFound),
		errors.Is(err, storev3.ErrWorkerNotFound), errors.Is(err, storev3.ErrStageNotFound):
		return notFound("%s", err.Error())
	case errors.Is(err, storedb.ErrUniqueViolation):
		return conflict("%s", err.Error())
	// Stage-gate answers (§6.6): one code per situation.
	case errors.Is(err, storev3.ErrStageNotOpen):
		return conflictCode("stage_not_open", "%s", err.Error())
	case errors.Is(err, storev3.ErrStageHasOpenCards):
		return conflictCode("stage_has_open_cards", "%s", err.Error())
	case errors.Is(err, storev3.ErrSettleRequired):
		return conflictCode("settle_required", "%s", err.Error())
	case errors.Is(err, storev3.ErrSettleInvalid):
		return conflictCode("settle_invalid", "%s", err.Error())
	case errors.Is(err, storev3.ErrSettleNoReview):
		return conflictCode("settle_no_review", "%s", err.Error())
	case errors.Is(err, storev3.ErrStageNotDone):
		return conflictCode("stage_not_done", "%s", err.Error())
	case errors.Is(err, storev3.ErrNoOpenStage):
		return conflictCode("no_open_stage", "%s", err.Error())
	case errors.Is(err, storev3.ErrKindNotInStage):
		return conflictCode("kind_not_in_stage", "%s", err.Error())
	case errors.Is(err, storev3.ErrPlatformKind):
		return invalidCode("platform_kind", "%s", err.Error())
	// The approve version guard (§4.2 / §7.3 of issue #297): a missing field is
	// the client's to fix; a stale version means refresh and approve the current
	// one, so the message names it.
	case errors.Is(err, storev3.ErrReviewMaterialRequired):
		return invalidField("material_id", "%s", err.Error())
	case errors.Is(err, storev3.ErrReviewMaterialStale):
		return conflictCode("invalid_version", "%s", err.Error())
	case errors.Is(err, storev3.ErrProjectClosed),
		errors.Is(err, storev3.ErrProjectNotEmpty),
		errors.Is(err, storev3.ErrInvalidTransition),
		errors.Is(err, storev3.ErrLeaseLost),
		errors.Is(err, storev3.ErrTaskHasDependents),
		errors.Is(err, storev3.ErrInvalidAttachment):
		return conflict("%s", err.Error())
	default:
		return err
	}
}
