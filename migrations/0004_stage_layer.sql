-- 0004_stage_layer.sql — 阶段层：阶段成为实体，任务挂阶段
--
-- 依据 docs/tech/flow-stage-refactor-195.md §4.1–4.4 与 ADR-0004（「阶段是独立实体表」）：
--
--   1. 新表 project_stages（阶段行：状态、白名单快照、结算结果、动作流水）；
--   2. tasks 加一列 project_stage_id（可空＝防御：未清库的旧任务不参与任何阶段）；
--   3. 删 ux_tasks_open_per_kind 与 tasks.kind_parallel（单活跃约束取消）；
--   4. 新增 ix_tasks_stage（按阶段查任务）。
--
-- 迁移**只做结构**：不写任何数据（SQL 读不到 YAML，阶段行由建项目时写入），
-- 不 DROP TABLE、不复制数据（§4.5：存量数据由人清库，迁移不归位）。
-- tasks 用 ALTER 而非「重建 + 复制 + 改名」：重建会静默重写每一行，是更大的风险面。
--
-- SQLite 的 ALTER TABLE ADD COLUMN 允许带 REFERENCES，前提是默认值为 NULL（此处即是）。
-- DROP COLUMN 需要 SQLite ≥ 3.35（modernc.org/sqlite 内置），且必须先删掉引用该列的索引
-- （ux_tasks_open_per_kind 的 WHERE 子句引用 kind_parallel）。
--
-- 回滚：**不写 down SQL**。删列不可逆，真实回滚 = 回到旧镜像 + 升级前的库快照（§9.3）。

-- ── 1. 阶段表 ───────────────────────────────────────────────────────────
CREATE TABLE project_stages (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  stage_id       TEXT    NOT NULL UNIQUE,                              -- ps_<ULID>，永不复用
  project_id     INTEGER NOT NULL REFERENCES projects(id),
  flow_stage_id  INTEGER NOT NULL CHECK (flow_stage_id > 0),           -- 对齐配置的阶段 id
  stage_key      TEXT    NOT NULL,                                     -- 阶段 name 快照（身份）
  stage_label    TEXT    NOT NULL,                                     -- 显示名快照
  ordinal        INTEGER NOT NULL CHECK (ordinal >= 1),                -- 1..N，执行顺序
  status         INTEGER NOT NULL DEFAULT 1 CHECK (status IN (1, 2, 3)), -- 1=pending 2=open 3=done
  kinds_json     TEXT    NOT NULL,                                     -- 白名单快照（业务类型 id 数组）
  handoff_md     TEXT    NOT NULL DEFAULT '',                          -- 结算产出：交接事项
  issues_json    TEXT    NOT NULL DEFAULT '[]',                        -- 结算产出：问题清单
  settled_at     TEXT,                                                 -- 最近一次结算交付时间
  settled_by     TEXT,                                                 -- 派结算的人（自述，不校验）
  notes_json     TEXT    NOT NULL DEFAULT '[]',                        -- append-only 动作流水
  decided_by     TEXT,                                                 -- 谁点的推进（自述，不校验）
  done_at        TEXT,
  create_time    TEXT    NOT NULL,
  update_time    TEXT    NOT NULL,
  UNIQUE (project_id, ordinal),
  UNIQUE (project_id, flow_stage_id)
);

-- 「串行」的唯一不变量：一个项目至多一个 open 阶段（§4.1）。
CREATE UNIQUE INDEX ux_project_stages_open ON project_stages(project_id) WHERE status = 2;
CREATE INDEX ix_project_stages_project ON project_stages(project_id, ordinal);

-- ── 2. 任务挂阶段 ───────────────────────────────────────────────────────
ALTER TABLE tasks ADD COLUMN project_stage_id INTEGER REFERENCES project_stages(id);

-- 单活跃约束（ADR-0003 D4″）取消：同一阶段可以有多张同类型的未完成任务。
DROP INDEX ux_tasks_open_per_kind;
ALTER TABLE tasks DROP COLUMN kind_parallel;

CREATE INDEX ix_tasks_stage ON tasks(project_stage_id, status, priority DESC, id);
