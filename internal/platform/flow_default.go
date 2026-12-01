package platform

// BuiltinFlowSource is the FlowConfig.Source value used when the configuration
// has no flow section and the built-in default flow takes over.
const BuiltinFlowSource = "<builtin>"

// builtinFlowYAML is the built-in default flow: the config sample of the tech design
// (§5.1, plus the review switch of §5.7), field for field (R17).
//
// The kind ids 1–4 keep their built-in names (R6): they are the ids the existing
// database already uses for tasks.kind, and kit's presetByKind is keyed by them.
// The stage names are the three phases of the documented sample — intake /
// solution / delivery (立项 / 方案 / 实施), with the two middle task types
// (design / breakdown) sharing one stage. The last stage is the closing one
// (R12): finishing it completes the project.
//
// The platform ids 5/6 are declared for their review switch only (§5.7 of the #209
// design): scheme 4 ships reviews off for both platform types — an orchestration
// card is a stage briefing, and a settlement has never been reviewed — while the
// four business kinds keep the human gate. The declarations carry nothing else:
// their name, label and material stay the built-in ones (R2/R6) and they never
// enter the business kind table.
const builtinFlowYAML = `kinds:
  - { id: 1, name: requirement, label: 需求, material: requirement, skipReview: false }
  - { id: 2, name: design, label: 方案, material: design, skipReview: false }
  - { id: 3, name: breakdown, label: 拆解, material: plan, skipReview: false }
  - { id: 4, name: dev, label: 开发, material: report, skipReview: false }
  - { id: 5, name: orchestrate, label: 编排, material: report, skipReview: true }
  - { id: 6, name: settle, label: 结算, material: report, skipReview: true }
stages:
  - { id: 1, name: intake, label: 立项, description: "需求与范围", kinds: [requirement] }
  - { id: 2, name: solution, label: 方案, kinds: [design, breakdown] }
  - { id: 3, name: delivery, label: 实施, kinds: [dev], closing: true }
`

// DefaultFlowProfile returns the built-in default flow. It runs the same parser
// and the same R1–R17 validation as a configured flow: the default is not a
// special case the rules may skip.
//
// The returned value is re-parsed on every call, so callers own their copy.
func DefaultFlowProfile() FlowConfig {
	flow, err := parseFlowConfig(BuiltinFlowSource, []byte(builtinFlowYAML))
	if err != nil {
		// The built-in flow is a compile-time constant validated by the tests;
		// reaching this panic means the constant and the rules disagree, which
		// is a programming error, not an operator error.
		panic("platform: built-in default flow is invalid: " + err.Error())
	}
	return flow
}
