import { defineConfig } from 'vite';
import { resolve } from 'node:path';
export default defineConfig({build:{outDir:resolve(__dirname,'../internal/ui/dist'),emptyOutDir:true,assetsDir:'assets',rollupOptions:{output:{entryFileNames:'assets/[name]-[hash].js',assetFileNames:'assets/[name]-[hash][extname]'}}}});
