import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent, h } from 'vue'
import { useDebouncedSave } from '@/composables/useDebouncedSave'

type Changes = Record<string, string>
type Send = (target: string, changes: Changes) => Promise<unknown>

/** A promise with its resolve, for a send the test settles by hand. */
function deferred() {
    let resolve!: () => void
    const promise = new Promise<void>((r) => (resolve = r))
    return { promise, resolve }
}

// Mounts a host using the composable and hands back what it returned.
function setup(send: Send, sendOnPageHide: Send, target = () => 'p1') {
    let save!: ReturnType<typeof useDebouncedSave<string, string>>
    const Host = defineComponent({
        setup() {
            save = useDebouncedSave<string, string>(send, {
                target,
                delay: 600,
                onError: () => {},
                sendOnPageHide
            })
            return () => h('div')
        }
    })
    const w = mount(Host)
    return { w, save }
}

describe('useDebouncedSave', () => {
    let unmount: (() => void) | undefined
    afterEach(() => unmount?.())

    it('discards what is pending and the waiting batches, leaving the one in flight', async () => {
        vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
        try {
            const a = deferred()
            const send = vi.fn<Send>().mockReturnValueOnce(a.promise).mockResolvedValue(undefined)
            const sendOnPageHide = vi.fn<Send>().mockResolvedValue(undefined)
            const { w, save } = setup(send, sendOnPageHide)

            save.change('w', 'A', true) // A: in flight, hangs
            await flushPromises()
            save.change('x', 'B')
            void save.flush() // B: waits behind A
            save.change('y', 'Y') // pending, on the debounce

            save.discard()
            expect(save.busy('y')).toBe(false)
            vi.advanceTimersByTime(600)
            a.resolve()
            await flushPromises()
            expect(save.busy('w')).toBe(false)
            expect(save.busy('x')).toBe(false)
            void save.flush()
            window.dispatchEvent(new Event('pagehide'))
            w.unmount()
            await flushPromises()
            expect(send).toHaveBeenCalledTimes(1)
            expect(send).toHaveBeenCalledWith('p1', { w: 'A' })
            expect(sendOnPageHide).not.toHaveBeenCalled()
        } finally {
            vi.useRealTimers()
        }
    })

    it('sends a batch waiting behind one in flight on pagehide, merged with what is pending', async () => {
        const a = deferred()
        const send = vi.fn<Send>().mockReturnValueOnce(a.promise).mockResolvedValue(undefined)
        const keepalive = deferred()
        const sendOnPageHide = vi.fn<Send>().mockReturnValue(keepalive.promise)
        const { w, save } = setup(send, sendOnPageHide)
        unmount = () => w.unmount()

        save.change('w', 'A', true) // A: in flight, hangs
        await flushPromises()
        expect(send).toHaveBeenCalledTimes(1)
        save.change('x', 'B')
        void save.flush() // B: waits behind A
        save.change('y', 'Y') // pending

        window.dispatchEvent(new Event('pagehide'))
        expect(sendOnPageHide).toHaveBeenCalledTimes(1)
        expect(sendOnPageHide).toHaveBeenCalledWith('p1', { x: 'B', y: 'Y' })
        expect(save.busy('x')).toBe(true)
        expect(save.busy('y')).toBe(true)

        a.resolve()
        await flushPromises()
        expect(send).toHaveBeenCalledTimes(1) // B was skipped
        // Held until the keepalive settles.
        expect(save.busy('x')).toBe(true)
        expect(save.busy('y')).toBe(true)
        keepalive.resolve()
        await flushPromises()
        expect(save.busy('x')).toBe(false)
        expect(save.busy('y')).toBe(false)
    })

    it('lets pending values win over a waiting batch and sends one call per target', async () => {
        const a = deferred()
        const send = vi.fn<Send>().mockReturnValueOnce(a.promise).mockResolvedValue(undefined)
        const sendOnPageHide = vi.fn<Send>().mockResolvedValue(undefined)
        let target = 'p1'
        const { w, save } = setup(send, sendOnPageHide, () => target)
        unmount = () => w.unmount()

        save.change('w', 'A', true) // in flight on p1
        await flushPromises()
        save.change('x', 'old')
        void save.flush() // waits, p1
        target = 'p2'
        save.change('z', 'Z')
        void save.flush() // waits, p2
        target = 'p1'
        save.change('x', 'new') // pending, p1

        window.dispatchEvent(new Event('pagehide'))
        expect(sendOnPageHide).toHaveBeenCalledTimes(2)
        expect(sendOnPageHide).toHaveBeenNthCalledWith(1, 'p1', { x: 'new' })
        expect(sendOnPageHide).toHaveBeenNthCalledWith(2, 'p2', { z: 'Z' })

        a.resolve()
        await flushPromises()
        expect(send).toHaveBeenCalledTimes(1)
    })
})
