import type {
    Graph,
    MediaInfo,
    NodePort,
    NodeSetting,
    NodeType,
    PipelinePreview
} from '@/lib/api/types'

/** The one property type: its "type" setting chooses the type of its value. */
const property: NodeType = {
    id: 'property',
    label: 'Property',
    category: 'Properties',
    role: 'property',
    inputs: [],
    outputs: [
        { name: 'value', label: 'Value', type: 'text', stream: false, error: false, repeat: false }
    ],
    settings: [
        { name: 'name', label: 'Name', kind: 'text', required: true },
        {
            name: 'type',
            label: 'Type',
            kind: 'select',
            options: ['text', 'number', 'bool', 'path', 'list'],
            default: 'text',
            required: false
        },
        { name: 'options', label: 'Options', kind: 'textList', required: false },
        { name: 'default', label: 'Default', kind: 'value', required: false }
    ]
}

/**
 * A required whole-number setting from min to max, shown while the quality
 * mode is mode, with the help text help: Re-encode's wholeNumber in
 * internal/pipelines/nodes.go.
 */
function wholeNumber(
    name: string,
    label: string,
    min: number,
    max: number,
    def: number,
    mode: string,
    help: string
): NodeSetting {
    return {
        name,
        label,
        kind: 'number',
        help,
        default: def,
        required: true,
        min,
        max,
        integer: true,
        showWhen: { setting: 'qualityMode', values: [mode] }
    }
}

/** A stream port named name of the type of the same name: internal/pipelines/nodes.go. */
function stream(name: string, label: string, over: Partial<NodePort> = {}): NodePort {
    return { name, label, type: name, stream: true, error: false, repeat: false, ...over }
}

const fileIn = { ...stream('file', 'In'), name: 'in' }
const fileOut = { ...stream('file', 'Out'), name: 'out' }
/** Re-encode's output: a video stream, which only a Container takes. */
const videoOut = { ...stream('video', 'Video'), name: 'out' }

/** What a Re-encode node type varies by codec: reencoder in internal/pipelines/nodes.go. */
interface Reencoder {
    id: string
    label: string
    codec: string
    software: string
    vaapi: string
    nvenc: string
    byHeight: [number, number, number]
    fixed: number
    maxLevel: number
    qualityLevel: number
    profile: NodeSetting
}

/** A Re-encode node type: reencode in internal/pipelines/nodes.go. */
function reencode(r: Reencoder): NodeType {
    const copied = `An ${r.codec} source already at or below this bitrate is copied, not re-encoded.`
    const [small, medium, high] = r.byHeight
    return {
        id: r.id,
        label: r.label,
        category: 'Video',
        role: 'transform',
        inputs: [fileIn],
        outputs: [videoOut],
        settings: [
            {
                name: 'encoder',
                label: 'Encoder',
                kind: 'select',
                options: ['software', 'vaapi', 'nvenc'],
                optionLabels: {
                    software: `Software (${r.software})`,
                    vaapi: r.vaapi,
                    nvenc: r.nvenc
                },
                default: 'vaapi',
                required: false
            },
            {
                name: 'qualityMode',
                label: 'Quality mode',
                kind: 'select',
                options: ['bitrate_by_height', 'fixed_bitrate', 'quality_level'],
                optionLabels: {
                    bitrate_by_height: 'Bitrate by height',
                    fixed_bitrate: 'Fixed bitrate',
                    quality_level: 'Quality level'
                },
                default: 'bitrate_by_height',
                required: false
            },
            wholeNumber(
                'bitrateSmall',
                'Bitrate below 720p (kbps)',
                1,
                1_000_000,
                small,
                'bitrate_by_height',
                copied
            ),
            wholeNumber(
                'bitrateMedium',
                'Bitrate 720p–1079p (kbps)',
                1,
                1_000_000,
                medium,
                'bitrate_by_height',
                copied
            ),
            wholeNumber(
                'bitrateHigh',
                'Bitrate 1080p and up (kbps)',
                1,
                1_000_000,
                high,
                'bitrate_by_height',
                copied
            ),
            wholeNumber(
                'bitrate',
                'Bitrate (kbps)',
                1,
                1_000_000,
                r.fixed,
                'fixed_bitrate',
                copied
            ),
            wholeNumber(
                'qualityLevel',
                'Quality level',
                0,
                r.maxLevel,
                r.qualityLevel,
                'quality_level',
                `CRF/QP, 0–${r.maxLevel}. Lower is better quality and bigger files.`
            ),
            {
                name: 'maxHeight',
                label: 'Max height (px)',
                kind: 'number',
                required: false,
                min: 144,
                max: 4320,
                integer: true,
                help: 'Taller sources are downscaled (in a bitrate mode, a source that would be copied fails instead); empty keeps the source size.'
            },
            r.profile,
            { name: 'tag', label: 'Tag', kind: 'text', default: '', required: false }
        ]
    }
}

/** The server's catalogue (GET /pipeline-node-types), in the server's order. */
export const nodeTypes: NodeType[] = [
    property,
    {
        id: 'mock.load_folder',
        label: 'Load videos from folder',
        category: 'Sources',
        role: 'source',
        inputs: [
            {
                name: 'extensions',
                label: 'Extensions',
                type: 'list',
                stream: false,
                error: false,
                repeat: false,
                optional: true
            },
            {
                name: 'folder',
                label: 'Folder',
                type: 'path',
                stream: false,
                error: false,
                repeat: false
            }
        ],
        outputs: [
            {
                name: 'files',
                label: 'Files',
                type: 'file',
                stream: true,
                error: false,
                repeat: false
            },
            {
                name: 'failed',
                label: 'Failed',
                type: 'file',
                stream: true,
                error: true,
                repeat: false
            }
        ],
        settings: [
            {
                name: 'extensions',
                label: 'Extensions',
                kind: 'multiSelect',
                options: ['mkv', 'mp4', 'm4v', 'avi', 'mov', 'webm', 'ts', 'wmv', 'flv', 'mpg'],
                default: ['mkv', 'mp4'],
                required: true
            }
        ]
    },
    reencode({
        id: 'mock.reencode',
        label: 'Re-encode H.265',
        codec: 'H.265',
        software: 'libx265',
        vaapi: 'VAAPI',
        nvenc: 'NVENC',
        byHeight: [1500, 1900, 2200],
        fixed: 2000,
        maxLevel: 51,
        qualityLevel: 28,
        profile: {
            name: 'h265Profile',
            label: 'H.265 profile',
            kind: 'select',
            options: ['auto', 'main', 'main10'],
            optionLabels: { auto: 'Auto', main: 'Main (8-bit)', main10: 'Main 10 (10-bit)' },
            default: 'auto',
            required: false
        }
    }),
    reencode({
        id: 'mock.reencode_h264',
        label: 'Re-encode H.264',
        codec: 'H.264',
        software: 'libx264',
        vaapi: 'VAAPI',
        nvenc: 'NVENC',
        byHeight: [2200, 2800, 3300],
        fixed: 3000,
        maxLevel: 51,
        qualityLevel: 23,
        profile: {
            name: 'h264Profile',
            label: 'H.264 profile',
            kind: 'select',
            options: ['auto', 'baseline', 'main', 'high'],
            optionLabels: {
                auto: 'Auto',
                baseline: 'Baseline (8-bit)',
                main: 'Main (8-bit)',
                high: 'High (8-bit)'
            },
            default: 'auto',
            required: false
        }
    }),
    reencode({
        id: 'mock.reencode_av1',
        label: 'Re-encode AV1',
        codec: 'AV1',
        software: 'SVT-AV1',
        vaapi: 'VAAPI (Intel Arc, AMD RDNA3 and newer)',
        nvenc: 'NVENC (RTX 40 and newer)',
        byHeight: [1000, 1300, 1500],
        fixed: 1400,
        maxLevel: 63,
        qualityLevel: 35,
        profile: {
            name: 'bitDepth',
            label: 'Bit depth',
            kind: 'select',
            options: ['auto', '8bit', '10bit'],
            optionLabels: { auto: 'Auto', '8bit': '8-bit', '10bit': '10-bit' },
            default: 'auto',
            required: false
        }
    }),
    {
        id: 'mock.container',
        label: 'Container',
        category: 'Video',
        role: 'transform',
        inputs: [
            stream('video', 'Video', { repeat: true }),
            stream('audio', 'Audio', { repeat: true, optional: true }),
            stream('subtitle', 'Subtitle', { repeat: true, optional: true })
        ],
        outputs: [fileOut],
        settings: [
            {
                name: 'container',
                label: 'Container',
                kind: 'select',
                options: ['mp4', 'mkv'],
                optionLabels: { mp4: 'MP4', mkv: 'MKV' },
                default: 'mp4',
                required: false
            }
        ]
    },
    {
        id: 'mock.if',
        label: 'If',
        category: 'Flow',
        role: 'transform',
        inputs: [fileIn],
        outputs: [
            { ...stream('file', 'Then'), name: 'then' },
            { ...stream('file', 'Else'), name: 'else' }
        ],
        settings: [
            {
                name: 'measure',
                label: 'Measure',
                kind: 'select',
                options: ['video_bitrate', 'file_bitrate', 'height', 'width'],
                optionLabels: {
                    video_bitrate: 'Video bitrate (kbps)',
                    file_bitrate: 'File bitrate (kbps)',
                    height: 'Height (px)',
                    width: 'Width (px)'
                },
                help: "Read from the first video track that is not cover art. An unknown bitrate is estimated from the file's.",
                default: 'height',
                required: true
            },
            {
                name: 'operator',
                label: 'Operator',
                kind: 'select',
                options: ['gt', 'ge', 'lt', 'le'],
                optionLabels: {
                    gt: 'greater than (>)',
                    ge: 'at least (≥)',
                    lt: 'less than (<)',
                    le: 'at most (≤)'
                },
                default: 'gt',
                required: true
            },
            {
                name: 'value',
                label: 'Value',
                kind: 'number',
                min: 0,
                help: "In the measure's unit. A file that passes the test goes to Then, any other to Else.",
                default: 1080,
                required: true
            }
        ]
    },
    {
        id: 'mock.merge',
        label: 'Merge',
        category: 'Flow',
        role: 'transform',
        inputs: [{ ...stream('video', 'In', { typeFrom: 'type', repeat: true }), name: 'in' }],
        outputs: [{ ...stream('video', 'Out', { typeFrom: 'type' }), name: 'out' }],
        settings: [
            {
                name: 'type',
                label: 'Type',
                kind: 'select',
                options: ['video', 'audio', 'subtitle'],
                optionLabels: { video: 'Video', audio: 'Audio', subtitle: 'Subtitle' },
                help: 'The type of stream it merges: wire the branches of an If into it, then it into one Container input.',
                default: 'video',
                required: true
            }
        ]
    },
    {
        id: 'mock.save_folder',
        label: 'Save to folder',
        category: 'Outputs',
        role: 'sink',
        inputs: [
            fileIn,
            {
                name: 'folder',
                label: 'Folder',
                type: 'path',
                stream: false,
                error: false,
                repeat: false
            }
        ],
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

/**
 * A node type with show-when rules, shaped like Re-encode's quality modes: x
 * belongs to mode a, y to mode b. Not in the catalogue above.
 */
export const reencodeLike: NodeType = {
    id: 'mock.reencode_like',
    label: 'Re-encode like',
    category: 'Video',
    role: 'transform',
    inputs: [fileIn],
    outputs: [fileOut],
    settings: [
        {
            name: 'mode',
            label: 'Mode',
            kind: 'select',
            options: ['a', 'b'],
            default: 'a',
            required: false
        },
        {
            name: 'x',
            label: 'X',
            kind: 'number',
            default: 5,
            required: true,
            min: 1,
            max: 10,
            integer: true,
            showWhen: { setting: 'mode', values: ['a'] }
        },
        {
            name: 'y',
            label: 'Y',
            kind: 'number',
            default: 7,
            required: true,
            showWhen: { setting: 'mode', values: ['b'] }
        }
    ]
}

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
 * The settings of a Re-encode node at a fixed bitrate (kbps), as the edit
 * dialog's Apply stores them: every active setting, and no max height.
 */
function reencodeSettings(bitrate: number, tag: string): Record<string, unknown> {
    return {
        encoder: 'vaapi',
        qualityMode: 'fixed_bitrate',
        bitrate,
        h265Profile: 'auto',
        tag
    }
}

/**
 * The user's example: a folder (path) property `in` into Load, two Re-encodes (high,
 * low, by tag), each into the Video 1 input of two Containers, one Save. Load's folder
 * carries a stale inline value although it is wired; Save's folder is inline.
 */
export function userExample(): Graph {
    return {
        version: 1,
        nodes: [
            node('prop', 'property', 0, 0, { name: 'in', type: 'path' }),
            node('load', 'mock.load_folder', 200, 0, { extensions: ['mkv'] }, { folder: '/old' }),
            node('high', 'mock.reencode', 400, -100, reencodeSettings(5000, 'high')),
            node('low', 'mock.reencode', 400, 100, reencodeSettings(3000, 'low')),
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
            edge('e4', 'high', 'out', 'h-mp4', 'video_1'),
            edge('e5', 'high', 'out', 'h-mkv', 'video_1'),
            edge('e6', 'low', 'out', 'l-mp4', 'video_1'),
            edge('e7', 'low', 'out', 'l-mkv', 'video_1'),
            edge('e8', 'h-mp4', 'out', 'save', 'in'),
            edge('e9', 'h-mkv', 'out', 'save', 'in'),
            edge('e10', 'l-mp4', 'out', 'save', 'in'),
            edge('e11', 'l-mkv', 'out', 'save', 'in')
        ]
    }
}

/** A mock .mkv input: H.264 video, two audio tracks, English subtitles. */
function mkv(sizeBytes: number): MediaInfo {
    return {
        container: 'mkv',
        durationSeconds: 5400,
        sizeBytes,
        bitRate: 8_640_000,
        tracks: [
            {
                index: 0,
                kind: 'video',
                codec: 'h264',
                width: 1920,
                height: 1080,
                frameRate: 23.976,
                bitRate: 8_000_000
            },
            {
                index: 1,
                kind: 'audio',
                codec: 'aac',
                language: 'eng',
                channels: 2,
                sampleRate: 48000,
                bitRate: 192_000
            },
            {
                index: 2,
                kind: 'audio',
                codec: 'ac3',
                language: 'spa',
                channels: 6,
                sampleRate: 48000,
                bitRate: 448_000
            },
            { index: 3, kind: 'subtitle', codec: 'subrip', language: 'eng' }
        ]
    }
}

/**
 * A complete preview of two inputs, each written once as an HEVC mp4 (subtitles
 * converted to mov_text).
 */
export function previewFixture(over: Partial<PipelinePreview> = {}): PipelinePreview {
    const out = (sizeBytes: number): MediaInfo => {
        const m = mkv(sizeBytes)
        return {
            ...m,
            container: 'mp4',
            bitRate: 5_440_000,
            tracks: m.tracks.map((t) =>
                t.kind === 'video'
                    ? { ...t, codec: 'hevc', bitRate: 4_800_000 }
                    : t.kind === 'subtitle'
                      ? { ...t, codec: 'mov_text' }
                      : t
            )
        }
    }
    return {
        runId: 'v1',
        pipelineId: 'p1',
        status: 'complete',
        createdAt: '2026-12-01T10:00:02Z',
        inputs: [
            { path: '/videos/a.mkv', media: mkv(5_832_000_000) },
            { path: '/videos/b.mkv', media: mkv(1_500_000_000) }
        ],
        outputs: [
            { path: '/out/b.mp4', source: '/videos/b.mkv', media: out(900_000_000) },
            { path: '/out/a.mp4', source: '/videos/a.mkv', media: out(3_672_000_000) }
        ],
        inputsTotal: 2,
        outputsTotal: 2,
        truncated: false,
        errors: [],
        ...over
    }
}
