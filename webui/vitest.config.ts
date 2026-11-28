import { fileURLToPath, URL } from 'node:url'
import { defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
    plugins: [vue()],
    resolve: {
        alias: {
            '@': fileURLToPath(new URL('./src', import.meta.url))
        }
    },
    test: {
        environment: 'jsdom',
        globals: true,
        setupFiles: ['./src/test-setup.ts'],
        // Node 25+ ships its own global localStorage, which shadows jsdom's and
        // is undefined without --localstorage-file; turn it off in the workers.
        poolOptions: {
            forks: { execArgv: ['--no-experimental-webstorage'] }
        }
    }
})
