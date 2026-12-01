package platform

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// configError is the shape every configuration problem is reported in:
// "<path>:<line>: <reason>". A startup failure therefore points at the exact
// line the operator has to fix.
type configError struct {
	// Path is the configuration file the problem was found in.
	Path string
	// Line is the 1-based line, or 0 when the problem is not tied to a line.
	Line int
	// Msg is the reason, without a trailing period.
	Msg string
}

// Error renders the "<path>:<line>: <reason>" form the startup output uses.
func (e *configError) Error() string {
	line := e.Line
	if line <= 0 {
		line = 1
	}
	return fmt.Sprintf("%s:%d: %s", e.Path, line, e.Msg)
}

// configErrf builds a configError.
func configErrf(path string, line int, format string, args ...any) error {
	return &configError{Path: path, Line: line, Msg: fmt.Sprintf(format, args...)}
}

// yamlLinePattern matches the line marker yaml.v3 embeds in its syntax errors
// ("yaml: line 7: did not find expected key"), so the marker can be rewritten
// into the "<path>:<line>:" form the rest of the configuration layer uses.
var yamlLinePattern = regexp.MustCompile("line (\\d+): ")

// yamlConfigError rewrites a yaml.v3 error into a configError, keeping the line
// it reported.
func yamlConfigError(path string, err error) error {
	msg := err.Error()
	line := 1
	if m := yamlLinePattern.FindStringSubmatch(msg); m != nil {
		if n, convErr := strconv.Atoi(m[1]); convErr == nil {
			line = n
		}
	}
	msg = strings.TrimPrefix(msg, "yaml: ")
	msg = yamlLinePattern.ReplaceAllString(msg, "")
	return configErrf(path, line, "parse config: %s", strings.TrimSpace(msg))
}

// yamlRoot parses data and returns the root node of the document, or nil for an
// empty document.
func yamlRoot(path string, data []byte) (*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, yamlConfigError(path, err)
	}
	if len(doc.Content) == 0 {
		return nil, nil
	}
	root := doc.Content[0]
	if isNullNode(root) {
		return nil, nil
	}
	return root, nil
}

// isNullNode reports whether n is absent or an explicit YAML null.
func isNullNode(n *yaml.Node) bool {
	return n == nil || (n.Kind == yaml.ScalarNode && n.Tag == "!!null")
}

// yamlScalar returns the scalar value of n.
func yamlScalar(path string, n *yaml.Node, field string) (string, error) {
	if n.Kind != yaml.ScalarNode {
		return "", configErrf(path, n.Line, "%s: expected a scalar value", field)
	}
	if n.Tag == "!!null" {
		return "", configErrf(path, n.Line, "%s: expected a scalar value, got null", field)
	}
	return n.Value, nil
}

// yamlString is yamlScalar for string fields.
func yamlString(path string, n *yaml.Node, field string) (string, error) {
	return yamlScalar(path, n, field)
}

// yamlInt parses an integer field.
func yamlInt(path string, n *yaml.Node, field string) (int, error) {
	raw, err := yamlScalar(path, n, field)
	if err != nil {
		return 0, err
	}
	v, convErr := strconv.Atoi(strings.TrimSpace(raw))
	if convErr != nil {
		return 0, configErrf(path, n.Line, "%s: expected an integer, got %q", field, raw)
	}
	return v, nil
}

// yamlBool parses a boolean field.
func yamlBool(path string, n *yaml.Node, field string) (bool, error) {
	raw, err := yamlScalar(path, n, field)
	if err != nil {
		return false, err
	}
	v, convErr := strconv.ParseBool(strings.ToLower(strings.TrimSpace(raw)))
	if convErr != nil {
		return false, configErrf(path, n.Line, "%s: expected a boolean, got %q", field, raw)
	}
	return v, nil
}

// yamlSkipReview parses one kind's review switch (R18). It is yamlBool with two
// differences that only this field needs: every rejection names R18, and a value
// that is not a plain boolean (a mapping, a list, an empty value) is refused here
// instead of degrading to "false" — a switch that silently reads as "review" when
// the operator wrote \"yes\" would hide the mistake until somebody wonders why the
// card still waits in in_review.
func yamlSkipReview(path string, n *yaml.Node, field string) (bool, error) {
	if n.Kind != yaml.ScalarNode || n.Tag == "!!null" {
		return false, configErrf(path, n.Line, "%s: must be a boolean (R18)", field)
	}
	raw := strings.TrimSpace(n.Value)
	v, convErr := strconv.ParseBool(strings.ToLower(raw))
	if convErr != nil {
		return false, configErrf(path, n.Line,
			"%s: must be a boolean (true / false), got %q (R18)", field, raw)
	}
	return v, nil
}

// yamlStringList parses a sequence of strings.
func yamlStringList(path string, n *yaml.Node, field string) ([]string, error) {
	if n.Kind != yaml.SequenceNode {
		return nil, configErrf(path, n.Line, "%s: expected a list", field)
	}
	out := make([]string, 0, len(n.Content))
	for _, item := range n.Content {
		v, err := yamlScalar(path, item, field)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// yamlPairs walks the key/value pairs of a mapping node.
func yamlPairs(path string, n *yaml.Node, field string) ([][2]*yaml.Node, error) {
	if n.Kind != yaml.MappingNode {
		return nil, configErrf(path, n.Line, "%s: expected a mapping", field)
	}
	out := make([][2]*yaml.Node, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, [2]*yaml.Node{n.Content[i], n.Content[i+1]})
	}
	return out, nil
}

// ── flow section ─────────────────────────────────────────────────────────

// flowDoc is the flow section as written (flow.kinds[] + flow.stages[]), with the
// line every field came from. Validation runs on this form so every violation can
// name a line; the plain model in flow.go is built afterwards.
type flowDoc struct {
	path string
	line int

	kinds     []kindDoc
	kindsLine int

	stages     []stageDoc
	stagesLine int
}

// kindDoc is one configured business kind with its source lines.
type kindDoc struct {
	index int
	line  int

	id     int
	idSet  bool
	idLine int

	name     string
	nameSet  bool
	nameLine int

	label     string
	labelSet  bool
	labelLine int

	material     string
	materialLine int

	// skipReview is the review switch (R18): false when the field is absent,
	// which is the scheme-3 behaviour for every kind.
	skipReview     bool
	skipReviewSet  bool
	skipReviewLine int
}

// stageDoc is one configured stage with its source lines.
type stageDoc struct {
	index int
	line  int

	id     int
	idSet  bool
	idLine int

	name     string
	nameSet  bool
	nameLine int

	label     string
	labelSet  bool
	labelLine int

	// kinds is the whitelist: the business kind names this stage accepts.
	kinds     []string
	kindsSet  bool
	kindsLine int

	closing     bool
	closingLine int

	// description is the stage description: plain text, never a template (R15).
	description string
}

// v2FlowFields are the flow-level keys config scheme 3 removed. They are reported
// with a migration hint instead of a bare "unknown field" (R14).
var v2FlowFields = []string{"auto", "default_description"}

// v2StageFields are the stage-level keys config scheme 3 removed: the derivation
// rule, the single-open cap and the two card templates (R13).
var v2StageFields = []string{"derive", "open_cards", "title", "task"}

// v3MigrationHint is appended to every rejection of a v2 key. It is the short
// form of the migration table in docs/tech/flow-config-v3-195.md (§5.4 of the
// tech design): the type fields move to flow.kinds[], the stages become
// flow.stages[], and the derivation keys are deleted outright.
const v3MigrationHint = "配置 v3 把「任务类型」与「阶段」拆成两个数组：把原 flow.stages[] 里的 id/name/label/material 搬进 flow.kinds[]，" +
	"阶段改用 flow.stages[]（id/name/label/kinds/closing/description），derive/open_cards/title/task 与 flow.auto/flow.default_description 一律删除" +
	"（对照说明见 docs/tech/flow-config-v3-195.md）"

// parseFlowConfig parses and validates one flow document. path is used both as
// the error path and as FlowConfig.Source, so a built-in flow passes its
// synthetic path here too.
func parseFlowConfig(path string, data []byte) (FlowConfig, error) {
	root, err := yamlRoot(path, data)
	if err != nil {
		return FlowConfig{}, err
	}
	if root == nil {
		return FlowConfig{}, configErrf(path, 1, "flow: the document is empty (R1)")
	}
	doc, err := parseFlowSection(path, root)
	if err != nil {
		return FlowConfig{}, err
	}
	if err := doc.validate(); err != nil {
		return FlowConfig{}, err
	}
	return doc.flowConfig(path)
}

// parseFlowSection reads the flow mapping. Only kinds and stages are accepted
// (R14): the six keys config scheme 3 removed are rejected with a migration hint
// and everything else as a plain unknown field, so a v2 file fails on the first
// key it cannot honour instead of starting as something else.
func parseFlowSection(path string, node *yaml.Node) (*flowDoc, error) {
	pairs, err := yamlPairs(path, node, "flow")
	if err != nil {
		return nil, err
	}
	doc := &flowDoc{path: path, line: node.Line}
	for _, pair := range pairs {
		key, value := pair[0], pair[1]
		switch key.Value {
		case "kinds":
			kinds, err := parseKinds(path, value)
			if err != nil {
				return nil, err
			}
			doc.kinds, doc.kindsLine = kinds, value.Line
		case "stages":
			stages, err := parseStages(path, value)
			if err != nil {
				return nil, err
			}
			doc.stages, doc.stagesLine = stages, value.Line
		default:
			if isV2Key(v2FlowFields, key.Value) {
				return nil, configErrf(path, key.Line,
					"flow.%s: 该键在配置 v3 中已删除 (R14)：v3 没有全局派生开关。%s",
					key.Value, v3MigrationHint)
			}
			return nil, configErrf(path, key.Line,
				"flow: unknown field %q (allowed: kinds, stages) (R14)", key.Value)
		}
	}
	return doc, nil
}

// parseKinds reads the business kind catalog.
func parseKinds(path string, node *yaml.Node) ([]kindDoc, error) {
	if node.Kind != yaml.SequenceNode {
		return nil, configErrf(path, node.Line, "flow.kinds: expected a list")
	}
	out := make([]kindDoc, 0, len(node.Content))
	for i, item := range node.Content {
		kind, err := parseKind(path, item, i+1)
		if err != nil {
			return nil, err
		}
		out = append(out, kind)
	}
	return out, nil
}

// parseKind reads one kind entry.
func parseKind(path string, node *yaml.Node, index int) (kindDoc, error) {
	field := fmt.Sprintf("flow.kinds[%d]", index)
	pairs, err := yamlPairs(path, node, field)
	if err != nil {
		return kindDoc{}, err
	}
	kind := kindDoc{index: index, line: node.Line}
	for _, pair := range pairs {
		key, value := pair[0], pair[1]
		switch key.Value {
		case "id":
			v, err := yamlInt(path, value, field+".id")
			if err != nil {
				return kindDoc{}, err
			}
			kind.id, kind.idSet, kind.idLine = v, true, key.Line
		case "name":
			v, err := yamlString(path, value, field+".name")
			if err != nil {
				return kindDoc{}, err
			}
			kind.name, kind.nameSet, kind.nameLine = v, true, key.Line
		case "label":
			if isNullNode(value) {
				continue
			}
			v, err := yamlString(path, value, field+".label")
			if err != nil {
				return kindDoc{}, err
			}
			kind.label, kind.labelSet, kind.labelLine = v, true, key.Line
		case "material":
			v, err := yamlString(path, value, field+".material")
			if err != nil {
				return kindDoc{}, err
			}
			kind.material, kind.materialLine = v, key.Line
		case "skipReview":
			// Scheme 4: the review switch. It is parsed for every entry, including
			// the two platform ids — that switch is the only thing a platform
			// declaration contributes (§5.7).
			v, err := yamlSkipReview(path, value, field+".skipReview")
			if err != nil {
				return kindDoc{}, err
			}
			kind.skipReview, kind.skipReviewSet, kind.skipReviewLine = v, true, key.Line
		default:
			return kindDoc{}, configErrf(path, key.Line,
				"%s: unknown field %q (allowed: id, name, label, material, skipReview) (R13)", field, key.Value)
		}
	}
	return kind, nil
}

// parseStages reads the ordered stage sequence.
func parseStages(path string, node *yaml.Node) ([]stageDoc, error) {
	if node.Kind != yaml.SequenceNode {
		return nil, configErrf(path, node.Line, "flow.stages: expected a list")
	}
	out := make([]stageDoc, 0, len(node.Content))
	for i, item := range node.Content {
		stage, err := parseStage(path, item, i+1)
		if err != nil {
			return nil, err
		}
		out = append(out, stage)
	}
	return out, nil
}

// parseStage reads one stage entry.
//
// A v2 stage carries the type fields (material) *and* the derivation keys, so a
// generic unknown-field error would point at material — which the operator would
// then "fix" by moving it, leaving the derivation keys behind. The v2 keys are
// therefore looked up first, so today's configuration fails on derive with the
// migration table attached, which is the one message that helps.
func parseStage(path string, node *yaml.Node, index int) (stageDoc, error) {
	field := fmt.Sprintf("flow.stages[%d]", index)
	pairs, err := yamlPairs(path, node, field)
	if err != nil {
		return stageDoc{}, err
	}
	for _, pair := range pairs {
		if isV2Key(v2StageFields, pair[0].Value) {
			return stageDoc{}, configErrf(path, pair[0].Line,
				"%s.%s: 该字段在配置 v3 中已删除 (R13)。%s",
				field, pair[0].Value, v3MigrationHint)
		}
	}

	stage := stageDoc{index: index, line: node.Line}
	for _, pair := range pairs {
		key, value := pair[0], pair[1]
		switch key.Value {
		case "id":
			v, err := yamlInt(path, value, field+".id")
			if err != nil {
				return stageDoc{}, err
			}
			stage.id, stage.idSet, stage.idLine = v, true, key.Line
		case "name":
			v, err := yamlString(path, value, field+".name")
			if err != nil {
				return stageDoc{}, err
			}
			stage.name, stage.nameSet, stage.nameLine = v, true, key.Line
		case "label":
			if isNullNode(value) {
				continue
			}
			v, err := yamlString(path, value, field+".label")
			if err != nil {
				return stageDoc{}, err
			}
			stage.label, stage.labelSet, stage.labelLine = v, true, key.Line
		case "kinds":
			v, err := yamlStringList(path, value, field+".kinds")
			if err != nil {
				return stageDoc{}, err
			}
			stage.kinds, stage.kindsSet, stage.kindsLine = v, true, key.Line
		case "closing":
			v, err := yamlBool(path, value, field+".closing")
			if err != nil {
				return stageDoc{}, err
			}
			stage.closing, stage.closingLine = v, key.Line
		case "description":
			// R15: the stage description is plain text. null and "" mean the same
			// thing (no description); nothing falls back to it any more.
			if isNullNode(value) {
				continue
			}
			v, err := yamlString(path, value, field+".description")
			if err != nil {
				return stageDoc{}, err
			}
			stage.description = v
		default:
			return stageDoc{}, configErrf(path, key.Line,
				"%s: unknown field %q (allowed: id, name, label, kinds, closing, description) (R13)",
				field, key.Value)
		}
	}
	return stage, nil
}

// flowConfig builds the plain model from the parsed document.
func (d *flowDoc) flowConfig(source string) (FlowConfig, error) {
	flow := FlowConfig{Source: source}

	// The platform switch table starts from the built-in defaults, so both ids are
	// always present: a configuration that says nothing about orchestrate or
	// settle still gets an answer that matches today's behaviour.
	flow.PlatformSkipReview = make(map[int]bool, len(platformKinds))
	for _, platformKind := range platformKinds {
		flow.PlatformSkipReview[platformKind.ID] = platformSkipReviewDefaults[platformKind.ID]
	}

	flow.Kinds = make([]Kind, 0, len(d.kinds))
	for i := range d.kinds {
		kind := &d.kinds[i]
		// A declared platform id contributes its review switch and nothing else:
		// its identity stays the built-in one (R2/R6), so it never reaches the
		// business kind table every other consumer reads.
		if platformKind, ok := PlatformKindByID(kind.id); ok {
			if kind.skipReviewSet {
				flow.PlatformSkipReview[platformKind.ID] = kind.skipReview
			}
			continue
		}
		flow.Kinds = append(flow.Kinds, Kind{
			ID:         kind.id,
			Name:       strings.TrimSpace(kind.name),
			Label:      strings.TrimSpace(kind.label),
			Material:   kind.material,
			SkipReview: kind.skipReview,
		})
	}

	flow.Stages = make([]Stage, 0, len(d.stages))
	for i := range d.stages {
		stageDoc := &d.stages[i]
		stage := Stage{
			ID:          stageDoc.id,
			Name:        strings.TrimSpace(stageDoc.name),
			Label:       strings.TrimSpace(stageDoc.label),
			Closing:     stageDoc.closing,
			Description: stageDoc.description,
		}
		names := make([]string, 0, len(stageDoc.kinds))
		ids := make([]int, 0, len(stageDoc.kinds))
		for _, raw := range stageDoc.kinds {
			name := strings.TrimSpace(raw)
			kind, ok := flow.KindByName(name)
			if !ok {
				// validate (R9) already rejected this; the guard keeps a caller
				// that skips validation from materialising a stage row with an
				// empty whitelist.
				return FlowConfig{}, configErrf(d.path, lineOf(stageDoc.kindsLine, stageDoc.line),
					"flow.stages[%d].kinds: unknown business kind %q (R9)", stageDoc.index, name)
			}
			names = append(names, name)
			ids = append(ids, kind.ID)
		}
		stage.KindNames = names
		stage.KindIDs = ids
		flow.Stages = append(flow.Stages, stage)
	}

	return flow, nil
}

// isV2Key reports whether value is one of the removed v2 keys.
func isV2Key(keys []string, value string) bool {
	for _, key := range keys {
		if key == value {
			return true
		}
	}
	return false
}
