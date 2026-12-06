import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// cgrc app dev runs this server and the designer gets its pages through it (the page keeps the address of the app:
// cgr://app/ on Linux, https://cgr.localhost/ on Windows). The hot reload connects to the server directly.
export default defineConfig({
  plugins: [svelte()],
  base: './',
  server: {
    port: 5174,
    strictPort: true,
    hmr: { protocol: 'ws', host: 'localhost', clientPort: 5174 },
    // The widget stylesheet lives in ../codegen so the generator can embed the same file the designer renders with.
    fs: { allow: ['..'] },
  },
  build: { outDir: 'dist', emptyOutDir: true },
});
