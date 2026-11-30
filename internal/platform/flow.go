package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
)

// MaterialNames are the material categories a kind may declare (R5). The
// values match enum.MaterialKind, which is what lands in materials.kind.
var MaterialNames = []string{"requirement", "design", "plan", "report", "context", "other"}

// BuiltinNames maps the ids the existing database already uses to the kind name
// that id must keep (R6). Renaming them would silently reinterpret every
// historical task.
var BuiltinNames = map[int]string{
	1: "requirement",
	2: "design",
	3: "breakdown",
	4: "dev",
}

// Kind is one business task type: one entry of flow.kinds[] (tech design
// flow-stage-refactor-195 §5.1).
//
// A kind is what a task *is*: its id lands in tasks.kind, its name is the public
// identifier (HTTP kind values, kit preset keys, agent heartbeat lists) and its
// material is the category of the artifact a task of that kind produces.
//
// A kind is deliberately not a stage any more. Config scheme 3 splits the old
// single flow.stages[] array into flow.kinds[] (this type) and flow.stages[]
// (Stage); a kind belongs to exactly one stage through that stage's whitelist
// (R10). Everything the old model carried about derivation (derive), the
// single-open cap (open_cards) and the card templates (title / task) is gone:
// there is no derivation mode in scheme 3.
type Kind struct {
	// ID is the integer stored in tasks.kind. Positive, unique, never reused
	// and never 5 or 6, which are the platform's own task types (R2).
	ID int
	// Name is the public identifier: HTTP kind values, kit preset keys and the
	// agent heartbeat list all use it. Unique within flow.kinds (R3).
	Name string
	// Label is the display name. Empty means "use Name".
	Label string
	// Material is the material category a task of this kind produces (R5).
	Material string
}

// LabelOrName returns the display name, falling back to the identifier.
func (k Kind) LabelOrName() string {
	if strings.TrimSpace(k.Label) != "" {
		return k.Label
	}
	return k.Name
}

// Stage is one stage of the project sequence: one entry of flow.stages[] (tech
// design flow-stage-refactor-195 §5.1).
//
// The stage is the phase a project walks through (it has a row in
// project_stages, a status, a whitelist snapshot and settlement results); the
// array order *is* the execution order, which is why reordering the stages moves
// the fingerprint while reordering the fields of one entry does not.
type Stage struct {
	// ID is the configured stage id. It is the snapshot written into
	// project_stages.flow_stage_id, not tasks.kind.
	ID int
	// Name is the stage identifier (the stage_key snapshot).
	Name string
	// Label is the display name. Empty means "use Name".
	Label string
	// KindNames are the business kind names this stage accepts, in configured
	// order: the whitelist. It must not be empty and may not name a platform
	// type (R9).
	KindNames []string
	// KindIDs is KindNames resolved to the ids stored in
	// project_stages.kinds_json. It is filled by the parser, which is the only
	// place that resolves a name against the kind table.
	KindIDs []int
	// Closing marks the last stage of the sequence (R12): finishing it completes
	// the project.
	Closing bool
	// Description is plain display text (R15): it is never rendered, never lands
	// in a task and never enters the fingerprint.
	Description string
}

// LabelOrName returns the display name, falling back to the identifier.
func (s Stage) LabelOrName() string {
	if strings.TrimSpace(s.Label) != "" {
		return s.Label
	}
	return s.Name
}

// PlatformKind is one of the two task types the platform owns (§4.3): 编排
// (orchestrate, id 5) and 结算 (settle, id 6).
//
// They are built in and never configured: they may not appear in flow.kinds[]
// (R2/R3), may not appear in a stage whitelist (R9) and are only ever created by
// the platform itself. GET /v1/flow still returns them, marked platform: true, so
// a client can render them and tell them apart from the business kinds.
type PlatformKind struct {
	// ID is the id stored in tasks.kind (5 or 6).
	ID int
	// Name is the enum name: orchestrate or settle.
	Name string
	// Label is the Chinese display name (编排 / 结算).
	Label string
	// Material is the artifact category: both produce a report.
	Material string
}

// platformKinds is the built-in table. The ids come from the enum package so no
// business code spells a bare number.
var platformKinds = []PlatformKind{
	{ID: int(enum.Orchestrate), Name: "orchestrate", Label: "编排", Material: "report"},
	{ID: int(enum.Settle), Name: "settle", Label: "结算", Material: "report"},
}

// PlatformKinds returns the built-in platform task types in id order. The
// returned slice is a copy: callers own it.
func PlatformKinds() []PlatformKind {
	out := make([]PlatformKind, len(platformKinds))
	copy(out, platformKinds)
	return out
}

// PlatformKindByID returns the platform task type of one id.
func PlatformKindByID(id int) (PlatformKind, bool) {
	for _, kind := range platformKinds {
		if kind.ID == id {
			return kind, true
		}
	}
	return PlatformKind{}, false
}

// PlatformKindByName returns the platform task type of one name (orchestrate /
// settle).
func PlatformKindByName(name string) (PlatformKind, bool) {
	value := strings.TrimSpace(name)
	for _, kind := range platformKinds {
		if kind.Name == value {
			return kind, true
		}
	}
	return PlatformKind{}, false
}

// PlatformKindByNameOrLabel resolves a platform task type by its name or its
// Chinese label, which is what the HTTP boundary accepts.
func PlatformKindByNameOrLabel(value string) (PlatformKind, bool) {
	trimmed := strings.TrimSpace(value)
	if kind, ok := PlatformKindByName(trimmed); ok {
		return kind, true
	}
	for _, kind := range platformKinds {
		if kind.Label == trimmed {
			return kind, true
		}
	}
	return PlatformKind{}, false
}

// FlowConfig is the resolved flow: the business kind table plus the ordered stage
// sequence a project materialises, both validated at startup (R1–R17).
//
// There is deliberately no derivation policy any more. Config scheme 3 removed it
// together with the six v2 keys (derive, open_cards, title, task, flow.auto,
// flow.default_description): what a stage does next is decided by the
// orchestration agent when the stage opens, not by a rule in this file.
type FlowConfig struct {
	// Kinds is the business task type table, in configured order. Ids are what
	// lands in tasks.kind.
	Kinds []Kind
	// Stages is the ordered stage sequence. The array order is the execution
	// order; project creation materialises one row per entry (D1).
	Stages []Stage
	// Source names where the flow came from: BuiltinFlowSource when the config
	// file has no flow section, otherwise the config file path.
	Source string
}

// KindByID returns the business kind of one id (tasks.kind).
func (f FlowConfig) KindByID(id int) (Kind, bool) {
	for _, kind := range f.Kinds {
		if kind.ID == id {
			return kind, true
		}
	}
	return Kind{}, false
}

// KindByName returns the business kind of one name.
func (f FlowConfig) KindByName(name string) (Kind, bool) {
	for _, kind := range f.Kinds {
		if kind.Name == name {
			return kind, true
		}
	}
	return Kind{}, false
}

// KindIDs returns the configured kind ids in configured order.
func (f FlowConfig) KindIDs() []int {
	out := make([]int, 0, len(f.Kinds))
	for _, kind := range f.Kinds {
		out = append(out, kind.ID)
	}
	return out
}

// KindNames returns the configured kind names in configured order. It feeds the
// "available kinds" half of every error message.
func (f FlowConfig) KindNames() []string {
	out := make([]string, 0, len(f.Kinds))
	for _, kind := range f.Kinds {
		out = append(out, kind.Name)
	}
	return out
}

// KindLabel returns the display name of a kind name, falling back to the name.
func (f FlowConfig) KindLabel(name string) string {
	if kind, ok := f.KindByName(name); ok {
		return kind.LabelOrName()
	}
	return name
}

// StageByID returns the configured stage of one id (flow_stage_id).
func (f FlowConfig) StageByID(id int) (Stage, bool) {
	for _, stage := range f.Stages {
		if stage.ID == id {
			return stage, true
		}
	}
	return Stage{}, false
}

// StageByName returns the configured stage of one name (stage_key).
func (f FlowConfig) StageByName(name string) (Stage, bool) {
	for _, stage := range f.Stages {
		if stage.Name == name {
			return stage, true
		}
	}
	return Stage{}, false
}

// ClosingStage returns the stage marked closing: true. Validation (R12) allows at
// most one, so the boolean is false only when the configuration declares none.
func (f FlowConfig) ClosingStage() (Stage, bool) {
	for _, stage := range f.Stages {
		if stage.Closing {
			return stage, true
		}
	}
	return Stage{}, false
}

// FingerprintScheme is the version of the fingerprint input string. It is part of
// that string, so a scheme change can never collide with a value computed by an
// older binary. Scheme 3 is the kinds/stages split; scheme 2 was the per-stage
// derivation switch layout that no longer exists.
const FingerprintScheme = 3

// Fingerprint is the 12-character digest of the effective flow, used by the
// startup log and by GET /v1/flow to record which configuration a process runs.
// It is content-only (no timestamps, no file path), so two loads of the same
// configuration always agree.
//
// The digest covers both segments of the scheme-3 contract:
//
//   - the kind segment, sorted by id: the catalog order is not semantics, so
//     listing the same kinds in another order keeps the digest stable;
//   - the stage segment, in configured order: the array order *is* the execution
//     order, so reordering, adding or removing a stage must move the digest.
//
// Inside one stage the whitelist is a set, so it is sorted before encoding. The
// stage description is display text (R15) and deliberately absent: rewriting it
// changes nothing the platform does.
func (f FlowConfig) Fingerprint() string {
	var b strings.Builder
	fmt.Fprintf(&b, "scheme=%d\n", FingerprintScheme)

	kinds := make([]Kind, len(f.Kinds))
	copy(kinds, f.Kinds)
	sort.SliceStable(kinds, func(i, j int) bool { return kinds[i].ID < kinds[j].ID })
	for _, kind := range kinds {
		fmt.Fprintf(&b, "kind|%d|%s|%s|%s\n", kind.ID, kind.Name, kind.Label, kind.Material)
	}
	for _, stage := range f.Stages {
		fmt.Fprintf(&b, "stage|%d|%s|%s|%s|%t\n",
			stage.ID, stage.Name, stage.Label, encodeKindNames(stage.KindNames), stage.Closing)
	}

	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])[:12]
}

// encodeKindNames normalises a whitelist for the fingerprint input: trimmed,
// sorted and comma-joined, so a set written in another order encodes identically.
// An empty list is encoded as "<none>" rather than the empty string so it cannot
// be confused with a kind whose name is blank (R9 rejects that anyway).
func encodeKindNames(names []string) string {
	if len(names) == 0 {
		return "<none>"
	}
	trimmed := make([]string, 0, len(names))
	for _, name := range names {
		trimmed = append(trimmed, strings.TrimSpace(name))
	}
	sort.Strings(trimmed)
	return strings.Join(trimmed, ",")
}

// StageSummary renders one line per stage for the startup log, for example
// "1/3:intake(立项) kinds=requirement(需求)". Operators compare it with the file
// without querying anything (§8.1 step 6).
func (f FlowConfig) StageSummary() []string {
	out := make([]string, 0, len(f.Stages))
	for i, stage := range f.Stages {
		line := fmt.Sprintf("%d/%d:%s(%s) kinds=%s",
			i+1, len(f.Stages), stage.Name, stage.LabelOrName(), f.kindList(stage.KindNames))
		if stage.Closing {
			line += " closing"
		}
		out = append(out, line)
	}
	return out
}

// kindList renders "name(label), name(label)" for a whitelist, for the startup
// log only. A name the kind table does not have (should not happen after R9) is
// printed as written.
func (f FlowConfig) kindList(names []string) string {
	parts := make([]string, 0, len(names))
	for _, name := range names {
		if kind, ok := f.KindByName(strings.TrimSpace(name)); ok {
			parts = append(parts, fmt.Sprintf("%s(%s)", kind.Name, kind.LabelOrName()))
			continue
		}
		parts = append(parts, strings.TrimSpace(name))
	}
	return strings.Join(parts, ", ")
}

// Collision is one R16 warning: a stage and a kind share a name or a label. It is
// a warning and never a startup error — the two namespaces are separate (a stage
// is a phase, a kind is a task type), so the only harm is that a human reading a
// log line cannot tell which one is meant.
type Collision struct {
	// Kind is the business kind whose name or label collides.
	Kind string
	// Stage is the stage whose name or label collides with it.
	Stage string
	// Field names the colliding token: "name" or "label".
	Field string
}

// Collisions reports, in configured order, every R16 name/label collision between
// the kind table and the stage sequence.
func (f FlowConfig) Collisions() []Collision {
	stageTokens := make(map[string]string, len(f.Stages)*2)
	for _, stage := range f.Stages {
		for _, candidate := range []struct{ field, value string }{
			{"name", stage.Name},
			{"label", stage.Label},
		} {
			trimmed := strings.TrimSpace(candidate.value)
			if trimmed == "" {
				continue
			}
			if _, ok := stageTokens[trimmed]; !ok {
				stageTokens[trimmed] = stage.Name
			}
		}
	}

	out := make([]Collision, 0)
	for _, kind := range f.Kinds {
		for _, candidate := range []struct{ field, value string }{
			{"name", kind.Name},
			{"label", kind.Label},
		} {
			trimmed := strings.TrimSpace(candidate.value)
			if trimmed == "" {
				continue
			}
			stageName, ok := stageTokens[trimmed]
			if !ok {
				continue
			}
			out = append(out, Collision{Kind: kind.Name, Stage: stageName, Field: candidate.field})
		}
	}
	return out
}
