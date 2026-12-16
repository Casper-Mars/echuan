package v3

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// This file is the application-layer half of the in_review resubmission contract
// (design v1.1 §4.1 / §5 item 6): Report reads the card before it judges the
// lease, so an in_review card is reported with no lease_id (a resubmission), an
// in_progress card without one is a 400 instead of a 409, and a lease on an
// in_review card is still 409 lease_lost — with a message that says why.
// The store-level proof is internal/store/v3/report_resubmit_test.go, the HTTP
// twin internal/api/v3_report_resubmit_api_test.go.

// TestReportResubmitInReview walks the resubmission through the service: the
// card stays in_review, no attempt is spent, the newest output is the new
// material, and the reported event carries resubmitted:true plus the declared
// actor.
func TestReportResubmitInReview(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	ctx := context.Background()
	projectID := seedProject(t, st, "APP")
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	first := createMaterial(t, svc, "m_v1")
	second := createMaterial(t, svc, "m_v2")

	seedWorker(t, st, "w1")
	claimed, err := svc.Claim(ctx, "w1", enum.Dev)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	delivered, err := svc.Report(ctx, "t_dev", *claimed.LeaseID, first, "agent-1")
	if err != nil {
		t.Fatalf("Report (delivery): %v", err)
	}
	if delivered.Status != enum.InReview {
		t.Fatalf("status after the delivery = %s, want in_review", delivered.Status)
	}

	// The resubmission: no lease_id, an actor declaration. The clock moves first:
	// the resubmission is a later fact than the delivery and update_time says so.
	now = now.Add(time.Minute)
	resubmitted, err := svc.Report(ctx, "t_dev", "", second, "agent-2")
	if err != nil {
		t.Fatalf("Report (resubmission): %v", err)
	}
	if resubmitted.Status != enum.InReview {
		t.Errorf("status after the resubmission = %s, want in_review", resubmitted.Status)
	}
	if resubmitted.Attempt != delivered.Attempt {
		t.Errorf("attempt after the resubmission = %d, want %d (no re-claim spent)",
			resubmitted.Attempt, delivered.Attempt)
	}
	if resubmitted.LeaseID != nil || resubmitted.LeaseUntil != nil || resubmitted.WorkerID != nil {
		t.Errorf("lease columns = (%v, %v, %v), want all NULL",
			resubmitted.LeaseID, resubmitted.LeaseUntil, resubmitted.WorkerID)
	}
	if !(resubmitted.UpdateTime > delivered.UpdateTime) {
		t.Errorf("update_time %q did not move past %q", resubmitted.UpdateTime, delivered.UpdateTime)
	}

	latest, err := svc.LatestOutput(ctx, "t_dev")
	if err != nil {
		t.Fatalf("LatestOutput: %v", err)
	}
	material, err := storev3.GetMaterial(ctx, st.Read(), second)
	if err != nil {
		t.Fatalf("GetMaterial: %v", err)
	}
	if latest.MaterialID != material.ID {
		t.Errorf("latest output = %d, want the resubmitted %d", latest.MaterialID, material.ID)
	}

	events, err := svc.ListEvents(ctx, "t_dev", 100)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	last := events[len(events)-1]
	if last.Event != enum.EventReported {
		t.Errorf("last event = %s, want reported", last.Event)
	}
	if last.Actor == nil || *last.Actor != "agent-2" {
		t.Errorf("last event actor = %v, want agent-2 (the declared actor)", last.Actor)
	}
	if !strings.Contains(last.DetailJSON, `"resubmitted":true`) {
		t.Errorf("last event detail_json = %s, want resubmitted:true", last.DetailJSON)
	}
}

// TestReportLeaseOrder pins the judgement order §4.1 asks for: the card is read
// first, then the lease is judged against the status the card actually holds.
//
// The in_progress row is the heart of it — a missing lease there is a malformed
// request (400) and must not read as a lost lease (409) — and the in_review rows
// cover both directions of the review-stage rule.
func TestReportLeaseOrder(t *testing.T) {
	cases := []struct {
		name   string
		build  func(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string)
		lease  string
		status int
		code   string
		field  string
		reason string
	}{
		{
			name:   "in_review with a lease",
			build:  buildInReviewCard,
			lease:  "l_old",
			status: 409,
			code:   "lease_lost",
			reason: "in_review",
		},
		{
			name:   "in_progress with another lease",
			build:  buildInProgressCard,
			lease:  "l_other",
			status: 409,
			code:   "lease_lost",
		},
		{
			name:   "in_progress without a lease",
			build:  buildInProgressCard,
			lease:  "",
			status: 400,
			code:   "invalid_argument",
			field:  "lease_id",
			reason: "lease_id",
		},
		{
			name:   "pending",
			build:  buildPendingCard,
			lease:  "l_x",
			status: 409,
			code:   "lease_lost",
		},
		{
			name:   "ready",
			build:  buildReadyCard,
			lease:  "l_x",
			status: 409,
			code:   "lease_lost",
		},
		{
			name:   "done",
			build:  buildDoneCard,
			lease:  "l_x",
			status: 409,
			code:   "lease_lost",
		},
		{
			name:   "failed",
			build:  buildFailedCard,
			lease:  "l_x",
			status: 409,
			code:   "lease_lost",
		},
		{
			name:   "cancelled",
			build:  buildCancelledCard,
			lease:  "l_x",
			status: 409,
			code:   "lease_lost",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			now := testClock
			svc, st := newTestService(t, &now)
			projectID := seedProject(t, st, "APP")
			materialID := createMaterial(t, svc, "m_v1")
			tc.build(t, svc, st, projectID, materialID)

			_, err := svc.Report(context.Background(), "t_x", tc.lease, materialID, "agent-x")
			if err == nil {
				t.Fatalf("Report with lease %q on %s = nil error, want %d %s",
					tc.lease, tc.name, tc.status, tc.code)
			}
			if got := StatusOf(err); got != tc.status {
				t.Fatalf("status = %d (%v), want %d", got, err, tc.status)
			}
			if got := CodeOf(err); got != tc.code {
				t.Errorf("code = %q, want %q", got, tc.code)
			}
			if tc.field != "" {
				if got := FieldOf(err); got != tc.field {
					t.Errorf("details.field = %q, want %q", got, tc.field)
				}
			}
			if tc.reason != "" && !strings.Contains(err.Error(), tc.reason) {
				t.Errorf("message = %q, want it to mention %q", err.Error(), tc.reason)
			}
		})
	}
}

// The builders below put one card "t_x" in the state the case is about through
// the real service calls: a hand-written status would prove nothing about the
// judgement being pinned.
func buildReadyCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	createReadyTask(t, svc, projectID, "t_x", enum.Dev)
}

func buildPendingCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	createReadyTask(t, svc, projectID, "t_anchor", enum.Requirement)
	if _, err := svc.CreateTask(context.Background(), CreateTaskRequest{
		ProjectID: projectID, TaskID: "t_x", Kind: enum.Design, Title: "t_x",
		DependsOn: []string{"t_anchor"},
	}); err != nil {
		t.Fatalf("CreateTask pending: %v", err)
	}
}

func buildInProgressCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	createReadyTask(t, svc, projectID, "t_x", enum.Dev)
	seedWorker(t, st, "w1")
	if _, err := svc.Claim(context.Background(), "w1", enum.Dev); err != nil {
		t.Fatalf("Claim: %v", err)
	}
}

func buildInReviewCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	buildInProgressCard(t, svc, st, projectID, materialID)
	claimed, err := svc.GetTask(context.Background(), "t_x")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if claimed.LeaseID == nil {
		t.Fatalf("card t_x has no lease after the claim")
	}
	if _, err := svc.Report(context.Background(), "t_x", *claimed.LeaseID, materialID, "agent-1"); err != nil {
		t.Fatalf("Report (delivery): %v", err)
	}
}

func buildDoneCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	buildInReviewCard(t, svc, st, projectID, materialID)
	if _, err := svc.Decide(context.Background(), DecideRequest{
		TaskID: "t_x", Decision: enum.Approve, MaterialID: materialID, DecidedBy: "cto",
	}); err != nil {
		t.Fatalf("Decide: %v", err)
	}
}

func buildFailedCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	createReadyTask(t, svc, projectID, "t_x", enum.Dev)
	if err := svc.Fail(context.Background(), "t_x", "boom"); err != nil {
		t.Fatalf("Fail: %v", err)
	}
}

func buildCancelledCard(t *testing.T, svc *Service, st *storedb.Store, projectID, materialID string) {
	t.Helper()
	createReadyTask(t, svc, projectID, "t_x", enum.Dev)
	if err := svc.Cancel(context.Background(), "t_x", "tester"); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
}
