import type { Graph, NodeType } from '@/lib/api/types'

function property(
    id: string,
    label: string,
    type: string,
    kind: NodeType['settings'][number]['kind']
): NodeType {
    return {
        id,
        label,
        category: 'Properties',
        role: 'property',
        inputs: [],
        outputs: [{ name: 'value', label: 'Value', type, stream: false }],
        settings: [
            { name: 'name', label: 'Name', kind: 'text', required: true },
            { name: 'default', label: 'Default', kind, required: false }
        ]
    }
}

const fileIn = { name: 'in', label: 'In', type: 'file', stream: true }
const fileOut = { name: 'out', label: 'Out', type: 'file', stream: true }

/** The server's catalogue (GET /pipeline-node-types), in the server's order. */
export const nodeTypes: NodeType[] = [
    property('property.text', 'Text property', 'text', 'text'),
    property('property.number', 'Number property', 'number', 'number'),
    property('property.bool', 'Toggle property', 'bool', 'bool'),
    property('property.path', 'Folder property', 'path', 'path'),
    {
        id: 'mock.load_folder',
        label: 'Load videos from folder',
        category: 'Sources',
        role: 'source',
        inputs: [{ name: 'folder', label: 'Folder', type: 'path', stream: false }],
        outputs: [{ name: 'files', label: 'Files', type: 'file', stream: true }],
        settings: [
            {
                name: 'files',
                label: 'Files',
                kind: 'textList',
                default: ['movie.mkv'],
                required: false
            }
        ]
    },
    {
        id: 'mock.reencode',
        label: 'Re-encode',
        category: 'Video',
        role: 'transform',
        inputs: [fileIn],
        outputs: [fileOut],
        settings: [
            {
                name: 'quality',
                label: 'Quality',
                kind: 'select',
                options: ['high', 'low'],
                default: 'high',
                required: false
            },
            { name: 'tag', label: 'Tag', kind: 'text', default: '', required: false }
        ]
    },
    {
        id: 'mock.container',
        label: 'Container',
        category: 'Video',
        role: 'transform',
        inputs: [fileIn],
        outputs: [fileOut],
        settings: [
            {
                name: 'container',
                label: 'Container',
                kind: 'select',
                options: ['mp4', 'mkv'],
                default: 'mp4',
                required: false
            }
        ]
    },
    {
        id: 'mock.save_folder',
        label: 'Save to folder',
        category: 'Outputs',
        role: 'sink',
        inputs: [fileIn, { name: 'folder', label: 'Folder', type: 'path', stream: false }],
        outputs: [],
        settings: [
            {
                name: 'pattern',
                label: 'Pattern',
                kind: 'text',
                default: '{name}{tags}.{ext}',
                required: false
            }
        ]
    }
]

function node(
    id: string,
    type: string,
    x: number,
    y: number,
    settings: Record<string, unknown> = {},
    inputs: Record<string, unknown> = {}
) {
    return { id, type, position: { x, y }, settings, inputs }
}

function edge(id: string, from: string, fromPort: string, to: string, toPort: string) {
    return { id, from: { node: from, port: fromPort }, to: { node: to, port: toPort } }
}

/**
 * The user's example: a Folder property `in` into Load, two Re-encodes (high,
 * low), four Containers, one Save. Load's folder carries a stale inline value
 * although it is wired; Save's folder is inline.
 */
export function userExample(): Graph {
    return {
        version: 1,
        nodes: [
            node('prop', 'property.path', 0, 0, { name: 'in' }),
            node(
                'load',
                'mock.load_folder',
                200,
                0,
                { files: ['a.mkv', 'b.mkv'] },
                { folder: '/old' }
            ),
            node('high', 'mock.reencode', 400, -100, { quality: 'high', tag: '' }),
            node('low', 'mock.reencode', 400, 100, { quality: 'low', tag: '' }),
            node('h-mp4', 'mock.container', 600, -150, { container: 'mp4' }),
            node('h-mkv', 'mock.container', 600, -50, { container: 'mkv' }),
            node('l-mp4', 'mock.container', 600, 50, { container: 'mp4' }),
            node('l-mkv', 'mock.container', 600, 150, { container: 'mkv' }),
            node(
                'save',
                'mock.save_folder',
                800,
                0,
                { pattern: '{name}{tags}.{ext}' },
                { folder: '/out' }
            )
        ],
        edges: [
            edge('e1', 'prop', 'value', 'load', 'folder'),
            edge('e2', 'load', 'files', 'high', 'in'),
            edge('e3', 'load', 'files', 'low', 'in'),
            edge('e4', 'high', 'out', 'h-mp4', 'in'),
            edge('e5', 'high', 'out', 'h-mkv', 'in'),
            edge('e6', 'low', 'out', 'l-mp4', 'in'),
            edge('e7', 'low', 'out', 'l-mkv', 'in'),
            edge('e8', 'h-mp4', 'out', 'save', 'in'),
            edge('e9', 'h-mkv', 'out', 'save', 'in'),
            edge('e10', 'l-mp4', 'out', 'save', 'in'),
            edge('e11', 'l-mkv', 'out', 'save', 'in')
        ]
    }
}
