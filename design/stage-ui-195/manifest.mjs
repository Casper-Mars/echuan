#!/usr/bin/env node
/**
 * 物料完整性凭据：对设计包内所有「交付物」文件算内容哈希。
 *
 * 用法：node manifest.mjs        （输出并写入 MANIFEST.sha256）
 *
 * 口径：
 *   - 覆盖 tokens.json / components.md / flows.md / screens/*.md / mock/src/* / mock/*.mjs|sh / refs/*.png
 *   - 顺序固定（路径字典序），一行 `<sha256>  <相对路径>`，与 `sha256sum -c` 兼容
 *   - **这不是 design_ref**：内容哈希无法被 git 解析；入 repo 后的 commit sha 才是 design_ref
 */
import { createHash } from 'node:crypto'
import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import path from 'node:path'

const root = path.dirname(new URL(import.meta.url).pathname)
const FILES = []
const add = (rel) => {
  const abs = path.join(root, rel)
  const st = statSync(abs)
  if (st.isDirectory()) {
    for (const name of readdirSync(abs).sort()) add(path.join(rel, name))
    return
  }
  FILES.push(rel)
}

for (const name of ['tokens.json', 'components.md', 'flows.md', 'README.md', 'handoff.md']) add(name)
for (const name of readdirSync(path.join(root, 'screens')).sort()) if (name.endsWith('.md')) add(path.join('screens', name))
for (const name of readdirSync(path.join(root, 'mock', 'src')).sort()) add(path.join('mock', 'src', name))
for (const name of ['build-mocks.mjs', 'shoot.sh']) add(path.join('mock', name))
for (const name of readdirSync(path.join(root, 'refs')).sort()) add(path.join('refs', name))

const lines = FILES.sort().map((rel) => {
  const hash = createHash('sha256').update(readFileSync(path.join(root, rel))).digest('hex')
  return `${hash}  ${rel}`
})
writeFileSync(path.join(root, 'MANIFEST.sha256'), lines.join('\n') + '\n')
console.log(`[manifest] ${lines.length} 个文件 → MANIFEST.sha256`)
