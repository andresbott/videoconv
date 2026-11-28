import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// The dev server proxies /api to the Go backend started with `make run`
// (zarf/config.yaml: localhost:8081).
const backend = process.env.BACKEND_URL ?? 'http://localhost:8081'

export default defineConfig({
    plugins: [vue()],
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./src', import.meta.url))
        }
    },
    base: '/',
    server: {
        proxy: {
            '/api': {
                target: backend,
                changeOrigin: true
            }
        }
    }
})
