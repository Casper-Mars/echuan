package im

import (
	"fmt"
	"strings"

	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// The settlement notification text (issue #250 §3.3, seven lines).
//
// It is a plain text message: no interactive card, no buttons, no JSON. That is
// what keeps it apart from the acceptance card — a person reading the group sees
// a sentence, not something to click (PRD §8 risk table, R5 of the plan).
//
// Every line has a documented fallback (§3.3 field table): the message is sent
// even when the project has no name, the stage total is unknown or no base address
// is configured. A notification that silently says nothing about "where do I go
// next" would be worse than a slightly clumsy line.
const (
	// SettleNoticeTitle is the fixed first line. It names the product and the event
	// and matches nothing the acceptance card says.
	SettleNoticeTitle = "驿传｜阶段结算完成"

	settleNoticeAutoText   = "自动派出"
	settleNoticeManualText = "人工派出"
	settleNoticeTimeLayout = "2006-01-02 15:04"
	settleNoticeUnknown    = "（未知）"
)

// RenderSettleNotice renders the seven lines of the settlement notification.
//
// The output is exactly seven lines, each ending with a newline, in the order of
// §3.3: title, project, stage, settlement, tasks, open issues, next step. It
// contains no markup, so the Feishu client shows it as text and auto-links the URL
// of the last line when there is one.
func RenderSettleNotice(n appv3.SettleNotice) string {
	var b strings.Builder
	b.WriteString(SettleNoticeTitle)
	b.WriteString("\n")
	b.WriteString("项目：" + settleNoticeProject(n))
	b.WriteString("\n")
	b.WriteString("阶段：" + settleNoticeStage(n))
	b.WriteString("\n")
	b.WriteString("结算：" + settleNoticeSettlement(n))
	b.WriteString("\n")
	// Line 5 prints both numbers even at zero: "0 张" is information, an omitted
	// number is a question.
	b.WriteString(fmt.Sprintf("任务：完成 %d 张，取消 %d 张", n.Done, n.Cancelled))
	b.WriteString("\n")
	b.WriteString(fmt.Sprintf("遗留问题：%d 条", n.Issues))
	b.WriteString("\n")
	b.WriteString("下一步：" + settleNoticeNext(n))
	b.WriteString("\n")
	return b.String()
}

// settleNoticeProject is line 2: the project name, or its business code when the
// name is empty (§3.3: 取不到时写项目业务编号).
func settleNoticeProject(n appv3.SettleNotice) string {
	if name := strings.TrimSpace(n.ProjectName); name != "" {
		return name
	}
	if code := strings.TrimSpace(n.ProjectCode); code != "" {
		return code
	}
	return settleNoticeUnknown
}

// settleNoticeStage is line 3: "第 N 段（共 M 段）· 阶段显示名". A missing total
// degrades to "第 N 段" (§3.3 分母缺失时只写「第 N 段」); a missing ordinal falls
// back to the label, which is the only name the stage still has.
func settleNoticeStage(n appv3.SettleNotice) string {
	label := strings.TrimSpace(n.StageLabel)
	switch {
	case n.StageOrdinal > 0 && n.StageTotal > 0:
		if label == "" {
			return fmt.Sprintf("第 %d 段（共 %d 段）", n.StageOrdinal, n.StageTotal)
		}
		return fmt.Sprintf("第 %d 段（共 %d 段）· %s", n.StageOrdinal, n.StageTotal, label)
	case n.StageOrdinal > 0:
		if label == "" {
			return fmt.Sprintf("第 %d 段", n.StageOrdinal)
		}
		return fmt.Sprintf("第 %d 段 · %s", n.StageOrdinal, label)
	case label != "":
		return label
	default:
		return settleNoticeUnknown
	}
}

// settleNoticeSettlement is line 4: "已交付 · 交付时间 · 来源：自动派出 / 人工派出".
// The instant is rendered in the platform's local time (the database keeps UTC),
// and it is always present — it is the settlement's own write time (§3.3).
func settleNoticeSettlement(n appv3.SettleNotice) string {
	parts := make([]string, 0, 2)
	if !n.SettledAt.IsZero() {
		parts = append(parts, "已交付 · "+n.SettledAt.Local().Format(settleNoticeTimeLayout))
	} else {
		parts = append(parts, "已交付")
	}
	parts = append(parts, "来源："+settleNoticeSourceText(n.Source))
	return strings.Join(parts, " · ")
}

// settleNoticeSourceText maps the stored source onto its display text. Anything
// that is not the automatic value reads as manual, which is the timeline's own
// default for records written before the field existed (§3.4).
func settleNoticeSourceText(source string) string {
	if strings.TrimSpace(source) == storev3.SettleSourceAuto {
		return settleNoticeAutoText
	}
	return settleNoticeManualText
}

// settleNoticeNext is line 7: where to go and what to decide. With a configured
// base address the project page is a clickable link; without one the line degrades
// to plain-text guidance (U1) — the line is never dropped, because it is the only
// pointer to "what happens now".
func settleNoticeNext(n appv3.SettleNotice) string {
	const decision = "决定推进还是回退（最后一段是完成）"
	if url := strings.TrimSpace(n.ProjectURL); url != "" {
		return "去 Web 打开这个项目，" + decision + "：" + url
	}
	if code := strings.TrimSpace(n.ProjectCode); code != "" {
		return "去 Web 打开项目 " + code + "，" + decision
	}
	return "去 Web 打开这个项目，" + decision
}
