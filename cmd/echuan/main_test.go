package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/platform"
)

// TestLogStartupIgnoresLogLevel asserts the startup banner is still written,
// as one valid JSON line, when log_level is warn or error.
func TestLogStartupIgnoresLogLevel(t *testing.T) {
	for _, level := range []string{"warn", "error"} {
		t.Run(level, func(t *testing.T) {
			cfg := platform.Config{
				Listen:   "127.0.0.1:8720",
				DataDir:  "/var/lib/echuan",
				LogLevel: level,
			}

			var buf bytes.Buffer
			logStartup(platform.NewBannerLogger(&buf), cfg, "127.0.0.1:18720")

			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(lines) != 1 || lines[0] == "" {
				t.Fatalf("banner lines = %d, want exactly 1 line; output = %q", len(lines), buf.String())
			}

			var entry map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
				t.Fatalf("banner is not valid JSON: %v; output = %q", err, lines[0])
			}
			if entry["level"] != "INFO" {
				t.Errorf("level = %v, want INFO", entry["level"])
			}
			if entry["msg"] != "echuan starting" {
				t.Errorf("msg = %v, want echuan starting", entry["msg"])
			}
			if entry["listen"] != "127.0.0.1:18720" {
				t.Errorf("listen = %v, want 127.0.0.1:18720", entry["listen"])
			}
			if entry["data_dir"] != "/var/lib/echuan" {
				t.Errorf("data_dir = %v, want /var/lib/echuan", entry["data_dir"])
			}
			if entry["version"] == nil || entry["commit"] == nil {
				t.Errorf("version/commit missing: %v", entry)
			}
			if entry["ts"] == nil {
				t.Error("ts missing from banner")
			}
		})
	}
}

// TestLogFlowPrintsBothSegments pins the startup line of config scheme 3: the
// fingerprint and its scheme, the business kind names and one line per stage with
// its whitelist — and no warning for the shipped default flow.
func TestLogFlowPrintsBothSegments(t *testing.T) {
	var buf bytes.Buffer
	logFlow(platform.NewBannerLogger(&buf), platform.DefaultFlowProfile())

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log lines = %d, want the chain line plus the one R16 collision warning; output = %q", len(lines), buf.String())
	}

	var chain map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &chain); err != nil {
		t.Fatalf("chain line is not valid JSON: %v; output = %q", err, lines[0])
	}
	if chain["msg"] != "flow chain loaded" {
		t.Fatalf("msg = %v, want flow chain loaded", chain["msg"])
	}
	if chain["fingerprint_scheme"] != float64(platform.FingerprintScheme) {
		t.Errorf("fingerprint_scheme = %v, want %d", chain["fingerprint_scheme"], platform.FingerprintScheme)
	}
	if chain["fingerprint"] == nil || chain["fingerprint"] == "" {
		t.Error("fingerprint missing from the startup line")
	}

	kinds, ok := chain["kinds"].([]any)
	if !ok || len(kinds) != 4 {
		t.Fatalf("kinds = %v, want the four built-in business kinds", chain["kinds"])
	}
	for _, absent := range []string{"orchestrate", "settle"} {
		if strings.Contains(strings.Join(anyStrings(kinds), ","), absent) {
			t.Errorf("startup line lists the platform kind %q as a business kind", absent)
		}
	}

	stages, ok := chain["stages"].([]any)
	if !ok || len(stages) != 3 {
		t.Fatalf("stages = %v, want one line per built-in stage", chain["stages"])
	}
	for i, want := range []string{"intake", "solution", "delivery"} {
		if !strings.Contains(stages[i].(string), want) {
			t.Errorf("stage line %d = %q, want it to name %q", i, stages[i], want)
		}
	}

	// R16 is a warning, never a refusal: the documented sample has a stage 方案
	// and a task type 方案, so the shipped default flow starts and names the
	// collision. Anything stricter would refuse the design's own sample.
	var warning map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &warning); err != nil {
		t.Fatalf("collision line is not valid JSON: %v; output = %q", err, lines[1])
	}
	if warning["level"] != "WARN" || warning["msg"] != "flow stage and kind share a name" {
		t.Errorf("second line = %v, want the R16 collision warning", warning)
	}
	if warning["kind"] != "design" || warning["stage"] != "solution" {
		t.Errorf("collision = kind %v / stage %v, want design / solution", warning["kind"], warning["stage"])
	}
}

// TestLogFlowWarnsOnStageKindCollision covers R16 on the log side: a stage and a
// kind sharing a name is a warning line, and the flow line still prints (the
// process keeps serving).
func TestLogFlowWarnsOnStageKindCollision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	body := `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
  stages:
    - { id: 1, name: design, label: 设计, kinds: [requirement] }
    - { id: 2, name: solution, label: 方案, kinds: [design], closing: true }
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := platform.Load(path)
	if err != nil {
		t.Fatalf("platform.Load: %v", err)
	}

	var buf bytes.Buffer
	logFlow(platform.NewBannerLogger(&buf), cfg.Flow)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) < 2 {
		t.Fatalf("log lines = %d, want the chain line plus collision warnings; output = %q", len(lines), buf.String())
	}

	var chain map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &chain); err != nil {
		t.Fatalf("chain line is not valid JSON: %v", err)
	}
	if chain["msg"] != "flow chain loaded" {
		t.Fatalf("msg = %v, want flow chain loaded", chain["msg"])
	}

	var warning map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &warning); err != nil {
		t.Fatalf("warning line is not valid JSON: %v; output = %q", err, lines[1])
	}
	if warning["level"] != "WARN" {
		t.Errorf("level = %v, want WARN", warning["level"])
	}
	if warning["msg"] != "flow stage and kind share a name" {
		t.Errorf("msg = %v, want flow stage and kind share a name", warning["msg"])
	}
}

// anyStrings flattens a decoded JSON array of strings.
func anyStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if s, ok := value.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// TestLogSettleSwitchLine pins the startup line of the settlement switch (§10 of
// the issue #250 plan): one info line that names stage_auto_settle and says
// whether web_base_url is configured, and never prints the address itself.
func TestLogSettleSwitchLine(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cfg        platform.Config
		wantSwitch bool
		wantURL    bool
	}{
		{
			name:       "default on, base url unset",
			cfg:        platform.Config{StageAutoSettle: true},
			wantSwitch: true,
			wantURL:    false,
		},
		{
			name:       "switch off, base url configured",
			cfg:        platform.Config{StageAutoSettle: false, WebBaseURL: "https://echuan.example.com"},
			wantSwitch: false,
			wantURL:    true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logSettleSwitch(platform.NewBannerLogger(&buf), tc.cfg)

			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(lines) != 1 || lines[0] == "" {
				t.Fatalf("switch lines = %d, want exactly 1; output = %q", len(lines), buf.String())
			}

			var entry map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
				t.Fatalf("switch line is not valid JSON: %v; output = %q", err, lines[0])
			}
			if entry["level"] != "INFO" {
				t.Errorf("level = %v, want INFO", entry["level"])
			}
			if entry["stage_auto_settle"] != tc.wantSwitch {
				t.Errorf("stage_auto_settle = %v, want %v", entry["stage_auto_settle"], tc.wantSwitch)
			}
			if entry["web_base_url_configured"] != tc.wantURL {
				t.Errorf("web_base_url_configured = %v, want %v", entry["web_base_url_configured"], tc.wantURL)
			}
			// The switch line only reports "configured", never the address.
			if tc.cfg.WebBaseURL != "" && strings.Contains(lines[0], tc.cfg.WebBaseURL) {
				t.Errorf("switch line leaks the base address: %q", lines[0])
			}
		})
	}
}

// TestBusinessLoggerStillHonoursLogLevel guards against fixing the banner by
// forcing the global level to info.
func TestBusinessLoggerStillHonoursLogLevel(t *testing.T) {
	var buf bytes.Buffer
	platform.NewLogger("error", &buf).Info("business event", "listen", "127.0.0.1:18720")

	if buf.Len() != 0 {
		t.Errorf("business logger emitted info at log_level=error: %q", buf.String())
	}
}
