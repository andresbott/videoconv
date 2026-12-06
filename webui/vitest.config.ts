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
        execArgv: ['--no-experimental-webstorage'],
        // Uncapped, vitest forks about one jsdom worker per CPU core, which can
        // run the machine out of memory; a few workers keep the suite fast.
        maxWorkers: 4
    }
})
