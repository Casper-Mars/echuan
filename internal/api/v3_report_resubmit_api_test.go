package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appv3 "github.com/Casper-Mars/echuan/internal/app/v3"
	"github.com/Casper-Mars/echuan/internal/domain/enum"
	storev3 "github.com/Casper-Mars/echuan/internal/store/v3"
)

// This file is the HTTP face of the in_review resubmission contract (design v1.1
// §7.2): POST /v1/tasks/report with no lease_id on a card that is in_review
// answers 200 and appends a version, a lease on that same card answers 409
// lease_lost, and a missing lease on an in_progress card answers 400
// invalid_argument rather than a lease conflict.
//
// X-Actor is what makes a resubmission attributable: the card has no lease holder
// left, so the declared identity is the only trace. The body assertion here is
// therefore on the reported event's actor, not only on the answer.

// doWithActor sends one JSON request carrying the declared X-Actor header. The
// shared apiServer.do has no header parameter, and X-Actor is exactly what this
// file has to set.
func (a *apiServer) doWithActor(t *testing.T, method, path string, body any, actor string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.server.URL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if actor != "" {
		req.Header.Set(HeaderActor, actor)
	}
	resp, err := a.server.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	resp.Body.Close()
	return resp, payload
}

// actorChainServer re-serves the same services behind the middleware chain the
// binary builds (cmd/echuan). The shared harness router is the bare mux, and
// api.RequestID is where X-Actor is read into the request context — without it
// the declared actor never reaches a handler, which is exactly the wiring this
// file has to prove.
func actorChainServer(t *testing.T, a *apiServer) *apiServer {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	handler := Chain(
		NewRouterV3(logger, nil, nil, V3Services{
			Projects: a.projects, Tasks: a.tasks, Workers: a.workers, Materials: a.materials,
		}),
		Recover(logger),
		RequestID(),
		UnifiedErrors(),
	)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	wrapped := *a
	wrapped.server = server
	return &wrapped
}

// TestReportResubmitOnInReview is the §7.2 contract over the real router: a
// review-stage report needs no lease (200, one more version, the declared actor
// on the timeline) and refuses one (409 lease_lost, nothing appended).
func TestReportResubmitOnInReview(t *testing.T) {
	a := actorChainServer(t, newAPIServer(t))
	a.seedProduct(t, "APP")
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{
		"product_id": "APP", "name": "重交",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d (%s)", resp.StatusCode, payload)
	}
	project := decodeBody[v3ProjectResponse](t, payload)
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": project.ProjectID, "task_id": "t_req", "kind": "requirement", "title": "需求",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task = %d (%s)", resp.StatusCode, payload)
	}

	ctx := context.Background()
	first := createReviewMaterial(t, a, "m_v1")
	second := createReviewMaterial(t, a, "m_v2")
	third := createReviewMaterial(t, a, "m_v3")

	a.registerWorker(t, "w1")
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/claim", map[string]any{
		"worker_id": "w1", "kind": "requirement",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("claim = %d (%s)", resp.StatusCode, payload)
	}
	claimed := decodeBody[v3ClaimResponse](t, payload)
	if claimed.Task.LeaseID == nil {
		t.Fatal("claim returned no lease")
	}
	lease := *claimed.Task.LeaseID

	// A delivery without a lease on an in_progress card is a malformed request:
	// 400 invalid_argument naming lease_id, not a lease conflict.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": "t_req", "material_id": first,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("report without a lease on in_progress = %d (%s), want 400", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "invalid_argument" {
		t.Errorf("in_progress without a lease: code = %q, want invalid_argument", body.Code)
	} else if len(body.Details) != 1 || body.Details[0].Field != "lease_id" {
		t.Errorf("in_progress without a lease: details = %+v, want field lease_id", body.Details)
	}

	// The delivery itself, with the lease: the card reaches in_review.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": "t_req", "lease_id": lease, "material_id": first,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delivery = %d (%s)", resp.StatusCode, payload)
	}
	delivered := decodeBody[v3TaskResponse](t, payload)
	if delivered.Status != enum.InReview {
		t.Fatalf("status after the delivery = %s, want in_review", delivered.Status)
	}

	// The resubmission: no lease_id, X-Actor declared.
	resp, payload = a.doWithActor(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": "t_req", "material_id": second,
	}, "agent-resubmit")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resubmission = %d (%s), want 200", resp.StatusCode, payload)
	}
	resubmitted := decodeBody[v3TaskResponse](t, payload)
	if resubmitted.Status != enum.InReview {
		t.Errorf("status after the resubmission = %s, want in_review", resubmitted.Status)
	}
	if resubmitted.Attempt != delivered.Attempt {
		t.Errorf("attempt after the resubmission = %d, want %d", resubmitted.Attempt, delivered.Attempt)
	}
	if resubmitted.LeaseID != nil || resubmitted.WorkerID != nil {
		t.Errorf("lease = (%v, %v), want neither after a resubmission", resubmitted.LeaseID, resubmitted.WorkerID)
	}

	secondRow, err := storev3.GetMaterial(ctx, a.store.Read(), second)
	if err != nil {
		t.Fatalf("GetMaterial: %v", err)
	}
	latest, err := a.tasks.LatestOutput(ctx, "t_req")
	if err != nil {
		t.Fatalf("LatestOutput: %v", err)
	}
	if latest.MaterialID != secondRow.ID {
		t.Errorf("latest output = %d, want the resubmitted %d", latest.MaterialID, secondRow.ID)
	}

	// The timeline says what happened and who declared it.
	resp, payload = a.do(t, http.MethodGet, "/v1/tasks/events?task_id=t_req", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events = %d (%s)", resp.StatusCode, payload)
	}
	events := decodeBody[v3EventListResponse](t, payload)
	lastEvent := events.Items[len(events.Items)-1]
	if lastEvent.Event != enum.EventReported {
		t.Errorf("last event = %s, want reported", lastEvent.Event)
	}
	if lastEvent.Actor == nil || *lastEvent.Actor != "agent-resubmit" {
		t.Errorf("last event actor = %v, want agent-resubmit (the X-Actor of the request)", lastEvent.Actor)
	}
	if !strings.Contains(lastEvent.DetailJSON, `"resubmitted":true`) {
		t.Errorf("last event detail_json = %s, want resubmitted:true", lastEvent.DetailJSON)
	}
	if want := fmt.Sprintf(`"material_id":%d`, secondRow.ID); !strings.Contains(lastEvent.DetailJSON, want) {
		t.Errorf("last event detail_json = %s, want it to carry %s", lastEvent.DetailJSON, want)
	}

	// A lease on the in_review card is refused with the documented code, and the
	// refusal appends nothing (a third material proves it, not a repeated one).
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/report", map[string]any{
		"task_id": "t_req", "lease_id": lease, "material_id": third,
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("report with a lease on an in_review card = %d (%s), want 409", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "lease_lost" {
		t.Errorf("in_review with a lease: code = %q, want lease_lost", body.Code)
	} else if !strings.Contains(body.Message, "in_review") {
		t.Errorf("in_review with a lease: message = %q, want it to explain the in_review rule", body.Message)
	}
	latest, err = a.tasks.LatestOutput(ctx, "t_req")
	if err != nil {
		t.Fatalf("LatestOutput after the refusal: %v", err)
	}
	if latest.MaterialID != secondRow.ID {
		t.Errorf("latest output after the refusal = %d, want the untouched %d", latest.MaterialID, secondRow.ID)
	}
}

// createReviewMaterial seeds one material through the service and returns its
// business id, which is what the report body names.
func createReviewMaterial(t *testing.T, a *apiServer, materialID string) string {
	t.Helper()
	got, err := a.tasks.CreateMaterial(context.Background(), appv3.CreateMaterialRequest{
		MaterialID: materialID, Kind: enum.MaterialRequirement, Version: 1, Title: materialID,
		Sha256: "sha-" + materialID, Size: 1, Path: "/tmp/" + materialID, UploadedBy: "agent-1",
	})
	if err != nil {
		t.Fatalf("CreateMaterial %s: %v", materialID, err)
	}
	return got
}
