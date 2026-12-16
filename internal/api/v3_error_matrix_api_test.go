package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Casper-Mars/echuan/internal/domain/enum"
	"github.com/Casper-Mars/echuan/internal/platform"
)

// The §6 error-code matrix of the issue #229 design, row by row over the real
// router: every refusal is pinned as status + code + details[0].field, and every
// refusal is checked against the row counts so "nothing was written" is a fact
// and not a comment.
//
// Two rows of the matrix are deliberately pinned one notch weaker, because the
// implementation does not satisfy the matrix there (reported as defects, not
// silently relaxed):
//
//   - row 1 (product_id / name 缺失或空白): the matrix promises
//     details.field = product_id / name, the implementation answers 400
//     invalid_argument with an EMPTY details array and names the field in the
//     message only (internal/app/v3/project.go:107/110 uses invalid(), not
//     invalidField()). The status and the code are pinned here; the field is not,
//     so this file never claims "no details" is the documented behaviour.
//   - row 4 (tasks 条数超上限): the design itself does not implement a task-count
//     limit (§11 risk R4: "本方案不设硬上限，只受 1 MiB 请求体约束"), so only the
//     "tasks 不是数组" half of the row has a case.
//
// The three single-create regressions at the bottom exist to prove the other side
// of the contract: the combined request got its own statuses (§6 "两处与单建接口
// 不同"), and POST /v1/tasks and POST /v1/tasks/attach did not change with it.

// matrixWant is one row of the §6 matrix as it is asserted at the HTTP boundary.
type matrixWant struct {
	label string
	// status and code are the two columns the matrix fixes for every row.
	status int
	code   string
	// field is details[0].field; "" means the matrix documents no field for this
	// row (the "—" cells), so the answer's details are not pinned here.
	field string
	// reason lists substrings the message must carry (the matrix's "reason" text:
	// the usable kinds of the stage, the offending task id, ...).
	reason []string
}

// assertMatrixRefusal checks one answer against one matrixWant.
func assertMatrixRefusal(t *testing.T, resp *http.Response, payload []byte, want matrixWant) {
	t.Helper()
	if resp.StatusCode != want.status {
		t.Fatalf("%s: status = %d (%s), want %d", want.label, resp.StatusCode, payload, want.status)
	}
	body := decodeBody[ErrorBody](t, payload)
	if body.Code != want.code {
		t.Errorf("%s: code = %q, want %q", want.label, body.Code, want.code)
	}
	if want.field != "" {
		if len(body.Details) != 1 || body.Details[0].Field != want.field {
			t.Errorf("%s: details = %+v, want one entry with field=%s", want.label, body.Details, want.field)
		}
	}
	for _, text := range want.reason {
		if !strings.Contains(body.Message, text) {
			t.Errorf("%s: message = %q, want it to contain %q", want.label, body.Message, text)
		}
	}
}

// apiRowCounts is every table a create-project request can touch, so "什么都不
// 落库" can be asserted in one comparison.
type apiRowCounts struct {
	projects    int
	stages      int
	tasks       int
	attachments int
}

func snapshotAPIRows(t *testing.T, a *apiServer) apiRowCounts {
	t.Helper()
	return apiRowCounts{
		projects:    countRows(t, a, "SELECT COUNT(*) FROM projects"),
		stages:      countRows(t, a, "SELECT COUNT(*) FROM project_stages"),
		tasks:       countRows(t, a, "SELECT COUNT(*) FROM tasks"),
		attachments: countRows(t, a, "SELECT COUNT(*) FROM attachments"),
	}
}

func assertRowsUnchanged(t *testing.T, a *apiServer, before apiRowCounts) {
	t.Helper()
	if after := snapshotAPIRows(t, a); after != before {
		t.Errorf("row counts = %+v, want %+v (a refused request must leave no row behind)", after, before)
	}
}

// matrixServer runs the built-in default flow (intake[requirement] /
// solution[design, breakdown] / delivery[dev] — the shape the ACs of issue #229
// are written against) with the product the cases create projects on.
func matrixServer(t *testing.T) *apiServer {
	t.Helper()
	a := newAPIServerWithConfig(t, platform.DefaultConfig())
	a.seedProduct(t, "APP")
	return a
}

// TestCreateProjectTasksAC6PlatformKind is AC6 and row 6 of the matrix: a
// pre-filled task may not carry a platform kind, whichever spelling the client
// used (numeric id / Chinese label / english name). Every answer is 400
// platform_kind with details.field = tasks[i].kind, and no row is written.
func TestCreateProjectTasksAC6PlatformKind(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	cases := []struct {
		name  string
		kind  string
		label string
	}{
		{name: "numeric id 5", kind: "5", label: "编排(orchestrate)"},
		{name: "chinese label 结算", kind: "结算", label: "结算(settle)"},
		{name: "english name orchestrate", kind: "orchestrate", label: "编排(orchestrate)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, payload := createProjectWithTasks(t, a, map[string]any{
				"product_id": "APP", "name": "平台类型不能手工建",
				"tasks": []map[string]any{{"kind": tc.kind, "title": "手工平台卡"}},
			})
			assertMatrixRefusal(t, resp, payload, matrixWant{
				label:  "AC6 " + tc.name,
				status: http.StatusBadRequest,
				code:   "platform_kind",
				field:  "tasks[0].kind",
				reason: []string{tc.label, "平台任务类型"},
			})
		})
	}

	// AC6's second half: 按产品查项目数不变、任务表无新增.
	assertRowsUnchanged(t, a, before)
}

// TestCreateProjectTasksAC7KindNotInStage is AC7 and row 11 of the matrix on the
// default flow, whose opening stage only allows requirement: a design task is
// refused with 400 kind_not_in_stage naming tasks[0].kind, the reason lists the
// kinds the stage does accept, and neither the project nor a stage row is created.
func TestCreateProjectTasksAC7KindNotInStage(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "白名单不符",
		"tasks": []map[string]any{{"kind": "design", "title": "方案写早了"}},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC7 design on the opening stage",
		status: http.StatusBadRequest,
		code:   "kind_not_in_stage",
		field:  "tasks[0].kind",
		reason: []string{"方案(design)", "立项", "本阶段可用：需求(requirement)"},
	})

	// AC7: 项目与阶段行都没建 — and no task either.
	assertRowsUnchanged(t, a, before)
}

// TestCreateProjectTasksAC9TaskIDConflict is AC9 and row 14 of the matrix: a
// task_id that already exists in the library is a 409 conflict naming
// tasks[i].task_id; the pre-filled legal task of the same request is rolled back
// with it, and the existing task keeps its content and status.
func TestCreateProjectTasksAC9TaskIDConflict(t *testing.T) {
	a := matrixServer(t)

	// The taken id has to exist as a row before the combined request arrives.
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "先有的项目"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	owner := decodeBody[v3ProjectResponse](t, payload).ProjectID
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": owner, "kind": "requirement", "title": "已有任务", "task_id": "t_taken",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed task = %d (%s)", resp.StatusCode, payload)
	}
	resp, beforePayload := a.do(t, http.MethodGet, "/v1/tasks?id=t_taken", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get the existing task = %d (%s)", resp.StatusCode, beforePayload)
	}
	before := snapshotAPIRows(t, a)

	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "撞号",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "合法但会被回滚", "task_id": "t_new"},
			{"kind": "requirement", "title": "撞了", "task_id": "t_taken"},
		},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC9 task_id already taken",
		status: http.StatusConflict,
		code:   "conflict",
		// The matrix fixes no reason text for this row: the field is what tells the
		// client which entry to fix, so only status / code / field are pinned.
		field: "tasks[1].task_id",
	})

	// AC9: 请求整体回滚 — no project, stage row, task or attachment from the
	// request, including the legal task at tasks[0].
	assertRowsUnchanged(t, a, before)

	// AC9: 已有的那条任务内容和状态不变.
	resp, afterPayload := a.do(t, http.MethodGet, "/v1/tasks?id=t_taken", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get the existing task after the refusal = %d (%s)", resp.StatusCode, afterPayload)
	}
	if string(afterPayload) != string(beforePayload) {
		t.Errorf("t_taken changed:\n before = %s\n after  = %s", beforePayload, afterPayload)
	}
	if got := decodeBody[v3TaskResponse](t, afterPayload); got.Title != "已有任务" || got.ProjectID != owner {
		t.Errorf("t_taken = %+v, want it to stay in %s", got, owner)
	}
}

// TestCreateProjectTasksAC10DependsOnMissing is AC10 and row 10 of the matrix: a
// depends_on entry that names no task of the request and no task of the library
// is a 400 invalid_argument naming tasks[i].depends_on — and nothing is written.
func TestCreateProjectTasksAC10DependsOnMissing(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "依赖不存在",
		"tasks": []map[string]any{
			{"kind": "requirement", "title": "有依赖", "task_id": "t_dep", "depends_on": []string{"t_ghost"}},
		},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC10 depends_on names no task",
		status: http.StatusBadRequest,
		code:   "invalid_argument",
		field:  "tasks[0].depends_on",
		reason: []string{"t_ghost", "不存在"},
	})

	assertRowsUnchanged(t, a, before)
}

// TestCreateProjectTasksAC11AttachmentMaterialMissing is AC11 and row 12 of the
// matrix: the material of the second attachment does not exist, so the answer is
// 400 invalid_argument with details.field pointing at that exact attachment
// (tasks[0].attachments[1].material_id), and nothing is written.
func TestCreateProjectTasksAC11AttachmentMaterialMissing(t *testing.T) {
	a := matrixServer(t)

	// The first attachment names a real material: the refusal has to blame the
	// second one, not "an attachment".
	resp, payload := a.do(t, http.MethodPost, "/v1/materials", map[string]any{
		"kind": "requirement", "title": "需求正文", "body_md": "# 需求",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed material = %d (%s)", resp.StatusCode, payload)
	}
	material := decodeBody[v3MaterialResponse](t, payload)
	before := snapshotAPIRows(t, a)

	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "素材不存在",
		"tasks": []map[string]any{{
			"kind": "requirement", "title": "带附件", "task_id": "t_att",
			"attachments": []map[string]any{
				{"material_id": material.MaterialID, "role": "input"},
				{"material_id": "m_ghost", "role": "output"},
			},
		}},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC11 attachment material does not exist",
		status: http.StatusBadRequest,
		code:   "invalid_argument",
		field:  "tasks[0].attachments[1].material_id",
		reason: []string{"素材不存在", "m_ghost"},
	})

	assertRowsUnchanged(t, a, before)
}

// TestCreateProjectTasksAC14StartStageKindNotInStage is AC14 and row 11 again,
// this time on the third stage: a project that starts at delivery (whitelist only
// dev) may not pre-fill a requirement task, which belongs to the first stage. The
// answer is 400 kind_not_in_stage naming tasks[0].kind, the reason lists the third
// stage's usable kinds, and nothing is written.
func TestCreateProjectTasksAC14StartStageKindNotInStage(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "第三段塞需求任务", "start_stage": "delivery",
		"tasks": []map[string]any{{"kind": "requirement", "title": "第一段的类型"}},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC14 requirement on the delivery stage",
		status: http.StatusBadRequest,
		code:   "kind_not_in_stage",
		field:  "tasks[0].kind",
		reason: []string{"需求(requirement)", "实施", "本阶段可用：开发(dev)"},
	})

	assertRowsUnchanged(t, a, before)
}

// TestCreateProjectTasksAC18BodyTooLarge is AC18 and row 15 of the matrix: an
// oversized body — here a task description well above 1 MiB, not a value sitting
// on the cap — is 413 too_large with details.field = body, and the request never
// reaches the database.
func TestCreateProjectTasksAC18BodyTooLarge(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	// 1 MiB cap + 64 KiB of description: unambiguously over the limit, so the
	// case cannot pass by sitting on a boundary the decoder happens to accept.
	oversized := strings.Repeat("y", (1<<20)+(64<<10))
	resp, payload := createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "撑爆请求体",
		"tasks": []map[string]any{{"kind": "requirement", "title": "大描述", "description_md": oversized}},
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label:  "AC18 body over 1 MiB",
		status: http.StatusRequestEntityTooLarge,
		code:   "too_large",
		field:  "body",
		reason: []string{"too large"},
	})

	assertRowsUnchanged(t, a, before)
}

// TestErrorMatrixRowsWithoutACOwner pins the three matrix rows whose subject is
// the request envelope rather than a task: a missing / blank product_id or name,
// a product that does not exist, and a tasks member that is not an array. None of
// them is tied to a single AC of the requirement, which is why they live here
// instead of in an AC-named case.
func TestErrorMatrixRowsWithoutACOwner(t *testing.T) {
	a := matrixServer(t)
	before := snapshotAPIRows(t, a)

	t.Run("row 1 product_id missing", func(t *testing.T) {
		resp, payload := createProjectWithTasks(t, a, map[string]any{"name": "只有名字"})
		// Defect D1: the matrix row promises details.field = product_id, the
		// implementation answers with an empty details array and names the field in
		// the message only. The status and the code are the matrix's; the field is
		// left unpinned on purpose (asserting "no details" would turn the deviation
		// into an expectation).
		assertMatrixRefusal(t, resp, payload, matrixWant{
			label:  "row 1 product_id missing",
			status: http.StatusBadRequest,
			code:   "invalid_argument",
			reason: []string{"product_id"},
		})
	})
	t.Run("row 1 name blank", func(t *testing.T) {
		resp, payload := createProjectWithTasks(t, a, map[string]any{"product_id": "APP", "name": "   "})
		// Defect D1, same shape: details.field = name is not emitted today.
		assertMatrixRefusal(t, resp, payload, matrixWant{
			label:  "row 1 name blank",
			status: http.StatusBadRequest,
			code:   "invalid_argument",
			reason: []string{"name"},
		})
	})
	t.Run("row 3 product not found", func(t *testing.T) {
		resp, payload := createProjectWithTasks(t, a, map[string]any{"product_id": "NOPE", "name": "产品不存在"})
		assertMatrixRefusal(t, resp, payload, matrixWant{
			label:  "row 3 product not found",
			status: http.StatusNotFound,
			code:   "not_found",
			reason: []string{"NOPE"},
		})
	})
	t.Run("row 4 tasks is not an array", func(t *testing.T) {
		resp, payload := createProjectWithTasks(t, a, map[string]any{
			"product_id": "APP", "name": "tasks 类型错", "tasks": "not-an-array",
		})
		assertMatrixRefusal(t, resp, payload, matrixWant{
			label:  "row 4 tasks is not an array",
			status: http.StatusBadRequest,
			code:   "invalid_argument",
			field:  "tasks",
		})
	})

	assertRowsUnchanged(t, a, before)
}

// TestErrorMatrixCrossEndpointStatusDifference pins the two places where the
// design (§6, "两处与单建接口不同") deliberately answers the same code with a
// different status, with both sides asserted in the same card:
//
//	kind_not_in_stage  400 on POST /v1/projects, 409 on POST /v1/tasks
//	素材不存在          400 on POST /v1/projects, 404 on POST /v1/tasks/attach
//
// The codes are identical across the two endpoints on purpose; only the status
// differs, so a client that branches on the status has to handle both.
func TestErrorMatrixCrossEndpointStatusDifference(t *testing.T) {
	a := matrixServer(t)

	// A project whose open stage is intake: its whitelist is requirement only, so
	// a design card is refused by both endpoints.
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "跨端点"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "requirement", "title": "挂附件用的任务", "task_id": "t_attach",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed task = %d (%s)", resp.StatusCode, payload)
	}

	// kind_not_in_stage: the combined request is a 400 about the task field ...
	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "组合请求白名单不符",
		"tasks": []map[string]any{{"kind": "design", "title": "方案"}},
	})
	combined := decodeBody[ErrorBody](t, payload)
	if resp.StatusCode != http.StatusBadRequest || combined.Code != "kind_not_in_stage" {
		t.Fatalf("combined kind_not_in_stage = %d / %q (%s), want 400 / kind_not_in_stage", resp.StatusCode, combined.Code, payload)
	}
	if len(combined.Details) != 1 || combined.Details[0].Field != "tasks[0].kind" {
		t.Errorf("combined kind_not_in_stage details = %+v, want one entry with field=tasks[0].kind", combined.Details)
	}
	// ... while the single-create endpoint keeps 409 for the very same mistake.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "design", "title": "方案",
	})
	single := decodeBody[ErrorBody](t, payload)
	if resp.StatusCode != http.StatusConflict || single.Code != "kind_not_in_stage" {
		t.Fatalf("single kind_not_in_stage = %d / %q (%s), want 409 / kind_not_in_stage", resp.StatusCode, single.Code, payload)
	}
	if single.Details != nil && len(single.Details) != 0 {
		t.Errorf("single kind_not_in_stage details = %+v, want none (the existing 409 names no field)", single.Details)
	}

	// 素材不存在: 400 blamed on the attachment inside the combined request ...
	resp, payload = createProjectWithTasks(t, a, map[string]any{
		"product_id": "APP", "name": "组合请求素材不存在",
		"tasks": []map[string]any{{
			"kind": "requirement", "title": "带附件", "task_id": "t_cross",
			"attachments": []map[string]any{{"material_id": "m_ghost", "role": "input"}},
		}},
	})
	combined = decodeBody[ErrorBody](t, payload)
	if resp.StatusCode != http.StatusBadRequest || combined.Code != "invalid_argument" {
		t.Fatalf("combined material missing = %d / %q (%s), want 400 / invalid_argument", resp.StatusCode, combined.Code, payload)
	}
	if len(combined.Details) != 1 || combined.Details[0].Field != "tasks[0].attachments[0].material_id" {
		t.Errorf("combined material missing details = %+v, want field=tasks[0].attachments[0].material_id", combined.Details)
	}
	// ... while the single attach endpoint keeps 404 for the same missing material.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/attach", map[string]any{
		"task_id": "t_attach", "material_id": "m_ghost", "role": "input",
	})
	single = decodeBody[ErrorBody](t, payload)
	if resp.StatusCode != http.StatusNotFound || single.Code != "not_found" {
		t.Fatalf("single attach material missing = %d / %q (%s), want 404 / not_found", resp.StatusCode, single.Code, payload)
	}
}

// TestSingleCreateRegressionKindNotInStage is one of the three regression pins of
// the card: the single-create endpoint still answers 409 kind_not_in_stage for a
// kind outside the open stage's whitelist. #229 changed only the combined request;
// this must not have moved.
func TestSingleCreateRegressionKindNotInStage(t *testing.T) {
	a := matrixServer(t)
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "单建回归"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "dev", "title": "开发卡落在立项段",
	})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("single create kind outside the whitelist = %d (%s), want 409", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "kind_not_in_stage" {
		t.Errorf("code = %q, want kind_not_in_stage", body.Code)
	}
}

// TestSingleCreateRegressionMaterialMissing is the second regression pin:
// POST /v1/tasks/attach still answers 404 not_found when the material does not
// exist — the combined request answers 400 for the same condition (see
// TestErrorMatrixCrossEndpointStatusDifference), and neither may drift.
func TestSingleCreateRegressionMaterialMissing(t *testing.T) {
	a := matrixServer(t)
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "单建回归"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
		"project_id": projectID, "kind": "requirement", "title": "挂附件", "task_id": "t_single_att",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed task = %d (%s)", resp.StatusCode, payload)
	}

	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/attach", map[string]any{
		"task_id": "t_single_att", "material_id": "m_ghost", "role": "input",
	})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("single attach with a missing material = %d (%s), want 404", resp.StatusCode, payload)
	}
	if body := decodeBody[ErrorBody](t, payload); body.Code != "not_found" {
		t.Errorf("code = %q, want not_found", body.Code)
	}
}

// TestSingleCreateRegressionPlatformKind is the third regression pin: a hand-made
// platform card is still 400 platform_kind on POST /v1/tasks, whichever spelling
// is used.
func TestSingleCreateRegressionPlatformKind(t *testing.T) {
	a := matrixServer(t)
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "单建回归"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	for _, kind := range []string{"orchestrate", "5", "结算"} {
		t.Run(kind, func(t *testing.T) {
			resp, payload := a.do(t, http.MethodPost, "/v1/tasks", map[string]any{
				"project_id": projectID, "kind": kind, "title": "手工平台卡",
			})
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("single create %s = %d (%s), want 400", kind, resp.StatusCode, payload)
			}
			if body := decodeBody[ErrorBody](t, payload); body.Code != "platform_kind" {
				t.Errorf("code = %q, want platform_kind", body.Code)
			}
		})
	}
}

// TestDecideApproveVersionGuardMatrix pins the two rows the issue #297 §7.3
// decide matrix adds, on the wire: approving a card that has output without
// material_id is a 400 invalid_argument carrying details.field=material_id, and
// approving a version that is no longer the current output is a 409
// invalid_version naming the current one. Both refusals leave the card in review
// and write no decision row; refreshing to the current version then approves and
// records exactly that version.
func TestDecideApproveVersionGuardMatrix(t *testing.T) {
	cfg := platform.DefaultConfig()
	// The switch is off so the approve below is only about the version guard; an
	// automatic settlement dispatch would add rows this matrix row does not ask
	// about.
	cfg.StageAutoSettle = false
	a := newAPIServerWithConfig(t, cfg)
	a.seedProduct(t, "APP")
	resp, payload := a.do(t, http.MethodPost, "/v1/projects", map[string]any{"product_id": "APP", "name": "评审版本守卫"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("seed project = %d (%s)", resp.StatusCode, payload)
	}
	projectID := decodeBody[v3ProjectResponse](t, payload).ProjectID

	addBusinessCard(t, a, projectID, "requirement", "评审版本守卫")
	heartbeat(t, a, "w_biz", "requirement")
	card := claimCard(t, a, "w_biz", "requirement")
	v1 := deliverMaterial(t, a, "# 交付 v1")
	if r, p := reportCard(t, a, card.TaskID, card.LeaseID, v1); r.StatusCode != http.StatusOK {
		t.Fatalf("report = %d (%s)", r.StatusCode, p)
	}

	// Row 1: the card has output and the approval names no version.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "decided_by": "zhang",
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label: "approve missing material_id", status: http.StatusBadRequest,
		code: "invalid_argument", field: "material_id", reason: []string{v1},
	})
	if got := cardOf(t, a, card.TaskID).Status; got != enum.InReview {
		t.Errorf("status after the missing-field refusal = %s, want in_review", got)
	}

	// A newer output replaces the one the reviewer read.
	v2 := deliverMaterial(t, a, "# 交付 v2")
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/attach", map[string]any{
		"task_id": card.TaskID, "material_id": v2, "role": "output",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("attach v2 as output = %d (%s)", resp.StatusCode, payload)
	}

	// Row 2: the approval names the version that is no longer current.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": v1, "decided_by": "zhang",
	})
	assertMatrixRefusal(t, resp, payload, matrixWant{
		label: "approve stale material_id", status: http.StatusConflict,
		code: "invalid_version", reason: []string{v2},
	})
	if got := cardOf(t, a, card.TaskID).Status; got != enum.InReview {
		t.Errorf("status after the stale refusal = %s, want in_review", got)
	}
	if n := countRows(t, a, "SELECT COUNT(*) FROM gate_decisions WHERE task_id = ?", card.TaskID); n != 0 {
		t.Errorf("gate_decisions after the two refusals = %d, want 0", n)
	}

	// Refreshed to the current version the very same approval goes through, and
	// the recorded material is that version.
	resp, payload = a.do(t, http.MethodPost, "/v1/tasks/decide", map[string]any{
		"task_id": card.TaskID, "decision": "approve", "material_id": v2, "decided_by": "zhang",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve the current version = %d (%s), want 200", resp.StatusCode, payload)
	}
	if got := decodeBody[v3TaskResponse](t, payload).Status; got != enum.Done {
		t.Errorf("status after the approval = %s, want done", got)
	}
	if n := countRows(t, a, "SELECT COUNT(*) FROM gate_decisions gd JOIN materials m ON m.id = gd.material_id WHERE gd.task_id = ? AND m.material_id = ?", card.TaskID, v2); n != 1 {
		t.Errorf("decisions recording %s = %d, want 1", v2, n)
	}
}
