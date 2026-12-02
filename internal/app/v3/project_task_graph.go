package v3

// Issue #229, stage-B work of the combined create-project request (§3 A / §4 of
// the design): the request-local dependency graph of a pre-filled task list. Two
// things live here — the §4 reference rules (which depends_on entry is legal) and
// the stable topological order the tasks are inserted in — and both are pure.
//
// "Pure" is a requirement of the split, not an accident: the input is a normalised
// task list (validateProjectTasks) plus the task ids that already exist in the
// task table (resolved by the caller with read-only lookups), and there is no
// query, no transaction and no store call in this file. The card that persists the
// tasks therefore resolves the very same order inside its transaction, on the same
// two inputs, instead of recomputing a second one that could drift.

import (
	"sort"
	"strings"
)

// orderProjectTasks returns the pre-filled tasks in their insertion order (§4,
// AC12): a stable layered topological order of the request-local dependency
// graph, so a list that names B before A while B depends on A is accepted and A
// is inserted first.
//
// The rules — every violation is a 400 invalid_argument whose details.field is
// tasks[i].depends_on of the offending task (the real index of the request):
//
//   - depends_on may name a task_id the caller wrote out in this request, or a
//     task_id that already exists in the task table. The table match is by
//     task_id across the whole table, not by project: this card deliberately does
//     not tighten cross-project dependencies (§11 R3).
//   - It may not name a generated id: the caller never learns it, so a dependency
//     on one is indistinguishable from a typo. Generated ids are therefore left
//     out of the set a request may reference (TaskIDGenerated).
//   - It may not name itself (self reference), the same id twice, or an empty
//     string.
//   - The graph may not contain a cycle. A -> B -> A (or longer) is reported with
//     the cycle path in the message, so a client can see what to break.
//
// existingTaskIDs is the set the caller resolved from the task table; it holds
// the ids that were found and simply lacks the ones that were not. It also fixes
// the layering: a dependency on an existing task imposes no order inside this
// request (that task is already there), so it never moves a pre-filled task to a
// later layer.
func orderProjectTasks(tasks []CreateProjectTask, existingTaskIDs map[string]struct{}) ([]CreateProjectTask, error) {
	// requestID maps every id the caller wrote out onto its position. Generated
	// ids are absent on purpose (§4): nothing may reference what nobody can know.
	requestID := make(map[string]int, len(tasks))
	for i, task := range tasks {
		if task.TaskIDGenerated {
			continue
		}
		requestID[task.TaskID] = i
	}

	// deps[i] holds the positions this task waits for inside this request. A
	// dependency on an existing task has no position, so it is not an edge.
	deps := make([][]int, len(tasks))
	for i, task := range tasks {
		seen := make(map[string]struct{}, len(task.DependsOn))
		for _, dep := range task.DependsOn {
			if strings.TrimSpace(dep) == "" {
				return nil, invalidField(projectTaskField(i, "depends_on"),
					"depends_on 含空字符串：每个依赖都必须是本请求里写出的 task_id 或库里已有的任务号")
			}
			if dep == task.TaskID {
				return nil, invalidField(projectTaskField(i, "depends_on"),
					"depends_on 引用了任务自己（%q）：任务不能依赖自己", dep)
			}
			if _, dup := seen[dep]; dup {
				return nil, invalidField(projectTaskField(i, "depends_on"),
					"depends_on 重复列出任务 %q：同一任务的依赖里每个 id 只能出现一次", dep)
			}
			seen[dep] = struct{}{}
			if target, ok := requestID[dep]; ok {
				deps[i] = append(deps[i], target)
				continue
			}
			if _, ok := existingTaskIDs[dep]; ok {
				continue
			}
			return nil, invalidField(projectTaskField(i, "depends_on"),
				"depends_on 引用了不存在的任务 %q：每个依赖都必须是本请求里写出的 task_id 或库里已有的任务号", dep)
		}
	}

	depth, err := projectTaskDepths(tasks, deps)
	if err != nil {
		return nil, err
	}

	// The order is the layer of a task (first) and its request position (second):
	// a dependency always sits in a strictly earlier layer, so the result is a
	// topological order, and tasks of one layer keep the order they were sent in.
	// The same input always yields exactly the same sequence — no map iteration,
	// no time, no randomness (§4 "stable", AC12).
	order := make([]int, len(tasks))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		x, y := order[a], order[b]
		if depth[x] != depth[y] {
			return depth[x] < depth[y]
		}
		return x < y
	})

	ordered := make([]CreateProjectTask, 0, len(tasks))
	for _, i := range order {
		ordered = append(ordered, tasks[i])
	}
	return ordered, nil
}

// projectTaskDepths computes the layer of every task by walking its in-request
// dependencies (longest chain, so a task always sits strictly after everything it
// waits for). The walk is also the cycle detector: an id that is revisited while
// it is still on the current chain closes a cycle, and the answer is the 400 of
// §4 with the cycle path spelled out.
func projectTaskDepths(tasks []CreateProjectTask, deps [][]int) ([]int, error) {
	// color marks the walk state of a task; the zero value means "not reached
	// yet", so a task still on the current chain is exactly what closes a cycle.
	const (
		onChain uint8 = iota + 1
		done
	)
	color := make([]uint8, len(tasks))
	depth := make([]int, len(tasks))
	// chain is the path the walk is currently on, so a back edge can be cut down
	// to exactly the nodes of the cycle.
	chain := make([]int, 0, len(tasks))

	var walk func(i int) error
	walk = func(i int) error {
		switch color[i] {
		case done:
			return nil
		case onChain:
			start := 0
			for start < len(chain) && chain[start] != i {
				start++
			}
			path := make([]string, 0, len(chain)-start+1)
			for _, node := range chain[start:] {
				path = append(path, tasks[node].TaskID)
			}
			// The cycle is reported on its first node in the chain — a task the
			// client can actually act on, never on some task that only waits on it.
			path = append(path, tasks[i].TaskID)
			return invalidField(projectTaskField(chain[start], "depends_on"),
				"depends_on 存在循环依赖：%s（箭头指向被依赖的任务）", strings.Join(path, " → "))
		}

		color[i] = onChain
		chain = append(chain, i)
		for _, dep := range deps[i] {
			if err := walk(dep); err != nil {
				return err
			}
			// A dependency is always one layer below its dependent.
			if depth[dep]+1 > depth[i] {
				depth[i] = depth[dep] + 1
			}
		}
		chain = chain[:len(chain)-1]
		color[i] = done
		return nil
	}

	for i := range tasks {
		if err := walk(i); err != nil {
			return nil, err
		}
	}
	return depth, nil
}
