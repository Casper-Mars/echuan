package platform

import "strings"

// FlowStage is one entry of the **stage sequence**: the ordered list of stages a
// project walks through (tech design flow-stage-refactor-195 §5.1 `flow.stages[]`).
//
// It is deliberately a second list next to FlowConfig.Stages: a *stage* is a
// phase of the project (it has a status, a whitelist snapshot and settlement
// results), a *kind* is the type of a card. V3 splits today's single
// `flow.stages[]` (kind + material + derive) into `flow.kinds[]` and
// `flow.stages[]`; that split, its R1–R17 validation and the scheme-3
// fingerprint are a separate card. Until it lands this reader only takes the
// stage-sequence fields (id / name / label / kinds) and leaves every v2 field of
// the kind table untouched, so a v2 configuration and the built-in flow still
// start.
type FlowStage struct {
	// ID is the configured stage id (`flow.stages[].id`). It is the snapshot
	// written into project_stages.flow_stage_id, not tasks.kind.
	ID int
	// Name is the stage identifier (flow_stages stage_key snapshot).
	Name string
	// Label is the display name. Empty means "use Name".
	Label string
	// KindNames are the business kind names this stage accepts: the whitelist
	// snapshot kept on the stage row.
	KindNames []string
	// KindIDs is KindNames resolved to the kind ids stored in
	// project_stages.kinds_json. It is filled by the parser, which is the only
	// place that can resolve a name against the kind table.
	KindIDs []int
}

// LabelOrName returns the display name, falling back to the identifier.
func (s FlowStage) LabelOrName() string {
	if strings.TrimSpace(s.Label) != "" {
		return s.Label
	}
	return s.Name
}

// builtinStageSequence is the stage sequence a configuration without one gets:
// the three stages of the tech design's v3 sample (§5.1) — 立项 / 方案 / 实施.
//
// It is written here rather than in the built-in flow YAML because that YAML's
// `stages:` key is still the *kind* table until the v3 split lands; the built-in
// sequence follows the documented default while the kind table keeps the four
// built-in kinds.
func builtinStageSequence() []FlowStage {
	return []FlowStage{
		{ID: 1, Name: "intake", Label: "立项", KindNames: []string{"requirement"}},
		{ID: 2, Name: "solution", Label: "方案", KindNames: []string{"design", "breakdown"}},
		{ID: 3, Name: "delivery", Label: "实施", KindNames: []string{"dev"}},
	}
}

// StageSequence returns the stage sequence to materialise a project from, in
// configured order. A FlowConfig without one (a v2 configuration, the built-in
// flow, a literal built by a test) answers the built-in three stages, so project
// creation never has an empty sequence to write.
func (f FlowConfig) StageSequence() []FlowStage {
	if len(f.StageSeq) > 0 {
		return f.StageSeq
	}
	return builtinStageSequence()
}
