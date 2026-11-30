package store

import (
	"context"
	"testing"
)

// 0004_stage_layer.sql acceptance tests.
//
// The migration adds the stage table, hangs tasks off it and removes the
// per-kind card budget (ux_tasks_open_per_kind + tasks.kind_parallel). It is a
// *structural* migration: it writes no data, drops no table and has no down SQL
// (tech design flow-stage-refactor-195 §4.4/§4.5). The stage rows themselves are
// written when a project is created, so an empty database ends up with an empty
// stage table and zero tasks.

// TestMigrate0004EmptyDatabase is §4.6 M1 + M2 on a fresh database: the schema
// version, the new objects, the objects that must be gone, and the two runs.
func TestMigrate0004EmptyDatabase(t *testing.T) {
	st := openTestStore(t, 2)
	ctx := context.Background()

	version, err := st.MigrationVersion(ctx)
	if err != nil {
		t.Fatalf("MigrationVersion: %v", err)
	}
	if version != 4 {
		t.Fatalf("user_version = %d, want 4", version)
	}

	// ── the stage table and its two indexes ────────────────────────────────
	if tables := schemaObjects(t, st, "table"); !tables["project_stages"] {
		t.Fatal("project_stages table missing")
	}
	stageColumns := schemaColumns(t, st, "project_stages")
	for _, want := range []string{
		"id", "stage_id", "project_id", "flow_stage_id", "stage_key", "stage_label",
		"ordinal", "status", "kinds_json", "handoff_md", "issues_json", "settled_at",
		"settled_by", "notes_json", "decided_by", "done_at", "create_time", "update_time",
	} {
		if !stageColumns[want] {
			t.Errorf("project_stages.%s missing", want)
		}
	}

	indexes := schemaObjects(t, st, "index")
	for _, want := range []string{
		"ux_project_stages_open", "ix_project_stages_project", "ix_tasks_stage",
	} {
		if !indexes[want] {
			t.Errorf("index %s missing after 0004", want)
		}
	}

	// ── the per-kind budget is gone ────────────────────────────────────────
	if indexes["ux_tasks_open_per_kind"] {
		t.Error("ux_tasks_open_per_kind still exists, want it dropped by 0004")
	}
	if schemaColumns(t, st, "tasks")["kind_parallel"] {
		t.Error("tasks.kind_parallel still exists, want it dropped by 0004")
	}

	// ── a migrated but empty database writes no rows of its own ───────────
	if got := scalarInt(t, st.Read(), `SELECT COUNT(*) FROM tasks`); got != 0 {
		t.Errorf("tasks = %d, want 0 (the migration writes no data)", got)
	}
	if got := scalarInt(t, st.Read(), `SELECT COUNT(*) FROM project_stages`); got != 0 {
		t.Errorf("project_stages = %d, want 0", got)
	}

	// ── integrity ─────────────────────────────────────────────────────────
	if err := st.checkForeignKeys(ctx); err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}

	// ── M2: a second run applies nothing and changes nothing ──────────────
	before := schemaObjects(t, st, "index")
	applied, err := st.Migrate(ctx)
	if err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if applied != 0 {
		t.Errorf("applied = %d, want 0", applied)
	}
	after := schemaObjects(t, st, "index")
	if len(before) != len(after) {
		t.Errorf("index set changed across a second Migrate: %d → %d", len(before), len(after))
	}
	for name := range before {
		if !after[name] {
			t.Errorf("index %s disappeared after a second Migrate", name)
		}
	}
}

// TestMigrate0004TaskForeignKey pins the new reference: a card cannot point at a
// stage that does not exist, and it may stay NULL (§4.5: a pre-0004 card belongs
// to no stage).
func TestMigrate0004TaskForeignKey(t *testing.T) {
	st := openTestStore(t, 2)
	productPK, projectPK := seedProductAndProject(t, st)

	_, err := st.Write().ExecContext(context.Background(), `
		INSERT INTO tasks (task_id, project_id, kind, project_stage_id, title, create_time, update_time)
		VALUES ('t_orphan_stage', ?, 4, 999999, '无阶段行', ?, ?)`,
		projectPK, testTime, testTime)
	wantSQLError(t, err, "FOREIGN KEY")

	mustExec(t, st, `
		INSERT INTO tasks (task_id, project_id, kind, title, create_time, update_time)
		VALUES ('t_no_stage', ?, 4, '不属于任何阶段', ?, ?)`,
		projectPK, testTime, testTime)
	if got := scalarInt(t, st.Read(), `SELECT COUNT(*) FROM tasks WHERE project_stage_id IS NULL`); got != 1 {
		t.Errorf("tasks without a stage = %d, want 1", got)
	}
	_ = productPK
}

// TestMigrate0004StageUniqueness is §4.6 M3: the database itself keeps a project
// serial. Two open stages, one stage id twice, two stages at one ordinal and two
// stages on one configured stage all have to fail.
func TestMigrate0004StageUniqueness(t *testing.T) {
	st := openTestStore(t, 2)
	ctx := context.Background()
	_, projectPK := seedProductAndProject(t, st)

	seedStage := func(stageID string, flowStageID, ordinal, status int) error {
		_, err := st.Write().ExecContext(ctx, `
			INSERT INTO project_stages (stage_id, project_id, flow_stage_id, stage_key, stage_label,
			                            ordinal, status, kinds_json, create_time, update_time)
			VALUES (?, ?, ?, ?, '阶段', ?, ?, '[1]', ?, ?)`,
			stageID, projectPK, flowStageID, stageID, ordinal, status, testTime, testTime)
		return err
	}

	if err := seedStage("ps_open", 1, 1, 2); err != nil {
		t.Fatalf("seed open stage: %v", err)
	}

	// A second open stage of the same project: ux_project_stages_open.
	wantSQLError(t, seedStage("ps_open_2", 2, 2, 2), "UNIQUE")
	// The same business id twice, a duplicate ordinal and a duplicate configured
	// stage id.
	wantSQLError(t, seedStage("ps_open", 2, 2, 1), "UNIQUE")
	wantSQLError(t, seedStage("ps_ord", 2, 1, 1), "UNIQUE")
	wantSQLError(t, seedStage("ps_flow", 1, 2, 1), "UNIQUE")

	// The pending siblings do not compete with the open one.
	if err := seedStage("ps_next", 2, 2, 1); err != nil {
		t.Fatalf("seed pending stage: %v", err)
	}
	if got := scalarInt(t, st.Read(), `SELECT COUNT(*) FROM project_stages`); got != 2 {
		t.Errorf("stage rows = %d, want 2", got)
	}

	// Another project may have its own open stage.
	res := mustExec(t, st, `
		INSERT INTO products (product_id, name, git_url, create_time, update_time)
		VALUES ('APP2', '驿传二', 'https://example.com/repo2.git', ?, ?)`, testTime, testTime)
	otherProductPK, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("product id: %v", err)
	}
	otherProjectPK := insertV3Project(t, st, otherProductPK, "APP2-1", 1)
	if _, err := st.Write().ExecContext(ctx, `
		INSERT INTO project_stages (stage_id, project_id, flow_stage_id, stage_key, stage_label,
		                            ordinal, status, kinds_json, create_time, update_time)
		VALUES ('ps_other_open', ?, 1, 'intake', '立项', 1, 2, '[1]', ?, ?)`,
		otherProjectPK, testTime, testTime); err != nil {
		t.Fatalf("open stage of another project: %v", err)
	}

	if err := st.checkForeignKeys(ctx); err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
}
