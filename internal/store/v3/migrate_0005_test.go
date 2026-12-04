package v3

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storedb "github.com/Casper-Mars/echuan/internal/store"
)

// 0005_worker_name.sql acceptance tests.
//
// The migration gives every worker a name of its own: one TEXT NOT NULL
// DEFAULT '' column beside metadata_json, empty string meaning "unnamed"
// (ADR-0005 §1.1/§1.4). It is *structural* only — existing rows take the
// default, nothing is backfilled (not even from the historical metadata "name"
// key), no table is rebuilt, no index is added and no data is written.

// openStoreAtV4 opens a database migrated to the previous release (0004): the
// schema a running platform still has when this migration ships.
func openStoreAtV4(t *testing.T) *storedb.Store {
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
	if _, err := st.MigrateFS(context.Background(), migrationsThrough(t, 4)); err != nil {
		t.Fatalf("migrate to v4: %v", err)
	}
	if err := st.OpenReadPool(context.Background()); err != nil {
		t.Fatalf("open read pool: %v", err)
	}
	return st
}

// tableSQL returns the stored CREATE statement of one table.
func tableSQL(t *testing.T, st *storedb.Store, table string) string {
	t.Helper()

	var ddl string
	if err := st.Read().QueryRowContext(context.Background(),
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&ddl); err != nil {
		t.Fatalf("read DDL of %s: %v", table, err)
	}
	return ddl
}

// userTableNames lists every non-internal table of the database.
func userTableNames(t *testing.T, st *storedb.Store) map[string]bool {
	t.Helper()

	rows, err := st.Read().QueryContext(context.Background(),
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("query tables: %v", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate tables: %v", err)
	}
	return out
}

// workerIndexNames lists the indexes SQLite has on the workers table.
func workerIndexNames(t *testing.T, st *storedb.Store) map[string]bool {
	t.Helper()

	rows, err := st.Read().QueryContext(context.Background(),
		`SELECT name FROM sqlite_master
		  WHERE type = 'index' AND tbl_name = 'workers' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("query worker indexes: %v", err)
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan index name: %v", err)
		}
		out[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate worker indexes: %v", err)
	}
	return out
}

// TestMigrate0005ExistingRowsGetEmptyName is the "migrate a database that
// already has nodes" case: the run succeeds, every existing row reads back the
// empty string (never NULL), the stored metadata and timestamps are untouched
// and the migration writes no rows of its own.
func TestMigrate0005ExistingRowsGetEmptyName(t *testing.T) {
	st := openStoreAtV4(t)
	ctx := context.Background()

	// The previous release's INSERT never names the column, so these rows are
	// exactly what an upgraded database finds on disk. One of them already
	// carries a name inside metadata: that historical key is not the name
	// contract and must not be backfilled (ADR-0005 §1.4).
	legacyInsert := `INSERT INTO workers (worker_id, metadata_json, state, first_seen, last_seen, create_time, update_time)
		VALUES (?, ?, ?, ?, ?, ?, ?)`
	seeded := []struct{ workerID, metadata, lastSeen string }{
		{"w_meta_name", `{"host":"build-01","name":"core"}`, "2026-11-17T20:00:00.000Z"},
		{"w_bare", "{}", testNow},
	}
	for _, row := range seeded {
		if _, err := st.Write().ExecContext(ctx, legacyInsert,
			row.workerID, row.metadata, enum.WorkerIdle, row.lastSeen, row.lastSeen, row.lastSeen, row.lastSeen); err != nil {
			t.Fatalf("seed %s: %v", row.workerID, err)
		}
	}

	beforeDDL := tableSQL(t, st, "workers")
	beforeTables := userTableNames(t, st)

	applied, err := st.Migrate(ctx)
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if applied != 1 {
		t.Fatalf("applied = %d, want 1 (only 0005 is pending)", applied)
	}

	version, err := st.MigrationVersion(ctx)
	if err != nil {
		t.Fatalf("MigrationVersion: %v", err)
	}
	if version != 5 {
		t.Fatalf("user_version = %d, want 5", version)
	}

	// ── the new column, and only the new column ───────────────────────────
	var nullNames int
	if err := st.Read().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM workers WHERE worker_name IS NULL`).Scan(&nullNames); err != nil {
		t.Fatalf("count null names: %v", err)
	}
	if nullNames != 0 {
		t.Errorf("worker_name IS NULL rows = %d, want 0 (the column defaults to '')", nullNames)
	}

	for _, row := range seeded {
		worker, err := GetWorker(ctx, st.Read(), row.workerID)
		if err != nil {
			t.Fatalf("GetWorker %s: %v", row.workerID, err)
		}
		if worker.WorkerName != "" {
			t.Errorf("%s worker_name = %q, want \"\" (no backfill)", row.workerID, worker.WorkerName)
		}
		// Nothing else about the row moved: no rewrite of metadata or clock.
		if worker.MetadataJSON != row.metadata {
			t.Errorf("%s metadata_json = %q, want %q untouched", row.workerID, worker.MetadataJSON, row.metadata)
		}
		if worker.LastSeen != row.lastSeen || worker.FirstSeen != row.lastSeen {
			t.Errorf("%s seen times = %q/%q, want %q untouched",
				row.workerID, worker.FirstSeen, worker.LastSeen, row.lastSeen)
		}
	}

	var total int
	if err := st.Read().QueryRowContext(ctx, `SELECT COUNT(*) FROM workers`).Scan(&total); err != nil {
		t.Fatalf("count workers: %v", err)
	}
	if total != len(seeded) {
		t.Errorf("workers = %d, want %d (the migration writes no data)", total, len(seeded))
	}

	// ── the table was extended, not rebuilt ───────────────────────────────
	// ALTER TABLE ADD COLUMN appends the new definition to the stored CREATE
	// statement; a rebuild (create → copy → drop → rename, as 0003 needed) would
	// have replaced it wholesale, which for one nullable-free text column would
	// be the bigger risk.
	afterDDL := tableSQL(t, st, "workers")
	core := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(beforeDDL), ")"))
	if !strings.Contains(core, "CREATE TABLE workers") {
		t.Fatalf("unexpected workers DDL prefix %q", core)
	}
	if !strings.HasPrefix(strings.TrimSpace(afterDDL), core) {
		t.Errorf("workers DDL was replaced, not extended:\nbefore %s\nafter  %s", beforeDDL, afterDDL)
	}
	appended := strings.TrimPrefix(strings.TrimSpace(afterDDL), core)
	if !strings.Contains(appended, "worker_name") {
		t.Errorf("workers DDL tail %q does not carry the new column", appended)
	}
	if strings.Contains(appended, "CREATE TABLE") || strings.Contains(appended, "metadata_json") {
		t.Errorf("0005 appended more than the new column: %q", appended)
	}

	afterTables := userTableNames(t, st)
	for name := range afterTables {
		if !beforeTables[name] {
			t.Errorf("table %s appeared during 0005; the migration only adds a column", name)
		}
	}
	for name := range beforeTables {
		if !afterTables[name] {
			t.Errorf("table %s disappeared during 0005", name)
		}
	}

	// ── no index: nothing filters or sorts by name ────────────────────────
	wantIndexes := map[string]bool{"ix_workers_last_seen": true, "ux_workers_current_task": true}
	gotIndexes := workerIndexNames(t, st)
	for name := range gotIndexes {
		if !wantIndexes[name] {
			t.Errorf("index %s appeared on workers; 0005 must not add one", name)
		}
	}
	for name := range wantIndexes {
		if !gotIndexes[name] {
			t.Errorf("index %s disappeared", name)
		}
	}

	// ── a second run applies nothing ──────────────────────────────────────
	applied, err = st.Migrate(ctx)
	if err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if applied != 0 {
		t.Errorf("applied = %d, want 0", applied)
	}
}

// TestMigrate0005WorkerNameNotNullDefault pins the two storage states: a row
// written without the column reads back the empty string, and NULL is refused —
// the column is deliberately not nullable so consumers branch on empty once
// (ADR-0005 §1.4).
func TestMigrate0005WorkerNameNotNullDefault(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	if _, err := st.Write().ExecContext(ctx, `
		INSERT INTO workers (worker_id, state, first_seen, last_seen, create_time, update_time)
		VALUES ('w_default', ?, ?, ?, ?, ?)`,
		enum.WorkerIdle, testNow, testNow, testNow, testNow); err != nil {
		t.Fatalf("insert without worker_name: %v", err)
	}
	worker, err := GetWorker(ctx, st.Read(), "w_default")
	if err != nil {
		t.Fatalf("GetWorker: %v", err)
	}
	if worker.WorkerName != "" {
		t.Errorf("worker_name = %q, want the column default \"\"", worker.WorkerName)
	}

	_, err = st.Write().ExecContext(ctx,
		`UPDATE workers SET worker_name = NULL WHERE worker_id = 'w_default'`)
	if err == nil {
		t.Fatal("worker_name = NULL accepted, want a NOT NULL constraint error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "not null") {
		t.Errorf("error = %v, want it to name the NOT NULL constraint", err)
	}
}
