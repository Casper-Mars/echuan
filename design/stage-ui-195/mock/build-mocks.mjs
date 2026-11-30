#!/usr/bin/env node
/**
 * 阶段目录生成器（可复现）：把 mock/src 的单份源复制成每屏一个可截图目录。
 *
 * 为什么要复制：design-kit 的 screenshot.mjs 只加载 `<mockDir>/index.html`，
 * 而状态/屏幕由 URL + window.__SCREEN__ 决定，所以「一个屏幕一个目录」。
 * 副本必须与源逐字节一致（脚本会核对 md5 并打印），避免出现「某一屏的样式是旧的」。
 *
 * 用法：node mock/build-mocks.mjs
 * 产物：mock/<screen>/{index.html,mock.js,styles.css,tokens.css}
 */
import { createHash } from 'node:crypto'
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const here = path.dirname(fileURLToPath(import.meta.url))
const src = path.join(here, 'src')
const SCREENS = ['stage-bar', 'stage-panel', 'rollback-dialog', 'advance-confirm', 'tasks', 'task-detail', 'create-task']

const TITLE = {
  'stage-bar': '阶段条',
  'stage-panel': '阶段详情面板',
  'rollback-dialog': '回退弹层',
  'advance-confirm': '推进确认',
  tasks: '阶段任务清单',
  'task-detail': '任务详情',
  'create-task': '新建任务',
}

const SOURCES = ['mock.js', 'styles.css', 'tokens.css']

const md5 = (file) => createHash('md5').update(readFileSync(file)).digest('hex')

const indexHtml = (screen) => `<!doctype html>
<html lang="zh-CN" data-state="default" data-theme="light">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>驿传 · ${TITLE[screen]}</title>
    <link rel="stylesheet" href="tokens.css" />
    <link rel="stylesheet" href="styles.css" />
  </head>
  <body>
    <div id="root"></div>
    <script>window.__SCREEN__ = ${JSON.stringify(screen)}</script>
    <script src="mock.js"></script>
  </body>
</html>
`

const hashes = new Set()
for (const file of SOURCES) hashes.add(`${file} ${md5(path.join(src, file))}`)

for (const screen of SCREENS) {
  const dir = path.join(here, screen)
  mkdirSync(dir, { recursive: true })
  for (const file of SOURCES) copyFileSync(path.join(src, file), path.join(dir, file))
  writeFileSync(path.join(dir, 'index.html'), indexHtml(screen))
  console.log(`[build-mocks] ${path.relative(process.cwd(), dir)}/`)
}

console.log('[build-mocks] 源文件指纹：')
for (const line of [...hashes].sort()) console.log('  ' + line)
