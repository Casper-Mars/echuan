package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeSettleConfig writes body to a temp config file and returns its path.
func writeSettleConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// TestStageAutoSettleDefaultsToOn pins §3.2 of the issue #250 plan: neither the
// file nor the environment carrying the key resolves to "on", so an upgrade keeps
// the documented behaviour and only an explicit value turns the switch off.
func TestStageAutoSettleDefaultsToOn(t *testing.T) {
	clearEnv(t)

	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.StageAutoSettle {
		t.Error("StageAutoSettle = false, want true by default")
	}
	if cfg.WebBaseURL != "" {
		t.Errorf("WebBaseURL = %q, want empty by default", cfg.WebBaseURL)
	}
}

// TestStageAutoSettleFromYAML covers both explicit values of the top-level key.
func TestStageAutoSettleFromYAML(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"true", true},
		{"false", false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			clearEnv(t)
			path := writeSettleConfig(t, "stage_auto_settle: "+tc.raw+"\n")

			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.StageAutoSettle != tc.want {
				t.Errorf("StageAutoSettle = %v, want %v", cfg.StageAutoSettle, tc.want)
			}
		})
	}
}

// TestStageAutoSettleInvalidValue pins the §3.2 error wording: the message names
// the key and the raw value, and a file value is reported with "<path>:<line>".
func TestStageAutoSettleInvalidValue(t *testing.T) {
	clearEnv(t)
	path := writeSettleConfig(t, "listen: \"127.0.0.1:0\"\nstage_auto_settle: definitely\n")

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load: expected an error for stage_auto_settle: definitely, got nil")
	}
	msg := err.Error()
	if want := `stage_auto_settle: invalid boolean "definitely"`; !strings.Contains(msg, want) {
		t.Errorf("error = %q, want it to contain %q", msg, want)
	}
	if !strings.Contains(msg, path+":2: ") {
		t.Errorf("error = %q, want it to name %q", msg, path+":2: ")
	}
}

// TestStageAutoSettleEnvOverridesFile pins the documented precedence: the
// environment wins over the file, which is what makes
// "ECHUAN_STAGE_AUTO_SETTLE=false + restart" the rollback without editing YAML.
func TestStageAutoSettleEnvOverridesFile(t *testing.T) {
	clearEnv(t)
	path := writeSettleConfig(t, "stage_auto_settle: true\n")
	t.Setenv("ECHUAN_STAGE_AUTO_SETTLE", "false")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.StageAutoSettle {
		t.Error("StageAutoSettle = true, want the environment value (false) to win")
	}
}

// TestStageAutoSettleInvalidEnv keeps the invalid-boolean check on the
// environment path too: an override is validated exactly like the file.
func TestStageAutoSettleInvalidEnv(t *testing.T) {
	clearEnv(t)
	t.Setenv("ECHUAN_STAGE_AUTO_SETTLE", "nope")

	_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err == nil {
		t.Fatal("Load: expected an error for ECHUAN_STAGE_AUTO_SETTLE=nope, got nil")
	}
	if want := `stage_auto_settle: invalid boolean "nope"`; !strings.Contains(err.Error(), want) {
		t.Errorf("error = %q, want it to contain %q", err.Error(), want)
	}
}

// TestWebBaseURLTrimsTrailingSlash pins §3.5: the stored value never carries a
// trailing slash, so a consumer can concatenate a page path directly.
func TestWebBaseURLTrimsTrailingSlash(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{`"https://echuan.example.com/"`, "https://echuan.example.com"},
		{`"https://echuan.example.com//"`, "https://echuan.example.com"},
		{`"http://127.0.0.1:8721/"`, "http://127.0.0.1:8721"},
		{`"https://echuan.example.com"`, "https://echuan.example.com"},
		{`""`, ""},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			clearEnv(t)
			path := writeSettleConfig(t, "web_base_url: "+tc.raw+"\n")

			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.WebBaseURL != tc.want {
				t.Errorf("WebBaseURL = %q, want %q", cfg.WebBaseURL, tc.want)
			}
		})
	}
}

// TestWebBaseURLRejectsMissingScheme pins the startup refusal: a value without
// the http(s) prefix fails the load and the message names the key.
func TestWebBaseURLRejectsMissingScheme(t *testing.T) {
	for _, raw := range []string{"example.com", `"ftp://echuan.example.com"`, `"https://"`} {
		t.Run(raw, func(t *testing.T) {
			clearEnv(t)
			path := writeSettleConfig(t, "web_base_url: "+raw+"\n")

			_, err := Load(path)
			if err == nil {
				t.Fatalf("Load: expected an error for web_base_url: %s, got nil", raw)
			}
			if !strings.Contains(err.Error(), "web_base_url: must ") {
				t.Errorf("error = %q, want it to name web_base_url", err.Error())
			}
			if !strings.Contains(err.Error(), path+":1: ") {
				t.Errorf("error = %q, want it to name %q", err.Error(), path+":1: ")
			}
		})
	}
}

// TestWebBaseURLEnvOverridesFile checks the environment path for the same trim
// and the same prefix rule, without touching the file value.
func TestWebBaseURLEnvOverridesFile(t *testing.T) {
	clearEnv(t)
	path := writeSettleConfig(t, "web_base_url: \"https://from-file.example\"\n")

	t.Setenv("ECHUAN_WEB_BASE_URL", "http://127.0.0.1:8721/")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := "http://127.0.0.1:8721"; cfg.WebBaseURL != want {
		t.Errorf("WebBaseURL = %q, want %q", cfg.WebBaseURL, want)
	}

	t.Setenv("ECHUAN_WEB_BASE_URL", "echuan.example.com")
	if _, err := Load(path); err == nil {
		t.Fatal("Load: expected an error for ECHUAN_WEB_BASE_URL=echuan.example.com, got nil")
	} else if !strings.Contains(err.Error(), "web_base_url: must ") {
		t.Errorf("error = %q, want it to name web_base_url", err.Error())
	}
}

// TestSettleKeysAreTopLevelOnly pins the placement rule from §3.2: both keys are
// top-level, so writing them under im: leaves the switch at its default instead
// of silently configuring it.
func TestSettleKeysAreTopLevelOnly(t *testing.T) {
	clearEnv(t)
	path := writeSettleConfig(t, `im:
  enabled: false
  stage_auto_settle: false
  web_base_url: "https://echuan.example.com/"
`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.StageAutoSettle {
		t.Error("StageAutoSettle = false, want the default true: the key is top-level, not under im:")
	}
	if cfg.WebBaseURL != "" {
		t.Errorf("WebBaseURL = %q, want empty: the key is top-level, not under im:", cfg.WebBaseURL)
	}
}
