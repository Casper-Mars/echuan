package v3

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// skipReviewFlow is testFlow with one extra YAML field: dev is configured
// skipReview: true. The two flows describe the same stage and the same kinds, so
// anything that differs at delivery comes from the switch alone (#209 §6.4).
func skipReviewFlow(t *testing.T) platform.FlowConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	body := `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report, skipReview: true }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement, design, breakdown, dev], closing: true }
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write test flow: %v", err)
	}
	cfg, err := platform.Load(path)
	if err != nil {
		t.Fatalf("platform.Load: %v", err)
	}
	return cfg.Flow
}

// TestReportSkipReviewClosesTheCard is the first half of the §6.4 split: a kind
// configured with skipReview writes the output attachment and closes the card as
// done — no in_review, no gate decision, and no promotion of a dependent card (a
// no-review delivery is not an acceptance).
func TestReportSkipReviewClosesTheCard(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(skipReviewFlow(t))
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_up", enum.Dev)
	if _, err := svc.CreateTask(context.Background(), CreateTaskRequest{
		ProjectID: projectID, TaskID: "t_down", Kind: enum.Design, Title: "下游", DependsOn: []string{"t_up"},
	}); err != nil {
		t.Fatalf("create dependent: %v", err)
	}
	materialID := createMaterial(t, svc, "m_v1")

	seedWorker(t, st, "w1")
	task, err := svc.Claim(context.Background(), "w1", enum.Dev)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}

	reported, err := svc.Report(context.Background(), "t_up", *task.LeaseID, materialID, "")
	if err != nil {
		t.Fatalf("Report: %v", err)
	}
	if reported.Status != enum.Done {
		t.Errorf("status = %s, want done (the kind is configured skipReview: true)", reported.Status)
	}

	// The deliverable is kept exactly as on the reviewed path: the switch changes
	// where the card lands, not what is stored.
	output, err := svc.LatestOutput(context.Background(), "t_up")
	if err != nil {
		t.Fatalf("LatestOutput: %v", err)
	}
	material, err := storev3.GetMaterial(context.Background(), st.Read(), materialID)
	if err != nil {
		t.Fatalf("GetMaterial: %v", err)
	}
	if output.MaterialID != material.ID {
		t.Errorf("output material = %d, want %d", output.MaterialID, material.ID)
	}

	decisions, err := svc.ListDecisions(context.Background(), "t_up", 10)
	if err != nil {
		t.Fatalf("ListDecisions: %v", err)
	}
	if len(decisions) != 0 {
		t.Errorf("gate decisions = %d, want 0 (nobody decided a no-review card)", len(decisions))
	}

	// The dependent card waits for its own gate; promoting it here would read as
	// "the stage accepted this work".
	dependent, err := svc.GetTask(context.Background(), "t_down")
	if err != nil {
		t.Fatalf("GetTask(dependent): %v", err)
	}
	if dependent.Status != enum.Pending {
		t.Errorf("dependent status = %s, want pending", dependent.Status)
	}

	// The delivery released the lease, so a second report is a conflict on the same
	// path as the reviewed one.
	if _, err := svc.Report(context.Background(), "t_up", *task.LeaseID, materialID, ""); StatusOf(err) != 409 {
		t.Fatalf("second report = %d (%v), want 409", StatusOf(err), err)
	}
}

// TestReportSwitchIsReadFromTheFlow is the other half: the same card kind, under a
// flow that does not switch it off, still waits in in_review. The task row is the
// same shape in both tests — only the configuration differs.
func TestReportSwitchIsReadFromTheFlow(t *testing.T) {
	now := testClock
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(testFlow(t))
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
	if reported.Status != enum.InReview {
		t.Fatalf("status = %s, want in_review (the same kind without the switch)", reported.Status)
	}
}
