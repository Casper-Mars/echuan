package v3

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// The name→id mapping lives here, once, in the application layer: the HTTP
// boundary hands in whatever the client sent, the engine below only ever sees
// ids. Nothing downstream of this file may look a kind up by name.

// ResolveKind maps a client-supplied task-kind spelling onto the id that lands in
// tasks.kind. The accepted spellings, in order, are:
//
//  1. the platform task type name or label (orchestrate / 编排, settle / 结算).
//     Both are built in, so they resolve before the configuration is consulted
//     (§4.3). Resolving them is not permission to create them — the write path
//     answers 400 platform_kind — but it does mean a hand-made platform task is
//     reported as "platform kind", not as "not in the flow";
//  2. the configured business kind name (the public identifier kit uses);
//  3. the display label;
//  4. the numeric id (a string, so "2" and "design" are the same kind).
//
// The order matters: name and label share one namespace (R4), but a kind name may
// look like another kind's id, and the name is the contract — resolving the id
// first would silently pick the wrong kind.
func (s *Service) ResolveKind(raw string) (enum.TaskKind, error) {
	return resolveKindInFlow(s.flow, raw)
}

// resolveKindInFlow is ResolveKind against an explicit flow snapshot. The rules
// live here once and every inbound kind goes through them, so a combined request
// (POST /v1/projects with tasks, issue #229) resolves exactly like POST /v1/tasks
// — same order, same message, same 400. Nothing downstream of this file may look
// a kind up by name.
func resolveKindInFlow(flow platform.FlowConfig, raw string) (enum.TaskKind, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, invalid("kind is required（可用任务类型: %s）", availableKinds(flow))
	}
	if platformKind, ok := platform.PlatformKindByNameOrLabel(value); ok {
		return enum.TaskKind(platformKind.ID), nil
	}
	if kind, ok := flow.KindByName(value); ok {
		return enum.TaskKind(kind.ID), nil
	}
	for _, kind := range flow.Kinds {
		if strings.TrimSpace(kind.Label) != "" && strings.TrimSpace(kind.Label) == value {
			return enum.TaskKind(kind.ID), nil
		}
	}
	if id, err := strconv.Atoi(value); err == nil {
		if kind, ok := flow.KindByID(id); ok {
			return enum.TaskKind(kind.ID), nil
		}
		if platformKind, ok := platform.PlatformKindByID(id); ok {
			return enum.TaskKind(platformKind.ID), nil
		}
	}
	return 0, invalid("kind %q 不是流程配置里的任务类型（可用任务类型: %s）", raw, availableKinds(flow))
}

// AvailableStages renders the "name(label)" list every mapping error carries, so
// a client can copy a usable value straight out of the 400.
//
// It lists the configured business kinds only: the platform task types are not
// something a client may create, so offering them here would suggest exactly the
// call that answers 400.
func (s *Service) AvailableStages() string {
	return availableKinds(s.flow)
}

// availableKinds is AvailableStages against an explicit flow snapshot: the
// "name(label)" list of the configured business kinds, which is what every
// mapping error offers a client.
func availableKinds(flow platform.FlowConfig) string {
	parts := make([]string, 0, len(flow.Kinds))
	for _, kind := range flow.Kinds {
		parts = append(parts, fmt.Sprintf("%s(%s)", kind.Name, kind.LabelOrName()))
	}
	return strings.Join(parts, ", ")
}

// Kind returns the configured business kind of one id. The boolean is false for a
// task of a kind the configuration no longer has (history after a kind was
// removed); the API renders such a task as kind(<id>) instead of failing.
func (s *Service) Kind(kind enum.TaskKind) (platform.Kind, bool) {
	return s.flow.KindByID(int(kind))
}

// Flow returns the process-wide flow snapshot. The API layer projects it (GET
// /v1/flow, the two scheme-3 segments) from this one copy, so a running process
// never serves two different flows.
func (s *Service) Flow() platform.FlowConfig { return s.flow }
