import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

export default defineConfig({
  plugins: [react()],
  server: {
    host: '127.0.0.1',
    port: 5173,
    proxy: {
      '/api': {
        target: process.env.CLEARML_API_PROXY ?? 'http://127.0.0.1:28008',
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
      '/files': {
        target: process.env.CLEARML_FILES_PROXY ?? 'http://127.0.0.1:28081',
        rewrite: (path) => path.replace(/^\/files/, ''),
      },
    },
  },
  build: {
    outDir: 'dist',
    sourcemap: true,
    chunkSizeWarningLimit: 1000,
  },
});
