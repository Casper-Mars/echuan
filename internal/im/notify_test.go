package im

import (
	"strings"
	"testing"
	"time"

	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// Rendering of the settlement notification (issue #250 §3.3 / AC7 / AC8): seven
// lines, every documented fallback, and not one character of card JSON. The text
// is what a person reads in the group, so it is asserted line by line instead of
// "contains".

var noticeAt = time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)

// fullNotice is a notice whose every field is present.
func fullNotice() appv3.SettleNotice {
	return appv3.SettleNotice{
		StageID:      "ps_APP_intake",
		ProjectCode:  "p_APP",
		ProjectName:  "自动结算项目",
		StageOrdinal: 1,
		StageTotal:   4,
		StageLabel:   "立项",
		SettledAt:    noticeAt,
		Source:       storev3.SettleSourceAuto,
		Done:         3,
		Cancelled:    1,
		Issues:       2,
		ProjectURL:   "https://echuan.example.com/#/projects/p_APP",
	}
}

// linesOf splits a rendered notice into its lines, dropping the trailing empty one
// a final newline produces. It fails when the body does not end with a newline:
// a message glued to the next line of the chat is a bug, not a preference.
func linesOf(t *testing.T, body string) []string {
	t.Helper()
	if !strings.HasSuffix(body, "\n") {
		t.Fatalf("notice does not end with a newline: %q", body)
	}
	return strings.Split(strings.TrimSuffix(body, "\n"), "\n")
}

// TestRenderSettleNoticeSevenLines is AC7 (§3.3): exactly the seven documented
// lines, in order, and no card markup of any kind.
func TestRenderSettleNoticeSevenLines(t *testing.T) {
	body := RenderSettleNotice(fullNotice())
	lines := linesOf(t, body)
	if len(lines) != 7 {
		t.Fatalf("lines = %d (%q), want 7", len(lines), lines)
	}
	wants := []string{
		SettleNoticeTitle,
		"项目：自动结算项目",
		"阶段：第 1 段（共 4 段）· 立项",
		"结算：已交付 · " + noticeAt.Local().Format(settleNoticeTimeLayout) + " · 来源：自动派出",
		"任务：完成 3 张，取消 1 张",
		"遗留问题：2 条",
		"下一步：去 Web 打开这个项目，决定推进还是回退（最后一段是完成）：https://echuan.example.com/#/projects/p_APP",
	}
	for i, want := range wants {
		if lines[i] != want {
			t.Errorf("line %d = %q, want %q", i+1, lines[i], want)
		}
	}
	// PRD §8 / R5: the notice must never look like the acceptance card. A text
	// message carries no JSON body and no button, which is visible in the body itself.
	if strings.Contains(body, "{") || strings.Contains(body, "\"") {
		t.Errorf("notice carries JSON-ish content: %q", body)
	}
	if strings.Contains(strings.ToLower(body), "interactive") || strings.Contains(body, "按钮") {
		t.Errorf("notice carries card wording: %q", body)
	}
}

// TestRenderSettleNoticeZeroIssues is AC8 (§3.3): an empty problem list is written
// as "0 条", never omitted and never blank.
func TestRenderSettleNoticeZeroIssues(t *testing.T) {
	notice := fullNotice()
	notice.Issues = 0
	lines := linesOf(t, RenderSettleNotice(notice))
	if got := lines[5]; got != "遗留问题：0 条" {
		t.Errorf("line 6 = %q, want 遗留问题：0 条", got)
	}
}

// TestRenderSettleNoticeWithoutBaseURL is AC7's degradation (§3.5, U1): no
// configured base address keeps the line and turns it into plain-text guidance.
func TestRenderSettleNoticeWithoutBaseURL(t *testing.T) {
	notice := fullNotice()
	notice.ProjectURL = ""
	body := RenderSettleNotice(notice)
	lines := linesOf(t, body)
	if len(lines) != 7 {
		t.Fatalf("lines = %d, want 7 even without a base address", len(lines))
	}
	want := "下一步：去 Web 打开项目 p_APP，决定推进还是回退（最后一段是完成）"
	if lines[6] != want {
		t.Errorf("line 7 = %q, want %q", lines[6], want)
	}
	if strings.Contains(body, "http") {
		t.Errorf("notice without a base address still carries a link: %q", body)
	}
}

// TestRenderSettleNoticeWithBaseURL is the configured half of AC7: line 7 is a
// clickable address.
func TestRenderSettleNoticeWithBaseURL(t *testing.T) {
	lines := linesOf(t, RenderSettleNotice(fullNotice()))
	if !strings.Contains(lines[6], "https://echuan.example.com/#/projects/p_APP") {
		t.Errorf("line 7 = %q, want the project page address", lines[6])
	}
}

// TestRenderSettleNoticeFallbacks walks the §3.3 fallback column: a missing project
// name falls back to the project code, a missing stage total to "第 N 段", a
// missing label to the position alone, and a manual dispatch reads 人工派出.
func TestRenderSettleNoticeFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mutate   func(*appv3.SettleNotice)
		wantLine [7]string // "" = not asserted
	}{
		{
			name:     "project without a name",
			mutate:   func(n *appv3.SettleNotice) { n.ProjectName = "" },
			wantLine: [7]string{"", "项目：p_APP"},
		},
		{
			name:     "stage total unknown",
			mutate:   func(n *appv3.SettleNotice) { n.StageTotal = 0 },
			wantLine: [7]string{"", "", "阶段：第 1 段 · 立项"},
		},
		{
			name:     "stage label unknown",
			mutate:   func(n *appv3.SettleNotice) { n.StageLabel = "" },
			wantLine: [7]string{"", "", "阶段：第 1 段（共 4 段）"},
		},
		{
			name:     "manual dispatch",
			mutate:   func(n *appv3.SettleNotice) { n.Source = storev3.SettleSourceManual },
			wantLine: [7]string{"", "", "", ""},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			notice := fullNotice()
			tc.mutate(&notice)
			lines := linesOf(t, RenderSettleNotice(notice))
			for i, want := range tc.wantLine {
				if want != "" && lines[i] != want {
					t.Errorf("line %d = %q, want %q", i+1, lines[i], want)
				}
			}
			if tc.name == "manual dispatch" && !strings.Contains(lines[3], "来源：人工派出") {
				t.Errorf("line 4 = %q, want 来源：人工派出", lines[3])
			}
		})
	}
}

// TestRenderSettleNoticeIgnoresQuietHours pins the one discipline of §3.3 that is
// invisible in the text: nothing about the message depends on the time of day.
// AC9 ("23:30 sends like 09:00") holds because neither the renderer nor the
// delivery path looks at a clock window: a notice produced at 23:30 renders exactly
// like one produced at 09:30, apart from the timestamp it reports.
func TestRenderSettleNoticeIgnoresQuietHours(t *testing.T) {
	night := fullNotice()
	night.SettledAt = time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC)
	evening := linesOf(t, RenderSettleNotice(night))

	morning := fullNotice()
	morning.SettledAt = time.Date(2026, 12, 3, 9, 30, 0, 0, time.UTC)
	day := linesOf(t, RenderSettleNotice(morning))

	for i := range day {
		if i == 3 {
			continue // line 4 carries the timestamp, which is the one expected difference
		}
		if evening[i] != day[i] {
			t.Errorf("line %d differs between 23:30 and 09:30: %q vs %q", i+1, evening[i], day[i])
		}
	}
	if !strings.Contains(evening[3], "23:30") {
		t.Errorf("line 4 = %q, want the 23:30 delivery instant", evening[3])
	}
}
