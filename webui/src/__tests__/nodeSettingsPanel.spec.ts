import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import PrimeVue from 'primevue/config'
import Select from 'primevue/select'
import NodeSettingsPanel from '@/components/pipelines/NodeSettingsPanel.vue'
import type { NodeType } from '@/lib/api/types'
import { nodeTypes } from './pipelineFixtures'

const toggle = nodeTypes.find((t) => t.id === 'property.bool') as NodeType

function panel(settings: Record<string, unknown>) {
    return mount(NodeSettingsPanel, {
        props: { nodeId: 'n1', title: 'Toggle', nodeType: toggle, settings },
        global: { plugins: [PrimeVue] }
    })
}

describe('NodeSettingsPanel optional toggle default', () => {
    it('shows no default, on and off as three states', () => {
        const states = [
            [{}, 'none'],
            [{ default: true }, 'on'],
            [{ default: false }, 'off']
        ] as const
        for (const [settings, want] of states) {
            const sel = panel(settings).findComponent(Select)
            expect(sel.props('modelValue')).toBe(want)
        }
    })

    it('can clear the default again', () => {
        const w = panel({ default: true })
        const sel = w.findComponent(Select)
        sel.vm.$emit('update:modelValue', 'none')
        sel.vm.$emit('update:modelValue', 'off')
        sel.vm.$emit('update:modelValue', 'on')
        expect(w.emitted('update')).toEqual([
            ['default', undefined],
            ['default', false],
            ['default', true]
        ])
    })
})
