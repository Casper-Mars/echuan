package platform

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxNameRunes is the length limit R3/R4 (kinds) and R7/R8 (stages) put on name
// and label.
const maxNameRunes = 32

// validate runs every startup rule R1–R17 of the config scheme 3 contract
// (tech design flow-stage-refactor-195 §5.2). Every violation is a configError,
// so the startup output always contains "<path>:<line>: <reason>: (Rn)" and an
// operator can look the rule up.
//
// R13/R14 are enforced while parsing (an unknown field cannot be represented in
// the model at all) and R17 is a property of the built-in flow checked by the
// tests, so neither appears here. R16 is a warning: it is reported through
// FlowConfig.Collisions and never blocks startup.
func (d *flowDoc) validate() error {
	path := d.path

	// R1: both arrays are mandatory. A flow section that declares only one of
	// them is half-migrated, and the built-in default is what an *absent* flow
	// section gets — not what a broken one silently falls back to.
	if len(d.kinds) == 0 {
		return configErrf(path, lineOf(d.kindsLine, d.line),
			"flow.kinds: must declare at least one business kind (R1)")
	}
	if len(d.stages) == 0 {
		return configErrf(path, lineOf(d.stagesLine, d.line),
			"flow.stages: must declare at least one stage (R1)")
	}

	kindByName, err := d.validateKinds()
	if err != nil {
		return err
	}
	return d.validateStages(kindByName)
}

// validateKinds runs R2–R6 over flow.kinds[] and returns the kind table keyed by
// name, which R9–R11 resolve against.
func (d *flowDoc) validateKinds() (map[string]*kindDoc, error) {
	path := d.path

	kindByName := make(map[string]*kindDoc, len(d.kinds))
	tokens := make(map[string]int, len(d.kinds)*2) // name and label share one namespace (R4)
	ids := make(map[int]int, len(d.kinds))

	for i := range d.kinds {
		kind := &d.kinds[i]
		field := fmt.Sprintf("flow.kinds[%d]", kind.index)

		// R2: positive, unique id, never 5 or 6.
		if !kind.idSet {
			return nil, configErrf(path, kind.line, "%s.id: is required (R2)", field)
		}
		if kind.id <= 0 {
			return nil, configErrf(path, kind.idLine,
				"%s.id: must be a positive integer, got %d (R2)", field, kind.id)
		}
		if platformKind, ok := PlatformKindByID(kind.id); ok {
			return nil, configErrf(path, kind.idLine,
				"%s.id: %d is reserved for the platform task type %q (id %d) and may not be declared in flow.kinds (R2)",
				field, kind.id, platformKind.Name, kind.id)
		}
		if prev, ok := ids[kind.id]; ok {
			return nil, configErrf(path, kind.idLine,
				"%s.id: duplicate id %d, already used by flow.kinds[%d] (R2)", field, kind.id, prev)
		}
		ids[kind.id] = kind.index

		// R3: name is required, trimmed 1–32 characters, no control characters,
		// unique, and never a platform task type name.
		if !kind.nameSet {
			return nil, configErrf(path, kind.line, "%s.name: is required (R3)", field)
		}
		name := strings.TrimSpace(kind.name)
		if name == "" {
			return nil, configErrf(path, kind.nameLine, "%s.name: must not be blank (R3)", field)
		}
		if utf8.RuneCountInString(name) > maxNameRunes {
			return nil, configErrf(path, kind.nameLine,
				"%s.name: must be at most %d characters, got %d (R3)",
				field, maxNameRunes, utf8.RuneCountInString(name))
		}
		if strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, configErrf(path, kind.nameLine, "%s.name: must not contain control characters (R3)", field)
		}
		if platformKind, ok := PlatformKindByName(name); ok {
			return nil, configErrf(path, kind.nameLine,
				"%s.name: %q is the built-in platform task type (id %d) and may not be declared in flow.kinds (R3)",
				field, name, platformKind.ID)
		}
		if prev, ok := kindByName[name]; ok {
			return nil, configErrf(path, kind.nameLine,
				"%s.name: duplicate kind name %q, already used by flow.kinds[%d] (R3)", field, name, prev.index)
		}
		kindByName[name] = kind
		if prev, ok := tokens[name]; ok {
			return nil, configErrf(path, kind.nameLine,
				"%s.name: %q is already used as a label by flow.kinds[%d]; name and label share one namespace (R4)",
				field, name, prev)
		}
		tokens[name] = kind.index

		// R4: label is optional but, when given, trimmed 1–32 characters; the
		// union of names and labels must be unique so name→id resolution stays
		// unambiguous.
		if kind.labelSet {
			label := strings.TrimSpace(kind.label)
			if label == "" {
				return nil, configErrf(path, kind.labelLine, "%s.label: must not be blank (R4)", field)
			}
			if utf8.RuneCountInString(label) > maxNameRunes {
				return nil, configErrf(path, kind.labelLine,
					"%s.label: must be at most %d characters, got %d (R4)",
					field, maxNameRunes, utf8.RuneCountInString(label))
			}
			if label != name {
				if prev, ok := tokens[label]; ok {
					return nil, configErrf(path, kind.labelLine,
						"%s.label: %q is already used by flow.kinds[%d] as a name or label; name and label share one namespace (R4)",
						field, label, prev)
				}
				tokens[label] = kind.index
			}
		}

		// R5: material category.
		if !isMaterialName(kind.material) {
			return nil, configErrf(path, lineOf(kind.materialLine, kind.line),
				"%s.material: must be one of %s, got %q (R5)",
				field, strings.Join(MaterialNames, ", "), kind.material)
		}

		// R6: ids 1–4 keep their built-in name.
		if builtin, ok := BuiltinNames[kind.id]; ok && name != builtin {
			return nil, configErrf(path, kind.idLine,
				"%s.id: id %d is reserved for the built-in kind %q; a kind with id %d must be named %q (R6)",
				field, kind.id, builtin, kind.id, builtin)
		}
	}
	return kindByName, nil
}

// validateStages runs R7–R12 over flow.stages[], resolving every whitelist entry
// against the kind table map.
func (d *flowDoc) validateStages(kindByName map[string]*kindDoc) error {
	path := d.path

	stageByName := make(map[string]*stageDoc, len(d.stages))
	tokens := make(map[string]int, len(d.stages)*2) // name and label share one namespace (R8)
	ids := make(map[int]int, len(d.stages))
	// owner maps one business kind name onto the stage that lists it (R10).
	owner := make(map[string]string, len(d.stages))

	for i := range d.stages {
		stage := &d.stages[i]
		field := fmt.Sprintf("flow.stages[%d]", stage.index)

		// R7: positive, unique id; required, trimmed 1–32 character, unique name.
		if !stage.idSet {
			return configErrf(path, stage.line, "%s.id: is required (R7)", field)
		}
		if stage.id <= 0 {
			return configErrf(path, stage.idLine,
				"%s.id: must be a positive integer, got %d (R7)", field, stage.id)
		}
		if prev, ok := ids[stage.id]; ok {
			return configErrf(path, stage.idLine,
				"%s.id: duplicate id %d, already used by flow.stages[%d] (R7)", field, stage.id, prev)
		}
		ids[stage.id] = stage.index

		if !stage.nameSet {
			return configErrf(path, stage.line, "%s.name: is required (R7)", field)
		}
		name := strings.TrimSpace(stage.name)
		if name == "" {
			return configErrf(path, stage.nameLine, "%s.name: must not be blank (R7)", field)
		}
		if utf8.RuneCountInString(name) > maxNameRunes {
			return configErrf(path, stage.nameLine,
				"%s.name: must be at most %d characters, got %d (R7)",
				field, maxNameRunes, utf8.RuneCountInString(name))
		}
		if prev, ok := stageByName[name]; ok {
			return configErrf(path, stage.nameLine,
				"%s.name: duplicate stage name %q, already used by flow.stages[%d] (R7)", field, name, prev.index)
		}
		stageByName[name] = stage
		if prev, ok := tokens[name]; ok {
			return configErrf(path, stage.nameLine,
				"%s.name: %q is already used as a label by flow.stages[%d]; name and label share one namespace (R8)",
				field, name, prev)
		}
		tokens[name] = stage.index

		// R8: label is optional but, when given, trimmed 1–32 characters and
		// unique in the stage name ∪ label namespace.
		if stage.labelSet {
			label := strings.TrimSpace(stage.label)
			if label == "" {
				return configErrf(path, stage.labelLine, "%s.label: must not be blank (R8)", field)
			}
			if utf8.RuneCountInString(label) > maxNameRunes {
				return configErrf(path, stage.labelLine,
					"%s.label: must be at most %d characters, got %d (R8)",
					field, maxNameRunes, utf8.RuneCountInString(label))
			}
			if label != name {
				if prev, ok := tokens[label]; ok {
					return configErrf(path, stage.labelLine,
						"%s.label: %q is already used by flow.stages[%d] as a name or label; name and label share one namespace (R8)",
						field, label, prev)
				}
				tokens[label] = stage.index
			}
		}

		// R9: the whitelist is mandatory and may only name business kinds.
		if !stage.kindsSet || len(stage.kinds) == 0 {
			return configErrf(path, lineOf(stage.kindsLine, stage.line),
				"%s.kinds: must list at least one business kind (R9)", field)
		}
		for _, raw := range stage.kinds {
			kindName := strings.TrimSpace(raw)
			if kindName == "" {
				return configErrf(path, stage.kindsLine,
					"%s.kinds: must not contain a blank kind name (R9)", field)
			}
			if platformKind, ok := PlatformKindByName(kindName); ok {
				return configErrf(path, stage.kindsLine,
					"%s.kinds: %q is the built-in platform task type (id %d); a stage whitelist may only list business kinds from flow.kinds (R9)",
					field, kindName, platformKind.ID)
			}
			if _, ok := kindByName[kindName]; !ok {
				return configErrf(path, stage.kindsLine,
					"%s.kinds: unknown business kind %q; configured kinds: %s (R9)",
					field, kindName, strings.Join(kindDocNames(d.kinds), ", "))
			}

			// R10: one business kind belongs to exactly one stage. Repeating it
			// would make "which stage does this task belong to" depend on the
			// moment it was created, and a rollback would lose its target.
			if prev, ok := owner[kindName]; ok {
				return configErrf(path, stage.kindsLine,
					"%s.kinds: kind %q is already listed by stage %q; a business kind may appear in exactly one stage (R10)",
					field, kindName, prev)
			}
			owner[kindName] = name
		}
	}

	// R11: every declared kind must be reachable through some stage whitelist.
	// A kind nobody lists can never be created, which is always a mistake and
	// never a deliberate state.
	for i := range d.kinds {
		kind := &d.kinds[i]
		name := strings.TrimSpace(kind.name)
		if _, ok := owner[name]; ok {
			continue
		}
		return configErrf(path, lineOf(kind.nameLine, kind.line),
			"flow.kinds[%d].name: kind %q is not listed by any stage; every business kind must belong to a stage (R11)",
			kind.index, name)
	}

	// R12: at most one closing stage, and it has to be the last one. "Closing"
	// is a property of the sequence (the final phase), not of a task type.
	closingIndex := 0
	for i := range d.stages {
		if !d.stages[i].closing {
			continue
		}
		if closingIndex != 0 {
			return configErrf(path, d.stages[i].closingLine,
				"flow.stages[%d].closing: at most one stage may set closing: true (R12)", d.stages[i].index)
		}
		closingIndex = d.stages[i].index
	}
	if closingIndex != 0 && closingIndex != d.stages[len(d.stages)-1].index {
		stage := d.stages[closingIndex-1]
		return configErrf(path, lineOf(stage.closingLine, stage.line),
			"flow.stages[%d].closing: closing: true belongs to the last stage of the sequence, which is flow.stages[%d] (%q) (R12)",
			stage.index, d.stages[len(d.stages)-1].index, strings.TrimSpace(d.stages[len(d.stages)-1].name))
	}

	return nil
}

// kindDocNames lists the configured kind names in configured order, for the R9
// error message.
func kindDocNames(kinds []kindDoc) []string {
	out := make([]string, 0, len(kinds))
	for i := range kinds {
		out = append(out, strings.TrimSpace(kinds[i].name))
	}
	return out
}

// isMaterialName reports whether v is a declared material category (R5).
func isMaterialName(v string) bool {
	for _, m := range MaterialNames {
		if m == v {
			return true
		}
	}
	return false
}

// lineOf falls back to the fallback line when the field was not written.
func lineOf(line, fallback int) int {
	if line > 0 {
		return line
	}
	return fallback
}
