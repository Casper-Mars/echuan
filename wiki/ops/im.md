# 运维页：飞书卡片

`im.enabled: false`（默认）时平台与未接入完全一致：不建连接、不轮询、不发请求。

## 八个键

`enabled` / `app_id` / `app_secret` / `allowed_chat_ids` / `poll_interval`(30s) / `quiet_hours`(23:00-08:00) / `max_cards`(10) / `doc_folder_token`，映射见 `internal/platform/config.go#ECHUAN_IM_DOC_FOLDER`。

- `app_secret` 只放环境变量，不落配置文件。
- `doc_folder_token`（`configs/echuan.yaml#doc_folder_token`）为空即文档功能整体关闭，卡片上所有文件行只有文件名。

## 卡片形态

- 卡片头是任务标题，不是任务号；任务号只在末行灰色小字。
- 链接行从 `1. ` 连续编号，序号在方括号外；导入失败的行只有文件名但照样占号。
- 先发卡片与按钮，云文档就绪后再 patch 成链接；刚发出没链接是正常的。
- 同一材料在同一张卡上最多尝试 2 次，到顶保持纯文件名，指纹变化才清零。

## 排障顺序

1. `im_enabled` 是否为 true（`docker exec echuan printenv | grep ECHUAN_IM`）。
2. 日志有没有 `im long connection ready`。
3. `/v1/inbox` 有没有待办——空就不发卡。
4. 是否在免打扰时段。
5. 回调是否订阅**新版** `card.action.trigger`（旧版走不了长连接）；卡片发出超 14 天不可交互。

## 已知上限：卡片过大 `230025`

不做体积预检、不做截断。触达飞书 30 KB 上限时 `SendCard` 直接失败（元素超限是 `11310`），这张卡不出现、审批也做不了。
处置：先排除连接/免打扰/白名单 → 从 `im card rendered` 取 `set_size` / `card_bytes` → **不要临时加截断**，升级给需求方定上限；期间去 Web 验收。