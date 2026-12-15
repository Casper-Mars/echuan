package v3

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// The approve version guard at the persistence layer (issue #297 §4.2): an
// approval records the version the reviewer read, and the material it names has
// to be the card's current artifact output — checked in the same transaction as
// the write. A missing material_id on a card that has output is a refusal too;
// reject and the historical "in_review without output" card are not guarded.

// guardSeedInReview seeds one in_review requirement card. The card has no output
// yet; guardAttachOutput adds artifact versions to it.
func guardSeedInReview(t *testing.T, st *storedb.Store, taskID string) {
	t.Helper()
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{ProductID: "APP", Name: "守卫", Now: testNow})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: taskID, Kind: enum.Requirement, Title: taskID, Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	claimAndReport(t, st, taskID, enum.Requirement)
}

// guardAttachOutput stores one material of the given kind and attaches it to the
// task as an output, returning the material's row id.
func guardAttachOutput(t *testing.T, st *storedb.Store, taskID, materialID string, kind enum.MaterialKind) int64 {
	t.Helper()
	ctx := context.Background()
	pk, err := CreateMaterialRecord(ctx, st, CreateMaterialInput{
		MaterialID: materialID, Kind: kind, Version: 1, Title: materialID,
		Sha256: "sha-" + materialID, Size: 1, Path: "/tmp/" + materialID,
		UploadedBy: "w_" + taskID, Now: testNow,
	})
	if err != nil {
		t.Fatalf("CreateMaterialRecord %s: %v", materialID, err)
	}
	if _, err := Attach(ctx, st, AttachInput{
		TaskID: taskID, MaterialID: pk, Role: enum.Output, Now: testNow,
	}); err != nil {
		t.Fatalf("Attach %s: %v", materialID, err)
	}
	return pk
}

// guardAttachInput stores one report material and attaches it to the task as an
// input: an attachment row newer than the artifact, of a reviewed kind, which
// only the role=output filter keeps out of the current output.
func guardAttachInput(t *testing.T, st *storedb.Store, taskID, materialID string) int64 {
	t.Helper()
	ctx := context.Background()
	pk, err := CreateMaterialRecord(ctx, st, CreateMaterialInput{
		MaterialID: materialID, Kind: enum.MaterialReport, Version: 1, Title: materialID,
		Sha256: "sha-" + materialID, Size: 1, Path: "/tmp/" + materialID,
		UploadedBy: "w_" + taskID, Now: testNow,
	})
	if err != nil {
		t.Fatalf("CreateMaterialRecord %s: %v", materialID, err)
	}
	if _, err := Attach(ctx, st, AttachInput{
		TaskID: taskID, MaterialID: pk, Role: enum.Input, Now: testNow,
	}); err != nil {
		t.Fatalf("Attach %s as input: %v", materialID, err)
	}
	return pk
}

// guardStatus reads the card's status through the public read.
func guardStatus(t *testing.T, st *storedb.Store, taskID string) enum.TaskStatus {
	t.Helper()
	task, err := GetTask(context.Background(), st.Read(), taskID)
	if err != nil {
		t.Fatalf("GetTask %s: %v", taskID, err)
	}
	return task.Status
}

// guardDecisions lists the card's gate decisions.
func guardDecisions(t *testing.T, st *storedb.Store, taskID string) []Decision {
	t.Helper()
	decisions, err := ListDecisions(context.Background(), st.Read(), taskID, 10)
	if err != nil {
		t.Fatalf("ListDecisions %s: %v", taskID, err)
	}
	return decisions
}

// TestApproveRecordsTheReviewedVersion is the happy path: approving with the
// card's current output moves it to done and gate_decisions.material_id is
// exactly the version that was named, not merely "some material".
func TestApproveRecordsTheReviewedVersion(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")
	current := guardAttachOutput(t, st, "t_a", "m_v1", enum.MaterialReport)

	task, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &current, DecidedBy: "cto", Now: testNow,
	})
	if err != nil {
		t.Fatalf("DecideTask approve with the current output: %v", err)
	}
	if task.Status != enum.Done {
		t.Errorf("status = %s, want done", task.Status)
	}
	decisions := guardDecisions(t, st, "t_a")
	if len(decisions) != 1 {
		t.Fatalf("decisions = %d, want 1", len(decisions))
	}
	if decisions[0].MaterialID == nil || *decisions[0].MaterialID != current {
		t.Errorf("decision material_id = %v, want %d (the reviewed version)", decisions[0].MaterialID, current)
	}
}

// TestApproveWithStaleOutputIsRejected: a newer output replaced the one the
// reviewer read. The approval answers ErrReviewMaterialStale naming the current
// version, and nothing moves — the card stays in in_review and no decision row
// is written.
func TestApproveWithStaleOutputIsRejected(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")
	older := guardAttachOutput(t, st, "t_a", "m_v1", enum.MaterialReport)
	guardAttachOutput(t, st, "t_a", "m_v2", enum.MaterialReport)

	_, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &older, DecidedBy: "cto", Now: testNow,
	})
	if !errors.Is(err, ErrReviewMaterialStale) {
		t.Fatalf("approve with a stale output = %v, want ErrReviewMaterialStale", err)
	}
	if !strings.Contains(err.Error(), "m_v2") {
		t.Errorf("message = %q, want it to name the current output m_v2", err.Error())
	}
	if got := guardStatus(t, st, "t_a"); got != enum.InReview {
		t.Errorf("status after the refusal = %s, want in_review", got)
	}
	if got := guardDecisions(t, st, "t_a"); len(got) != 0 {
		t.Errorf("decisions after the refusal = %d, want 0", len(got))
	}
}

// TestApproveWithoutMaterialIDWithOutputIsRequired: the card has an output, and
// the approval names no version. That is the hole the guard exists to close
// (issue #297 U1), so it refuses with ErrReviewMaterialRequired naming the
// current output, writes nothing, and leaves the card in review.
func TestApproveWithoutMaterialIDWithOutputIsRequired(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")
	guardAttachOutput(t, st, "t_a", "m_v1", enum.MaterialReport)

	_, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, DecidedBy: "cto", Now: testNow,
	})
	if !errors.Is(err, ErrReviewMaterialRequired) {
		t.Fatalf("approve without material_id on a card with output = %v, want ErrReviewMaterialRequired", err)
	}
	if !strings.Contains(err.Error(), "m_v1") {
		t.Errorf("message = %q, want it to name the current output m_v1", err.Error())
	}
	if got := guardStatus(t, st, "t_a"); got != enum.InReview {
		t.Errorf("status after the refusal = %s, want in_review", got)
	}
	if got := guardDecisions(t, st, "t_a"); len(got) != 0 {
		t.Errorf("decisions after the refusal = %d, want 0", len(got))
	}
}

// TestRejectIsNotGuarded: the guard is approve-only. A reject without
// material_id on a card that has output keeps today's behaviour.
func TestRejectIsNotGuarded(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")
	guardAttachOutput(t, st, "t_a", "m_v1", enum.MaterialReport)

	task, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Reject, DecidedBy: "cto", Reason: "范围不清", Now: testNow,
	})
	if err != nil {
		t.Fatalf("DecideTask reject without material_id: %v", err)
	}
	if task.Status != enum.Ready {
		t.Errorf("status = %s, want ready", task.Status)
	}
	if got := guardDecisions(t, st, "t_a"); len(got) != 1 {
		t.Errorf("decisions = %d, want 1", len(got))
	}
}

// TestApproveWithoutOutputKeepsOldBehaviour: a historical in_review card with no
// artifact output is not guarded — no material_id is required and the approval
// goes through as before (§4.2).
func TestApproveWithoutOutputKeepsOldBehaviour(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")

	task, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, DecidedBy: "cto", Now: testNow,
	})
	if err != nil {
		t.Fatalf("approve a card without output = %v, want success", err)
	}
	if task.Status != enum.Done {
		t.Errorf("status = %s, want done", task.Status)
	}
	decisions := guardDecisions(t, st, "t_a")
	if len(decisions) != 1 || decisions[0].MaterialID != nil {
		t.Errorf("decisions = %+v, want one row with no material_id", decisions)
	}
}

// TestApproveGuardFollowsLatestOutput pins the guard against the gate's own
// criterion: the current output is the newest role=output attachment whose
// material kind is requirement/design/plan/report. A context material attached
// afterwards is an output row too, but it is never the reviewed artifact — so it
// must neither become the approved version nor make the real one stale.
func TestApproveGuardFollowsLatestOutput(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	guardSeedInReview(t, st, "t_a")
	artifact := guardAttachOutput(t, st, "t_a", "m_v1", enum.MaterialReport)
	brief := guardAttachOutput(t, st, "t_a", "m_brief", enum.MaterialContext)

	latest, err := LatestOutput(ctx, st.Read(), "t_a")
	if err != nil {
		t.Fatalf("LatestOutput: %v", err)
	}
	if latest.MaterialID != artifact {
		t.Fatalf("LatestOutput = %d, want the report %d (the brief must not become the reviewed artifact)",
			latest.MaterialID, artifact)
	}

	// Naming the brief is naming something that is not the current output.
	if _, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &brief, DecidedBy: "cto", Now: testNow,
	}); !errors.Is(err, ErrReviewMaterialStale) {
		t.Fatalf("approve naming the context brief = %v, want ErrReviewMaterialStale", err)
	}

	// (a) The role filter: a newer attachment of role=input never becomes the
	// current output, whatever its material kind. Naming it is refused like any
	// other non-current material, and the real artifact is still the one to name.
	input := guardAttachInput(t, st, "t_a", "m_input")
	latest, err = LatestOutput(ctx, st.Read(), "t_a")
	if err != nil {
		t.Fatalf("LatestOutput after the input: %v", err)
	}
	if latest.MaterialID != artifact {
		t.Fatalf("LatestOutput after a newer role=input row = %d, want the report %d",
			latest.MaterialID, artifact)
	}
	if _, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &input, DecidedBy: "cto", Now: testNow,
	}); !errors.Is(err, ErrReviewMaterialStale) {
		t.Fatalf("approve naming the newer role=input material = %v, want ErrReviewMaterialStale", err)
	}

	// (b) The task scope: "current output" belongs to this card. Another card's
	// newer output must neither become t_a's current output nor shift its guard.
	otherProject, err := CreateProject(ctx, st, CreateProjectInput{
		ProductID: "APP", Name: "守卫-别的卡", Now: testNow,
	})
	if err != nil {
		t.Fatalf("CreateProject for the other card: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: otherProject.ProjectID, TaskID: "t_b", Kind: enum.Requirement, Title: "t_b", Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask t_b: %v", err)
	}
	claimAndReport(t, st, "t_b", enum.Requirement)
	otherOutput := guardAttachOutput(t, st, "t_b", "m_other", enum.MaterialReport)

	latest, err = LatestOutput(ctx, st.Read(), "t_a")
	if err != nil {
		t.Fatalf("LatestOutput after the other card's output: %v", err)
	}
	if latest.MaterialID != artifact {
		t.Fatalf("LatestOutput after another card's newer output = %d, want the report %d",
			latest.MaterialID, artifact)
	}
	if _, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &otherOutput, DecidedBy: "cto", Now: testNow,
	}); !errors.Is(err, ErrReviewMaterialStale) {
		t.Fatalf("approve naming another card's output = %v, want ErrReviewMaterialStale", err)
	}

	// Naming the report still works: the guard and LatestOutput agree.
	if _, err := DecideTask(ctx, st, DecideInput{
		TaskID: "t_a", Decision: enum.Approve, MaterialID: &artifact, DecidedBy: "cto", Now: testNow,
	}); err != nil {
		t.Fatalf("approve naming the report while a context brief exists: %v", err)
	}
}
