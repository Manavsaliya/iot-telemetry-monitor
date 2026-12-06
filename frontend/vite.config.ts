import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  server: { host: true, proxy: { '/api': process.env.API_PROXY ?? 'http://localhost:8080' } },
})
