import { describe, expect, it } from 'vitest'
import router from '@/router'

describe('router', () => {
    it('opens the home page at /', () => {
        expect(router.resolve('/').name).toBe('home')
    })

    // Links into pages the app no longer has land on the not-found page.
    it.each(['/settings/api-keys', '/notes/3'])(
        'sends the removed page %s to not-found',
        (path) => {
            expect(router.resolve(path).name).toBe('not-found')
        }
    )
})
