# 运维页：飞书卡片细节

主流程见 [im](im.md)。本页是排障用的逐行判定与日志速查。

## 卡片上某个文件名没有链接：逐行判定顺序

卡片先发、云文档就绪后再 patch 同一 `message_id`，所以刚发出没链接是正常的。按下表定位：

1. `doc_folder_token` 为空 → 文档功能整体关闭：启动日志 `im doc folder token is empty`，之后每张卡记一条 `im doc fill skipped reason=docs_disabled`，所有行都是纯文件名。
2. 任务没有附件 → 卡片只有状态行与辅助行。
3. 导入失败（错 secret、断网、目录无权限、素材为空）→ 日志成对出现 `im doc import attempt result=failed` + `im doc import failed`，不写 `im_doc`，下一轮重试。
4. 同一材料同一张卡最多 2 次，到顶后只出现 `im doc fill skipped reason=attempt_cap`，该行保持纯文件名，直到指纹变化清零。
5. 导入成功瞬间版本被替换（补挂了新版本）→ URL 留在 `im_doc` 供别的卡复用，但**不回这张卡**，日志 `reason=not_in_set`，下一轮按新集合重渲染。
6. 导入成功 → `im doc import attempt result=ok` + `im card rendered action=patch`（`links_total` 增、`links_missing` 减），后续轮询命中 `im_doc` 缓存不再导入。
7. 应用权限需要 `docs:document:import` + `drive:drive`。

一轮结束还有 `im doc fill finished`，自洽校验：`links_total + links_missing == set_size`。

## 日志速查

| msg | 关键字段 | 含义 |
|---|---|---|
| `im card rendered` | `task` `message_id` `action` `set_size` `links_total` `links_missing` `card_bytes` `fingerprint` | 每次发卡/更新一条；`links_missing > 0` 超 30 分钟要看导入配额 |
| `im card title long` | `title_len` | 标题 > 60 字符，客户端自己省略，服务端不截断 |
| `im card close meta missing` | `task` `error` | 关单取不到标题，卡片头退回卡类型文字 |
| `im doc import attempt` | `task` `material` `attempt` `result` `duration_ms` | 每份每次一条 |
| `im doc fill skipped` | `reason`（`attempt_cap`/`docs_disabled`/`not_in_set`） | 跳过原因 |

## 表与迁移

| 表 | 用途 |
|---|---|
| `im_card` | 待办 → 消息映射；`closed_at` 非空即终态 |
| `im_action_log` | 幂等记录，键 `message_id|action|version` |
| `im_doc` | 材料版本 → 文档 URL（一版一篇） |

迁移 `0003` 建 `im_card`、`0004` 建 `im_action_log`、`0005` 建 `im_doc`。**已应用的迁移不能改**：`user_version` 写过就不会重跑，改动静默不生效。

## 回滚

最轻的回滚是关开关：`ECHUAN_IM_ENABLED=false` 重启，卡片不再产生，平台其余功能不受影响。要连代码一起退才需要换镜像。

回滚后可见的变化（预期内）：已发出的多链接卡在下次指纹变化时会被旧代码 patch 回「看全文」形态、卡片头回到任务号；`im_doc` 命中的文档不会重新导入，所以文件名不会改回旧文案。