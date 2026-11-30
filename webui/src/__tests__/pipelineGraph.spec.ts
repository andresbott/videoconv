import { describe, expect, it } from 'vitest'
import {
    canConnect,
    fromFlow,
    groupByCategory,
    newNode,
    nodeTitle,
    problemsByElement,
    toFlow
} from '@/lib/pipelines'
import type { NodeType } from '@/lib/api/types'
import { nodeTypes, userExample } from './pipelineFixtures'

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
                settings: { files: ['a.mkv', 'b.mkv'] },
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
            type: 'property.path',
            position: { x: 0, y: 0 },
            settings: { name: 'in' },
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
                    type: 'property.path',
                    position: { x: 0, y: 0 },
                    settings: { name: 'other' },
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
})

describe('newNode', () => {
    it('fills defaults and unique property names', () => {
        const load = newNode(typeOf('mock.load_folder'), { x: 5, y: 6 })
        expect(load.id).toMatch(/^[0-9a-f-]{36}$/)
        expect(load.type).toBe('pipeline')
        expect(load.position).toEqual({ x: 5, y: 6 })
        expect(load.data).toEqual({
            nodeType: 'mock.load_folder',
            settings: { files: ['movie.mkv'] },
            inputs: {}
        })
        // the default is copied, not shared with the catalogue
        ;(load.data.settings.files as string[]).push('x.mkv')
        expect(typeOf('mock.load_folder').settings[0]!.default).toEqual(['movie.mkv'])

        expect(newNode(typeOf('mock.reencode'), { x: 0, y: 0 }).data.settings).toEqual({
            quality: 'high',
            tag: ''
        })

        const f1 = newNode(typeOf('property.path'), { x: 0, y: 0 })
        expect(f1.data.settings).toEqual({ name: 'folder' })
        const f2 = newNode(typeOf('property.path'), { x: 0, y: 0 }, [load, f1])
        expect(f2.data.settings).toEqual({ name: 'folder2' })
        const f3 = newNode(typeOf('property.path'), { x: 0, y: 0 }, [f1, f2])
        expect(f3.data.settings.name).toBe('folder3')
        // names are unique across every property type
        const t = newNode(typeOf('property.text'), { x: 0, y: 0 }, [f1, f2])
        expect(t.data.settings.name).toBe('text')
        const b = newNode(typeOf('property.bool'), { x: 0, y: 0 }, [f1, f2, t])
        expect(b.data.settings.name).toBe('toggle')
        expect(f2.id).not.toBe(f1.id)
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
        expect(nodeTitle(typeOf('mock.reencode'), { quality: 'high' })).toBe('Re-encode · high')
        expect(nodeTitle(typeOf('mock.container'), { container: 'mkv' })).toBe('Container · mkv')
        expect(nodeTitle(typeOf('property.path'), { name: 'in' })).toBe('Folder property · in')
        expect(nodeTitle(typeOf('mock.save_folder'), {})).toBe('Save to folder')
        expect(nodeTitle(undefined, {}, 'gone.type')).toBe('gone.type')
    })
})

describe('groupByCategory', () => {
    it('keeps the catalogue order of categories and types', () => {
        expect(
            groupByCategory(nodeTypes).map((g) => [g.category, g.types.map((t) => t.id)])
        ).toEqual([
            ['Properties', ['property.text', 'property.number', 'property.bool', 'property.path']],
            ['Sources', ['mock.load_folder']],
            ['Video', ['mock.reencode', 'mock.container']],
            ['Outputs', ['mock.save_folder']]
        ])
    })
})
