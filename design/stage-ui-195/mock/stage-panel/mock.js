/* 驿传 Echuan · 阶段交互设计原型（issue #195）
 *
 * 状态与主题由 URL 驱动：index.html?state=<state>&theme=<light|dark>
 * 截图脚本只传 state/theme，屏幕由每个屏目录 index.html 里的 window.__SCREEN__ 指定。
 *
 * 屏幕：stage-bar / stage-panel / rollback-dialog / advance-confirm / tasks / task-detail / create-task
 * 术语：产品 / 项目 / 阶段 / 任务；任务类型叫「任务类型」（不出现「环节」）。
 * 口径：不存「当前阶段」——open 那一条就是当前阶段；结算不可评审；决定只在阶段上。
 */

const params = new URLSearchParams(location.search)
const state = params.get('state') || 'default'
const theme = params.get('theme') || 'light'
const screen = window.__SCREEN__ || params.get('screen') || 'stage-bar'

document.documentElement.dataset.state = state
document.documentElement.dataset.theme = theme

/* ---------------- 基础工具 ---------------- */

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]))

const TASK_STATUS = {
  pending: { label: '待处理', tone: 'neutral' },
  ready: { label: '待领取', tone: 'info' },
  in_progress: { label: '进行中', tone: 'info' },
  in_review: { label: '待审核', tone: 'warning' },
  done: { label: '已完成', tone: 'success' },
  failed: { label: '失败', tone: 'danger' },
  cancelled: { label: '已取消', tone: 'neutral' },
}

const pill = (status) => {
  const s = TASK_STATUS[status] || TASK_STATUS.pending
  return `<span class="pill" data-tone="${s.tone}"><i class="pill-dot"></i>${s.label}</span>`
}

const stagePill = (st) => {
  if (st.status === 'open') return '<span class="pill" data-tone="info"><i class="pill-dot"></i>进行中</span>'
  if (st.status === 'done') return '<span class="pill" data-tone="success"><i class="pill-dot"></i>已完成</span>'
  if (st.suspended) return '<span class="pill" data-tone="warning"><i class="pill-dot"></i>已退回</span>'
  return '<span class="pill" data-tone="neutral"><i class="pill-dot"></i>待开始</span>'
}

const kindBadge = (kind) => `<span class="kind">${esc(kind)}</span>`

const platBadge = (kind) =>
  kind === 'settle'
    ? '<span class="platbadge"><i></i>结算</span>'
    : '<span class="platbadge"><i></i>编排</span>'

const banner = (text, action = '重试', tone = 'danger') => `
  <div class="banner" data-tone="${tone}" role="alert">
    <span>${esc(text)}</span><span class="spacer"></span>
    <button class="btn" type="button">${esc(action)}</button>
  </div>`

const emptyBlock = (title, text, action) => `
  <div class="empty">
    <p class="empty-title">${esc(title)}</p>
    <p class="empty-text">${esc(text)}</p>
    ${action ? `<button class="btn" type="button">${esc(action)}</button>` : ''}
  </div>`

const sk = (cls, style = '') => `<div class="sk ${cls}" style="${style}"></div>`
const skLines = (n) => Array.from({ length: n }, () => sk('sk-line', 'margin-bottom:8px')).join('')

/* ---------------- fixtures ---------------- */

/** 业务任务：stage 用阶段 key；platform 任务不放这里 */
const T = (stage, id, title, status, at, kind = '方案', priority = 50, attempt = '1/3') => ({
  stage, id, title, status, at, kind, priority, attempt,
})

/** 平台任务：kind = orchestrate | settle */
const P = (stage, id, title, kind, status, at) => ({ stage, id, title, kind, status, at })

const BUSINESS = {
  solution: [
    T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1A', '阶段条与阶段面板骨架', 'in_progress', '15:02', '方案', 60),
    T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1B', '回退弹层：选目标 + 理由 + 影响提示', 'ready', '14:58', '拆解', 55, '0/3'),
    T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1C', '结算结果渲染（交接事项 + 问题清单）', 'done', '14:36', '方案', 50),
    T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1D', '任务详情：平台任务徽标与阶段记录页签', 'done', '14:20', '拆解', 45),
    T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1E', '移动端底部操作条与触控目标', 'cancelled', '14:05', '方案', 40, '0/3'),
  ],
  intake: [
    T('intake', 't_01M9F1A2B3C4D5E6F7G8H9J0K1', '需求与范围：阶段实体要解决什么', 'done', '11:12', '需求', 55),
    T('intake', 't_01M9F1A2B3C4D5E6F7G8H9J0K2', '不做清单：派生引擎与强制推进', 'done', '11:05', '需求', 50),
  ],
  delivery: [],
}

const PLATFORM = {
  solution: [
    P('solution', 't_01M9F9ORCHSOL000000000001', '阶段编排：方案（第 2 / 3 阶段）', 'orchestrate', 'in_progress', '14:44'),
    P('solution', 't_01M9F9SETLSOL000000000002', '阶段结算：方案', 'settle', 'done', '14:02'),
    P('solution', 't_01M9F9ORCHSOL000000000003', '阶段编排：方案（增量 · 第 2 / 3 阶段）', 'orchestrate', 'done', '14:40'),
  ],
  intake: [
    P('intake', 't_01M9F9ORCHINT000000000001', '阶段编排：立项（第 1 / 3 阶段）', 'orchestrate', 'done', '09:10'),
    P('intake', 't_01M9F9SETLINT000000000002', '阶段结算：立项', 'settle', 'done', '11:20'),
  ],
  delivery: [],
}

const HANDOFF = `### 这一段交付了什么

- 阶段实体、三态与「只派当前阶段」的派单口径已定稿
- \`project_stages\` 表与 0004 迁移 SQL 已评审通过
- 结算结果（交接事项 + 问题清单）的落点定为阶段行本身

### 下一段（实施）要接住

1. 先把阶段条挂进看板页头，再改任务详情
2. 平台任务与业务任务在列表里分开渲染，不混栏
3. 移动端三按钮固定底栏，触控 ≥44`

const ISSUES = [
  { target: '方案', detail: '方案里没有写「回退后下游任务的派发口径」，实施段会踩：退回待开始的任务只是不派单，不是取消。' },
  { target: '实施', detail: '`/v1/tasks/cancel` 的语义要在实施前确认：取消后能否重建同类型任务（单活跃约束已删，理论上可以）。' },
  { target: '方案', detail: '编排任务正文模板还缺「增量」这一种，回退后再次进入阶段时正文与初始任务重合，需要补一段说明。' },
]

/** 场景：一次渲染需要的全部数据 */
function scene(name) {
  // 单段配置（PRD §4.1「唯一段」）：既是首段也是末段，项目里只有这一条阶段
  if (name === 'single-open') return singleStageScene()
  const base = {
    stageTotal: 3,
    stages: {
      intake: { key: 'intake', label: '立项', ordinal: 1, status: 'done', suspended: false, open_tasks: 0, done_tasks: 2, settled_at: '11-26 11:20', settled_by: 'zhang', decided_by: 'zhang', done_at: '11-26 11:35' },
      solution: { key: 'solution', label: '方案', ordinal: 2, status: 'open', suspended: false, open_tasks: 2, done_tasks: 2, settled_at: '', settled_by: '', decided_by: '', done_at: '' },
      delivery: { key: 'delivery', label: '实施', ordinal: 3, status: 'pending', suspended: false, open_tasks: 0, done_tasks: 0, settled_at: '', settled_by: '', decided_by: '', done_at: '' },
    },
    business: { intake: BUSINESS.intake, solution: BUSINESS.solution, delivery: [] },
    platform: { intake: PLATFORM.intake, solution: PLATFORM.solution, delivery: [] },
    note: '',
  }
  const s = JSON.parse(JSON.stringify(base))
  const st = s.stages

  const allDone = () => {
    for (const k of ['intake', 'solution', 'delivery']) {
      st[k].status = 'done'
      st[k].open_tasks = 0
      st[k].settled_at = st[k].settled_at || '11-26 15:10'
      st[k].decided_by = 'zhang'
      st[k].done_at = '11-26 15:20'
    }
  }

  switch (name) {
    case 'open-unsettled':
      s.platform.solution = [PLATFORM.solution[0]]
      break
    case 'settling':
      s.platform.solution = [
        P('solution', 't_01M9F9SETLSOL000000000004', '阶段结算：方案', 'settle', 'in_progress', '15:06'),
        PLATFORM.solution[0],
      ]
      break
    case 'settled-open':
      s.stages.solution.settled_at = '11-26 14:02'
      s.stages.solution.settled_by = 'zhang'
      s.platform.solution = [PLATFORM.solution[1], PLATFORM.solution[2]]
      break
    case 'settled-clear':
      s.stages.solution.settled_at = '11-26 14:02'
      s.stages.solution.settled_by = 'zhang'
      s.stages.solution.open_tasks = 0
      s.business.solution = BUSINESS.solution.filter((t) => t.status === 'done').concat([
        T('solution', 't_01M9F2K7Q4R8T2VY6N0B3D5H1F', '移动端底部操作条（已随方案取消）', 'cancelled', '14:05', '方案', 40, '0/3'),
      ])
      s.platform.solution = [PLATFORM.solution[1], PLATFORM.solution[2]]
      break
    case 'last-done':
      allDone()
      for (const k of ['intake', 'solution']) {
        s.business[k] = (s.business[k] || []).map((t) => ({ ...t, status: 'done' }))
      }
      s.business.delivery = [
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K1', '阶段条与面板接入看板', 'done', '15:40', '开发', 60),
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K2', '平台任务徽标与阶段记录页签', 'done', '15:30', '开发', 55),
      ]
      s.platform.solution = [
        P('solution', 't_01M9F9ORCHSOL000000000001', '阶段编排：方案（第 2 / 3 阶段）', 'orchestrate', 'done', '13:12'),
        P('solution', 't_01M9F9SETLSOL000000000002', '阶段结算：方案', 'settle', 'done', '14:02'),
        P('solution', 't_01M9F9ORCHSOL000000000003', '阶段编排：方案（增量 · 第 2 / 3 阶段）', 'orchestrate', 'done', '14:40'),
      ]
      s.platform.delivery = [P('delivery', 't_01M9G2ORCHDLV000000000001', '阶段编排：实施（第 3 / 3 阶段）', 'orchestrate', 'done', '13:40'),
        P('delivery', 't_01M9G2SETLDLV000000000002', '阶段结算：实施', 'settle', 'done', '15:10')]
      s.note = 'last-done'
      break
    case 'rolled-back':
      st.intake.status = 'open'
      st.intake.done_at = ''
      st.intake.decided_by = ''
      st.solution.status = 'pending'
      st.solution.suspended = true
      st.solution.open_tasks = 2
      st.delivery.status = 'pending'
      st.delivery.suspended = true
      s.platform.intake = [
        P('intake', 't_01M9H1ORCHINT000000000001', '阶段编排：立项（回退 · 第 1 / 3 阶段）', 'orchestrate', 'in_progress', '15:26'),
        P('intake', 't_01M9F9SETLINT000000000002', '阶段结算：立项', 'settle', 'done', '11:20'),
      ]
      s.platform.solution = [PLATFORM.solution[1], PLATFORM.solution[2]]
      break
    case 'done-panel':
      st.solution.status = 'done'
      st.solution.open_tasks = 0
      st.solution.settled_at = '11-26 14:02'
      st.solution.settled_by = 'zhang'
      st.solution.decided_by = 'zhang'
      st.solution.done_at = '11-26 14:40'
      st.delivery.status = 'open'
      st.delivery.open_tasks = 1
      s.business.solution = BUSINESS.solution.map((t) => (t.status === 'cancelled' ? t : { ...t, status: 'done' }))
      s.business.delivery = [T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K1', '阶段条与面板接入看板', 'in_progress', '15:12', '开发', 60)]
      s.platform.delivery = [P('delivery', 't_01M9G2ORCHDLV000000000001', '阶段编排：实施（第 3 / 3 阶段）', 'orchestrate', 'ready', '14:41')]
      break
    case 'pending-panel':
      break
    case 'fresh':
      st.intake.status = 'open'
      st.intake.settled_at = ''
      st.intake.settled_by = ''
      st.intake.decided_by = ''
      st.intake.done_at = ''
      st.intake.done_tasks = 0
      s.business.intake = []
      s.business.solution = []
      s.platform.intake = [P('intake', 't_01M9F9ORCHINT000000000001', '阶段编排：立项（第 1 / 3 阶段）', 'orchestrate', 'ready', '09:10')]
      s.platform.solution = []
      break
    case 'first-open':
      // 首段 open（项目 ≥2 段）：未结算、0 个未完成业务任务 → 推进（禁用：先结算）+ 结算；**没有回退**
      st.intake.status = 'open'
      st.intake.settled_at = ''
      st.intake.settled_by = ''
      st.intake.decided_by = ''
      st.intake.done_at = ''
      st.intake.open_tasks = 0
      st.intake.done_tasks = 2
      st.solution.status = 'pending'
      st.solution.open_tasks = 0
      st.solution.settled_at = ''
      st.solution.settled_by = ''
      st.delivery.status = 'pending'
      s.business.solution = []
      s.platform.intake = [P('intake', 't_01M9F9ORCHINT000000000001', '阶段编排：立项（第 1 / 3 阶段）', 'orchestrate', 'in_progress', '09:10')]
      s.platform.solution = []
      break
    case 'advance-last':
      s.business.intake = (s.business.intake || []).map((t) => ({ ...t, status: 'done' }))
      s.business.solution = (s.business.solution || []).map((t) => ({ ...t, status: 'done' }))
      st.intake.status = 'done'
      st.solution.status = 'done'
      st.solution.open_tasks = 0
      st.solution.settled_at = '11-26 14:02'
      st.solution.settled_by = 'zhang'
      st.solution.decided_by = 'zhang'
      st.solution.done_at = '11-26 14:40'
      st.delivery.status = 'open'
      st.delivery.open_tasks = 0
      st.delivery.settled_at = '11-26 15:10'
      st.delivery.settled_by = 'zhang'
      s.business.delivery = [
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K1', '阶段条与面板接入看板', 'done', '15:40', '开发', 60),
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K2', '平台任务徽标与阶段记录页签', 'done', '15:30', '开发', 55),
      ]
      s.platform.delivery = [P('delivery', 't_01M9G2SETLDLV000000000002', '阶段结算：实施', 'settle', 'done', '15:10')]
      break
    case 'rollback-two-done':
      st.solution.status = 'done'
      st.solution.open_tasks = 0
      st.solution.settled_at = '11-26 14:02'
      st.solution.settled_by = 'zhang'
      st.solution.decided_by = 'zhang'
      st.solution.done_at = '11-26 14:40'
      st.delivery.status = 'open'
      st.delivery.open_tasks = 3
      s.business.solution = BUSINESS.solution.map((t) => (t.status === 'cancelled' ? t : { ...t, status: 'done' }))
      s.business.delivery = [
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K1', '阶段条与面板接入看板', 'in_progress', '15:12', '开发', 60),
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K2', '平台任务徽标与阶段记录页签', 'ready', '15:08', '开发', 55, '0/3'),
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K3', '移动端触控目标', 'pending', '15:01', '开发', 40, '0/3'),
      ]
      s.platform.delivery = [P('delivery', 't_01M9G2ORCHDLV000000000001', '阶段编排：实施（第 3 / 3 阶段）', 'orchestrate', 'done', '14:41')]
      break
    case 'settled-advance':
      break
    default:
      break
  }
  return s
}

/** 面板目标阶段：state → [sceneName, stageKey] */
const PANEL_TARGET = {
  default: ['open-unsettled', 'solution'],
  settling: ['settling', 'solution'],
  'settled-open': ['settled-open', 'solution'],
  'settled-clear': ['settled-clear', 'solution'],
  done: ['done-panel', 'solution'],
  'rolled-back': ['rolled-back', 'solution'],
  pending: ['pending-panel', 'delivery'],
  loading: ['settled-open', 'solution'],
  error: ['settled-open', 'solution'],
  // issue #228 新增：段位收敛的两格（首段 open / 唯一段 open）
  'first-open': ['first-open', 'intake'],
  'single-open': ['single-open', 'delivery'],
}

const BAR_SCENE = {
  default: 'open-unsettled',
  settling: 'settling',
  'settled-open': 'settled-open',
  'settled-clear': 'settled-clear',
  'last-done': 'last-done',
  'rolled-back': 'rolled-back',
  loading: 'settled-open',
  error: 'settled-open',
}

/** 单段配置的夹具：1 段项目、这一段已结算且业务任务全完成（PRD §4.1「唯一段 open」） */
function singleStageScene() {
  return {
    stageTotal: 1,
    stages: {
      delivery: { key: 'delivery', label: '交付', ordinal: 1, status: 'open', suspended: false, open_tasks: 0, done_tasks: 2, settled_at: '11-26 15:10', settled_by: 'zhang', decided_by: '', done_at: '' },
    },
    business: {
      delivery: [
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K1', '阶段条与面板接入看板', 'done', '15:40', '开发', 60),
        T('delivery', 't_01M9G1A2B3C4D5E6F7G8H9J0K2', '平台任务徽标与阶段记录页签', 'done', '15:30', '开发', 55),
      ],
    },
    platform: {
      delivery: [
        P('delivery', 't_01M9G2ORCHDLV000000000001', '阶段编排：交付（第 1 / 1 阶段）', 'orchestrate', 'done', '13:40'),
        P('delivery', 't_01M9G2SETLDLV000000000002', '阶段结算：交付', 'settle', 'done', '15:10'),
      ],
    },
    handoff: `### 这一段交付了什么

- 阶段面板、决定区与底栏已接入交付页
- 结算结果（交接事项 + 问题清单）直接记在阶段行上

### 这一段没有下一段

单段配置：这一段完成后项目里没有进行中的阶段。关闭项目仍走阶段条的既有入口，不在「完成」里。`,
    issues: [
      { target: '交付', ordinal: 1, detail: '「完成」只把这一段标为已完成：项目状态不变，关闭项目另有入口。' },
      { target: '交付', ordinal: 1, detail: '回退目标是这一段自身：单段项目要把这一段重开，只能从回退走。' },
    ],
    lastSettleTaskId: 't_01M9G2SETLDLV000000000002',
    note: '',
  }
}

/** 段位：按项目实际阶段序列判定（首段 = 最小 ordinal，末段 = 最大 ordinal），不写死 3 段 */
function segmentOf(st, total) {
  if (total <= 1) return 'only'
  if (st.ordinal === 1) return 'first'
  if (st.ordinal === total) return 'last'
  return 'middle'
}

/** 项目阶段序列（按 ordinal），单段项目也成立 */
const orderedStages = (s) => Object.values(s.stages).sort((a, b) => a.ordinal - b.ordinal)

/* ---------------- 组件片段 ---------------- */

function stageChip(st) {
  const chipState = st.status === 'open' ? 'open' : st.status === 'done' ? 'done' : st.suspended ? 'rolled-back' : 'pending'
  const count = st.open_tasks > 0 ? `<span class="stage-count">${st.open_tasks} 未完成</span>` : ''
  const doneAt = st.status === 'done' && st.done_at ? `<span class="stage-done-at">${esc(st.done_at)}</span>` : ''
  if (state === 'loading') {
    return `<div class="stage-chip" data-state="pending" aria-hidden="true">${sk('sk-line', 'height:12px;width:60%')}${sk('sk-line', 'height:10px;width:80%')}</div>`
  }
  return `<button class="stage-chip" type="button" data-state="${chipState}" ${chipState === 'open' ? 'aria-current="step"' : ''}
    aria-label="第 ${st.ordinal} 段，${esc(st.label)}，${stagePill(st).includes('进行中') ? '进行中' : ''}">
    <span class="stage-chip-head"><span class="stage-ordinal">#${st.ordinal}</span><span class="stage-label" title="${esc(st.label)}">${esc(st.label)}</span>${stagePill(st)}</span>
    <span class="stage-chip-meta">${count}${doneAt}</span>
  </button>`
}

function stageBar(s, opts = {}) {
  const list = orderedStages(s)
  const open = list.find((st) => st.status === 'open')
  const mid = opts.mid && !open ? opts.mid : open ? `${open.label}` : '没有进行中的阶段'
  const idx = open ? open.ordinal : list.length
  let note = ''
  if (s.note === 'last-done' && !opts.hideNote) {
    note = `<div class="stagebar-note">
      <span class="stagebar-note-title">全部阶段已完成</span>
      <span class="stagebar-note-text">这个项目没有进行中的阶段了。新建任务前请先关闭项目；要回到之前某一段改东西，就打开那段做回退。</span>
      <span class="stagebar-note-actions"><button class="btn btn-primary" type="button">关闭项目</button><button class="btn btn-ghost" type="button">按阶段查看</button></span>
    </div>`
  }
  const err = state === 'error'
  const body = err
    ? banner('阶段加载失败：保留上次数据（GET /v1/stages）')
    : `<div class="stagebar-indicator">第 ${idx} / ${list.length} 段 · ${esc(mid)}</div>
       <div class="stagebar" role="group" aria-label="阶段">${list
         .map((st, i) => `${i ? '<span class="stage-arrow" aria-hidden="true">→</span>' : ''}${stageChip(st)}`)
         .join('')}</div>`
  return `<div class="stagebar-wrap">${body}${note}</div>`
}

function taskCard(t) {
  return `<button class="task-card" type="button" data-status="${t.status}">
    <span class="task-title">${esc(t.title)}</span>
    <span class="task-meta">${t.platform ? platBadge(t.kind) : kindBadge(t.kind)}<span>P${t.priority}</span><span>尝试 ${t.attempt}</span><span>${esc(t.at)}</span></span>
    <span class="task-id">${esc(t.id)}</span>
  </button>`
}

const BOARD_COLUMNS = ['pending', 'ready', 'in_progress', 'in_review', 'done', 'failed', 'cancelled']

function board(tasks, opts = {}) {
  const cols = BOARD_COLUMNS.map((status) => {
    const items = tasks.filter((t) => t.status === status)
    const body = opts.loading ? skLines(2) : items.length ? items.map(taskCard).join('') : '<p class="col-empty">暂无任务</p>'
    return `<div class="col" data-accent="${status === 'in_review'}">
      <div class="col-head"><span class="col-name">${status}</span><span class="col-count">${items.length}</span></div>
      <div class="col-body">${body}</div>
    </div>`
  }).join('')
  return `<div class="board-wrap">
    <div class="board-bar"><span>7 列 · ${tasks.length} 个业务任务</span><span>平台任务不在看板列里（去「按阶段」看）</span></div>
    <div class="board">${cols}</div>
  </div>`
}

const shell = (body) => `
  <div class="app">
    <aside class="sidebar">
      <div class="brand"><span class="brand-mark">驿</span><span>驿传</span></div>
      <nav class="side-nav">
        <a class="nav-item is-active" href="#"><span class="nav-icon">▤</span><span>看板</span></a>
        <a class="nav-item" href="#"><span class="nav-icon">✉</span><span>收件箱</span></a>
        <a class="nav-item" href="#"><span class="nav-icon">◫</span><span>产品</span></a>
        <a class="nav-item" href="#"><span class="nav-icon">◉</span><span>执行节点</span></a>
      </nav>
      <div class="side-foot">v0.1 · 单二进制 · 内网</div>
    </aside>
    <div class="main">
      <header class="topbar">
        <nav class="crumbs"><span>产品</span><span class="sep">/</span><span>echuan</span><span class="sep">/</span><span>echuan-1</span></nav>
        <div class="topbar-actions"><button class="btn btn-ghost" type="button">刷新</button></div>
      </header>
      ${body}
    </div>
  </div>
  <nav class="tabbar">
    <a class="tab is-active" href="#"><span>▤</span><span>看板</span></a>
    <a class="tab" href="#"><span>✉</span><span>收件箱</span></a>
    <a class="tab" href="#"><span>◫</span><span>产品</span></a>
    <a class="tab" href="#"><span>⋯</span><span>更多</span></a>
  </nav>`

/** 页头身份：一次性设定，写进阶段流水的 actor；为空时阶段动作禁用 */
function identityChip(opts = {}) {
  if (opts.identity === false) {
    return `<button class="identity" type="button" data-state="unset" aria-label="身份未设定，点开设定">
      <span class="identity-dot"></span><span class="identity-label">身份</span><span class="identity-name">未设定</span>
    </button>`
  }
  return `<button class="identity" type="button" aria-label="当前身份 zhang，点开可改" title="这个自述名只写进阶段流水，不做鉴权；点开可改">
    <span class="identity-dot"></span><span class="identity-label">身份</span><span class="identity-name">zhang</span>
  </button>`
}

function pageHead(s, opts = {}) {
  const open = orderedStages(s).find((x) => x.status === 'open')
  const bizCount = Object.values(s.business).flat().length
  const sub = open
    ? `echuan-1 · 第 ${open.ordinal} / ${s.stageTotal} 段进行中（${open.label}）· ${bizCount} 个业务任务 · 15s 自动刷新`
    : `echuan-1 · 没有进行中的阶段 · ${bizCount} 个业务任务 · 15s 自动刷新`
  const createDisabled = !open
  const segmented = opts.segmented
    ? `<span class="segmented" role="group" aria-label="看板视图"><button type="button" aria-pressed="${opts.segmented === 'board'}">看板</button><button type="button" aria-pressed="${opts.segmented === 'stages'}">按阶段</button></span>`
    : ''
  return `<header class="page-head">
    <div>
      <h1 class="page-title">阶段交互改造（issue #195）</h1>
      <p class="page-sub">${esc(sub)}</p>
      <div class="page-identity">
        ${identityChip(opts)}
        <span class="page-identity-hint">推进 / 回退会记在这个名字下（自述，不做校验）</span>
      </div>
    </div>
    <div class="page-actions">
      ${segmented}
      <select class="select"><option>全部类型</option><option>方案</option><option>拆解</option></select>
      <select class="select"><option>全部状态</option></select>
      <button class="btn btn-primary" type="button" ${createDisabled ? 'disabled title="没有进行中的阶段"' : ''}>新建任务</button>
    </div>
  </header>`
}

/* ---------------- 阶段面板 ---------------- */

/**
 * 阶段动作派生：决定区、底栏、弹层**共用这一组**，避免同一屏两个「推进」状态不一致。
 *
 * 段位口径（issue #228 / PRD v0.3 §4.1）：
 *   - 首段 open：不渲染「回退」（docs: screens/stage-panel.md）
 *   - 末段 open / 唯一段 open：主按钮用「完成」替代「推进」
 *   - 首段 done：只剩「回退」，目标是自身；唯一段 done 同
 *   - 中间段：一字不改
 */
function stageActions(st, openTasks, opts = {}) {
  const total = opts.stageTotal || 3
  const segment = opts.segment || segmentOf(st, total)
  const closing = segment === 'last' || segment === 'only'
  const advanceLabel = closing ? '完成' : '推进'
  const settled = Boolean(st.settled_at)
  const isOpen = st.status === 'open'
  const settleRunning = Boolean(opts.settleRunning)
  const dataError = Boolean(opts.dataError)
  const taskIds = openTasks.map((t) => t.id)

  // 首段 open 没有回退入口：不是置灰，是 DOM 里没有这颗按钮
  // 首段 open、唯一段 open 都不渲染回退（不是置灰）；done 一律保留（首段 done 的目标就是自身）
  const showRollback = st.status === 'done' || (isOpen && segment !== 'first' && segment !== 'only')
  const canRollback = showRollback && !dataError && !opts.submitting
  const canAdvance = isOpen && settled && openTasks.length === 0 && !dataError && !opts.submitting
  const canSettle = isOpen && !settled && !settleRunning && !dataError && !opts.submitting

  let reason = ''
  let reasonTone = 'ok'
  if (dataError) {
    reason = '阶段数据没读全：先重试，动作暂时全部禁用。'
    reasonTone = 'warn'
  } else if (!isOpen) {
    reason = `只有进行中的阶段能${advanceLabel}或结算。`
  } else if (!settled && settleRunning) {
    reason = '结算任务在跑：等编排 agent 交回结果，再决定。'
    reasonTone = 'warn'
  } else if (!settled) {
    reason = `先结算，再决定：${advanceLabel}要求这条阶段上已经有结算结果。`
    reasonTone = 'warn'
  } else if (openTasks.length > 0) {
    reason = `还有 ${openTasks.length} 个未完成业务任务：${taskIds.join('、')}。平台任务（编排/结算）不算在内。`
    reasonTone = 'warn'
  } else {
    reason = `已结算、业务任务全部完成：可以${advanceLabel}。`
  }

  return { isOpen, settled, settleRunning, dataError, taskIds, segment, closing, advanceLabel, showRollback, canAdvance, canRollback, canSettle, reason, reasonTone }
}

function settlementBlock(sceneName, st, readonly = false, s) {
  // 单段配置（唯一段）的结算内容与三段项目不同：交接事项、问题归属、上次结算任务都取自场景夹具
  const handoffMd = (s && s.handoff) || HANDOFF
  const issueList = (s && s.issues) || ISSUES
  const lastSettleTaskId = (s && s.lastSettleTaskId) || 't_01M9F9SETLSOL000000000002'
  if (!st.settled_at) {
    if (sceneName === 'settling') {
      // settling_task_id 非空 => 结算在跑（派生字段，客户端不做反推）
      return `<div class="stage-panel-section">
        <div class="settle-head"><span class="section-title">结算结果</span><button class="btn btn-ghost" type="button" disabled aria-describedby="settle-running-reason" title="这张结算还没交回：平台会复用同一张，不会重复派">重新结算</button></div>
        <p class="settle-sub">结算任务 <span class="mono">t_01M9F9SETLSOL000000000004</span> 已派出，等编排 agent 交回结果 · 派出 15:06</p>
        <p class="settle-sub" id="settle-running-reason">这张任务交回之前不显示结算结果；它交付时平台会把交接事项与问题清单直接写进这条阶段。</p>
      </div>`
    }
    return `<div class="stage-panel-section">
      <div class="settle-head"><span class="section-title">结算结果</span></div>
      ${emptyBlock('尚未结算', '结算会派一张任务给编排 agent：它把这一段的交接事项与问题清单写回来，结果直接记在这条阶段上，不用你审批。', st.status === 'open' ? '结算' : '')}
    </div>`
  }
  const issues = issueList
    .map(
      (it, i) => `<li class="issue-row"><span class="issue-idx">${i + 1}</span><span class="issue-body"><span class="issue-target">归属 #${it.ordinal ?? (it.target === '方案' ? 2 : 3)} ${esc(it.target)}</span><span>${esc(it.detail)}</span></span></li>`,
    )
    .join('')
  const settleBtn = readonly
    ? ''
    : `<button class="btn btn-ghost" type="button" ${st.status === 'open' ? '' : 'disabled title="只有进行中的阶段能重新结算"'}>重新结算</button>`
  return `<div class="stage-panel-section">
    <div class="settle-head">
      <span class="section-title">结算结果</span>
      ${settleBtn}
      <span class="settle-sub">${esc(st.settled_by)} 于 ${esc(st.settled_at)} 结算 · 上次结算任务 <span class="mono">${esc(lastSettleTaskId)}</span></span>
    </div>
    <div class="handoff"><div class="markdown">${markdown(handoffMd)}</div></div>
    <div class="issue-head"><span class="section-title" style="font-size:var(--text-small-size)">问题清单</span><span class="settle-sub">${issueList.length} 条 · 每条带归属阶段</span></div>
    <ol class="issue-list">${issues}</ol>
  </div>`
}
function markdown(md) {
  return md
    .split('\n\n')
    .map((block) => {
      const lines = block.split('\n')
      if (block.startsWith('### ')) return `<h3>${esc(block.slice(4))}</h3>`
      if (block.startsWith('1. ') || block.startsWith('- ')) {
        return `<ul>${lines.map((l) => `<li>${inline(l.replace(/^(-\s|1\.\s)/, ''))}</li>`).join('')}</ul>`
      }
      return `<p>${inline(lines.join(' '))}</p>`
    })
    .join('')
}

const inline = (t) => esc(t).replace(/`([^`]+)`/g, '<code>$1</code>')

function decisionBlock(st, acts) {
  const { isOpen, settled, settleRunning, canAdvance, canRollback, canSettle, showRollback, advanceLabel, closing, reason, reasonTone, taskIds } = acts
  const live = isOpen
  // 末段 / 唯一段 open 的提示句按 PRD §4.2 换词；首段与中间段保持原文案
  let hint = isOpen ? (closing ? '这一段做完了吗？完成后项目里没有进行中的阶段。' : '这一段做完了吗？往下走，还是回去改？') : st.status === 'done' ? '这一段已完成，只读。' : '这一段还没开始。'
  if (st.status === 'pending' && st.suspended) hint = '这一段被上游回退让位。'

  let note = ''
  if (st.status === 'done') {
    note = `<p class="decision-note"><span class="note-mark">✓</span><span>这一段已完成：${esc(st.decided_by)} 于 ${esc(st.done_at)} ${closing ? '完成' : '推进'}。需要改就回退到这一段。</span></p>`
  } else if (st.status === 'pending' && st.suspended) {
    note = `<p class="decision-note"><span class="note-mark">!</span><span>上游回退后这一段退回待开始：已经有 ${st.open_tasks} 个未完成业务任务，历史任务原样保留，但这一段的活暂时不会派单。</span></p>`
  } else if (st.status === 'pending') {
    note = `<p class="decision-note"><span class="note-mark">·</span><span>上一段完成后平台会自动把它打开，并建一张编排任务（编排 agent 据此安排这一段的活）。</span></p>`
  } else {
    const mark = reasonTone === 'ok' ? '✓' : '!'
    const tail = openTasksTail(acts)
    note = `<p class="decision-note" id="decision-reason" role="note"><span class="note-mark">${mark}</span><span>${esc(reason)}${tail}</span></p>`
  }

  const settleLabel = settleRunning ? '结算进行中' : '结算'
  return `<div class="stage-panel-section">
    <div class="decision" data-live="${live}">
      <p class="decision-hint">${hint}</p>
      <div class="decision-actions">
        ${isOpen ? `<button class="btn btn-primary" type="button" ${canAdvance ? '' : 'disabled title="' + esc(reason) + '" aria-describedby="decision-reason"'}>${advanceLabel}</button>` : ''}
        ${showRollback ? `<button class="btn" type="button" ${canRollback ? '' : 'disabled title="只有进行中或已完成的阶段能回退"'}>回退</button>` : ''}
        ${isOpen && !settled ? `<button class="btn btn-ghost" type="button" ${canSettle ? '' : 'disabled title="' + esc(reason) + '" aria-describedby="decision-reason"'}>${settleLabel}</button>` : ''}
      </div>
      ${note}
    </div>
  </div>`
}

/** 原因后面的行动链接：先结算 / 去取消任务 */
function openTasksTail(acts) {
  const { settled, settleRunning, taskIds, dataError } = acts
  if (dataError) return ''
  if (!settled) return settleRunning ? ' 等它交回。' : ' <a href="#">去结算</a>'
  if (taskIds.length) return ' <a href="#">去取消任务</a>'
  return ''
}
const ACTION_TEXT = {
  opened: { text: '进入阶段', tone: 'primary' },
  settle: { text: '派结算', tone: '' },
  settled: { text: '结算已交付 · 写入阶段记录', tone: 'success' },
  advance: { text: '推进 · 阶段完成', tone: 'primary' },
  rollback: { text: '被回退到此', tone: 'warning' },
  suspended: { text: '因上游回退退回待开始（应带 from）', tone: 'warning' },
}

function timeline(sceneName, st, closing = false) {
  const rows = []
  // from：suspended 条目按 notes.from 渲染「因「<from>」回退退回待开始」，不写死「上游」
  const add = (at, action, by, extra = '', from = '') => rows.push({ at, action, by, extra, from })
  if (st.key === 'solution') {
    add('11-26 13:12', 'opened', 'zhang', '<span class="mono tl-sub">t_01M9F9ORCHSOL000000000001</span>')
    if (sceneName === 'settling') {
      add('11-26 15:06', 'settle', 'zhang', '<span class="tl-sub">结算任务 t_01M9F9SETLSOL000000000004（等 agent 交回）</span>')
    }
    if (st.settled_at) {
      add('11-26 13:58', 'settle', 'zhang', '<span class="tl-sub">结算任务 t_01M9F9SETLSOL000000000002</span>')
      add('11-26 14:02', 'settled', 'zhang', '<span class="tl-sub">3 条问题</span>')
    }
    if (st.status === 'done') add('11-26 14:40', 'advance', 'zhang', '<span class="tl-sub">下一段：实施</span>')
    if (st.suspended) add('11-26 15:26', 'suspended', 'zhang', '', '方案')
  } else if (st.key === 'intake') {
    add('11-26 09:10', 'opened', 'zhang', '<span class="tl-sub">初始编排任务 t_01M9F9ORCHINT000000000001</span>')
    if (st.settled_at) add('11-26 11:20', 'settled', 'zhang', '<span class="tl-sub">2 条问题</span>')
    if (st.status === 'done') add('11-26 11:35', 'advance', 'zhang', '<span class="tl-sub">下一段：方案</span>')
    if (sceneName === 'rolled-back') {
      add('11-26 15:26', 'rollback', 'zhang', '<span class="tl-sub">理由：并发口径不一致，回到立项重新定 · 回退编排任务 t_01M9H1ORCHINT000000000001</span>')
    }
  } else if (st.status !== 'pending' || st.settled_at) {
    add('11-26 14:41', 'opened', 'zhang', '<span class="tl-sub">初始编排任务 t_01M9G2ORCHDLV000000000001</span>')
    if (st.settled_at) add('11-26 15:10', 'settled', 'zhang', '<span class="tl-sub">2 条问题</span>')
    if (st.status === 'done') add('11-26 15:20', 'advance', 'zhang', '<span class="tl-sub">末段完成</span>')
  }
  if (rows.length === 0) return `<p class="col-empty">还没有动作记录</p>`
  return `<ol class="timeline">${rows
    .map((r) => {
      const meta = ACTION_TEXT[r.action]
      const actionText =
        r.action === 'suspended' && r.from
          ? `因「${r.from}」回退退回待开始`
          : r.action === 'advance' && closing
            ? '完成 · 阶段完成'
            : meta.text
      return `<li class="tl-row"><span class="tl-time">${esc(r.at)}</span><span class="tl-dot" data-tone="${meta.tone}"></span>
        <span class="tl-body"><span class="tl-action">${actionText}</span><span class="tl-sub">${esc(r.by)}</span>${r.extra}</span></li>`
    })
    .join('')}</ol>`
}

const GROUP_ORDER = ['pending', 'ready', 'in_progress', 'in_review', 'done', 'failed', 'cancelled']

function panelTasks(s, st) {
  const biz = (s.business[st.key] || []).filter(Boolean)
  const plat = s.platform[st.key] || []
  const groups = GROUP_ORDER.map((status) => {
    const items = biz.filter((t) => t.status === status)
    if (!items.length) return ''
    return `<div class="task-groups"><div class="task-group-head">${TASK_STATUS[status].label}<span>${items.length}</span></div>
      ${items.map(taskCard).join('')}</div>`
  }).join('')
  const platRows = plat.length
    ? `<div class="plat-list">${plat
        .map((p) => `<button class="plat-row" type="button"><span class="plat-line1">${platBadge(p.kind)}<span class="plat-name" title="${esc(p.title)}">${esc(p.title)}</span></span><span class="plat-line2">${pill(p.status)}<span class="plat-id">${esc(p.id.slice(0, 14))}…</span><span>${esc(p.at)}</span></span></button>`)
        .join('')}</div>`
    : `<p class="col-empty">这一段还没有平台任务</p>`
  const canCreate = st.status === 'open'
  return `<div class="stage-panel-section">
    <div class="section-head"><span class="section-title">本阶段任务</span><span class="section-count">${biz.length} 个业务任务 · ${plat.length} 个平台任务</span>
      <span style="margin-left:auto"></span><button class="btn" type="button" ${canCreate ? '' : 'disabled title="只有进行中的阶段能新建任务"'}>新建任务</button></div>
    ${biz.length ? groups : `<p class="col-empty">这一段还没有业务任务。编排 agent 会在阶段开始时安排，也可以自己新建。</p>`}
    <div class="panel-lane-head"><span class="section-title" style="font-size:var(--text-small-size)">编排过程</span><span class="panel-lane-note">平台任务由平台创建，不混进业务任务清单，也不阻塞阶段推进</span></div>
    ${platRows}
  </div>`
}

function stagePanel(s, st, opts = {}) {
  const openTasks = (s.business[st.key] || []).filter((t) => ['pending', 'ready', 'in_progress', 'in_review'].includes(t.status))
  const sceneName = opts.sceneName || BAR_SCENE[state] || 'open-unsettled'
  const segment = segmentOf(st, s.stageTotal)
  const acts = stageActions(st, openTasks, { settleRunning: sceneName === 'settling', dataError: state === 'error', segment, stageTotal: s.stageTotal })
  const disableAttr = (can, why) => (can ? '' : ` disabled title="${esc(why)}" aria-describedby="decision-reason"`)

  // 底栏「推进」「结算」与决定区同一组派生：同一屏不允许出现两个结论
  let settleDisabledWhy = '只有进行中的阶段能结算'
  if (acts.dataError) settleDisabledWhy = '阶段数据没读全：先重试'
  else if (acts.settleRunning) settleDisabledWhy = '结算任务在跑：平台会复用同一张，不会重复派'
  else if (acts.settled) settleDisabledWhy = '这一段已经结算过：要再来一次用「重新结算」'

  const body =
    state === 'loading'
      ? `<div class="drawer-body">${skLines(3)}<div class="sk" style="height:120px"></div>${skLines(3)}<div class="sk" style="height:160px"></div></div>`
      : `<div class="drawer-body">
          ${state === 'error' ? banner('阶段加载失败：阶段数据没读全，动作先禁用（GET /v1/stages）') : ''}
          ${settlementBlock(sceneName, st, false, s)}
          ${decisionBlock(st, acts)}
          <div class="stage-panel-section"><div class="section-head"><span class="section-title">时间线</span><span class="section-count">阶段动作流水</span></div>${timeline(sceneName, st, acts.closing)}</div>
          ${panelTasks(s, st)}
        </div>`
  return `<aside class="drawer stage-panel" role="dialog" aria-label="阶段：${esc(st.label)}">
    <header class="drawer-head">
      <span class="panel-head-ordinal">#${st.ordinal}</span>
      <h2 class="panel-head-label">${esc(st.label)}</h2>
      ${stagePill(st)}
      <span class="panel-head-note">第 ${st.ordinal} / ${s.stageTotal} 段 · echuan-1</span>
      <button class="icon-btn" type="button" aria-label="关闭阶段面板">✕</button>
    </header>
    ${body}
    <div class="drawer-foot">
      <button class="btn btn-ghost" type="button">关闭</button>
      <span style="margin-left:auto"></span>
      ${acts.isOpen ? `<button class="btn btn-ghost foot-settle" type="button"${disableAttr(acts.canSettle, settleDisabledWhy)}>结算</button>` : ''}
      ${acts.showRollback ? `<button class="btn" type="button"${disableAttr(acts.canRollback, '只有进行中或已完成的阶段能回退')}>回退</button>` : ''}
      ${acts.isOpen ? `<button class="btn btn-primary" type="button"${disableAttr(acts.canAdvance, acts.reason)}>${acts.advanceLabel}</button>` : ''}
    </div>
  </aside>`
}

/* ---------------- 屏幕 ---------------- */

function boardPage() {
  const sceneName = BAR_SCENE[state] || 'open-unsettled'
  const s = scene(sceneName)
  const tasks = Object.values(s.business).flat()
  return `<section class="page">
    ${pageHead(s)}
    ${stageBar(s)}
    ${board(tasks, { loading: state === 'loading' })}
  </section>`
}

function stagePanelPage() {
  const [sceneName, stageKey] = PANEL_TARGET[state] || PANEL_TARGET.default
  const s = scene(sceneName)
  const tasks = Object.values(s.business).flat()
  return `${shell(`<section class="page">${pageHead(s)}${stageBar(s)}${board(tasks)}</section>`)}
    <div class="scrim"></div>
    ${stagePanel(s, s.stages[stageKey], { sceneName })}`
}

function stagePanelBackground(s, opts = {}) {
  const tasks = Object.values(s.business).flat()
  return shell(`<section class="page">${pageHead(s, opts)}${stageBar(s)}${board(tasks)}</section>`)
}

function rollbackPage() {
  const sceneName = state === 'empty' ? 'fresh' : 'rollback-two-done'
  const s = scene(sceneName)
  const stage = s.stages[state === 'empty' ? 'intake' : 'delivery']
  const targets = state === 'empty' ? [] : [s.stages.solution, s.stages.intake]
  const rows = targets.length
    ? targets
        .map(
          (t, i) => `<button class="target-row" type="button" data-checked="${i === 0 && state !== 'error'}" ${state === 'error' && i === 0 ? 'data-disabled="true"' : ''}>
            <span class="target-radio"></span>
            <span class="target-main"><span class="target-title">#${t.ordinal} ${esc(t.label)}</span><span class="target-meta">已完成 ${esc(t.done_at)} · ${esc(t.decided_by)} 推进</span></span>
            ${t.settled_at ? '<span class="target-flag">已结算</span>' : ''}
          </button>`,
        )
        .join('')
    : emptyBlock('暂时没有可以回退的目标', '回退只能退到「已完成」的阶段。这个项目还没有完成的阶段：先把进行中的这一段推进，或者等它完成。')

  const impact =
    state === 'empty'
      ? ''
      : `<div class="banner" data-tone="info">
          <span>#2 方案 将重新开始（进行中）；下游 #3 实施 退回待开始。实施的 3 个任务保留原样，但暂停派单，等这一段重新开始后自动可领。结算里归属「方案」的 2 条问题会带进编排任务正文。</span>
        </div>`

  return `${stagePanelBackground(s)}
    <div class="scrim"></div>
    ${stagePanel(s, stage, { sceneName })}
    <div class="modal-layer">
      <div class="modal-card" role="dialog" aria-label="回退阶段">
        <header class="modal-head"><h2 class="modal-title">回退到哪个阶段？</h2><span style="margin-left:auto"></span><button class="icon-btn" type="button" aria-label="关闭">✕</button></header>
        <div class="modal-body">
          ${state === 'error' ? banner('目标阶段已经不是已完成了，可能刚被回退（409 stage_not_done）', '刷新可回退阶段') : ''}
          <div>
            <span class="field-label">选目标阶段</span>
            <div class="target-list">${rows}</div>
            <p class="field-hint">只列已完成的阶段。目标阶段会重新变成进行中，它的下游一律退回待开始。</p>
          </div>
          <div class="form-row">
            <span class="field-label">回退理由（可空）</span>
            <textarea class="textarea" rows="2" ${state === 'submitting' || state === 'empty' ? 'disabled' : ''}>${state === 'empty' ? '' : '并发口径不一致，需要回到方案段重新定'}</textarea>
            <p class="field-hint">理由会写进这张回退编排任务的正文，编排 agent 据此重新安排这一段。</p>
          </div>
          ${identityLine(false, '回退')}
          ${impact}
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button" ${state === 'submitting' ? 'disabled' : ''}>取消</button>
          <span style="margin-left:auto"></span>
          <button class="btn btn-danger" type="button" ${state === 'submitting' ? 'disabled' : state === 'empty' || state === 'error' ? 'disabled' : ''}>${state === 'submitting' ? '回退中…' : '回退'}</button>
        </div>
      </div>
    </div>`
}

function advancePage() {
  const unset = state === 'identity-unset'
  const sceneName = state === 'settle-required' || unset ? 'open-unsettled' : state === 'open-cards' ? 'settled-open' : state === 'last' ? 'advance-last' : 'settled-clear'
  const s = scene(sceneName)
  const stage = s.stages[state === 'last' ? 'delivery' : 'solution']
  const openTasks = (s.business.solution || []).filter((t) => ['pending', 'ready', 'in_progress', 'in_review'].includes(t.status))

  let title = '推进到「#3 实施」？'
  let body = ''
  if (state === 'settle-required') {
    body = `<div class="banner" data-tone="warning"><span>这条阶段还没有结算结果，先结算再推进（409 settle_required）。推进不再带结算参数：结算结果必须在阶段上。</span></div>`
  } else if (state === 'open-cards') {
    body = `<div class="banner" data-tone="danger"><span>还有 ${openTasks.length} 个未完成业务任务，先处理完再推进（409 stage_has_open_cards）。平台任务（编排/结算）不算在内。</span></div>
      <div class="tl-chips">${openTasks.map((t) => `<span class="chip-warn">⚠ ${esc(t.id)}</span>`).join('')}</div>`
  } else if (state === 'stale') {
    body = `<div class="banner" data-tone="warning"><span>这个阶段已经不在进行中了（可能在另一个窗口被推进或回退，409 stage_not_open）。</span></div>`
  } else if (state === 'last') {
    title = '完成最后一个阶段？'
    // 正文沿用既有那句（讲项目侧事实与既有出口），不改写成「完成后项目关闭」（PRD §4.2）
    body = `<div class="banner" data-tone="info"><span>这是最后一个阶段。完成后项目里没有进行中的阶段：新建任务前先关闭项目，或回退到某一段继续。</span></div>
      <ul class="precheck"><li>已结算（11-26 15:10）</li><li>业务任务全部完成</li></ul>
      ${identityLine(unset, '完成')}`
  } else if (unset) {
    body = `<div class="banner" data-tone="warning"><span>还没有设定你是谁：推进会把决定写进阶段流水（决定人自述字段），先在页头设定身份再推进。</span></div>
      <ul class="precheck"><li>已结算（11-26 14:02）</li><li>业务任务全部完成</li></ul>
      ${identityLine(true)}`
  } else {
    body = `<div class="banner" data-tone="info"><span>#2 方案 将标为已完成。#3 实施 变成进行中，平台给它建一张编排任务，编排 agent 会按白名单安排这一段的活。这一段的交接事项与问题清单会传给下一段，不用再抄一遍。</span></div>
      <ul class="precheck"><li>已结算（11-26 14:02）</li><li>业务任务全部完成</li></ul>
      ${identityLine(false)}`
  }

  const primary =
    state === 'settle-required'
      ? '<button class="btn btn-primary" type="button">去结算</button>'
      : state === 'open-cards'
        ? '<button class="btn" type="button">去取消任务</button>'
        : state === 'stale'
          ? '<button class="btn btn-primary" type="button">刷新阶段</button>'
          : unset
            ? '<button class="btn btn-primary" type="button">去设定身份</button>'
            : `<button class="btn btn-primary" type="button">${state === 'last' ? '完成' : '推进'}</button>`

  const advanceDisabled =
    unset || state === 'settle-required' || state === 'open-cards' || state === 'stale'
      ? ' disabled title="' + (unset ? '先在页头设定身份' : '这条阶段当前不能推进') + '"'
      : ''

  return `${stagePanelBackground(s, { identity: !unset })}
    <div class="scrim"></div>
    ${stagePanel(s, stage, { sceneName })}
    <div class="modal-layer">
      <div class="modal-card" data-size="sm" role="dialog" aria-label="推进确认">
        <header class="modal-head"><h2 class="modal-title">${title}</h2><span style="margin-left:auto"></span><button class="icon-btn" type="button" aria-label="关闭">✕</button></header>
        <div class="modal-body">${body}</div>
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button">取消</button>
          <span style="margin-left:auto"></span>
          ${primary}
        </div>
      </div>
    </div>
    `
}

/** 弹层里的身份只读行：显示「以谁的身份推进/回退」+ 可点开改 */
function identityLine(unset, verb = '推进') {
  if (unset) {
    return `<div class="identity-line" data-state="unset">
      <span class="identity-dot"></span>
      <span>身份未设定：这会让${verb}不可用</span>
      <button class="linkish" type="button">去页头设定</button>
    </div>`
  }
  return `<div class="identity-line">
    <span class="identity-dot"></span>
    <span>以 <strong>zhang</strong> 身份${verb}</span>
    <button class="linkish" type="button">改</button>
  </div>`
}
function tasksPage() {
  const sceneName = state === 'empty' ? 'fresh' : state === 'no-open-stage' ? 'last-done' : 'open-unsettled'
  const s = scene(sceneName)
  const list = ['intake', 'solution', 'delivery'].map((k) => s.stages[k])
  const totalBiz = Object.values(s.business).flat().length
  const totalPlat = Object.values(s.platform).flat().length

  const groups = list
    .map((st) => {
      const biz = s.business[st.key] || []
      const plat = s.platform[st.key] || []
      const bizGroups = GROUP_ORDER.map((status) => {
        const items = biz.filter((t) => t.status === status)
        if (!items.length) return ''
        return `<div class="task-groups"><div class="task-group-head">${TASK_STATUS[status].label}<span>${items.length}</span></div><div class="grid-cards">${items.map(taskCard).join('')}</div></div>`
      }).join('')
      const platRows = plat.length
        ? `<div class="plat-list">${plat
            .map((p) => `<button class="plat-row" type="button"><span class="plat-line1">${platBadge(p.kind)}<span class="plat-name" title="${esc(p.title)}">${esc(p.title)}</span></span><span class="plat-line2">${pill(p.status)}<span class="plat-id">${esc(p.id.slice(0, 14))}…</span><span>${esc(p.at)}</span></span></button>`)
            .join('')}</div>`
        : `<p class="col-empty">这一段还没有平台任务</p>`
      const laneNote =
        st.status === 'pending'
          ? `<p class="stage-group-note">${st.suspended ? '被上游回退：历史任务原样保留，等这一段重新开始才会被派单。' : '这一段还没开始，任务暂不派单。'}</p>`
          : ''
      return `<section class="card stage-group" data-live="${st.status === 'open'}">
        <div class="stage-group-head">
          <span class="stage-group-title"><span class="panel-head-ordinal">#${st.ordinal}</span>${esc(st.label)}${stagePill(st)}</span>
          <span class="stage-group-count">${biz.length} 个业务任务 · ${plat.length} 个平台任务</span>
          <span class="stage-group-action"><button class="btn" type="button">打开阶段</button></span>
        </div>
        ${laneNote}
        <div class="stage-group-body">
          <div class="stage-group-lane">${biz.length ? bizGroups : '<p class="col-empty">这一段还没有业务任务</p>'}</div>
          <div class="stage-group-lane">
            <div class="panel-lane-head"><span class="section-title" style="font-size:var(--text-small-size)">编排过程</span><span class="panel-lane-note">平台任务</span></div>
            ${platRows}
          </div>
        </div>
      </section>`
    })
    .join('')

  const loading = state === 'loading'
  const body = loading
    ? `<section class="card">${skLines(4)}<div class="sk" style="height:120px"></div></section>`
    : state === 'empty'
      ? emptyBlock('还没有业务任务', '这一段的编排任务在跑：编排 agent 会按白名单安排任务，你也可以直接新建。', '新建任务')
      : groups

  return `<section class="page">
    ${pageHead(s, { segmented: 'stages' })}
    ${state === 'error' ? banner('任务加载失败：保留上次数据（GET /v1/tasks）') : ''}
    ${state === 'no-open-stage' ? `<div class="banner" data-tone="info"><span>没有进行中的阶段：新建任务前请先关闭项目。历史任务与平台任务照常可读。</span><span class="spacer"></span><button class="btn" type="button">关闭项目</button></div>` : ''}
    ${stageBar(s, { hideNote: state === 'no-open-stage' })}
    <div class="board-bar"><span>${list.length} 段 · ${totalBiz} 个业务任务 · ${totalPlat} 个平台任务</span><span>平台任务单独成栏，不混进业务任务清单</span></div>
    ${body}
  </section>`
}

function taskDetailPage() {
  const sceneName = state === 'orchestrate' ? 'done-panel' : 'settled-open'
  const s = scene(sceneName)
  const biz = (s.business.solution || []).find((t) => t.status === 'in_review') || (s.business.solution || [])[0]
  const platSettle = { ...(s.platform.solution || []).find((p) => p.kind === 'settle'), platform: true }
  const platOrch = { ...(s.platform.solution || [])[0], platform: true }

  const isOrchestrate = state === 'orchestrate'
  const isSettle = state === 'settle'
  const record = state === 'stage-record'
  const task = isSettle ? platSettle : isOrchestrate ? platOrch : biz
  const stage = s.stages.solution

  const head = `<header class="drawer-head">
    <h2 class="drawer-title" style="min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc(task.title)}</h2>
    ${isSettle ? platBadge('settle') : isOrchestrate ? platBadge('orchestrate') : ''}
    <span style="margin-left:auto"></span>
    <button class="icon-btn" type="button" aria-label="关闭">✕</button>
  </header>`

  const tabs = `<div class="tabbar-holder"><span class="segmented" role="group" aria-label="任务视图">
    <button type="button" aria-pressed="${record ? 'false' : 'true'}">详情</button>
    <button type="button" aria-pressed="${record ? 'true' : 'false'}">阶段记录</button></span></div>`

  const meta = `<div class="meta-grid">
    <div class="meta-item"><span class="meta-label">状态</span><span class="meta-value">${pill(task.status)}</span></div>
    <div class="meta-item"><span class="meta-label">任务类型</span><span class="meta-value">${isSettle ? platBadge('settle') : isOrchestrate ? platBadge('orchestrate') : kindBadge(task.kind)}</span></div>
    <div class="meta-item"><span class="meta-label">阶段</span><span class="meta-value" style="display:flex;gap:var(--space-2);align-items:center">#2 方案 ${stagePill(stage)}</span></div>
    <div class="meta-item"><span class="meta-label">尝试</span><span class="meta-value">${task.attempt || '—'}</span></div>
    <div class="meta-item"><span class="meta-label">优先级</span><span class="meta-value">P${task.priority || 60}</span></div>
  </div>`

  const stageRecord = `<div class="drawer-body">
    <div class="meta-grid" style="grid-template-columns:repeat(auto-fit,minmax(140px,1fr))">
      <div class="meta-item"><span class="meta-label">阶段</span><span class="meta-value">#2 方案 ${stagePill(stage)}</span></div>
      <div class="meta-item"><span class="meta-label">结算时间</span><span class="meta-value">${esc(stage.settled_at)}</span></div>
      <div class="meta-item"><span class="meta-label">结算人</span><span class="meta-value">${esc(stage.settled_by)}</span></div>
    </div>
    ${settlementBlock(sceneName, stage, true)}
    <div class="stage-panel-section"><div class="section-head"><span class="section-title">时间线</span><span class="section-count">阶段动作流水</span></div>${timeline(sceneName, stage)}</div>
    <div class="banner" data-tone="info"><span>推进 / 回退 / 结算都是**阶段**上的决定，在阶段面板里做。</span><span class="spacer"></span><button class="btn btn-primary" type="button">打开阶段</button></div>
  </div>`

  const detail = `<div class="drawer-body">
    ${state === 'error' ? banner('详情加载失败：保留上次数据（GET /v1/tasks）') : ''}
    ${state === 'loading' ? skLines(5) : ''}
    ${meta}
    ${isOrchestrate ? `<div class="banner" data-tone="info"><span>这是平台在进入「方案」时创建的<strong>编排任务</strong>：编排 agent 用它安排本阶段的业务任务。评审通过 = 安排没问题；驳回 = 让它重排。</span></div>` : ''}
    ${isSettle ? `<div class="banner" data-tone="info"><span><strong>结算任务</strong>交付即完成，结果已经写进阶段记录，这里不需要审批。要改结果，去阶段面板点「重新结算」。</span></div>` : ''}
    ${!isSettle && !isOrchestrate && state !== 'loading' ? `<div class="review"><span class="section-title">评审</span>
      <label class="field">驳回原因（驳回必填）<textarea class="textarea" placeholder="写清缺口与需要改的地方"></textarea></label></div>` : ''}
    <section class="section"><div class="section-head"><span class="section-title">附件</span><span class="section-count">1 个 · 可在线读正文</span></div>
      <button class="att-row" type="button"><span class="kind">输出</span><span class="att-name">${isSettle ? '阶段结算 JSON（handoff_md + issues）' : '阶段编排说明（建了哪些任务、为什么）'}</span><span class="att-meta">report</span></button>
    </section>
    <section class="section"><div class="section-head"><span class="section-title">任务描述</span></div>
      <div class="markdown">${isSettle
        ? '<p>汇总本阶段全部业务任务与产物，交一份结算 JSON：交接事项（handoff_md）+ 问题清单（issues[]，每条带归属阶段）。</p>'
        : isOrchestrate
          ? '<p>读上一段的交接事项与现有任务清单，用 echuan_task_create 把本阶段该干的活建出来；受上游变更影响的逐条判断。</p>'
          : '<p>给看板页头加阶段条与阶段面板，让人能在阶段上看到结算结果并做推进/回退。</p>'}</div>
    </section>
  </div>`

  const foot = record
    ? `<div class="drawer-foot"><button class="btn btn-ghost" type="button">关闭</button><span style="margin-left:auto"></span><button class="btn btn-primary" type="button">打开阶段</button></div>`
    : isSettle
    ? `<div class="drawer-foot"><button class="btn btn-ghost" type="button">关闭</button><span style="margin-left:auto"></span><button class="btn" type="button">打开阶段记录</button></div>`
    : isOrchestrate
      ? `<div class="drawer-foot"><button class="btn btn-ghost" type="button">关闭</button><span style="margin-left:auto"></span><button class="btn" type="button">打开阶段记录</button></div>`
      : `<div class="drawer-foot"><button class="btn btn-ghost" type="button">取消</button><span style="margin-left:auto"></span><button class="btn" type="button">驳回</button><button class="btn btn-primary" type="button">通过并关闭</button></div>`

  return `${shell(`<section class="page">${pageHead(s)}${stageBar(s)}${board(Object.values(s.business).flat())}</section>`)}
    <div class="scrim"></div>
    <aside class="drawer" role="dialog" aria-label="任务详情">
      ${head}
      <div style="padding:var(--space-3) var(--space-5);border-bottom:1px solid var(--color-border-subtle)">${tabs}</div>
      ${record ? stageRecord : detail}
      ${foot}
    </aside>`
}

function createTaskPage() {
  const sceneName = state === 'no-open-stage' ? 'last-done' : 'open-unsettled'
  const s = scene(sceneName)
  const openStage = s.stages.solution
  const can = state !== 'no-open-stage'

  const form = can
    ? `<div class="form-grid">
        <div class="form-row" data-span="2">
          <div class="select-wrap">
            <span class="field-label">任务类型</span>
            <button class="select-trigger" type="button" ${state === 'loading' ? 'disabled' : ''}>
              ${state === 'loading' ? '正在读取这一段的类型白名单' : '方案'}<span class="select-caret">▾</span>
            </button>
            ${state === 'loading'
              ? ''
              : `<div class="select-menu" data-static="true" role="listbox" aria-label="任务类型">
                  <span class="select-opt" data-selected="true">方案</span>
                  <span class="select-opt">拆解</span>
                </div>`}
            <p class="field-hint">只列当前进行中阶段「方案」白名单里的任务类型：方案 / 拆解。</p>
          </div>
        </div>
        <div class="form-row" data-span="2"><span class="field-label">标题</span><input class="input" value="回退弹层：影响提示与目标选择" /></div>
        <div class="form-row"><span class="field-label">优先级</span><input class="input" value="55" /></div>
        <div class="form-row"><span class="field-label">归属阶段</span><input class="input" value="#2 方案（进行中）" disabled /></div>
        <div class="form-row" data-span="2"><span class="field-label">任务说明（markdown）</span><textarea class="textarea" rows="3">把回退弹层做出来：从 done 阶段里选目标 + 理由可空 + 影响提示（下游退回待开始、任务保留但暂停派单）。</textarea></div>
      </div>`
    : emptyBlock('没有进行中的阶段', '新建任务必须挂在一个进行中的阶段上。项目已经走完全部阶段：关闭项目，或回退到某一段再继续。', '关闭项目')

  return `${shell(`<section class="page">${pageHead(s)}${stageBar(s)}${board(Object.values(s.business).flat())}</section>`)}
    <div class="scrim"></div>
    <div class="modal-layer">
      <div class="modal-card" role="dialog" aria-label="新建任务">
        <header class="modal-head">
          <div><h2 class="modal-title">新建任务</h2><p class="modal-sub">${can ? '归属：#2 方案（进行中）' : '归属：没有进行中的阶段'}</p></div>
          <span style="margin-left:auto"></span><button class="icon-btn" type="button" aria-label="关闭">✕</button>
        </header>
        <div class="modal-body">
          ${state === 'error' ? banner('「拆解」不在进行中的阶段「方案」的白名单里，可选：方案（409 kind_not_in_stage）', '重新读取类型') : ''}
          ${state === 'loading' ? `<p class="settle-sub">${esc(openStage.label)} · 白名单读取中</p>` : ''}
          ${form}
        </div>
        <div class="modal-foot">
          <button class="btn btn-ghost" type="button">取消</button>
          <span style="margin-left:auto"></span>
          <button class="btn btn-primary" type="button" ${can && state !== 'loading' ? '' : 'disabled'}>创建</button>
        </div>
      </div>
    </div>`
}

/* ---------------- mount ---------------- */

const PAGES = {
  'stage-bar': boardPage,
  'stage-panel': stagePanelPage,
  'rollback-dialog': rollbackPage,
  'advance-confirm': advancePage,
  tasks: tasksPage,
  'task-detail': taskDetailPage,
  'create-task': createTaskPage,
}

const INNER_ONLY = new Set(['stage-bar', 'tasks'])
const rendered = (PAGES[screen] || boardPage)()
document.getElementById('root').innerHTML = INNER_ONLY.has(screen) ? shell(rendered) : rendered

/* 证据在条尾：rolled-back 时把阶段条滚到最左，demo 里三段都可见（不裁切） */
if (screen === 'stage-bar' || screen === 'tasks') {
  const bar = document.querySelector('.stagebar')
  if (bar) bar.scrollLeft = 0
}
