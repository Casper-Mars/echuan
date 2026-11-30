package platform

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// v3SampleFlowYAML is the config scheme 3 sample of the tech design (§5.1): the
// four built-in business kinds and the three stages of the documented default
// (立项 / 方案 / 实施). Every rule test below mutates it, so a failure points at
// the rule and not at a hand-written file.
const v3SampleFlowYAML = `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 2, name: design, label: 方案, material: design }
  - { id: 3, name: breakdown, label: 拆解, material: plan }
  - { id: 4, name: dev, label: 开发, material: report }
stages:
  - { id: 1, name: intake, label: 立项, kinds: [requirement] }
  - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
  - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
`

// parseFlowBody runs one flow document through the real startup parser: the same
// reader and the same R1–R17 validation platform.Load runs, so a test cannot pin a
// flow the platform refuses to start with.
func parseFlowBody(t *testing.T, body string) (FlowConfig, error) {
	t.Helper()
	return parseFlowConfig("test.yaml", []byte(body))
}

// mustParseFlowBody parses a body the rules are expected to accept.
func mustParseFlowBody(t *testing.T, body string) FlowConfig {
	t.Helper()
	flow, err := parseFlowBody(t, body)
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	return flow
}

// TestFlowAcceptsV3Sample is the positive half: the documented sample parses, the
// two segments keep the documented shape and the platform task types are not part
// of the kind table (they are built in, §4.3).
func TestFlowAcceptsV3Sample(t *testing.T) {
	flow := mustParseFlowBody(t, v3SampleFlowYAML)

	if got, want := strings.Join(flow.KindNames(), ","), "requirement,design,breakdown,dev"; got != want {
		t.Errorf("kind names = %q, want %q", got, want)
	}
	if got, want := flow.KindIDs(), []int{1, 2, 3, 4}; len(got) != len(want) {
		t.Fatalf("kind ids = %v, want %v", got, want)
	} else {
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("kind id %d = %d, want %d", i, got[i], want[i])
			}
		}
	}

	if len(flow.Stages) != 3 {
		t.Fatalf("stages = %d, want 3", len(flow.Stages))
	}
	wantStages := []struct {
		name    string
		label   string
		kinds   string
		kindIDs string
		closing bool
	}{
		{"intake", "立项", "requirement", "1", false},
		{"solution", "方案", "design,breakdown", "2,3", false},
		{"delivery", "实施", "dev", "4", true},
	}
	for i, want := range wantStages {
		stage := flow.Stages[i]
		if stage.Name != want.name || stage.Label != want.label {
			t.Errorf("stage %d = %q(%q), want %q(%q)", i, stage.Name, stage.Label, want.name, want.label)
		}
		if got := strings.Join(stage.KindNames, ","); got != want.kinds {
			t.Errorf("stage %s kinds = %q, want %q", stage.Name, got, want.kinds)
		}
		ids := make([]string, 0, len(stage.KindIDs))
		for _, id := range stage.KindIDs {
			ids = append(ids, strconv.Itoa(id))
		}
		if got := strings.Join(ids, ","); got != want.kindIDs {
			t.Errorf("stage %s kind ids = %q, want %q", stage.Name, got, want.kindIDs)
		}
		if stage.Closing != want.closing {
			t.Errorf("stage %s closing = %t, want %t", stage.Name, stage.Closing, want.closing)
		}
	}

	for _, kind := range flow.Kinds {
		if kind.ID == 5 || kind.ID == 6 {
			t.Errorf("business kind table contains the platform kind id %d", kind.ID)
		}
	}
}

// TestFlowRulesNameTheRule is the rule-by-rule half of the contract (§5.2): one
// rejected configuration per rule, each asserting the rule number so a failure
// says which rule the implementation lost.
func TestFlowRulesNameTheRule(t *testing.T) {
	cases := []struct {
		name     string
		rule     string
		body     string
		wantMsgs []string
	}{
		{
			name: "R1 kinds missing",
			rule: "R1",
			body: `stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"flow.kinds: must declare at least one business kind (R1)"},
		},
		{
			name: "R1 stages missing",
			rule: "R1",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
`,
			wantMsgs: []string{"flow.stages: must declare at least one stage (R1)"},
		},
		{
			name: "R2 platform id 5 in kinds",
			rule: "R2",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 5, name: review, label: 评审, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: extra, kinds: [review], closing: true }
`,
			wantMsgs: []string{"5 is reserved for the platform task type", "orchestrate", "(R2)"},
		},
		{
			name: "R2 duplicate kind id",
			rule: "R2",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 1, name: design, material: design }
stages:
  - { id: 1, name: intake, kinds: [requirement, design] }
`,
			wantMsgs: []string{"duplicate id 1", "(R2)"},
		},
		{
			name: "R3 platform name in kinds",
			rule: "R3",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 7, name: orchestrate, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: extra, kinds: [orchestrate], closing: true }
`,
			wantMsgs: []string{"is the built-in platform task type (id 5)", "(R3)"},
		},
		{
			name: "R3 kind name too long",
			rule: "R3",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 7, name: abcdefghijklmnopqrstuvwxyzabcdefg, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: extra, kinds: [abcdefghijklmnopqrstuvwxyzabcdefg], closing: true }
`,
			wantMsgs: []string{"must be at most 32 characters", "(R3)"},
		},
		{
			name: "R4 kind label collides with another kind name",
			rule: "R4",
			body: `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 7, name: review, label: requirement, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: extra, kinds: [review], closing: true }
`,
			wantMsgs: []string{"name and label share one namespace (R4)"},
		},
		{
			name: "R5 material category",
			rule: "R5",
			body: `kinds:
  - { id: 1, name: requirement, material: unknown-material }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"must be one of", "(R5)"},
		},
		{
			name: "R6 built-in id renamed",
			rule: "R6",
			body: `kinds:
  - { id: 4, name: implementation, label: 实现, material: report }
stages:
  - { id: 1, name: intake, kinds: [implementation] }
`,
			wantMsgs: []string{"id 4 is reserved for the built-in kind", "dev", "(R6)"},
		},
		{
			name: "R7 duplicate stage id",
			rule: "R7",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 1, name: extra, kinds: [requirement] }
`,
			wantMsgs: []string{"duplicate id 1", "(R7)"},
		},
		{
			name: "R7 stage name blank",
			rule: "R7",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: "  ", kinds: [requirement] }
`,
			wantMsgs: []string{"must not be blank (R7)"},
		},
		{
			name: "R8 stage label collides with another stage name",
			rule: "R8",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 2, name: design, material: design }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: solution, label: intake, kinds: [design], closing: true }
`,
			wantMsgs: []string{"name and label share one namespace (R8)"},
		},
		{
			name: "R9 empty stage whitelist",
			rule: "R9",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [] }
`,
			wantMsgs: []string{"must list at least one business kind (R9)"},
		},
		{
			name: "R9 orchestrate in a stage whitelist",
			rule: "R9",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: extra, kinds: [orchestrate], closing: true }
`,
			wantMsgs: []string{"orchestrate", "is the built-in platform task type (id 5)", "a stage whitelist may only list business kinds", "(R9)"},
		},
		{
			name: "R9 unknown business kind",
			rule: "R9",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement, nope] }
`,
			wantMsgs: []string{"unknown business kind", "nope", "(R9)"},
		},
		{
			name: "R10 kind in two stages",
			rule: "R10",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 4, name: dev, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
  - { id: 2, name: delivery, kinds: [dev], closing: true }
  - { id: 3, name: extra, kinds: [dev] }
`,
			wantMsgs: []string{"is already listed by stage", "may appear in exactly one stage (R10)"},
		},
		{
			name: "R11 kind listed by no stage",
			rule: "R11",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 7, name: review, material: report }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"is not listed by any stage", "(R11)"},
		},
		{
			name: "R12 two closing stages",
			rule: "R12",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 2, name: design, material: design }
stages:
  - { id: 1, name: intake, kinds: [requirement], closing: true }
  - { id: 2, name: solution, kinds: [design], closing: true }
`,
			wantMsgs: []string{"at most one stage may set closing: true (R12)"},
		},
		{
			name: "R12 closing stage is not last",
			rule: "R12",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
  - { id: 2, name: design, material: design }
stages:
  - { id: 1, name: intake, kinds: [requirement], closing: true }
  - { id: 2, name: solution, kinds: [design] }
`,
			wantMsgs: []string{"closing: true belongs to the last stage of the sequence", "(R12)"},
		},
		{
			name: "R13 unknown field in a kind",
			rule: "R13",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement, derive: { mode: none } }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"unknown field", "derive", "allowed: id, name, label, material", "(R13)"},
		},
		{
			name: "R13 v2 stage key is rejected with the migration hint",
			rule: "R13",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement], derive: { mode: none } }
`,
			wantMsgs: []string{"flow.stages[1].derive", "已删除 (R13)", "flow.kinds", "docs/tech/flow-config-v3-195.md"},
		},
		{
			name: "R13 open_cards is not a stage field any more",
			rule: "R13",
			body: `kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement], open_cards: multiple }
`,
			wantMsgs: []string{"flow.stages[1].open_cards", "(R13)"},
		},
		{
			name: "R14 flow.auto is rejected",
			rule: "R14",
			body: `auto: true
kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"flow.auto", "已删除 (R14)", "docs/tech/flow-config-v3-195.md"},
		},
		{
			name: "R14 unknown flow field",
			rule: "R14",
			body: `derive:
  mode: none
kinds:
  - { id: 1, name: requirement, material: requirement }
stages:
  - { id: 1, name: intake, kinds: [requirement] }
`,
			wantMsgs: []string{"flow: unknown field", "derive", "allowed: kinds, stages", "(R14)"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			flow, err := parseFlowBody(t, tc.body)
			if err == nil {
				t.Fatalf("configuration was accepted (flow = %+v), want a %s rejection", flow, tc.rule)
			}
			for _, want := range tc.wantMsgs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err.Error(), want)
				}
			}
		})
	}
}

// TestV2ConfigFailsOnDeriveWithMigrationHint is the upgrade path an operator hits
// first: the repository's v2 sample (testdata/echuan-v2.yaml, a byte copy of
// configs/echuan.yaml before scheme 3) must fail on the first key v3 cannot
// honour — derive — and the message has to say where the fields go.
func TestV2ConfigFailsOnDeriveWithMigrationHint(t *testing.T) {
	cfg, err := Load(filepath.Join("testdata", "echuan-v2.yaml"))
	if err == nil {
		t.Fatalf("v2 configuration was accepted (flow %+v), want a startup failure", cfg.Flow)
	}
	msg := err.Error()
	for _, want := range []string{
		"testdata/echuan-v2.yaml:",
		"derive",
		"已删除 (R13)",
		"flow.kinds",
		"flow.stages",
		"docs/tech/flow-config-v3-195.md",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("startup error %q does not contain %q", msg, want)
		}
	}
	// The rejected key is the first one the operator has to delete, not a field
	// that merely moved (material): moving material first would leave derive
	// behind and fail again.
	if strings.Contains(msg, ".material:") {
		t.Errorf("startup error points at material instead of the removed derive key: %q", msg)
	}
}

// TestFlowFingerprintTracksStagesAndIgnoresFieldOrder covers both directions of
// the fingerprint contract: the stage sequence is semantics (order, add, remove
// move the digest), while the field order inside one entry, the order of the kind
// catalog, the order of a whitelist and the stage description are not.
func TestFlowFingerprintTracksStagesAndIgnoresFieldOrder(t *testing.T) {
	base := mustParseFlowBody(t, v3SampleFlowYAML).Fingerprint()
	if len(base) != 12 {
		t.Fatalf("fingerprint = %q, want 12 characters", base)
	}
	if got := mustParseFlowBody(t, v3SampleFlowYAML).Fingerprint(); got != base {
		t.Fatalf("two loads of one configuration disagree: %q vs %q", base, got)
	}

	reorderedStages := `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 2, name: design, label: 方案, material: design }
  - { id: 3, name: breakdown, label: 拆解, material: plan }
  - { id: 4, name: dev, label: 开发, material: report }
stages:
  - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
  - { id: 1, name: intake, label: 立项, kinds: [requirement] }
  - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
`

	addedStage := `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 2, name: design, label: 方案, material: design }
  - { id: 3, name: breakdown, label: 拆解, material: plan }
  - { id: 4, name: dev, label: 开发, material: report }
stages:
  - { id: 1, name: intake, label: 立项, kinds: [requirement] }
  - { id: 2, name: design, label: 设计, kinds: [design] }
  - { id: 3, name: solution, label: 方案, kinds: [breakdown] }
  - { id: 4, name: delivery, label: 实施, kinds: [dev], closing: true }
`

	removedStage := `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 2, name: design, label: 方案, material: design }
  - { id: 3, name: breakdown, label: 拆解, material: plan }
  - { id: 4, name: dev, label: 开发, material: report }
stages:
  - { id: 1, name: intake, label: 立项, kinds: [requirement] }
  - { id: 2, name: delivery, label: 实施, kinds: [design, breakdown, dev], closing: true }
`

	for _, tc := range []struct {
		name string
		body string
	}{
		{"stage order", reorderedStages},
		{"stage added", addedStage},
		{"stage removed", removedStage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustParseFlowBody(t, tc.body).Fingerprint()
			if got == base {
				t.Errorf("%s: fingerprint unchanged (%s); the stage sequence is semantics", tc.name, got)
			}
		})
	}

	// Same flow, every mapping's keys written in a different order, the kind
	// catalog reversed and one whitelist reversed: all of it must fingerprint
	// like the sample. The stage description is display text (R15) and must not
	// move the digest either.
	sameSemantics := `stages:
  - kinds: [requirement]
    name: intake
    id: 1
    label: 立项
    description: 需求与范围（措辞改了，指纹不该动）
  - label: 方案
    kinds: [breakdown, design]
    id: 2
    name: solution
  - closing: true
    kinds: [dev]
    label: 实施
    name: delivery
    id: 3
kinds:
  - { material: report, name: dev, id: 4, label: 开发 }
  - { id: 3, material: plan, label: 拆解, name: breakdown }
  - { id: 2, material: design, label: 方案, name: design }
  - { id: 1, material: requirement, label: 需求, name: requirement }
`
	if got := mustParseFlowBody(t, sameSemantics).Fingerprint(); got != base {
		t.Errorf("reordered fields changed the fingerprint: %s != %s", got, base)
	}

	if FingerprintScheme != 3 {
		t.Errorf("FingerprintScheme = %d, want 3", FingerprintScheme)
	}
}

// TestBuiltinFlowMatchesSampleConfigs is R17: the built-in default flow (no flow
// section) and the two shipped samples describe exactly the same flow, field for
// field. Anything else would make "delete the flow section" a silent behaviour
// change.
func TestBuiltinFlowMatchesSampleConfigs(t *testing.T) {
	builtin := DefaultFlowProfile()
	if builtin.Source != BuiltinFlowSource {
		t.Fatalf("builtin source = %q, want %q", builtin.Source, BuiltinFlowSource)
	}
	if builtin.Fingerprint() != mustParseFlowBody(t, v3SampleFlowYAML).Fingerprint() {
		t.Errorf("built-in flow and the documented sample disagree; R17 requires them to match")
	}

	for _, name := range []string{"echuan.yaml", "echuan.container.yaml"} {
		cfg, err := Load(filepath.Join("..", "..", "configs", name))
		if err != nil {
			t.Fatalf("load configs/%s: %v", name, err)
		}
		compareFlows(t, "configs/"+name, cfg.Flow, builtin)
	}
}

// compareFlows asserts two flows are the same configuration, segment by segment.
func compareFlows(t *testing.T, label string, got, want FlowConfig) {
	t.Helper()
	if len(got.Kinds) != len(want.Kinds) {
		t.Fatalf("%s: kinds = %d, want %d", label, len(got.Kinds), len(want.Kinds))
	}
	for i := range want.Kinds {
		if got.Kinds[i] != want.Kinds[i] {
			t.Errorf("%s: kinds[%d] = %+v, want %+v", label, i, got.Kinds[i], want.Kinds[i])
		}
	}
	if len(got.Stages) != len(want.Stages) {
		t.Fatalf("%s: stages = %d, want %d", label, len(got.Stages), len(want.Stages))
	}
	for i := range want.Stages {
		g, w := got.Stages[i], want.Stages[i]
		if g.ID != w.ID || g.Name != w.Name || g.Label != w.Label || g.Closing != w.Closing {
			t.Errorf("%s: stages[%d] = %+v, want %+v", label, i, g, w)
		}
		if strings.Join(g.KindNames, ",") != strings.Join(w.KindNames, ",") {
			t.Errorf("%s: stages[%d] kinds = %v, want %v", label, i, g.KindNames, w.KindNames)
		}
	}
}

// TestFlowWithoutSectionUsesBuiltin keeps the "delete the whole flow section"
// upgrade path working: a configuration file without a flow key gets the built-in
// default flow, marked as such.
func TestFlowWithoutSectionUsesBuiltin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	body := `listen: 127.0.0.1:8721
data_dir: ` + t.TempDir()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Flow.Source != BuiltinFlowSource {
		t.Errorf("flow source = %q, want %q", cfg.Flow.Source, BuiltinFlowSource)
	}
	if len(cfg.Flow.Kinds) != 4 || len(cfg.Flow.Stages) != 3 {
		t.Errorf("built-in flow = %d kinds / %d stages, want 4/3", len(cfg.Flow.Kinds), len(cfg.Flow.Stages))
	}
}

// TestStageKindNameCollisionIsOnlyAWarning covers R16: a stage and a kind sharing
// a name is confusing but well defined, so it must parse and report a collision
// instead of refusing to start.
func TestStageKindNameCollisionIsOnlyAWarning(t *testing.T) {
	flow := mustParseFlowBody(t, `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement }
  - { id: 2, name: design, label: 方案, material: design }
stages:
  - { id: 1, name: design, label: 设计, kinds: [requirement] }
  - { id: 2, name: solution, label: 方案, kinds: [design], closing: true }
`)
	collisions := flow.Collisions()
	if len(collisions) == 0 {
		t.Fatal("Collisions() = 0, want the stage/kind name and label collisions (R16)")
	}
	var sawName, sawLabel bool
	for _, collision := range collisions {
		switch collision.Field {
		case "name":
			sawName = true
		case "label":
			sawLabel = true
		}
	}
	if !sawName || !sawLabel {
		t.Errorf("collisions = %+v, want both the name and the label collision", collisions)
	}
}

// TestPlatformKindsAreReadOnly pins the built-in platform table: two types, ids
// 5/6, names from the enum and the Chinese labels GET /v1/flow serves.
func TestPlatformKindsAreReadOnly(t *testing.T) {
	kinds := PlatformKinds()
	if len(kinds) != 2 {
		t.Fatalf("platform kinds = %d, want 2", len(kinds))
	}
	want := []PlatformKind{
		{ID: 5, Name: "orchestrate", Label: "编排", Material: "report"},
		{ID: 6, Name: "settle", Label: "结算", Material: "report"},
	}
	for i, w := range want {
		if kinds[i] != w {
			t.Errorf("platform kind %d = %+v, want %+v", i, kinds[i], w)
		}
	}
	if _, ok := PlatformKindByNameOrLabel("编排"); !ok {
		t.Error("PlatformKindByNameOrLabel(编排) = false, want the orchestrate kind")
	}
	kinds[0].Name = "mutated"
	if PlatformKinds()[0].Name != "orchestrate" {
		t.Error("PlatformKinds returned the shared slice instead of a copy")
	}
}
