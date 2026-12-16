package v3

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// This file is the store half of the in_review resubmission contract (design
// v1.1 §4.1 / §5 item 2): a report on a card that is already in_review, carrying
// no lease, appends one more output version and changes nothing else; every
// other combination keeps answering ErrLeaseLost. The HTTP-side twin lives in
// internal/api/v3_report_resubmit_api_test.go, the lease ordering of the
// application layer in internal/app/v3/report_resubmit_test.go.

// resubmitNow is a clock reading strictly after testNow, so "update_time moved
// forward" is observable as a value and not only as a change.
const resubmitNow = "2026-11-18T00:00:05.000Z"

// deliveredInReview builds one card that a worker delivered through
// ReportTaskWithOutput, and returns the card plus the physical id of the
// material the resubmission will attach.
func deliveredInReview(t *testing.T, st *storedb.Store, taskID string) (Task, int64) {
	t.Helper()
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{ProductID: "APP", Name: "重交", Now: testNow})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := CreateTask(ctx, st, CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: taskID, Kind: enum.Requirement, Title: "需求", Now: testNow,
	}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	first := materialPK(t, st, "m_first_"+taskID)
	next := materialPK(t, st, "m_next_"+taskID)

	seedWorkerKinds(t, st, "w_"+taskID, testNow, enum.Requirement)
	if _, err := ClaimTask(ctx, st, ClaimInput{
		Kind: enum.Requirement, WorkerID: "w_" + taskID, LeaseID: "l_" + taskID,
		Now: testNow, LeaseUntil: testUntil,
	}); err != nil {
		t.Fatalf("claim %s: %v", taskID, err)
	}
	if err := ReportTaskWithOutput(ctx, st, ReportInput{
		TaskID: taskID, LeaseID: "l_" + taskID, MaterialID: first, Now: testNow,
	}); err != nil {
		t.Fatalf("first delivery %s: %v", taskID, err)
	}
	task, err := GetTask(ctx, st.Read(), taskID)
	if err != nil {
		t.Fatalf("GetTask %s: %v", taskID, err)
	}
	return task, next
}

// materialPK seeds one material row and returns its physical id, which is what
// attachments.material_id stores.
func materialPK(t *testing.T, st *storedb.Store, materialID string) int64 {
	t.Helper()
	seedMaterial(t, st, materialID)
	material, err := GetMaterial(context.Background(), st.Read(), materialID)
	if err != nil {
		t.Fatalf("GetMaterial %s: %v", materialID, err)
	}
	return material.ID
}

// TestReportResubmitKeepsInReview is the store-level proof of the resubmission:
// one more output row, the card still in_review, nothing spent, the actor and
// the new material recorded on a reported event, and no lease column touched.
func TestReportResubmitKeepsInReview(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	delivered, nextMaterialPK := deliveredInReview(t, st, "t_rev")

	if delivered.Status != enum.InReview {
		t.Fatalf("status after the first delivery = %s, want in_review", delivered.Status)
	}
	if delivered.Attempt != 1 {
		t.Fatalf("attempt after the first delivery = %d, want 1", delivered.Attempt)
	}
	beforeAttachments, err := ListTaskAttachments(ctx, st.Read(), "t_rev", nil)
	if err != nil {
		t.Fatalf("ListTaskAttachments before: %v", err)
	}
	if len(beforeAttachments) != 1 {
		t.Fatalf("attachments before the resubmission = %d, want 1 (the delivered output)", len(beforeAttachments))
	}
	beforeEvents, err := ListEvents(ctx, st.Read(), "t_rev", 100)
	if err != nil {
		t.Fatalf("ListEvents before: %v", err)
	}

	// The resubmission itself: in_review and no lease_id, which is what §7.2 of
	// the design fixes for this endpoint.
	if err := ReportTaskWithOutput(ctx, st, ReportInput{
		TaskID: "t_rev", LeaseID: "", MaterialID: nextMaterialPK, Now: resubmitNow, Actor: "agent-x",
	}); err != nil {
		t.Fatalf("resubmission: %v", err)
	}

	task, err := GetTask(ctx, st.Read(), "t_rev")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if task.Status != enum.InReview {
		t.Errorf("status after the resubmission = %s, want in_review (a resubmission is not a transition)", task.Status)
	}
	if task.Attempt != delivered.Attempt {
		t.Errorf("attempt after the resubmission = %d, want %d (no re-claim, no attempt spent)",
			task.Attempt, delivered.Attempt)
	}
	if task.LeaseID != nil || task.LeaseUntil != nil || task.WorkerID != nil {
		t.Errorf("lease columns = (%v, %v, %v), want all NULL: in_review holds no lease",
			task.LeaseID, task.LeaseUntil, task.WorkerID)
	}
	if task.UpdateTime != resubmitNow {
		t.Errorf("update_time = %q, want %q", task.UpdateTime, resubmitNow)
	}
	if !(task.UpdateTime > delivered.UpdateTime) {
		t.Errorf("update_time %q did not move past %q", task.UpdateTime, delivered.UpdateTime)
	}

	attachments, err := ListTaskAttachments(ctx, st.Read(), "t_rev", nil)
	if err != nil {
		t.Fatalf("ListTaskAttachments after: %v", err)
	}
	if len(attachments) != len(beforeAttachments)+1 {
		t.Fatalf("attachments = %d, want %d (one more output version)", len(attachments), len(beforeAttachments)+1)
	}
	added := attachments[len(attachments)-1]
	if added.Role != enum.Output {
		t.Errorf("appended attachment role = %s, want output", added.Role)
	}
	if added.MaterialID != nextMaterialPK {
		t.Errorf("appended attachment material = %d, want %d", added.MaterialID, nextMaterialPK)
	}
	if added.ID <= beforeAttachments[len(beforeAttachments)-1].ID {
		t.Errorf("appended attachment id = %d, want it after %d (the append-only timeline)",
			added.ID, beforeAttachments[len(beforeAttachments)-1].ID)
	}
	latest, err := LatestOutput(ctx, st.Read(), "t_rev")
	if err != nil {
		t.Fatalf("LatestOutput: %v", err)
	}
	if latest.MaterialID != nextMaterialPK {
		t.Errorf("latest output = %d, want the resubmitted %d", latest.MaterialID, nextMaterialPK)
	}

	events, err := ListEvents(ctx, st.Read(), "t_rev", 100)
	if err != nil {
		t.Fatalf("ListEvents after: %v", err)
	}
	if len(events) != len(beforeEvents)+1 {
		t.Fatalf("events = %d, want %d (one reported event, no event type added)", len(events), len(beforeEvents)+1)
	}
	resubmitted := events[len(events)-1]
	if resubmitted.Event != enum.EventReported {
		t.Errorf("event = %s, want reported (reused, §6.3)", resubmitted.Event)
	}
	if resubmitted.Actor == nil || *resubmitted.Actor != "agent-x" {
		t.Errorf("event actor = %v, want agent-x (the declared X-Actor)", resubmitted.Actor)
	}
	if !strings.Contains(resubmitted.DetailJSON, `"resubmitted":true`) {
		t.Errorf("detail_json = %s, want it to carry \"resubmitted\":true", resubmitted.DetailJSON)
	}
	if want := fmt.Sprintf(`"material_id":%d`, nextMaterialPK); !strings.Contains(resubmitted.DetailJSON, want) {
		t.Errorf("detail_json = %s, want it to carry %s (the new version)", resubmitted.DetailJSON, want)
	}
}

// TestReportLeaseRefusals pins every other combination of status and lease: the
// resubmission branch is reachable only from in_review with no lease, and each
// refusal leaves the card exactly as it was. The in_review case is the one that
// carries the rule in its message, because a client that sent a lease with a
// review-stage report has to learn why it was refused.
func TestReportLeaseRefusals(t *testing.T) {
	cases := []struct {
		name   string
		state  enum.TaskStatus
		lease  string
		reason string
	}{
		{name: "in_review carrying a lease", state: enum.InReview, lease: "l_x", reason: "in_review"},
		{name: "in_progress with another lease", state: enum.InProgress, lease: "l_other"},
		{name: "in_progress without a lease", state: enum.InProgress, lease: ""},
		{name: "pending", state: enum.Pending, lease: "l_x"},
		{name: "ready", state: enum.Ready, lease: "l_x"},
		{name: "done", state: enum.Done, lease: "l_x"},
		{name: "failed", state: enum.Failed, lease: "l_x"},
		{name: "cancelled", state: enum.Cancelled, lease: "l_x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := testStore(t)
			ctx := context.Background()
			target := cardIn(t, st, tc.state)
			// in_review and done already carry the first delivery's output, so the
			// baseline is counted rather than assumed to be zero.
			beforeAttachments, err := ListTaskAttachments(ctx, st.Read(), "t_x", nil)
			if err != nil {
				t.Fatalf("ListTaskAttachments before: %v", err)
			}

			err = ReportTaskWithOutput(ctx, st, ReportInput{
				TaskID: "t_x", LeaseID: tc.lease, MaterialID: target, Now: resubmitNow, Actor: "agent-x",
			})
			if !errors.Is(err, ErrLeaseLost) {
				t.Fatalf("report on a %s card with lease %q = %v, want ErrLeaseLost", tc.state, tc.lease, err)
			}
			if tc.reason != "" && !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("message = %q, want it to name %q", err.Error(), tc.reason)
			}

			// A refused report writes nothing: same status, no attachment, no event
			// carrying the actor.
			task, getErr := GetTask(ctx, st.Read(), "t_x")
			if getErr != nil {
				t.Fatalf("GetTask: %v", getErr)
			}
			if task.Status != tc.state {
				t.Errorf("status = %s, want the untouched %s", task.Status, tc.state)
			}
			attachments, err := ListTaskAttachments(ctx, st.Read(), "t_x", nil)
			if err != nil {
				t.Fatalf("ListTaskAttachments: %v", err)
			}
			if len(attachments) != len(beforeAttachments) {
				t.Errorf("attachments = %d, want %d (a refused report appends nothing)",
					len(attachments), len(beforeAttachments))
			}
			events, err := ListEvents(ctx, st.Read(), "t_x", 100)
			if err != nil {
				t.Fatalf("ListEvents: %v", err)
			}
			for _, event := range events {
				if event.Actor != nil && *event.Actor == "agent-x" {
					t.Errorf("event %s carries the refused report's actor", event.Event)
				}
			}
		})
	}
}

// cardIn builds one card in the given state through the real write paths — a
// hand-written status bump would prove nothing about the guard — and returns the
// physical id of a material the refused report can name.
func cardIn(t *testing.T, st *storedb.Store, state enum.TaskStatus) int64 {
	t.Helper()
	ctx := context.Background()
	seedProduct(t, st, "APP")
	project, err := CreateProject(ctx, st, CreateProjectInput{ProductID: "APP", Name: "状态", Now: testNow})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	target := materialPK(t, st, "m_target")
	delivered := materialPK(t, st, "m_delivered")

	createReady := func() {
		if _, err := CreateTask(ctx, st, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_x", Kind: enum.Requirement, Title: "卡", Now: testNow,
		}); err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
	}
	deliver := func() {
		seedWorkerKinds(t, st, "w_x", testNow, enum.Requirement)
		if _, err := ClaimTask(ctx, st, ClaimInput{
			Kind: enum.Requirement, WorkerID: "w_x", LeaseID: "l_x", Now: testNow, LeaseUntil: testUntil,
		}); err != nil {
			t.Fatalf("claim: %v", err)
		}
		if err := ReportTaskWithOutput(ctx, st, ReportInput{
			TaskID: "t_x", LeaseID: "l_x", MaterialID: delivered, Now: testNow,
		}); err != nil {
			t.Fatalf("deliver: %v", err)
		}
	}

	switch state {
	case enum.Pending:
		// A dependent card waits for its upstream, which is the only way a card is
		// pending without anyone writing the status.
		if _, err := CreateTask(ctx, st, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_anchor", Kind: enum.Requirement, Title: "上游", Now: testNow,
		}); err != nil {
			t.Fatalf("CreateTask anchor: %v", err)
		}
		if _, err := CreateTask(ctx, st, CreateTaskInput{
			ProjectID: project.ProjectID, TaskID: "t_x", Kind: enum.Design, Title: "等上游",
			DependsOn: []string{"t_anchor"}, Now: testNow,
		}); err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
	case enum.Ready:
		createReady()
	case enum.InProgress:
		createReady()
		seedWorkerKinds(t, st, "w_x", testNow, enum.Requirement)
		if _, err := ClaimTask(ctx, st, ClaimInput{
			Kind: enum.Requirement, WorkerID: "w_x", LeaseID: "l_x", Now: testNow, LeaseUntil: testUntil,
		}); err != nil {
			t.Fatalf("claim: %v", err)
		}
	case enum.InReview:
		createReady()
		deliver()
	case enum.Done:
		createReady()
		deliver()
		// The approval names the delivered version: the decide guard (issue #297
		// §4.2) requires material_id once the card has output.
		if _, err := DecideTask(ctx, st, DecideInput{
			TaskID: "t_x", Decision: enum.Approve, MaterialID: &delivered, DecidedBy: "cto", Now: testNow,
		}); err != nil {
			t.Fatalf("approve: %v", err)
		}
	case enum.Failed:
		createReady()
		if err := FailTask(ctx, st, "t_x", "boom", testNow); err != nil {
			t.Fatalf("fail: %v", err)
		}
	case enum.Cancelled:
		createReady()
		if err := CancelTask(ctx, st, "t_x", "tester", testNow); err != nil {
			t.Fatalf("cancel: %v", err)
		}
	default:
		t.Fatalf("cardIn: unsupported state %s", state)
	}
	return target
}
