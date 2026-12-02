// features/board/BoardPage —— 看板主路径（`#/projects/:pid/tasks`）
//
// 规格对照：
//   design/screens/board.md      7 列固定枚举 / 列头 sticky + 计数 / done·cancelled 默认折叠 56 竖条 /
//                                in_review 列品牌描边 / 六态矩阵（default·empty·loading·error·collapsed·long-list）
//   design/flows.md F1           看板 → 点卡 → 详情路由；筛选进 URL；折叠偏好存 localStorage；15s 自动刷新
//   design/flows.md F4 M1        移动端列宽 min(86vw,320) + scroll-snap + 列头 sticky + 「第 N / 7 列」指示器
//   design/components.md         只用 ui/ 组件（BoardColumn·TaskCard·StatusPill·KindBadge·SelectField·EmptyState·SkeletonCard）
//
// 分层：本文件不直接 import Mantine 的包（红线，验收用 grep 查 features/pages/components）。
// 错误条复用 features/shell/ErrorBar（T4），列表失败时保留上次数据、不整屏转空（AC4）。
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { api } from '../../api/client'
import type { Project, Stage, Task, TaskStatus } from '../../api/types'
import { useAutoRefresh } from '../../hooks/useAutoRefresh'
import { kindLabelOf, useFlow } from '../../lib/flow'
import { useIdentity } from '../../lib/identity'
import { statusLabel } from '../../lib/labels'
import { REFRESH_INTERVALS, isAutoRefreshEnabled, subscribeAutoRefresh, subscribeListWrite } from '../../lib/refresh'
import { isPlatformKind, openStageOf, stageTitle } from '../../lib/stage'
import { Alert, BoardColumn, Button, ConfirmModal, EmptyState, IdentityBadge, Segmented, SelectField, StageBar, StatusPill, TaskCard } from '../../ui'
import type { SelectOption } from '../../ui'
import { ErrorBar } from '../shell/ErrorBar'
import { BOARD_COLUMNS, readCollapsed, writeCollapsed } from './collapsed'
import { CreateTaskSheet } from './CreateTaskSheet'
import { IdentityDialog } from './IdentityDialog'
import { StageDetailSheet } from './StageDetailSheet'
import { StagesView, VIEW_OPTIONS, normalizeView } from './StagesView'
import { useBoardFilters } from './use-board-filters'
import { useColumnCursor } from './use-column-cursor'
import './board.css'

/**
 * 状态筛选选项：**直接从单一状态表派生**（`lib/labels.ts` 的 `statusLabel`），
 * 顺序与取值复用 `BOARD_COLUMNS`（7 列固定枚举），不在这里维护第二份中文文案。
 *
 * 返工 D1 的由来：这里曾写死「待领取 / 待开工 / 进行中」，与卡片/详情的状态文案分叉；
 * 状态文案只有一份真源，看板列、筛选、详情、收件箱都从它取。
 */
const STATUS_OPTIONS: SelectOption[] = BOARD_COLUMNS.map((status) => ({ value: status, label: statusLabel(status) }))

/** 末段「完成」后那条轻确认的存活时长（验收卡：4 秒自动消失；设计文档写 3 秒，按卡片 4 秒） */
const STAGE_COMPLETED_NOTICE_MS = 4000

/** 卡片的更新时间只显示时分（design/refs 卡片元信息行末尾是 18:12 这样的时间） */
const TIME_FORMAT = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })

function timeOf(value?: string | null): string | undefined {
  if (!value) return undefined
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? undefined : TIME_FORMAT.format(date)
}

const EMPTY_TASKS: Task[] = []
const EMPTY_STAGES: Stage[] = []

type BoardState = 'default' | 'empty' | 'loading' | 'error'

export function BoardPage() {
  const { projectId = '' } = useParams()
  const navigate = useNavigate()
  const flow = useFlow()
  // 类型清单来自 `GET /v1/flow` 的 kinds[]（配置 v3 的任务类型目录，lib/flow 已滤掉平台类型）：
  // 筛选下拉与「新建任务」的类型白名单同源，配置里加了类型（重启后端生效）这里就多一项。
  const kindNames = useMemo(() => flow.kinds.map((kind) => kind.name), [flow.kinds])
  const kindOptions = useMemo<SelectOption[]>(
    () => flow.kinds.map((kind) => ({ value: kind.name, label: kind.label })),
    [flow.kinds],
  )
  const filters = useBoardFilters(kindNames)

  const [project, setProject] = useState<Project | null>(null)
  const [collapsed, setCollapsed] = useState<TaskStatus[]>(readCollapsed)
  const [createOpen, setCreateOpen] = useState(false)
  // 身份（自述，localStorage 记忆）：为空时阶段动作全部禁用并给原因——所以它同时是页头状态与动作开关
  const identity = useIdentity()
  const [identityOpen, setIdentityOpen] = useState(false)
  const [projectActionError, setProjectActionError] = useState('')
  const [closeOpen, setCloseOpen] = useState(false)
  // 末段「完成」成功后的轻确认（issue #228 / PRD AC8）：一次性提示，4s 自动消失、无动作按钮。
  // 不引入 toast 框架（方案 §11 未决 1 的默认动作）：就是看板里的一条提示，文案只说这一段结束，
  // 不提关闭项目、不说项目收尾——项目状态仍是 open，出口在阶段条尾部（stageNotice 原样不动）。
  const [stageCompleted, setStageCompleted] = useState(false)

  // 阶段条与看板列同一个刷新节拍（15s）：阶段条的数据源只有 GET /v1/stages 一份
  const stagesAuto = useAutoRefresh({
    intervalMs: REFRESH_INTERVALS.tasks,
    scope: `${projectId}|stages`,
    load: () => api.listStages(projectId),
  })
  const stages = stagesAuto.data?.items ?? EMPTY_STAGES
  // 分母取 stage_total（配置阶段总数 M），不取条目数：中间起步的项目只有 M-N+1 行（issue #209 A-3）。
  // 响应还没到时回落到条目数，只为让首帧不是「第 x / 0 段」。
  const stageTotal = stagesAuto.data?.stage_total ?? stages.length
  const stagesLoading = stagesAuto.data === undefined && stagesAuto.error === ''
  const openStage = openStageOf(stages)

  // 阶段面板落 URL（?stage=<stage_id>，可分享、可后退）：关闭 = 清掉该 query，不动 kind/status
  const [searchParams, setSearchParams] = useSearchParams()
  const stageId = searchParams.get('stage') ?? ''
  const gotoStage = useCallback(
    (nextStageId: string) => {
      const next = new URLSearchParams(searchParams)
      if (nextStageId === '') next.delete('stage')
      else next.set('stage', nextStageId)
      setSearchParams(next)
    },
    [searchParams, setSearchParams],
  )

  // 视图切换（G10 定案）：同一路由的渲染分支，写进 URL（可分享、刷新保持），默认 7 列看板。
  // 不新增路由 / 导航项 / 页面组件——导航项、面包屑、地址栏的路径都不变，只有 query 变了。
  const view = normalizeView(searchParams.get('view'))
  const gotoView = useCallback(
    (next: string) => {
      const params = new URLSearchParams(searchParams)
      if (next === 'stages') params.set('view', 'stages')
      else params.delete('view')
      setSearchParams(params)
    },
    [searchParams, setSearchParams],
  )

  // 15s 自动刷新：scope = 项目 + 筛选组合，任一变化即换代（清定时器、立即重拉、丢弃旧代响应）。
  const { data, error, refresh } = useAutoRefresh({
    intervalMs: REFRESH_INTERVALS.tasks,
    scope: `${projectId}|${filters.kind}|${filters.status}`,
    load: () =>
      api.listTasks({
        project_id: projectId,
        kind: filters.kind || undefined,
        status: filters.status || undefined,
        limit: 300,
      }),
  })

  // 写后补拉（issue #129）：详情抽屉里评审提交成功后，`lib/refresh` 的写后信号会广播本项目，
  // 看板收到即 `refresh('write')` —— 在飞则排队、本轮收口补跑 1 次，因此不会与 15s 自动刷新叠发；
  // 该触发不受顶栏「自动刷新」开关影响（开关只管 auto / visible）。没有写入就不会收到信号。
  useEffect(() => subscribeListWrite(projectId, () => refresh('write')), [projectId, refresh])

  // 轻确认自己消失：只挂一个定时器；再完成一次会重置计时，卸载时清掉。
  useEffect(() => {
    if (!stageCompleted) return
    const timer = setTimeout(() => setStageCompleted(false), STAGE_COMPLETED_NOTICE_MS)
    return () => clearTimeout(timer)
  }, [stageCompleted])

  // 顶栏 / 页头要项目名，但它不是看板数据源：单独取，失败也不影响看板渲染（页头回退显示 project_id）。
  useEffect(() => {
    let alive = true
    api
      .getProject(projectId)
      .then((value) => {
        if (alive) setProject(value)
      })
      .catch(() => {
        if (alive) setProject(null)
      })
    return () => {
      alive = false
    }
  }, [projectId])

  // 平台任务（编排 / 结算）**不进看板列**：它们是平台自己派给自己的活，只在阶段面板的
  // 「编排过程」栏与「按阶段」视图里出现（方案 §7.8 / design/screens/tasks.md）。
  // 7 列只放业务任务，页头与看板条的总数也按业务任务算——否则「7 列 · 9 个业务任务」会对不上。
  const tasks = useMemo(() => (data?.items ?? EMPTY_TASKS).filter((task) => !isPlatformKind(task.kind)), [data])

  // 只读口径（方案 §7.4 / E8·E9）：只有项目**确实取到且 status=closed** 才拦「新建任务」。
  // 项目还在取或取数失败（project === null）一律不禁用——不知道状态就不做假拦截，
  // 真撞上后端拦截（409）时由 CreateTaskSheet 给中文错误条（E9）。
  // 除新建任务外的写操作（评审/重置/删除）后端不拦，本页同样不拦（方案 U-02），避免假只读。
  const closed = project?.status === 'closed'
  const productId = project?.product_id ?? ''
  // 末段完成：阶段都读到了但没有一条 open —— 那一刻「新建任务」必须置灰（后端会 409 no_open_stage），
  // 阶段条尾部同时给「全部阶段已完成」提示与关闭项目出口（design/screens/stage-bar.md）。
  const noOpenStage = stages.length > 0 && openStage === null
  const createDisabled = closed || noOpenStage

  /**
   * 阶段条尾部的提示条：项目已关闭 / 全部阶段已完成。
   *
   * 两种情形都指向同一个出口（关闭项目 / 重开项目），所以做成一条而不是两条；
   * 「按阶段查看」不在这里重复给入口：它已经是页头 Segmented 的一档（`?view=stages`），
   * 同一屏不再放第二个入口（design/screens/tasks.md 的 no-open-stage 态）。
   */
  const stageNotice = closed ? (
    <Alert
      tone="info"
      title="项目已关闭"
      actionLabel="重开项目"
      onAction={() => {
        setProjectActionError('')
        void api
          .reopenProject(projectId)
          .then(() => {
            setProject((prev) => (prev ? { ...prev, status: 'open' } : prev))
            stagesAuto.refresh('write')
          })
          .catch((cause: unknown) => setProjectActionError(cause instanceof Error ? cause.message : String(cause)))
      }}
    >
      阶段条照常只读：要接着干，先重开这个项目。
    </Alert>
  ) : noOpenStage ? (
    <Alert tone="info" title="全部阶段已完成" actionLabel="关闭项目" onAction={() => setCloseOpen(true)}>
      这个项目没有进行中的阶段了。新建任务前请先关闭项目；要回到之前某一段改东西，就打开那段做回退。
    </Alert>
  ) : null

  // 归桶 + 列内排序（design/screens/board.md「数据来源」：7 列固定枚举，列内 priority 降序、update_time 降序）。
  // 关键点：status 不在 7 个枚举内的任务**不进任何列**，因此也不进页头/看板条的计数——
  // 页头总数恒等于「七列计数之和」，异常数据不会造成「页头 14、7 列加起来 12」这种对不上的账。
  // 被排除的条目单独提示（不静默丢弃），正常数据下这段提示不出现。
  const { grouped, dropped } = useMemo(() => {
    const map = new Map<TaskStatus, Task[]>()
    for (const column of BOARD_COLUMNS) map.set(column, [])
    let unknown = 0
    for (const task of tasks) {
      const bucket = map.get(task.status)
      if (!bucket) {
        unknown += 1
        continue
      }
      bucket.push(task)
    }
    for (const list of map.values()) {
      list.sort((a, b) => b.priority - a.priority || b.update_time.localeCompare(a.update_time))
    }
    return { grouped: map, dropped: unknown }
  }, [tasks])

  // 已归桶条目数 = 页头总数 = 七列计数之和（AC：三者必须一致）
  const bucketed = tasks.length - dropped

  const cursor = useColumnCursor(BOARD_COLUMNS.length)

  const autoRefreshOn = useSyncExternalStore(subscribeAutoRefresh, isAutoRefreshEnabled, () => true)
  // design/refs 页头第三段是「15s 自动刷新」；开关全局关掉时如实说明（lib/refresh 的单例）
  const refreshLabel = autoRefreshOn
    ? `${Math.round(REFRESH_INTERVALS.tasks / 1000)}s 自动刷新`
    : '自动刷新已关闭'

  // 折叠切换：状态 + 偏好一起更新（写入 localStorage，刷新后保持），顺序按 7 列固定枚举归一。
  const onToggle = useCallback((status: TaskStatus, nextCollapsed: boolean) => {
    setCollapsed((prev) => {
      const result = nextCollapsed
        ? BOARD_COLUMNS.filter((column) => column === status || prev.includes(column))
        : prev.filter((column) => column !== status)
      writeCollapsed(result)
      return result
    })
  }, [])

  // 状态判定（六态里的 default / empty / loading / error 由数据推得；collapsed / long-list 由偏好与数据量表达）
  const loading = data === undefined && error === ''
  const isEmpty = data !== undefined && bucketed === 0
  const state: BoardState = error !== '' && data !== undefined ? 'error' : loading ? 'loading' : isEmpty ? 'empty' : 'default'

  const openTask = (taskId: string) => navigate(`/projects/${projectId}/tasks/${taskId}`)

  const columns = (
    <div
      className="bp-board"
      data-ui="board-scroller"
      ref={cursor.ref}
      // 桌面隐藏滚动条（对齐 design/refs），键盘仍可横向滚动：容器可聚焦 + 方向键。
      tabIndex={0}
      role="group"
      aria-label="看板列（左右方向键横向滚动）"
    >
      {BOARD_COLUMNS.map((status) => {
        const list = grouped.get(status) ?? EMPTY_TASKS
        const isCollapsed = collapsed.includes(status)
        return (
          <BoardColumn
            key={status}
            className="bp-col"
            title={status}
            status={status}
            count={list.length}
            collapsed={isCollapsed}
            accent={status === 'in_review'}
            loading={loading}
            onToggle={(next) => onToggle(status, next)}
          >
            {list.map((task, index) => (
              <TaskCard
                key={task.task_id}
                title={task.title}
                taskId={task.task_id}
                kind={task.kind}
                kindLabel={kindLabelOf(task)}
                status={task.status}
                priority={task.priority}
                attempts={task.attempt}
                maxAttempts={task.max_attempts}
                updatedAt={timeOf(task.update_time)}
                // design/screens/board.md default 态：「P60 待审卡片高亮描边」——
                // in_review 列首卡（本列最高优先级）借 TaskCard 的 focus 变体做强调，不是「当前打开的任务」。
                focused={status === 'in_review' && index === 0}
                onClick={() => openTask(task.task_id)}
              />
            ))}
          </BoardColumn>
        )
      })}
    </div>
  )

  return (
    <div className="bp" data-ui="board" data-board-state={state}>
      <header className="bp-head" data-ui="board-head">
        <div className="bp-head__main">
          {/* design/screens/board.md「结构」：项目名 · 已关闭标识（closed 项目）· 任务数 · 自动刷新提示。
              「已关闭」沿用项目列表的同一枚 StatusPill（status=cancelled / label=已关闭，ProjectsPage.tsx:98），
              不新增变体；文案只说「已关闭」不说「只读」——后端只拦新建任务（方案 R-05 / U-02）。 */}
          <div className="bp-head__line">
            <h1 className="bp-head__title">{project?.name ?? projectId}</h1>
            {closed ? (
              <StatusPill className="bp-head__closed" status="cancelled" label="已关闭" />
            ) : null}
          </div>
          <p className="bp-head__meta">
            <span className="bp-head__id">{projectId}</span>
            <span className="bp-head__sep" aria-hidden="true">
              {' · '}
            </span>
            <span className="bp-head__total" data-ui="board-total">
              {data === undefined ? '—' : `${bucketed} 个任务`}
            </span>
            <span className="bp-head__sep" aria-hidden="true">
              {' · '}
            </span>
            <span className="bp-head__refresh">{refreshLabel}</span>
          </p>
          {/* 身份入口（G7 定案）：放在标题块而不是右侧动作区——右侧会被阶段面板抽屉盖住，
              而「现在以谁的身份操作」必须始终可见。为空时三个阶段动作全部禁用并给原因。 */}
          <div className="bp-head__identity">
            <IdentityBadge identity={identity} onEdit={() => setIdentityOpen(true)} />
            <span className="bp-head__identityHint">结算 / 推进 / 回退会记在这个名字下（自述，不做校验）</span>
          </div>
        </div>
        <div className="bp-head__actions">
          {/* 视图切换（design/screens/tasks.md：页头右上「看板 / 按阶段」，写进 URL、可分享）。
              ui/Segmented 的首个使用方；它只换正文，不动筛选与阶段条。 */}
          <Segmented
            ariaLabel="视图切换：看板 / 按阶段"
            options={VIEW_OPTIONS}
            value={view}
            onChange={gotoView}
          />
          <SelectField
            id="bp-filter-kind"
            label="类型"
            data={kindOptions}
            value={filters.kind || null}
            onChange={(value) => filters.setKind(value ?? '')}
            placeholder="全部类型"
            clearable
          />
          <SelectField
            id="bp-filter-status"
            label="状态"
            data={STATUS_OPTIONS}
            value={filters.status || null}
            onChange={(value) => filters.setStatus(value ?? '')}
            placeholder="全部状态"
            clearable
          />
          {/* E8：closed 项目「新建任务」为原生 disabled（Tab 不可聚焦、点击无动作、零请求），
              hover 用原生 title 说明为什么不能点以及去哪里重开；末段完成（没有 open 阶段）同理。 */}
          <Button
            disabled={createDisabled}
            title={
              closed
                ? '项目已关闭，请先在项目列表重开'
                : noOpenStage
                  ? '没有进行中的阶段：新建任务前请先关闭项目，或回退到某一段'
                  : undefined
            }
            onClick={() => {
              if (createDisabled) return
              setCreateOpen(true)
            }}
          >
            新建任务
          </Button>
        </div>
      </header>

      {/* 阶段条（issue #195）：插在页头与看板列之间，7 列与筛选一概不动。
          它是「这个项目走到第几段」的唯一入口，条上不做任何决定（推进/回退/结算都在面板里）。 */}
      <StageBar
        stages={stages}
        stageTotal={stageTotal}
        loading={stagesLoading}
        error={stagesAuto.error}
        onRetry={() => stagesAuto.refresh()}
        onOpenStage={(stage) => gotoStage(stage.stage_id)}
        notice={stageNotice}
      />

      {/* 末段「完成」后的轻确认：一次性、无动作按钮、4s 自动消失（Alert 自带 role=status）。
          位置与层级在 board.css 的 .bp-flash（桌面右下 / 移动底部），不新增 toast 体系。 */}
      {stageCompleted ? (
        <div className="bp-flash" data-ui="stage-completed-notice">
          <Alert tone="success" title="最后一段已完成" />
        </div>
      ) : null}

      {projectActionError === '' ? null : (
        <Alert tone="danger" title="项目操作失败">
          {projectActionError}
        </Alert>
      )}

      {/* AC4：列表失败保留上次数据 + 错误条，不整屏转空。首拉失败时也没有上次数据，同样只多一条错误条。 */}
      {error === '' ? null : (
        <ErrorBar
          className="bp-error"
          title={data === undefined ? '看板加载失败' : '看板刷新失败，保留上次数据'}
          message={data === undefined ? '还没有取到任何任务，重试一次；自动刷新也会继续重试。' : '当前显示的是上一次成功取到的任务，可以继续操作。'}
          detail={`${error}（GET /v1/tasks）`}
          retryLabel="重试"
          onRetry={() => refresh()}
        />
      )}

      {dropped === 0 ? null : (
        <Alert tone="info" className="bp-notice">
          <span data-ui="board-unknown">
            {dropped} 条任务的状态不在 7 列枚举内，已从看板排除（不计入页头与列计数）
          </span>
        </Alert>
      )}

      {view === 'stages' ? (
        <StagesView
          projectId={projectId}
          stages={stages}
          stagesLoading={stagesLoading}
          filters={{ kind: filters.kind, status: filters.status }}
          createDisabled={createDisabled}
          onCreateTask={() => setCreateOpen(true)}
          onOpenStage={(stage) => gotoStage(stage.stage_id)}
          onOpenTask={openTask}
        />
      ) : null}

      {view === 'stages' || (isEmpty && !loading) ? null : (
        <div className="bp-bar" data-ui="board-bar">
          <span className="bp-bar__total">
            {BOARD_COLUMNS.length} 列 · {data === undefined ? '—' : `${bucketed} 个业务任务`}
            {' '}
          </span>
          <span className="bp-bar__cursor" data-ui="board-cursor">
            第 {cursor.index + 1} / {BOARD_COLUMNS.length} 列 · {BOARD_COLUMNS[cursor.index]}
          </span>
          {/* 口径对齐 design/stage-ui-195：7 列只放业务任务，平台任务去「按阶段」看。
              移动端空间不够，换成横向滑动提示（design/refs 的 board 移动端原文），见 board.css 的断点块。 */}
          <span className="bp-bar__hint bp-bar__hint--platform">平台任务不在看板列里（去「按阶段」看）</span>
          <span className="bp-bar__hint bp-bar__hint--scroll">横向滑动查看后续列</span>
        </div>
      )}

      {view === 'stages' ? null : isEmpty && !filters.active ? (
        // E8：closed 项目不提供「新建任务」（后端必拒），空态下一步改成回项目列表重开；
        // open 项目保持原动作不变（design/screens/board.md「状态矩阵 · empty」）。
        closed ? (
          <EmptyState
            className="bp-empty"
            title="这个项目还没有任务"
            description="项目已关闭，不能再新建任务。需要继续，先在项目列表重开这个项目。"
            actionLabel="返回项目列表"
            onAction={() => navigate(`/products/${productId}/projects`)}
          />
        ) : (
          <EmptyState
            className="bp-empty"
            title="这个项目还没有任务"
            description="任务卡会按状态落进 7 列。先新建一条，或把 pending 的任务推到 ready。"
            actionLabel="新建任务"
            onAction={() => setCreateOpen(true)}
          />
        )
      ) : isEmpty ? (
        <EmptyState
          className="bp-empty"
          title="没有符合筛选条件的任务"
          description="当前筛选（类型 / 状态）在这个项目里没有命中任何任务，清掉筛选可以回到完整看板。"
          actionLabel="清除筛选"
          actionVariant="default"
          onAction={filters.clear}
        />
      ) : (
        columns
      )}

      <CreateTaskSheet
        opened={createOpen}
        projectId={projectId}
        openStage={openStage}
        stages={stages}
        stagesLoading={stagesLoading}
        stagesError={stagesAuto.error}
        kinds={flow.kinds}
        flowStages={flow.stages}
        flowLoading={flow.loading}
        flowError={flow.error}
        onReload={() => {
          // 「重新读取类型」= 流程配置 + 阶段白名单都重读（两边都可能在别人那儿刚改过）
          flow.reload()
          stagesAuto.refresh('manual')
        }}
        onCloseProject={() => {
          setCreateOpen(false)
          setCloseOpen(true)
        }}
        onClose={() => setCreateOpen(false)}
        onCreated={() => {
          setCreateOpen(false)
          // 写后补拉走 hook 的 'write'：在飞则排队，本轮收口补跑 1 次，不与自动刷新叠发。
          refresh('write')
          stagesAuto.refresh('write')
        }}
      />

      {/* 阶段详情面板（?stage= 驱动）：人的三个动作（结算 / 推进 / 回退）只在这里发生 */}
      <StageDetailSheet
        projectId={projectId}
        stageId={stageId}
        stages={stages}
        stageTotal={stageTotal}
        identity={identity}
        onClose={() => gotoStage('')}
        onEditIdentity={() => setIdentityOpen(true)}
        onStagesChanged={() => {
          // 阶段与看板列一起刷新：推进/回退会同时改阶段状态与本阶段任务
          stagesAuto.refresh('write')
          refresh('write')
        }}
        onOpenStage={(nextStageId) => gotoStage(nextStageId)}
        onOpenTask={openTask}
        onCreateTask={() => {
          if (createDisabled) return
          setCreateOpen(true)
        }}
        // 末段「完成」成功：面板已关闭，这里给一条一次性轻确认（设计卡的载体接缝）
        onStageCompleted={() => setStageCompleted(true)}
      />

      <IdentityDialog opened={identityOpen} identity={identity} onClose={() => setIdentityOpen(false)} />

      {/* 关闭项目（末段完成后的出口，走既有 F5 二次确认）：关闭不改阶段状态，重开时原样恢复 */}
      <ConfirmModal
        opened={closeOpen}
        title="关闭这个项目？"
        impact={
          <span>
            {'当前阶段：' + (openStage ? stageTitle(openStage) : '没有进行中的阶段') + '。关闭后不能再新建任务；重开时阶段与任务原样恢复。'}
          </span>
        }
        confirmLabel="关闭项目"
        cancelLabel="取消"
        tone="danger"
        onCancel={() => setCloseOpen(false)}
        onConfirm={() => {
          setProjectActionError('')
          void api
            .closeProject(projectId)
            .then(() => {
              setCloseOpen(false)
              setProject((prev) => (prev ? { ...prev, status: 'closed' } : prev))
              stagesAuto.refresh('write')
            })
            .catch((cause: unknown) => {
              setCloseOpen(false)
              setProjectActionError(cause instanceof Error ? cause.message : String(cause))
            })
        }}
      >
        <p className="bp-close__hint">
          还有未完成任务时平台会拒绝关闭（409）：先处理完，或到项目列表强制关闭。
        </p>
      </ConfirmModal>
    </div>
  )
}
