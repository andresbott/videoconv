import type {
    Container,
    Encoder,
    H265Profile,
    Profile,
    ProfileInput,
    QualityMode,
    VideoCodec
} from '@/lib/api/types'

// Pure helpers of the profiles page: the form state, its mapping to and from
// the wire, and the one-line summary of a profile.

export const ENCODER_LABELS: Record<Encoder, string> = {
    software: 'Software (libx265)',
    vaapi: 'VAAPI',
    nvenc: 'NVENC'
}

export const MODE_LABELS: Record<QualityMode, string> = {
    bitrate_by_height: 'Bitrate by height',
    fixed_bitrate: 'Fixed bitrate',
    quality_level: 'Quality level'
}

export const CONTAINER_LABELS: Record<Container, string> = { mkv: 'MKV', mp4: 'MP4' }

export const H265_PROFILE_LABELS: Record<H265Profile, string> = {
    auto: 'Auto',
    main: 'Main (8-bit)',
    main10: 'Main 10 (10-bit)'
}

const CODEC_LABELS: Record<VideoCodec, string> = { h265: 'H.265' }

// The form keeps bitrates in kbps, and keeps every mode's numbers while it is
// open, so switching modes back and forth loses nothing; toProfileInput sends
// only the chosen mode's.
export interface ProfileForm {
    name: string
    videoCodec: VideoCodec
    encoder: Encoder
    container: Container
    qualityMode: QualityMode
    bitrateSmallKbps: number | null
    bitrateMediumKbps: number | null
    bitrateHighKbps: number | null
    bitrateKbps: number | null
    qualityLevel: number | null
    maxHeight: number | null
    h265Profile: H265Profile
    copySubtitles: boolean
}

const toKbps = (bps?: number) => (bps === undefined ? null : Math.round(bps / 1000))
const toBps = (kbps: number | null) => (kbps === null ? undefined : kbps * 1000)

// The form for a profile, or the defaults of a new one.
export function toProfileForm(p?: Profile): ProfileForm {
    if (!p) {
        return {
            name: '',
            videoCodec: 'h265',
            encoder: 'vaapi',
            container: 'mkv',
            qualityMode: 'bitrate_by_height',
            bitrateSmallKbps: null,
            bitrateMediumKbps: null,
            bitrateHighKbps: null,
            bitrateKbps: null,
            qualityLevel: null,
            maxHeight: 1080,
            h265Profile: 'auto',
            copySubtitles: true
        }
    }
    return {
        name: p.name,
        videoCodec: p.videoCodec,
        encoder: p.encoder,
        container: p.container,
        qualityMode: p.qualityMode,
        bitrateSmallKbps: toKbps(p.bitrateSmall),
        bitrateMediumKbps: toKbps(p.bitrateMedium),
        bitrateHighKbps: toKbps(p.bitrateHigh),
        bitrateKbps: toKbps(p.bitrate),
        qualityLevel: p.qualityLevel ?? null,
        maxHeight: p.maxHeight ?? null,
        h265Profile: p.h265Profile,
        copySubtitles: p.copySubtitles
    }
}

// Drops undefined keys, so absent numbers are not sent at all.
function compact<T extends object>(o: T): T {
    return Object.fromEntries(Object.entries(o).filter(([, v]) => v !== undefined)) as T
}

// The request body for the form: the chosen mode's numbers only, in bps;
// subtitles off for MP4, which cannot hold most formats.
export function toProfileInput(f: ProfileForm): ProfileInput {
    const mode = f.qualityMode
    return compact<ProfileInput>({
        name: f.name.trim(),
        videoCodec: f.videoCodec,
        encoder: f.encoder,
        container: f.container,
        qualityMode: mode,
        bitrateSmall: mode === 'bitrate_by_height' ? toBps(f.bitrateSmallKbps) : undefined,
        bitrateMedium: mode === 'bitrate_by_height' ? toBps(f.bitrateMediumKbps) : undefined,
        bitrateHigh: mode === 'bitrate_by_height' ? toBps(f.bitrateHighKbps) : undefined,
        bitrate: mode === 'fixed_bitrate' ? toBps(f.bitrateKbps) : undefined,
        qualityLevel: mode === 'quality_level' ? (f.qualityLevel ?? undefined) : undefined,
        maxHeight: f.maxHeight ?? undefined,
        h265Profile: f.h265Profile,
        copySubtitles: f.container === 'mp4' ? false : f.copySubtitles
    })
}

function qualitySummary(p: Profile): string {
    switch (p.qualityMode) {
        case 'bitrate_by_height':
            return `${toKbps(p.bitrateSmall)} / ${toKbps(p.bitrateMedium)} / ${toKbps(p.bitrateHigh)} kbps by height`
        case 'fixed_bitrate':
            return `${toKbps(p.bitrate)} kbps`
        case 'quality_level':
            return `quality ${p.qualityLevel}`
    }
}

// One line describing a profile, e.g. "H.265 · VAAPI · MKV · 2000 kbps".
export function profileSummary(p: Profile): string {
    const parts = [
        CODEC_LABELS[p.videoCodec],
        ENCODER_LABELS[p.encoder],
        CONTAINER_LABELS[p.container],
        qualitySummary(p)
    ]
    if (p.maxHeight) parts.push(`max ${p.maxHeight}p`)
    return parts.join(' · ')
}
