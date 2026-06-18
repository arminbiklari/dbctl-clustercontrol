import { defineConfig, loadEnv } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

export default defineConfig(({ mode }) => {
  // loadEnv reads .env, .env.local, .env.[mode], .env.[mode].local into a map.
  // This works in the config file (process.env does NOT include .env files here).
  const env = loadEnv(mode, process.cwd(), '')

  const apiPort = env.VITE_API_PORT || '8082'
  // VITE_API_TLS=true → proxy over HTTPS and accept the self-signed cert.
  const apiTLS = env.VITE_API_TLS === 'true'
  const apiTarget = apiTLS
    ? `https://localhost:${apiPort}`
    : `http://localhost:${apiPort}`

  return {
    plugins: [react()],
    resolve: {
      alias: {
        '@': path.resolve(__dirname, './src'),
      },
    },
    build: {
      outDir: 'dist',
      sourcemap: false,
      rollupOptions: {
        output: {
          manualChunks: {
            'react-vendor':  ['react', 'react-dom', 'react-router-dom'],
            'query-vendor':  ['@tanstack/react-query'],
            'mui-core':      ['@mui/material', '@mui/system'],
            'mui-charts':    ['@mui/x-charts'],
            'chart-vendor':  ['recharts'],
          },
        },
      },
    },
    server: {
      proxy: {
        '/api': {
          target: apiTarget,
          changeOrigin: true,
          // secure: false tells the proxy to accept self-signed TLS certs.
          // Only matters for the dev proxy; production traffic goes through nginx.
          secure: !apiTLS,
        },
      },
    },
  }
})
