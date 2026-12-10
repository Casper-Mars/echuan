# 运维页：飞书卡片（IM）

`im.enabled: false` 时平台与未接入完全一致：不建连接、不轮询、不发请求。默认就是 false。

## 八个键（YAML 在 `im:` 段下，环境变量是扁平的 `ECHUAN_IM_*`）

`enabled` / `app_id` / `app_secret` / `allowed_chat_ids` / `poll_interval`(30s) / `quiet_hours`(23:00-08:00) / `max_cards`(10) / `doc_folder_token`。映射表在 `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER`。

两条硬规矩：**`app_secret` 只放环境变量**，不落配置文件；`doc_folder_token`（`configs/echuan.yaml#doc_folder_token`）为空时文档功能整体关闭，卡片上所有文件行都是纯文件名、没有链接。

## 卡片长什么样（值班先看这条）

- 卡片头是**任务标题**，不是任务号；任务号只在最后一行灰色小字里。按卡片头找 `t_xxx` 是找不到的。
- 链接行从 `1. ` 起连续编号，序号在方括号**外**；导入失败的行只有文件名但**照样占号**，所以不会有编号缺口。
- 验收卡先发卡片和审批按钮，云文档就绪后再 patch 对应行成链接——刚发出时没链接是正常的，不是故障。
- 同一份材料在同一张卡上最多尝试 2 次，到顶后该行保持纯文件名，直到附件集合/状态/指纹变化。

## 排障顺序

1. `im_enabled` 是否为 true（容器里 `docker exec echuan printenv | grep ECHUAN_IM`）。
2. 日志有没有 `im long connection ready`；没有就是长连接没建起来。
3. `/v1/inbox` 有没有待办——空的话本来就不发卡。
4. 是否在免打扰时段（默认 23:00–08:00 不推新卡）。
5. 回调必须订阅**新版** `card.action.trigger`，旧版 `trigger_v1` 走不了长连接；卡片发出超过 14 天不可交互。

## 已知上限：卡片过大（`230025`）

本期**不做体积预检、不做截断**。链接行多到触达飞书「卡片消息请求体 30 KB」上限时，`SendCard` 直接失败（`230025`；元素超限是 `11310`），这张卡不出现、审批也无法进行。

值班处置：确认不是长连接/免打扰/白名单问题 → 从最近的 `im card rendered` 取 `set_size` / `card_bytes` → **不要临时加截断代码**，升级给需求方重定上限；期间该任务的验收去 Web 完成。

## 权威在哪

卡片逐字段形态、完整日志速查表、逐行判定顺序（7 步）、数据迁移与回滚在 `docs/im-runbook.md`（212 行）。本页只留值班首先要用的判据。