-- 0005_worker_name.sql — 执行节点名称：与 metadata 平级的独立列（ADR-0005 §1）
--
-- 依据 ADR-0005 §1.1（名称是节点的一等属性，不放进 metadata_json）与 §1.4
-- （空串即「未命名」，不引入 NULL）：
--
--   1. workers 加 worker_name，NOT NULL DEFAULT ''：空串即「未命名」；
--   2. 只做结构，不写数据：既有行落默认空串，不回填、不重建表、不建索引。
--
-- 不回填是有意的：PRD 明确「已有节点记录不迁移」，且 metadata 里的历史 name 键
-- 不是名称口径（ADR §1.4 认下「覆盖率基线不含既有名字」）。
-- 不建索引：没有任何查询按名称过滤或排序。
--
-- 回滚：**不写 down SQL**。SQLite 的 DROP COLUMN 会重建表，为一个空列动表结构不值
-- （ADR-0005 §1.4 的回滚口径是「列留着不删」，只清数据用 UPDATE ... SET worker_name = ''）。

ALTER TABLE workers ADD COLUMN worker_name TEXT NOT NULL DEFAULT '';
