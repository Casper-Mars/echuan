package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// clearEnv drops every ECHUAN_* variable so the test observes defaults only.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, envKey := range envKeys {
		t.Setenv(envKey, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)

	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Listen != "127.0.0.1:8720" {
		t.Errorf("Listen = %q", cfg.Listen)
	}
	if cfg.LeaseTTL != 90*time.Second {
		t.Errorf("LeaseTTL = %s", cfg.LeaseTTL)
	}
	// The default attempt budget is 300 since the platform committed that value
	// (configs/*.yaml and platform.DefaultConfig agree). The expectation used to
	// read 3, i.e. it was already red on the baseline commit.
	if cfg.MaxAttempts != 300 {
		t.Errorf("MaxAttempts = %d, want 300", cfg.MaxAttempts)
	}
	if cfg.PollTimeout != 25*time.Second {
		t.Errorf("PollTimeout = %s", cfg.PollTimeout)
	}
	if cfg.ReviewStaleHours != 72 {
		t.Errorf("ReviewStaleHours = %d", cfg.ReviewStaleHours)
	}
	if cfg.MaterialMaxBytes != 20971520 {
		t.Errorf("MaterialMaxBytes = %d", cfg.MaterialMaxBytes)
	}
	if cfg.WorkerTTL != 45*time.Second {
		t.Errorf("WorkerTTL = %s", cfg.WorkerTTL)
	}
	if cfg.HeartbeatInterval != 15*time.Second {
		t.Errorf("HeartbeatInterval = %s", cfg.HeartbeatInterval)
	}
	if cfg.WorkerMetadataMaxBytes != 8192 {
		t.Errorf("WorkerMetadataMaxBytes = %d", cfg.WorkerMetadataMaxBytes)
	}
	if cfg.WorkerRetention != time.Hour {
		t.Errorf("WorkerRetention = %s", cfg.WorkerRetention)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.ReadPoolSize != 4 {
		t.Errorf("ReadPoolSize = %d, want 4", cfg.ReadPoolSize)
	}
	// A config file without a flow section gets the built-in flow, not an empty
	// one: the service always has a usable kind table and stage sequence.
	if cfg.Flow.Source != BuiltinFlowSource {
		t.Errorf("Flow.Source = %q, want %q", cfg.Flow.Source, BuiltinFlowSource)
	}
	if len(cfg.Flow.Kinds) != 4 {
		t.Errorf("len(Flow.Kinds) = %d, want the four built-in kinds", len(cfg.Flow.Kinds))
	}
	if len(cfg.Flow.Stages) != 3 {
		t.Errorf("len(Flow.Stages) = %d, want the three built-in stages", len(cfg.Flow.Stages))
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	if want := filepath.Join(home, ".echuan"); cfg.DataDir != want {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, want)
	}
}

// TestLoadIgnoresRemovedWorkspaceKey pins the migration behaviour after the
// per-task workspace root was dropped from the platform: a leftover config key
// or environment variable is simply an unknown key, so loading must neither
// fail nor change anything.
func TestLoadIgnoresRemovedWorkspaceKey(t *testing.T) {
	clearEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "echuan.yaml")
	legacyKey := "workspace" + "_dir"
	legacyEnv := "ECHUAN_WORKSPACE" + "_DIR"
	t.Setenv(legacyEnv, filepath.Join(dir, "env-ws"))

	content := strings.Join([]string{
		"data_dir: \"" + filepath.Join(dir, "data") + "\"",
		legacyKey + ": \"" + filepath.Join(dir, "ws") + "\"",
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load with removed key: %v", err)
	}
	if cfg.DataDir != filepath.Join(dir, "data") {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, filepath.Join(dir, "data"))
	}
}

func TestLoadFromYAML(t *testing.T) {
	clearEnv(t)

	dir := t.TempDir()
	path := filepath.Join(dir, "echuan.yaml")
	content := strings.Join([]string{
		"# echuan configuration",
		"listen: \"0.0.0.0:9000\"",
		"data_dir: \"" + filepath.Join(dir, "data") + "\"",
		"",
		"lease_ttl: \"45s\"",
		"max_attempts: 7",
		"poll_timeout: \"5s\"",
		"review_stale_hours: 12",
		"material_max_bytes: 1024",
		"worker_ttl: \"50s\"",
		"heartbeat_interval: \"20s\"",
		"worker_metadata_max_bytes: 4096",
		"worker_retention: \"24h\"",
		"read_pool_size: 6",
		"log_level: \"debug\"",
	}, "\n")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Listen != "0.0.0.0:9000" {
		t.Errorf("Listen = %q", cfg.Listen)
	}
	if cfg.DataDir != filepath.Join(dir, "data") {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.LeaseTTL != 45*time.Second {
		t.Errorf("LeaseTTL = %s", cfg.LeaseTTL)
	}
	if cfg.MaxAttempts != 7 {
		t.Errorf("MaxAttempts = %d", cfg.MaxAttempts)
	}
	if cfg.PollTimeout != 5*time.Second {
		t.Errorf("PollTimeout = %s", cfg.PollTimeout)
	}
	if cfg.ReviewStaleHours != 12 {
		t.Errorf("ReviewStaleHours = %d", cfg.ReviewStaleHours)
	}
	if cfg.MaterialMaxBytes != 1024 {
		t.Errorf("MaterialMaxBytes = %d", cfg.MaterialMaxBytes)
	}
	if cfg.WorkerTTL != 50*time.Second {
		t.Errorf("WorkerTTL = %s", cfg.WorkerTTL)
	}
	if cfg.HeartbeatInterval != 20*time.Second {
		t.Errorf("HeartbeatInterval = %s", cfg.HeartbeatInterval)
	}
	if cfg.WorkerMetadataMaxBytes != 4096 {
		t.Errorf("WorkerMetadataMaxBytes = %d", cfg.WorkerMetadataMaxBytes)
	}
	if cfg.WorkerRetention != 24*time.Hour {
		t.Errorf("WorkerRetention = %s", cfg.WorkerRetention)
	}
	if cfg.ReadPoolSize != 6 {
		t.Errorf("ReadPoolSize = %d, want 6", cfg.ReadPoolSize)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
}

// TestLoadUnknownTopLevelKeysIgnored keeps the historical forward-compatibility
// rule: only the flow subtree is strict (R14).
func TestLoadUnknownTopLevelKeysIgnored(t *testing.T) {
	clearEnv(t)

	path := filepath.Join(t.TempDir(), "echuan.yaml")
	content := "future_key: \"whatever\"\nlisten: \"127.0.0.1:9999\"\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != "127.0.0.1:9999" {
		t.Errorf("Listen = %q", cfg.Listen)
	}
}

func TestEnvOverridesFile(t *testing.T) {
	clearEnv(t)

	path := filepath.Join(t.TempDir(), "echuan.yaml")
	if err := os.WriteFile(path, []byte("listen: \"127.0.0.1:9001\"\nmax_attempts: 2\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	t.Setenv("ECHUAN_LISTEN", "127.0.0.1:9100")
	t.Setenv("ECHUAN_LEASE_TTL", "10s")
	t.Setenv("ECHUAN_LOG_LEVEL", "warn")
	t.Setenv("ECHUAN_READ_POOL_SIZE", "8")
	t.Setenv("ECHUAN_WORKER_TTL", "30s")
	t.Setenv("ECHUAN_HEARTBEAT_INTERVAL", "10s")
	t.Setenv("ECHUAN_WORKER_METADATA_MAX_BYTES", "2048")
	t.Setenv("ECHUAN_WORKER_RETENTION", "72h")

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != "127.0.0.1:9100" {
		t.Errorf("Listen = %q, want env value", cfg.Listen)
	}
	if cfg.LeaseTTL != 10*time.Second {
		t.Errorf("LeaseTTL = %s, want env value", cfg.LeaseTTL)
	}
	if cfg.LogLevel != "warn" {
		t.Errorf("LogLevel = %q, want env value", cfg.LogLevel)
	}
	// Untouched values still come from the file.
	if cfg.MaxAttempts != 2 {
		t.Errorf("MaxAttempts = %d, want file value", cfg.MaxAttempts)
	}
	if cfg.ReadPoolSize != 8 {
		t.Errorf("ReadPoolSize = %d, want env value", cfg.ReadPoolSize)
	}
	if cfg.WorkerTTL != 30*time.Second {
		t.Errorf("WorkerTTL = %s, want env value", cfg.WorkerTTL)
	}
	if cfg.HeartbeatInterval != 10*time.Second {
		t.Errorf("HeartbeatInterval = %s, want env value", cfg.HeartbeatInterval)
	}
	if cfg.WorkerMetadataMaxBytes != 2048 {
		t.Errorf("WorkerMetadataMaxBytes = %d, want env value", cfg.WorkerMetadataMaxBytes)
	}
	if cfg.WorkerRetention != 72*time.Hour {
		t.Errorf("WorkerRetention = %s, want env value", cfg.WorkerRetention)
	}
}

// TestEnvOverridesWorkerDefaults checks the worker keys resolve from the
// environment without any config file present.
func TestEnvOverridesWorkerDefaults(t *testing.T) {
	clearEnv(t)

	t.Setenv("ECHUAN_WORKER_TTL", "90s")
	t.Setenv("ECHUAN_HEARTBEAT_INTERVAL", "30s")
	t.Setenv("ECHUAN_WORKER_METADATA_MAX_BYTES", "16384")
	t.Setenv("ECHUAN_WORKER_RETENTION", "336h")

	cfg, err := Load(filepath.Join(t.TempDir(), "missing.yaml"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkerTTL != 90*time.Second {
		t.Errorf("WorkerTTL = %s", cfg.WorkerTTL)
	}
	if cfg.HeartbeatInterval != 30*time.Second {
		t.Errorf("HeartbeatInterval = %s", cfg.HeartbeatInterval)
	}
	if cfg.WorkerMetadataMaxBytes != 16384 {
		t.Errorf("WorkerMetadataMaxBytes = %d", cfg.WorkerMetadataMaxBytes)
	}
	if cfg.WorkerRetention != 336*time.Hour {
		t.Errorf("WorkerRetention = %s", cfg.WorkerRetention)
	}
}

func TestLoadInvalidValues(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		envKey  string
		envVal  string
		wantSub string
	}{
		{
			name:    "invalid duration",
			yaml:    "lease_ttl: forever\n",
			wantSub: "lease_ttl: invalid duration",
		},
		{
			name:    "invalid integer",
			yaml:    "max_attempts: many\n",
			wantSub: "max_attempts: invalid integer",
		},
		{
			name:    "invalid log level",
			yaml:    "log_level: verbose\n",
			wantSub: "log_level: must be one of",
		},
		{
			name:    "negative attempts",
			yaml:    "max_attempts: -1\n",
			wantSub: "max_attempts: must be positive",
		},
		{
			name:    "non-positive read pool size",
			yaml:    "read_pool_size: 0\n",
			wantSub: "read_pool_size: must be positive",
		},
		{
			name:    "invalid env duration",
			envKey:  "ECHUAN_POLL_TIMEOUT",
			envVal:  "soon",
			wantSub: "poll_timeout: invalid duration",
		},
		{
			name:    "invalid worker ttl",
			yaml:    "worker_ttl: forever\n",
			wantSub: "worker_ttl: invalid duration",
		},
		{
			name:    "invalid heartbeat interval",
			yaml:    "heartbeat_interval: 15\n",
			wantSub: "heartbeat_interval: invalid duration",
		},
		{
			name:    "invalid worker retention",
			envKey:  "ECHUAN_WORKER_RETENTION",
			envVal:  "week",
			wantSub: "worker_retention: invalid duration",
		},
		{
			name:    "invalid worker metadata bytes",
			yaml:    "worker_metadata_max_bytes: 8k\n",
			wantSub: "worker_metadata_max_bytes: invalid integer",
		},
		{
			name:    "zero worker ttl",
			yaml:    "worker_ttl: 0s\n",
			wantSub: "worker_ttl: must be positive",
		},
		{
			name:    "negative heartbeat interval",
			yaml:    "heartbeat_interval: -1s\n",
			wantSub: "heartbeat_interval: must be positive",
		},
		{
			name:    "zero worker metadata bytes",
			envKey:  "ECHUAN_WORKER_METADATA_MAX_BYTES",
			envVal:  "0",
			wantSub: "worker_metadata_max_bytes: must be positive",
		},
		{
			name:    "zero worker retention",
			yaml:    "worker_retention: 0h\n",
			wantSub: "worker_retention: must be greater than worker_ttl",
		},
		{
			name:    "worker retention not greater than ttl",
			yaml:    "worker_ttl: 45s\nworker_retention: 10s\n",
			wantSub: "must be greater than worker_ttl (45s), got 10s",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)

			path := filepath.Join(t.TempDir(), "echuan.yaml")
			if tc.yaml != "" {
				if err := os.WriteFile(path, []byte(tc.yaml), 0o600); err != nil {
					t.Fatalf("write config: %v", err)
				}
			}
			if tc.envKey != "" {
				t.Setenv(tc.envKey, tc.envVal)
			}

			_, err := Load(path)
			if err == nil {
				t.Fatal("Load: expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), tc.wantSub)
			}
			// A file problem always names the file it came from (AC9).
			if tc.envKey == "" && !strings.Contains(err.Error(), path+":") {
				t.Errorf("error = %q, want it to name %q", err.Error(), path)
			}
		})
	}
}

func TestLoadMalformedYAML(t *testing.T) {
	clearEnv(t)

	path := filepath.Join(t.TempDir(), "echuan.yaml")
	if err := os.WriteFile(path, []byte("listen: [unterminated\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load: expected parse error, got nil")
	}
	if !strings.Contains(err.Error(), path+":") {
		t.Errorf("error = %q, want it to name %q", err.Error(), path)
	}
}

// TestLoadRejectsNonYAMLConfig pins D1″: the configuration format is YAML only,
// so a leftover .toml path fails loudly and points at the YAML sample instead of
// being parsed as something else.
func TestLoadRejectsNonYAMLConfig(t *testing.T) {
	clearEnv(t)

	path := filepath.Join(t.TempDir(), "echuan.toml")
	if err := os.WriteFile(path, []byte("listen = \"127.0.0.1:9000\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load: expected an unsupported-format error, got nil")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, path+":1: ") {
		t.Errorf("error = %q, want it to start with %q", msg, path+":1: ")
	}
	if !strings.Contains(msg, "only reads YAML") || !strings.Contains(msg, "configs/echuan.yaml") {
		t.Errorf("error = %q, want it to explain the YAML-only rule", msg)
	}
}
