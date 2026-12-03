package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/im"
)

// The settlement notification over HTTP (issue #250 §3.3, AC1/AC2/AC7/AC11): the
// real router, the real settlement path, and a sender that is a fake — the message
// text it captures is what a group chat would receive. No network, no credentials:
// the one thing replaced is the Feishu call, everything above it is production code.

// textCapture is the fake sender. deliver is the channel a test waits on, so the
// assertion "one message arrived" does not depend on a sleep.
type textCapture struct {
	mu    sync.Mutex
	texts []string
	err   error
}

func (c *textCapture) SendText(ctx context.Context, text string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return "", c.err
	}
	c.texts = append(c.texts, text)
	return "om_test", nil
}

func (c *textCapture) wait(t *testing.T, want int) []string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		got := len(c.texts)
		c.mu.Unlock()
		if got >= want {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.texts) < want {
		t.Fatalf("notifications = %d, want %d", len(c.texts), want)
	}
	return append([]string(nil), c.texts...)
}

func (c *textCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.texts)
}

// withSettleNotify installs the notification channel the process wires in cmd/echuan
// (renderer + sender), and returns the fake sender. The task service is a pointer,
// so installing it after the router was built is the same object the request hits.
func withSettleNotify(t *testing.T, a *apiServer) *textCapture {
	t.Helper()
	capture := &textCapture{}
	q := appv3.NewSettleNotifyQueue(im.RenderSettleNotice, capture, nil)
	t.Cleanup(q.Close)
	a.tasks.WithSettleNotifier(q)
	return capture
}

// notifyLines splits one message into its lines and fails when the body does not end
// with a newline.
func notifyLines(t *testing.T, body string) []string {
	t.Helper()
	if !strings.HasSuffix(body, "\n") {
		t.Fatalf("message does not end with a newline: %q", body)
	}
	return strings.Split(strings.TrimSuffix(body, "\n"), "\n")
}

// TestSettleNotificationOverHTTP is AC1 + AC2 + AC7 over the wire: delivering the
// settlement of a stage sends exactly one seven-line text message, with the project,
// the stage position, the source, both task counts and the problem count.
func TestSettleNotificationOverHTTP(t *testing.T) {
	a := newAPIServer(t)
	capture := withSettleNotify(t, a)
	projectID := createProject(t, a, "APP", "通知项目")
	intake := gateStages(t, a, projectID)[0]

	addBusinessCard(t, a, projectID, "requirement", "需求")
	addBusinessCard(t, a, projectID, "dev", "开发")
	heartbeat(t, a, "w_biz", "requirement", "dev")
	finishBusinessCard(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "dev")

	// AC1 before the delivery: the settlement is running, nothing has been sent yet.
	if got := capture.count(); got != 0 {
		t.Fatalf("notifications before the settlement delivery = %d, want 0", got)
	}

	heartbeat(t, a, "w_orch", "orchestrate", "settle")
	card := claimCard(t, a, "w_orch", "settle")
	body := `{"handoff_md":"交接","issues":[{"stage":"intake","detail":"问题一"},{"stage":"solution","detail":"问题二"}]}`
	materialID := deliverMaterial(t, a, body)
	resp, payload := reportCard(t, a, card.TaskID, card.LeaseID, materialID)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("deliver settlement = %d (%s)", resp.StatusCode, payload)
	}

	messages := capture.wait(t, 1)
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want exactly 1", len(messages))
	}
	// The message as it would arrive in the group: printed so a gate record can quote
	// it instead of describing it.
	t.Logf("seven-line message:\n%s", messages[0])
	lines := notifyLines(t, messages[0])
	if len(lines) != 7 {
		t.Fatalf("lines = %d (%q), want 7", len(lines), lines)
	}
	wants := []string{
		"驿传｜阶段结算完成",
		"项目：通知项目",
		"阶段：第 1 段（共 3 段）· 立项",
		"", // line 4 carries the delivery instant, asserted below
		"任务：完成 2 张，取消 0 张",
		"遗留问题：2 条",
		"下一步：去 Web 打开项目 " + projectID + "，决定推进还是回退（最后一段是完成）",
	}
	for i, want := range wants {
		if want != "" && lines[i] != want {
			t.Errorf("line %d = %q, want %q", i+1, lines[i], want)
		}
	}
	if !strings.HasPrefix(lines[3], "结算：已交付 · ") || !strings.Contains(lines[3], "来源：自动派出") {
		t.Errorf("line 4 = %q, want the delivery instant and the automatic source", lines[3])
	}
	// AC1: a plain text message, not a card — nothing clickable, no JSON body.
	if strings.Contains(messages[0], "{") || strings.Contains(strings.ToLower(messages[0]), "interactive") {
		t.Errorf("message carries card markup: %q", messages[0])
	}

	// The settlement itself is unchanged by the notification: the stage row holds the
	// delivery and the stage is still open (advancing is the human decision, AC11).
	stage := gateStages(t, a, projectID)[0]
	if stage.SettledAt == nil {
		t.Error("stage has no settlement result after the delivery")
	}
	if stage.Status != enum.StageOpen {
		t.Errorf("stage status = %s, want open (a settlement never advances)", stage.Status)
	}
	if stage.StageID != intake.StageID {
		t.Errorf("stage id = %s, want the same stage %s", stage.StageID, intake.StageID)
	}
}

// TestSettleNotificationEmptyIssuesOverHTTP is AC8 over the wire: an empty problem
// list is written as "0 条" and the message is still sent.
func TestSettleNotificationEmptyIssuesOverHTTP(t *testing.T) {
	a := newAPIServer(t)
	capture := withSettleNotify(t, a)
	projectID := createProject(t, a, "APP", "零问题项目")
	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")

	deliverSettlement(t, a, "本阶段交接")
	lines := notifyLines(t, capture.wait(t, 1)[0])
	if lines[5] != "遗留问题：0 条" {
		t.Errorf("line 6 = %q, want 遗留问题：0 条", lines[5])
	}
}

// TestSettleNotificationBaseURLOverHTTP is AC7 over the wire with a configured base
// address: line 7 is the project page, not plain-text guidance.
func TestSettleNotificationBaseURLOverHTTP(t *testing.T) {
	a := newAPIServer(t)
	capture := withSettleNotify(t, a)
	a.tasks.WithWebBaseURL("https://echuan.example.com")
	projectID := createProject(t, a, "APP", "链接项目")
	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")

	deliverSettlement(t, a, "本阶段交接")
	lines := notifyLines(t, capture.wait(t, 1)[0])
	want := "下一步：去 Web 打开这个项目，决定推进还是回退（最后一段是完成）：https://echuan.example.com/#/projects/" + projectID
	if lines[6] != want {
		t.Errorf("line 7 = %q, want %q", lines[6], want)
	}
}

// TestSettleNotificationOnTheLastStageOverHTTP is AC11: a closing (last) stage sends
// the same notice, and neither the stage nor the project is completed by it — the
// finisher is still a person clicking 完成.
func TestSettleNotificationOnTheLastStageOverHTTP(t *testing.T) {
	cfg, _ := flowConfig(t, lastStageFlowYAML)
	a := newAPIServerWithConfig(t, cfg)
	capture := withSettleNotify(t, a)
	projectID := createProject(t, a, "APP", "末段项目")
	addBusinessCard(t, a, projectID, "requirement", "需求")
	heartbeat(t, a, "w_biz", "requirement")
	finishBusinessCard(t, a, "w_biz", "requirement")

	card := deliverSettlement(t, a, "末段交接")
	if card == "" {
		t.Fatal("no settlement card was delivered")
	}
	lines := notifyLines(t, capture.wait(t, 1)[0])
	if !strings.Contains(lines[2], "第 1 段（共 1 段）") {
		t.Errorf("line 3 = %q, want the single configured stage", lines[2])
	}
	if !strings.Contains(lines[6], "最后一段是完成") {
		t.Errorf("line 7 = %q, want the closing-stage wording", lines[6])
	}

	stage := gateStages(t, a, projectID)[0]
	if stage.Status != enum.StageOpen {
		t.Errorf("stage status after the last-stage settlement = %s, want open", stage.Status)
	}
	if stage.DoneAt != nil {
		t.Errorf("stage done_at = %v, want nil (a settlement does not finish a stage)", *stage.DoneAt)
	}
	resp, payload := a.do(t, http.MethodGet, "/v1/projects?id="+projectID, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get project = %d (%s)", resp.StatusCode, payload)
	}
	if project := decodeBody[v3ProjectResponse](t, payload); project.Status != enum.ProjectOpen {
		t.Errorf("project status = %s, want open (no automatic close)", project.Status)
	}
}

// lastStageFlowYAML is a flow whose only stage is the closing one: the shortest way
// to AC11 without walking a stage sequence.
const lastStageFlowYAML = `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
  stages:
    - { id: 1, name: delivery, label: 交付, kinds: [requirement], closing: true }
`
