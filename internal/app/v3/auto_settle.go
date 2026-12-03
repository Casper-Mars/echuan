package v3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The automatic settlement dispatch (issue #250 §3.1).
//
// The derivative runs inside the write transaction that closes a business card,
// so there is no door into a terminal state that can forget to settle its stage.
// Two doors reach it today: an approval (Service.Decide) and a no-review
// delivery (Service.Report). Both hand the store the same hook below, and the
// store decides whether the six conditions of PRD §4.1 hold — the switch here is
// only the cheap short-circuit, never a second copy of the judgement.

// platformActor is the identity the platform writes on the timeline when it is
// the one acting. It is a name, not a role: the dispatch source has a field of
// its own (§3.4), so the actor stays readable instead of encoding the source.
const platformActor = "platform"

// autoSettleHook returns the store hook that dispatches the settlement of the
// card's stage after the card reached a terminal state. The hook itself writes
// nothing — no log line, no external call: it runs inside a write transaction
// that may still roll back. The outcome is handed back through *out and logged by
// the caller once the transaction ended (§10 of the issue #250 plan).
//
// An error is wrapped in storev3.ErrAutoSettleDispatch on purpose — it is what
// makes the failure distinguishable from "the request was wrong" (§3.1
// requirement 3): the client sees its own error code, the operator sees an event
// of its own in the log. The wrapper carries the cause with %w as well, so the
// application Translate must decide by this sentinel *before* looking at the
// cause's own family.
func (s *Service) autoSettleHook(out *storev3.AutoSettleOutcome) func(context.Context, *sql.Tx, storev3.Task) error {
	// One clock read for the whole derivation: the note timestamp and the card
	// text must describe the same moment, not two calls a few microseconds apart.
	now := s.now()
	return func(ctx context.Context, tx *sql.Tx, task storev3.Task) error {
		got, err := storev3.AutoSettleStageTx(ctx, tx, storev3.AutoSettleInput{
			TaskID: task.TaskID,
			Actor:  platformActor,
			Now:    formatTime(now),
			Render: s.settleCardRenderAt(now),
		})
		if err != nil {
			return fmt.Errorf("%w: %w", storev3.ErrAutoSettleDispatch, err)
		}
		*out = got
		return nil
	}
}

// settleCardRenderAt renders the settlement card inside the dispatch transaction,
// on the stage state that transaction has already written. It is the same
// renderer the manual button uses (settleCard), at the one instant the derivation
// was triggered by, so a dispatched card is indistinguishable from a
// hand-dispatched one.
func (s *Service) settleCardRenderAt(at time.Time) storev3.SettleCardRender {
	return func(stage storev3.ProjectStage, tasks []storev3.Task) (storev3.PlatformCard, error) {
		return settleCard(s.flow, at, s.attemptLimit(0), stage.Label, stage.Ordinal, stageTotal(s.flow), tasks)
	}
}

// logAutoSettle writes the one structured line per automatic decision (§10 of the
// issue #250 plan): auto-dispatch, or auto-skip naming the condition that said no.
//
// Two kinds of outcome log nothing: a zero outcome (the hook was never installed)
// and the stage-less skips of the store (a platform card, or a card written before
// the stage layer — see logAutoSettleFailure for the failure case). Without a
// stage id the line carries no condition a reader could act on and only dilutes
// the lines that do.
func (s *Service) logAutoSettle(out storev3.AutoSettleOutcome) {
	if out.StageID == "" {
		return
	}
	args := []any{"stage_id", out.StageID, "project", out.ProjectCode}
	switch {
	case out.Dispatched:
		s.logger.Info("stage_settle", append(args,
			"event", "auto-dispatch",
			"settle_task", out.TaskID,
			"source", storev3.SettleSourceAuto)...)
	case out.Reused:
		s.logger.Info("stage_settle", append(args,
			"event", "auto-skip",
			"settle_task", out.TaskID,
			"source", storev3.SettleSourceAuto,
			"reason", "settlement already running")...)
	default:
		s.logger.Info("stage_settle", append(args,
			"event", "auto-skip",
			"source", storev3.SettleSourceAuto,
			"reason", out.SkipReason)...)
	}
}

// logAutoSettleFailure writes the dispatch-failed line of §10. The caller runs it
// after the write that triggered the derivation rolled back, which is also why the
// hook does not log: the failure is reported once, where the rollback is decided
// and the triggering card is known.
//
// Only a dispatch failure is reported here: any other error of the surrounding
// write keeps its own answer.
func (s *Service) logAutoSettleFailure(taskID string, err error) {
	if !errors.Is(err, storev3.ErrAutoSettleDispatch) {
		return
	}
	s.logger.Error("stage_settle",
		"event", "dispatch-failed",
		"task", taskID,
		"source", storev3.SettleSourceAuto,
		"error", err,
	)
}
