import { defineConfig } from 'vite'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  build: { outDir: '../static/app', emptyOutDir: true, license: { fileName: 'assets/third-party-notices.txt' } },
  server: {
    host: '127.0.0.1',
    fs: { allow: ['.', '../static/client.js'] },
    proxy: { '^/(api/|aperture\\.svg$)': { target: 'http://127.0.0.1:8787', changeOrigin: true } },
  },
})
