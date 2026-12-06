import { describe, expect, it } from 'vitest'
import table from '@/components/jobs/JobRunsTable.vue?raw'

// The rules of the component's style, innermost only, comments dropped.
function rulesOf(src: string) {
    const style = src.slice(src.indexOf('<style'))
    return [...style.matchAll(/([^{}]+)\{([^{}]*)\}/g)].map((m) => ({
        selector: m[1]!.replace(/\/\*[\s\S]*?\*\//g, '').trim(),
        body: m[2]!
    }))
}

describe('runs table style', () => {
    const rules = rulesOf(table)

    it('gives every run row, not the empty message, the pointer', () => {
        const pointer = rules.filter((r) => /cursor:\s*pointer/.test(r.body))
        expect(pointer.map((r) => r.selector)).toEqual([
            '.runs-table :deep(.p-datatable-tbody > tr:not(.p-datatable-empty-message))'
        ])
        // The theme's c prefix renames its CSS variables, not PrimeVue's classes.
        expect(rules.some((r) => r.selector.includes('.c-datatable'))).toBe(false)
    })

    it('keeps the plain row colours on the empty message', () => {
        const empty = rules.find((r) => r.selector.includes('.p-datatable-empty-message:hover'))
        expect(empty?.body).toMatch(/background:\s*var\(--c-datatable-row-background\)/)
        expect(empty?.body).toMatch(/color:\s*var\(--c-datatable-row-color\)/)
    })
})
