/// <reference types="vitest/config" />
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import path from 'node:path'
import { defineConfig } from 'vite'

// The BFF (ahoy-server) owns /api, /auth and /mcp. Proxying them keeps the
// browser and the agents on one origin in dev, so the httpOnly session cookie,
// the OAuth redirect URI (http://localhost:5173/auth/callback) and `ahoy login
// --server http://localhost:5173` work exactly as in production.
const backend = process.env.AHOY_DEV_BACKEND ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'src') } },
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
