import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// Build output goes straight into the Go embed directory reborn/web
export default defineConfig({
  plugins: [react()],
  base: './',
  build: {
    outDir: '../reborn/web',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1500,
  },
  server: {
    proxy: { '/api': 'http://127.0.0.1:9000' },
  },
})
