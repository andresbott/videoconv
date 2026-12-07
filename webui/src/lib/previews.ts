// Pure helpers of the preview result (`PipelinePreviewResult`): how a file's
// size, length, bit rate and tracks read, and whether its media is known.
import type { MediaInfo, MediaTrack } from '@/lib/api/types'

/**
 * Whether nothing is known about a file's media: no container and no tracks,
 * as for an input whose probe failed. Its zero size and length mean "unknown".
 */
export function unknownMedia(m: MediaInfo): boolean {
    return m.container === '' && m.tracks.length === 0
}

/** The last segment of a path: the file's name. */
export function fileName(path: string): string {
    const parts = path.split('/')
    return parts[parts.length - 1] || path
}

/** A size in bytes with SI units (1 KB = 1000 B), one decimal from KB on. */
export function formatBytes(bytes: number): string {
    if (!(bytes >= 1000)) return `${Math.max(0, Math.round(bytes || 0))} B`
    const units = ['KB', 'MB', 'GB', 'TB']
    let value = bytes / 1000
    let unit = 0
    while (value >= 1000 && unit < units.length - 1) {
        value /= 1000
        unit++
    }
    return `${trim(value)} ${units[unit]}`
}

/** A length in seconds as h:mm:ss, or m:ss under an hour. */
export function formatDuration(seconds: number): string {
    const total = Math.max(0, Math.round(seconds || 0))
    const h = Math.floor(total / 3600)
    const m = Math.floor((total % 3600) / 60)
    const s = String(total % 60).padStart(2, '0')
    return h ? `${h}:${String(m).padStart(2, '0')}:${s}` : `${m}:${s}`
}

/** A bit rate in bits per second: bps, kbps (whole) or Mbps (one decimal); "-" when unknown. */
export function formatBitRate(bps: number | undefined): string {
    if (!bps || bps <= 0) return '-'
    if (bps < 1000) return `${Math.round(bps)} bps`
    if (bps < 1_000_000) return `${Math.round(bps / 1000)} kbps`
    return `${trim(bps / 1_000_000)} Mbps`
}

/** An audio track's channel layout: mono, stereo, 5.1, 7.1, else the count. */
export function channelLabel(channels: number): string {
    switch (channels) {
        case 1:
            return 'mono'
        case 2:
            return 'stereo'
        case 6:
            return '5.1'
        case 8:
            return '7.1'
        default:
            return `${channels} ch`
    }
}

/**
 * What sets a track apart beyond its codec: a video's resolution and frame
 * rate, an audio track's channels and sample rate; "" when nothing is known.
 */
export function trackDetail(t: MediaTrack): string {
    const parts: string[] = []
    if (t.kind === 'video') {
        if (t.width && t.height) parts.push(`${t.width}×${t.height}`)
        if (t.frameRate) parts.push(`${trim(t.frameRate, 3)} fps`)
    } else if (t.kind === 'audio') {
        if (t.channels) parts.push(channelLabel(t.channels))
        if (t.sampleRate) parts.push(`${trim(t.sampleRate / 1000)} kHz`)
    }
    return parts.join(' · ')
}

/** "showing N of M" when a list was cut to N of its M entries, "" otherwise. */
export function shownOf(shown: number, total: number): string {
    return shown < total ? `showing ${shown} of ${total}` : ''
}

// A number with at most `digits` decimals, without trailing zeros.
function trim(value: number, digits = 1): string {
    return String(Number(value.toFixed(digits)))
}
