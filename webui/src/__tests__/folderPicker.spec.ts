import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import FolderPickerDialog from '@/components/files/FolderPickerDialog.vue'
import type { DirectoryListing } from '@/lib/api/types'
import * as api from '@/lib/api/api'
import { mountWithApp, problem } from './helpers'

vi.mock('@/lib/api/api')

/** The server's folders: one root, /data, holding videos (with movies) and music. */
const tree: Record<string, DirectoryListing> = {
    '': { path: '', parent: '', entries: [{ name: '/data', path: '/data' }] },
    '/data': {
        path: '/data',
        parent: '',
        entries: [
            { name: 'music', path: '/data/music' },
            { name: 'videos', path: '/data/videos' }
        ]
    },
    '/data/videos': {
        path: '/data/videos',
        parent: '/data',
        entries: [{ name: 'movies', path: '/data/videos/movies' }]
    },
    '/data/videos/movies': { path: '/data/videos/movies', parent: '/data/videos', entries: [] }
}

function serveTree() {
    vi.mocked(api.listDirectories).mockImplementation(async (path, hidden) => {
        if (path === '/etc') {
            throw problem(422, {
                errors: [{ pointer: '/path', detail: 'outside the allowed folders' }]
            })
        }
        if (path === '/data/x.mkv') {
            throw problem(422, { errors: [{ pointer: '/path', detail: 'not a folder' }] })
        }
        const l = tree[path]
        if (!l) throw problem(404)
        if (hidden && path === '/data') {
            return { ...l, entries: [{ name: '.cache', path: '/data/.cache' }, ...l.entries] }
        }
        return l
    })
}

function el(selector: string) {
    const found = document.body.querySelector<HTMLElement>(selector)
    if (!found) throw new Error(`no element ${selector}`)
    return found
}

async function click(selector: string) {
    el(selector).click()
    await flushPromises()
}

function shownPath() {
    return el('[data-test="folder-current"]').textContent?.trim()
}

function entryNames() {
    return Array.from(document.body.querySelectorAll('[data-test="folder-entry"]')).map((e) =>
        e.textContent?.trim()
    )
}

async function mountPicker(start: string) {
    const w = await mountWithApp(FolderPickerDialog, { visible: true, start })
    await flushPromises()
    return w
}

describe('FolderPickerDialog', () => {
    beforeEach(() => {
        vi.resetAllMocks()
        document.body.innerHTML = ''
        serveTree()
    })

    it('opens at the start folder and lists its subfolders', async () => {
        await mountPicker('/data/videos')
        expect(api.listDirectories).toHaveBeenCalledWith('/data/videos', false)
        expect(shownPath()).toBe('/data/videos')
        expect(entryNames()).toEqual(['movies'])
    })

    it('opens at the roots without a start folder', async () => {
        await mountPicker('')
        expect(entryNames()).toEqual(['/data'])
        expect((el('[data-test="folder-select"]') as HTMLButtonElement).disabled).toBe(true)
        expect((el('[data-test="folder-up"]') as HTMLButtonElement).disabled).toBe(true)
    })

    it('navigates down and up', async () => {
        await mountPicker('/data')
        await click('[data-test="folder-entry"]:nth-of-type(2)')
        expect(shownPath()).toBe('/data/videos')
        await click('[data-test="folder-up"]')
        expect(shownPath()).toBe('/data')
        await click('[data-test="folder-up"]')
        expect(entryNames()).toEqual(['/data'])
    })

    it('emits the shown folder on Select and closes', async () => {
        const w = await mountPicker('/data')
        await click('[data-test="folder-entry"]:nth-of-type(2)')
        await click('[data-test="folder-select"]')
        expect(w.emitted('select')).toEqual([['/data/videos']])
        expect(w.emitted('update:visible')).toEqual([[false]])
    })

    it('falls back to the nearest existing parent of a missing start folder', async () => {
        await mountPicker('/data/videos/new/deeper')
        expect(shownPath()).toBe('/data/videos')
        expect(el('[data-test="folder-notice"]').textContent).toContain('/data/videos/new/deeper')
    })

    it('falls back to the roots for a start folder outside them', async () => {
        await mountPicker('/etc')
        expect(entryNames()).toEqual(['/data'])
        expect(el('[data-test="folder-notice"]').textContent).toContain('/etc')
    })

    it('falls back to the parent of a start path that names a file', async () => {
        await mountPicker('/data/x.mkv')
        expect(vi.mocked(api.listDirectories).mock.calls.map((c) => c[0])).toEqual([
            '/data/x.mkv',
            '/data'
        ])
        expect(shownPath()).toBe('/data')
        expect(el('[data-test="folder-notice"]').textContent).toContain('/data/x.mkv')
    })

    it('shows hidden folders on demand', async () => {
        await mountPicker('/data')
        expect(entryNames()).toEqual(['music', 'videos'])
        await click('[data-test="folder-hidden"] input')
        expect(api.listDirectories).toHaveBeenLastCalledWith('/data', true)
        expect(entryNames()).toEqual(['.cache', 'music', 'videos'])
    })

    it('says when a folder has no subfolders', async () => {
        await mountPicker('/data/videos/movies')
        expect(entryNames()).toEqual([])
        expect(el('[data-test="folder-empty"]').textContent).toContain('No subfolders')
    })

    it('says browsing is off when the server has no folders to browse', async () => {
        vi.mocked(api.listDirectories).mockImplementation(async (path) => {
            if (path === '') return { path: '', parent: '', entries: [] }
            throw problem(422, {
                errors: [{ pointer: '/path', detail: 'outside the allowed folders' }]
            })
        })
        await mountPicker('/data/videos')
        expect(entryNames()).toEqual([])
        expect(el('[data-test="folder-off"]').textContent).toContain(
            'Folder browsing is turned off on the server'
        )
        expect(document.body.querySelector('[data-test="folder-empty"]')).toBeNull()
        expect(document.body.querySelector('[data-test="folder-hidden"]')).toBeNull()
        expect((el('[data-test="folder-select"]') as HTMLButtonElement).disabled).toBe(true)
    })

    it('shows an error the listing cannot recover from', async () => {
        vi.mocked(api.listDirectories).mockRejectedValue(problem(500, { detail: 'disk gone' }))
        await mountPicker('/data')
        expect(el('[data-test="folder-error"]').textContent).toBeTruthy()
    })
})
