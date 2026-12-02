import vue from '@vitejs/plugin-vue'
import ui from '@nuxt/ui/vite'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [
    vue(),
    ui({
      ui: {
        colors: { primary: 'scc', neutral: 'slate', success: 'emerald', warning: 'amber', error: 'red', info: 'sky' },
        // DESIGN.md: page titles 20/28 bold; no text below 11 px, so small badges use 11 px.
        dashboardNavbar: { slots: { title: 'text-xl/7 font-bold' } },
        badge: { variants: { size: { sm: { base: 'text-[11px]/4 px-1.5 py-0.5' } } } },
      },
      colorMode: false,
      icon: { clientBundle: { scan: true } },
    }),
  ],
  server: {
    proxy: { '/api': { target: process.env.API_URL ?? 'http://localhost:8081', changeOrigin: false } },
  },
})
