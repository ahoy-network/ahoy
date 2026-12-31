/// <reference types="vitest/config" />
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import path from 'node:path'
import { defineConfig, type Plugin } from 'vite'

// The BFF (ahoy-server) owns /api, /auth and /mcp. Proxying them keeps the
// browser and the agents on one origin in dev, so the httpOnly session cookie,
// the OAuth redirect URI (http://localhost:5173/auth/callback) and `ahoy login
// --server http://localhost:5173` work exactly as in production.
const backend = process.env.AHOY_DEV_BACKEND ?? 'http://localhost:8080'

/**
 * Asks at once for every file of the first load. With `modulepreload`, which Vite would use, Safari remembers one that
 * failed: without network for a moment, the page stays blank also when it is loaded again.
 */
const atOnce: Plugin = {
  name: 'at-once',
  transformIndexHtml: {
    order: 'post',
    handler: (_, { chunk }) =>
      chunk?.imports.map((file) => ({ tag: 'script', attrs: { type: 'module', crossorigin: true, src: `/${file}` }, injectTo: 'head' })),
  },
}

export default defineConfig({
  plugins: [react(), tailwindcss(), atOnce],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'src') } },
  build: {
    modulePreload: false, // see atOnce
    rolldownOptions: {
      output: {
        // What we do not write keeps its name from one deploy to the next, and so stays in the browser.
        codeSplitting: {
          groups: [
            { name: 'base', test: /node_modules\/(react|react-dom|scheduler|react-router|react-router-dom|@tanstack|tailwind-merge|clsx|class-variance-authority)\// },
            { name: 'markdown', test: /node_modules\/(micromark|mdast|unist|decode-named|character-entities)[^/]*\// },
          ],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: backend, changeOrigin: false },
      '/auth': { target: backend, changeOrigin: false },
      '/mcp': { target: backend, changeOrigin: false },
      '/hooks': { target: backend, changeOrigin: false },
      '/connect/v1': { target: backend, changeOrigin: false },
      '/runner': { target: backend, changeOrigin: false, ws: true },
      '/install.sh': { target: backend, changeOrigin: false },
      '/install.ps1': { target: backend, changeOrigin: false },
      '/plugins.git': { target: backend, changeOrigin: false },
      '/connect.md': { target: backend, changeOrigin: false },
      '/.well-known/oauth-protected-resource': { target: backend, changeOrigin: false },
    },
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    css: false,
  },
})
