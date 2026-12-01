import vue from '@vitejs/plugin-vue'
import ui from '@nuxt/ui/vite'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [
    vue(),
    ui({
      ui: {
        colors: { primary: 'scc', neutral: 'slate', success: 'emerald', warning: 'amber', error: 'red', info: 'sky' },
      },
      colorMode: false,
      icon: { clientBundle: { scan: true } },
    }),
  ],
  server: {
    proxy: { '/api': { target: process.env.API_URL ?? 'http://localhost:8081', changeOrigin: false } },
  },
})
