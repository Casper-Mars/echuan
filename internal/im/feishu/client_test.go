package feishu

import (
	"encoding/json"
	"testing"
)

// The wire shape of a text message (§7.3): the SDK sends the text as a JSON body, so
// the escaping is the one thing that can silently break a notice — a project name
// with a quote or a multi-line handoff must not corrupt the payload.
func TestTextContentEncodesTheBody(t *testing.T) {
	for _, body := range []string{
		"驿传｜阶段结算完成\n项目：测试项目",
		`含 "引号" 与 \\ 反斜杠`,
		"tab\there\nnewline",
		"",
	} {
		encoded, err := textContent(body)
		if err != nil {
			t.Fatalf("textContent(%q): %v", body, err)
		}
		var decoded struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(encoded), &decoded); err != nil {
			t.Fatalf("encoded content %q is not JSON: %v", encoded, err)
		}
		if decoded.Text != body {
			t.Errorf("round trip = %q, want %q", decoded.Text, body)
		}
		// The message type is what makes this a plain text message rather than a card:
		// the payload carries exactly one key.
		fields := map[string]any{}
		if err := json.Unmarshal([]byte(encoded), &fields); err != nil {
			t.Fatalf("decode fields: %v", err)
		}
		if len(fields) != 1 {
			t.Errorf("content fields = %v, want exactly text", fields)
		}
	}
}
