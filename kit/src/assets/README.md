# src/assets

插件运行期资源目录。

当前存放两份技能正文（面向模型的技能指南，`.md`，经
`new URL('./assets/xxx.md', import.meta.url)` 读取）：

- `echuan-task-execution.md` —— 技能 `echuan-task-execution` 的正文
- `echuan-project-setup.md` —— 技能 `echuan-project-setup` 的正文

`scripts/copy-assets.mjs` 会在 `pnpm build` 时把本目录下的
`.md` / `.json` / `.yml` / `.yaml` / `.txt` 原样复制到 `lib/assets/`，
保证源码态与编译态的相对路径一致。
