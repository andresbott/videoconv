import { describe, expect, it } from 'vitest'
import {
    acceptsValue,
    activeSettings,
    canConnect,
    controlsVisibility,
    copyName,
    displayValue,
    fittingEdges,
    formFields,
    fromFlow,
    groupByCategory,
    inputHandles,
    inputsOf,
    instancePort,
    newNode,
    nodeFields,
    nodeTitle,
    optionLabel,
    outputsOf,
    portType,
    problemsByElement,
    propertiesOf,
    propertiesOfRunErrors,
    propertyOptions,
    scheduleWarnings,
    selectOptions,
    propertyType,
    runErrorsByProperty,
    sameValue,
    settingActive,
    toFlow,
    withActiveDefaults
} from '@/lib/pipelines'
import type { NodeSetting, NodeType } from '@/lib/api/types'
import { nodeTypes, reencodeLike, userExample } from './pipelineFixtures'

function typeOf(id: string): NodeType {
    const t = nodeTypes.find((x) => x.id === id)
    if (!t) throw new Error(`no type ${id}`)
    return t
}

describe('toFlow / fromFlow', () => {
    it('toFlow then fromFlow round-trips the user example', () => {
        const g = userExample()
        const flow = toFlow(g)
        expect(flow.nodes).toHaveLength(9)
        expect(flow.nodes[1]).toEqual({
            id: 'load',
            type: 'pipeline',
            position: { x: 200, y: 0 },
            data: {
                nodeType: 'mock.load_folder',
                settings: { extensions: ['mkv'] },
                inputs: { folder: '/old' }
            }
        })
        expect(flow.edges[0]).toEqual({
            id: 'e1',
            source: 'prop',
            sourceHandle: 'value',
            target: 'load',
            targetHandle: 'folder'
        })

        const back = fromFlow(flow.nodes, flow.edges)
        // Load's folder is wired, so its stale inline value goes; the rest is equal.
        const want = userExample()
        want.nodes[1]!.inputs = {}
        expect(back).toEqual(want)
    })

    it('fromFlow keeps only the graph fields of what Vue Flow hands back', () => {
        const { nodes, edges } = toFlow(userExample())
        const graphNodes = nodes.map((n) => ({ ...n, selected: true, dimensions: { width: 1 } }))
        const graphEdges = edges.map((e) => ({ ...e, class: 'edge-file', animated: false }))
        expect(fromFlow(graphNodes, graphEdges).nodes[0]).toEqual({
            id: 'prop',
            type: 'property',
            position: { x: 0, y: 0 },
            settings: { name: 'in', type: 'path' },
            inputs: {}
        })
        expect(fromFlow(graphNodes, graphEdges).edges[0]).toEqual({
            id: 'e1',
            from: { node: 'prop', port: 'value' },
            to: { node: 'load', port: 'folder' }
        })
    })

    it('fromFlow drops edges whose node is gone', () => {
        const { nodes, edges } = toFlow(userExample())
        const g = fromFlow(
            nodes.filter((n) => n.id !== 'high'),
            edges
        )
        expect(g.version).toBe(1)
        expect(g.edges.map((e) => e.id)).toEqual(['e1', 'e3', 'e6', 'e7', 'e8', 'e9', 'e10', 'e11'])
    })

    it('fromFlow drops inline values on wired ports', () => {
        const { nodes, edges } = toFlow(userExample())
        const g = fromFlow(nodes, edges)
        expect(g.nodes.find((n) => n.id === 'load')!.inputs).toEqual({})
        // Save's folder is not wired: its inline value stays.
        expect(g.nodes.find((n) => n.id === 'save')!.inputs).toEqual({ folder: '/out' })
        // Unwire Load's folder: its inline value is kept again.
        const g2 = fromFlow(
            nodes,
            edges.filter((e) => e.id !== 'e1')
        )
        expect(g2.nodes.find((n) => n.id === 'load')!.inputs).toEqual({ folder: '/old' })
    })

    it('fromFlow rounds positions', () => {
        const { nodes, edges } = toFlow(userExample())
        nodes[0]!.position = { x: 10.4, y: -3.6 }
        expect(fromFlow(nodes, edges).nodes[0]!.position).toEqual({ x: 10, y: -4 })
    })
})

describe('canConnect', () => {
    const { nodes, edges } = toFlow(userExample())
    const c = (source: string, sourceHandle: string, target: string, targetHandle: string) =>
        canConnect(nodeTypes, nodes, edges, { source, sourceHandle, target, targetHandle })

    it('accepts file → file', () => {
        expect(c('load', 'files', 'save', 'in')).toBe(true)
    })

    it('rejects path → file', () => {
        expect(c('prop', 'value', 'high', 'in')).toBe(false)
    })

    it('rejects input → input', () => {
        expect(c('high', 'in', 'low', 'in')).toBe(false)
    })

    it('rejects output → output', () => {
        expect(c('high', 'out', 'low', 'out')).toBe(false)
    })

    it('rejects a second wire into a value input', () => {
        const { nodes: n2 } = toFlow({
            ...userExample(),
            nodes: [
                ...userExample().nodes,
                {
                    id: 'prop2',
                    type: 'property',
                    position: { x: 0, y: 0 },
                    settings: { name: 'other', type: 'path' },
                    inputs: {}
                }
            ]
        })
        expect(
            canConnect(nodeTypes, n2, edges, {
                source: 'prop2',
                sourceHandle: 'value',
                target: 'load',
                targetHandle: 'folder'
            })
        ).toBe(false)
        // Save's folder is free.
        expect(
            canConnect(nodeTypes, n2, edges, {
                source: 'prop2',
                sourceHandle: 'value',
                target: 'save',
                targetHandle: 'folder'
            })
        ).toBe(true)
    })

    it('accepts a second wire into a stream input (join)', () => {
        expect(c('load', 'files', 'save', 'in')).toBe(true)
        expect(edges.filter((e) => e.target === 'save' && e.targetHandle === 'in')).toHaveLength(4)
    })

    it('rejects a self-loop', () => {
        expect(c('high', 'out', 'high', 'in')).toBe(false)
    })

    it('rejects a wire that already exists', () => {
        expect(c('load', 'files', 'high', 'in')).toBe(false)
    })

    it('accepts an edge already on the canvas, even a bad one', () => {
        // Vue Flow re-checks every edge it is handed, the new one included.
        const e1 = edges[0]!
        expect(canConnect(nodeTypes, nodes, edges, e1)).toBe(true)
        const bad = {
            id: 'bad',
            source: 'prop',
            sourceHandle: 'value',
            target: 'high',
            targetHandle: 'in'
        }
        expect(canConnect(nodeTypes, nodes, [...edges, bad], bad)).toBe(true)
        // the same wire, not yet on the canvas, is refused
        expect(canConnect(nodeTypes, nodes, edges, bad)).toBe(false)
    })

    it('rejects unknown nodes, types and ports', () => {
        expect(c('nope', 'files', 'high', 'in')).toBe(false)
        expect(c('load', 'nope', 'h-mp4', 'in')).toBe(false)
        expect(c('load', 'files', 'h-mp4', 'nope')).toBe(false)
        expect(
            canConnect([], nodes, edges, {
                source: 'load',
                sourceHandle: 'files',
                target: 'save',
                targetHandle: 'in'
            })
        ).toBe(false)
        expect(
            canConnect(nodeTypes, nodes, edges, {
                source: 'load',
                sourceHandle: null,
                target: 'save',
                targetHandle: 'in'
            })
        ).toBe(false)
    })

    it('rejects Re-encode’s video into Save to folder’s file input', () => {
        expect(c('high', 'out', 'save', 'in')).toBe(false)
    })

    it('accepts Re-encode’s video into a Container’s numbered video input', () => {
        const free = edges.filter((e) => e.target !== 'h-mp4')
        expect(
            canConnect(nodeTypes, nodes, free, {
                source: 'high',
                sourceHandle: 'out',
                target: 'h-mp4',
                targetHandle: 'video_1'
            })
        ).toBe(true)
    })

    it('rejects a second wire into a numbered input', () => {
        // h-mp4's video_1 has high's wire (e4)
        expect(c('low', 'out', 'h-mp4', 'video_1')).toBe(false)
    })

    it('accepts a wire into the next numbered input while the first is wired', () => {
        expect(c('low', 'out', 'h-mp4', 'video_2')).toBe(true)
    })

    it('rejects the group name and names that only look like numbered inputs', () => {
        for (const port of ['video', 'video_0', 'video_01', 'video_x', 'in_1']) {
            expect(c('low', 'out', 'h-mp4', port)).toBe(false)
        }
    })

    it('drops no wire into a numbered input that fits', () => {
        expect(fittingEdges(nodeTypes, nodes, edges)).toEqual(edges)
    })
})

describe('instancePort', () => {
    const inputs = typeOf('mock.container').inputs

    it('resolves a numbered input to its group’s port under the instance name', () => {
        expect(instancePort(inputs, 'video_2')).toEqual({ ...inputs[0], name: 'video_2' })
        expect(instancePort(inputs, 'audio_12')).toEqual({ ...inputs[1], name: 'audio_12' })
    })

    it('resolves a plain input by its name', () => {
        const save = typeOf('mock.save_folder').inputs
        expect(instancePort(save, 'folder')).toBe(save[1])
    })

    it('refuses the group name, a zero, a leading zero, a non-number and a plain port’s instance', () => {
        for (const name of ['video', 'video_0', 'video_01', 'video_x', 'video_', '_1']) {
            expect(instancePort(inputs, name)).toBeUndefined()
        }
        expect(instancePort(typeOf('mock.save_folder').inputs, 'in_1')).toBeUndefined()
    })
})

describe('inputHandles', () => {
    const container = typeOf('mock.container')
    const handles = (wired: string[]) =>
        inputHandles(container, wired).map((h) => [h.name, h.label])

    it('shows one free numbered input per group with no wire', () => {
        expect(handles([])).toEqual([
            ['video_1', 'Video 1'],
            ['audio_1', 'Audio 1'],
            ['subtitle_1', 'Subtitle 1']
        ])
    })

    it('shows the wired inputs labelled by position, then a free one after the highest', () => {
        // the middle of three audio wires (audio_2) was deleted
        expect(handles(['audio_3', 'video_1', 'audio_1'])).toEqual([
            ['video_1', 'Video 1'],
            ['video_2', 'Video 2'],
            ['audio_1', 'Audio 1'],
            ['audio_3', 'Audio 2'],
            ['audio_4', 'Audio 3'],
            ['subtitle_1', 'Subtitle 1']
        ])
    })

    it('carries the group’s port under the instance name', () => {
        const [video] = inputHandles(container, ['video_1'])
        expect(video!.port).toEqual({ ...container.inputs[0], name: 'video_1' })
    })

    it('counts an input with two wires once and ignores names that are no instance', () => {
        expect(handles(['video_1', 'video_1', 'video_0', 'video', 'nope_1'])).toEqual([
            ['video_1', 'Video 1'],
            ['video_2', 'Video 2'],
            ['audio_1', 'Audio 1'],
            ['subtitle_1', 'Subtitle 1']
        ])
    })

    it('keeps the plain inputs as they are, in socket order', () => {
        const save = typeOf('mock.save_folder')
        expect(inputHandles(save, ['in'])).toEqual(
            save.inputs.map((p) => ({ name: p.name, label: p.label, port: p }))
        )
    })
})

describe('newNode', () => {
    it('fills defaults and unique property names', () => {
        const load = newNode(typeOf('mock.load_folder'), { x: 5, y: 6 })
        expect(load.id).toMatch(/^[0-9a-f-]{36}$/)
        expect(load.type).toBe('pipeline')
        expect(load.position).toEqual({ x: 5, y: 6 })
        expect(load.data).toEqual({
            nodeType: 'mock.load_folder',
            settings: { extensions: ['mkv', 'mp4'] },
            inputs: {}
        })
        // the default is copied, not shared with the catalogue
        ;(load.data.settings.extensions as string[]).push('avi')
        expect(typeOf('mock.load_folder').settings[0]!.default).toEqual(['mkv', 'mp4'])

        // only the active settings: the bitrates of the default mode, no max height
        expect(newNode(typeOf('mock.reencode'), { x: 0, y: 0 }).data.settings).toEqual({
            encoder: 'vaapi',
            qualityMode: 'bitrate_by_height',
            bitrateSmall: 1500,
            bitrateMedium: 1900,
            bitrateHigh: 2200,
            h265Profile: 'auto',
            tag: ''
        })
        expect(newNode(typeOf('mock.reencode_h264'), { x: 0, y: 0 }).data.settings).toEqual({
            encoder: 'vaapi',
            qualityMode: 'bitrate_by_height',
            bitrateSmall: 2200,
            bitrateMedium: 2800,
            bitrateHigh: 3300,
            h264Profile: 'auto',
            tag: ''
        })
        expect(newNode(typeOf('mock.reencode_av1'), { x: 0, y: 0 }).data.settings).toEqual({
            encoder: 'vaapi',
            qualityMode: 'bitrate_by_height',
            bitrateSmall: 1000,
            bitrateMedium: 1300,
            bitrateHigh: 1500,
            bitDepth: 'auto',
            tag: ''
        })

        const f1 = newNode(typeOf('property'), { x: 0, y: 0 })
        expect(f1.data.settings).toEqual({ name: 'property', type: 'text' })
        const f2 = newNode(typeOf('property'), { x: 0, y: 0 }, [load, f1])
        expect(f2.data.settings).toEqual({ name: 'property2', type: 'text' })
        const f3 = newNode(typeOf('property'), { x: 0, y: 0 }, [f1, f2])
        expect(f3.data.settings.name).toBe('property3')
        expect(f2.id).not.toBe(f1.id)
    })

    it('newNode stores only active defaults', () => {
        expect(newNode(reencodeLike, { x: 0, y: 0 }).data.settings).toEqual({ mode: 'a', x: 5 })
    })
})

describe('show-when rules', () => {
    const setting = (name: string) => reencodeLike.settings.find((s) => s.name === name)!
    const x: NodeSetting = setting('x')
    const y: NodeSetting = setting('y')

    it('settingActive follows the controller value, then its default, and hides on an unknown value', () => {
        expect(settingActive(reencodeLike, { mode: 'a' }, x)).toBe(true)
        expect(settingActive(reencodeLike, { mode: 'a' }, y)).toBe(false)
        expect(settingActive(reencodeLike, { mode: 'b' }, x)).toBe(false)
        expect(settingActive(reencodeLike, { mode: 'b' }, y)).toBe(true)
        // No stored mode: its default, a.
        expect(settingActive(reencodeLike, {}, x)).toBe(true)
        expect(settingActive(reencodeLike, {}, y)).toBe(false)
        // A mode that is not an option hides both.
        expect(settingActive(reencodeLike, { mode: 'zzz' }, x)).toBe(false)
        expect(settingActive(reencodeLike, { mode: 'zzz' }, y)).toBe(false)
        // A setting with no rule is always active.
        expect(settingActive(reencodeLike, { mode: 'zzz' }, setting('mode'))).toBe(true)
    })

    it('activeSettings drops inactive and unknown keys', () => {
        expect(activeSettings(reencodeLike, { mode: 'b', x: 3, y: 7, quality: 'high' })).toEqual({
            mode: 'b',
            y: 7
        })
    })

    it('withActiveDefaults fills only active missing settings', () => {
        expect(withActiveDefaults(reencodeLike, { mode: 'b' })).toEqual({ mode: 'b', y: 7 })
        expect(withActiveDefaults(reencodeLike, { mode: 'a', x: 2 })).toEqual({ mode: 'a', x: 2 })
        // An inactive value is kept, and the controller's default is filled too.
        expect(withActiveDefaults(reencodeLike, { y: 9 })).toEqual({ mode: 'a', x: 5, y: 9 })
    })

    it('withActiveDefaults copies a default rather than sharing it', () => {
        const load = typeOf('mock.load_folder')
        const filled = withActiveDefaults(load, {})
        ;(filled.extensions as string[]).push('avi')
        expect(load.settings[0]!.default).toEqual(['mkv', 'mp4'])
    })

    it('controlsVisibility names the settings others show by', () => {
        expect(controlsVisibility(reencodeLike, 'mode')).toBe(true)
        expect(controlsVisibility(reencodeLike, 'x')).toBe(false)
    })

    it('nodeFields hides inactive settings', () => {
        const data = { nodeType: reencodeLike.id, settings: { mode: 'b', x: 3, y: 8 }, inputs: {} }
        expect(nodeFields(reencodeLike, data)).toEqual([
            { label: 'Mode', value: 'b' },
            { label: 'Y', value: '8' }
        ])
    })
})

describe('problemsByElement', () => {
    it('maps pointers to ids', () => {
        const g = userExample()
        const got = problemsByElement(
            [
                { pointer: '/graph/nodes/3', detail: 'a' },
                { pointer: '/graph/nodes/3/settings/name', detail: 'b' },
                { pointer: '/graph/nodes/1/inputs/folder', detail: 'c' },
                { pointer: '/graph/edges/2', detail: 'd' },
                { pointer: '/graph', detail: 'e' },
                { pointer: '/graph/nodes/99/type', detail: 'f' },
                { pointer: '/graph/nodes', detail: 'g' }
            ],
            g
        )
        expect(got).toEqual({
            nodes: { low: ['a', 'b'], load: ['c'] },
            edges: { e3: ['d'] },
            graph: ['e', 'f', 'g']
        })
    })

    it('is empty without problems', () => {
        expect(problemsByElement([], userExample())).toEqual({ nodes: {}, edges: {}, graph: [] })
    })
})

describe('nodeTitle', () => {
    it('adds the key setting to the label', () => {
        expect(nodeTitle(typeOf('mock.reencode'), { encoder: 'vaapi' })).toBe(
            'Re-encode H.265 · VAAPI'
        )
        expect(nodeTitle(typeOf('mock.reencode_h264'), { encoder: 'software' })).toBe(
            'Re-encode H.264 · Software (libx264)'
        )
        expect(nodeTitle(typeOf('mock.reencode_av1'), { encoder: 'nvenc' })).toBe(
            'Re-encode AV1 · NVENC (RTX 40 and newer)'
        )
        expect(nodeTitle(typeOf('mock.reencode_av1'), { encoder: 'vaapi' })).toBe(
            'Re-encode AV1 · VAAPI (Intel Arc, AMD RDNA3 and newer)'
        )
        expect(nodeTitle(typeOf('mock.container'), { container: 'mkv' })).toBe('Container · MKV')
        expect(nodeTitle(typeOf('property'), { name: 'in' })).toBe('Property · in')
        expect(nodeTitle(typeOf('mock.save_folder'), {})).toBe('Save to folder')
        expect(nodeTitle(undefined, {}, 'gone.type')).toBe('gone.type')
    })

    it('shows a stored value that is not an option as it is', () => {
        expect(nodeTitle(typeOf('mock.reencode'), { encoder: 'gone' })).toBe(
            'Re-encode H.265 · gone'
        )
    })
})

describe('optionLabel', () => {
    const encoder = typeOf('mock.reencode').settings.find((s) => s.name === 'encoder')!

    it.each([
        ['a labelled option', 'vaapi', 'VAAPI'],
        ['a value that is not an option', 'gone', 'gone'],
        ['a name the label map inherits', 'constructor', 'constructor'],
        ['an empty value', '', '']
    ])('shows %s', (_, v, want) => {
        expect(optionLabel(encoder, v)).toBe(want)
    })

    it('falls back to the raw value', () => {
        const partial: NodeSetting = {
            name: 'mode',
            label: 'Mode',
            kind: 'select',
            options: ['a', 'b'],
            optionLabels: { a: 'Mode A' },
            required: false
        }
        expect(optionLabel(partial, 'a')).toBe('Mode A')
        expect(optionLabel(partial, 'b')).toBe('b')
        expect(optionLabel({ ...partial, optionLabels: undefined }, 'a')).toBe('a')
    })
})

describe('selectOptions', () => {
    it('keeps the order of options', () => {
        const encoder = typeOf('mock.reencode').settings.find((s) => s.name === 'encoder')!
        expect(selectOptions(encoder)).toEqual([
            { label: 'Software (libx265)', value: 'software' },
            { label: 'VAAPI', value: 'vaapi' },
            { label: 'NVENC', value: 'nvenc' }
        ])
    })

    it('shows an option without a label as itself', () => {
        const mode = reencodeLike.settings[0]
        expect(selectOptions(mode)).toEqual([
            { label: 'a', value: 'a' },
            { label: 'b', value: 'b' }
        ])
        expect(selectOptions({ ...mode, options: undefined })).toEqual([])
    })
})

describe('ports typed by a setting', () => {
    const merge = typeOf('mock.merge')
    // A Re-encode wired into a Merge of the given settings.
    function graph(mergeSettings: Record<string, unknown>) {
        return toFlow({
            version: 1,
            nodes: [
                {
                    id: 're',
                    type: 'mock.reencode',
                    position: { x: 0, y: 0 },
                    settings: {},
                    inputs: {}
                },
                {
                    id: 'm',
                    type: 'mock.merge',
                    position: { x: 0, y: 0 },
                    settings: mergeSettings,
                    inputs: {}
                }
            ],
            edges: [{ id: 'w', from: { node: 're', port: 'out' }, to: { node: 'm', port: 'in_1' } }]
        })
    }

    it('resolves a port type from the setting, else its default', () => {
        const p = merge.inputs[0]!
        expect(portType(merge, { type: 'audio' }, p)).toBe('audio')
        expect(portType(merge, {}, p)).toBe('video')
        expect(portType(merge, { type: 'file' }, p)).toBe('video')
        const plain = typeOf('mock.reencode').outputs[0]!
        expect(portType(typeOf('mock.reencode'), { type: 'audio' }, plain)).toBe('video')
    })

    it('types the inputs, outputs and input handles of a node', () => {
        expect(inputsOf(merge, { type: 'subtitle' }).map((p) => p.type)).toEqual(['subtitle'])
        expect(outputsOf(merge, { type: 'subtitle' }).map((p) => p.type)).toEqual(['subtitle'])
        expect(inputHandles(merge, [], { type: 'audio' })[0]!.port.type).toBe('audio')
        // a type without typed ports keeps its own port lists
        const re = typeOf('mock.reencode')
        expect(inputsOf(re, {})).toBe(re.inputs)
    })

    it('draws the Merge input like a Container group: the wired ones, then a free one', () => {
        const handles = inputHandles(merge, ['in_1', 'in_2'], { type: 'audio' })
        expect(handles.map((h) => [h.name, h.label, h.port.type])).toEqual([
            ['in_1', 'In 1', 'audio'],
            ['in_2', 'In 2', 'audio'],
            ['in_3', 'In 3', 'audio']
        ])
    })

    it('takes one wire per Merge input', () => {
        const { nodes, edges } = graph({ type: 'video' })
        const into = (targetHandle: string) => ({
            source: 're',
            sourceHandle: 'out',
            target: 'm',
            targetHandle
        })
        expect(canConnect(nodeTypes, nodes, edges, into('in_1'))).toBe(false)
        expect(canConnect(nodeTypes, nodes, edges, into('in_2'))).toBe(true)
        expect(canConnect(nodeTypes, nodes, edges, into('in'))).toBe(false)
    })

    it('lets a wire into a Merge only while its type fits', () => {
        const candidate = { source: 're', sourceHandle: 'out', target: 'm', targetHandle: 'in_1' }
        const fits = graph({ type: 'video' })
        expect(canConnect(nodeTypes, fits.nodes, [], candidate)).toBe(true)
        const audio = graph({ type: 'audio' })
        expect(canConnect(nodeTypes, audio.nodes, [], candidate)).toBe(false)
    })

    it('drops the wires of a Merge whose type changes', () => {
        const { nodes, edges } = graph({ type: 'video' })
        expect(fittingEdges(nodeTypes, nodes, edges)).toHaveLength(1)
        nodes[1]!.data.settings = { type: 'audio' }
        expect(fittingEdges(nodeTypes, nodes, edges)).toHaveLength(0)
    })
})

describe('groupByCategory', () => {
    it('keeps the catalogue order of categories and types', () => {
        expect(
            groupByCategory(nodeTypes).map((g) => [g.category, g.types.map((t) => t.id)])
        ).toEqual([
            ['Properties', ['property']],
            ['Sources', ['mock.load_folder']],
            [
                'Video',
                ['mock.reencode', 'mock.reencode_h264', 'mock.reencode_av1', 'mock.container']
            ],
            ['Flow', ['mock.if', 'mock.merge']],
            ['Outputs', ['mock.save_folder']]
        ])
    })
})

describe('property types', () => {
    const prop = typeOf('property')

    it('types a property by its type setting, else the setting default', () => {
        expect(propertyType(prop, { type: 'number' })).toBe('number')
        expect(propertyType(prop, {})).toBe('text')
        expect(propertyType(prop, { type: 'file' })).toBe('text')
        expect(outputsOf(prop, { type: 'bool' })[0]!.type).toBe('bool')
        // other nodes keep their ports
        expect(outputsOf(typeOf('mock.reencode'), {})).toBe(typeOf('mock.reencode').outputs)
    })

    it('lets canConnect follow the chosen type', () => {
        const { nodes, edges } = toFlow(userExample())
        const unwired = edges.filter((e) => e.id !== 'e1')
        const wire = {
            source: 'prop',
            sourceHandle: 'value',
            target: 'load',
            targetHandle: 'folder'
        }
        expect(canConnect(nodeTypes, nodes, unwired, wire)).toBe(true)
        nodes[0]!.data.settings = { name: 'in', type: 'number' }
        expect(canConnect(nodeTypes, nodes, unwired, wire)).toBe(false)
    })

    it('drops the wires a type change breaks', () => {
        const { nodes, edges } = toFlow(userExample())
        expect(fittingEdges(nodeTypes, nodes, edges)).toHaveLength(edges.length)
        nodes[0]!.data.settings = { name: 'in', type: 'text' }
        expect(fittingEdges(nodeTypes, nodes, edges).map((e) => e.id)).not.toContain('e1')
        expect(fittingEdges(nodeTypes, nodes, edges)).toHaveLength(edges.length - 1)
    })
})

describe('list properties', () => {
    const prop = typeOf('property')

    /** The user's example plus a list property `exts`, not wired. */
    function withList(settings: Record<string, unknown> = {}) {
        const g = userExample()
        g.nodes.push({
            id: 'exts',
            type: 'property',
            position: { x: 0, y: 200 },
            settings: { name: 'exts', type: 'list', options: ['mkv', 'mp4'], ...settings },
            inputs: {}
        })
        return g
    }

    it('gives a list property a list output', () => {
        expect(propertyType(prop, { type: 'list' })).toBe('list')
        expect(outputsOf(prop, { type: 'list' })[0]!.type).toBe('list')
    })

    it('takes a list of strings as a list value, and nothing else', () => {
        expect(acceptsValue('list', [])).toBe(true)
        expect(acceptsValue('list', ['mkv', 'mp4'])).toBe(true)
        expect(acceptsValue('list', 'mkv')).toBe(false)
        expect(acceptsValue('list', [1])).toBe(false)
        expect(acceptsValue('list', null)).toBe(false)
        expect(acceptsValue('text', ['mkv'])).toBe(false)
    })

    it('wires a list property only into a list input', () => {
        const { nodes, edges } = toFlow(withList())
        const into = (targetHandle: string) =>
            canConnect(nodeTypes, nodes, edges, {
                source: 'exts',
                sourceHandle: 'value',
                target: 'load',
                targetHandle
            })
        expect(into('extensions')).toBe(true)
        // Load's folder is a path, Save's folder too.
        expect(into('folder')).toBe(false)
        expect(
            canConnect(nodeTypes, nodes, edges, {
                source: 'exts',
                sourceHandle: 'value',
                target: 'save',
                targetHandle: 'folder'
            })
        ).toBe(false)
    })

    it('drops a list wire when the property becomes text', () => {
        const g = withList()
        g.edges.push({
            id: 'x',
            from: { node: 'exts', port: 'value' },
            to: { node: 'load', port: 'extensions' }
        })
        const { nodes, edges } = toFlow(g)
        expect(fittingEdges(nodeTypes, nodes, edges).map((e) => e.id)).toContain('x')
        nodes.find((n) => n.id === 'exts')!.data.settings.type = 'text'
        expect(fittingEdges(nodeTypes, nodes, edges).map((e) => e.id)).not.toContain('x')
    })

    it('reads the options as stored, without blanks, repeats or non-strings', () => {
        expect(propertyOptions({ options: ['mkv', ' ', '', 'mkv', 3, ' .MP4 '] })).toEqual([
            'mkv',
            ' .MP4 '
        ])
        expect(propertyOptions({})).toEqual([])
        expect(propertyOptions({ options: 'mkv' })).toEqual([])
    })

    it('lists a list property with its options and a default that is a pick of them', () => {
        const props = (def: unknown) =>
            propertiesOf(withList({ default: def }), nodeTypes).find((p) => p.name === 'exts')
        expect(props(['mp4'])).toEqual({
            name: 'exts',
            type: 'list',
            options: ['mkv', 'mp4'],
            default: ['mp4']
        })
        // Not among the options, empty or of the wrong type: treated as missing.
        for (const bad of [['avi'], ['mkv', 'avi'], [], 'mkv', undefined]) {
            expect(props(bad)).toEqual({ name: 'exts', type: 'list', options: ['mkv', 'mp4'] })
        }
        // Other types carry no options.
        expect(propertiesOf(userExample(), nodeTypes)).toEqual([{ name: 'in', type: 'path' }])
    })

    it('shows the options of a list property only, read only', () => {
        const data = (settings: Record<string, unknown>) => ({
            nodeType: 'property',
            settings,
            inputs: {}
        })
        expect(
            nodeFields(prop, data({ name: 'exts', type: 'list', options: ['mkv', 'mp4'] }))
        ).toEqual([
            { label: 'Name', value: 'exts' },
            { label: 'Type', value: 'List' },
            { label: 'Options', value: 'mkv, mp4' },
            { label: 'Default', value: '—' }
        ])
        expect(
            nodeFields(prop, data({ name: 'p', type: 'text', options: ['mkv'] })).map(
                (f) => f.label
            )
        ).toEqual(['Name', 'Type', 'Default'])
    })

    it('shows the setting an optional input shadows until the input is wired', () => {
        const load = typeOf('mock.load_folder')
        const data = { nodeType: 'mock.load_folder', settings: { extensions: ['mkv'] }, inputs: {} }
        // Unwired: the setting is the value, the input has no row of its own.
        expect(nodeFields(load, data, { folder: 'Property · in' })).toEqual([
            { label: 'Extensions', value: 'mkv' },
            { label: 'Folder', value: '← Property · in' }
        ])
        // Wired: the input's row says where it comes from, in the socket's
        // place, and the setting is hidden.
        expect(
            nodeFields(load, data, { folder: 'Property · in', extensions: 'Property · exts' })
        ).toEqual([
            { label: 'Extensions', value: '← Property · exts' },
            { label: 'Folder', value: '← Property · in' }
        ])
    })

    it('keeps an optional input in its socket’s place, wired or not', () => {
        // Sockets in, then x (optional, shadowing setting x), then y; a setting
        // with no socket first.
        const t: NodeType = {
            id: 't',
            label: 'T',
            category: 'C',
            role: 'sink',
            inputs: [
                {
                    name: 'in',
                    label: 'In',
                    type: 'file',
                    stream: true,
                    error: false,
                    repeat: false
                },
                {
                    name: 'x',
                    label: 'X',
                    type: 'list',
                    stream: false,
                    error: false,
                    repeat: false,
                    optional: true
                },
                { name: 'y', label: 'Y', type: 'path', stream: false, error: false, repeat: false }
            ],
            outputs: [],
            settings: [
                { name: 'x', label: 'X', kind: 'multiSelect', options: ['a'], required: false },
                { name: 'p', label: 'P', kind: 'text', required: false }
            ]
        }
        const data = { nodeType: 't', settings: { x: ['a'], p: 'v' }, inputs: { y: '/y' } }
        const labels = (wiredFrom: Record<string, string>) =>
            nodeFields(t, data, wiredFrom).map((f) => `${f.label}=${f.value}`)
        expect(labels({})).toEqual(['P=v', 'X=a', 'Y=/y'])
        expect(labels({ x: 'S' })).toEqual(['P=v', 'X=← S', 'Y=/y'])
    })
})

describe('sameValue', () => {
    it('compares lists item by item and anything else as is', () => {
        expect(sameValue(['mkv', 'mp4'], ['mkv', 'mp4'])).toBe(true)
        expect(sameValue([], [])).toBe(true)
        expect(sameValue(['mkv', 'mp4'], ['mp4', 'mkv'])).toBe(false)
        expect(sameValue(['mkv'], ['mkv', 'mp4'])).toBe(false)
        expect(sameValue(['mkv'], 'mkv')).toBe(false)
        expect(sameValue(undefined, [])).toBe(false)
        expect(sameValue('a', 'a')).toBe(true)
        expect(sameValue(2, 2)).toBe(true)
        expect(sameValue(undefined, undefined)).toBe(true)
        expect(sameValue(0, false)).toBe(false)
    })
})

describe('propertiesOf', () => {
    it('lists named properties with their type and a fitting default', () => {
        const g = userExample()
        g.nodes.push(
            {
                id: 'n',
                type: 'property',
                position: { x: 0, y: 0 },
                settings: { name: 'n', type: 'number', default: 3 },
                inputs: {}
            },
            {
                id: 'bad',
                type: 'property',
                position: { x: 0, y: 0 },
                settings: { name: 'b', type: 'bool', default: 'x' },
                inputs: {}
            },
            { id: 'anon', type: 'property', position: { x: 0, y: 0 }, settings: {}, inputs: {} }
        )
        expect(propertiesOf(g, nodeTypes)).toEqual([
            { name: 'in', type: 'path' },
            { name: 'n', type: 'number', default: 3 },
            { name: 'b', type: 'bool' }
        ])
    })
})

describe('scheduleWarnings', () => {
    function withCount(def: unknown) {
        const g = userExample()
        g.nodes.push({
            id: 'n',
            type: 'property',
            position: { x: 0, y: 0 },
            settings: { name: 'count', type: 'number', default: def },
            inputs: {}
        })
        return g
    }

    it('names each property with no saved value', () => {
        expect(scheduleWarnings({ valid: true, graph: withCount(undefined) }, nodeTypes)).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.',
            'count has no saved value; scheduled runs will fail until it has one.'
        ])
    })

    it('names a property whose saved value has the wrong type apart', () => {
        expect(scheduleWarnings({ valid: true, graph: withCount('x') }, nodeTypes)).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.',
            'count has a saved value of the wrong type; scheduled runs will fail until it is fixed.'
        ])
    })

    function withExts(def: unknown) {
        const g = withCount(2)
        g.nodes.push({
            id: 'x',
            type: 'property',
            position: { x: 0, y: 0 },
            settings: { name: 'exts', type: 'list', options: ['mkv', 'mp4'], default: def },
            inputs: {}
        })
        return g
    }

    it('names a list property whose saved pick is not among its options like the server', () => {
        expect(scheduleWarnings({ valid: true, graph: withExts(['avi']) }, nodeTypes)).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.',
            'exts has a saved value that is not one of the options: mkv, mp4; scheduled runs will fail until it is fixed.'
        ])
    })

    it('names a list property whose saved pick is empty like the server', () => {
        expect(scheduleWarnings({ valid: true, graph: withExts([]) }, nodeTypes)).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.',
            'exts has a saved value with nothing picked; scheduled runs will fail until at least one is picked.'
        ])
    })

    it('keeps the wrong-type warning for a list property saved as another type', () => {
        expect(scheduleWarnings({ valid: true, graph: withExts('mkv') }, nodeTypes)).toEqual([
            'in has no saved value; scheduled runs will fail until it has one.',
            'exts has a saved value of the wrong type; scheduled runs will fail until it is fixed.'
        ])
    })

    it('says first that an invalid pipeline fails', () => {
        expect(scheduleWarnings({ valid: false, graph: withCount(2) }, nodeTypes)).toEqual([
            'This pipeline has problems; scheduled runs will fail until you fix them.',
            'in has no saved value; scheduled runs will fail until it has one.'
        ])
    })

    it('is empty when every property has a saved value', () => {
        const g = withCount(2)
        g.nodes = g.nodes.map((n) =>
            n.settings.name === 'in' ? { ...n, settings: { ...n.settings, default: '/v' } } : n
        )
        expect(scheduleWarnings({ valid: true, graph: g }, nodeTypes)).toEqual([])
    })
})

describe('run errors by property', () => {
    it('decodes the property names and leaves other fields out', () => {
        expect(
            runErrorsByProperty({ 'properties/a~1b': 'x', 'properties/c~0d': 'y', name: 'z' })
        ).toEqual({ 'a/b': 'x', 'c~d': 'y' })
    })

    it('keeps the server’s order, even for names that look like numbers', () => {
        expect(propertiesOfRunErrors({ 'properties/b': 'x', 'properties/2': 'y' })).toEqual([
            'b',
            '2'
        ])
    })
})

describe('copyName', () => {
    it('finds a free copy name', () => {
        expect(copyName('A', ['A'])).toBe('A (copy)')
        expect(copyName('A', ['A', 'A (copy)', 'A (copy 2)'])).toBe('A (copy 3)')
    })
})

describe('nodeFields', () => {
    it('shows settings, the property type and value inputs read only', () => {
        expect(
            nodeFields(typeOf('property'), {
                nodeType: 'property',
                settings: { name: 'in', type: 'path' },
                inputs: {}
            })
        ).toEqual([
            { label: 'Name', value: 'in' },
            { label: 'Type', value: 'Folder' },
            { label: 'Default', value: '—' }
        ])
        const save = { nodeType: 'mock.save_folder', settings: {}, inputs: { folder: '/out' } }
        expect(nodeFields(typeOf('mock.save_folder'), save)).toEqual([
            { label: 'Pattern', value: '{name}{tags}.{ext}' },
            { label: 'Folder', value: '/out' }
        ])
        expect(
            nodeFields(typeOf('mock.save_folder'), save, { folder: 'Property · in' })[1]
        ).toEqual({
            label: 'Folder',
            value: '← Property · in'
        })
        expect(displayValue(['a', 'b'])).toBe('a, b')
        expect(displayValue(false)).toBe('Off')
    })

    it('shows a required setting with no value as missing, not as its default', () => {
        const load = { nodeType: 'mock.load_folder', settings: {}, inputs: { folder: '/in' } }
        expect(nodeFields(typeOf('mock.load_folder'), load)).toEqual([
            { label: 'Extensions', value: '—' },
            { label: 'Folder', value: '/in' }
        ])
    })

    it('shows an optional setting with no value as its default', () => {
        const reencode = { nodeType: 'mock.reencode', settings: {}, inputs: {} }
        expect(nodeFields(typeOf('mock.reencode'), reencode)[0]).toEqual({
            label: 'Encoder',
            value: 'VAAPI'
        })
    })

    it('shows a select by its option label', () => {
        const reencode = {
            nodeType: 'mock.reencode',
            settings: { qualityMode: 'fixed_bitrate', encoder: 'gone' },
            inputs: {}
        }
        const fields = nodeFields(typeOf('mock.reencode'), reencode)
        expect(fields.find((f) => f.label === 'Quality mode')).toEqual({
            label: 'Quality mode',
            value: 'Fixed bitrate'
        })
        expect(fields.find((f) => f.label === 'Encoder')).toEqual({
            label: 'Encoder',
            value: 'gone'
        })
    })
})

describe('formFields', () => {
    const names = (t: NodeType) =>
        formFields(t).map((f) => (f.kind === 'setting' ? f.setting.name : `input:${f.port.name}`))

    it('lists the settings with no socket, then the value sockets in socket order', () => {
        expect(names(typeOf('property'))).toEqual(['name', 'type', 'options', 'default'])
        expect(names(typeOf('mock.save_folder'))).toEqual(['pattern', 'input:folder'])
        expect(names(typeOf('mock.reencode'))).toEqual([
            'encoder',
            'qualityMode',
            'bitrateSmall',
            'bitrateMedium',
            'bitrateHigh',
            'bitrate',
            'qualityLevel',
            'maxHeight',
            'h265Profile',
            'tag'
        ])
        // An optional input is the setting of the same name, in the socket's place.
        expect(names(typeOf('mock.load_folder'))).toEqual(['extensions', 'input:folder'])
    })

    it('follows the socket order, whatever the order of the settings', () => {
        const load = typeOf('mock.load_folder')
        const reversed = { ...load, inputs: [...load.inputs].reverse() }
        expect(names(reversed)).toEqual(['input:folder', 'extensions'])
    })
})
