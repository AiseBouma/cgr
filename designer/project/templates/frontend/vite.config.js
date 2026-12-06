import { defineConfig } from 'vite'

// cgrc app dev runs this server and the app gets its pages through it (the page keeps the address of the app:
// cgr://app/ on Linux, https://cgr.localhost/ on Windows). The hot reload connects to the server directly.
export default defineConfig({
  base: './',
  server: {
    port: 5173,
    strictPort: true,
    hmr: { protocol: 'ws', host: 'localhost', clientPort: 5173 },
  },
  build: { outDir: 'dist', emptyOutDir: true },
})
