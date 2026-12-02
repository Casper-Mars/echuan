// 段位 × 状态矩阵门禁 —— issue #228 方案 §10 第 1 条 / §附 12 条断言
//
// 做什么：直接 import web/src/lib/stage.ts（Node 原生类型擦除，不复制函数体、不打包、不引入新依赖），
//   按「3 段 / 从第 2 段起步的 2 段 / 单段 / 段位未知」四种项目形态 × 阶段状态跑
//   stageSegments + stageActions + noteText，逐条断言段位、动词、回退渲染开关、ok 原因与 busy 原因。
//
// 为什么是断言而不是截图：段位判定（首段不出回退、末段换「完成」）是长期回归面——
//   单段项目与「从中间起步」的项目一旦被改成「条目数」或写死 3 段就会静默判错（方案 §11 R2/R3），
//   人眼矩阵看不出来。这里把 PRD §4.1 的状态矩阵变成可执行断言并串进 `make web`。
//
// 用法：
//   node web/scripts/stage-actions-matrix.mjs        # 退出码 0 = 12 条断言全过
//
// 退出码：
//   0 通过（逐条打印 OK）
//   1 有断言不成立（打印用例名、期望与实际）
//   2 环境/实现错误（stage.ts 缺导出、import 失败）

import { pathToFileURL, fileURLToPath } from 'node:url'
import { dirname, join, relative } from 'node:path'

const WEB_DIR = dirname(dirname(fileURLToPath(import.meta.url)))
const STAGE_LIB = join(WEB_DIR, 'src', 'lib', 'stage.ts')

let lib
try {
  lib = await import(pathToFileURL(STAGE_LIB).href)
} catch (error) {
  console.error(`[stage-matrix] 错误：无法 import ${relative(WEB_DIR, STAGE_LIB)}：${error.message}`)
  process.exit(2)
}

const { stageSegments, stageActions, noteText } = lib
for (const [name, fn] of [
  ['stageSegments', stageSegments],
  ['stageActions', stageActions],
  ['noteText', noteText],
]) {
  if (typeof fn !== 'function') {
    console.error(`[stage-matrix] 错误：web/src/lib/stage.ts 没有导出 ${name}`)
    process.exit(2)
  }
}

// —— 夹具：只造派生需要的字段（ordinal / status / notes / settled_at），不碰网络与时间 ————————

/** 造一条阶段行；默认 open + 已结算（ok 态），用例按需覆盖 */
const stage = (ordinal, status = 'open', extra = {}) => ({
  stage_id: 'ps_' + ordinal,
  key: 'k' + ordinal,
  label: 'S' + ordinal,
  ordinal,
  status,
  settled_at: status === 'open' ? '2026-12-02T00:00:00Z' : undefined,
  open_tasks: 0,
  done_tasks: 0,
  notes: [],
  ...extra,
})

/** 3 段项目：第 1..3 段都有行 */
const THREE = [stage(1), stage(2), stage(3)]
/** 从第 2 段起步的 2 段项目：只物化 rows 2..3，配置总数仍是 3 */
const START_AT_TWO = [stage(2), stage(3)]
/** 单段项目：唯一一段既是首段也是末段 */
const SINGLE = [stage(1)]

const IDENTITY = 'zhang'

/** 跑一次派生：stages/stageTotal 之外的输入都走「正常可点」基线 */
const act = (s, { stages = THREE, stageTotal = 3, ...input } = {}) =>
  stageActions(s, { openTasks: [], settling: false, identity: IDENTITY, stages, stageTotal, ...input })

// —— 断言收口：一条用例一次比对全部期望字段，失败打印用例名 + 逐项差异 ————————————————————

let failed = 0
let total = 0

function check(name, got, want) {
  total += 1
  const diffs = Object.entries(want).filter(([key, expected]) => got[key] !== expected)
  if (diffs.length === 0) {
    console.log(`OK   ${name}`)
    return
  }
  failed += 1
  console.log(`FAIL ${name}`)
  for (const [key, expected] of diffs) {
    console.log(`     期望 ${key} = ${JSON.stringify(expected)}，实际 ${JSON.stringify(got[key])}`)
  }
}

// —— 断言 0：段位判定本身（§5 判定表；降级口径「判不准就 null」）——————————————————————

check('段位 · 3 段项目 → first=1 last=3', stageSegments(THREE, 3), { first: 1, last: 3 })
check('段位 · 从第 2 段起步（rows 2..3, stage_total=3）→ first=2 last=3', stageSegments(START_AT_TWO, 3), { first: 2, last: 3 })
check('段位 · 单段项目 → first=1 last=1', stageSegments(SINGLE, 1), { first: 1, last: 1 })
check('段位 · 列表为空 → 未知（全 null）', stageSegments([], 3), { first: null, last: null })
check('段位 · stage_total=0 → 末段未知', stageSegments(THREE, 0), { first: 1, last: null })
check('段位 · 最大 ordinal ≠ stage_total → 末段未知（列表滞后不猜）', stageSegments(THREE, 5), { first: 1, last: null })

// —— §附 12 条断言 ——

// 1. 3 段项目：第 1 段 open → isFirst、!isLast、动词「推进」、不渲染回退
check('① 3 段 · 第 1 段 open', act(THREE[0]), {
  isFirst: true,
  isLast: false,
  advanceLabel: '推进',
  showRollback: false,
  canAdvance: true,
})

// 2. 3 段项目：第 2 段 open → 中间段一字不改：动词「推进」、渲染回退
check('② 3 段 · 第 2 段 open（中间段不变）', act(THREE[1]), {
  isFirst: false,
  isLast: false,
  advanceLabel: '推进',
  showRollback: true,
})

// 3. 3 段项目：第 3 段 open → isLast、动词「完成」、渲染回退
check('③ 3 段 · 第 3 段 open', act(THREE[2]), {
  isFirst: false,
  isLast: true,
  advanceLabel: '完成',
  showRollback: true,
  canAdvance: true,
})

// 4. 3 段项目：第 3 段 done → isLast、渲染回退（回退目标 = 自身）
check('④ 3 段 · 第 3 段 done', act(stage(3, 'done'), { stages: [stage(1, 'done'), stage(2, 'done'), stage(3, 'done')] }), {
  isFirst: false,
  isLast: true,
  advanceLabel: '完成',
  showRollback: true,
})

// 5. 3 段项目：第 1 段 done → isFirst、渲染回退（首段 done 的回退保留）
check('⑤ 3 段 · 第 1 段 done', act(stage(1, 'done'), { stages: [stage(1, 'done'), stage(2, 'pending'), stage(3, 'pending')] }), {
  isFirst: true,
  isLast: false,
  showRollback: true,
})

// 6. 3 段项目：第 1 段 pending → 不渲染回退（现状）
check('⑥ 3 段 · 第 1 段 pending', act(stage(1, 'pending')), {
  isFirst: true,
  isLast: false,
  showRollback: false,
})

// 7. 从第 2 段起步（rows 2..3, stage_total=3）：第 2 段就是首段 → 不渲染回退
check('⑦ 2 段项目从第 2 段起步 · 第 2 段 open', act(START_AT_TWO[0], { stages: START_AT_TWO, stageTotal: 3 }), {
  isFirst: true,
  isLast: false,
  advanceLabel: '推进',
  showRollback: false,
})

// 7b. 同一项目里第 3 段（最后一行）→ 末段，动词「完成」
check('⑦b 2 段项目从第 2 段起步 · 第 3 段 open', act(START_AT_TWO[1], { stages: START_AT_TWO, stageTotal: 3 }), {
  isFirst: false,
  isLast: true,
  advanceLabel: '完成',
  showRollback: true,
})

// 8. 单段项目：open → 既是首段也是末段：动词「完成」、不渲染回退；done → 渲染回退
check('⑧ 单段项目 · 唯一段 open', act(SINGLE[0], { stages: SINGLE, stageTotal: 1 }), {
  isFirst: true,
  isLast: true,
  advanceLabel: '完成',
  showRollback: false,
})
check('⑧b 单段项目 · 唯一段 done', act(stage(1, 'done'), { stages: [stage(1, 'done')], stageTotal: 1 }), {
  isFirst: true,
  isLast: true,
  advanceLabel: '完成',
  showRollback: true,
})

// 9. 段位未知（stages=[]）→ 不首不末、动词「推进」、回退照现状渲染
check('⑨ 段位未知（stages=[]）· 中间段退回现状', act(THREE[1], { stages: [] }), {
  isFirst: false,
  isLast: false,
  advanceLabel: '推进',
  showRollback: true,
})
check('⑨b 段位未知（stage_total=0）· 末段不被误判', act(THREE[2], { stageTotal: 0 }), {
  isFirst: false,
  isLast: false,
  advanceLabel: '推进',
  showRollback: true,
})

// 10. ok 原因按段位换词（PRD §4.2）
check('⑩ ok 原因 · 末段 = 可以完成', { reason: act(THREE[2]).reason, reasonTone: act(THREE[2]).reasonTone }, {
  reason: '已结算、业务任务全部完成：可以完成。',
  reasonTone: 'ok',
})
check('⑩b ok 原因 · 中间段 = 可以推进', { reason: act(THREE[1]).reason }, {
  reason: '已结算、业务任务全部完成：可以推进。',
})

// 11. busy：原因不得以「可以」结尾（AC28：底栏「重新结算」的禁用提示不能是一句推进结论）
for (const [label, s, stages] of [
  ['末段', THREE[2], THREE],
  ['中间段', THREE[1], THREE],
  ['末段 done', stage(3, 'done'), [stage(1, 'done'), stage(2, 'done'), stage(3, 'done')]],
]) {
  const busyActions = act(s, { stages, submitting: true })
  total += 1
  const ok = busyActions.reasonTone === 'warn' && !busyActions.reason.endsWith('可以') && !busyActions.reason.includes('可以')
  if (ok) {
    console.log(`OK   ⑪ busy 原因不以「可以」结尾（${label}）`)
  } else {
    failed += 1
    console.log(`FAIL ⑪ busy 原因不以「可以」结尾（${label}）`)
    console.log(`     实际 reason = ${JSON.stringify(busyActions.reason)}（tone=${busyActions.reasonTone}）`)
  }
}

// 11b. 未结算原因也按段位换词（PRD AC11 / §4.4：末段与唯一段的原因行不得出现「推进」字样，
// 中间段与首段保持「推进要求…」原文）。写死动词会让末段露出一句 PRD 明确禁止的「推进」，
// 而这一行只出现在未结算态，靠看已结算态的截图查不出来——所以放在门禁里。
for (const [label, s, stages, stageTotalValue, wantVerb, forbidden] of [
  ['末段（3 段项目第 3 段）', stage(3, 'open', { settled_at: undefined }), THREE, 3, '完成要求', '推进'],
  ['唯一段（单段项目）', stage(1, 'open', { settled_at: undefined }), SINGLE, 1, '完成要求', '推进'],
  ['中间段（3 段项目第 2 段）', stage(2, 'open', { settled_at: undefined }), THREE, 3, '推进要求', '完成'],
  ['首段（3 段项目第 1 段）', stage(1, 'open', { settled_at: undefined }), THREE, 3, '推进要求', '完成'],
]) {
  const unsettled = act(s, { stages, stageTotal: stageTotalValue })
  total += 1
  const problems = []
  if (!unsettled.reason.includes(wantVerb)) problems.push(`原因里没有「${wantVerb}」`)
  if (unsettled.reason.includes(forbidden)) problems.push(`原因里出现了「${forbidden}」`)
  if (unsettled.reasonAction !== 'settle') problems.push(`reasonAction = ${JSON.stringify(unsettled.reasonAction)}，期望 settle`)
  if (unsettled.reasonTone !== 'warn') problems.push(`reasonTone = ${JSON.stringify(unsettled.reasonTone)}，期望 warn`)
  if (problems.length === 0) {
    console.log(`OK   ⑪b 未结算原因按段位换词（${label}：${unsettled.reason}）`)
  } else {
    failed += 1
    console.log(`FAIL ⑪b 未结算原因按段位换词（${label}）`)
    for (const problem of problems) console.log(`     ${problem}；实际 reason = ${JSON.stringify(unsettled.reason)}`)
  }
}

// 12. noteText：advance 动词按段位换词，动作值仍是 advance
const advanceNote = { at: '2026-12-02T00:00:00Z', action: 'advance', by: IDENTITY }
check('⑫ noteText · 末段「完成 · 阶段完成」', { text: noteText(advanceNote, '完成') }, { text: '完成 · 阶段完成' })
check('⑫b noteText · 中间段「推进 · 阶段完成」', { text: noteText(advanceNote, '推进') }, { text: '推进 · 阶段完成' })
check('⑫c noteText · 缺省动词仍是「推进」', { text: noteText(advanceNote) }, { text: '推进 · 阶段完成' })
check('⑫d noteText · 其它动作不受动词影响', { text: noteText({ action: 'settled' }, '完成') }, { text: '结算已交付 · 写入阶段记录' })

console.log(`[stage-matrix] 断言 ${total} 条，通过 ${total - failed} 条，失败 ${failed} 条`)
if (failed > 0) {
  console.error('[stage-matrix] 失败：段位派生与方案 §5 判定表 / §附 12 条断言不一致')
  process.exit(1)
}
console.log('[stage-matrix] 通过：段位 × 状态矩阵逐条成立')
