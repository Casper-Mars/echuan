package v3

import (
	"context"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// §5.4: the decision entry point judges the task *type* before the status.
//
// The no-review kind (skipReview: true) never waits in in_review, so a decide on
// one of its cards can only be a client mistake. It answers 409
// review_not_required — a code of its own, not the generic transition conflict —
// for approve and reject alike. The status is still checked afterwards for the
// reviewed kinds, so the ordinary "not in review yet" answer keeps its old shape.

// TestDecideOnNoReviewKindIsRefused covers both verdicts on a card the flow
// delivers straight to done, and checks nothing moves (no decision row, no status
// change): the refusal is a refusal, not a silent approval.
func TestDecideOnNoReviewKindIsRefused(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	// skipReviewFlow marks dev as skipReview: true, so the card below is delivered
	// as done and there is no gate to answer.
	svc = svc.WithFlow(skipReviewFlow(t))
	projectID := seedProject(t, st, "APP")
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	materialID := createMaterial(t, svc, "m_v1")

	seedWorker(t, st, "w1")
	task, err := svc.Claim(context.Background(), "w1", enum.Dev)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	reported, err := svc.Report(context.Background(), "t_dev", *task.LeaseID, materialID, "")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if reported.Status != enum.Done {
		t.Fatalf("delivered status = %s, want done", reported.Status)
	}

	cases := []DecideRequest{
		{TaskID: "t_dev", Decision: enum.Approve, DecidedBy: "zhang"},
		{TaskID: "t_dev", Decision: enum.Reject, DecidedBy: "zhang", Reason: "这份报告不行"},
	}
	for _, req := range cases {
		_, err := svc.Decide(context.Background(), req)
		if StatusOf(err) != 409 {
			t.Fatalf("decide %s = %d (%v), want 409", req.Decision, StatusOf(err), err)
		}
		if code := CodeOf(err); code != "review_not_required" {
			t.Errorf("decide %s code = %q, want review_not_required", req.Decision, code)
		}
		for _, want := range []string{"不需要审核", "交付即完结"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("decide %s message misses %q: %q", req.Decision, want, err.Error())
			}
		}
	}

	after, err := svc.GetTask(context.Background(), "t_dev")
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if after.Status != enum.Done {
		t.Errorf("status after the refused decides = %s, want done", after.Status)
	}
	decisions, err := svc.ListDecisions(context.Background(), "t_dev", 10)
	if err != nil {
		t.Fatalf("ListDecisions: %v", err)
	}
	if len(decisions) != 0 {
		t.Errorf("gate decisions = %d, want 0 (a refused decide records nothing)", len(decisions))
	}
}

// TestDecideOnReviewedKindKeepsTheTransitionAnswer is the other side of the
// ordering: a reviewed kind that is not in in_review still answers the generic
// conflict — the new code must not swallow ordinary state mistakes.
func TestDecideOnReviewedKindKeepsTheTransitionAnswer(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(testFlow(t))
	projectID := seedProject(t, st, "APP")
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)

	_, err := svc.Decide(context.Background(), DecideRequest{
		TaskID: "t_dev", Decision: enum.Approve, DecidedBy: "zhang",
	})
	if StatusOf(err) != 409 {
		t.Fatalf("decide a ready card = %d (%v), want 409", StatusOf(err), err)
	}
	if code := CodeOf(err); code != "conflict" {
		t.Errorf("code = %q, want conflict (a reviewed kind keeps the transition answer)", code)
	}
	if strings.Contains(err.Error(), "review_not_required") {
		t.Errorf("message = %q, must not mention the no-review code", err.Error())
	}
}
