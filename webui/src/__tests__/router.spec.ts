import { describe, expect, it } from 'vitest'
import router from '@/router'

describe('router', () => {
    it('opens the home page at /', () => {
        expect(router.resolve('/').name).toBe('home')
    })

    it('opens a pipeline’s page in the centred column', () => {
        const r = router.resolve('/pipelines/a1')
        expect(r.name).toBe('pipeline')
        expect(r.params.id).toBe('a1')
        expect(r.meta.fullWidth).toBeFalsy()
    })

    it('opens the pipeline editor full width', () => {
        const r = router.resolve('/pipelines/a1/edit')
        expect(r.name).toBe('pipeline-editor')
        expect(r.params.id).toBe('a1')
        expect(r.meta.fullWidth).toBe(true)
    })

    // Links into pages the app no longer has land on the not-found page.
    it.each(['/settings/api-keys', '/settings/profiles', '/notes/3'])(
        'sends the removed page %s to not-found',
        (path) => {
            expect(router.resolve(path).name).toBe('not-found')
        }
    )
})
