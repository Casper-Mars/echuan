package v3

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The settlement notification of issue #250 §3.3 and the delivery shape §3.3
// pins: a bounded in-process queue, one consumer, one send at a time, a failure
// that is only a log line.
//
// Three rules of the plan are load-bearing and easy to lose:
//
//   - The notification is produced *after* the settlement transaction committed,
//     never inside it. Sending is external IO and the write pool has one
//     connection, so a request inside the transaction would stall every write of
//     the process (§3.1 requirement 1 says the same for the derivative).
//   - A failure is never retried and never touches the settlement: the stage row
//     and the card state are already committed when the queue sees the notice.
//   - Nothing on this path reads QuietHours. "23:30 delivers like 09:00" (AC9) is
//     true because there is no clock check, not because the check falls inside a
//     window.
//
// The text itself lives in internal/im (RenderSettleNotice): the assembly is the
// packaging of the notification, the sending is the IM integration. This file owns
// the data, the timing and the delivery.

const (
	// settleNotifyQueueCapacity bounds the pending notifications (§3.3). A burst of
	// settlements is at most a few per minute; 64 is far above any real rate, and a
	// full queue drops the notice with a warn line instead of growing the process.
	settleNotifyQueueCapacity = 64
	// settleNotifyTimeout bounds one send (§3.3): five seconds, then the notice is
	// dropped. A delivery request must never wait for the group chat.
	settleNotifyTimeout = 5 * time.Second
	// settleNoticeTaskLimit bounds the read that counts line 5. It matches the
	// settlement card's own stage listing (settleCardTaskLimit): the numbers come
	// from the same window the card was rendered from.
	settleNoticeTaskLimit = 200
	// settleNoticeTimeLayout is the layout CompleteSettle writes into settled_at.
	// Reading it back is how line 4 names the delivery instant instead of "now".
	settleNoticeTimeLayout = "2006-01-02T15:04:05.000Z"
)

// SettleNotice is the data of one settlement notification (plan §3.3 field table,
// internal contract §7.2). Every field is already resolved and normalised: the
// renderer only formats, it never reads the database.
//
// StageID and ProjectCode are not part of the message body: they are the log keys
// of §10 (notify-sent / notify-failed / notify-dropped), so a lost notification
// can be traced to a stage without parsing the text.
type SettleNotice struct {
	StageID      string
	ProjectCode  string
	ProjectName  string
	StageOrdinal int
	StageTotal   int
	StageLabel   string
	SettledAt    time.Time
	// Source is the dispatch source of this settlement: storev3.SettleSourceAuto or
	// SettleSourceManual. Anything else is rendered as manual, matching the
	// timeline's own default (§3.4).
	Source string
	// Done and Cancelled are the two numbers of line 5: business cards only, the
	// platform's own cards are not the stage's work.
	Done      int
	Cancelled int
	// Issues is the length of the settlement's problem list. Zero is written as
	// "0 条", never omitted (AC8).
	Issues int
	// ProjectURL is the project page address of line 7, empty when web_base_url is
	// not configured (§3.5 / U1).
	ProjectURL string
}

// SettleTextRenderer renders one notice as the plain text body of the message.
// It is injected so the im package owns the wording and this package stays free
// of copy.
type SettleTextRenderer func(SettleNotice) string

// SettleTextSender posts one plain text message and answers its message id. The
// id is returned because the SDK does, and dropped immediately (§7.3): the notice
// is never patched, so it needs no handle.
type SettleTextSender interface {
	SendText(ctx context.Context, text string) (string, error)
}

// SettleNotifyQueue is the bounded queue of §3.3: one goroutine, one send at a
// time, a warn line per drop, no retry and no persistence. A notice that is lost
// (queue full, shutdown, send failure) is lost on purpose.
//
// The zero value is not usable; build it with NewSettleNotifyQueue.
type SettleNotifyQueue struct {
	render  SettleTextRenderer
	send    SettleTextSender
	logger  *slog.Logger
	timeout time.Duration

	queue chan SettleNotice
	ctx   context.Context
	stop  context.CancelFunc
	wg    sync.WaitGroup
	once  sync.Once
}

// NewSettleNotifyQueue starts the consumer. The queue runs until Close, which the
// process does at shutdown; notices still buffered then are dropped with a warn.
func NewSettleNotifyQueue(render SettleTextRenderer, send SettleTextSender, logger *slog.Logger) *SettleNotifyQueue {
	if logger == nil {
		logger = slog.Default()
	}
	q := &SettleNotifyQueue{
		render:  render,
		send:    send,
		logger:  logger,
		timeout: settleNotifyTimeout,
		queue:   make(chan SettleNotice, settleNotifyQueueCapacity),
	}
	q.ctx, q.stop = context.WithCancel(context.Background())
	q.wg.Add(1)
	go q.run()
	return q
}

// WithSettleNotifyTimeout replaces the per-send bound. It exists for tests (which
// must not wait five seconds) and for an operator who wants a different bound than
// the documented default.
func (q *SettleNotifyQueue) WithSettleNotifyTimeout(d time.Duration) *SettleNotifyQueue {
	if q != nil && d > 0 {
		q.timeout = d
	}
	return q
}

// Enqueue hands one notice to the consumer. It never blocks and never returns an
// error: a full queue, a closed queue and a disabled sender are all "this one
// notification is dropped and logged", which is exactly what the plan asks for.
func (q *SettleNotifyQueue) Enqueue(n SettleNotice) {
	if q == nil {
		return
	}
	select {
	case <-q.ctx.Done():
		q.logDropped(n, "queue closed")
		return
	default:
	}
	select {
	case q.queue <- n:
	case <-q.ctx.Done():
		q.logDropped(n, "queue closed")
	default:
		q.logDropped(n, "queue full")
	}
}

// Close stops the consumer and drops whatever is still buffered. It is safe to call
// twice and safe to call on a nil queue.
func (q *SettleNotifyQueue) Close() {
	if q == nil {
		return
	}
	q.once.Do(func() {
		q.stop()
		q.wg.Wait()
	})
}

// run is the single consumer (§3.3): one notice at a time, in arrival order.
func (q *SettleNotifyQueue) run() {
	defer q.wg.Done()
	defer func() {
		if rec := recover(); rec != nil {
			q.logger.Error("stage_settle", "event", "notify-panicked", "panic", rec)
		}
	}()
	for {
		select {
		case <-q.ctx.Done():
			q.dropBuffered()
			return
		case n := <-q.queue:
			q.deliver(n)
		}
	}
}

// deliver sends one notice. Every outcome is one log line and nothing else: no
// retry, no requeue, no state written back (§3.3 / §7.2).
func (q *SettleNotifyQueue) deliver(n SettleNotice) {
	ctx, cancel := context.WithTimeout(q.ctx, q.timeout)
	defer cancel()

	id, err := q.send.SendText(ctx, q.render(n))
	if err != nil {
		// A send interrupted by the shutdown is a drop, not a failure: the process
		// is going away, nobody asked the group chat to wait.
		if q.ctx.Err() != nil {
			q.logDropped(n, "shutdown")
			return
		}
		q.logger.Warn("stage_settle",
			"event", "notify-failed",
			"stage_id", n.StageID,
			"project", n.ProjectCode,
			"error", err,
		)
		return
	}
	q.logger.Info("stage_settle",
		"event", "notify-sent",
		"stage_id", n.StageID,
		"project", n.ProjectCode,
		"message_id", id,
	)
}

// dropBuffered empties the queue at shutdown, one warn line per notice: the
// operator can see which settlements did not reach the group.
func (q *SettleNotifyQueue) dropBuffered() {
	for {
		select {
		case n := <-q.queue:
			q.logDropped(n, "shutdown")
		default:
			return
		}
	}
}

func (q *SettleNotifyQueue) logDropped(n SettleNotice, reason string) {
	q.logger.Warn("stage_settle",
		"event", "notify-dropped",
		"stage_id", n.StageID,
		"project", n.ProjectCode,
		"reason", reason,
	)
}

// WithWebBaseURL installs the configured project page base (§3.5). It is only used
// to build line 7 of the notification; an empty value is the documented
// degradation (plain-text guidance, U1), not an error.
func (s *Service) WithWebBaseURL(base string) *Service {
	s.webBaseURL = strings.TrimSpace(base)
	return s
}

// WithSettleNotifier installs the settlement notification channel (§3.3). A nil
// queue means "no notification", which is what the wiring passes when the IM
// integration is off (§3.2 matrix).
func (s *Service) WithSettleNotifier(q *SettleNotifyQueue) *Service {
	s.notify = q
	return s
}

// notifySettlement produces the notification of one delivered settlement (§3.3).
//
// It runs after the settlement transaction committed: reportSettle calls it once
// CompleteSettle returned, so a broken queue, a slow send or a failed send can
// never change what was written. Everything here is therefore best-effort — a
// read that fails, a missing chat, a full queue: one log line, no error returned,
// because the delivery already happened.
func (s *Service) notifySettlement(ctx context.Context, task storev3.Task, settledAt, issuesJSON string) {
	stageID := ""
	if task.ProjectStage != nil {
		stageID = *task.ProjectStage
	}
	if s.notify == nil {
		// §8 of the plan: IM not configured is a debug line, not a warning — an
		// instance without the integration is a normal instance.
		s.logger.Debug("stage_settle",
			"event", "notify-skip", "stage_id", stageID, "project", task.ProjectCode,
			"reason", "im disabled")
		return
	}
	// §3.2: closing stage_auto_settle also stops the notifications. The switch that
	// stops the dispatch stops the message about the dispatch.
	if !s.stageAutoSettle {
		s.logger.Debug("stage_settle",
			"event", "notify-skip", "stage_id", stageID, "project", task.ProjectCode,
			"reason", "stage_auto_settle is off")
		return
	}
	notice, err := s.buildSettleNotice(ctx, task, settledAt, issuesJSON)
	if err != nil {
		s.logger.Warn("stage_settle",
			"event", "notify-dropped",
			"stage_id", stageID,
			"project", task.ProjectCode,
			"reason", "assemble failed",
			"error", err,
		)
		return
	}
	s.notify.Enqueue(notice)
}

// buildSettleNotice resolves the seven lines of §3.3 from committed state. Every
// read is a read-pool query: no write, no lock, nothing that could delay another
// settlement.
func (s *Service) buildSettleNotice(ctx context.Context, task storev3.Task, settledAt, issuesJSON string) (SettleNotice, error) {
	stageID := ""
	if task.ProjectStage != nil {
		stageID = *task.ProjectStage
	}
	project, err := storev3.GetProject(ctx, s.st.Read(), task.ProjectCode)
	if err != nil {
		return SettleNotice{}, fmt.Errorf("read project %s: %w", task.ProjectCode, err)
	}
	if stageID == "" {
		return SettleNotice{}, fmt.Errorf("settlement card %s belongs to no stage", task.TaskID)
	}
	stage, err := storev3.GetProjectStage(ctx, s.st.Read(), stageID)
	if err != nil {
		return SettleNotice{}, fmt.Errorf("read stage %s: %w", stageID, err)
	}
	cards, err := storev3.ListTasks(ctx, s.st.Read(), storev3.TaskFilter{StageID: stageID, Limit: settleNoticeTaskLimit})
	if err != nil {
		return SettleNotice{}, fmt.Errorf("list stage cards %s: %w", stageID, err)
	}
	done, cancelled := businessTerminalCounts(cards)
	return SettleNotice{
		StageID:      stage.StageID,
		ProjectCode:  task.ProjectCode,
		ProjectName:  project.Name,
		StageOrdinal: stage.Ordinal,
		StageTotal:   stageTotal(s.flow),
		StageLabel:   stage.Label,
		SettledAt:    settleNoticeTime(settledAt, s.now()),
		Source:       settleNoticeSource(stage.NotesJSON),
		Done:         done,
		Cancelled:    cancelled,
		Issues:       len(decodeIssues(issuesJSON)),
		ProjectURL:   settleProjectURL(s.webBaseURL, task.ProjectCode),
	}, nil
}

// businessTerminalCounts counts line 5 (§3.3): the done and cancelled business
// cards of the stage. Platform cards are excluded — they are the platform's own
// work — and failed cards are in neither number, which is the copy the PRD asks
// for (U3 keeps them out until that decision is made).
func businessTerminalCounts(cards []storev3.Task) (done, cancelled int) {
	for _, card := range cards {
		if enum.IsPlatformKind(card.Kind) {
			continue
		}
		switch card.Status {
		case enum.Done:
			done++
		case enum.Cancelled:
			cancelled++
		}
	}
	return done, cancelled
}

// settleNoticeSource answers line 4's dispatch source from the stage timeline: the
// latest "settle" note is the dispatch this delivery belongs to (§3.4). A timeline
// without the field predates it, which means a human clicked, so manual is the
// default rather than an error.
func settleNoticeSource(notesJSON string) string {
	var notes []struct {
		Action string `json:"action"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(notesJSON), &notes); err != nil {
		return storev3.SettleSourceManual
	}
	for i := len(notes) - 1; i >= 0; i-- {
		if notes[i].Action != "settle" {
			continue
		}
		if notes[i].Source == storev3.SettleSourceAuto {
			return storev3.SettleSourceAuto
		}
		return storev3.SettleSourceManual
	}
	return storev3.SettleSourceManual
}

// settleNoticeTime reads the delivery instant back from the value CompleteSettle
// wrote. A value that does not parse (hand-edited database) falls back to the
// current time instead of hiding line 4: the plan says the time is always there.
func settleNoticeTime(raw string, fallback time.Time) time.Time {
	if parsed, err := time.Parse(settleNoticeTimeLayout, strings.TrimSpace(raw)); err == nil {
		return parsed
	}
	return fallback
}

// settleProjectURL builds the address of line 7 (§3.5). The configured base is
// validated and stripped of its trailing slash at startup, so the hash route is
// appended directly. An empty base (or a project without a code) answers "" and the
// renderer degrades the line to plain-text guidance.
func settleProjectURL(base, projectCode string) string {
	base = strings.TrimSpace(base)
	code := strings.TrimSpace(projectCode)
	if base == "" || code == "" {
		return ""
	}
	return base + "/#/projects/" + code
}
