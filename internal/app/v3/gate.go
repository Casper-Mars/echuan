package v3

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// MaterialBodyFunc reads one material version bytes. The API layer wires the
// material service into it, so the settlement path can parse the delivered JSON
// without the V3 service depending on the object store (§7.4 step 3).
type MaterialBodyFunc func(ctx context.Context, materialID string) ([]byte, error)

// validateActor guards the self-reported actor of a stage action (§6.5): it is
// required, bounded and never an agent identity, because the three stage actions
// are the human side of the loop.
func validateActor(actor string) error {
	trimmed := strings.TrimSpace(actor)
	if trimmed == "" {
		return invalid("actor is required")
	}
	if len([]rune(trimmed)) > 64 {
		return invalid("actor must be at most 64 characters")
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "agent:") {
		return invalid("actor is the person making the decision; an agent: prefix is not allowed")
	}
	return nil
}

// kindLabel renders one kind as label(name), the spelling the card templates and
// the kind_not_in_stage message use. A kind the running flow no longer knows keeps
// its id: a stage row outlives the configuration it was created under.
func kindLabel(flow platform.FlowConfig, kind enum.TaskKind) string {
	if business, ok := flow.KindByID(int(kind)); ok {
		return fmt.Sprintf("%s(%s)", business.LabelOrName(), business.Name)
	}
	if platformKind, ok := platform.PlatformKindByID(int(kind)); ok {
		return fmt.Sprintf("%s(%s)", platformKind.Label, platformKind.Name)
	}
	return fmt.Sprintf("kind(%d)", int(kind))
}

// whitelistText renders a stage whitelist snapshot as "label(name), ...".
func whitelistText(flow platform.FlowConfig, ids []int) string {
	if len(ids) == 0 {
		return "（无）"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, kindLabel(flow, enum.TaskKind(id)))
	}
	return strings.Join(parts, ", ")
}

// taskLines renders the cards already in a stage for a card body ("无" when there
// are none). Platform cards are skipped: the orchestration card of the stage is the
// reader itself, and a settlement card is not work to arrange.
func taskLines(flow platform.FlowConfig, tasks []storev3.Task) string {
	lines := make([]string, 0, len(tasks))
	for _, task := range tasks {
		if enum.IsPlatformKind(task.Kind) {
			continue
		}
		lines = append(lines, fmt.Sprintf("- %s %s（%s）%s",
			task.TaskID, task.Title, kindLabel(flow, task.Kind), task.Status))
	}
	if len(lines) == 0 {
		return "无\n"
	}
	return strings.Join(lines, "\n") + "\n"
}

// stageTotal is the denominator every stage card uses: the number of stages the
// running flow configures (M), not the number of rows the project materialised.
// A project that started at the Nth stage has M-N+1 rows but still belongs to an
// M-stage sequence, so its cards must read "第 N/M 阶段" (issue #209 A-3).
func stageTotal(flow platform.FlowConfig) int {
	return len(flow.Stages)
}

// quotedBlock renders a block of prose as a markdown quote.
func quotedBlock(body string) string {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return "> （无）\n"
	}
	lines := strings.Split(trimmed, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n") + "\n"
}

// newTaskID renders one task business id (t_<ULID>) for a platform card.
func newTaskID(at time.Time) (string, error) {
	ulid, err := platform.NewULID(at)
	if err != nil {
		return "", err
	}
	return "t_" + ulid, nil
}

// orchestrateRequest is what one of the three triggers knows when a stage opens
// (§7.3): the stage identity, its whitelist, the upstream handoff (or the rollback
// reason and the target issue list) and the cards that already exist in the stage.
type orchestrateRequest struct {
	stageLabel string
	ordinal    int
	total      int
	kinds      []int
	existing   []storev3.Task
	handoff    string
	reason     string
	issues     []settleIssue
	// startFrom is the configured position this project started at, set only by
	// project creation (issue #209 A-2): 0 or 1 means "from the first stage",
	// N > 1 means "this project has no upstream stages at all". It is a fact
	// about the project, not about the call, so advance and rollback leave it 0
	// and their card text stays exactly what it was.
	startFrom int
}

// orchestrateCard renders the stage orchestration card (§7.3). One template, three
// triggers: a stage that opens for the first time, one that is re-entered after a
// rollback (the incremental form, which lists the cards that already exist) and the
// rollback target itself, whose body adds the reason and its own issue list.
func orchestrateCard(flow platform.FlowConfig, at time.Time, maxAttempts int,
	req orchestrateRequest) (storev3.PlatformCard, error) {
	taskID, err := newTaskID(at)
	if err != nil {
		return storev3.PlatformCard{}, err
	}
	title := fmt.Sprintf("阶段编排：%s（第 %d/%d 阶段）", req.stageLabel, req.ordinal, req.total)

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "可用任务类型（白名单）：%s\n\n", whitelistText(flow, req.kinds))
	// A project that started mid-flow has no upstream stage, so it has no handoff
	// to read: the body says so once, instead of quoting an empty handoff as if
	// one stage had handed nothing down (issue #209 A-9). The upstream-handoff
	// block and the rollback-reason block are both absent in that case.
	if req.startFrom > 1 && strings.TrimSpace(req.reason) == "" && strings.TrimSpace(req.handoff) == "" {
		fmt.Fprintf(&b, "本项目从第 %d 阶段起步、无上游交接：这是本项目的第一个阶段，没有上一段留下的说明。\n", req.startFrom)
	} else {
		b.WriteString("上游给的说明：\n")
		if strings.TrimSpace(req.reason) != "" {
			fmt.Fprintf(&b, "> 回退理由：%s\n", strings.TrimSpace(req.reason))
			for _, issue := range req.issues {
				fmt.Fprintf(&b, "> - [%s] %s\n", issue.Stage, issue.Detail)
			}
		} else {
			b.WriteString(quotedBlock(req.handoff))
		}
	}
	b.WriteString("\n本阶段现有任务：\n")
	b.WriteString(taskLines(flow, req.existing))
	b.WriteString("\n你要做的：\n")
	if len(req.existing) == 0 {
		b.WriteString("1. 本阶段还没有任务：按上游说明与本阶段的职责，用 echuan_task_create 把该干的活建出来；\n")
	} else {
		b.WriteString("1. 本阶段已有任务：逐条判断是否受上游变更影响，受影响就在本阶段建新任务调整，不要删已完成的任务；\n")
	}
	b.WriteString("2. 不要建其它阶段的任务，不要建平台类型任务；\n")
	b.WriteString("3. 交付一份说明：建了 / 调整了哪些任务、为什么、还差什么。\n")

	return storev3.PlatformCard{
		TaskID:      taskID,
		Title:       title,
		Body:        b.String(),
		MaxAttempts: maxAttempts,
	}, nil
}

// settleCard renders the settlement card of one stage (§7.4 step 6). The card asks
// for the JSON the platform parses on delivery; it never asks for a verdict,
// because a settlement is not a review.
func settleCard(flow platform.FlowConfig, at time.Time, maxAttempts int,
	stageLabel string, ordinal, total int, existing []storev3.Task) (storev3.PlatformCard, error) {
	taskID, err := newTaskID(at)
	if err != nil {
		return storev3.PlatformCard{}, err
	}
	title := fmt.Sprintf("阶段结算：%s（第 %d/%d 阶段）", stageLabel, ordinal, total)

	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	b.WriteString("本阶段任务：\n")
	b.WriteString(taskLines(flow, existing))
	b.WriteString("\n你要做的：\n")
	b.WriteString("1. 通读本阶段各任务的交付物与当前状态；\n")
	b.WriteString("2. 交付一份 JSON 正文（material_kind=report），结构为：\n")
	b.WriteString(`   {"handoff_md": "下一阶段需要知道的交接事项", "issues": [{"stage": "<阶段 key / label / 序号>", "detail": "一句话问题"}]}` + "\n")
	b.WriteString("3. handoff_md 必填；issues 可以为空数组，每条的 stage 必须属于本项目阶段；\n")
	b.WriteString("4. 只报问题，不要改任务状态，也不要建其它任务。\n")

	return storev3.PlatformCard{
		TaskID:      taskID,
		Title:       title,
		Body:        b.String(),
		MaxAttempts: maxAttempts,
	}, nil
}

// SettleStage dispatches (or re-dispatches) the settlement card of one stage
// (§7.4). The card text is rendered here; the state machine — open stage, no
// unfinished business card, one settlement at a time — belongs to the store.
func (s *Service) SettleStage(ctx context.Context, stageID, actor string) (storev3.SettleResult, error) {
	if strings.TrimSpace(stageID) == "" {
		return storev3.SettleResult{}, invalid("stage_id is required")
	}
	if err := validateActor(actor); err != nil {
		return storev3.SettleResult{}, err
	}
	stage, err := storev3.GetProjectStage(ctx, s.st.Read(), stageID)
	if err != nil {
		return storev3.SettleResult{}, Translate(err)
	}
	existing, err := storev3.ListTasks(ctx, s.st.Read(), storev3.TaskFilter{StageID: stage.StageID, Limit: 200})
	if err != nil {
		return storev3.SettleResult{}, Translate(err)
	}
	card, err := settleCard(s.flow, s.now(), s.attemptLimit(0), stage.Label, stage.Ordinal, stageTotal(s.flow), existing)
	if err != nil {
		return storev3.SettleResult{}, err
	}
	result, err := storev3.SettleStage(ctx, s.st, storev3.SettleInput{
		StageID: stage.StageID,
		Actor:   strings.TrimSpace(actor),
		Now:     s.nowString(),
		Card:    card,
	})
	return result, Translate(err)
}

// AdvanceStage completes the open stage and opens the next one (§7.5). The next
// stage card is rendered from the handoff the completed stage produced: initial
// when the next stage is empty, incremental when it already has cards (a stage
// re-entered after a rollback).
func (s *Service) AdvanceStage(ctx context.Context, stageID, actor string) (storev3.AdvanceResult, error) {
	if strings.TrimSpace(stageID) == "" {
		return storev3.AdvanceResult{}, invalid("stage_id is required")
	}
	if err := validateActor(actor); err != nil {
		return storev3.AdvanceResult{}, err
	}
	stage, err := storev3.GetProjectStage(ctx, s.st.Read(), stageID)
	if err != nil {
		return storev3.AdvanceResult{}, Translate(err)
	}
	stages, err := storev3.ListProjectStages(ctx, s.st.Read(), stage.ProjectCode)
	if err != nil {
		return storev3.AdvanceResult{}, Translate(err)
	}

	var card *storev3.PlatformCard
	for i := range stages {
		if stages[i].Ordinal != stage.Ordinal+1 {
			continue
		}
		next := stages[i]
		existing, err := storev3.ListTasks(ctx, s.st.Read(), storev3.TaskFilter{StageID: next.StageID, Limit: 200})
		if err != nil {
			return storev3.AdvanceResult{}, Translate(err)
		}
		built, err := orchestrateCard(s.flow, s.now(), s.attemptLimit(0), orchestrateRequest{
			stageLabel: next.Label,
			ordinal:    next.Ordinal,
			total:      stageTotal(s.flow),
			kinds:      stageKindIDs(next),
			existing:   existing,
			handoff:    stage.HandoffMD,
		})
		if err != nil {
			return storev3.AdvanceResult{}, err
		}
		card = &built
		break
	}

	result, err := storev3.AdvanceStage(ctx, s.st, storev3.AdvanceInput{
		StageID: stage.StageID,
		Actor:   strings.TrimSpace(actor),
		Now:     s.nowString(),
		Next:    card,
	})
	return result, Translate(err)
}

// RollbackStage re-opens a done stage and suspends every downstream stage that had
// moved (§7.6). The reason and the target issue list are the whole basis: a
// rollback deliberately does not require a settlement.
func (s *Service) RollbackStage(ctx context.Context, targetStageID, actor, reason string) (storev3.RollbackResult, error) {
	if strings.TrimSpace(targetStageID) == "" {
		return storev3.RollbackResult{}, invalid("target_stage_id is required")
	}
	if err := validateActor(actor); err != nil {
		return storev3.RollbackResult{}, err
	}
	target, err := storev3.GetProjectStage(ctx, s.st.Read(), targetStageID)
	if err != nil {
		return storev3.RollbackResult{}, Translate(err)
	}
	existing, err := storev3.ListTasks(ctx, s.st.Read(), storev3.TaskFilter{StageID: target.StageID, Limit: 200})
	if err != nil {
		return storev3.RollbackResult{}, Translate(err)
	}
	card, err := orchestrateCard(s.flow, s.now(), s.attemptLimit(0), orchestrateRequest{
		stageLabel: target.Label,
		ordinal:    target.Ordinal,
		total:      stageTotal(s.flow),
		kinds:      stageKindIDs(target),
		existing:   existing,
		reason:     strings.TrimSpace(reason),
		issues:     decodeIssues(target.IssuesJSON),
	})
	if err != nil {
		return storev3.RollbackResult{}, err
	}
	result, err := storev3.RollbackStage(ctx, s.st, storev3.RollbackInput{
		TargetStageID: target.StageID,
		Actor:         strings.TrimSpace(actor),
		Reason:        strings.TrimSpace(reason),
		Now:           s.nowString(),
		Card:          card,
	})
	return result, Translate(err)
}

// stageKindIDs decodes a stage whitelist snapshot. A hand-edited (unreadable) snapshot
// answers an empty list: the card body is advisory output, never a reason to fail
// a transition.
func stageKindIDs(stage storev3.ProjectStage) []int {
	ids, err := stage.StageKinds()
	if err != nil {
		return nil
	}
	return ids
}

// settleDelivery is the JSON a settlement card delivers (§7.4 step 3).
type settleDelivery struct {
	HandoffMD string        `json:"handoff_md"`
	Issues    []settleIssue `json:"issues"`
}

// settleIssue is one problem entry. Stage is resolved to the stage_key snapshot
// before it is stored, so a later read never depends on how the agent spelled it.
type settleIssue struct {
	Stage  string `json:"stage"`
	Detail string `json:"detail"`
}

// decodeIssues expands the issues column of a stage row.
func decodeIssues(raw string) []settleIssue {
	issues := []settleIssue{}
	if strings.TrimSpace(raw) == "" {
		return issues
	}
	if err := json.Unmarshal([]byte(raw), &issues); err != nil {
		return []settleIssue{}
	}
	return issues
}

// resolveStageSpelling maps what an agent wrote (stage key, label or ordinal) onto
// one stage of the project. The snapshot it returns is what gets stored.
func resolveStageSpelling(stages []storev3.ProjectStage, raw string) (storev3.ProjectStage, bool) {
	spelling := strings.TrimSpace(raw)
	if spelling == "" {
		return storev3.ProjectStage{}, false
	}
	for _, stage := range stages {
		if strings.EqualFold(stage.Key, spelling) || strings.EqualFold(stage.Label, spelling) {
			return stage, true
		}
	}
	if ordinal, err := strconv.Atoi(spelling); err == nil {
		for _, stage := range stages {
			if stage.Ordinal == ordinal {
				return stage, true
			}
		}
	}
	return storev3.ProjectStage{}, false
}

// stageOptions renders the stages an agent may name, for the settle_invalid
// message: an error that lists the choices is recoverable without a second read.
func stageOptions(stages []storev3.ProjectStage) string {
	parts := make([]string, 0, len(stages))
	for _, stage := range stages {
		parts = append(parts, fmt.Sprintf("%s(%s,%d)", stage.Label, stage.Key, stage.Ordinal))
	}
	if len(parts) == 0 {
		return "（本项目没有阶段）"
	}
	return strings.Join(parts, "、")
}

// parseSettleDelivery validates the delivered JSON and normalises it (§7.4 step 3).
// It returns the handoff text and the issues JSON that lands in the stage row.
//
// Nothing is written here: an invalid delivery answers 409 settle_invalid while the
// card keeps its lease, so the agent can fix the body and report again.
func (s *Service) parseSettleDelivery(ctx context.Context, projectCode, raw string) (string, string, error) {
	var delivery settleDelivery
	if err := json.Unmarshal([]byte(raw), &delivery); err != nil {
		return "", "", conflictCode("settle_invalid", "结算正文不是合法的 JSON：%v", err)
	}
	handoff := strings.TrimSpace(delivery.HandoffMD)
	if handoff == "" {
		return "", "", conflictCode("settle_invalid", "结算正文缺少 handoff_md")
	}
	stages, err := storev3.ListProjectStages(ctx, s.st.Read(), projectCode)
	if err != nil {
		return "", "", Translate(err)
	}
	normalised := make([]settleIssue, 0, len(delivery.Issues))
	for i, issue := range delivery.Issues {
		stage, ok := resolveStageSpelling(stages, issue.Stage)
		if !ok {
			return "", "", conflictCode("settle_invalid",
				"issues[%d].stage = %q 不是本项目的阶段；可选：%s", i, strings.TrimSpace(issue.Stage), stageOptions(stages))
		}
		detail := strings.TrimSpace(issue.Detail)
		if detail == "" {
			return "", "", conflictCode("settle_invalid", "issues[%d].detail 不能为空", i)
		}
		normalised = append(normalised, settleIssue{Stage: stage.Key, Detail: detail})
	}
	issuesJSON, err := json.Marshal(normalised)
	if err != nil {
		return "", "", fmt.Errorf("settlement issues: %w", err)
	}
	return handoff, string(issuesJSON), nil
}

// reportSettle is the settlement half of POST /v1/tasks/report (§7.4): the delivery
// is parsed, then one transaction writes the stage row and closes the card.
func (s *Service) reportSettle(ctx context.Context, task storev3.Task, leaseID, materialID string) (storev3.Task, error) {
	// The lease check comes first: an agent that lost the card gets the lease
	// answer, not a verdict on a body nobody will keep.
	if task.Status != enum.InProgress || task.LeaseID == nil || *task.LeaseID != leaseID {
		return storev3.Task{}, Translate(fmt.Errorf("%w: %s", storev3.ErrLeaseLost, task.TaskID))
	}
	if s.materialBody == nil {
		return storev3.Task{}, errors.New("v3: the material body reader is not wired; settlement needs it")
	}
	material, err := storev3.GetMaterial(ctx, s.st.Read(), materialID)
	if err != nil {
		return storev3.Task{}, Translate(err)
	}
	body, err := s.materialBody(ctx, material.MaterialID)
	if err != nil {
		return storev3.Task{}, fmt.Errorf("v3: read settlement delivery %s: %w", material.MaterialID, err)
	}
	handoff, issuesJSON, err := s.parseSettleDelivery(ctx, task.ProjectCode, string(body))
	if err != nil {
		return storev3.Task{}, err
	}
	// One clock read for the whole delivery: the stage row, the timeline entry and
	// the notification must describe the same instant (§3.3 line 4).
	now := s.nowString()
	if err := storev3.CompleteSettle(ctx, s.st, storev3.SettleReportInput{
		TaskID:     task.TaskID,
		LeaseID:    leaseID,
		MaterialID: material.ID,
		HandoffMD:  handoff,
		IssuesJSON: issuesJSON,
		Now:        now,
	}); err != nil {
		return storev3.Task{}, Translate(err)
	}
	// The notification is produced after the transaction committed, never inside it
	// (§3.3): it is external IO, and the write pool has a single connection. A
	// failure of the queue or of the send is only a log line — the settlement and
	// the card state above are already committed and never depend on it.
	s.notifySettlement(ctx, task, now, issuesJSON)
	return s.GetTask(ctx, task.TaskID)
}
