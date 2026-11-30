package platform

import (
	"os"
	"path/filepath"
	"testing"
)

// The stage sequence is the list a project materialises into project_stages rows
// (tech design §5.1 / §7.1). These tests pin the three cases the transition
// needs: an explicit `flow.stages[].kinds` sequence, a v2 flow section without
// one, and no flow section at all.

// loadFlowFile writes body to a temporary YAML file and loads it.
func loadFlowFile(t *testing.T, body string) FlowConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg.Flow
}

// TestStageSequenceFromKinds covers the declared shape: an entry that lists its
// whitelist turns the document into a stage sequence, document order is the
// execution order, and every kind name is resolved to the id that lands in
// kinds_json.
//
// The ids/names below still satisfy the v2 rules (ids 1–4 keep their built-in
// names); the kinds/stages split that makes ids independent of kinds is a
// separate card.
func TestStageSequenceFromKinds(t *testing.T) {
	flow := loadFlowFile(t, `flow:
  stages:
    - { id: 1, name: requirement, label: 需求, material: requirement, kinds: [requirement] }
    - { id: 2, name: design,      label: 方案, material: design, kinds: [design, breakdown] }
    - { id: 3, name: breakdown,   label: 拆解, material: plan, kinds: [breakdown] }
    - { id: 4, name: dev,         label: 开发, material: report, kinds: [dev], closing: true }
`)

	sequence := flow.StageSequence()
	if len(sequence) != 4 {
		t.Fatalf("sequence = %d entries, want 4", len(sequence))
	}
	want := []struct {
		id    int
		name  string
		label string
		kinds []int
	}{
		{1, "requirement", "需求", []int{1}},
		{2, "design", "方案", []int{2, 3}},
		{3, "breakdown", "拆解", []int{3}},
		{4, "dev", "开发", []int{4}},
	}
	for i, entry := range sequence {
		if entry.ID != want[i].id || entry.Name != want[i].name || entry.Label != want[i].label {
			t.Errorf("entry %d = %d/%s/%s, want %d/%s/%s", i,
				entry.ID, entry.Name, entry.Label, want[i].id, want[i].name, want[i].label)
		}
		if len(entry.KindIDs) != len(want[i].kinds) {
			t.Fatalf("entry %d kinds = %v, want %v", i, entry.KindIDs, want[i].kinds)
		}
		for j := range entry.KindIDs {
			if entry.KindIDs[j] != want[i].kinds[j] {
				t.Errorf("entry %d kind[%d] = %d, want %d", i, j, entry.KindIDs[j], want[i].kinds[j])
			}
		}
	}
}

// TestStageSequenceWithoutDeclaredKinds covers a v2 flow section: its
// `flow.stages[]` is the kind table, so the transitional sequence is one stage
// per configured kind, in configured order — the project still materialises the
// stages the file actually describes.
func TestStageSequenceWithoutDeclaredKinds(t *testing.T) {
	flow := loadFlowFile(t, `flow:
  stages:
    - { id: 1, name: requirement, label: 需求, material: requirement, derive: { auto: true, to: design, mode: single } }
    - { id: 2, name: design, label: 方案, material: design, task: "", derive: { mode: none } }
`)

	sequence := flow.StageSequence()
	if len(sequence) != 2 {
		t.Fatalf("sequence = %d entries, want 2 (one per configured kind)", len(sequence))
	}
	if sequence[0].Name != "requirement" || sequence[0].ID != 1 || len(sequence[0].KindIDs) != 1 || sequence[0].KindIDs[0] != 1 {
		t.Errorf("first entry = %+v", sequence[0])
	}
	if sequence[1].Name != "design" || sequence[1].ID != 2 || sequence[1].Label != "方案" {
		t.Errorf("second entry = %+v", sequence[1])
	}
}

// TestStageSequenceBuiltinDefault covers "no flow section": the built-in flow
// answers the three stages of the tech design's v3 sample (§5.1).
func TestStageSequenceBuiltinDefault(t *testing.T) {
	flow := DefaultFlowProfile()
	if flow.Source != BuiltinFlowSource {
		t.Fatalf("source = %q, want the built-in flow", flow.Source)
	}
	sequence := flow.StageSequence()
	if len(sequence) != 3 {
		t.Fatalf("sequence = %d entries, want 3", len(sequence))
	}
	names := []string{"intake", "solution", "delivery"}
	for i, entry := range sequence {
		if entry.Name != names[i] {
			t.Errorf("entry %d name = %q, want %q", i, entry.Name, names[i])
		}
		if len(entry.KindIDs) == 0 {
			t.Errorf("entry %d has no kind ids", i)
		}
	}
}

// TestStageSequenceUnknownKindisAConfigError keeps a typo in the whitelist from
// materialising a stage with an empty (or wrong) snapshot.
func TestStageSequenceUnknownKindIsAConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	body := `flow:
  stages:
    - { id: 1, name: requirement, label: 需求, material: requirement, kinds: [requirement] }
    - { id: 2, name: design, label: 方案, material: design, kinds: [nope] }
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load with an unknown kind in a whitelist succeeded, want an error")
	}
}
