package v3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The settlement notification at the use-case layer (issue #250 §3.3): produced
// after the settlement transaction committed, delivered through a bounded queue
// with one consumer, and never allowed to change what was written.
//
// The seven-line text itself is asserted in internal/im (RenderSettleNotice).
// What this file owns is the data handed to the renderer, the timing relative to
// the commit, and the failure behaviour.

// syncBuffer is a log sink that is safe for one writer (the queue's consumer
// goroutine) and one reader (the test). A plain bytes.Buffer here is a data race the
// race detector rightly reports.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// noticeRecorder is both halves of the channel: the renderer (so a test sees the
// notice itself, not a formatted string) and the sender (so a test controls the
// outcome and counts the attempts).
type noticeRecorder struct {
	mu       sync.Mutex
	notices  []SettleNotice
	texts    []string
	attempts int
	fail     error
	hold     chan struct{}

	deadline time.Time
}

func (r *noticeRecorder) render(n SettleNotice) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notices = append(r.notices, n)
	return "notice " + n.StageID
}

// SendText is the sender half of the channel (SettleTextSender).
func (r *noticeRecorder) SendText(ctx context.Context, text string) (string, error) {
	r.mu.Lock()
	r.attempts++
	r.texts = append(r.texts, text)
	fail, hold := r.fail, r.hold
	if deadline, ok := ctx.Deadline(); ok {
		r.deadline = deadline
	}
	r.mu.Unlock()

	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if fail != nil {
		return "", fail
	}
	return "om_notice", nil
}

func (r *noticeRecorder) attemptCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.attempts
}

func (r *noticeRecorder) noticeList() []SettleNotice {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]SettleNotice(nil), r.notices...)
}

// waitNotices waits for n rendered notices, failing the test after two seconds. The
// consumer is a goroutine on purpose (§3.3), so every assertion about "was it sent"
// is a bounded wait rather than a synchronous return.
func (r *noticeRecorder) waitNotices(t *testing.T, want int) []SettleNotice {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := r.noticeList(); len(got) >= want {
			return got
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("notices = %d, want %d", len(r.noticeList()), want)
	return nil
}

// logEvents collects the msg=stage_settle lines of a captured log, keyed by event.
func logEvents(t *testing.T, raw string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		entry := map[string]any{}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		if entry["msg"] != "stage_settle" {
			continue
		}
		if event, ok := entry["event"].(string); ok {
			out[event] = entry
		}
	}
	return out
}

// newNotifiedService is the fixture of this file: a service on a controllable clock
// with the notification channel installed and its log captured.
func newNotifiedService(t *testing.T, now *time.Time, rec *noticeRecorder, logs *syncBuffer) (*Service, *storedb.Store) {
	t.Helper()
	svc, st := newTestService(t, now)
	// The same debug-level logger for the service and the consumer: notify-skip is a
	// debug line (§8 of the plan: an instance without IM is a normal instance).
	logger := slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	svc = svc.WithFlow(testFlow(t)).
		WithLogger(logger).
		WithSettleNotifier(NewSettleNotifyQueue(rec.render, rec, logger))
	t.Cleanup(func() { svc.notify.Close() })
	return svc, st
}

// deliverSettleCard claims the stage settlement card and delivers a JSON body
// through the real settlement path (parse → CompleteSettle → notification).
func deliverSettleCard(t *testing.T, svc *Service, st *storedb.Store, body string) storev3.Task {
	t.Helper()
	ctx := context.Background()
	svc.WithMaterialBody(func(context.Context, string) ([]byte, error) { return []byte(body), nil })
	seedWorker(t, st, "w_orch", enum.Settle)
	card, err := svc.Claim(ctx, "w_orch", enum.Settle)
	if err != nil {
		t.Fatalf("claim the settlement card: %v", err)
	}
	if card.LeaseID == nil {
		t.Fatalf("settlement card %s has no lease", card.TaskID)
	}
	materialID := createMaterial(t, svc, "m_"+card.TaskID)
	delivered, err := svc.Report(ctx, card.TaskID, *card.LeaseID, materialID, "")
	if err != nil {
		t.Fatalf("deliver the settlement: %v", err)
	}
	return delivered
}

// cardSeed is one business card of a fixture.
type cardSeed struct {
	id   string
	kind enum.TaskKind
}

// approveAll approves every given card, in order. The last approval is what
// dispatches the settlement (§3.1).
func approveAll(t *testing.T, svc *Service, st *storedb.Store, cards []cardSeed) {
	t.Helper()
	for _, card := range cards {
		if err := approveCard(t, svc, st, "w_"+card.id, card.id, card.kind); err != nil {
			t.Fatalf("approve %s: %v", card.id, err)
		}
	}
}

const twoIssueDelivery = `{"handoff_md":"下一段需要知道的交接","issues":[` +
	`{"stage":"intake","detail":"第一个问题"},{"stage":"1","detail":"第二个问题"}]}`

// TestSettleDeliverySendsOneNotice is AC1 in data form: one settlement delivery
// produces exactly one notice, carrying every field the seven lines need.
func TestSettleDeliverySendsOneNotice(t *testing.T) {
	now := testClock
	rec := &noticeRecorder{}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}, {"t_dev", enum.Dev}})

	if got := countStageSettleCards(t, st, "ps_APP_intake"); got != 1 {
		t.Fatalf("settlement cards after the last approval = %d, want 1", got)
	}
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	notices := rec.waitNotices(t, 1)
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want exactly 1 per delivery", len(notices))
	}
	got := notices[0]
	if got.StageID != "ps_APP_intake" || got.ProjectCode != projectID || got.ProjectName != "APP" {
		t.Errorf("notice stage/project = %q/%q/%q, want ps_APP_intake/%s/APP",
			got.StageID, got.ProjectCode, got.ProjectName, projectID)
	}
	if got.StageOrdinal != 1 || got.StageTotal != 1 || got.StageLabel != "立项" {
		t.Errorf("notice stage = %d/%d/%q, want 1/1/立项", got.StageOrdinal, got.StageTotal, got.StageLabel)
	}
	if got.Source != storev3.SettleSourceAuto {
		t.Errorf("notice source = %q, want auto", got.Source)
	}
	if got.Done != 2 || got.Cancelled != 0 {
		t.Errorf("notice counts = done %d / cancelled %d, want 2/0", got.Done, got.Cancelled)
	}
	if got.Issues != 2 {
		t.Errorf("notice issues = %d, want 2", got.Issues)
	}
	if got.SettledAt.IsZero() || !got.SettledAt.Equal(now.UTC()) {
		t.Errorf("notice settled_at = %v, want the delivery instant %v", got.SettledAt, now.UTC())
	}
	if got.ProjectURL != "" {
		t.Errorf("notice url = %q, want empty without web_base_url", got.ProjectURL)
	}
	if events := logEvents(t, logs.String()); events["notify-sent"] == nil {
		t.Errorf("no notify-sent log line in %q", logs.String())
	}
}

// TestSettleDeliverySendsNothingWhenTheSwitchIsOff is AC10 in data form: with
// stage_auto_settle off nothing is dispatched (the card comes from the manual
// button) and the delivery sends no notice (§3.2: both disappear together).
func TestSettleDeliverySendsNothingWhenTheSwitchIsOff(t *testing.T) {
	now := testClock
	rec := &noticeRecorder{}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	svc = svc.WithStageAutoSettle(false)
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	if got := countStageSettleCards(t, st, "ps_APP_intake"); got != 0 {
		t.Fatalf("settlement cards with the switch off = %d, want 0", got)
	}
	// The manual button is the only way to a settlement card here.
	if _, err := svc.SettleStage(context.Background(), "ps_APP_intake", "zhang"); err != nil {
		t.Fatalf("manual settle: %v", err)
	}
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	if got := loadStage(t, st, "ps_APP_intake"); got.SettledAt == nil {
		t.Fatal("stage has no settlement result, want the delivery written")
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if rec.attemptCount() > 0 {
			t.Fatalf("attempts with the switch off = %d, want 0", rec.attemptCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
	events := logEvents(t, logs.String())
	skip, ok := events["notify-skip"]
	if !ok {
		t.Fatalf("no notify-skip log line in %q", logs.String())
	}
	if reason, _ := skip["reason"].(string); !strings.Contains(reason, "stage_auto_settle") {
		t.Errorf("notify-skip reason = %v, want it to name the switch", skip["reason"])
	}
}

// TestSettleDeliveryWithoutNotifierIsSilent is the "IM off" side of the §3.2
// matrix: a service with no channel still writes the settlement and logs a debug
// skip instead of failing.
func TestSettleDeliveryWithoutNotifierIsSilent(t *testing.T) {
	now := testClock
	logs := &syncBuffer{}
	svc, st := newTestService(t, &now)
	svc = svc.WithFlow(testFlow(t)).WithLogger(slog.New(slog.NewJSONHandler(logs,
		&slog.HandlerOptions{Level: slog.LevelDebug})))
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	stage := loadStage(t, st, "ps_APP_intake")
	if stage.SettledAt == nil || stage.HandoffMD != "下一段需要知道的交接" {
		t.Fatalf("stage settlement = %v / %q, want it written", stage.SettledAt, stage.HandoffMD)
	}
	events := logEvents(t, logs.String())
	if events["notify-sent"] != nil {
		t.Error("a service without a notifier logged notify-sent")
	}
	if events["notify-skip"] == nil {
		t.Errorf("no notify-skip line in %q", logs.String())
	}
}

// TestSettleNoticeFailureKeepsTheSettlement is AC5/AC6 in data form: a failing send
// is one warn line and one attempt — the settlement, the task and the stage are
// untouched, and nothing is retried.
func TestSettleNoticeFailureKeepsTheSettlement(t *testing.T) {
	now := testClock
	rec := &noticeRecorder{fail: errors.New("send text: code=99991663 msg=invalid credentials")}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	delivered := deliverSettleCard(t, svc, st, twoIssueDelivery)

	stage := loadStage(t, st, "ps_APP_intake")
	if stage.SettledAt == nil || stage.HandoffMD != "下一段需要知道的交接" {
		t.Fatalf("stage settlement after a failed send = %v / %q, want it written",
			stage.SettledAt, stage.HandoffMD)
	}
	if delivered.Status != enum.Done {
		t.Errorf("settlement card status = %s, want done", delivered.Status)
	}

	// No retry: one attempt, and still one after a wait long enough for a retry loop
	// to have fired several times.
	time.Sleep(300 * time.Millisecond)
	if got := rec.attemptCount(); got != 1 {
		t.Errorf("send attempts = %d, want exactly 1 (no retry)", got)
	}
	failed, ok := logEvents(t, logs.String())["notify-failed"]
	if !ok {
		t.Fatalf("no notify-failed line in %q", logs.String())
	}
	if failed["stage_id"] != "ps_APP_intake" || failed["project"] != projectID {
		t.Errorf("notify-failed line = %v, want stage_id/project named", failed)
	}
	if failed["error"] == nil {
		t.Error("notify-failed line carries no error field")
	}
}

// TestSettleNoticeWithBaseURLUsesTheProjectPage checks §3.5: the configured base
// address becomes the project page of line 7 (the fragment is the route the Web
// serves: #/projects/:id).
func TestSettleNoticeWithBaseURLUsesTheProjectPage(t *testing.T) {
	now := testClock
	rec := &noticeRecorder{}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	svc = svc.WithWebBaseURL("https://echuan.example.com")
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	notices := rec.waitNotices(t, 1)
	if want := "https://echuan.example.com/#/projects/" + projectID; notices[0].ProjectURL != want {
		t.Errorf("notice url = %q, want %q", notices[0].ProjectURL, want)
	}
}

// TestSettleNoticeCountsCancelledCards pins line 5 of §3.3: cancelled business cards
// are the second number, and they do not block the dispatch (they are not among the
// four non-terminal states of PRD §4.1).
func TestSettleNoticeCountsCancelledCards(t *testing.T) {
	now := testClock
	rec := &noticeRecorder{}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	createReadyTask(t, svc, projectID, "t_dev", enum.Dev)
	if err := svc.Cancel(context.Background(), "t_dev", "zhang"); err != nil {
		t.Fatalf("cancel t_dev: %v", err)
	}
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	got := rec.waitNotices(t, 1)[0]
	if got.Done != 1 || got.Cancelled != 1 {
		t.Errorf("notice counts = done %d / cancelled %d, want 1/1", got.Done, got.Cancelled)
	}
}

// TestSettleNotifyQueueDropsWhenFull is the bounded-queue half of §3.3: beyond the
// capacity the notice is dropped with a warn line, the producer is never blocked,
// and nothing is retried later.
func TestSettleNotifyQueueDropsWhenFull(t *testing.T) {
	logs := &syncBuffer{}
	hold := make(chan struct{})
	rec := &noticeRecorder{hold: hold}
	q := NewSettleNotifyQueue(rec.render, rec, slog.New(slog.NewJSONHandler(logs, nil)))
	t.Cleanup(func() {
		close(hold)
		q.Close()
	})

	// The consumer takes the first notice and blocks in the sender; the buffer then
	// fills up and the rest is dropped.
	for i := 0; i < settleNotifyQueueCapacity+8; i++ {
		q.Enqueue(SettleNotice{StageID: "ps_full", ProjectCode: "APP"})
	}

	var dropped int
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		entry := map[string]any{}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode log line %q: %v", line, err)
		}
		if entry["event"] == "notify-dropped" && entry["reason"] == "queue full" {
			dropped++
		}
	}
	if dropped == 0 {
		t.Fatalf("no queue-full drop in %q", logs.String())
	}
	// Nothing may grow after the drop: the queue holds capacity items at most.
	if got := len(rec.noticeList()); got > settleNotifyQueueCapacity {
		t.Errorf("rendered notices = %d, want at most the capacity %d", got, settleNotifyQueueCapacity)
	}
}

// TestSettleNotifyQueueTimesOutOneSend is the per-send bound of §3.3: a hanging send
// is cancelled after the configured timeout, logged as a failure and not retried.
func TestSettleNotifyQueueTimesOutOneSend(t *testing.T) {
	logs := &syncBuffer{}
	hold := make(chan struct{})
	defer close(hold)
	rec := &noticeRecorder{hold: hold}
	q := NewSettleNotifyQueue(rec.render, rec, slog.New(slog.NewJSONHandler(logs, nil))).
		WithSettleNotifyTimeout(30 * time.Millisecond)
	t.Cleanup(q.Close)

	q.Enqueue(SettleNotice{StageID: "ps_slow", ProjectCode: "APP"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(logs.String(), "notify-failed") {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !strings.Contains(logs.String(), "notify-failed") {
		t.Fatalf("no notify-failed line after the timeout: %q", logs.String())
	}
	if rec.attemptCount() != 1 {
		t.Errorf("send attempts = %d, want 1 (a timeout is not retried)", rec.attemptCount())
	}
}

// TestSettleNotifyQueueCloseDropsBuffered is the shutdown half of §3.3: a notice the
// process never got to send is dropped with a warn line, not delivered later and not
// kept for a restart.
func TestSettleNotifyQueueCloseDropsBuffered(t *testing.T) {
	logs := &syncBuffer{}
	hold := make(chan struct{})
	rec := &noticeRecorder{hold: hold}
	q := NewSettleNotifyQueue(rec.render, rec, slog.New(slog.NewJSONHandler(logs, nil)))

	q.Enqueue(SettleNotice{StageID: "ps_a", ProjectCode: "APP"})
	q.Enqueue(SettleNotice{StageID: "ps_b", ProjectCode: "APP"})
	q.Enqueue(SettleNotice{StageID: "ps_c", ProjectCode: "APP"})
	// Give the consumer a moment to take the first notice and block in the sender.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && rec.attemptCount() == 0 {
		time.Sleep(2 * time.Millisecond)
	}

	// Close while the consumer is blocked in the sender: that notice is dropped and so
	// is everything still buffered. The blocked send is released afterwards (its
	// context is already cancelled, so it counts as a drop too).
	q.Close()
	close(hold)

	if !strings.Contains(logs.String(), "notify-dropped") {
		t.Fatalf("no notify-dropped line after close: %q", logs.String())
	}
	// Whatever the consumer had in hand when Close landed is dropped too: the send
	// is cancelled with the queue, so a shutdown never produces a "sent" line.
	if strings.Contains(logs.String(), "notify-sent") {
		t.Errorf("a notice was sent after close: %q", logs.String())
	}
	// After Close nothing may be sent any more.
	before := rec.attemptCount()
	q.Enqueue(SettleNotice{StageID: "ps_d", ProjectCode: "APP"})
	time.Sleep(20 * time.Millisecond)
	if got := rec.attemptCount(); got != before {
		t.Errorf("send attempts after close = %d, want %d (a closed queue drops)", got, before)
	}
}

// TestSettleNoticeAt2330IsSent is AC3 with an injected clock: the settlement is
// delivered at 23:30 platform time and the notice goes out immediately. The
// environment cannot change its system clock (U5), so the clock is injected — which
// is also the honest proof: there is no quiet-hours check to bypass, because the
// notification path never reads one.
func TestSettleNoticeAt2330IsSent(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC)
	rec := &noticeRecorder{}
	logs := &syncBuffer{}
	svc, st := newNotifiedService(t, &now, rec, logs)
	projectID := seedProject(t, st, "APP")

	createReadyTask(t, svc, projectID, "t_req", enum.Requirement)
	approveAll(t, svc, st, []cardSeed{{"t_req", enum.Requirement}})
	deliverSettleCard(t, svc, st, twoIssueDelivery)

	got := rec.waitNotices(t, 1)[0]
	if hour, minute := got.SettledAt.Local().Hour(), got.SettledAt.Local().Minute(); hour != 23 || minute != 30 {
		t.Errorf("notice settled_at = %v, want 23:30 local", got.SettledAt.Local())
	}
	if rec.attemptCount() != 1 {
		t.Errorf("send attempts = %d, want 1 at 23:30", rec.attemptCount())
	}
	if !strings.Contains(logs.String(), "notify-sent") {
		t.Errorf("no notify-sent line at 23:30: %q", logs.String())
	}
}
