package v3

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storedb "github.com/Casper-Mars/echuan/internal/store"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

var testClock = time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)

// newTestService opens a migrated store and a service on a controllable clock.
func newTestService(t *testing.T, now *time.Time) (*Service, *storedb.Store) {
	t.Helper()

	st, err := storedb.Open(storedb.Config{
		Path:         filepath.Join(t.TempDir(), "state.db"),
		ReadPoolSize: 4,
	})
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	if _, err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.OpenReadPool(context.Background()); err != nil {
		t.Fatalf("open read pool: %v", err)
	}

	svc := New(st).WithClock(func() time.Time { return *now }).WithLeaseTTL(2 * time.Second)
	return svc, st
}

// seedProductOnly inserts a product and returns its business id.
func seedProductOnly(t *testing.T, st *storedb.Store, code string) string {
	t.Helper()
	ctx := context.Background()
	if err := st.Tx(ctx, func(tx *sql.Tx) error {
		_, err := storedb.CreateProduct(ctx, tx, storedb.NewProduct{
			ProductID:  code,
			Name:       code,
			GitURL:     "https://example.com/" + code + ".git",
			CreateTime: formatTime(testClock),
			UpdateTime: formatTime(testClock),
		})
		return err
	}); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	return code
}

// seedProject inserts a product and an open project (with its open stage) and
// returns the project id.
//
// The stage row matters since §7.2: a business card belongs to the project's open
// stage, so a seed without one cannot create a card. The seed stage is a single
// permissive one — tests in this package are about claim/report/decide, not about
// which stage a kind belongs to (that is gate_test.go and the builder tests).
func seedProject(t *testing.T, st *storedb.Store, code string) string {
	t.Helper()
	seedProductOnly(t, st, code)
	ctx := context.Background()
	project, err := storev3.CreateProject(ctx, st, storev3.CreateProjectInput{
		ProductID: code,
		Name:      code,
		Now:       formatTime(testClock),
		Stages:    testStages(code),
	})
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}
	return project.ProjectID
}

// testStages is the stage sequence a store-level seed materialises: one stage that
// accepts every built-in business kind, with ids derived from the project code so
// two projects never share a stage id (ux stage_id).
func testStages(code string) []storev3.NewStage {
	return []storev3.NewStage{{
		StageID:     "ps_" + code + "_intake",
		FlowStageID: 1,
		Key:         "intake",
		Label:       "立项",
		Ordinal:     1,
		KindIDs:     []int{int(enum.Requirement), int(enum.Design), int(enum.Breakdown), int(enum.Dev)},
	}}
}

func createMaterial(t *testing.T, svc *Service, materialID string) string {
	t.Helper()
	got, err := svc.CreateMaterial(context.Background(), CreateMaterialRequest{
		MaterialID: materialID,
		Kind:       enum.MaterialRequirement,
		Version:    1,
		Title:      materialID,
		Sha256:     "sha-" + materialID,
		Size:       1,
		Path:       "/tmp/" + materialID,
		UploadedBy: "tester",
	})
	if err != nil {
		t.Fatalf("CreateMaterial: %v", err)
	}
	return got
}

// seedWorker registers an idle worker so Claim accepts it: Claim checks the
// registry first and answers 409 otherwise (issue #165 §2).
//
// With no kinds it declares every kind, business and platform: the fixtures in this
// package are about occupancy, reporting and deciding, and a claim only dispatches a
// declared kind (§10.1). Callers that care pass an explicit list.
func seedWorker(t *testing.T, st *storedb.Store, workerID string, kinds ...enum.TaskKind) {
	t.Helper()
	if len(kinds) == 0 {
		kinds = append(enum.TaskKinds(), enum.PlatformTaskKinds()...)
	}
	ctx := context.Background()
	if err := storev3.UpsertWorker(ctx, st, workerID, "{}", "", formatTime(testClock)); err != nil {
		t.Fatalf("UpsertWorker %s: %v", workerID, err)
	}
	if err := storev3.SetWorkerKinds(ctx, st, workerID, kinds); err != nil {
		t.Fatalf("SetWorkerKinds %s: %v", workerID, err)
	}
}

// createReadyTask is the common one-task seed.
func createReadyTask(t *testing.T, svc *Service, projectID, taskID string, kind enum.TaskKind) storev3.Task {
	t.Helper()
	task, err := svc.CreateTask(context.Background(), CreateTaskRequest{
		ProjectID: projectID,
		TaskID:    taskID,
		Kind:      kind,
		Title:     taskID,
	})
	if err != nil {
		t.Fatalf("CreateTask %s: %v", taskID, err)
	}
	return task
}

// testFlow returns a one-stage flow that accepts every built-in business kind.
// Tests that create cards through the service use it: a business card belongs to
// the open stage and must be inside its whitelist (§7.2), while these tests are
// about closing, reopening and reporting, not about stage policy.
func testFlow(t *testing.T) platform.FlowConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	body := `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [requirement, design, breakdown, dev], closing: true }
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write test flow: %v", err)
	}
	cfg, err := platform.Load(path)
	if err != nil {
		t.Fatalf("platform.Load: %v", err)
	}
	return cfg.Flow
}
