import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { build } from 'vite'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const root = path.resolve(__dirname, '..')
const outDir = path.join(root, '.tmp-test-bundle')

await build({
  root,
  logLevel: 'silent',
  resolve: {
    alias: {
      '@': path.join(root, 'src'),
      '@bindings': path.join(root, 'bindings'),
    },
  },
  build: {
    outDir,
    emptyOutDir: true,
    ssr: path.join(root, 'src/components/settings/agent/agentAccess.test.ts'),
    rollupOptions: {
      output: {
        entryFileNames: 'agentAccess.test.mjs',
      },
    },
  },
})

try {
  await import(pathToFileURL(path.join(outDir, 'agentAccess.test.mjs')).href)
} finally {
  fs.rmSync(outDir, { recursive: true, force: true })
}
