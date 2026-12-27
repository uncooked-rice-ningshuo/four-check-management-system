import { Script } from 'node:vm'
import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'

const base = '/m/'

// The school gateway rewrites module tags, so serve a single classic entry there.
function webvpnEntry(): Plugin {
  return {
    name: 'mobile-webvpn-entry',
    apply: 'build',
    transformIndexHtml: {
      order: 'post',
      handler(html, { bundle }) {
        const entry = Object.values(bundle ?? {}).find((chunk) => chunk.type === 'chunk' && chunk.isEntry)
        if (!entry || entry.type !== 'chunk') throw new Error('Missing mobile entry')
        new Script(entry.code, { filename: entry.fileName })
        const src = base + entry.fileName
        const tag = `<script type="module" crossorigin src="${src}"></script>`
        if (!html.includes(tag)) throw new Error('Unexpected mobile entry tag')
        return html.replace(tag, `<script defer src="${src}"></script>`)
      },
    },
  }
}

export default defineConfig(({ mode }) => ({
  plugins: [react(), mode === 'webvpn' && webvpnEntry()],
  base,
  build:
    mode === 'webvpn'
      ? {
          modulePreload: false,
          cssCodeSplit: false,
          rollupOptions: { output: { format: 'iife', inlineDynamicImports: true } },
        }
      : undefined,
  server: {
    proxy: { '/api': { target: 'http://localhost:8080', changeOrigin: false } },
  },
}))
