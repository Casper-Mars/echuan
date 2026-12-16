package v3

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The approve version guard at the use-case layer (issue #297 §4.2 / §7.3): the
// two new store sentinels have to reach the client as its own codes — a missing
// material_id is the client's 400 on that field, a stale one is a 409
// invalid_version naming the current version so the reviewer can refresh.

// decideSeedReported puts one card in in_review with the given output material
// and returns nothing: the caller decides it.
func decideSeedReported(t *testing.T, svc *Service, st *storedb.Store, taskID, materialID string) {
	t.Helper()
	ctx := context.Background()
	projectID := seedProject(t, st, "APP")
	createReadyTask(t, svc, projectID, taskID, enum.Requirement)
	createMaterial(t, svc, materialID)
	seedWorker(t, st, "w_"+taskID)
	claimed, err := svc.Claim(ctx, "w_"+taskID, enum.Requirement)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed.LeaseID == nil {
		t.Fatalf("card %s has no lease", taskID)
	}
	if _, err := svc.Report(ctx, taskID, *claimed.LeaseID, materialID, "agent-1"); err != nil {
		t.Fatalf("Report: %v", err)
	}
}

// TestDecideApproveStaleVersionIsInvalidVersion: a newer output replaced the one
// the reviewer read, so the approval answers 409 invalid_version naming the
// current version. The card stays in review and nothing is recorded.
func TestDecideApproveStaleVersionIsInvalidVersion(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	ctx := context.Background()
	decideSeedReported(t, svc, st, "t_a", "m_v1")

	// A newer artifact becomes the current output (the resubmission path itself
	// belongs to the other cards; attaching the row is enough to move it here).
	createMaterial(t, svc, "m_v2")
	if _, err := svc.Attach(ctx, AttachRequest{TaskID: "t_a", MaterialID: "m_v2", Role: enum.Output}); err != nil {
		t.Fatalf("Attach m_v2: %v", err)
	}

	_, err := svc.Decide(ctx, DecideRequest{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: "m_v1", DecidedBy: "cto",
	})
	if StatusOf(err) != 409 {
		t.Fatalf("approve with the stale version = %d (%v), want 409", StatusOf(err), err)
	}
	if code := CodeOf(err); code != "invalid_version" {
		t.Errorf("code = %q, want invalid_version", code)
	}
	if !strings.Contains(err.Error(), "m_v2") {
		t.Errorf("message = %q, want it to name the current version m_v2", err.Error())
	}
	if task, gerr := svc.GetTask(ctx, "t_a"); gerr != nil || task.Status != enum.InReview {
		t.Fatalf("card after the refusal = %+v (err %v), want in_review", task, gerr)
	}
	if decisions, derr := svc.ListDecisions(ctx, "t_a", 10); derr != nil || len(decisions) != 0 {
		t.Errorf("decisions after the refusal = %d (err %v), want 0", len(decisions), derr)
	}
}

// TestDecideApproveMissingMaterialIDIsAFieldError: the card has output and the
// approval names no version. That is a 400 invalid_argument on material_id —
// details.field is what the client needs to fix one value.
func TestDecideApproveMissingMaterialIDIsAFieldError(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	ctx := context.Background()
	decideSeedReported(t, svc, st, "t_a", "m_v1")

	_, err := svc.Decide(ctx, DecideRequest{TaskID: "t_a", Decision: enum.Approve, DecidedBy: "cto"})
	if StatusOf(err) != 400 {
		t.Fatalf("approve without material_id = %d (%v), want 400", StatusOf(err), err)
	}
	if code := CodeOf(err); code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", code)
	}
	if field := FieldOf(err); field != "material_id" {
		t.Errorf("field = %q, want material_id", field)
	}
	if !strings.Contains(err.Error(), "m_v1") {
		t.Errorf("message = %q, want it to name the current version m_v1", err.Error())
	}
	if task, gerr := svc.GetTask(ctx, "t_a"); gerr != nil || task.Status != enum.InReview {
		t.Fatalf("card after the refusal = %+v (err %v), want in_review", task, gerr)
	}
	if decisions, derr := svc.ListDecisions(ctx, "t_a", 10); derr != nil || len(decisions) != 0 {
		t.Errorf("decisions after the refusal = %d (err %v), want 0", len(decisions), derr)
	}
}

// TestReviewMaterialMissingAliasIsTheRequiredSentinel pins the sentinel merge:
// the report/resubmission card declared ErrReviewMaterialMissing for the same
// refusal the decide guard raises as ErrReviewMaterialRequired. Binding the two
// names to one value is what lets either spelling land on the 400
// invalid_argument mapping (details.field=material_id) instead of falling
// through Translate to a bare 500.
func TestReviewMaterialMissingAliasIsTheRequiredSentinel(t *testing.T) {
	if storev3.ErrReviewMaterialMissing != storev3.ErrReviewMaterialRequired {
		t.Fatal("ErrReviewMaterialMissing and ErrReviewMaterialRequired must be the same sentinel value")
	}

	err := Translate(fmt.Errorf("%w: task t_a has output m_v1, approve must name material_id",
		storev3.ErrReviewMaterialMissing))
	if StatusOf(err) != 400 {
		t.Fatalf("Translate(ErrReviewMaterialMissing) = %d (%v), want 400", StatusOf(err), err)
	}
	if code := CodeOf(err); code != "invalid_argument" {
		t.Errorf("code = %q, want invalid_argument", code)
	}
	if field := FieldOf(err); field != "material_id" {
		t.Errorf("field = %q, want material_id", field)
	}
}
