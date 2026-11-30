package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// flowConfigYAML is the configured-flow fixture: the documented sample plus one
// extra business kind (id 7, safety_review) with a stage of its own. The extra kind
// proves that the two segments are read from the file, not from the built-in
// default, and that a configured id above 6 still works.
const flowConfigYAML = `flow:
  kinds:
    - { id: 1, name: requirement, label: 需求, material: requirement }
    - { id: 2, name: design, label: 方案, material: design }
    - { id: 3, name: breakdown, label: 拆解, material: plan }
    - { id: 4, name: dev, label: 开发, material: report }
    - { id: 7, name: safety_review, label: 安全评审, material: report }
  stages:
    - { id: 1, name: intake, label: 立项, kinds: [safety_review, dev] }
    - { id: 2, name: solution, label: 方案, kinds: [requirement, design] }
    - { id: 3, name: delivery, label: 实施, kinds: [breakdown], closing: true }
`

// newAPIServerWithFlow builds the router from a flow parsed by the real startup
// path, and returns the config path so a test can compare GET /v1/flow's source
// with it.
func newAPIServerWithFlow(t *testing.T, body string) (*apiServer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "echuan.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := platform.Load(path)
	if err != nil {
		t.Fatalf("platform.Load: %v", err)
	}
	return newAPIServerWithConfig(t, cfg), path
}

// newAPIServerWithFlowServer is the flow-configured server plus the config body
// this file always uses.
func newAPIServerWithFlowServer(t *testing.T) *apiServer {
	t.Helper()
	server, _ := newAPIServerWithFlow(t, flowConfigYAML)
	return server
}

// TestFlowEndpointServesBothSegments is the scheme-3 wire contract (§6.2): GET
// /v1/flow answers kinds[] and stages[], the platform task types appear in
// kinds[] with platform: true, and a stage whitelist only ever contains business
// kind names.
func TestFlowEndpointServesBothSegments(t *testing.T) {
	a, path := newAPIServerWithFlow(t, flowConfigYAML)

	resp, payload := a.do(t, http.MethodGet, "/v1/flow", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/flow = %d (%s)", resp.StatusCode, payload)
	}
	flow := decodeBody[v3FlowResponse](t, payload)

	if flow.Default {
		t.Error("default = true, want false for a configured flow")
	}
	if flow.Source != path {
		t.Errorf("source = %q, want %q", flow.Source, path)
	}
	if flow.Scheme != 3 {
		t.Errorf("scheme = %d, want 3", flow.Scheme)
	}
	if len(flow.Fingerprint) != 12 {
		t.Errorf("fingerprint = %q, want 12 characters", flow.Fingerprint)
	}

	// kinds[]: the five configured business kinds, then the two platform types.
	if len(flow.Kinds) != 7 {
		t.Fatalf("kinds = %d (%+v), want 5 business + 2 platform", len(flow.Kinds), flow.Kinds)
	}
	business := flow.Kinds[:5]
	wantBusiness := []struct {
		id       int
		name     string
		label    string
		material string
	}{
		{1, "requirement", "需求", "requirement"},
		{2, "design", "方案", "design"},
		{3, "breakdown", "拆解", "plan"},
		{4, "dev", "开发", "report"},
		{7, "safety_review", "安全评审", "report"},
	}
	for i, want := range wantBusiness {
		got := business[i]
		if got.ID != want.id || got.Name != want.name || got.Label != want.label || got.Material != want.material {
			t.Errorf("kinds[%d] = %+v, want %+v", i, got, want)
		}
		if got.Platform {
			t.Errorf("business kind %q is marked platform: true", got.Name)
		}
	}
	platformKinds := flow.Kinds[5:]
	wantPlatform := []struct {
		id       int
		name     string
		label    string
		material string
	}{
		{5, "orchestrate", "编排", "report"},
		{6, "settle", "结算", "report"},
	}
	for i, want := range wantPlatform {
		got := platformKinds[i]
		if got.ID != want.id || got.Name != want.name || got.Label != want.label || got.Material != want.material {
			t.Errorf("platform kind %d = %+v, want %+v", i, got, want)
		}
		if !got.Platform {
			t.Errorf("platform kind %q is not marked platform: true", got.Name)
		}
	}

	// stages[]: in configured order, with the business whitelist only.
	if len(flow.Stages) != 3 {
		t.Fatalf("stages = %d, want 3", len(flow.Stages))
	}
	wantStages := []struct {
		name    string
		label   string
		kinds   string
		closing bool
	}{
		{"intake", "立项", "safety_review,dev", false},
		{"solution", "方案", "requirement,design", false},
		{"delivery", "实施", "breakdown", true},
	}
	for i, want := range wantStages {
		got := flow.Stages[i]
		if got.Name != want.name || got.Label != want.label || got.Closing != want.closing {
			t.Errorf("stages[%d] = %+v, want %+v", i, got, want)
		}
		if gotKinds := strings.Join(got.Kinds, ","); gotKinds != want.kinds {
			t.Errorf("stages[%d] kinds = %q, want %q", i, gotKinds, want.kinds)
		}
		for _, name := range got.Kinds {
			if name == "orchestrate" || name == "settle" {
				t.Errorf("stage %q whitelist contains the platform kind %q", got.Name, name)
			}
		}
	}

	// The wire shape itself: no v2 key survived anywhere in the payload.
	var raw map[string]any
	if err := json.Unmarshal(payload, &raw); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	for _, gone := range []string{"auto", "task", "derive", "open_cards", "title"} {
		if _, ok := raw[gone]; ok {
			t.Errorf("payload still carries the removed key %q", gone)
		}
	}
}

// TestDefaultFlowEndpoint serves the built-in flow when the configuration has no
// flow section, and marks it as the default (the web picker's fallback).
func TestDefaultFlowEndpoint(t *testing.T) {
	// The built-in default flow, not the harness flow: this test is about the
	// configuration fallback.
	a := newAPIServerWithConfig(t, platform.DefaultConfig())
	resp, payload := a.do(t, http.MethodGet, "/v1/flow", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/flow = %d (%s)", resp.StatusCode, payload)
	}
	flow := decodeBody[v3FlowResponse](t, payload)
	if !flow.Default || flow.Source != platform.BuiltinFlowSource {
		t.Errorf("default=%t source=%q, want the built-in default", flow.Default, flow.Source)
	}

	names := make([]string, 0, len(flow.Stages))
	for _, stage := range flow.Stages {
		names = append(names, stage.Name)
	}
	if strings.Join(names, ",") != "intake,solution,delivery" {
		t.Errorf("stage names = %v, want the built-in three stages", names)
	}

	kindNames := make([]string, 0, len(flow.Kinds))
	platformMarked := make(map[string]bool, len(flow.Kinds))
	for _, kind := range flow.Kinds {
		kindNames = append(kindNames, kind.Name)
		platformMarked[kind.Name] = kind.Platform
	}
	if strings.Join(kindNames, ",") != "requirement,design,breakdown,dev,orchestrate,settle" {
		t.Errorf("kind names = %v, want the four built-in kinds plus the two platform types", kindNames)
	}
	if !platformMarked["orchestrate"] || !platformMarked["settle"] {
		t.Errorf("platform flags = %v, want orchestrate and settle marked", platformMarked)
	}
	if platformMarked["requirement"] || platformMarked["dev"] {
		t.Errorf("platform flags = %v, a business kind is marked platform", platformMarked)
	}
}

// TestCreateTaskByKindSpelling covers the three accepted spellings and the
// outbound kind projection: name, label and numeric id all land on the same kind
// id, and the response carries kind/kind_id/kind_label/material_kind.
func TestCreateTaskByKindSpelling(t *testing.T) {
	a := newAPIServerWithFlowServer(t)
	a.seedProduct(t, "APP")
	_, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p"})
	project := decodeBody[v3ProjectResponse](t, payload)

	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project.ProjectID, "kind": "safety_review", "title": "安全评审任务",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create by name = %d (%s)", resp.StatusCode, payload)
	}
	byName := decodeBody[v3TaskResponse](t, payload)
	if byName.Kind != "safety_review" || byName.KindID != 7 || byName.KindLabel != "安全评审" || byName.MaterialKind != "report" {
		t.Errorf("create by name = kind=%q kind_id=%d kind_label=%q material_kind=%q",
			byName.Kind, byName.KindID, byName.KindLabel, byName.MaterialKind)
	}

	_, payload = a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p2"})
	project2 := decodeBody[v3ProjectResponse](t, payload)
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project2.ProjectID, "kind": "安全评审", "title": "按显示名建任务",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create by label = %d (%s)", resp.StatusCode, payload)
	}
	byLabel := decodeBody[v3TaskResponse](t, payload)
	if byLabel.Kind != "safety_review" || byLabel.KindID != 7 {
		t.Errorf("create by label = kind=%q kind_id=%d, want safety_review/7", byLabel.Kind, byLabel.KindID)
	}

	_, payload = a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p3"})
	project3 := decodeBody[v3ProjectResponse](t, payload)
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project3.ProjectID, "kind": "4", "title": "按数字 id 建任务",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create by id = %d (%s)", resp.StatusCode, payload)
	}
	byID := decodeBody[v3TaskResponse](t, payload)
	if byID.Kind != "dev" || byID.KindID != 4 {
		t.Errorf("create by id = kind=%q kind_id=%d, want dev/4", byID.Kind, byID.KindID)
	}
}

// TestUnknownKindListsBusinessKindsOnly covers the 400 of the kind resolver: a
// spelling the flow does not know answers with the configured business kinds, and
// the platform task types are deliberately absent from that list (a client may not
// create them).
func TestUnknownKindListsBusinessKindsOnly(t *testing.T) {
	a := newAPIServerWithFlowServer(t)
	a.seedProduct(t, "APP")
	_, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p"})
	project := decodeBody[v3ProjectResponse](t, payload)

	resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project.ProjectID, "kind": "safety_review!", "title": "x",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown kind = %d (%s)", resp.StatusCode, payload)
	}
	body := decodeBody[ErrorBody](t, payload)
	if len(body.Details) == 0 || body.Details[0].Field != "kind" {
		t.Fatalf("details = %+v, want field kind", body.Details)
	}
	for _, want := range []string{"requirement(需求)", "safety_review(安全评审)"} {
		if !strings.Contains(string(payload), want) {
			t.Errorf("error body does not list %q: %s", want, payload)
		}
	}
	for _, unwanted := range []string{"orchestrate", "编排", "settle", "结算"} {
		if strings.Contains(string(payload), unwanted) {
			t.Errorf("error body offers the platform kind %q: %s", unwanted, payload)
		}
	}
}

// TestPlatformKindNameResolvesOnTheWire covers the other half of ResolveKind: a
// heartbeat and a claim written with "orchestrate" resolve to id 5 instead of
// failing as "not in the flow". No task of that kind exists yet (creating one is
// the stage-gate card), so the claim answers 204.
func TestPlatformKindNameResolvesOnTheWire(t *testing.T) {
	a := newAPIServerWithFlowServer(t)
	a.seedProduct(t, "APP")

	resp, payload := a.do(t, http.MethodPost, "/v1/workers/heartbeat", map[string]any{
		"worker_id": "w_orch", "kinds": []string{"orchestrate", "settle"},
	})
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("heartbeat = %d (%s)", resp.StatusCode, payload)
	}

	for _, name := range []string{"orchestrate", "编排", "5"} {
		resp, payload = a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
			"worker_id": "w_orch", "kind": name,
		})
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("claim %q = %d (%s), want 204 (kind resolved, no task waiting)", name, resp.StatusCode, payload)
		}
	}
}

// TestPlatformTaskRendersItsOwnName covers the outbound projection of a platform
// task: kind 5 renders as orchestrate/编排 with material report, not as kind(5).
func TestPlatformTaskRendersItsOwnName(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	_, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p"})
	project := decodeBody[v3ProjectResponse](t, payload)

	// Written through the store: the platform creates these tasks, not a client.
	if _, err := storev3.CreateTask(context.Background(), a.store, storev3.CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_orch", Kind: enum.Orchestrate,
		Title: "阶段编排：立项", MaxAttempts: 3, Now: "2026-11-18T00:00:00.000Z",
	}); err != nil {
		t.Fatalf("seed platform task: %v", err)
	}

	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?id=t_orch", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task = %d (%s)", resp.StatusCode, payload)
	}
	task := decodeBody[v3TaskResponse](t, payload)
	if task.Kind != "orchestrate" || task.KindLabel != "编排" || task.KindID != 5 || task.MaterialKind != "report" {
		t.Errorf("platform task = kind=%q kind_label=%q kind_id=%d material_kind=%q",
			task.Kind, task.KindLabel, task.KindID, task.MaterialKind)
	}
}

// TestUnknownKindRendersAsNumber covers the history rule: a task whose kind the
// configuration no longer has still lists, as kind(<id>).
func TestUnknownKindRendersAsNumber(t *testing.T) {
	a := newAPIServer(t)
	a.seedProduct(t, "APP")
	_, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "p"})
	project := decodeBody[v3ProjectResponse](t, payload)

	// Written through the store: the HTTP create path refuses kinds the flow does
	// not know, which is exactly why such a row can only be history.
	if _, err := storev3.CreateTask(context.Background(), a.store, storev3.CreateTaskInput{
		ProjectID: project.ProjectID, TaskID: "t_legacy", Kind: enum.TaskKind(9),
		Title: "历史任务", MaxAttempts: 3, Now: "2026-11-18T00:00:00.000Z",
	}); err != nil {
		t.Fatalf("seed task: %v", err)
	}

	resp, payload := a.do(t, http.MethodGet, "/v1/tasks?id=t_legacy", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task = %d (%s)", resp.StatusCode, payload)
	}
	task := decodeBody[v3TaskResponse](t, payload)
	if task.Kind != "kind(9)" || task.KindLabel != "kind(9)" || task.KindID != 9 || task.MaterialKind != "" {
		t.Errorf("legacy task = kind=%q kind_label=%q kind_id=%d material_kind=%q",
			task.Kind, task.KindLabel, task.KindID, task.MaterialKind)
	}
}
