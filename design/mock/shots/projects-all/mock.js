/* 驿传 Echuan 设计原型：全局项目列表屏（issue #289，屏名 projects-all）。
   与其它屏同构：状态 / 主题由 URL 参数驱动，截图脚本只传 state/theme。
   状态矩阵七个（design/screens/projects-all.md §状态矩阵）：
     default / loading / error / filtered-empty / loading-more / load-more-error / no-more */

const params = new URLSearchParams(location.search)
const state = params.get('state') || 'default'
const theme = params.get('theme') || 'dark'

document.documentElement.dataset.state = state
document.documentElement.dataset.theme = theme

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]))

/* ---------------- fixtures ----------------
 * 规模取今天的实测：13 个项目、其中 3 个进行中、分属 3 个产品；
 * 四个产品下都有 #1（echuan-1 / dsh-agent-dev-1 / github-skill-1 / sanding-1），
 * 所以序号列必须与「所属产品」同看才不歧义（§列构成）。
 * 列表顺序 = 创建时间倒序（新建在前）；序号取产品内序号 seq_no，不代表全局顺序。
 * productName 留空的那一条演示「产品名取不到 → 退回产品编号」分支。 */
const PROJECTS = [
  { id: 'echuan-6', name: '全局项目列表入口（issue #289）', seq: 6, product: 'echuan', productName: '驿传 Echuan', status: 'open', updated: '12-13 04:57' },
  { id: 'dsh-agent-dev-4', name: '卡4·行为验收：分层已生效', seq: 4, product: 'dsh-agent-dev', productName: 'dsh 开发代理', status: 'open', updated: '12-13 04:12' },
  { id: 'github-skill-2', name: '技能包发布流水线', seq: 2, product: 'github-skill', productName: '', status: 'open', updated: '12-12 22:30' },
  { id: 'echuan-5', name: '工作流配置化：阶段与白名单', seq: 5, product: 'echuan', productName: '驿传 Echuan', status: 'closed', updated: '12-11 18:20' },
  { id: 'dsh-agent-dev-3', name: '任务卡模板与看板列折叠', seq: 3, product: 'dsh-agent-dev', productName: 'dsh 开发代理', status: 'closed', updated: '12-10 16:05' },
  { id: 'echuan-4', name: '移动端底部导航与触控目标', seq: 4, product: 'echuan', productName: '驿传 Echuan', status: 'closed', updated: '12-09 11:42' },
  { id: 'github-skill-1', name: '技能注册与安装脚本', seq: 1, product: 'github-skill', productName: '', status: 'closed', updated: '12-08 09:15' },
  { id: 'echuan-3', name: '附件预览与降级', seq: 3, product: 'echuan', productName: '驿传 Echuan', status: 'closed', updated: '12-06 20:31' },
  { id: 'dsh-agent-dev-2', name: '评审门禁与驳回原因', seq: 2, product: 'dsh-agent-dev', productName: 'dsh 开发代理', status: 'closed', updated: '12-05 14:08' },
  { id: 'echuan-2', name: '自动刷新与观测量', seq: 2, product: 'echuan', productName: '驿传 Echuan', status: 'closed', updated: '12-04 10:22' },
  { id: 'sanding-1', name: '散钉：简历解析流水线', seq: 1, product: 'sanding', productName: '散钉', status: 'closed', updated: '12-03 17:40' },
  { id: 'dsh-agent-dev-1', name: '子 agent 自主加载判断', seq: 1, product: 'dsh-agent-dev', productName: 'dsh 开发代理', status: 'closed', updated: '12-02 13:55' },
  { id: 'echuan-1', name: 'Web UI 重做（issue #76）', seq: 1, product: 'echuan', productName: '驿传 Echuan', status: 'closed', updated: '12-01 09:30' },
]

const PAGE_SIZE = 10
const OPEN_ROWS = PROJECTS.filter((p) => p.status === 'open')

/* ---------------- atoms ---------------- */

const statusPill = (status) =>
  status === 'open'
    ? '<span class="pill" data-tone="info"><i class="pill-dot"></i>进行中</span>'
    : '<span class="pill" data-tone="neutral"><i class="pill-dot"></i>已关闭</span>'

/* 所属产品 chip：有产品名显示名，取不到显示编号（mono，data-fallback）+ title 兜住全值 */
const productChip = (p) =>
  p.productName
    ? `<span class="prod-chip">${esc(p.productName)}</span>`
    : `<span class="prod-chip" data-fallback="true" title="产品名取不到，显示产品编号">${esc(p.product)}</span>`

const rowHtml = (p) => `<tr data-project="${esc(p.id)}">
      <td data-label="序号"><span class="mono">#${p.seq}</span></td>
      <td data-label="项目"><div class="cell-project"><div class="row-title"><span class="row-name">${esc(p.name)}</span>${productChip(p)}</div><div class="row-sub mono">${esc(p.id)}</div></div></td>
      <td data-label="状态">${statusPill(p.status)}</td>
      <td data-label="更新时间"><span class="mono">${esc(p.updated)}</span></td>
      <td data-label="操作"><div class="row-actions">
        <button class="btn" type="button">打开看板</button>
        <button class="btn btn-ghost" type="button">${p.status === 'open' ? '关闭' : '重开'}</button>
      </div></td>
    </tr>`

const table = (list) => `<div class="card"><table class="table table-pj">
      <colgroup><col class="col-seq" /><col /><col class="col-status" /><col class="col-time" /><col class="col-act" /></colgroup>
      <thead><tr><th>序号</th><th>项目</th><th>状态</th><th>更新时间</th><th>操作</th></tr></thead>
      <tbody>${list.map(rowHtml).join('')}</tbody>
    </table></div>`

/* 分页区：只有按钮，不出现任何「共 N 个 / 已加载 N 个」计数（页头不显示总数，口径一致）；
   已无更多时整块不渲染（连「没有更多了」文案也不留，见 §状态矩阵 no-more）。 */
const pager = (kind) => {
  if (kind === 'none') return ''
  if (kind === 'loading') return '<div class="pager"><button class="btn" type="button" disabled aria-busy="true">加载中…</button></div>'
  return '<div class="pager"><button class="btn" type="button">加载更多</button></div>'
}

const banner = (text, action = '重试') => `
  <div class="banner" data-tone="danger" role="alert">
    <span>${esc(text)}</span><span class="spacer"></span>
    <button class="btn" type="button">${esc(action)}</button>
  </div>`

const skeletonCards = (n) => Array.from({ length: n }, () => '<div class="sk sk-card"></div>').join('')

/* 筛选下拉：除首屏 loading / error 外常驻（§状态矩阵），选项文案沿用产品下那套 */
const FILTERS = [
  { value: 'open', label: '进行中' },
  { value: 'all', label: '全部状态' },
  { value: 'closed', label: '已关闭' },
]
const statusSelect = (current) => `<select class="select" aria-label="按状态筛选">${FILTERS.map(
  (f) => `<option value="${f.value}"${f.value === current ? ' selected' : ''}>${f.label}</option>`,
).join('')}</select>`

/* ---------------- shell ---------------- */

/* 四项一级导航（issue #289 结论 1）：侧栏 收件箱 / 产品 / 项目 / 执行节点；
   本屏是从「项目」进入的项目列表，当前项 = 项目；面包屑首段 = 项目。 */
const shell = (body) => `
  <div class="app">
    <aside class="sidebar">
      <div class="brand"><span class="brand-mark">驿</span><span>驿传</span></div>
      <nav class="side-nav">
        <a class="nav-item" href="#/inbox"><span class="nav-icon">✉</span><span>收件箱</span></a>
        <a class="nav-item" href="#/products"><span class="nav-icon">◫</span><span>产品</span></a>
        <a class="nav-item is-active" href="#/projects"><span class="nav-icon">▤</span><span>项目</span></a>
        <a class="nav-item" href="#/workers"><span class="nav-icon">◉</span><span>执行节点</span></a>
      </nav>
      <div class="side-foot">v0.1 · 单二进制 · 内网</div>
    </aside>
    <div class="main">
      <header class="topbar">
        <nav class="crumbs"><span>项目</span></nav>
        <div class="topbar-actions">
          <button class="btn btn-ghost" type="button">刷新</button>
        </div>
      </header>
      ${body}
    </div>
  </div>
  <nav class="tabbar">
    <a class="tab" href="#/inbox"><span>✉</span><span>收件箱</span></a>
    <a class="tab" href="#/products"><span>◫</span><span>产品</span></a>
    <a class="tab is-active" href="#/projects"><span>▤</span><span>项目</span></a>
    <a class="tab" href="#/more"><span>⋯</span><span>更多</span></a>
  </nav>`

/* ---------------- screen ---------------- */

function projectsAllPage() {
  const head = (withFilter) => `<header class="page-head">
      <div><h1 class="page-title">项目</h1></div>
      ${withFilter ? `<div class="page-actions">${statusSelect(withFilter)}</div>` : ''}
    </header>`

  if (state === 'loading') {
    return `<section class="page">${head(false)}
      <div class="card sk-list">${skeletonCards(3)}</div>
    </section>`
  }

  if (state === 'error') {
    return `<section class="page">${head(false)}
      ${banner('加载失败：服务不可用（GET /v1/projects）')}
    </section>`
  }

  if (state === 'filtered-empty') {
    return `<section class="page">${head('open')}
      <div class="card"><div class="empty"><p class="empty-title">没有符合筛选条件的项目</p></div></div>
    </section>`
  }

  if (state === 'loading-more') {
    return `<section class="page">${head('all')}
      ${table(PROJECTS.slice(0, PAGE_SIZE))}
      ${pager('loading')}
    </section>`
  }

  if (state === 'load-more-error') {
    return `<section class="page">${head('all')}
      ${table(PROJECTS.slice(0, PAGE_SIZE))}
      ${banner('加载更多失败：连接超时（GET /v1/projects）')}
      ${pager('more')}
    </section>`
  }

  if (state === 'no-more') {
    /* 已无更多：上一次「加载更多」取回 0 条 → 分页区整块消失（无按钮、无「没有更多」文案）。
       图取「已关闭」10 行取完之后的样子：卡片下缘齐平，桌面/平板不需要滚动就能看见「底部什么都没有」。 */
    return `<section class="page">${head('closed')}
      ${table(PROJECTS.filter((p) => p.status === 'closed'))}
    </section>`
  }

  return `<section class="page">${head('open')}
      ${table(OPEN_ROWS)}
  </section>`
}

const SCREENS = { 'projects-all': projectsAllPage }

document.getElementById('root').innerHTML = shell((SCREENS['projects-all'] || projectsAllPage)())

/* 分页三态把分页区滚进视口：refs 要能看见「加载更多 / 加载中 / 无更多」这一块，
   否则三张图长得一样，验收时无法区分（滚到哪里由这一行决定，不用动画、确定性）。 */
if (['loading-more', 'load-more-error', 'no-more'].includes(state)) {
  const anchor = document.querySelector('.pager') || document.querySelector('.table tbody tr:last-child')
  if (anchor) {
    const bottom = anchor.getBoundingClientRect().bottom + window.scrollY
    const pad = window.matchMedia('(max-width: 767px)').matches ? 88 : 32
    window.scrollTo(0, Math.max(0, bottom - window.innerHeight + pad))
  }
}
