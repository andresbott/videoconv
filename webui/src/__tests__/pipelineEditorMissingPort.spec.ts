import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { RouterView } from 'vue-router'
import { VueFlow } from '@vue-flow/core'
import PipelineEditorView from '@/views/PipelineEditorView.vue'
import type { Pipeline } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { APP_HEADER_CONTEXT_ID } from '@/lib/appHeader'
import { mountWithApp } from './helpers'
import { nodeTypes, userExample } from './pipelineFixtures'

vi.mock('@/lib/api/api')

// The real Vue Flow, not the stub of pipelineEditor.spec.ts: whether a wire
// into a port its node no longer has can be selected and deleted is Vue Flow's
// own behaviour. A graph saved with the old single-input Container wires the
// Re-encode into the Container's `in`, which has no handle now.
function oldContainerWire(): Pipeline {
    const g = userExample()
    const e5 = g.edges.find((e) => e.id === 'e5')!
    e5.to = { node: 'h-mkv', port: 'in' }
    return {
        id: 'p1',
        name: 'Example',
        description: '',
        graph: g,
        valid: false,
        // e5 is the graph's fifth edge
        problems: [{ pointer: '/graph/edges/4', detail: 'node h-mkv has no input in' }],
        createdAt: '2026-11-30T10:00:00Z',
        updatedAt: '2026-11-30T10:00:00Z'
    }
}

const Host = defineComponent({
    render: () => [h('div', { id: APP_HEADER_CONTEXT_ID }), h(RouterView)]
})

const mounted: VueWrapper[] = []

function canvasEdges(w: VueWrapper) {
    return w.findComponent(VueFlow).props('edges') as { id: string; selected?: boolean }[]
}

function canvasEdgeIds(w: VueWrapper) {
    return canvasEdges(w).map((e) => e.id)
}

function selectedEdgeIds(w: VueWrapper) {
    return canvasEdges(w)
        .filter((e) => e.selected)
        .map((e) => e.id)
}

// The problems dialog is teleported to the body.
function problemsDialog() {
    return document.body.querySelector<HTMLElement>('[data-test="problems-dialog"]')
}

function findIn(selector: string) {
    const el = document.body.querySelector<HTMLElement>(selector)
    if (!el) throw new Error(`no element ${selector}`)
    return el
}

describe('a wire into a port its node no longer has', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        vi.mocked(api.listNodeTypes).mockResolvedValue(nodeTypes)
        vi.mocked(api.getPipeline).mockResolvedValue(oldContainerWire())
    })

    afterEach(() => {
        for (const w of mounted.splice(0)) w.unmount()
    })

    it('is selected from the problems dialog and removed by Delete', async () => {
        const w = await mountWithApp(
            Host,
            {},
            {
                views: { 'pipeline-editor': PipelineEditorView },
                path: '/pipelines/p1/edit',
                attachTo: document.body,
                // Real transitions: PrimeVue's dialog takes the focus when it
                // has entered and gives it back when it leaves.
                stubs: { transition: false }
            }
        )
        mounted.push(w)
        await flushPromises()
        // Vue Flow keeps the wire, though its node has no handle for it
        expect(canvasEdgeIds(w)).toContain('e5')

        // jsdom moves no focus on a click, so the button is focused first, as
        // a real click or a Tab does.
        const invalid = findIn(`#${APP_HEADER_CONTEXT_ID} [data-test="pipeline-invalid"]`)
        invalid.focus()
        invalid.click()
        await vi.waitFor(() =>
            expect(problemsDialog()?.contains(document.activeElement)).toBe(true)
        )
        const link = Array.from(
            document.body.querySelectorAll<HTMLButtonElement>(
                '[data-test="problems-dialog"] button.where'
            )
        ).find((b) => b.textContent?.includes('Wire'))
        expect(link).toBeDefined()
        link!.click()
        await vi.waitFor(() => expect(problemsDialog()).toBeNull())
        expect(selectedEdgeIds(w)).toEqual(['e5'])
        // the dialog gave the focus back to the button that opened it
        expect(document.activeElement).toBe(invalid)

        // The key goes where a real one goes, to the focused element, and
        // bubbles to Vue Flow's listener on the document. Vue Flow acts on the
        // key's pressed state in a watcher, so the key is held for a tick, as a
        // real key press is.
        const focused = document.activeElement!
        focused.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete', bubbles: true }))
        await flushPromises()
        focused.dispatchEvent(new KeyboardEvent('keyup', { key: 'Delete', bubbles: true }))
        await flushPromises()

        expect(canvasEdgeIds(w)).not.toContain('e5')
        expect(canvasEdgeIds(w)).toHaveLength(10)
        expect(w.find('[data-test="unsaved"]').exists()).toBe(true)
    })
})
