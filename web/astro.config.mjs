import { defineConfig } from 'astro/config';
import react from '@astrojs/react';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));

// https://astro.build/config
export default defineConfig({
  output: 'static',
  integrations: [react()],
  server: {
    port: 3000,
    host: true,
  },
  vite: {
    define: {
      'process.env': JSON.stringify({ NEXT_PUBLIC_BEACON_GO_API: '/' }),
    },
    server: {
      proxy: {
        '/api': {
          target: 'http://127.0.0.1:3071',
          changeOrigin: true,
        },
        '/ws': {
          target: 'http://127.0.0.1:3071',
          ws: true,
        },
      },
    },
    resolve: {
      alias: {
        '@': path.resolve(__dirname, './src'),
        '@/app/(app)/actions': path.resolve(__dirname, './src/lib/actions.ts'),
        'next/link': path.resolve(__dirname, './src/lib/compat/next-link.tsx'),
        'next/navigation': path.resolve(__dirname, './src/lib/compat/next-navigation.ts'),
        'next/image': path.resolve(__dirname, './src/lib/compat/next-image.tsx'),
        'next/headers': path.resolve(__dirname, './src/lib/compat/next-headers.ts'),
      },
    },
  },
});
