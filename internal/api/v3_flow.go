package api

import (
	"fmt"
	"net/http"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// The kind table is served and projected from the task service's snapshot: the
// API layer owns the wire spelling of a kind (name in, name out) but never a
// second copy of the configuration.

// stageNames renders one task kind as (name, label, material). The two platform
// task types answer their built-in names (orchestrate / 编排 / report), so a
// platform task in a response body never degrades to kind(5). An id the running
// flow does not know answers "kind(<id>)" for both name and label and an empty
// material: a historical task must render, not fail.
func (h *v3Handler) stageNames(kind enum.TaskKind) (name, label, material string) {
	if business, ok := h.flow.KindByID(int(kind)); ok {
		return business.Name, business.LabelOrName(), business.Material
	}
	if platformKind, ok := platform.PlatformKindByID(int(kind)); ok {
		return platformKind.Name, platformKind.Label, platformKind.Material
	}
	unknown := fmt.Sprintf("kind(%d)", int(kind))
	return unknown, unknown, ""
}

// stageName is the name-only form used where a display label would be noise
// (worker kind lists, claim log lines).
func (h *v3Handler) stageName(kind enum.TaskKind) string {
	name, _, _ := h.stageNames(kind)
	return name
}

// v3FlowResponse is GET /v1/flow: the effective configuration in its two scheme-3
// segments (tech design flow-stage-refactor-195 §6.2).
//
// Both segments are returned from the one snapshot the process loaded at startup,
// together with the fingerprint that pins it and the scheme that fingerprint was
// computed with. The platform task types (5 orchestrate, 6 settle) are part of
// kinds[] with platform: true: they are not configuration, but a client has to
// render them and to keep them out of the "new task" picker.
type v3FlowResponse struct {
	Default     bool          `json:"default"`
	Source      string        `json:"source"`
	Scheme      int           `json:"scheme"`
	Fingerprint string        `json:"fingerprint"`
	Kinds       []v3FlowKind  `json:"kinds"`
	Stages      []v3FlowStage `json:"stages"`
}

// v3FlowKind is one entry of kinds[]: a business kind as configured, or one of the
// two platform task types with Platform set to true.
type v3FlowKind struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Label    string `json:"label"`
	Material string `json:"material"`
	// Platform marks the built-in task types (orchestrate / settle). A client
	// filters them out of every "create a task" offer.
	Platform bool `json:"platform"`
}

// v3FlowStage is one entry of stages[]: the stage sequence in execution order.
type v3FlowStage struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Label   string `json:"label"`
	Closing bool   `json:"closing"`
	// Kinds is the stage whitelist: business kind *names* only, never a platform
	// type (R9 keeps them out at startup).
	Kinds []string `json:"kinds"`
}

// flowDoc answers GET /v1/flow. No error path: the flow is validated at startup
// and snapshotted, so this endpoint only projects what the process already loaded.
func (h *v3Handler) flowDoc(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.flowResponse(h.flow))
}

func (h *v3Handler) flowResponse(flow platform.FlowConfig) v3FlowResponse {
	kinds := make([]v3FlowKind, 0, len(flow.Kinds)+len(platform.PlatformKinds()))
	for _, kind := range flow.Kinds {
		kinds = append(kinds, v3FlowKind{
			ID:       kind.ID,
			Name:     kind.Name,
			Label:    kind.LabelOrName(),
			Material: kind.Material,
			Platform: false,
		})
	}
	for _, kind := range platform.PlatformKinds() {
		kinds = append(kinds, v3FlowKind{
			ID:       kind.ID,
			Name:     kind.Name,
			Label:    kind.Label,
			Material: kind.Material,
			Platform: true,
		})
	}

	stages := make([]v3FlowStage, 0, len(flow.Stages))
	for _, stage := range flow.Stages {
		stages = append(stages, v3FlowStage{
			ID:      stage.ID,
			Name:    stage.Name,
			Label:   stage.LabelOrName(),
			Closing: stage.Closing,
			Kinds:   stage.KindNames,
		})
	}

	return v3FlowResponse{
		Default:     flow.Source == platform.BuiltinFlowSource,
		Source:      flow.Source,
		Scheme:      platform.FingerprintScheme,
		Fingerprint: flow.Fingerprint(),
		Kinds:       kinds,
		Stages:      stages,
	}
}
